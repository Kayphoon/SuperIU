package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// item is one line of the task list, or the title of a group.
type item struct {
	id, title, group  string
	mark              string
	state, line, time string
	part              float32 // how much of its steps a task has done
	head, first       bool
	collapsed         bool
	count             int
}

var groups = []struct{ key, title string }{{"needs", "需要你"}, {"doing", "进行中"}, {"review", "待验收"}, {"todo", "待开始"}, {"done", "已完成"}, {"archived", "已归档"}}

func groupOf(f projects.Feature, live map[string]rpc.Live) string {
	switch {
	case f.Archived:
		return "archived"
	case f.Status != "done" && urgent(f, live):
		return "needs"
	}
	return f.Status
}

// markOf picks the drawn state of a task.
func markOf(f projects.Feature, live map[string]rpc.Live) string {
	switch {
	case f.Archived:
		return "archived"
	case f.Status == "done":
		return "done"
	case urgent(f, live):
		for _, t := range f.Threads {
			if live[t.ID].State == "needs_you" || slices.ContainsFunc(live[t.ID].Queue, func(m projects.Outgoing) bool { return m.State == "uncertain" }) {
				return "needs"
			}
		}
		return "error"
	case f.Status == "review" || f.Status == "todo":
		return f.Status
	case live[lastThread(f).ID].State == "ended":
		return "stopped"
	}
	return "doing"
}

// partOf is the share of finished steps of a thread, a quarter when it keeps
// no list of them.
func partOf(v rpc.Live) float32 {
	if len(v.Todos) == 0 {
		return .25
	}
	done := 0
	for _, t := range v.Todos {
		if t.State == "done" {
			done++
		}
	}
	return float32(done) / float32(len(v.Todos))
}

// describe is the line under a title: the question, the step, or the result.
func describe(f projects.Feature, live map[string]rpc.Live) (state, line string) {
	t := lastThread(f)
	for _, other := range f.Threads {
		if threadUrgent(live[other.ID]) {
			t = other
			break
		}
	}
	v := live[t.ID]
	switch {
	case t.ID == "":
		return stageTitle(f.Status), firstLine(f.Notes)
	case slices.ContainsFunc(v.Queue, func(m projects.Outgoing) bool { return m.State == "uncertain" }):
		return "需要你", "有一条消息没能确认送达"
	case v.State == "needs_you" && v.Ask != nil && v.Ask.Question != "":
		return "需要你", v.Ask.Question
	case v.State == "needs_you":
		return "需要你", "请打开终端"
	case v.State == "working":
		return "正在做", v.Step
	case v.State == "starting" || v.State == "error" || v.State == "unknown" || v.State == "ended" && f.Status == "doing":
		return stateNames[v.State], firstLine(v.Reply)
	}
	return stageTitle(f.Status), firstLine(v.Reply)
}

func listItems(p projects.Project, live map[string]rpc.Live, query string, now time.Time, collapsed func(group string) bool) []item {
	byGroup := map[string][]item{}
	for _, f := range p.Features {
		g := groupOf(f, live)
		state, line := describe(f, live)
		if query != "" && !strings.Contains(strings.ToLower(f.Title+"\n"+f.Notes+"\n"+line), strings.ToLower(query)) {
			continue
		}
		byGroup[g] = append(byGroup[g], item{
			id: f.ID, title: f.Title, group: g, mark: markOf(f, live), part: partOf(live[lastThread(f).ID]),
			state: state, line: line, time: ago(now, f.UpdatedAt),
		})
	}
	var out []item
	for _, g := range groups {
		list := byGroup[g.key]
		if len(list) == 0 {
			continue
		}
		slices.Reverse(list) // Newest first.
		shut := query == "" && collapsed != nil && collapsed(g.key)
		out = append(out, item{id: "group:" + g.key, group: g.key, title: g.title, head: true, first: len(out) == 0, collapsed: shut, count: len(list)})
		if !shut {
			out = append(out, list...)
		}
	}
	return out
}

func (w *window) sidebar(drawer bool) {
	a := w.app
	searching := ui.NewSignal(w.search.Peek() != "")
	titleBar(sp20, sp12, func() bool { return true }, func() {
		ui.Spacer()
		ui.Show(a.ready, func() {
			w.searchButton(searching)
			iconBtn(icoEdit, "手动新建", "手动新建任务", func() { w.show(editTask, "") }).Disabled(func() bool { return w.project().ID == "" })
		})
		if drawer {
			iconBtn(icoSidebar, "关闭侧栏", "关闭侧栏", func() { w.sidebarOpen.Set(false) })
		}
	})
	vbox(s.Padding(sp6, sp10, 0, sp10), s.Gap(sp10), s.NoShrink(true)).Children(func() {
		ui.Show(a.ready, w.inboxRow)
		w.projectTile()
		ui.Show(func() bool { return a.ready.Get() && w.project().ID != "" }, w.mainRow)
	})
	ui.Show(searching, func() { w.searchField(s.Padding(sp10, sp10, 0, sp10)) })
	ui.Show(a.ready, func() {
		ui.DynamicOn(w.selected.Get, func(project string) { w.taskList(project, false) })
	}, func() { ui.Spacer() })
	hline()
	w.otherProjects()
}

// projectTile names the open project and opens the list of all of them.
func (w *window) projectTile() {
	a := w.app
	name := func() string {
		if n := w.project().Name; n != "" {
			return n
		}
		return appName
	}
	press("切换项目", nil, hoverWash, s.Width(s.Fill), s.Height(44), s.Padding(0, sp10), s.Gap(sp10)).Menu(w.projectMenu).Children(func() {
		hbox(s.Width(26), s.Height(26), s.Radius(rad8), s.Background(colorMainFill), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(func() string { return string([]rune(strings.ToUpper(name()))[:1]) }).Style(tx(13, 18, s.Medium, colorOnMain))
		})
		vbox(flex).Children(func() {
			ui.Text(name).Style(tx(14, 19, s.Medium, colorInk), oneLine)
			ui.Text(func() string {
				switch {
				case a.offline.Get():
					return "dev · 已断开"
				case a.ready.Get():
					return "dev · 已连接"
				}
				return "dev · 连接中"
			}).Style(tx(11, 15, s.Regular, colorSoft), oneLine, s.Dynamic(func() s.Attr {
				if a.offline.Get() {
					return s.TextColor(colorBad)
				}
				return s.Attr{}
			}))
		})
		icon(icoSelector, 14, colorFaint)
	})
}

func (w *window) projectMenu(m *ui.Menu) {
	a := w.app
	var archived []projects.Project
	for _, p := range a.state.Peek().Projects {
		if p.Archived {
			archived = append(archived, p)
			continue
		}
		title := p.Name
		if projectWaits(p, a.live.Peek()) {
			title += " · 需要你"
		}
		m.Item(title).Checked(p.ID == w.selected.Peek()).OnClick(func() { w.selectProject(p.ID) })
	}
	m.Separator()
	if id := w.selected.Peek(); id != "" {
		m.Item("在新窗口中打开任务列表").OnClick(func() { a.openTaskListWindow(id) })
	}
	m.Item("新增项目…").OnClick(func() { w.show(createProject, "") })
	if len(archived) > 0 {
		m.Submenu("恢复已归档的项目", func(m *ui.Menu) {
			for _, p := range archived {
				m.Item(p.Name).OnClick(func() {
					if w.leave() {
						w.write("恢复项目", rpc.Request{Op: "archive", Project: p.ID}, func(rpc.Response) { w.selectProject(p.ID) })
					}
				})
			}
		})
	}
}

func projectWaits(p projects.Project, live map[string]rpc.Live) bool {
	return live[p.PrimaryID].State == "needs_you" || slices.ContainsFunc(p.Features, func(f projects.Feature) bool { return groupOf(f, live) == "needs" })
}

// picked washes what is open in this window.
func picked(on func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if on() {
			return s.Of(s.Background(colorPick), s.Hover(s.Background(colorPick)))
		}
		return hoverWash
	})
}

func (w *window) mainRow() {
	lead := func() rpc.Live { return w.app.status(w.project().PrimaryID) }
	press("回到主对话", func() { w.goMain() }, picked(func() bool { return w.page.Get() == mainChat && w.pane.Get().task == "" }),
		s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).Children(func() {
		icon(icoMessage, iconSize, colorInk)
		ui.Text("主对话").Style(typeUIStrong, flex)
		ui.DynamicOn(func() string { return threadMark(lead().State) }, func(state string) {
			if state == "needs" || state == "error" || state == "doing" {
				mark(state, markSize, .25)
			}
		})
	})
}

func (w *window) goMain() {
	if !w.leave() {
		return
	}
	w.page.Set(mainChat)
	w.pane.Set(pane{})
	w.sidebarOpen.Set(false)
}

func (w *window) searchButton(on *ui.Signal[bool]) {
	iconBtn(icoSearch, "搜索", "搜索任务", func() {
		if on.Peek() {
			w.search.Set("")
		}
		on.Set(!on.Peek())
	})
}

func (w *window) searchField(pad s.Attr) {
	hbox(pad, s.NoShrink(true)).Children(func() {
		ui.SearchField(w.search).Placeholder("搜标题和内容").Label("搜索任务").Style(
			flex, typeUI, s.Height(btnH), s.Background(colorSheet), s.Radius(rad8), s.BorderWidth(hair), s.BorderColor(colorRule), s.PlaceholderColor(colorFaint),
		).Focus()
	})
}

// taskList shows every task of a project once, by what it waits for. wide
// gives each its second line, in a window of its own.
func (w *window) taskList(project string, wide bool) {
	a := w.app
	items := ui.NewMemoFunc(func() []item {
		a.minute.Get()
		p, _ := find(a.state.Get(), project)
		return listItems(p, a.live.Get(), strings.TrimSpace(w.search.Get()), a.now(), func(group string) bool {
			return w.groupCollapsed(project, group).Get()
		})
	}, slices.Equal)
	ui.Show(func() bool { return project != "" && len(items.Get()) == 0 }, func() {
		ui.Text(func() string {
			if w.search.Get() != "" {
				return "没有符合的任务。"
			}
			return "还没有任务。跟主对话说目标，它来拆和派。"
		}).Style(typeCaption, s.Padding(sp20, sp20))
	})
	ui.List(items, func(i item) string { return i.id }, func(i item, _ ui.ListRow) {
		if i.head {
			w.groupHead(project, i)
			return
		}
		hbox(s.Width(s.Fill), s.Padding(0, sp10, 1, sp10)).Children(func() { w.taskRow(project, i, wide) })
	}).EstimatedRowHeight(estTaskRowH).TrackScroll(w.scrollState("tasks:"+project)).Style(flex, s.Padding(0, 0, sp16, 0))
}

func (w *window) groupHead(project string, i item) {
	shut := w.groupCollapsed(project, i.group)
	top := sp16
	if i.first {
		top = sp10
	}
	hbox(s.Width(s.Fill), s.Padding(top, sp10, sp2, sp10)).Children(func() {
		press(i.title, func() {
			if strings.TrimSpace(w.search.Peek()) == "" {
				shut.Set(!shut.Peek())
			}
		}, s.Height(sp24), s.Width(s.Fill), s.Padding(0, sp10), s.Gap(sp6)).Children(func() {
			ui.Text(i.title).Style(tx(12, 18, s.Medium, colorFaint), s.NoWrap(true))
			ui.Text(strconv.Itoa(i.count)).Style(tx(12, 18, s.Regular, colorFaint), tabular)
			if i.collapsed {
				icon(icoChevronRight, 13, colorFaint)
			}
		})
	})
}

func (w *window) taskRow(project string, i item, wide bool) {
	open := func() bool { return w.kind == winMain && !w.page.Get().form() && w.pane.Get().task == i.id }
	press(i.title, func() { w.openTask(i.id) }, picked(open),
		s.Width(s.Fill), s.Padding(sp6+1, sp10), s.Gap(sp10), s.Align(s.Start),
	).ContextMenu(func(m *ui.Menu) { w.taskMenu(m, project, i.id) }).Children(func() {
		hbox(s.Height(sp20)).Children(func() { mark(i.mark, markSize, i.part) })
		vbox(flex).Children(func() {
			hbox(s.Gap(sp8)).Children(func() {
				st := typeUIStrong
				if i.group == "done" || i.group == "todo" || i.group == "archived" {
					st = s.Of(typeUI, s.TextColor(colorSoft))
				}
				ui.Text(i.title).Style(st, flex, oneLine).TooltipTruncated()
				ui.Text(i.time).Style(typeMicro, tabular, s.NoShrink(true), s.NoWrap(true), s.TextColor(func() s.Color {
					if open() {
						return colorSoft // Faint is too weak on what is picked.
					}
					return colorFaint
				}))
			})
			if i.group != "needs" && i.mark != "stopped" && !wide {
				return
			}
			// The state shows in words only where the group's title does not
			// say it.
			var spans []ui.Span
			if i.state != "需要你" && i.state != "正在做" && i.state != stageTitle(i.group) {
				spans = append(spans, ui.Span{Text: i.state, Style: s.TextColor(stateInk(i.mark))})
			}
			if i.line != "" {
				if len(spans) > 0 {
					spans = append(spans, ui.Span{Text: " · "})
				}
				spans = append(spans, ui.Span{Text: i.line})
			}
			if len(spans) == 0 {
				return
			}
			lines := 1
			if i.group == "needs" {
				lines = 2
			}
			ui.Spans(spans).Style(typeCaption, s.MaxLines(lines), s.Ellipsis("…"), s.MinWidth(0))
		})
	})
}

// otherProjects keeps the way to the rest short: those that wait for the user
// come first, and all of them are in the menu above.
func (w *window) otherProjects() {
	a := w.app
	type entry struct {
		id, name string
		waits    bool
	}
	hbox(s.Height(48), s.Padding(0, sp12, 0, sp12), s.Gap(sp4), s.NoShrink(true)).Children(func() {
		hbox(flex, s.Overflow(s.Clip)).Children(func() {
			ui.For(func() []entry {
				var out []entry
				live := a.live.Get()
				for _, p := range a.state.Get().Projects {
					if !p.Archived && p.ID != w.selected.Get() {
						out = append(out, entry{p.ID, p.Name, projectWaits(p, live)})
					}
				}
				slices.SortStableFunc(out, func(a, b entry) int {
					return cmp.Compare(map[bool]int{false: 1}[a.waits], map[bool]int{false: 1}[b.waits])
				})
				return out[:min(3, len(out))]
			}, func(e entry) entry { return e }, func(e entry) {
				press(e.name, func() { w.selectProject(e.id) }, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp6), s.MaxWidth(110)).Children(func() {
					if e.waits {
						mark("needs", 13, 0)
					}
					ui.Text(e.name).Style(typeCaption, oneLine)
				})
			})
		})
		ui.Show(a.ready, func() {
			iconBtn(icoPlus, "新增项目", "新增项目", func() { w.show(createProject, "") }).Disabled(a.locked)
			ui.Show(func() bool { return w.project().ID != "" }, func() {
				iconBtn(icoSettings, "项目设置", "项目设置", func() { w.show(settings, "") }).Disabled(a.locked)
			})
		})
	})
}

// listWindow is the task list in a window of its own. A task opens in it.
func (w *window) listWindow(project string) {
	searching := ui.NewSignal(w.search.Peek() != "")
	w.paneBar(sp20, func() {
		ui.Text(func() string { return w.project().Name }).Style(typeUIStrong, oneLine)
		ui.Spacer()
		w.searchButton(searching)
		iconBtn(icoEdit, "手动新建", "手动新建任务", func() { w.show(editTask, "") })
	})
	ui.Show(searching, func() { w.searchField(s.Padding(0, sp12, sp4, sp12)) })
	w.taskList(project, true)
	add := w.app.talk(project, "") // Holds the draft of a new task.
	w.replyBox(add, func() string {
		if w.project().PrimaryID == "" {
			return "先在主对话里说第一句话"
		}
		return "添加任务，由主对话来派"
	}, func() string {
		if id := w.project().PrimaryID; id != "" {
			return w.whyNot(id)
		}
		return "先在主窗口的主对话里说第一句话。"
	}, func(words string) { w.app.talk(project, w.peek().PrimaryID).send(words) }, "添加任务", sp20)
}

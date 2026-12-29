package main

import (
	"fmt"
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
	titleBar(sp20, sp12, func() bool { return true }, func() {
		ui.Spacer()
		if drawer {
			iconBtn(icoSidebar, "关闭侧栏", "关闭侧栏", func() { w.sidebarOpen.Set(false) })
		}
	})
	vbox(s.Padding(sp6, sp10, 0, sp10), s.Gap(sp2), s.NoShrink(true)).Children(func() {
		ui.Show(a.ready, func() {
			w.assistantRow()
			w.inboxRow()
		})
	})
	ui.Show(a.ready, func() {
		ui.ScrollView().Style(flex).Children(func() {
			vbox(s.Padding(sp20, sp10, sp12, sp10), s.Gap(sp2)).Children(func() {
				hbox(s.Height(btnH), s.Padding(0, sp4, 0, sp10)).Children(func() {
					ui.Text("项目").Style(tx(12, 18, s.Medium, colorFaint), flex)
					iconBtn(icoPlus, "新增项目", "新增项目", func() { w.show(createProject, "") }).Disabled(a.locked)
				})
				w.projectList()
			})
		})
	}, func() { ui.Spacer() })
	hline()
	w.connectionBar()
}

func assistantMark(p projects.Project, live map[string]rpc.Live) string {
	if m := projectMark(p, live); m != "" {
		return m
	}
	if threadMark(live[p.PrimaryID].State) == "doing" {
		return "doing"
	}
	return ""
}

func (w *window) assistantRow() {
	a := w.app
	ui.Show(func() bool {
		_, ok := a.state.Get().Home()
		return ok
	}, func() {
		current := func() bool {
			home, ok := a.state.Get().Home()
			return ok && w.page.Get() != allTasks && w.page.Get() != createProject && w.selected.Get() == home.ID
		}
		press("SuperIU 助手", func() {
			if home, ok := a.state.Peek().Home(); ok {
				w.selectProject(home.ID)
			}
		}, picked(current), s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).Children(func() {
			icon(icoMessageCircle, iconSize, colorSoft).Style(s.Dynamic(func() s.Attr {
				if current() {
					return s.TextColor(colorInk)
				}
				return s.TextColor(colorSoft)
			}))
			ui.Text("SuperIU 助手").Style(tx(14, 20, s.Regular, colorInk), flex, oneLine)
			ui.DynamicOn(func() string {
				home, ok := a.state.Get().Home()
				if !ok {
					return ""
				}
				return assistantMark(home, a.live.Get())
			}, func(m string) {
				if m != "" {
					mark(m, markSize, 0)
				}
			})
		})
	})
}

func (w *window) projectList() {
	a := w.app
	activeProjects := func() []projects.Project {
		var pinned, rest []projects.Project
		for _, p := range regularProjects(a.state.Get()) {
			if p.Archived {
				continue
			}
			if p.Pinned {
				pinned = append(pinned, p)
			} else {
				rest = append(rest, p)
			}
		}
		return append(pinned, rest...)
	}
	visibleIDs := func() []string {
		active := activeProjects()
		if len(active) <= 8 || w.sidebarAll.Get() {
			out := make([]string, len(active))
			for i, p := range active {
				out[i] = p.ID
			}
			return out
		}
		live := a.live.Get()
		selected := w.selected.Get()
		var out []string
		for i, p := range active {
			if i < 8 || p.Pinned || p.ID == selected || projectMark(p, live) != "" {
				out = append(out, p.ID)
			}
		}
		return out
	}
	archivedIDs := func() []string {
		var out []string
		for _, p := range regularProjects(a.state.Get()) {
			if p.Archived {
				out = append(out, p.ID)
			}
		}
		return out
	}

	ui.For(visibleIDs, func(id string) string { return id }, func(id string) {
		w.projectRow(id)
	})
	ui.Show(func() bool {
		return len(visibleIDs()) < len(activeProjects()) || w.sidebarAll.Get()
	}, func() {
		label := func() string {
			if w.sidebarAll.Get() {
				return "收起"
			}
			return "显示全部"
		}
		press("显示全部", func() { w.sidebarAll.Set(!w.sidebarAll.Peek()) }, hoverWash, s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
			Label(label).Children(func() {
			ui.Box().Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
			ui.Text(label).Style(tx(13, 20, s.Regular, colorSoft), oneLine)
		})
	})
	ui.Show(func() bool { return len(archivedIDs()) > 0 }, func() {
		label := func() string { return fmt.Sprintf("已归档 %d", len(archivedIDs())) }
		press("已归档", func() { w.archivedOpen.Set(!w.archivedOpen.Peek()) }, hoverWash, s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
			Label(label).Children(func() {
			hbox(s.Width(iconSize), s.Height(iconSize), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				turn(w.archivedOpen.Get, 13)
			})
			ui.Text(label).Style(tx(13, 20, s.Regular, colorSoft), tabular, oneLine)
		})
		ui.Show(w.archivedOpen, func() {
			ui.For(archivedIDs, func(id string) string { return id }, func(id string) {
				name := func() string {
					p, _ := findAny(a.state.Get(), id)
					return p.Name
				}
				press("恢复项目", func() {
					if w.leave() {
						w.write("恢复项目", rpc.Request{Op: "archive", Project: id}, func(rpc.Response) { w.selectProject(id) })
					}
				}, hoverWash, s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
					Label(name).Tooltip("恢复项目").Children(func() {
					icon(icoFolder, iconSize, colorFaint)
					ui.Text(name).Style(tx(14, 20, s.Regular, colorSoft), flex, oneLine).TooltipTruncated()
				})
			})
		})
	})
}

func (w *window) projectRow(id string) {
	a := w.app
	current := func() bool {
		return w.page.Get() != allTasks && w.page.Get() != createProject && w.selected.Get() == id
	}
	name := func() string {
		p, _ := find(a.state.Get(), id)
		return p.Name
	}
	press(id, func() { w.selectProject(id) }, picked(current), s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
		Label(name).
		ContextMenu(func(m *ui.Menu) {
			if _, ok := a.state.Peek().Home(); ok {
				p, _ := find(a.state.Peek(), id)
				label := "置顶"
				if p.Pinned {
					label = "取消置顶"
				}
				m.Item(label).OnClick(func() {
					w.write(label, rpc.Request{Op: "pin", Project: id, Pinned: !p.Pinned}, nil)
				})
			}
			m.Item("在新窗口中打开任务列表").OnClick(func() { a.openTaskListWindow(id) })
			m.Item("项目设置").OnClick(func() {
				if !w.leave() {
					return
				}
				if w.selected.Peek() != id {
					w.selected.Set(id)
					w.pane.Set(pane{})
				}
				w.show(settings, "")
			})
		}).Children(func() {
		icon(icoFolder, iconSize, colorSoft).Style(s.Dynamic(func() s.Attr {
			if current() {
				return s.TextColor(colorInk)
			}
			return s.TextColor(colorSoft)
		}))
		ui.Text(name).Style(tx(14, 20, s.Regular, colorInk), flex, oneLine).TooltipTruncated()
		ui.Show(func() bool {
			p, ok := find(a.state.Get(), id)
			return ok && p.Pinned
		}, func() {
			icon(icoPin, 13, colorFaint)
		})
		ui.DynamicOn(func() string {
			p, ok := find(a.state.Get(), id)
			if !ok {
				return ""
			}
			return projectMark(p, a.live.Get())
		}, func(m string) {
			if m != "" {
				mark(m, markSize, 0)
			}
		})
	})
}

func (w *window) connectionBar() {
	a := w.app
	hbox(s.Height(40), s.Padding(0, sp10, 0, sp16), s.Gap(sp8), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			switch {
			case a.offline.Get():
				return "dev · 已断开"
			case a.ready.Get():
				return "dev · 已连接"
			}
			return "dev · 连接中"
		}).Style(typeCaption, flex, oneLine, s.Dynamic(func() s.Attr {
			if a.offline.Get() {
				return s.TextColor(colorBad)
			}
			return s.TextColor(colorSoft)
		}))
		open := ui.NewSignal(false)
		btn := iconBtn(icoSettings, "设置", "设置", func() { open.Set(!open.Peek()) })
		ui.Popover(btn, open, func(panel ui.Element) {
			panel.Style(sheet, s.Radius(rad12), s.Padding(sp6), s.Width(settingsPopoverW), s.Shadow(s.BoxShadow{}))
			hbox(s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp8)).Children(func() {
				ui.Text("agent 图标").Style(typeUI, flex, oneLine)
				segVal := ui.NewSignal(0)
				if a.agentColor.Peek() {
					segVal.Set(1)
				}
				ui.Watch(a.agentColor.Get, func(on, _ bool) {
					want := 0
					if on {
						want = 1
					}
					if segVal.Peek() != want {
						segVal.Set(want)
					}
				})
				ui.Watch(segVal.Get, func(v, prev int) {
					if v == prev {
						return
					}
					want := v == 1
					if a.agentColor.Peek() != want {
						a.setAgentColor(want, w.problem)
					}
				})
				seg := ui.Segmented(segVal, "单色", "彩色")
				for i := range 2 {
					idx := i
					seg.Choice(i).Style(
						s.Shadow(s.BoxShadow{}), s.Radius(rad8), s.BorderWidth(0),
						s.Height(iconBtnSize-sp4), s.Padding(0, sp10),
						typeCaption,
						s.Dynamic(func() s.Attr {
							if segVal.Get() == idx {
								return s.Of(s.Background(colorPick), s.TextColor(colorInk))
							}
							return s.Of(s.Background(s.Transparent), s.TextColor(colorSoft))
						}),
					)
				}
				seg.Label("agent 图标").Style(s.Background(colorWash), s.Radius(rad8), s.Padding(sp2), s.BorderWidth(0), s.Shadow(s.BoxShadow{}))
			})
		}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: sp12})
	})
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

// taskListPane is the project's task list in the main window's right task pane.
func (w *window) taskListPane(project string) {
	a := w.app
	searching := ui.NewSignal(w.search.Peek() != "")
	w.paneBar(sp20, func() {
		ui.Text("任务").Style(typeUIStrong, oneLine)
		ui.Spacer()
		w.searchButton(searching)
		iconBtn(icoEdit, "手动新建", "手动新建任务", func() { w.show(editTask, "") }).Disabled(func() bool { return w.project().ID == "" })
		iconBtn(icoWindow, "在新窗口中打开", "在新窗口中打开", func() { a.openTaskListWindow(project) })
		iconBtn(icoClose, "收起任务栏", "收起任务栏", func() { w.closeTaskPane() })
	})
	ui.Show(searching, func() { w.searchField(s.Padding(0, sp12, sp4, sp12)) })
	w.taskList(project, true)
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

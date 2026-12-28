package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const longPath = 44

// taskCache holds the last fetched details of one task, shared by all windows.
type taskCache struct {
	data           *ui.Signal[*rpc.Task]
	reading, again bool
}

// item is one line of the task list, or the title of a group.
type item struct {
	id, title, group  string
	shape             string
	state, line, time string
	head              bool
	firstHead         bool
	lastInGroup       bool
	collapsed         bool
	count             int
	thread            string
	urgent            bool
}

var (
	groups       = []struct{ key, title string }{{"needs", "需要你"}, {"doing", "进行中"}, {"review", "待验收"}, {"todo", "待开始"}, {"done", "已完成"}, {"archived", "已归档"}}
	primaryTabs  = []struct{ key, title string }{{"", "全部"}, {"needs", "需要你"}, {"review", "待验收"}}
	overflowTabs = []struct{ key, title string }{{"doing", "进行中"}, {"todo", "待开始"}, {"done", "已完成"}, {"archived", "已归档"}}
)

func groupOf(f projects.Feature, live map[string]rpc.Live) string {
	switch {
	case f.Archived:
		return "archived"
	case f.Status != "done" && urgent(f, live):
		return "needs"
	}
	return f.Status
}

// shapeOf picks the custom-drawn status shape for a task.
func shapeOf(f projects.Feature, live map[string]rpc.Live) string {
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
	case f.Status == "review":
		return "review"
	case f.Status == "todo":
		return "todo"
	}
	v := live[lastThread(f).ID]
	if v.State == "error" || v.State == "ended" {
		return "stopped"
	}
	return "doing"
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

func listItems(p projects.Project, live map[string]rpc.Live, query, filter string, now time.Time, collapsed func(group string) bool) []item {
	byGroup := map[string][]item{}
	for _, f := range p.Features {
		g := groupOf(f, live)
		state, line := describe(f, live)
		if query != "" && !strings.Contains(strings.ToLower(f.Title+"\n"+f.Notes+"\n"+line), strings.ToLower(query)) {
			continue
		}
		byGroup[g] = append(byGroup[g], item{
			id: f.ID, title: f.Title, group: g, shape: shapeOf(f, live),
			state: state, line: line, time: ago(now, f.UpdatedAt),
			thread: lastThread(f).ID, urgent: g == "needs",
		})
	}
	expandAll := query != "" || filter != ""
	var out []item
	firstHead := true
	for _, g := range groups {
		list := byGroup[g.key]
		if len(list) == 0 || filter != "" && filter != g.key || filter == "" && g.key == "archived" {
			continue
		}
		slices.Reverse(list) // Newest first.
		list[len(list)-1].lastInGroup = true
		isCollapsed := !expandAll && collapsed != nil && collapsed(g.key)
		out = append(out, item{
			id: "group:" + g.key, group: g.key, title: g.title,
			head: true, firstHead: firstHead, collapsed: isCollapsed, count: len(list),
		})
		firstHead = false
		if !isCollapsed {
			out = append(out, list...)
		}
	}
	return out
}

func (w *window) taskList(project string) {
	a := w.app
	searching := ui.NewSignal(w.search.Peek() != "")

	// Top bar (height 52): title + search, manual new, more (with open in new window).
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp12, 0, sp16), s.Gap(sp4), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
	).Children(func() {
		ui.Text("任务").Style(typeHeading, flex, s.NoWrap(true))
		iconBtn(icoSearch, "搜索", "搜索任务", func() {
			if searching.Peek() {
				w.search.Set("")
			}
			searching.Set(!searching.Peek())
		})
		iconBtn(icoPlus, "手动新建", "手动新建任务", func() { w.show(editTask, "") })
		if w.kind == winMain {
			iconBtn(icoEllipsis, "任务菜单", "更多", nil).Menu(func(m *ui.Menu) {
				m.Item("在新窗口中打开").OnClick(func() { a.openTaskListWindow(project) })
			})
			ui.Show(w.narrow, func() {
				iconBtn(icoClose, "关闭任务栏", "返回对话", func() { w.tasksOpen.Set(false) })
			})
		}
	})

	// Tabs (height 24): 全部, 需要你, 待验收 + overflow filter icon for the rest.
	ui.Row().Style(s.Padding(sp12, sp16, sp8, sp16), s.Gap(sp4), s.Align(s.Center)).Children(func() {
		for _, tab := range primaryTabs {
			active := func() bool { return w.filter.Get() == tab.key }
			ui.Button(tab.title).OnClick(func() { w.filter.Set(tab.key) }).Style(
				motion(hoverTransition),
				s.Height(tabH), s.Padding(0, sp12), s.Radius(radFull), s.BorderWidth(0),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if active() {
						return s.Of(
							typeUIStrong, s.FontSize(fontCaption), s.LineHeight(lhCaption),
							s.Background(colorSelected),
							s.Hover(s.Background(hoverOn(colorSelected))),
							s.Pressed(s.Background(pressOn(colorSelected))),
						)
					}
					return s.Of(
						typeCaption,
						s.Background(s.Transparent),
						s.Hover(s.Background(colorHoverOverlay), s.TextColor(colorText)),
						s.Pressed(s.Background(colorPressOverlay), s.TextColor(colorText)),
					)
				}),
			)
		}
		ui.Spacer()
		overflowActive := func() string {
			cur := w.filter.Get()
			for _, g := range overflowTabs {
				if g.key == cur {
					return g.title
				}
			}
			return ""
		}
		ui.Button("").Label("更多筛选").Tooltip("筛选其他分组").Menu(func(m *ui.Menu) {
			for _, g := range overflowTabs {
				m.Item(g.title).Checked(w.filter.Peek() == g.key).OnClick(func() {
					if w.filter.Peek() == g.key {
						w.filter.Set("")
						return
					}
					w.filter.Set(g.key)
				})
			}
		}).Style(
			motion(hoverTransition),
			s.Height(iconBtnSize), s.MinWidth(iconBtnSize), s.Padding(0, sp8),
			s.Gap(sp4), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(rad8), s.BorderWidth(0), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if overflowActive() != "" {
					return s.Of(
						typeUIStrong, s.FontSize(fontCaption), s.LineHeight(lhCaption),
						s.Background(colorSelected),
						s.Hover(s.Background(hoverOn(colorSelected))),
						s.Pressed(s.Background(pressOn(colorSelected))),
					)
				}
				return s.Of(
					typeCaption,
					s.Background(s.Transparent),
					s.Hover(s.Background(colorHoverOverlay), s.TextColor(colorText)),
					s.Pressed(s.Background(colorPressOverlay), s.TextColor(colorText)),
				)
			}),
		).Children(func() {
			glyph(icoFilter)
			ui.Show(func() bool { return overflowActive() != "" }, func() {
				ui.Text(overflowActive).Style(s.NoWrap(true))
			})
		})
	})

	ui.Show(searching, func() {
		ui.Row().Style(s.Padding(0, sp16, sp8, sp16)).Children(func() {
			sf := ui.SearchField(w.search).Placeholder("搜标题和内容").Label("搜索任务").Style(
				flex, s.Height(composerMinH), s.Background(colorRaised), s.Radius(rad12),
				s.BorderWidth(1), s.BorderColor(colorBorder),
			)
			sf.Focus()
		})
	})

	// Single-line quick add task input.
	add := a.talk(project, "") // Holds the draft of a new task.
	var field *ui.TextInputElement
	submit := func() {
		text := strings.TrimSpace(add.draft.Peek())
		lead := w.peek().PrimaryID
		if text == "" || lead == "" || w.whyNot(lead) != "" || field.Composing() {
			return
		}
		add.draft.Set("")
		a.talk(project, lead).send(text)
	}
	ui.Row().Style(s.Padding(sp4, sp16, sp12, sp16)).Children(func() {
		field = ui.TextInput(add.draft).OnSubmit(submit).Placeholder(func() string {
			if w.project().PrimaryID == "" {
				return "先在主对话里说第一句话"
			}
			return "添加任务，由主对话来派"
		})
		field.Label("添加任务").Style(
			flex, typeUI, s.Height(composerMinH), s.Background(colorRaised), s.Radius(radFull),
			s.Padding(0, sp16), s.BorderWidth(1), s.BorderColor(colorBorder),
		)
	})

	items := ui.NewMemoFunc(func() []item {
		a.minute.Get()
		q := strings.TrimSpace(w.search.Get())
		f := w.filter.Get()
		return listItems(w.project(), a.live.Get(), q, f, a.now(), func(group string) bool {
			return w.groupCollapsed(project, group).Get()
		})
	}, slices.Equal)
	ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
		ui.Text(func() string {
			if w.search.Get() != "" || w.filter.Get() != "" {
				return "没有符合的任务。"
			}
			return "还没有任务。跟主对话说目标，它来拆和派。"
		}).Style(typeCaption, s.Padding(sp12, sp16))
	})
	ui.List(items, func(i item) string { return i.id }, func(i item, _ ui.ListRow) {
		if i.head {
			top := sp4
			if !i.firstHead {
				// Last task button pad (8) + outer top (16) + header text inset ((28-16)/2=6) = 30px text-to-text (~32px visual).
				top = sp16
			}
			// Outer pad 8 + button inner pad 8 puts group text on the 16px pane grid while hover extends 8px outward.
			ui.Row().Style(s.Width(s.Fill), s.Padding(top, sp8, 0, sp8)).Children(func() {
				w.groupHeader(project, i)
			})
			return
		}
		// Between tasks in a group: button pad bottom (8) + outer bottom (8) + next button pad top (8) = 24px text-to-text.
		bottom := sp8
		if i.lastInGroup {
			bottom = 0
		}
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sp8, bottom, sp8)).Children(func() {
			w.taskRow(project, i, func() { w.openTask(i.id) })
		})
	}).EstimatedRowHeight(estTaskRowH).TrackScroll(w.scrollState("tasks:" + project)).Style(flex)
}

func (w *window) groupHeader(project string, i item) {
	col := w.groupCollapsed(project, i.group)
	ui.Button("").Label(i.title).OnClick(func() {
		if strings.TrimSpace(w.search.Peek()) != "" || w.filter.Peek() != "" {
			return
		}
		col.Set(!col.Peek())
	}).Style(
		quiet, motion(hoverTransition),
		s.Width(s.Fill), s.Height(navRowH),
		s.Padding(0, sp8), s.Gap(sp8), s.Align(s.Center), s.Justify(s.Start),
	).Children(func() {
		ui.Text(fmt.Sprintf("%s  %d", i.title, i.count)).Style(typeMicro, tabular, flex, s.NoWrap(true))
		glyph(icoChevronRight).Style(
			s.TextColor(colorMuted),
			motion(drawerTransition),
			s.Dynamic(func() s.Attr {
				if !i.collapsed {
					return s.Rotate(90)
				}
				return s.Attr{}
			}),
		)
	})
}

func (w *window) taskRow(project string, i item, open func()) {
	var page *ui.Signal[*rpc.Task]
	if i.group == "review" {
		page = w.taskData(project, i.id)
	}
	hasPreview := func() bool {
		if page == nil {
			return false
		}
		t := page.Get()
		return t != nil && len(t.Outputs) > 0
	}
	ui.Button("").Label(i.title).OnClick(open).ContextMenu(func(m *ui.Menu) {
		w.taskMenu(m, project, i.id)
	}).Style(
		quiet, motion(hoverTransition),
		s.Width(s.Fill), s.Justify(s.Start),
		s.Padding(sp8), s.Radius(rad12), s.MinWidth(0),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(sp12), s.Align(s.Stretch), s.MinWidth(0)).Children(func() {
			// Left column: 16px status shape + optional 1px vertical connector to review preview.
			ui.Column().Style(s.Width(iconSize), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Height(sp20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					statusShape(i.shape)
				})
				if i.group == "review" {
					ui.Show(hasPreview, func() {
						ui.Box().Style(flex, s.Width(1), s.Background(colorBorder), s.Margin(sp4, 0, 0, 0))
					})
				}
			})
			// Right column: title + full time, colored state + status line, review preview.
			ui.Column().Style(flex, s.Gap(sp4), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(i.title).Style(typeUIStrong, flex, s.MaxLines(1), s.Ellipsis("…")).TooltipTruncated()
					if i.time != "" {
						ui.Text(i.time).Style(typeCaption, tabular, s.NoShrink(true), s.NoWrap(true))
					}
				})
				maxL := 1
				if i.urgent {
					maxL = 2
				}
				spans := []ui.Span{{Text: i.state, Style: s.TextColor(statusColor(i.shape))}}
				if i.line != "" {
					spans = append(spans, ui.Span{Text: " · " + i.line, Style: s.TextColor(colorMuted)})
				}
				ui.Spans(spans).Style(typeCaption, s.MaxLines(maxL), s.Ellipsis("…"), s.MinWidth(0))
				if i.group == "review" {
					w.smallPreview(page)
				}
			})
		})
	})
}

// smallPreview renders a 160x90 preview card for a review task's first output
// using data already carried by the task RPC (no extra requests).
func (w *window) smallPreview(page *ui.Signal[*rpc.Task]) {
	ui.Show(func() bool { t := page.Get(); return t != nil && len(t.Outputs) > 0 }, func() {
		ui.Column().Style(
			s.Margin(sp8, 0, 0, 0),
			s.Width(previewW), s.Height(previewH),
			s.Padding(sp8), s.Gap(sp4),
			s.Radius(rad12), s.BorderWidth(1), s.BorderColor(colorBorder),
			s.Background(colorBg), s.Overflow(s.Clip),
		).Children(func() {
			ui.DynamicOn(func() string {
				t := page.Get()
				if t == nil || len(t.Outputs) == 0 {
					return ""
				}
				return t.Outputs[0].Kind
			}, func(kind string) {
				if kind == "image" {
					ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Gap(sp4)).Children(func() {
						glyph(icoImage).Style(s.TextColor(colorMuted))
						ui.Text(func() string {
							t := page.Get()
							if t == nil || len(t.Outputs) == 0 {
								return ""
							}
							return outputName(t.Outputs[0])
						}).Style(typeMicro, s.NoWrap(true), s.MaxLines(1))
					})
					return
				}
				ui.Text(func() string {
					t := page.Get()
					if t == nil || len(t.Outputs) == 0 {
						return ""
					}
					if n := len(t.Outputs); n > 1 {
						return fmt.Sprintf("%s 等 %d 项", outputName(t.Outputs[0]), n)
					}
					return outputName(t.Outputs[0])
				}).Style(typeMicro, tabular, s.NoWrap(true), s.MaxLines(1))
				ui.Show(func() bool {
					t := page.Get()
					return t != nil && len(t.Outputs) > 0 && t.Outputs[0].Preview != ""
				}, func() {
					ui.Text(func() string {
						t := page.Get()
						if t == nil || len(t.Outputs) == 0 {
							return ""
						}
						return t.Outputs[0].Preview
					}).Style(typeMonoCaption, s.TextColor(colorMuted), s.MaxLines(3))
				})
			})
		})
	})
}

func outputName(o rpc.Output) string {
	if o.Kind == "link" {
		parts := strings.Split(o.Path, "/")
		return "PR #" + parts[len(parts)-1]
	}
	if r := []rune(o.Path); len(r) > longPath {
		return "…" + string(r[len(r)-longPath:])
	}
	return o.Path
}

func (a *app) taskCache(project, id string) *taskCache {
	key := project + "/" + id
	if a.pages[key] == nil {
		a.pages[key] = &taskCache{data: ui.NewSignal[*rpc.Task](nil)}
	}
	return a.pages[key]
}

func (a *app) fetchTask(project, id string) {
	tc := a.taskCache(project, id)
	if tc.reading {
		tc.again = true
		return
	}
	tc.reading = true
	a.call(rpc.Request{Op: "task", Project: project, Feature: id}, func(res rpc.Response, err error) {
		tc.reading = false
		if err == nil && res.Task != nil {
			tc.data.Set(res.Task)
		}
		if tc.again {
			tc.again = false
			a.fetchTask(project, id)
		}
	})
}

// taskData keeps the last known contents of a task's page, so that opening it
// again shows them at once. It reads again when a thread of it moves.
func (w *window) taskData(project, id string) *ui.Signal[*rpc.Task] {
	a := w.app
	tc := a.taskCache(project, id)
	alive := true
	ui.OnCleanup(func() { alive = false })
	ui.Watch(func() string {
		f, _ := taskOf(w.project(), id)
		var b strings.Builder
		for _, t := range f.Threads {
			// While a thread works, its files change all the time. Every step
			// is often enough.
			v := a.status(t.ID)
			fmt.Fprint(&b, t.ID, v.State, v.Since, v.Step, ";")
		}
		return b.String()
	}, func(string, string) { a.fetchTask(project, id) })
	w.ctx.Post(func() {
		if alive {
			a.fetchTask(project, id)
		}
	})
	return tc.data
}

// neighbour is the task before or after id in this window's list order.
func (w *window) neighbour(id string, step int) string {
	var ids []string
	for _, i := range listItems(w.project(), w.app.live.Get(), strings.TrimSpace(w.search.Get()), w.filter.Get(), w.app.now(), nil) {
		if !i.head {
			ids = append(ids, i.id)
		}
	}
	if at := slices.Index(ids, id); at >= 0 && at+step >= 0 && at+step < len(ids) {
		return ids[at+step]
	}
	return ""
}

func (w *window) backButton(text, label, tip string) {
	ui.Button("").Label(label).Tooltip(tip).OnClick(w.back).Style(
		quiet, motion(hoverTransition),
		s.Height(iconBtnSize), s.Padding(0, sp8, 0, sp4), s.Gap(sp4),
		s.Align(s.Center), s.NoShrink(true),
		s.TextColor(colorMuted),
		s.Hover(s.Background(colorHoverOverlay), s.TextColor(colorText)),
		s.Pressed(s.Background(colorPressOverlay), s.TextColor(colorText)),
	).Children(func() {
		glyph(icoChevronLeft)
		ui.Text(text).Style(typeUI, s.NoWrap(true))
	})
}

func (w *window) taskPage(project, id string) {
	a := w.app
	feature := func() projects.Feature { f, _ := taskOf(w.project(), id); return f }
	exists := func() bool { _, ok := taskOf(w.project(), id); return ok }
	// Which thread the page is about: one that waits, else the newest.
	about := ui.NewMemo(func() string {
		f := feature()
		live := a.live.Get()
		for _, t := range f.Threads {
			if live[t.ID].State == "needs_you" {
				return t.ID
			}
		}
		for _, t := range f.Threads {
			if threadUrgent(live[t.ID]) {
				return t.ID
			}
		}
		return lastThread(f).ID
	})
	data := w.taskData(project, id)

	// Top bar (height 52).
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp12), s.Gap(sp4), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
	).Children(func() {
		if w.kind != winTask {
			w.backButton("任务", "返回任务列表", "返回任务列表")
			ui.Spacer()
			iconBtn(icoChevronLeft, "上一条", "上一条任务", func() {
				if next := w.neighbour(id, -1); next != "" {
					w.openTask(next)
				}
			}).Disabled(func() bool { return w.neighbour(id, -1) == "" })
			iconBtn(icoChevronRight, "下一条", "下一条任务", func() {
				if next := w.neighbour(id, 1); next != "" {
					w.openTask(next)
				}
			}).Disabled(func() bool { return w.neighbour(id, 1) == "" })
		} else {
			ui.Text(func() string { return w.project().Name }).Style(typeCaption, flex, s.NoWrap(true))
		}
		iconBtn(icoEllipsis, "更多", "更多操作", nil).Menu(func(m *ui.Menu) { w.taskMenu(m, project, id) })
		if w.kind == winMain {
			ui.Show(w.narrow, func() {
				iconBtn(icoClose, "关闭任务栏", "返回对话", func() { w.tasksOpen.Set(false) })
			})
		}
	})

	ui.Show(exists, func() {
		ui.Show(func() bool { return feature().Archived }, func() {
			ui.Row().Style(
				s.Gap(sp12), s.Align(s.Center), s.Padding(sp8, sp16),
				s.Background(colorSidebar), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
			).Children(func() {
				ui.Text("这条任务已归档，会话已关闭。").Style(typeUI, flex)
				ui.Button("取消归档").Disabled(a.locked).OnClick(func() {
					w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: id}, nil)
				})
			})
		})
		ui.ScrollView().Style(flex, s.Padding(sp16), s.Gap(sp16), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Gap(sp8)).Children(func() {
				ui.Text(func() string { return feature().Title }).Selectable().Style(typeHeading)
				ui.Text(func() string {
					if t := data.Get(); t != nil && t.Summary != "" {
						return t.Summary
					}
					f := feature()
					if reply := a.status(lastThread(f).ID).Reply; reply != "" {
						return firstLine(reply)
					}
					return firstLine(f.Notes)
				}).Selectable().Style(typeBody)
			})
			ui.DynamicOn(about.Get, func(thread string) {
				if thread == "" {
					w.assign(project, id)
					return
				}
				w.threadPart(project, id, thread, data)
			})
		})
		ui.DynamicOn(about.Get, func(thread string) {
			if thread == "" {
				return
			}
			t := a.talk(project, thread)
			ui.Column().Style(s.Padding(sp8, sp16, sp16, sp16), s.Gap(sp8)).Children(func() {
				ui.Show(func() bool { return len(t.bubbles.Get()) > 0 }, func() {
					ui.For(t.bubbles, func(b bubble) string { return b.id }, func(b bubble) {
						w.row(t, row{key: "bubble:" + b.id, kind: "pending", item: b.id, text: b.text, title: b.state, thread: thread}, nil)
					})
				})
				ui.Show(func() bool { return feature().Status == "review" || a.status(thread).State == "ended" }, func() {
					ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
						ui.Show(func() bool { return a.status(thread).State == "ended" }, func() {
							ui.Button("恢复").Disabled(a.locked).OnClick(func() {
								w.write("恢复会话", rpc.Request{Op: "revive", Project: project, Thread: thread}, nil)
							})
						})
						ui.Show(func() bool { return feature().Status == "review" }, func() {
							ui.Button("标为已完成").Disabled(a.locked).OnClick(func() { w.setStatus(project, id, "done") })
						})
					})
				})
				w.composer(t, func() string {
					if f := feature(); f.Status == "review" || f.Status == "done" {
						return "不满意就写一句，退回给原线程"
					}
					return "直接跟这条线程说"
				}, func() string { return w.whyNot(thread) }, t.say, false)
			})
			// The conversation is read here too, so that a sent message settles.
			w.follow(t)
			// Opening the page counts as having looked at the result.
			ui.Watch(func() bool { return a.status(thread).State == "done" && w.ctx.WindowActive().Get() }, func(done, _ bool) {
				if done {
					a.seen(project, thread)
				}
			})
			w.ctx.Post(func() {
				if !w.closed && a.live.Peek()[thread].State == "done" && w.ctx.WindowActive().Peek() {
					a.seen(project, thread)
				}
			})
		})
	}, func() {
		w.goneNotice("这条任务已经不在了。", "", nil)
	})
}

func (a *app) seen(project, thread string) {
	a.call(rpc.Request{Op: "seen", Project: project, Thread: thread}, func(rpc.Response, error) {})
}

func (w *window) setStatus(project, id, status string) {
	w.write("更新阶段", rpc.Request{Op: "setStatus", Project: project, Feature: id, Status: status}, nil)
}

func (w *window) taskMenu(m *ui.Menu, project, id string) {
	m.Item("在新窗口中打开").OnClick(func() { w.app.openTaskWindow(project, id) })
	m.Separator()
	f, _ := taskOf(w.peek(), id)
	for _, st := range stages {
		m.Item(st.title).Checked(f.Status == st.key).OnClick(func() { w.setStatus(project, id, st.key) })
	}
	m.Separator()
	m.Item("编辑标题和说明").OnClick(func() { w.show(editTask, id) })
	if t := lastThread(f); t.ID != "" {
		m.Item("设为主对话").OnClick(func() {
			w.write("设为主对话", rpc.Request{Op: "setPrimary", Project: project, Thread: t.ID}, nil)
		})
		m.Item("再派一条线程").OnClick(func() {
			w.pick(project + "/" + id).open.Set(true)
			if w.pane.Peek().task != id {
				w.openTask(id)
			}
		})
	}
	m.Separator()
	if f.Archived {
		m.Item("取消归档").OnClick(func() {
			w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: id}, nil)
		})
	} else {
		m.Item("归档，并关掉它的会话").OnClick(func() {
			w.write("归档任务", rpc.Request{Op: "archiveFeature", Project: project, Feature: id, Archived: true}, func(rpc.Response) {
				if w.kind != winTask {
					w.pane.Set(pane{})
				}
			})
		})
	}
}

// assign starts a thread by hand, for a task that the user wrote down.
func (w *window) assign(project, id string) {
	p := w.pick(project + "/" + id)
	ui.Column().Style(s.Gap(sp12), s.Padding(sp12), s.Radius(rad12), s.BorderWidth(1), s.BorderColor(colorBorder), s.Background(colorBg)).Children(func() {
		ui.Text("交给谁做").Style(typeUIStrong)
		p.fields()
		only := ui.NewSignal(false)
		ui.Checkbox(only, "只查不改，用项目目录")
		ui.PrimaryButton("开始").Disabled(w.app.locked).OnClick(func() {
			q := p.request("start", project)
			q.Feature, q.ReadOnly = id, only.Peek()
			w.write("启动 "+agentNames[q.Agent], q, func(rpc.Response) { p.open.Set(false) })
		})
	})
}

func (w *window) threadPart(project, id, thread string, data *ui.Signal[*rpc.Task]) {
	a := w.app
	t := threadOf(w.peek(), thread)
	ui.Column().Style(s.Gap(sp4)).Children(func() {
		ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() string {
				v := a.status(thread)
				switch v.State {
				case "needs_you":
					return "needs"
				case "working", "starting":
					return "doing"
				case "done":
					return "done"
				case "error", "ended":
					return "stopped"
				default:
					return "todo"
				}
			}, func(shape string) {
				statusShape(shape)
			})
			ui.Text(func() string { return pageStateText(a.status(thread)) }).Style(typeUIStrong, flex, s.NoWrap(true))
		})
		ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Text(fmt.Sprintf("#%d · %s", t.N, engineText(t))).Style(typeCaption, tabular, flex, s.NoWrap(true))
			ui.Button("").Label("打开对话").Tooltip("打开完整对话").OnClick(func() {
				w.pane.Set(pane{task: id, thread: thread, talking: true})
			}).Style(
				quiet, motion(hoverTransition),
				s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp4), s.Align(s.Center),
				s.BorderWidth(1), s.BorderColor(colorBorder),
			).Children(func() {
				glyph(icoMessage)
				ui.Text("打开对话").Style(typeCaption, s.TextColor(colorText), s.NoWrap(true))
			})
		})
	})
	w.askCard(project, thread, func() {
		w.terminal(project, thread).Set(true)
		w.pane.Set(pane{task: id, thread: thread, talking: true})
	})
	w.queueNotes(project, thread)
	w.steps(thread)
	ui.Show(func() bool { t := data.Get(); return t != nil && len(t.Outputs) > 0 }, func() {
		ui.Column().Style(s.Gap(sp8)).Children(func() {
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
				ui.Text("产出").Style(typeUIStrong, flex)
				ui.Show(func() bool { t := data.Get(); return t != nil && t.Dirty }, func() { ui.Text("有改动还没提交").Style(typeCaption) })
			})
			ui.Column().Style(s.Gap(sp8)).Children(func() {
				ui.For(func() []rpc.Output {
					if t := data.Get(); t != nil {
						return t.Outputs
					}
					return nil
				}, func(o rpc.Output) string { return o.Thread + "/" + o.Path }, func(o rpc.Output) { w.outputCard(id, o) })
			})
		})
	})
	ui.Show(func() bool { return a.status(thread).Reply != "" }, func() {
		ui.Column().Style(s.Gap(sp8)).Children(func() {
			ui.Text("最近回报").Style(typeUIStrong)
			ui.DynamicOn(func() string { return a.status(thread).Reply }, func(reply string) { markdown.View(reply, &prose) })
		})
	})
	others := func() []projects.Thread {
		f, _ := taskOf(w.project(), id)
		return slices.DeleteFunc(slices.Clone(f.Threads), func(o projects.Thread) bool { return o.ID == thread })
	}
	ui.Show(func() bool { return len(others()) > 0 }, func() {
		ui.Column().Style(s.Gap(sp4)).Children(func() {
			ui.Text("这条任务的其他线程").Style(typeUIStrong)
			ui.For(others, func(o projects.Thread) string { return o.ID }, func(o projects.Thread) {
				ui.Button("").Label(fmt.Sprintf("线程 #%d", o.N)).OnClick(func() {
					w.pane.Set(pane{task: id, thread: o.ID, talking: true})
				}).Style(quiet, motion(hoverTransition), s.Height(navRowH), s.Padding(0, sp8), s.Justify(s.Start), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { return fmt.Sprintf("#%d · %s · %s", o.N, engineText(o), stateText(a.status(o.ID))) }).Style(typeUI, tabular, s.NoWrap(true), s.MinWidth(0))
				})
			})
		})
	})
	ui.Show(w.pick(project+"/"+id).open, func() { w.assign(project, id) })
}

// queueNotes shows messages that superiud still holds for a thread.
func (w *window) queueNotes(project, thread string) {
	a := w.app
	t := a.talk(project, thread)
	ui.For(func() []row {
		return waitingRows(thread, nil, a.status(thread).Queue, w.project().Reports)
	}, func(r row) string { return r.key + r.title }, func(r row) { w.row(t, r, nil) })
}

// steps is the agent's own checklist. Finished ones fold away, and without a
// checklist only the current action shows.
func (w *window) steps(thread string) {
	a := w.app
	type key struct {
		id   int
		todo harness.Todo
	}
	list := func(done bool) []key {
		var out []key
		for i, t := range a.status(thread).Todos {
			if (t.State == "done") == done {
				out = append(out, key{i, t})
			}
		}
		return out
	}
	ui.Show(func() bool { return len(a.status(thread).Todos) > 0 }, func() {
		early := ui.NewSignal(false)
		ui.Column().Style(s.Gap(sp8)).Children(func() {
			ui.Text("步骤").Style(typeUIStrong)
			line := func(k key) {
				shape := "todo"
				switch k.todo.State {
				case "done":
					shape = "done"
				case "working":
					shape = "doing"
				}
				ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					statusShape(shape)
					text := ui.Text(k.todo.Text).Style(typeUI, s.MinWidth(0))
					if k.todo.State != "working" {
						text.Style(s.TextColor(colorMuted))
					}
				})
			}
			ui.Show(func() bool { return len(list(true)) > 0 }, func() {
				ui.Button("").Label("较早的几步").OnClick(func() { early.Set(!early.Peek()) }).Style(
					quiet, motion(hoverTransition), s.Height(navRowH), s.Justify(s.Start), s.Padding(0, sp8), s.Gap(sp4), s.Align(s.Center),
				).Children(func() {
					glyph(icoChevronRight).Style(
						s.TextColor(colorMuted),
						motion(drawerTransition),
						s.Dynamic(func() s.Attr {
							if early.Get() {
								return s.Rotate(90)
							}
							return s.Attr{}
						}),
					)
					ui.Text(func() string {
						return fmt.Sprintf("较早的几步  %d", len(list(true)))
					}).Style(typeCaption, tabular)
				})
				ui.Show(early, func() {
					ui.Column().Style(s.Gap(sp4), s.Padding(0, 0, 0, sp8)).Children(func() {
						ui.For(func() []key { return list(true) }, func(k key) int { return k.id }, line)
					})
				})
			})
			ui.For(func() []key { return list(false) }, func(k key) int { return k.id }, line)
		})
	})
}

func (w *window) outputCard(id string, o rpc.Output) {
	open := func() {
		if o.Kind == "link" {
			w.ctx.OpenURL(o.Path)
			return
		}
		w.pane.Set(pane{task: id, thread: o.Thread, output: o.Path})
	}
	b := ui.Button("").Label(outputName(o)).OnClick(open)
	if o.Kind == "binary" || o.Status == "deleted" && o.Kind != "code" {
		b.Disabled(true)
	}
	b.Style(
		motion(hoverTransition),
		s.Width(s.Fill), s.Justify(s.Start), s.Padding(sp12),
		s.Radius(rad12), s.BorderWidth(1), s.BorderColor(colorBorder),
		s.Background(colorBg),
		s.Hover(s.Background(hoverOn(colorBg))),
		s.Pressed(s.Background(pressOn(colorBg))),
		s.MinWidth(0),
	).Children(func() {
		ui.Column().Style(flex, s.Gap(sp4)).Children(func() {
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				switch o.Kind {
				case "image":
					glyph(icoImage).Style(s.TextColor(colorMuted))
				case "link":
					glyph(icoExternalLink).Style(s.TextColor(colorMuted))
				default:
					glyph(icoFileText).Style(s.TextColor(colorMuted))
				}
				ui.Text(outputName(o)).Style(typeUIStrong, flex, s.NoWrap(true))
				note := map[string]string{"added": "新增", "new": "新增，未提交", "deleted": "删除"}[o.Status]
				if o.Added+o.Removed > 0 {
					note = strings.TrimSpace(note + fmt.Sprintf(" +%d −%d", o.Added, o.Removed))
				}
				if note != "" {
					ui.Text(note).Style(typeCaption, tabular, s.NoShrink(true))
				}
			})
			if o.Preview != "" {
				ui.Text(o.Preview).Style(typeMonoCaption, s.TextColor(colorMuted), s.MaxLines(6))
			}
		})
	})
}

func (w *window) outputView(project string, p pane) {
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp12), s.Gap(sp8), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
		s.MinWidth(0),
	).Children(func() {
		w.backButton("返回", "返回", "返回任务页")
		ui.Text(p.output).Selectable().Style(typeUI, flex, s.NoWrap(true))
	})
	res := ui.NewSignal[*rpc.Response](nil)
	problem := ui.NewSignal("正在读取…")
	alive := true
	ui.OnCleanup(func() { alive = false })
	w.app.call(rpc.Request{Op: "output", Project: project, Thread: p.thread, Path: p.output}, func(r rpc.Response, err error) {
		if !alive {
			return
		}
		if err != nil {
			problem.Set("没能打开。" + explain(err))
			return
		}
		res.Set(&r)
	})
	ui.DynamicOn(res.Get, func(r *rpc.Response) {
		if r == nil {
			ui.Column().Style(flex, s.Padding(sp16)).Children(func() {
				ui.Text(problem).Style(typeCaption)
			})
			return
		}
		switch r.Kind {
		case "image":
			pic, err := ui.DecodeBitmap(r.Data)
			if err != nil {
				ui.Text("这张图读不了。").Style(typeCaption, s.Padding(sp16))
				return
			}
			ui.Image(pic).Fit(ui.Contain).Style(s.Width(s.Fill), flex, s.Padding(sp16))
		case "doc":
			ui.ScrollView().Style(flex, s.Padding(sp16)).Children(func() { markdown.View(r.Text, &prose) })
		default:
			lines := strings.Split(strings.TrimRight(strings.ReplaceAll(r.Text, "\t", "    "), "\n"), "\n")
			if r.Kind == "diff" {
				for i, line := range lines {
					if strings.HasPrefix(line, "@@") {
						lines = lines[i:]
						break
					}
				}
			}
			type numbered struct {
				n    int
				text string
			}
			rows := make([]numbered, len(lines))
			for i, line := range lines {
				rows[i] = numbered{i, line}
			}
			ui.List(rows, func(r numbered) int { return r.n }, func(line numbered, _ ui.ListRow) {
				t := ui.Text(line.text).Selectable().Style(typeMonoUI, s.Width(s.Fill), s.Padding(0, sp12))
				if r.Kind == "diff" {
					switch {
					case strings.HasPrefix(line.text, "+"):
						t.Style(s.Background(colorDiffAdd))
					case strings.HasPrefix(line.text, "-"):
						t.Style(s.Background(colorDiffDel))
					case strings.HasPrefix(line.text, "@@"):
						t.Style(s.TextColor(colorMuted), s.Padding(sp8, sp12, sp4, sp12))
					}
				}
			}).EstimatedRowHeight(estCodeLineH).Style(flex)
		}
	})
}

// threadView is the whole conversation of one thread.
func (w *window) threadView(project string, p pane) {
	a := w.app
	t := a.talk(project, p.thread)
	term := w.terminal(project, p.thread)
	th := threadOf(w.peek(), p.thread)
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp12), s.Gap(sp8), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
		s.MinWidth(0),
	).Children(func() {
		w.backButton("返回", "返回", "返回任务页")
		ui.Text(func() string { f, _ := taskOf(w.project(), p.task); return f.Title }).Style(typeHeading, flex, s.NoWrap(true))
		iconBtn(icoMessage, "对话", "查看对话", func() { term.Set(false) }).Disabled(func() bool { return !term.Get() })
		iconBtn(icoTerminal, "终端", "查看终端", func() { term.Set(true); t.fetchScreen() }).Disabled(term)
	})
	ui.Column().Style(s.Padding(sp8, sp16), s.Gap(sp4), s.MinWidth(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder)).Children(func() {
		ui.Text(func() string { return engineText(th) + " · " + pageStateText(a.status(p.thread)) }).Style(typeCaption, s.NoWrap(true))
		where := "项目目录"
		if th.Dir != "" {
			where = th.Dir
		}
		if th.Branch != "" {
			where = th.Branch + " · " + where
		}
		if th.ReadOnly {
			where += " · 只查不改"
		}
		ui.Text(where).Selectable().Style(typeMicro, s.NoWrap(true))
	})
	w.conversation(t, func() []row {
		return append(withTimeLabels(messageRows(p.thread, t.messages.Get(), nil)), waitingRows(p.thread, t.bubbles.Get(), a.status(p.thread).Queue, nil)...)
	}, "还没有对话。写一句话就开始。", false)
	ui.Column().Style(s.Padding(sp8, sp16, sp16, sp16), s.Gap(sp8)).Children(func() {
		w.askCard(project, p.thread, func() { term.Set(true); t.fetchScreen() })
		ui.Show(func() bool { return a.status(p.thread).State == "ended" }, func() {
			ui.Button("恢复").Disabled(a.locked).OnClick(func() {
				w.write("恢复会话", rpc.Request{Op: "revive", Project: project, Thread: p.thread}, nil)
			})
		})
		w.composer(t, func() string { return "直接跟这条线程说" }, func() string { return w.whyNot(p.thread) }, t.say, false)
	})
}

// conversation shows the messages of a talk, or its terminal.
func (w *window) conversation(t *talk, rows func() []row, empty string, centered bool) {
	term := w.terminal(t.project, t.thread)
	w.follow(t)
	ui.DynamicOn(func() string {
		switch {
		case term.Get():
			return "terminal"
		case t.problem.Get() == "record" && len(t.messages.Get()) == 0:
			return "record"
		}
		return ""
	}, func(mode string) {
		switch mode {
		case "terminal":
			t.fetchScreen()
			w.rawScreen(t, "")
			w.keys(t)
		case "record":
			w.rawScreen(t, "还不能确认是哪条会话，先显示 dev 上的终端。")
		default:
			w.history(t, rows, empty, centered)
		}
	})
}

// taskCard stands in the main chat where the task was dispatched.
func (w *window) taskCard(project, id string) {
	a := w.app
	ui.DynamicOn(func() item {
		p, _ := find(a.state.Get(), project)
		f, ok := taskOf(p, id)
		if !ok {
			return item{}
		}
		live := a.live.Get()
		state, line := describe(f, live)
		return item{id: id, title: f.Title, group: groupOf(f, live), shape: shapeOf(f, live), state: state, line: line, urgent: groupOf(f, live) == "needs"}
	}, func(i item) {
		if i.id == "" {
			return
		}
		ui.Column().Style(
			s.MaxWidth(bubbleMaxW), s.Width(s.Fill),
			s.Radius(rad12), s.BorderWidth(1), s.BorderColor(colorBorder),
			s.Background(colorSurface),
		).Children(func() {
			w.taskRow(project, i, func() { w.openTask(id) })
		})
	})
}

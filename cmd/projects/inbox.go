package main

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const inboxTitle = "任务"

// ref names one task across projects.
type ref struct{ project, task string }

// inboxItem is one line of the page of all projects, or the title of a group.
// A main chat that waits has no task.
type inboxItem struct {
	ref
	id, title, name  string // name is the project's
	mark, line, time string
	group            string
	part             float32
	count            int
	head, collapsed  bool
}

var inboxGroups = []struct{ key, title string }{{"yours", "等你批阅"}, {"doing", "进行中"}, {"todo", "待开始"}, {"done", "已完成"}}

var markRank = map[string]int{"": 3, "needs": 0, "error": 1, "review": 2}

func betterMark(best, next string) string {
	if markRank[next] < markRank[best] {
		return next
	}
	return best
}

func chatUrgent(p projects.Project, id string, live map[string]rpc.Live) (m, line string, ok bool) {
	loop := p.Held == "loop" && id == p.PrimaryID
	if id == "" || !loop && !threadUrgent(live[id]) {
		return "", "", false
	}
	chat := projects.Feature{Threads: []projects.Thread{{ID: id}}}
	m, line = markOf(chat, live), inboxLine(chat, live)
	if loop && m != "needs" {
		if p.Home {
			m, line = "needs", "连续多次都是项目回报在推动，等你说一句"
		} else {
			m, line = "needs", "连续多次都是线程回报在推动，等你说一句"
		}
	}
	return m, line, true
}

func featureAttentionMark(f projects.Feature, live map[string]rpc.Live) string {
	if f.Archived {
		return ""
	}
	switch m := markOf(f, live); m {
	case "needs", "error", "review":
		return m
	}
	return ""
}

func projectTasksMark(p projects.Project, live map[string]rpc.Live) string {
	best := ""
	for _, f := range p.Features {
		if m := featureAttentionMark(f, live); m != "" {
			best = betterMark(best, m)
			if best == "needs" {
				return best
			}
		}
	}
	return best
}

func projectMark(p projects.Project, live map[string]rpc.Live) string {
	best := ""
	for _, id := range []string{p.PrimaryID, p.NextID} {
		if m, _, ok := chatUrgent(p, id, live); ok {
			best = betterMark(best, m)
			if best == "needs" {
				return best
			}
		}
	}
	return betterMark(best, projectTasksMark(p, live))
}

// inboxItems lists the tasks of every project by whose turn it is. What waits
// for the user comes first: questions, then failures, then results to accept.
func inboxItems(state projects.State, live map[string]rpc.Live, now time.Time, collapsed func(group string) bool) []inboxItem {
	type entry struct {
		inboxItem
		rank int
		at   int64
	}
	byGroup := map[string][]entry{}
	add := func(e entry) { byGroup[e.group] = append(byGroup[e.group], e) }
	for _, p := range state.Projects {
		if p.Archived {
			continue
		}
		for _, id := range []string{p.PrimaryID, p.NextID} {
			m, line, ok := chatUrgent(p, id, live)
			if !ok {
				continue
			}
			since := live[id].Since
			title, name := "主对话", p.Name
			if p.Home {
				title, name = "SuperIU 助手", ""
			}
			add(entry{inboxItem{ref: ref{project: p.ID}, id: "chat:" + id, title: title, name: name, mark: m, line: line, time: ago(now, since), group: "yours"}, markRank[m], since})
		}
		for _, f := range p.Features {
			if f.Archived {
				continue
			}
			i := inboxItem{ref: ref{p.ID, f.ID}, id: p.ID + "/" + f.ID, title: f.Title, name: p.Name, mark: markOf(f, live), time: ago(now, f.UpdatedAt), group: f.Status, part: partOf(live[lastThread(f).ID])}
			if featureAttentionMark(f, live) != "" {
				i.group = "yours"
			}
			if i.group == "yours" || i.mark == "stopped" {
				i.line = inboxLine(f, live)
			}
			add(entry{i, markRank[i.mark], f.UpdatedAt})
		}
	}
	var out []inboxItem
	for _, g := range inboxGroups {
		list := byGroup[g.key]
		if len(list) == 0 {
			continue
		}
		slices.SortStableFunc(list, func(a, b entry) int { return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(b.at, a.at)) })
		shut := collapsed != nil && collapsed(g.key)
		out = append(out, inboxItem{id: "group:" + g.key, group: g.key, title: g.title, head: true, collapsed: shut, count: len(list)})
		if !shut {
			for _, e := range list {
				out = append(out, e.inboxItem)
			}
		}
	}
	return out
}

// inboxLine says what is asked, what went wrong, or what came out.
func inboxLine(f projects.Feature, live map[string]rpc.Live) string {
	state, line := describe(f, live)
	if state == "需要你" && line != "" {
		return line
	}
	if line == "" {
		return state
	}
	return state + " · " + line
}

// waiting counts what waits for the user in all projects.
func (a *app) waiting() int {
	for _, i := range inboxItems(a.state.Get(), a.live.Get(), time.Time{}, nil) {
		if i.head && i.group == "yours" {
			return i.count
		}
	}
	return 0
}

// inboxRow in the sidebar stands above the project, because it is about all
// of them.
func (w *window) inboxRow() {
	waiting := ui.NewMemo(w.app.waiting)
	current := func() bool { return w.page.Get() == allTasks }
	press(inboxTitle, w.goInbox, picked(current),
		s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).Children(func() {
		icon(icoChecklist, iconSize, colorSoft).Style(s.Dynamic(func() s.Attr {
			if current() {
				return s.TextColor(colorInk)
			}
			return s.TextColor(colorSoft)
		}))
		ui.Text(inboxTitle).Style(tx(14, 20, s.Regular, colorInk), flex)
		ui.Show(func() bool { return waiting.Get() > 0 }, func() {
			bg := func() s.Color {
				if current() {
					return colorSheet
				}
				return colorPick
			}
			hbox(s.Height(18), s.MinWidth(18), s.Padding(0, sp6), s.Radius(radFull), s.Justify(s.Center), s.NoShrink(true), s.Background(bg)).Children(func() {
				ui.Text(func() string { return strconv.Itoa(waiting.Get()) }).Style(tx(11, 18, s.Medium, colorInk), tabular)
			})
		})
	})
}

func (w *window) goInbox() {
	if !w.leave() {
		return
	}
	w.problem.Set("")
	w.page.Set(allTasks)
	w.pane.Set(pane{})
	w.sidebarOpen.Set(false)
}

// inInbox reports whether this window goes through the tasks of all projects
// rather than those of one.
func (w *window) inInbox() bool {
	return w.kind == winAllTasks || w.kind == winMain && w.page.Peek() == allTasks
}

// openRef opens a task of any project from the page of all of them. The order
// of the page is kept from here on, so that 下一条 still leads to the next one
// after an answer has moved this one to another group.
func (w *window) openRef(r ref) {
	if r.project != w.selected.Peek() {
		w.selected.Set(r.project)
	}
	w.pane.Set(pane{task: r.task})
}

func (w *window) openInboxItem(i inboxItem) {
	switch {
	case i.task != "":
		w.order = w.order[:0:0]
		for _, o := range inboxItems(w.app.state.Peek(), w.app.live.Peek(), w.app.now(), nil) {
			if o.task != "" {
				w.order = append(w.order, o.ref)
			}
		}
		w.openRef(i.ref)
	case w.kind == winMain:
		w.selectProject(i.project)
	default:
		if p, ok := find(w.app.state.Peek(), i.project); ok {
			w.app.reveal(p.ID, p.PrimaryID)
		}
	}
}

// inbox is the page of all projects, in the main window or in its own.
func (w *window) inbox() {
	a := w.app
	summary := func() string {
		if n := a.waiting(); n > 0 {
			return strconv.Itoa(n) + " 件等你批阅"
		}
		return "没有等你批阅的"
	}
	head := func() {
		if w.kind == winMain {
			w.sidebarButton()
		}
		ui.Text(inboxTitle).Style(typeUIStrong, s.NoShrink(true))
		ui.Text(summary).Style(typeUI, s.TextColor(colorFaint), s.Margin(0, 0, 0, sp4), tabular, flex, oneLine)
		if w.kind == winMain {
			iconBtn(icoWindow, "在新窗口中打开", "在新窗口中打开", func() { a.openAllTasksWindow() })
		}
	}
	if w.kind == winMain {
		titleBar(sp24, sp16, w.chatAtEdge, head)
		w.banners()
	} else {
		w.paneBar(sp20, head)
	}
	items := ui.NewMemoFunc(func() []inboxItem {
		a.minute.Get()
		return inboxItems(a.state.Get(), a.live.Get(), a.now(), func(group string) bool { return w.groupCollapsed("", group).Get() })
	}, slices.Equal)
	ui.Show(func() bool { return a.waiting() == 0 }, func() {
		w.inboxColumn(sp16, func() {
			vbox(s.Width(s.Fill), s.Padding(sp20), s.Gap(sp4), s.Radius(rad12), s.Background(colorWash)).Children(func() {
				ui.Text("现在没有要你批阅的").Style(typeStrong)
				ui.Text("线程需要你回答、出错停下，或者做完一轮待验收，都会排到这里，不分项目。").Style(typeUI, s.TextColor(colorSoft))
			})
		})
	})
	ui.List(items, func(i inboxItem) string { return i.id }, func(i inboxItem, _ ui.ListRow) {
		w.inboxColumn(0, func() {
			switch {
			case i.head:
				w.inboxHead(i)
			case i.group == "yours":
				w.inboxCard(i)
			default:
				w.inboxLineRow(i)
			}
		})
	}).EstimatedRowHeight(estTaskRowH).TrackScroll(w.scrollState("inbox")).Style(flex, s.Padding(0, 0, sp24, 0))
}

// inboxColumn keeps the page as wide as the conversation.
func (w *window) inboxColumn(top float32, body func()) {
	hbox(s.Width(s.Fill), s.Justify(s.Center), s.Padding(top, sp16, 0, sp16), s.NoShrink(true)).Children(func() {
		vbox(s.Width(s.Fill), s.MaxWidth(chatMaxW)).Children(body)
	})
}

func (w *window) inboxHead(i inboxItem) {
	shut := w.groupCollapsed("", i.group)
	hbox(s.Width(s.Fill), s.Padding(sp20, 0, sp6, 0)).Children(func() {
		press(i.title, func() { shut.Set(!shut.Peek()) }, s.Height(sp24), s.Width(s.Fill), s.Padding(0, sp16), s.Gap(sp6)).Children(func() {
			ui.Text(i.title).Style(tx(12, 18, s.Medium, colorFaint), s.NoWrap(true))
			ui.Text(strconv.Itoa(i.count)).Style(tx(12, 18, s.Regular, colorFaint), tabular)
			if i.collapsed {
				icon(icoChevronRight, 13, colorFaint)
			}
		})
	})
}

func (w *window) inboxOpen(i inboxItem) func() bool {
	return func() bool { return i.task != "" && w.pane.Get().task == i.task && w.selected.Get() == i.project }
}

// inboxCard is one thing to decide, with enough of it to tell what it is
// about before it opens.
func (w *window) inboxCard(i inboxItem) {
	open := w.inboxOpen(i)
	wash := s.Dynamic(func() s.Attr {
		if open() {
			return s.Of(s.Hover(s.Background(s.Transparent)), s.Pressed(s.Background(s.Transparent)))
		}
		return hoverWash
	})
	cardLabel := i.title
	if i.name != "" {
		cardLabel += "，" + i.name
	}
	hbox(s.Width(s.Fill), s.Margin(0, 0, sp8, 0), sheet, s.Padding(sp4), s.Gap(sp4), s.Dynamic(func() s.Attr {
		if open() {
			return s.Of(s.Background(colorPick), s.BorderColor(colorPick))
		}
		return s.Attr{}
	})).Children(func() {
		press(cardLabel, func() { w.openInboxItem(i) }, wash, flex, s.Padding(sp8, sp8, sp8, sp12), s.Gap(sp12), s.Align(s.Start)).
			ContextMenu(func(m *ui.Menu) { w.inboxMenu(m, i) }).Children(func() {
			hbox(s.Height(22), s.NoShrink(true)).Children(func() { mark(i.mark, 17, i.part) })
			vbox(flex, s.Gap(sp2)).Children(func() {
				hbox(s.Gap(sp10)).Children(func() {
					ui.Text(i.title).Style(typeStrong, flex, oneLine).TooltipTruncated()
					ui.Text(i.time).Style(typeCaption, tabular, s.NoShrink(true), s.NoWrap(true))
				})
				if i.line != "" {
					ui.Text(i.line).Style(typeUI, s.TextColor(colorBody), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0))
				}
				if i.name != "" {
					ui.Text(i.name).Style(typeCaption, oneLine)
				}
			})
		})
		if i.mark == "review" {
			lineBtn("通过", func() { w.setStatus(i.project, i.task, "done") }).
				Label("通过："+i.title).Tooltip("标为已完成").Disabled(w.app.locked).Style(s.Height(iconBtnSize), s.Padding(0, sp12), s.Margin(0, sp8, 0, 0))
		}
	})
}

func (w *window) inboxLineRow(i inboxItem) {
	open := w.inboxOpen(i)
	press(i.title+"，"+i.name, func() { w.openInboxItem(i) }, picked(open),
		s.Width(s.Fill), s.Padding(sp6+1, sp12, sp6+1, sp16), s.Gap(sp12+2), s.Align(s.Start), s.Margin(0, 0, 1, 0),
	).ContextMenu(func(m *ui.Menu) { w.inboxMenu(m, i) }).Children(func() {
		hbox(s.Height(sp20), s.NoShrink(true)).Children(func() { mark(i.mark, markSize, i.part) })
		vbox(flex).Children(func() {
			hbox(s.Gap(sp10)).Children(func() {
				st := typeUIStrong
				if i.group != "doing" {
					st = s.Of(typeUI, s.TextColor(colorSoft))
				}
				ui.Text(i.title).Style(st, flex, oneLine).TooltipTruncated()
				ui.Text(i.name).Style(typeCaption, oneLine, s.MaxWidth(130), s.NoShrink(true))
				ui.Text(i.time).Style(typeCaption, tabular, s.NoShrink(true), s.NoWrap(true))
			})
			if i.line != "" {
				ui.Text(i.line).Style(typeCaption, oneLine)
			}
		})
	})
}

func (w *window) inboxMenu(m *ui.Menu, i inboxItem) {
	a := w.app
	if i.task != "" {
		m.Item("在新窗口中打开").OnClick(func() { a.openTaskWindow(i.project, i.task) })
	}
	menuLabel := "去「" + i.name + "」的主对话"
	if i.name == "" {
		menuLabel = "打开 SuperIU 助手"
	}
	m.Item(menuLabel).OnClick(func() {
		if w.kind == winMain {
			w.selectProject(i.project)
		} else if p, ok := find(a.state.Peek(), i.project); ok {
			a.reveal(p.ID, p.PrimaryID)
		}
	})
	if i.task == "" {
		return
	}
	m.Separator()
	p, _ := find(a.state.Peek(), i.project)
	f, _ := taskOf(p, i.task)
	for _, st := range stages {
		m.Item(st.title).Checked(f.Status == st.key).OnClick(func() { w.setStatus(i.project, i.task, st.key) })
	}
}

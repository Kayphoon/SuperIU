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
	state, line, time string
	head              bool
	count             int
	thread            string
	urgent            bool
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

func listItems(p projects.Project, live map[string]rpc.Live, query, filter string, now time.Time) []item {
	byGroup := map[string][]item{}
	for _, f := range p.Features {
		g := groupOf(f, live)
		state, line := describe(f, live)
		if query != "" && !strings.Contains(strings.ToLower(f.Title+"\n"+f.Notes+"\n"+line), strings.ToLower(query)) {
			continue
		}
		byGroup[g] = append(byGroup[g], item{id: f.ID, title: f.Title, group: g, state: state, line: line, time: ago(now, f.UpdatedAt), thread: lastThread(f).ID, urgent: g == "needs"})
	}
	var out []item
	for _, g := range groups {
		list := byGroup[g.key]
		if len(list) == 0 || filter != "" && filter != g.key || filter == "" && g.key == "archived" {
			continue
		}
		slices.Reverse(list) // Newest first.
		out = append(out, item{id: "group:" + g.key, title: g.title, head: true, count: len(list)})
		out = append(out, list...)
	}
	return out
}

func (w *window) taskList(project string) {
	a := w.app
	searching := ui.NewSignal(w.search.Peek() != "")
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Text("任务").Style(heading, flex)
		if w.kind == winMain {
			ui.Show(w.narrow, func() {
				ui.Button("主对话").OnClick(func() { w.tasksOpen.Set(false) }).Style(quiet, s.Padding(5, 8))
			})
		}
		ui.Button(func() string {
			for _, g := range groups {
				if g.key == w.filter.Get() {
					return g.title
				}
			}
			return "全部"
		}).Menu(func(m *ui.Menu) {
			m.Item("全部").Checked(w.filter.Peek() == "").OnClick(func() { w.filter.Set("") })
			for _, g := range groups {
				m.Item(g.title).Checked(w.filter.Peek() == g.key).OnClick(func() { w.filter.Set(g.key) })
			}
		}).Style(quiet, s.Padding(5, 8))
		ui.Button("搜索").OnClick(func() {
			if searching.Peek() {
				w.search.Set("")
			}
			searching.Set(!searching.Peek())
		}).Style(quiet, s.Padding(5, 8))
		ui.Button("手动新建").OnClick(func() { w.show(editTask, "") }).Style(quiet, s.Padding(5, 8))
		if w.kind == winMain {
			ui.Button("⋯").Label("任务菜单").Menu(func(m *ui.Menu) {
				m.Item("在新窗口中打开").OnClick(func() { a.openTaskListWindow(project) })
			}).Style(quiet, s.Padding(5, 8))
		}
	})
	ui.Show(searching, func() { ui.SearchField(w.search).Placeholder("搜标题和内容").Label("搜索任务").Focus() })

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
	field = ui.TextInput(add.draft).OnSubmit(submit).Placeholder(func() string {
		if w.project().PrimaryID == "" {
			return "先在主对话里说第一句话"
		}
		return "添加任务，由主对话来派"
	})
	field.Label("添加任务")

	items := ui.NewMemoFunc(func() []item {
		a.minute.Get()
		return listItems(w.project(), a.live.Get(), strings.TrimSpace(w.search.Get()), w.filter.Get(), a.now())
	}, slices.Equal)
	ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
		ui.Text(func() string {
			if w.search.Get() != "" || w.filter.Get() != "" {
				return "没有符合的任务。"
			}
			return "还没有任务。跟主对话说目标，它来拆和派。"
		}).Style(muted, s.Padding(10, 2))
	})
	ui.List(items, func(i item) string { return i.id }, func(i item, _ ui.ListRow) {
		if i.head {
			ui.Text(fmt.Sprintf("%s  %d", i.title, i.count)).Style(muted, s.Padding(12, 2, 4, 2))
			return
		}
		w.taskRow(project, i, func() { w.openTask(i.id) })
	}).EstimatedRowHeight(64).TrackScroll(w.scrollState("tasks:" + project)).Style(flex)
}

func (w *window) taskRow(project string, i item, open func()) {
	ui.Button("").Label(i.title).OnClick(open).ContextMenu(func(m *ui.Menu) {
		w.taskMenu(m, project, i.id)
	}).Style(quiet, s.Width(s.Fill), s.Justify(s.Start), s.Padding(9, 10), s.Radius(10), s.MinWidth(0)).Children(func() {
		ui.Column().Style(flex, s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				ui.Text(i.title).Style(label, flex, s.NoWrap(true))
				ui.Text(i.time).Style(muted, s.FontSize(12), s.NoShrink(true))
			})
			color := s.TextColor(s.Palette.TextMuted)
			if i.urgent {
				color = s.TextColor(s.Palette.Accent)
			}
			line := i.state
			if i.line != "" {
				line += " · " + i.line
			}
			ui.Text(line).Style(small, color, s.MaxLines(2))
			if i.group == "review" {
				w.smallPreview(project, i)
			}
		})
	})
}

// smallPreview is the first thing that a finished round made.
func (w *window) smallPreview(project string, i item) {
	page := w.taskData(project, i.id)
	ui.Show(func() bool { t := page.Get(); return t != nil && len(t.Outputs) > 0 }, func() {
		ui.Column().Style(s.Margin(4, 0, 0, 0), s.Padding(8, 10), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(3), s.MinWidth(0)).Children(func() {
			ui.Text(func() string {
				t := page.Get()
				if t == nil || len(t.Outputs) == 0 {
					return ""
				}
				if n := len(t.Outputs); n > 1 {
					return fmt.Sprintf("%s 等 %d 项", outputName(t.Outputs[0]), n)
				}
				return outputName(t.Outputs[0])
			}).Style(muted, s.NoWrap(true))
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
				}).Style(mono, s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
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
	for _, i := range listItems(w.project(), w.app.live.Get(), strings.TrimSpace(w.search.Get()), w.filter.Get(), w.app.now()) {
		if !i.head {
			ids = append(ids, i.id)
		}
	}
	if at := slices.Index(ids, id); at >= 0 && at+step >= 0 && at+step < len(ids) {
		return ids[at+step]
	}
	return ""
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
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		if w.kind != winTask {
			ui.Button("‹ 任务").OnClick(w.back).Style(quiet, s.Padding(5, 8))
			ui.Spacer()
			for _, b := range []struct {
				text string
				step int
			}{{"上一条", -1}, {"下一条", 1}} {
				ui.Button(b.text).Disabled(func() bool { return w.neighbour(id, b.step) == "" }).OnClick(func() {
					if next := w.neighbour(id, b.step); next != "" {
						w.openTask(next)
					}
				}).Style(quiet, s.Padding(5, 8))
			}
		} else {
			ui.Text(func() string { return w.project().Name }).Style(muted, flex, s.NoWrap(true))
		}
		ui.MenuButton("更多", func(m *ui.Menu) { w.taskMenu(m, project, id) }).Style(quiet, s.Padding(5, 8))
	})
	ui.Show(exists, func() {
		ui.Show(func() bool { return feature().Archived }, func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(8, 12), s.Radius(10), s.Background(side)).Children(func() {
				ui.Text("这条任务已归档，会话已关闭。").Style(small, flex)
				ui.Button("取消归档").Disabled(a.locked).OnClick(func() {
					w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: id}, nil)
				})
			})
		})
		ui.ScrollView().Style(flex, s.Gap(14), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return feature().Title }).Selectable().Style(heading)
			ui.Text(func() string {
				if t := data.Get(); t != nil && t.Summary != "" {
					return t.Summary
				}
				f := feature()
				if reply := a.status(lastThread(f).ID).Reply; reply != "" {
					return firstLine(reply)
				}
				return firstLine(f.Notes)
			}).Selectable().Style(small)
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
			ui.Show(func() bool { return len(t.bubbles.Get()) > 0 }, func() {
				ui.For(t.bubbles, func(b bubble) string { return b.id }, func(b bubble) {
					w.row(t, row{key: "bubble:" + b.id, kind: "pending", item: b.id, text: b.text, title: b.state, thread: thread}, nil)
				})
			})
			w.composer(t, func() string {
				if f := feature(); f.Status == "review" || f.Status == "done" {
					return "不满意就写一句，退回给原线程"
				}
				return "直接跟这条线程说"
			}, func() string { return w.whyNot(thread) }, t.say, func() {
				w.stopButton(t)
				ui.Show(func() bool { return feature().Status == "review" }, func() {
					ui.Button("标为已完成").Disabled(a.locked).OnClick(func() { w.setStatus(project, id, "done") })
				})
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
	ui.Column().Style(s.Gap(10), s.Padding(12), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text("交给谁做").Style(label)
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
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(func() string { return pageStateText(a.status(thread)) }).Style(small, s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Text(fmt.Sprintf("#%d · %s", t.N, engineText(t))).Style(muted, flex, s.NoWrap(true))
			ui.Button("打开对话").OnClick(func() { w.pane.Set(pane{task: id, thread: thread, talking: true}) })
		})
	})
	w.askCard(project, thread, func() {
		w.terminal(project, thread).Set(true)
		w.pane.Set(pane{task: id, thread: thread, talking: true})
	})
	w.queueNotes(project, thread)
	w.steps(thread)
	ui.Show(func() bool { t := data.Get(); return t != nil && len(t.Outputs) > 0 }, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("产出").Style(label, flex)
			ui.Show(func() bool { t := data.Get(); return t != nil && t.Dirty }, func() { ui.Text("有改动还没提交").Style(muted) })
		})
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.For(func() []rpc.Output {
				if t := data.Get(); t != nil {
					return t.Outputs
				}
				return nil
			}, func(o rpc.Output) string { return o.Thread + "/" + o.Path }, func(o rpc.Output) { w.outputCard(id, o) })
		})
	})
	ui.Show(func() bool { return a.status(thread).Reply != "" }, func() {
		ui.Text("最近回报").Style(label)
		ui.DynamicOn(func() string { return a.status(thread).Reply }, func(reply string) { markdown.View(reply, &prose) })
	})
	others := func() []projects.Thread {
		f, _ := taskOf(w.project(), id)
		return slices.DeleteFunc(slices.Clone(f.Threads), func(o projects.Thread) bool { return o.ID == thread })
	}
	ui.Show(func() bool { return len(others()) > 0 }, func() {
		ui.Text("这条任务的其他线程").Style(label)
		ui.For(others, func(o projects.Thread) string { return o.ID }, func(o projects.Thread) {
			ui.Button("").Label(fmt.Sprintf("线程 #%d", o.N)).OnClick(func() { w.pane.Set(pane{task: id, thread: o.ID, talking: true}) }).Style(quiet, s.Justify(s.Start), s.MinWidth(0)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("#%d · %s · %s", o.N, engineText(o), stateText(a.status(o.ID))) }).Style(small, s.NoWrap(true), s.MinWidth(0))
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
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text("步骤").Style(label)
			line := func(k key) {
				mark := map[string]string{"done": "✓", "working": "●", "pending": "○"}[k.todo.State]
				ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
					ui.Text(mark).Style(small, s.TextColor(s.Palette.Accent), s.Width(14))
					text := ui.Text(k.todo.Text).Style(small, s.MinWidth(0))
					if k.todo.State != "working" {
						text.Style(s.TextColor(s.Palette.TextMuted))
					}
				})
			}
			ui.Show(func() bool { return len(list(true)) > 0 }, func() {
				ui.Button(func() string {
					mark := "▸"
					if early.Get() {
						mark = "▾"
					}
					return fmt.Sprintf("%s 较早的几步  %d", mark, len(list(true)))
				}).OnClick(func() { early.Set(!early.Peek()) }).Style(quiet, s.Justify(s.Start), s.Padding(2, 4), s.FontSize(13))
				ui.Show(early, func() {
					ui.For(func() []key { return list(true) }, func(k key) int { return k.id }, line)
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
	b.Style(s.Width(s.Fill), s.Justify(s.Start), s.Padding(10, 12), s.Radius(10), s.MinWidth(0)).Children(func() {
		ui.Column().Style(flex, s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				ui.Text(outputName(o)).Style(small, s.FontWeight(s.Bold), flex, s.NoWrap(true))
				note := map[string]string{"added": "新增", "new": "新增，未提交", "deleted": "删除"}[o.Status]
				if o.Added+o.Removed > 0 {
					note = strings.TrimSpace(note + fmt.Sprintf(" +%d −%d", o.Added, o.Removed))
				}
				ui.Text(note).Style(muted, s.FontSize(12), s.NoShrink(true))
			})
			if o.Preview != "" {
				ui.Text(o.Preview).Style(mono, s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(6))
			}
		})
	})
}

func (w *window) outputView(project string, p pane) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Button("‹ 返回").OnClick(w.back).Style(quiet)
		ui.Text(p.output).Selectable().Style(small, flex, s.NoWrap(true))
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
			ui.Text(problem).Style(muted)
			return
		}
		switch r.Kind {
		case "image":
			pic, err := ui.DecodeBitmap(r.Data)
			if err != nil {
				ui.Text("这张图读不了。").Style(muted)
				return
			}
			ui.Image(pic).Fit(ui.Contain).Style(s.Width(s.Fill), flex)
		case "doc":
			ui.ScrollView().Style(flex).Children(func() { markdown.View(r.Text, &prose) })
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
				t := ui.Text(line.text).Selectable().Style(mono, s.Width(s.Fill), s.Padding(0, 8))
				if r.Kind == "diff" {
					switch {
					case strings.HasPrefix(line.text, "+"):
						t.Style(s.Background(s.Palette.Success.Alpha(0.14)))
					case strings.HasPrefix(line.text, "-"):
						t.Style(s.Background(s.Palette.Danger.Alpha(0.14)))
					case strings.HasPrefix(line.text, "@@"):
						t.Style(s.TextColor(s.Palette.TextMuted), s.Padding(8, 8, 2, 8))
					}
				}
			}).EstimatedRowHeight(18).Style(flex)
		}
	})
}

// threadView is the whole conversation of one thread.
func (w *window) threadView(project string, p pane) {
	a := w.app
	t := a.talk(project, p.thread)
	term := w.terminal(project, p.thread)
	th := threadOf(w.peek(), p.thread)
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Button("‹ 返回").OnClick(w.back).Style(quiet)
		ui.Text(func() string { f, _ := taskOf(w.project(), p.task); return f.Title }).Style(label, flex, s.NoWrap(true))
		ui.Button("对话").Disabled(func() bool { return !term.Get() }).OnClick(func() { term.Set(false) }).Style(quiet)
		ui.Button("终端").Disabled(term).OnClick(func() { term.Set(true); t.fetchScreen() }).Style(quiet)
	})
	ui.Column().Style(s.Gap(2), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return engineText(th) + " · " + pageStateText(a.status(p.thread)) }).Style(muted, s.NoWrap(true))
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
		ui.Text(where).Selectable().Style(muted, s.FontSize(12), s.NoWrap(true))
	})
	w.conversation(t, func() []row {
		return append(messageRows(p.thread, t.messages.Get(), nil), waitingRows(p.thread, t.bubbles.Get(), a.status(p.thread).Queue, nil)...)
	}, "还没有对话。写一句话就开始。")
	w.askCard(project, p.thread, func() { term.Set(true); t.fetchScreen() })
	w.composer(t, func() string { return "直接跟这条线程说" }, func() string { return w.whyNot(p.thread) }, t.say, func() { w.stopButton(t) })
}

// conversation shows the messages of a talk, or its terminal.
func (w *window) conversation(t *talk, rows func() []row, empty string) {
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
			w.history(t, rows, empty)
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
		return item{id: id, title: f.Title, state: state, line: line, urgent: groupOf(f, live) == "needs"}
	}, func(i item) {
		if i.id == "" {
			return
		}
		ui.Column().Style(s.MaxWidth(520), s.Width(s.Fill), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface)).Children(func() {
			w.taskRow(project, i, func() { w.openTask(id) })
		})
	})
}

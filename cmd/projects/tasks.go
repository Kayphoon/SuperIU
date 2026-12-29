package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	longPath   = 44
	shownSteps = 2 // finished steps that stay in sight once there are many
)

// taskCache holds the last fetched details of one task, shared by all windows.
type taskCache struct {
	data           *ui.Signal[*rpc.Task]
	reading, again bool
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
func (w *window) neighbour(id string, step int) (next ref) {
	project := w.selected.Get()
	if w.inInbox() {
		state := w.app.state.Get()
		at := slices.Index(w.order, ref{project, id})
		for at >= 0 {
			if at += step; at < 0 || at >= len(w.order) {
				break
			}
			p, _ := find(state, w.order[at].project)
			if f, ok := taskOf(p, w.order[at].task); ok && !f.Archived {
				return w.order[at]
			}
		}
		return ref{}
	}
	var ids []string
	for _, i := range listItems(w.project(), w.app.live.Get(), strings.TrimSpace(w.search.Get()), w.app.now(), nil) {
		if !i.head {
			ids = append(ids, i.id)
		}
	}
	if at := slices.Index(ids, id); at >= 0 && at+step >= 0 && at+step < len(ids) {
		return ref{project, ids[at+step]}
	}
	return ref{}
}

// paneBar is the top of a task, an output or a thread's conversation.
func (w *window) paneBar(left float32, body func()) {
	atEdge := func() bool { return w.kind != winMain || (w.widthClass() == widthCompact && !w.contextPaneOpen()) }
	titleBar(left, sp12, atEdge, body)
	if w.kind != winMain {
		w.banners()
	}
}

func (w *window) backButton(words, tip string) {
	press(tip, w.back, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8, 0, sp4), s.Gap(sp4), s.NoShrink(true)).Tooltip(tip).Children(func() {
		icon(icoChevronLeft, iconSize, colorSoft)
		ui.Text(words).Style(typeUIStrong, s.TextColor(colorSoft), s.NoWrap(true))
	})
}

func (w *window) taskPage(project, id, selectedThread string) {
	a := w.app
	feature := func() projects.Feature { f, _ := taskOf(w.project(), id); return f }
	exists := func() bool { _, ok := taskOf(w.project(), id); return ok }
	// Which thread the page is about: explicitly selected thread if still on
	// this task, else one that waits, else the newest.
	about := ui.NewMemo(func() string {
		f := feature()
		if selectedThread != "" && slices.ContainsFunc(f.Threads, func(t projects.Thread) bool { return t.ID == selectedThread }) {
			return selectedThread
		}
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
	step := func(svg *ui.SVG, label, tip string, by int) {
		iconBtn(svg, label, tip, func() {
			switch next := w.neighbour(id, by); {
			case next == (ref{}):
			case w.inInbox():
				w.openRef(next)
			default:
				w.openTask(next.task)
			}
		}).Disabled(func() bool { return w.neighbour(id, by) == (ref{}) })
	}

	w.paneBar(sp16, func() {
		hasBack := w.kind == winTaskList || w.kind == winAllTasks || (w.kind == winMain && !w.inInbox())
		if hasBack {
			w.backButton("任务", "返回任务列表")
		} else if w.kind == winTask {
			ui.Text(func() string { return w.project().Name }).Style(typeUI, s.TextColor(colorFaint), oneLine)
		}
		if w.kind == winMain && !hasBack {
			step(icoChevronLeft, "上一条", "上一条任务", -1)
			step(icoChevronRight, "下一条", "下一条任务", 1)
		}
		ui.Spacer()
		if hasBack {
			step(icoChevronLeft, "上一条", "上一条任务", -1)
			step(icoChevronRight, "下一条", "下一条任务", 1)
		}
		if w.kind != winTask {
			iconBtn(icoWindow, "在新窗口中打开", "在新窗口中打开", func() { a.openTaskWindow(project, id) })
		}
		iconBtn(icoDots, "更多", "更多操作", nil).Menu(func(m *ui.Menu) { w.taskMenu(m, project, id) })
		if w.kind == winMain {
			iconBtn(icoClose, "关闭任务", "关闭任务", func() {
				if w.inInbox() {
					w.pane.Set(pane{})
				} else {
					w.closeTaskPane()
				}
			})
		}
	})

	ui.Show(exists, func() {
		ui.ScrollView().Style(flex, s.Padding(sp4, sp28, sp28, sp28)).Children(func() {
			w.taskHead(project, id, selectedThread, about, data)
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
				vbox(s.Padding(0, sp28, sp12, sp28), s.Gap(sp8)).Children(func() {
					ui.For(t.bubbles, func(b bubble) string { return b.id + b.state }, func(b bubble) {
						w.row(t, row{key: "bubble:" + b.id, kind: "pending", item: b.id, text: b.text, title: b.state, thread: thread}, nil)
					})
				})
			})
			w.replyBox(t, func() string {
				if f := feature(); f.Status == "review" || f.Status == "done" {
					return "不满意就写一句，退回给原线程"
				}
				return "直接跟这条线程说"
			}, func() string { return w.whyNot(thread) }, t.say, "消息草稿", sp28)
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

// taskHead says how the task stands, what it is, and what came of it.
func (w *window) taskHead(project, id, selectedThread string, about *ui.Memo[string], data *ui.Signal[*rpc.Task]) {
	a := w.app
	feature := func() projects.Feature { f, _ := taskOf(w.project(), id); return f }
	type state struct {
		mark, words          string
		part                 float32
		n                    int
		agent, model, effort string
		multi                bool
	}
	hbox(s.Gap(sp6+1), s.Margin(0, 0, sp8, 0), s.MinHeight(iconBtnSize)).Children(func() {
		ui.DynamicOn(func() state {
			f := feature()
			live := a.live.Get()
			tid := about.Get()
			v := live[tid]
			var th projects.Thread
			for _, t := range f.Threads {
				if t.ID == tid {
					th = t
					break
				}
			}
			multi := len(f.Threads) > 1 && tid != ""
			var m, words string
			if selectedThread != "" && tid == selectedThread && multi {
				m = threadCardMark(f, th, v)
				words = stageTitle(f.Status)
				switch m {
				case "archived":
					words = "已归档"
				case "needs":
					words = "需要你"
				case "review":
					if v.State == "done" && f.Status != "review" && f.Status != "done" {
						words = stateNames["done"]
					} else {
						words = "待验收"
					}
				case "done":
					words = "已完成"
				case "error", "stopped", "doing":
					words = stateNames[v.State]
					if v.State == "working" && v.Step != "" {
						words += " · " + v.Step
					}
					if v.State == "" || v.State == "done" || v.State == "idle" {
						words = "进行中"
					}
				}
			} else {
				m = markOf(f, live)
				words = stageTitle(f.Status)
				switch m {
				case "archived":
					words = "已归档"
				case "needs":
					words = "需要你"
				case "error", "stopped", "doing":
					words = stateNames[v.State]
					if v.State == "working" && v.Step != "" {
						words += " · " + v.Step
					}
					if v.State == "" || v.State == "done" || v.State == "idle" {
						words = "进行中"
					}
				}
			}
			return state{
				mark: m, words: words, part: partOf(v),
				n: th.N, agent: th.Agent, model: th.Model, effort: th.Effort, multi: multi,
			}
		}, func(st state) {
			mark(st.mark, markSize, st.part)
			if st.multi {
				if st.n > 0 {
					ui.Text(fmt.Sprintf("#%d", st.n)).Style(typeMicro, tabular, s.TextColor(colorFaint), s.NoShrink(true), s.NoWrap(true))
				}
				if st.agent != "" {
					w.threadIcon(projects.Thread{Agent: st.agent, Model: st.model, Effort: st.effort}, 13, colorSoft)
				}
			}
			ui.Text(st.words).Style(typeUIStrong, s.TextColor(stateInk(st.mark)), oneLine)
		})
		ui.Text(func() string { a.minute.Get(); return ago(a.now(), feature().UpdatedAt) }).Style(typeUI, s.TextColor(colorFaint), tabular, s.NoShrink(true), s.NoWrap(true))
		ui.Spacer()
		ui.DynamicOn(about.Get, func(thread string) {
			if thread != "" {
				textBtn("打开对话", func() { w.pane.Set(pane{task: id, thread: thread, talking: true}) }).Style(s.Margin(0, -sp8, 0, 0))
			}
		})
	})
	ui.Text(func() string { return feature().Title }).Selectable().Style(typeTitle)
	summary := func() string {
		f := feature()
		if t := data.Get(); t != nil && t.Summary != "" {
			return t.Summary
		}
		if f.Notes != "" {
			return firstLine(f.Notes)
		}
		if tid := about.Get(); tid != "" {
			return firstLine(a.status(tid).Reply)
		}
		return firstLine(a.status(lastThread(f).ID).Reply)
	}
	ui.Show(func() bool { return summary() != "" }, func() {
		ui.Text(summary).Selectable().Style(typeBody, s.TextColor(colorSoft), s.Margin(sp8, 0, 0, 0))
	})
	ui.Show(func() bool { return feature().Archived }, func() {
		card(colorWash, func() {
			ui.Text("这条任务已归档，会话已关闭。").Style(typeUI)
			fillBtn(always("取消归档"), func() {
				w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: id}, nil)
			}).Disabled(a.locked).Style(s.AlignSelf(s.Start))
		})
	})
	ui.Show(func() bool {
		f := feature()
		return f.Status == "review" && !f.Archived && markOf(f, a.live.Get()) == "review"
	}, func() {
		hbox(s.Margin(sp16, 0, 0, 0)).Children(func() {
			fillBtn(always("标为已完成"), func() { w.setStatus(project, id, "done") }).Disabled(a.locked)
		})
	})
}

// card holds what the user can act on, above the rest of a page.
func card(back s.Color, body func()) ui.Element {
	return vbox(s.Margin(sp20, 0, 0, 0), s.Padding(sp16+2, sp20), s.Gap(sp12), s.Radius(rad12), s.Background(back)).Children(body)
}

func section(name string, note func() string) {
	hbox(s.Margin(sp28, 0, sp10, 0), s.Gap(sp8)).Children(func() {
		ui.Text(name).Style(typeUIStrong, s.NoShrink(true))
		if note != nil {
			ui.Text(note).Style(typeCaption, s.TextColor(colorFaint), tabular, flex, oneLine)
		}
	})
}

// assign starts a thread by hand, for a task that the user wrote down.
func (w *window) assign(project, id string) {
	p := w.pick(project + "/" + id)
	popOpen := ui.NewSignal(false)
	only := ui.NewSignal(false)
	card(colorWash, func() {
		ui.Text("交给谁做").Style(typeHeading)
		ui.Checkbox(only, "只查不改，用项目目录").Style(typeUI)
		hbox(s.Gap(sp8), s.Width(s.Fill)).Children(func() {
			w.agentPickerWith(project, false, p, popOpen)
			ui.Spacer()
			fillBtn(always("开始"), func() {
				q := p.request("start", project)
				q.Feature, q.ReadOnly = id, only.Peek()
				w.write("正在启动", q, func(rpc.Response) { p.open.Set(false) })
			}).Disabled(w.app.locked)
		})
	})
}

func (w *window) threadPart(project, id, thread string, data *ui.Signal[*rpc.Task]) {
	a := w.app
	t := threadOf(w.peek(), thread)
	terminal := func() {
		w.terminal(project, thread).Set(true)
		w.pane.Set(pane{task: id, thread: thread, talking: true})
	}
	outputs := func() []rpc.Output {
		if t := data.Get(); t != nil {
			return t.Outputs
		}
		return nil
	}
	w.askCard(project, thread, terminal)
	w.stopCard(project, thread, terminal)
	w.queueNotes(project, thread)
	ui.DynamicOn(func() rpc.Output {
		for _, o := range outputs() {
			if o.Kind == "image" && o.Status != "deleted" {
				return o
			}
		}
		return rpc.Output{}
	}, func(o rpc.Output) {
		if o.Path != "" {
			w.picture(project, id, o)
		}
	})
	w.steps(thread)
	ui.Show(func() bool { return len(outputs()) > 0 }, func() {
		section("产出", func() string {
			if t := data.Get(); t != nil && t.Dirty {
				return strings.TrimPrefix(threadOf(w.project(), thread).Branch+" · 有改动还没提交", " · ")
			}
			return threadOf(w.project(), thread).Branch
		})
		ui.For(outputs, func(o rpc.Output) string { return o.Thread + "/" + o.Path }, func(o rpc.Output) { w.outputRow(id, o) })
	})
	ui.Show(func() bool { return a.status(thread).Reply != "" }, func() {
		hbox(s.Margin(sp28, 0, sp10, 0), s.Gap(sp8)).Children(func() {
			ui.Text("最近回报").Style(typeUIStrong, s.NoShrink(true))
			w.threadIcon(t, 14, colorSoft)
		})
		ui.DynamicOn(func() string { return a.status(thread).Reply }, func(reply string) { markdown.View(reply, &proseSmall) })
	})
	others := func() []projects.Thread {
		f, _ := taskOf(w.project(), id)
		return slices.DeleteFunc(slices.Clone(f.Threads), func(o projects.Thread) bool { return o.ID == thread })
	}
	ui.Show(func() bool { return len(others()) > 0 }, func() {
		section("其他线程", nil)
		ui.For(others, func(o projects.Thread) string { return o.ID }, func(o projects.Thread) {
			press(fmt.Sprintf("线程 #%d", o.N), func() {
				w.pane.Set(pane{task: id, thread: o.ID, talking: true})
			}, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Margin(0, -sp8)).Children(func() {
				hbox(s.Gap(sp6), s.Width(s.Fill)).Children(func() {
					ui.Text(fmt.Sprintf("#%d", o.N)).Style(typeUI, s.TextColor(colorSoft), tabular, s.NoShrink(true))
					w.threadIcon(o, 14, colorSoft)
					ui.Text(func() string { return stateText(a.status(o.ID)) }).Style(typeUI, s.TextColor(colorSoft), flex, oneLine)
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
		return waitingRows(w.project(), thread, nil, a.status(thread).Queue)
	}, func(r row) string { return r.key + r.title }, func(r row) { w.row(t, r, nil) })
}

// steps is the agent's own checklist. Once many are finished only the last of
// them stay in sight.
func (w *window) steps(thread string) {
	a := w.app
	type key struct {
		id   int
		todo harness.Todo
		live string
	}
	split := func() (early, shown []key) {
		v := a.status(thread)
		var done []key
		for i, t := range v.Todos {
			if t.State == "done" {
				done = append(done, key{id: i, todo: t})
			} else {
				shown = append(shown, key{i, t, threadMark(v.State)})
			}
		}
		if len(done) > 2*shownSteps {
			early, done = done[:len(done)-shownSteps], done[len(done)-shownSteps:]
		}
		return early, append(done, shown...)
	}
	line := func(k key) {
		state, ink, w := "todo", colorFaint, s.Regular
		switch k.todo.State {
		case "done":
			state, ink = "done", colorSoft
		case "working":
			state, ink, w = "doing", colorInk, s.Medium
			if k.live == "error" || k.live == "stopped" {
				state = k.live
			}
		}
		hbox(s.Gap(sp12), s.MinHeight(30), s.Align(s.Start), s.Padding(sp4, 0)).Children(func() {
			hbox(s.Height(22)).Children(func() { mark(state, markSize, .3) })
			ui.Text(k.todo.Text).Style(tx(14, 22, w, ink), flex)
		})
	}
	ui.Show(func() bool { return len(a.status(thread).Todos) > 0 }, func() {
		section("步骤", func() string {
			done, all := 0, a.status(thread).Todos
			for _, t := range all {
				if t.State == "done" {
					done++
				}
			}
			return fmt.Sprintf("%d / %d", done, len(all))
		})
		open := ui.NewSignal(false)
		early := func() []key { e, _ := split(); return e }
		ui.Show(func() bool { return len(early()) > 0 }, func() {
			press("较早的几步", func() { open.Set(!open.Peek()) }, s.Height(30), s.Gap(sp12)).Children(func() {
				hbox(s.Width(markSize), s.Justify(s.Center)).Children(func() { turn(open.Get, 14) })
				ui.Text(func() string { return fmt.Sprintf("较早的 %d 步", len(early())) }).Style(typeUI, s.TextColor(colorFaint), tabular)
			})
			ui.Show(open, func() { ui.For(early, func(k key) int { return k.id }, line) })
		})
		ui.For(func() []key { _, l := split(); return l }, func(k key) key { return k }, line)
	})
}

// picture shows the first image that a task made, as it will be looked at.
func (w *window) picture(project, id string, o rpc.Output) {
	pic := ui.NewSignal[*ui.Bitmap](nil)
	alive := true
	ui.OnCleanup(func() { alive = false })
	w.app.call(rpc.Request{Op: "output", Project: project, Thread: o.Thread, Path: o.Path}, func(r rpc.Response, err error) {
		if !alive || err != nil {
			return
		}
		if b, err := ui.DecodeBitmap(r.Data); err == nil {
			pic.Set(b)
		}
	})
	ui.DynamicOn(pic.Get, func(b *ui.Bitmap) {
		if b == nil {
			return
		}
		press("看大图", func() { w.pane.Set(pane{task: id, thread: o.Thread, output: o.Path}) },
			s.Margin(22, 0, 0, 0), s.Width(s.Fill), s.Height(previewH), s.Padding(sp16), s.Radius(rad12), s.Background(colorWash), s.Justify(s.Center),
		).Children(func() { ui.Image(b).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)) })
	})
}

func (w *window) outputRow(id string, o rpc.Output) {
	b := press(outputName(o), func() {
		if o.Kind == "link" {
			w.ctx.OpenURL(o.Path)
			return
		}
		w.pane.Set(pane{task: id, thread: o.Thread, output: o.Path})
	}, s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Stretch), s.BorderWidth(hair, 0, 0, 0), s.BorderColor(colorLine), s.Radius(0), s.Hover(s.Opacity(.8)))
	if o.Kind == "binary" || o.Status == "deleted" && o.Kind != "code" {
		b.Disabled(true)
	}
	b.Children(func() {
		hbox(s.Height(40), s.Gap(sp10)).Children(func() {
			svg := map[string]*ui.SVG{"image": icoImage, "link": icoExternalLink, "code": icoCode}[o.Kind]
			if svg == nil {
				svg = icoFileText
			}
			icon(svg, iconSize, colorSoft)
			ui.Text(outputName(o)).Style(typeUIStrong, flex, oneLine)
			if note := map[string]string{"added": "新增", "new": "新增，未提交", "deleted": "已删除"}[o.Status]; note != "" {
				ui.Text(note).Style(typeCaption, s.NoShrink(true))
			}
			if o.Added > 0 {
				ui.Text(fmt.Sprintf("+%d", o.Added)).Style(typeMonoSmall, s.TextColor(colorReady), s.NoShrink(true))
			}
			if o.Removed > 0 {
				ui.Text(fmt.Sprintf("−%d", o.Removed)).Style(typeMonoSmall, s.TextColor(colorBad), s.NoShrink(true))
			}
		})
		if o.Preview != "" {
			pad := sp8
			if o.Status == "changed" {
				pad = 0
			}
			vbox(s.Radius(rad8), s.BorderWidth(hair), s.BorderColor(colorLine), s.Overflow(s.Clip), s.Padding(pad, 0), s.Margin(0, 0, sp12, 0)).Children(func() {
				for _, line := range strings.Split(o.Preview, "\n") {
					codeLine(line, o.Status == "changed", false)
				}
			})
		}
	})
}

// codeLine is one line of a file, or of a diff, where its sign stands in a
// strip of its own.
func codeLine(line string, diff, wrap bool) {
	sign, back, strip, signInk, ink := "", s.Transparent, s.Transparent, colorFaint, colorBody
	if diff && line != "" {
		switch line[0] {
		case '+':
			sign, back, strip, signInk, ink = "+", colorAdd, colorAddMark, colorOnAdd, colorInk
		case '-':
			sign, back, strip, signInk, ink = "−", colorDel, colorDelMark, colorBad, colorSoft
		}
		if sign != "" || line[0] == ' ' {
			line = line[1:]
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Stretch), s.Background(back)).Children(func() {
		if diff {
			hbox(s.Width(sp24), s.NoShrink(true), s.Align(s.Start), s.Justify(s.Center), s.Background(strip)).Children(func() {
				ui.Text(sign).Style(typeMono, s.FontWeight(s.Medium), s.TextColor(signInk))
			})
		}
		body := ui.Text(line).Style(typeMono, s.TextColor(ink), flex, s.Padding(0, sp12, 0, sp10))
		if wrap {
			body.Selectable()
		} else {
			body.Style(oneLine)
		}
	})
}

func (w *window) outputView(project string, p pane) {
	w.paneBar(sp12, func() {
		w.backButton("返回", "返回任务页")
		ui.Text(p.output).Selectable().Style(typeUI, s.TextColor(colorSoft), flex, oneLine)
	})
	hline()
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
			vbox(flex, s.Padding(sp20)).Children(func() { ui.Text(problem).Style(typeCaption) })
			return
		}
		switch r.Kind {
		case "image":
			pic, err := ui.DecodeBitmap(r.Data)
			if err != nil {
				ui.Text("这张图读不了。").Style(typeCaption, s.Padding(sp20))
				return
			}
			ui.Image(pic).Fit(ui.Contain).Style(s.Width(s.Fill), flex, s.Padding(sp20))
		case "doc":
			ui.ScrollView().Style(flex, s.Padding(sp20, sp28)).Children(func() { markdown.View(r.Text, &proseSmall) })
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
				if r.Kind == "diff" && strings.HasPrefix(line.text, "@@") {
					ui.Text(line.text).Selectable().Style(typeMonoSmall, s.TextColor(colorFaint), s.Width(s.Fill), s.Padding(sp12, sp12, sp4, 34))
					return
				}
				codeLine(line.text, r.Kind == "diff", true)
			}).EstimatedRowHeight(estCodeLineH).Style(flex, s.Padding(sp8, 0))
		}
	})
}

// threadView is the whole conversation of one thread.
func (w *window) threadView(project string, p pane) {
	a := w.app
	t := a.talk(project, p.thread)
	term := w.terminal(project, p.thread)
	th := threadOf(w.peek(), p.thread)
	w.paneBar(sp12, func() {
		w.backButton("返回", "返回任务页")
		ui.Text(func() string { f, _ := taskOf(w.project(), p.task); return f.Title }).Style(typeUIStrong, flex, oneLine)
		if th.Agent != "agy-acp" {
			w.termSwitch(t, term)
		}
	})
	vbox(s.Padding(0, sp20, sp10, sp20), s.NoShrink(true)).Children(func() {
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
		hbox(s.Gap(sp6)).Children(func() {
			w.threadIcon(th, 14, colorSoft)
			ui.Text(func() string { return pageStateText(a.status(p.thread)) }).Style(typeCaption, flex, oneLine)
		})
		ui.Text(where).Selectable().Style(typeMicro, oneLine)
	})
	hline()
	w.conversation(t, func() []row {
		return append(withTimeLabels(messageRows(p.thread, t.messages.Get(), nil)), waitingRows(projects.Project{}, p.thread, t.bubbles.Get(), a.status(p.thread).Queue)...)
	}, "还没有对话。写一句话就开始。", false)
	vbox(s.Padding(0, sp20, sp12, sp20)).Children(func() {
		show := func() { term.Set(true); t.fetchScreen() }
		w.askCard(project, p.thread, show)
		w.stopCard(project, p.thread, show)
	})
	w.replyBox(t, always("直接跟这条线程说"), func() string { return w.whyNot(p.thread) }, t.say, "消息草稿", sp20)
}

// termSwitch turns a conversation into its terminal and back.
func (w *window) termSwitch(t *talk, term *ui.Signal[bool]) {
	ui.Show(term, func() {
		iconBtn(icoMessage, "对话", "返回对话", func() { term.Set(false) })
	}, func() {
		iconBtn(icoTerminal, "终端", "查看终端", func() { term.Set(true); t.fetchScreen() })
	})
}

// conversation shows the messages of a talk, or its terminal.
func (w *window) conversation(t *talk, rows func() []row, empty string, centered bool) {
	term := w.terminal(t.project, t.thread)
	w.follow(t)
	ui.DynamicOn(func() string {
		proj, _ := find(w.app.state.Get(), t.project)
		isACP := threadOf(proj, t.thread).Agent == "agy-acp"
		switch {
		case !isACP && term.Get():
			return "terminal"
		case !isACP && t.problem.Get() == "record" && len(t.messages.Get()) == 0:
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

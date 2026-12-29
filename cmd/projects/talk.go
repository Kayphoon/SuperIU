package main

import (
	"crypto/rand"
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

var agentNames = map[string]string{"claude": "Claude Code", "agy": "agy", "agy-acp": "agy ACP", "codex": "Codex", "pi": "Pi"}

// talk is one conversation, shared across all windows while the app runs.
// Showing it again, opening it in another window, or closing a window never
// drops a draft, pending bubble, or loaded message.
type talk struct {
	a               *app
	project, thread string
	draft           *ui.Signal[string]
	messages        *ui.Signal[[]harness.Message]
	loaded          *ui.Signal[bool]
	more            *ui.Signal[bool]
	problem         *ui.Signal[string] // why the record cannot be shown
	screen          *ui.Signal[string]
	bubbles         *ui.Signal[[]bubble]
	next            string
	reading, again  bool
	pressing        *ui.Signal[bool]
}

func (a *app) talk(project, thread string) *talk {
	key := project + "/" + thread
	if t := a.talks[key]; t != nil {
		return t
	}
	t := &talk{
		a: a, project: project, thread: thread, draft: ui.NewSignal(""), messages: ui.NewSignalFunc[[]harness.Message](nil, nil),
		loaded: ui.NewSignal(false), more: ui.NewSignal(false), problem: ui.NewSignal(""), screen: ui.NewSignal(""),
		bubbles: ui.NewSignalFunc[[]bubble](nil, slices.Equal), pressing: ui.NewSignal(false),
	}
	a.talks[key] = t
	return t
}

// fetch reads what is new. Calls while one is under way end in one more read.
func (t *talk) fetch() {
	if t.thread == "" {
		return
	}
	if t.reading {
		t.again = true
		return
	}
	t.reading = true
	t.a.call(rpc.Request{Op: "messages", Project: t.project, Thread: t.thread, After: t.next}, func(res rpc.Response, err error) {
		t.reading = false
		switch {
		case err == nil:
			t.next = res.Next
			list := res.Messages
			if !res.Reset {
				list = append(slices.Clone(t.messages.Peek()), list...)
			} else {
				t.more.Set(res.More)
			}
			if res.Reset || len(res.Messages) > 0 {
				t.messages.Set(list)
			}
			t.bubbles.Set(settle(t.bubbles.Peek(), list))
			t.loaded.Set(true)
			t.problem.Set("")
		case strings.HasPrefix(res.Error, "no unambiguous current session record"):
			t.loaded.Set(true)
			if len(t.messages.Peek()) == 0 {
				t.problem.Set("record")
				t.fetchScreen()
			}
		case res.Error != "":
			t.problem.Set(explain(err))
		}
		// Without a connection the messages stay, and the next change of the
		// live view reads again.
		if t.again {
			t.again = false
			t.fetch()
		}
	})
}

func (t *talk) fetchScreen() {
	t.a.call(rpc.Request{Op: "screen", Project: t.project, Thread: t.thread}, func(res rpc.Response, err error) {
		if err == nil {
			t.screen.Set(strings.TrimRight(strings.ToValidUTF8(res.Text, "\uFFFD"), "\n "))
		}
	})
}

// follow reads the conversation while this window shows it and its thread moves.
func (w *window) follow(t *talk) {
	type key struct {
		size, since int64
		state       string
		queued      int
	}
	a := w.app
	term := w.terminal(t.project, t.thread)
	ui.Watch(func() key {
		v := a.status(t.thread)
		return key{v.Size, v.Since, v.State, len(v.Queue)}
	}, func(key, key) { t.fetch() })
	var cancel func()
	alive := true
	w.ctx.Post(func() {
		if alive {
			t.fetch()
		}
	})
	// A record can be found some time after its thread began, and a terminal
	// changes without a record.
	var tick func()
	tick = func() {
		cancel = w.ctx.After(3*time.Second, func() {
			if !alive {
				return
			}
			if term.Peek() || t.problem.Peek() == "record" {
				t.fetchScreen()
			}
			if v := a.live.Peek()[t.thread]; !t.loaded.Peek() || t.problem.Peek() != "" || v.Size == 0 && v.State != "ended" {
				t.fetch()
			}
			tick()
		})
	}
	tick()
	ui.OnCleanup(func() {
		alive = false
		cancel()
	})
}

func (t *talk) setBubble(id string, change func(*bubble)) {
	list := slices.Clone(t.bubbles.Peek())
	for i := range list {
		if list[i].id == id {
			wasFailed := list[i].state == "failed"
			oldHad, text := list[i].had, list[i].text
			change(&list[i])
			if !wasFailed && list[i].state == "failed" {
				for j := i + 1; j < len(list); j++ {
					if sameText(list[j].text, text) && list[j].had > oldHad {
						list[j].had--
					}
				}
			}
			break
		}
	}
	t.bubbles.Set(list)
}

func (t *talk) dropBubble(id string) {
	list := slices.Clone(t.bubbles.Peek())
	for i := range list {
		if list[i].id == id {
			if list[i].state != "failed" {
				oldHad, text := list[i].had, list[i].text
				for j := i + 1; j < len(list); j++ {
					if sameText(list[j].text, text) && list[j].had > oldHad {
						list[j].had--
					}
				}
			}
			list = slices.Delete(list, i, i+1)
			break
		}
	}
	t.bubbles.Set(list)
}

// send shows the words at once and types them on dev. If the outcome is
// unclear they stay, marked, and are never sent again by themselves.
func (t *talk) send(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	b := bubble{id: rand.Text(), text: text, state: "sending", had: countText(t.messages.Peek(), text), at: t.a.now().UnixMilli()}
	for _, other := range t.bubbles.Peek() {
		if sameText(other.text, text) && other.state != "failed" {
			b.had++
		}
	}
	t.bubbles.Set(append(slices.Clone(t.bubbles.Peek()), b))
	t.a.call(rpc.Request{Op: "send", Project: t.project, Thread: t.thread, Text: text}, func(res rpc.Response, err error) {
		t.setBubble(b.id, func(b *bubble) {
			switch {
			case err == nil:
				b.state = res.Delivery
			case res.Error != "" && res.Delivery == "":
				b.state, b.why = "failed", explain(err)
			default:
				b.state, b.why = "uncertain", explain(err)
			}
		})
		t.fetch()
	})
}

var bubbleNotes = map[string]string{
	"sending": "发送中…", "queued": "已排队", "waiting": "等它启动好就发", "uncertain": "未确认送达", "failed": "没发出去",
}

const longText = 3000

// rowPad is the room above and below one entry of a conversation.
func rowPad(kind string) (top, bottom float32) {
	switch kind {
	case "user", "relay", "pending", "waiting":
		return 20, sp10
	case "assistant":
		return sp12, sp6
	case "tools", "report", "homeReport", "brief", "note", "tidy":
		return sp2, sp2
	case "task", "ask":
		return 0, 0
	case "time":
		return sp24, sp2
	}
	return sp8, sp8
}

func (w *window) row(t *talk, r row, hold func()) {
	a := w.app
	openKey := func(k string) string { return t.project + "/" + t.thread + "/" + k }
	fold := func(title string, body func()) {
		open := w.isOpened(openKey(r.key))
		vbox(s.Grow(1)).Children(func() {
			press(title, func() {
				if hold != nil {
					hold()
				}
				open.Set(!open.Peek())
			}, s.Height(iconBtnSize), s.Gap(sp4), s.AlignSelf(s.Start)).Children(func() {
				ui.Text(title).Style(typeUI, s.TextColor(colorFaint), oneLine)
				turn(open.Get, 13)
			})
			ui.Show(open, func() {
				vbox(s.Padding(sp12, sp16), s.Margin(sp4, 0, sp8, 0), s.Gap(sp10), s.Radius(rad12), s.Background(colorWash)).Children(body)
			})
		})
	}
	mine := func(head, words string, note func()) {
		vbox(s.Grow(1), s.Align(s.End), s.Gap(sp4)).Children(func() {
			if head != "" {
				ui.Text(head).Style(typeCaption)
			}
			vbox(s.MaxWidth(bubbleMaxW), s.Padding(sp10, sp16), s.Radius(rad12), s.Background(colorWash), s.Gap(sp8)).Children(func() {
				w.long(t, r.key, words, hold, func(words string) { ui.Text(words).Selectable().Style(typeInput) })
			})
			if note != nil {
				hbox(s.Gap(sp2)).Children(note)
			}
		})
	}
	switch r.kind {
	case "time":
		ui.Text(r.text).Style(typeCaption, s.TextColor(colorFaint), tabular, s.Grow(1), s.TextAlign(s.Center))
	case "user":
		mine("", r.text, nil)
	case "relay":
		mine("SuperIU 助手转来", r.text, nil)
	case "assistant":
		vbox(s.Grow(1), s.Basis(0), s.Overflow(s.Clip)).Children(func() { markdown.View(r.text, &prose) })
	case "notice":
		ui.Text(r.text).Selectable().Style(typeCaption, s.Grow(1), s.TextAlign(s.Center))
	case "divider":
		hbox(s.Grow(1), s.Gap(sp12)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Height(hair), s.Background(colorLine))
			hbox(s.Gap(sp4)).Children(func() {
				if r.item != "" {
					w.agentIcon(r.item, 14, colorSoft).Label(r.text).Tooltip(r.text)
				}
				ui.Text(r.title).Style(typeCaption, s.TextColor(colorFaint))
			})
			ui.Box().Style(s.Grow(1), s.Height(hair), s.Background(colorLine))
		})
	case "tools":
		fold(r.title, func() {
			for _, m := range r.calls {
				callView(m)
			}
		})
	case "report":
		title := "线程回报"
		if r.title != "" {
			title += "：" + r.title
		}
		fold(title, func() { ui.Text(r.text).Selectable().Style(typeUI) })
	case "homeReport":
		title := "项目回报"
		if r.title != "" {
			title += "：" + r.title
		}
		fold(title, func() {
			ui.Text(r.text).Selectable().Style(typeUI)
			if len(r.targets) > 0 {
				ui.DynamicOn(func() string {
					var ids []string
					st := a.state.Get()
					for _, target := range r.targets {
						if proj, ok := find(st, target.id); ok && !proj.Archived {
							ids = append(ids, target.id)
						}
					}
					return strings.Join(ids, "\x00")
				}, func(joined string) {
					if joined == "" {
						return
					}
					openIDs := strings.Split(joined, "\x00")
					hbox(s.Gap(sp6), s.Wrap(true)).Children(func() {
						for _, target := range r.targets {
							if slices.Contains(openIDs, target.id) {
								sideBtn("打开 "+target.name, func() { w.selectProject(target.id) })
							}
						}
					})
				})
			}
		})
	case "brief":
		fold("自动附上的说明，里面有项目指令和记忆", func() { ui.Text(r.text).Selectable().Style(typeUI) })
	case "earlier":
		hbox(s.Grow(1), s.Justify(s.Center)).Children(func() {
			textBtn(r.title, func() { a.talk(t.project, r.item).fetch() })
		})
	case "task":
		w.dispatchLine(t.project, r.item)
	case "ask":
		w.askLine(r.item, r.title, r.text)
	case "note":
		hbox(s.Grow(1), s.Gap(sp8)).Children(func() {
			icon(icoCheck, 14, colorFaint)
			if r.old != "" {
				ui.Text("改了记忆："+r.old+" → "+r.text).Style(typeUI, s.TextColor(colorSoft), s.MinWidth(0))
				ui.Text("·").Style(typeUI, s.TextColor(colorFaint))
			} else {
				ui.Text("记住了："+r.text).Style(typeUI, s.TextColor(colorSoft), s.MinWidth(0))
			}
			textBtn("撤回", func() {
				w.write("撤回记忆", rpc.Request{Op: "forget", Project: t.project, Item: r.item}, nil)
			}).Disabled(a.locked)
		})
	case "tidy":
		hbox(s.Grow(1), s.Gap(sp8)).Children(func() {
			icon(icoCheck, 14, colorFaint)
			ui.Text(r.text).Style(typeUI, s.TextColor(colorSoft), s.MinWidth(0))
			textBtn("看改动", func() {
				w.isOpened("tidyDiff:" + t.project).Set(true)
				w.show(settings, "")
			})
			ui.DynamicOn(func() string {
				p, _ := find(a.state.Get(), t.project)
				if len(p.Tidies) == 0 {
					return ""
				}
				last := p.Tidies[len(p.Tidies)-1]
				if last.ID == r.item && !last.Undone {
					return "undo"
				}
				for _, td := range p.Tidies {
					if td.ID == r.item && td.Undone {
						return "undone"
					}
				}
				return ""
			}, func(st string) {
				switch st {
				case "undo":
					textBtn("撤回", func() {
						w.write("撤回整理", rpc.Request{Op: "undoTidy", Project: t.project, Item: r.item}, nil)
					}).Disabled(a.locked)
				case "undone":
					ui.Text("已撤回").Style(typeCaption)
				}
			})
		})
	case "pending":
		mine("", r.text, func() {
			ui.Text(func() string {
				for _, b := range t.bubbles.Get() {
					if b.id == r.item {
						if b.why != "" {
							return bubbleNotes[b.state] + "。" + b.why
						}
						return bubbleNotes[b.state]
					}
				}
				return ""
			}).Style(typeCaption, s.TextColor(deliveryInk(r.title)))
			switch r.title {
			case "failed":
				textBtn("重新发送", func() { t.dropBubble(r.item); t.send(r.text) })
				textBtn("放回输入框", func() { t.dropBubble(r.item); t.restore(r.text) })
			case "uncertain":
				textBtn("放回输入框", func() { t.dropBubble(r.item); t.restore(r.text) })
				textBtn("知道了", func() { t.dropBubble(r.item) })
			}
		})
	case "waiting":
		mine(r.head, r.text, func() {
			ui.Text(map[string]string{"queued": "等它能收的时候发", "sending": "正在发…", "uncertain": "未确认送达，没有自动重发"}[r.title]).Style(typeCaption, s.TextColor(deliveryInk(r.title)))
			act := func(op string) func() {
				return func() {
					a.call(rpc.Request{Op: op, Project: t.project, Thread: r.thread, Item: r.item}, func(_ rpc.Response, err error) {
						if err != nil && !w.closed {
							w.problem.Set(explain(err))
						}
					})
				}
			}
			if r.title == "uncertain" {
				textBtn("重新发送", act("resend"))
			}
			if r.title != "sending" {
				textBtn("不发了", act("discard"))
			}
		})
	}
}

func (w *window) askLine(projectID, askID, text string) {
	type line struct {
		name, mark, status string
		clickable          bool
	}
	ui.DynamicOn(func() line {
		st := w.app.state.Get()
		proj, ok := findAny(st, projectID)
		if !ok {
			return line{name: "已删除项目", mark: "archived", status: "已归档"}
		}
		if proj.Archived {
			return line{name: proj.Name, mark: "archived", status: "已归档"}
		}
		done := false
		for _, ask := range proj.Asks {
			if ask.ID == askID {
				done = ask.Done
				break
			}
		}
		if done {
			return line{name: proj.Name, mark: "done", status: "已回报", clickable: true}
		}
		live := w.app.live.Get()
		switch {
		case projectMark(proj, live) == "needs":
			return line{name: proj.Name, mark: "needs", status: "需要你", clickable: true}
		case proj.Held != "":
			return line{name: proj.Name, mark: "stopped", status: "已暂停", clickable: true}
		default:
			return line{name: proj.Name, mark: "doing", status: "进行中", clickable: true}
		}
	}, func(l line) {
		body := func() {
			mark(l.mark, markSize, 0)
			ui.Text("转给 "+l.name).Style(typeUIStrong, s.NoShrink(true), s.NoWrap(true))
			if text != "" {
				ui.Text(text).Style(typeCaption, flex, oneLine).TooltipTruncated()
			} else {
				ui.Spacer()
			}
			ui.Text(l.status).Style(typeCaption, s.TextColor(stateInk(l.mark)), s.NoShrink(true), s.NoWrap(true))
		}
		if l.clickable {
			press("转给 "+l.name, func() { w.selectProject(projectID) }, hoverWash, s.Grow(1), s.Height(iconBtnSize), s.Margin(0, -sp8), s.Padding(0, sp8), s.Gap(sp10)).Children(body)
			return
		}
		hbox(s.Grow(1), s.Height(iconBtnSize), s.Margin(0, -sp8), s.Padding(0, sp8), s.Gap(sp10)).Children(body)
	})
}

// deliveryInk is rose for a message that may not have arrived.
func deliveryInk(state string) s.Color {
	if state == "failed" || state == "uncertain" {
		return colorBad
	}
	return colorFaint
}

func (t *talk) restore(text string) {
	if before := t.draft.Peek(); before != "" {
		text = before + "\n\n" + text
	}
	t.draft.Set(text)
}

// long shows the start of a very long text until the user asks for the rest.
func (w *window) long(t *talk, key, text string, hold func(), show func(string)) {
	if r := []rune(text); len(r) > longText {
		open := w.isOpened(t.project + "/" + t.thread + "/" + key + ":long")
		ui.Show(open, func() { show(text) }, func() {
			show(string(r[:longText]) + "…")
			textBtn("展开全文", func() {
				if hold != nil {
					hold()
				}
				open.Set(true)
			}).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 0, -sp8))
		})
		return
	}
	show(text)
}

func callView(m harness.Message) {
	switch {
	case m.Role == "thinking":
		ui.Text(m.Text).Selectable().Style(typeUI, s.TextColor(colorSoft))
	case m.Kind == "result":
		text := m.Text
		if text == "" {
			text = "（没有输出）"
		}
		if r := []rune(text); len(r) > 1500 {
			text = string(r[:1500]) + "…"
		}
		color := colorSoft
		if m.Failed {
			color = colorBad
		}
		ui.Text(text).Selectable().Style(typeMonoSmall, s.TextColor(color))
	default:
		title := m.Title
		if title == "" {
			title = "工具"
		}
		ui.Text(title).Selectable().Style(typeUI)
	}
}

// history is the scrolling part. rows is derived by the view that shows it.
func (w *window) history(t *talk, rows func() []row, empty string, centered bool) {
	list := ui.NewMemoFunc(rows, func(a, b []row) bool { return slices.EqualFunc(a, b, row.equal) })
	ui.Column().Style(flex, s.MinHeight(0)).Children(func() {
		ui.Show(t.more, func() {
			ui.Text("前面还有更早的内容，只显示最近的部分。").Style(typeCaption, s.Padding(sp8, sp16), s.TextAlign(s.Center))
		})
		ui.Show(func() bool { return len(list.Get()) == 0 }, func() {
			ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp20)).Children(func() {
				ui.Text(func() string {
					if !t.loaded.Get() && t.thread != "" {
						return "正在读取…"
					}
					return empty
				}).Style(typeCaption)
			})
		})
		var shown *ui.ListElement[row, string]
		hold := func() {
			if shown != nil {
				shown.HoldPlace()
			}
		}
		shown = ui.List(list, func(r row) string { return r.key }, func(r row, _ ui.ListRow) {
			top, bottom := rowPad(r.kind)
			side, width := sp20, float32(0)
			if centered {
				side, width = sp36, chatMaxW
			}
			hbox(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				line := ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(top, side, bottom, side))
				if width > 0 {
					line.Style(s.MaxWidth(width))
				}
				line.Children(func() { w.row(t, r, hold) })
			})
		}).FollowEnd().EstimatedRowHeight(estChatRowH)
		shown.Element.TrackScroll(w.scrollState("talk:" + t.project + "/" + t.thread))
		shown.Style(flex, s.Padding(0, 0, sp16, 0))
		ui.Show(func() bool { return !shown.AtEnd() && len(list.Get()) > 0 }, func() {
			press("回到最新", shown.ScrollToEnd, sheet, s.Radius(radFull), s.Height(30), s.Padding(0, 14),
				s.Position(s.Absolute), s.Right(sp20), s.Bottom(sp12)).Children(func() {
				ui.Text("回到最新").Style(tx(12, 18, s.Medium, colorSoft))
			})
		})
	})
}

// rawScreen shows the terminal as text, for a thread without a record and for
// signing in.
func (w *window) rawScreen(t *talk, note string) {
	vbox(flex, s.Gap(sp8), s.Padding(sp12, sp20)).Children(func() {
		if note != "" {
			ui.Text(note).Style(typeUI, s.TextColor(colorSoft))
		}
		ui.ScrollView().FollowEnd().Style(flex, s.Padding(sp12, sp16), s.Radius(rad12), s.Background(colorWash)).Children(func() {
			ui.Text(func() string {
				if words := t.screen.Get(); words != "" {
					return words
				}
				return "终端暂无输出。"
			}).Selectable().Style(typeMono)
		})
	})
}

func (w *window) keys(t *talk) {
	hbox(s.Gap(sp6), s.Padding(0, sp20, sp12, sp20), s.Wrap(true), s.NoShrink(true)).Children(func() {
		for _, k := range []struct{ text, key string }{{"回车", "enter"}, {"退出键", "escape"}, {"↑", "up"}, {"↓", "down"}, {"中断 Ctrl+C", "ctrl+c"}} {
			lineBtn(k.text, func() {
				t.pressing.Set(true)
				w.app.call(rpc.Request{Op: "key", Project: t.project, Thread: t.thread, Key: k.key}, func(_ rpc.Response, err error) {
					t.pressing.Set(false)
					if err != nil && !w.closed {
						w.problem.Set("按键没有送到。" + explain(err))
					}
					t.fetchScreen()
				})
			}).Disabled(t.pressing).Style(s.Height(iconBtnSize), s.Padding(0, sp12))
		}
	})
}

// draftArea is where a message is written. Enter sends it and Shift+Enter
// breaks the line; the input method keeps its own Enter while it composes.
func (w *window) draftArea(t *talk, label string, hint, blocked func() string, send func(string), look s.Attr) *ui.TextAreaElement {
	var area *ui.TextAreaElement
	area = ui.TextArea(t.draft).Placeholder(hint).Lines(1, composerMaxLines).OnSubmit(func() { submit(t, blocked, send) }).OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 || area.Composing() {
			return false
		}
		if words := strings.TrimSpace(k.Text()); words != "" && blocked() == "" {
			k.SetText("")
			send(words)
		}
		return true
	})
	area.Label(label).Style(bare, s.PlaceholderColor(colorFaint), look)
	return area
}

func submit(t *talk, blocked func() string, send func(string)) {
	if words := strings.TrimSpace(t.draft.Peek()); words != "" && blocked() == "" {
		t.draft.Set("")
		send(words)
	}
}

// sendButton wakes up once there is something to send. While the thread works
// and nothing is written, it stops the thread instead.
func (w *window) sendButton(t *talk, blocked func() string, send func(string)) {
	hasDraft := func() bool { return strings.TrimSpace(t.draft.Get()) != "" }
	canSend := func() bool { return blocked() == "" && hasDraft() }
	box := s.Of(s.Width(30), s.Height(30), s.Justify(s.Center), s.NoShrink(true))
	ui.Show(func() bool {
		return t.thread != "" && t.thread != "first" && w.app.status(t.thread).State == "working" && !hasDraft()
	}, func() {
		press("停止", func() {
			t.pressing.Set(true)
			w.app.call(rpc.Request{Op: "stop", Project: t.project, Thread: t.thread}, func(_ rpc.Response, err error) {
				t.pressing.Set(false)
				if err != nil && !w.closed {
					w.problem.Set("没能停下，请到「终端」里看。")
				}
			})
		}, box, s.Background(colorPick), s.Hover(s.Opacity(.8))).Tooltip("停止当前执行").Disabled(t.pressing).Children(func() {
			ui.Box().Style(s.Width(sp10), s.Height(sp10), s.Radius(sp2), s.Background(colorInk))
		})
	}, func() {
		ink := func(yes, no s.Color) func() s.Color {
			return func() s.Color {
				if canSend() {
					return yes
				}
				return no
			}
		}
		tip := func() string {
			if b := blocked(); b != "" {
				return b
			}
			return "发送消息"
		}
		press("发送", func() { submit(t, blocked, send) }, box, s.Background(ink(colorMainFill, colorPick)), s.Hover(s.Opacity(.9))).
			Tooltip(tip).Disabled(func() bool { return !canSend() }).Children(func() {
			ui.Icon(icoArrowUp).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(ink(colorOnMain, colorFaint)))
		})
	})
}

// composer is where the main chat is written to. tools stand at its lower left.
func (w *window) composer(t *talk, hint, blocked func() string, send func(string), tools func()) *ui.TextAreaElement {
	var area *ui.TextAreaElement
	hbox(s.Width(s.Fill), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		vbox(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Padding(sp12, sp36, sp24, sp36), s.Gap(sp8)).Children(func() {
			whyLine(blocked)
			vbox(sheet, s.Padding(sp12, sp10, sp10, sp16), s.Gap(sp8), s.Width(s.Fill)).Role(ui.RoleGroup).Label("消息输入区").Children(func() {
				area = w.draftArea(t, "消息草稿", hint, blocked, send, s.Of(typeInput, s.Width(s.Fill)))
				hbox(s.Gap(sp4)).Children(func() {
					if tools != nil {
						tools()
					}
					ui.Spacer()
					w.sendButton(t, blocked, send)
				})
			})
		})
	})
	return area
}

// replyBox is one line to a thread, along the bottom of its page.
func (w *window) replyBox(t *talk, hint, blocked func() string, send func(string), label string, left float32) {
	vbox(s.NoShrink(true)).Children(func() {
		hline()
		vbox(s.Padding(sp8+1, sp10, sp8+1, left), s.Gap(sp4)).Children(func() {
			whyLine(blocked)
			hbox(s.Gap(sp8), s.Align(s.End)).Role(ui.RoleGroup).Label("回复输入区").Children(func() {
				w.draftArea(t, label, hint, blocked, send, s.Of(tx(14, 22, s.Regular, colorInk), flex, s.Padding(sp4, 0)))
				w.sendButton(t, blocked, send)
			})
		})
	})
}

const askBlocked = "它在等你选，先回答上面的问题。"

func whyLine(blocked func() string) {
	ui.Show(func() bool {
		b := blocked()
		return b != "" && b != askBlocked
	}, func() {
		ui.Text(blocked).Style(typeCaption)
	})
}

// whyNot explains why a thread cannot take a message right now.
func (w *window) whyNot(thread string) string {
	a := w.app
	if a.offline.Get() {
		return "和 dev 断开了，可以先写着，连上后再发。"
	}
	v := a.status(thread)
	switch {
	case v.State == "ended":
		return "这条会话已退出，先点「恢复」。"
	case v.State == "needs_you" && v.Ask != nil && canWrite(v.Ask):
		if c := a.choices[thread+"/"+v.Ask.ID]; c != nil && (c.sending.Get() || c.answered.Get()) {
			return "正在送出答案…"
		}
		return ""
	case v.State == "needs_you" && v.Ask != nil:
		return askBlocked
	case v.State == "needs_you":
		return "它在终端里等你，先到「终端」处理。"
	}
	return ""
}

func canWrite(a *harness.Ask) bool {
	return slices.ContainsFunc(a.Options, func(o harness.Option) bool { return o.Write })
}

// say sends words to a thread. While its question takes own words, they are
// the answer.
func (t *talk) say(text string) {
	v := t.a.live.Peek()[t.thread]
	if v.State == "needs_you" && v.Ask != nil && canWrite(v.Ask) {
		t.a.answer(t.project, t.thread, *v.Ask, "", text, func(err error) {
			if err != nil {
				t.restore(text)
			}
		})
		return
	}
	t.send(text)
}

func threadOf(p projects.Project, id string) projects.Thread {
	t, _ := p.Thread(id)
	return t
}

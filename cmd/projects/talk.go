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

var agentNames = map[string]string{"claude": "Claude Code", "agy": "agy", "codex": "Codex", "pi": "Pi"}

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

// Markdown never loads a picture that a reply names, because that would tell
// its host what is being read.
var prose = markdown.Options{PreserveLineBreaks: true}

var bubbleNotes = map[string]string{
	"sending": "发送中…", "queued": "已排队", "waiting": "等它启动好就发", "uncertain": "未确认送达", "failed": "没发出去",
}

const longText = 3000

func (w *window) row(t *talk, r row, hold func()) {
	a := w.app
	openKey := func(k string) string { return t.project + "/" + t.thread + "/" + k }
	fold := func(title string, body func()) {
		open := w.isOpened(openKey(r.key))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Button("").Label(title).OnClick(func() {
				if hold != nil {
					hold()
				}
				open.Set(!open.Peek())
			}).Style(quiet, s.Justify(s.Start), s.Padding(4, 8), s.Gap(6), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					if open.Get() {
						return "▾"
					}
					return "▸"
				}).Style(muted, s.NoShrink(true))
				ui.Text(title).Style(muted, s.NoWrap(true), s.MinWidth(0))
			})
			ui.Show(open, func() {
				ui.Column().Style(s.Padding(6, 10), s.Margin(4, 0, 4, 10), s.Gap(8), s.Radius(8), s.Background(s.Palette.Surface)).Children(body)
			})
		})
	}
	mine := func(text string, note func()) {
		ui.Column().Style(s.Grow(1), s.Align(s.End), s.Gap(4), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.MaxWidth(560), s.Padding(10, 14), s.Radius(14), s.Background(picked), s.MinWidth(0), s.Gap(6)).Children(func() {
				w.long(t, r.key, text, hold, func(text string) { ui.Text(text).Selectable() })
			})
			if note != nil {
				note()
			}
		})
	}
	switch r.kind {
	case "user":
		mine(r.text, nil)
	case "assistant":
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(760)).Children(func() { markdown.View(r.text, &prose) })
	case "notice":
		ui.Text(r.text).Selectable().Style(muted, s.Grow(1), s.TextAlign(s.Center))
	case "divider":
		ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(10), s.Padding(6, 0)).Children(func() {
			ui.Divider().Style(s.Grow(1))
			ui.Text(r.title).Style(muted)
			ui.Divider().Style(s.Grow(1))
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
		fold(title, func() { ui.Text(r.text).Selectable().Style(small) })
	case "brief":
		fold("自动附上的说明，里面有项目指令和记忆", func() { ui.Text(r.text).Selectable().Style(small) })
	case "earlier":
		ui.Row().Style(s.Grow(1), s.Justify(s.Center)).Children(func() {
			ui.Button(r.title).OnClick(func() { a.talk(t.project, r.item).fetch() }).Style(quiet)
		})
	case "task":
		w.taskCard(t.project, r.item)
	case "note":
		ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
			ui.Text("记住了："+r.text).Style(muted, s.MinWidth(0))
			ui.Button("撤回").Disabled(a.locked).OnClick(func() {
				w.write("撤回记忆", rpc.Request{Op: "forget", Project: t.project, Item: r.item}, nil)
			}).Style(quiet, s.FontSize(13), s.Padding(2, 8))
		})
	case "pending":
		mine(r.text, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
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
				}).Style(muted)
				switch r.title {
				case "failed":
					ui.Button("重新发送").OnClick(func() { t.dropBubble(r.item); t.send(r.text) }).Style(quiet)
					ui.Button("放回输入框").OnClick(func() { t.dropBubble(r.item); t.restore(r.text) }).Style(quiet)
				case "uncertain":
					ui.Button("放回输入框").OnClick(func() { t.dropBubble(r.item); t.restore(r.text) }).Style(quiet)
					ui.Button("知道了").OnClick(func() { t.dropBubble(r.item) }).Style(quiet)
				}
			})
		})
	case "waiting":
		mine(r.text, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(map[string]string{"queued": "等它能收的时候发", "sending": "正在发…", "uncertain": "未确认送达，没有自动重发"}[r.title]).Style(muted)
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
					ui.Button("重新发送").OnClick(act("resend")).Style(quiet)
				}
				if r.title != "sending" {
					ui.Button("不发了").OnClick(act("discard")).Style(quiet)
				}
			})
		})
	}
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
			ui.Button("展开全文").OnClick(func() {
				if hold != nil {
					hold()
				}
				open.Set(true)
			}).Style(quiet, s.AlignSelf(s.Start))
		})
		return
	}
	show(text)
}

func callView(m harness.Message) {
	switch {
	case m.Role == "thinking":
		ui.Text(m.Text).Selectable().Style(small, s.TextColor(s.Palette.TextMuted))
	case m.Kind == "result":
		text := m.Text
		if text == "" {
			text = "（没有输出）"
		}
		if r := []rune(text); len(r) > 1500 {
			text = string(r[:1500]) + "…"
		}
		color := s.TextColor(s.Palette.TextMuted)
		if m.Failed {
			color = s.TextColor(s.Palette.Danger)
		}
		ui.Text(text).Selectable().Style(mono, color)
	default:
		title := m.Title
		if title == "" {
			title = "工具"
		}
		ui.Text(title).Selectable().Style(small, s.FontWeight(s.Bold))
	}
}

// history is the scrolling part. rows is derived by the view that shows it.
func (w *window) history(t *talk, rows func() []row, empty string) {
	list := ui.NewMemoFunc(rows, func(a, b []row) bool { return slices.EqualFunc(a, b, row.equal) })
	ui.Column().Style(flex, s.MinHeight(0)).Children(func() {
		ui.Show(t.more, func() {
			ui.Text("前面还有更早的内容，只显示最近的部分。").Style(muted, s.Padding(6, 0), s.TextAlign(s.Center))
		})
		ui.Show(func() bool { return len(list.Get()) == 0 }, func() {
			ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(20)).Children(func() {
				ui.Text(func() string {
					if !t.loaded.Get() && t.thread != "" {
						return "正在读取…"
					}
					return empty
				}).Style(muted)
			})
		})
		var shown *ui.ListElement[row, string]
		hold := func() {
			if shown != nil {
				shown.HoldPlace()
			}
		}
		shown = ui.List(list, func(r row) string { return r.key }, func(r row, _ ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 4), s.MinWidth(0)).Children(func() { w.row(t, r, hold) })
		}).FollowEnd().EstimatedRowHeight(60)
		shown.Element.TrackScroll(w.scrollState("talk:" + t.project + "/" + t.thread))
		shown.Style(flex)
		ui.Show(func() bool { return !shown.AtEnd() && len(list.Get()) > 0 }, func() {
			ui.Button("回到最新").OnClick(shown.ScrollToEnd).Style(
				s.Position(s.Absolute), s.Right(16), s.Bottom(10), s.Radius(999), s.Padding(5, 12),
			)
		})
	})
}

// rawScreen shows the terminal as text, for a thread without a record and for
// signing in.
func (w *window) rawScreen(t *talk, note string) {
	ui.Column().Style(flex, s.Gap(8), s.MinHeight(0)).Children(func() {
		if note != "" {
			ui.Text(note).Style(muted)
		}
		ui.ScrollView().FollowEnd().Style(flex, s.Padding(12), s.Radius(10), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(func() string {
				if text := t.screen.Get(); text != "" {
					return text
				}
				return "终端暂无输出。"
			}).Selectable().Style(mono)
		})
	})
}

func (w *window) keys(t *talk) {
	ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
		for _, k := range []struct{ text, key string }{{"回车", "enter"}, {"退出键", "escape"}, {"↑", "up"}, {"↓", "down"}, {"中断 Ctrl+C", "ctrl+c"}} {
			ui.Button(k.text).Disabled(t.pressing).OnClick(func() {
				t.pressing.Set(true)
				w.app.call(rpc.Request{Op: "key", Project: t.project, Thread: t.thread, Key: k.key}, func(_ rpc.Response, err error) {
					t.pressing.Set(false)
					if err != nil && !w.closed {
						w.problem.Set("按键没有送到。" + explain(err))
					}
					t.fetchScreen()
				})
			})
		}
	})
}

// composer sends with Enter and breaks the line with Shift+Enter. The input
// method keeps its own Enter while it composes.
func (w *window) composer(t *talk, hint func() string, blocked func() string, send func(string), extra func()) {
	var area *ui.TextAreaElement
	submit := func() {
		if text := strings.TrimSpace(t.draft.Peek()); text != "" && blocked() == "" {
			t.draft.Set("")
			send(text)
		}
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Show(func() bool { return blocked() != "" }, func() { ui.Text(blocked).Style(muted) })
		area = ui.TextArea(t.draft).Placeholder(hint).Lines(2, 8).OnSubmit(submit).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 || area.Composing() {
				return false
			}
			if text := strings.TrimSpace(k.Text()); text != "" && blocked() == "" {
				k.SetText("")
				send(text)
			}
			return true
		})
		area.Label("消息草稿")
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if extra != nil {
				extra()
			}
			ui.Spacer()
			ui.PrimaryButton("发送").Disabled(func() bool {
				return blocked() != "" || strings.TrimSpace(t.draft.Get()) == ""
			}).OnClick(submit)
		})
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
		return "它在等你选，先回答上面的问题。"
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

func (w *window) stopButton(t *talk) {
	a := w.app
	ui.Show(func() bool { return a.status(t.thread).State == "working" }, func() {
		ui.Button("停止").Disabled(t.pressing).OnClick(func() {
			t.pressing.Set(true)
			a.call(rpc.Request{Op: "stop", Project: t.project, Thread: t.thread}, func(_ rpc.Response, err error) {
				t.pressing.Set(false)
				if err != nil && !w.closed {
					w.problem.Set("没能停下，请到「终端」里看。")
				}
			})
		})
	})
	ui.Show(func() bool { return a.status(t.thread).State == "ended" }, func() {
		ui.Button("恢复").Disabled(a.locked).OnClick(func() {
			w.write("恢复会话", rpc.Request{Op: "revive", Project: t.project, Thread: t.thread}, nil)
		})
	})
}

func threadOf(p projects.Project, id string) projects.Thread {
	t, _ := p.Thread(id)
	return t
}

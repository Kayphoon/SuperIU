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
			}).Style(
				quiet, motion(hoverTransition),
				s.Justify(s.Start), s.Height(navRowH), s.Padding(0, sp8), s.Gap(sp8),
				s.Align(s.Center), s.MinWidth(0),
			).Children(func() {
				glyph(icoChevronRight).Style(
					s.TextColor(colorMuted),
					motion(drawerTransition),
					s.Dynamic(func() s.Attr {
						if open.Get() {
							return s.Rotate(90)
						}
						return s.Attr{}
					}),
				)
				ui.Text(title).Style(typeCaption, s.NoWrap(true), s.MinWidth(0))
			})
			ui.Show(open, func() {
				ui.Column().Style(
					s.Padding(sp8, sp12), s.Margin(sp4, 0, sp4, sp12),
					s.Gap(sp8), s.Radius(rad12),
					s.BorderWidth(1), s.BorderColor(colorBorder),
					s.Background(colorSurface),
				).Children(body)
			})
		})
	}
	mine := func(text string, note func()) {
		ui.Column().Style(s.Grow(1), s.Align(s.End), s.Gap(sp4), s.MinWidth(0)).Children(func() {
			ui.Column().Style(
				s.MaxWidth(bubbleMaxW), s.Padding(sp8, sp16), s.Radius(rad16),
				s.Background(colorSelected), s.MinWidth(0), s.Gap(sp8),
			).Children(func() {
				w.long(t, r.key, text, hold, func(text string) { ui.Text(text).Selectable().Style(typeBody) })
			})
			if note != nil {
				note()
			}
		})
	}
	switch r.kind {
	case "time":
		ui.Row().Style(s.Grow(1), s.Justify(s.Center), s.Padding(sp24, 0)).Children(func() {
			ui.Text(r.text).Style(typeMicro, tabular)
		})
	case "user":
		mine(r.text, nil)
	case "assistant":
		ui.Column().Style(s.Grow(1), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			ui.Column().Style(
				s.MaxWidth(bubbleMaxW), s.MinWidth(0),
				s.Padding(sp8, sp16), s.Radius(rad16),
				s.Background(colorRaised), s.Overflow(s.Clip),
			).Children(func() {
				markdown.View(r.text, &prose)
			})
		})
	case "notice":
		ui.Text(r.text).Selectable().Style(typeCaption, s.Grow(1), s.TextAlign(s.Center))
	case "divider":
		ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(sp12), s.Padding(sp8, 0)).Children(func() {
			ui.Divider().Style(s.Grow(1))
			ui.Text(r.title).Style(typeMicro)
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
		fold(title, func() { ui.Text(r.text).Selectable().Style(typeUI) })
	case "brief":
		fold("自动附上的说明，里面有项目指令和记忆", func() { ui.Text(r.text).Selectable().Style(typeUI) })
	case "earlier":
		ui.Row().Style(s.Grow(1), s.Justify(s.Center)).Children(func() {
			ui.Button(r.title).OnClick(func() { a.talk(t.project, r.item).fetch() }).Style(quiet, motion(hoverTransition), s.Padding(sp4, sp12))
		})
	case "task":
		w.taskCard(t.project, r.item)
	case "note":
		ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(sp8), s.MinWidth(0)).Children(func() {
			ui.Text("记住了："+r.text).Style(typeCaption, s.MinWidth(0))
			ui.Button("撤回").Disabled(a.locked).OnClick(func() {
				w.write("撤回记忆", rpc.Request{Op: "forget", Project: t.project, Item: r.item}, nil)
			}).Style(quiet, motion(hoverTransition), typeCaption, s.Padding(sp4, sp8))
		})
	case "pending":
		mine(r.text, func() {
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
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
				}).Style(typeCaption)
				switch r.title {
				case "failed":
					ui.Button("重新发送").OnClick(func() { t.dropBubble(r.item); t.send(r.text) }).Style(quiet, motion(hoverTransition))
					ui.Button("放回输入框").OnClick(func() { t.dropBubble(r.item); t.restore(r.text) }).Style(quiet, motion(hoverTransition))
				case "uncertain":
					ui.Button("放回输入框").OnClick(func() { t.dropBubble(r.item); t.restore(r.text) }).Style(quiet, motion(hoverTransition))
					ui.Button("知道了").OnClick(func() { t.dropBubble(r.item) }).Style(quiet, motion(hoverTransition))
				}
			})
		})
	case "waiting":
		mine(r.text, func() {
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
				ui.Text(map[string]string{"queued": "等它能收的时候发", "sending": "正在发…", "uncertain": "未确认送达，没有自动重发"}[r.title]).Style(typeCaption)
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
					ui.Button("重新发送").OnClick(act("resend")).Style(quiet, motion(hoverTransition))
				}
				if r.title != "sending" {
					ui.Button("不发了").OnClick(act("discard")).Style(quiet, motion(hoverTransition))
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
			}).Style(quiet, motion(hoverTransition), s.AlignSelf(s.Start))
		})
		return
	}
	show(text)
}

func callView(m harness.Message) {
	switch {
	case m.Role == "thinking":
		ui.Text(m.Text).Selectable().Style(typeUI, s.TextColor(colorMuted))
	case m.Kind == "result":
		text := m.Text
		if text == "" {
			text = "（没有输出）"
		}
		if r := []rune(text); len(r) > 1500 {
			text = string(r[:1500]) + "…"
		}
		color := colorMuted
		if m.Failed {
			color = colorBad
		}
		ui.Text(text).Selectable().Style(typeMonoUI, s.TextColor(color))
	default:
		title := m.Title
		if title == "" {
			title = "工具"
		}
		ui.Text(title).Selectable().Style(typeUIStrong)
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
			padBottom := sp12
			if r.kind == "time" {
				padBottom = 0
			}
			if centered {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(0, sp16, padBottom, sp16), s.MinWidth(0)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.MinWidth(0)).Children(func() {
						w.row(t, r, hold)
					})
				})
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sp16, padBottom, sp16), s.MinWidth(0)).Children(func() {
				w.row(t, r, hold)
			})
		}).FollowEnd().EstimatedRowHeight(estChatRowH)
		shown.Element.TrackScroll(w.scrollState("talk:" + t.project + "/" + t.thread))
		shown.Style(flex)
		ui.Show(func() bool { return !shown.AtEnd() && len(list.Get()) > 0 }, func() {
			ui.Button("回到最新").OnClick(shown.ScrollToEnd).Style(
				motion(hoverTransition),
				s.Position(s.Absolute), s.Right(sp16), s.Bottom(sp12),
				s.Radius(radFull), s.Padding(sp4, sp12),
				s.Background(colorSurface), s.BorderWidth(1), s.BorderColor(colorBorder),
			)
		})
	})
}

// rawScreen shows the terminal as text, for a thread without a record and for
// signing in.
func (w *window) rawScreen(t *talk, note string) {
	ui.Column().Style(flex, s.Gap(sp8), s.Padding(sp12, sp16), s.MinHeight(0)).Children(func() {
		if note != "" {
			ui.Text(note).Style(typeCaption)
		}
		ui.ScrollView().FollowEnd().Style(flex, s.Padding(sp12), s.Radius(rad12), s.Background(colorSurface), s.BorderWidth(1), s.BorderColor(colorBorder)).Children(func() {
			ui.Text(func() string {
				if text := t.screen.Get(); text != "" {
					return text
				}
				return "终端暂无输出。"
			}).Selectable().Style(typeMonoUI)
		})
	})
}

func (w *window) keys(t *talk) {
	ui.Row().Style(s.Gap(sp8), s.Padding(0, sp16, sp8, sp16), s.Wrap(true)).Children(func() {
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
// Height grows from 40 to 200; single-line uses full pill radius, 2+ lines
// use radius 16. When the thread is working and draft is empty, the circular
// 28px action button turns into Stop; with any draft text it stays Send.
func (w *window) composer(t *talk, hint func() string, blocked func() string, send func(string), centered bool) {
	var area *ui.TextAreaElement
	submit := func() {
		if text := strings.TrimSpace(t.draft.Peek()); text != "" && blocked() == "" {
			t.draft.Set("")
			send(text)
		}
	}
	isWorking := func() bool {
		return t.thread != "" && t.thread != "first" && w.app.status(t.thread).State == "working"
	}
	hasDraft := func() bool { return strings.TrimSpace(t.draft.Get()) != "" }
	showStop := func() bool { return isWorking() && !hasDraft() }
	canSend := func() bool { return blocked() == "" && hasDraft() }

	body := func() {
		ui.Show(func() bool { return blocked() != "" }, func() { ui.Text(blocked).Style(typeCaption) })
		var lines ui.Reader[ui.TextLines]
		pill := ui.Row().Style(
			s.Width(s.Fill),
			s.MinHeight(composerMinH), s.MaxHeight(composerMaxH),
			s.Padding(sp4, sp8, sp4, sp16), s.Gap(sp8),
			s.Align(s.End),
			s.Background(colorRaised),
			s.BorderWidth(1), s.BorderColor(colorBorder),
		)
		pill.Children(func() {
			area = ui.TextArea(t.draft).Placeholder(hint).Lines(1, composerMaxLines).OnSubmit(submit).OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 || area.Composing() {
					return false
				}
				if text := strings.TrimSpace(k.Text()); text != "" && blocked() == "" {
					k.SetText("")
					send(text)
				}
				return true
			})
			area.Label("消息草稿").Style(
				flex, typeBody,
				s.MinHeight(0), s.MaxHeight(composerMaxH-sp12),
				s.Padding(sp4, 0),
				s.Background(s.Transparent), s.BorderWidth(0),
			)
			lines = area.TrackLines()

			// 28px circular Send / Stop button.
			ui.Row().Style(s.Padding(sp4, 0), s.NoShrink(true)).Children(func() {
				ui.Show(showStop, func() {
					ui.Button("").Label("停止").Tooltip("停止当前执行").Disabled(t.pressing).OnClick(func() {
						t.pressing.Set(true)
						w.app.call(rpc.Request{Op: "stop", Project: t.project, Thread: t.thread}, func(_ rpc.Response, err error) {
							t.pressing.Set(false)
							if err != nil && !w.closed {
								w.problem.Set("没能停下，请到「终端」里看。")
							}
						})
					}).Style(
						motion(hoverTransition),
						s.Width(iconBtnSize), s.Height(iconBtnSize), s.Padding(0),
						s.Align(s.Center), s.Justify(s.Center),
						s.Radius(radFull), s.BorderWidth(0), s.NoShrink(true),
						s.Background(colorBad), s.TextColor(colorAccentText),
						s.Hover(s.Background(hoverOn(colorBad))),
						s.Pressed(s.Background(pressOn(colorBad))),
					).Children(func() { glyph(icoSquare) })
				}, func() {
					ui.Button("").Label("发送").Tooltip("发送消息").Disabled(func() bool { return !canSend() }).OnClick(submit).Style(
						motion(hoverTransition),
						s.Width(iconBtnSize), s.Height(iconBtnSize), s.Padding(0),
						s.Align(s.Center), s.Justify(s.Center),
						s.Radius(radFull), s.BorderWidth(0), s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							if canSend() {
								return s.Of(
									s.Background(colorAccent), s.TextColor(colorAccentText),
									s.Hover(s.Background(hoverOn(colorAccent))),
									s.Pressed(s.Background(pressOn(colorAccent))),
								)
							}
							return s.Of(s.Background(colorBorder), s.TextColor(colorMuted))
						}),
					).Children(func() { glyph(icoArrowUp) })
				})
			})
		})
		pill.Style(s.Dynamic(func() s.Attr {
			l := lines.Get()
			if l.Count() > 1 || (l.Count() == 1 && len(l.Rows(0)) > 1) || strings.Contains(t.draft.Get(), "\n") {
				return s.Radius(rad16)
			}
			return s.Radius(radFull)
		}))
	}

	if centered {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(sp8, sp16, sp32, sp16), s.NoShrink(true)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Gap(sp8)).Children(body)
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(sp8), s.NoShrink(true)).Children(body)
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

func threadOf(p projects.Project, id string) projects.Thread {
	t, _ := p.Thread(id)
	return t
}

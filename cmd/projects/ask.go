package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// choice is what the user picked for one question and has not confirmed.
type choice struct {
	pick     *ui.Signal[int]
	sending  *ui.Signal[bool]
	answered *ui.Signal[bool]
	problem  *ui.Signal[string]
}

func (a *app) choice(thread string, ask harness.Ask) *choice {
	key := thread + "/" + ask.ID
	c := a.choices[key]
	if c == nil {
		// Only what the agent itself recommends is preselected, and never a
		// permission.
		initial := -1
		for i, o := range ask.Options {
			if o.Recommended && !ask.Approval && !o.Write {
				initial = i
				break
			}
		}
		c = &choice{ui.NewSignal(initial), ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")}
		a.choices[key] = c
	}
	return c
}

func (a *app) answer(project, thread string, ask harness.Ask, pick, text string, done func(error)) {
	c := a.choice(thread, ask)
	if c.sending.Peek() || c.answered.Peek() {
		return
	}
	c.sending.Set(true)
	c.problem.Set("")
	a.call(rpc.Request{Op: "answer", Project: project, Thread: thread, Item: ask.ID, Choice: pick, Text: text}, func(_ rpc.Response, err error) {
		c.sending.Set(false)
		if err != nil {
			c.problem.Set(explain(err))
		} else {
			c.answered.Set(true)
			// The same question may come again later.
			a.after(answeredFor, func() {
				if !a.closed {
					delete(a.choices, thread+"/"+ask.ID)
				}
			})
		}
		if done != nil {
			done(err)
		}
	})
}

// askCard shows what a thread waits for. Nothing is sent before 就这样做.
func (w *window) askCard(project, thread string, terminal func()) {
	a := w.app
	isACP := func() bool {
		proj, _ := find(a.state.Peek(), project)
		return threadOf(proj, thread).Agent == "agy-acp"
	}
	type key struct {
		id     string
		on, by bool
	}
	ui.DynamicOn(func() key {
		v := a.status(thread)
		if v.State != "needs_you" {
			return key{}
		}
		if v.Ask == nil {
			return key{on: true, by: true}
		}
		return key{id: v.Ask.ID, on: true}
	}, func(k key) {
		if !k.on {
			return
		}
		card(colorCallTint, func() {
			if k.by {
				if isACP() {
					ui.Text("它在等待处理。").Style(typeHeading)
					return
				}
				ui.Text("它在终端里等你处理，例如登录或勾选多项。").Style(typeHeading)
				fillBtn(always("打开终端"), terminal).Style(s.AlignSelf(s.Start))
				return
			}
			ask := *a.live.Peek()[thread].Ask
			c := a.choice(thread, ask)
			question := ask.Question
			if question == "" {
				question = "它在等你选一项"
			}
			ui.Text(question).Selectable().Style(typeHeading)
			if ask.Detail != "" {
				ui.ScrollView().Style(s.MaxHeight(detailScrollMaxH), s.Padding(sp10, sp12), s.Radius(rad8), s.Background(colorSheet)).Children(func() {
					ui.Text(ask.Detail).Selectable().Style(typeMono)
				})
			}
			write := false
			ui.RadioGroup(func() {
				for i, o := range ask.Options {
					if o.Write {
						write = true
						continue
					}
					name := o.Label
					if name == "" {
						name = fmt.Sprintf("第 %d 项", i+1)
					}
					ui.RadioBase(c.pick, i).Label(name).Style(
						s.Direction(s.Horizontal), s.Align(s.Start), s.Justify(s.Start), s.Width(s.Fill),
						s.Padding(sp8, 0), s.Gap(sp12), s.Radius(rad8), s.BorderWidth(0), s.MinWidth(0),
						s.Background(s.Transparent), s.Hover(s.Opacity(.75)), motion(hoverTransition),
					).Children(func() {
						hbox(s.Height(22)).Children(func() { choiceMark(func() bool { return c.pick.Get() == i }) })
						vbox(flex).Children(func() {
							hbox(s.Gap(sp8)).Children(func() {
								ui.Text(name).Style(typeStrong, s.MinWidth(0))
								if o.Recommended {
									ui.Text("线程推荐").Style(typeCaption, s.NoShrink(true))
								}
							})
							if o.Detail != "" {
								ui.Text(o.Detail).Style(typeUI, s.TextColor(colorSoft))
							}
						})
					})
				}
			}).Label(question).Style(s.Gap(0))
			if write {
				ui.Text("都不合适的话，在下面的输入框写你自己的答案。").Style(typeUI, s.TextColor(colorSoft))
			}
			ui.Show(func() bool { return c.problem.Get() != "" }, func() {
				ui.Text(c.problem).Style(typeUI, s.TextColor(colorBad))
			})
			hbox(s.Gap(sp6)).Children(func() {
				fillBtn(func() string {
					switch {
					case c.sending.Get():
						return "正在送出…"
					case c.answered.Get():
						return "已送出"
					}
					return "就这样做"
				}, func() { a.answer(project, thread, ask, strconv.Itoa(c.pick.Peek()), "", nil) }).Disabled(func() bool {
					return c.pick.Get() < 0 || c.sending.Get() || c.answered.Get() || a.offline.Get()
				})
				if !isACP() {
					sideBtn("打开终端", terminal)
				}
			})
		}).Label("需要你回答")
	})
}

// choiceMark is the round mark of one answer, accented once it is picked.
func choiceMark(on func() bool) {
	ui.Box().Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if on() {
			p.Fill(r, colorMainFill, radFull)
			p.Fill(ui.Rect{X: r.X + 5, Y: r.Y + 5, W: 6, H: 6}, colorOnMain, radFull)
			return
		}
		p.Border(r, colorFaint, 1.5, radFull)
	})
}

// stopCard says why a thread stands still, and what gets it going again.
func (w *window) stopCard(project, thread string, terminal func()) {
	a := w.app
	isACP := func() bool {
		proj, _ := find(a.state.Peek(), project)
		return threadOf(proj, thread).Agent == "agy-acp"
	}
	ui.DynamicOn(func() string {
		if v := a.status(thread); v.State == "error" || v.State == "ended" {
			return v.State
		}
		return ""
	}, func(state string) {
		switch state {
		case "error":
			card(colorBadTint, func() {
				hbox(s.Gap(sp10), s.Align(s.Start)).Children(func() {
					hbox(s.Height(sp24)).Children(func() { mark("error", 17, 0) })
					ui.Text("它出错停下了").Style(typeHeading)
				})
				if isACP() {
					ui.Text("处理好以后，在下面写一句，它就接着做。").Style(typeUI)
				} else {
					ui.Text("终端里能看到出错的原文。处理好以后，在下面写一句，它就接着做。").Style(typeUI)
					hbox(s.Gap(sp6)).Children(func() { fillBtn(always("看终端"), terminal) })
				}
			}).Label("出错停下的线程")
		case "ended":
			card(colorWash, func() {
				ui.Text("这条会话已退出").Style(typeHeading)
				ui.Text("对话和改动都还在，恢复后接着说。").Style(typeUI, s.TextColor(colorSoft))
				hbox(s.Gap(sp6)).Children(func() {
					fillBtn(always("恢复"), func() {
						w.write("恢复会话", rpc.Request{Op: "revive", Project: project, Thread: thread}, nil)
					}).Disabled(a.locked)
				})
			})
		}
	})
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(strings.TrimLeft(line, "#*- "))
}

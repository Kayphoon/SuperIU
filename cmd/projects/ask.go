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

// askCard shows what a thread waits for. Nothing is sent before 确认.
func (w *window) askCard(project, thread string, terminal func()) {
	a := w.app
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
		ui.Column().Style(
			s.Padding(sp16), s.Gap(sp12), s.Radius(rad12),
			s.BorderWidth(1), s.BorderColor(colorWarn),
			s.Background(colorSurface),
		).Label("要你定的事").Children(func() {
			if k.by {
				ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
					statusShape("needs")
					ui.Text("它在终端里等你处理，例如登录或勾选多项。").Style(typeUIStrong, flex)
				})
				ui.PrimaryButton("打开终端").OnClick(terminal).Style(s.AlignSelf(s.Start))
				return
			}
			ask := *a.live.Peek()[thread].Ask
			c := a.choice(thread, ask)
			question := ask.Question
			if question == "" {
				question = "它在等你选一项"
			}
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
				statusShape("needs")
				ui.Text(question).Selectable().Style(typeUIStrong, flex)
			})
			if ask.Detail != "" {
				ui.ScrollView().Style(s.MaxHeight(detailScrollMaxH), s.Padding(sp8), s.Radius(rad8), s.Background(colorBg)).Children(func() {
					ui.Text(ask.Detail).Selectable().Style(typeMonoUI)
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
						motion(hoverTransition),
						s.Direction(s.Vertical), s.Align(s.Stretch),
						s.Padding(sp8, sp12), s.Gap(sp4), s.Radius(rad8),
						s.BorderWidth(1), s.BorderColor(colorBorder), s.MinWidth(0),
						s.Hover(s.Background(colorHoverOverlay)),
						s.Checked(s.BorderColor(colorAccent), s.Background(colorSelected)),
					).Children(func() {
						ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							ui.Text(name).Style(typeUI, s.MinWidth(0))
							if o.Recommended {
								ui.Text("推荐").Style(typeMicro, s.TextColor(colorAccent), s.NoShrink(true))
							}
						})
						if o.Detail != "" {
							ui.Text(o.Detail).Style(typeCaption)
						}
					})
				}
			}).Label(question).Style(s.Gap(sp8))
			if write {
				ui.Text("都不合适的话，在下面的输入框写你自己的答案。").Style(typeCaption)
			}
			ui.Show(func() bool { return c.problem.Get() != "" }, func() {
				ui.Text(c.problem).Style(typeCaption, s.TextColor(colorBad))
			})
			ui.Row().Style(s.Gap(sp8), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton(func() string {
					switch {
					case c.sending.Get():
						return "正在送出…"
					case c.answered.Get():
						return "已送出"
					}
					return "确认"
				}).Disabled(func() bool {
					return c.pick.Get() < 0 || c.sending.Get() || c.answered.Get() || a.offline.Get()
				}).OnClick(func() { a.answer(project, thread, ask, strconv.Itoa(c.pick.Peek()), "", nil) })
				ui.Button("打开终端").OnClick(terminal).Style(quiet)
			})
		})
	})
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(strings.TrimLeft(line, "#*- "))
}

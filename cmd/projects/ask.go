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

func (w *workspace) choice(thread string, a harness.Ask) *choice {
	key := thread + "/" + a.ID
	c := w.choices[key]
	if c == nil {
		// Only what the agent itself recommends is preselected, and never a
		// permission.
		initial := -1
		for i, o := range a.Options {
			if o.Recommended && !a.Approval && !o.Write {
				initial = i
				break
			}
		}
		c = &choice{ui.NewSignal(initial), ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")}
		w.choices[key] = c
	}
	return c
}

func (w *workspace) answer(project, thread string, a harness.Ask, pick, text string, done func(error)) {
	c := w.choice(thread, a)
	if c.sending.Peek() || c.answered.Peek() {
		return
	}
	c.sending.Set(true)
	c.problem.Set("")
	w.call(rpc.Request{Op: "answer", Project: project, Thread: thread, Item: a.ID, Choice: pick, Text: text}, func(_ rpc.Response, err error) {
		c.sending.Set(false)
		if err != nil {
			c.problem.Set(explain(err))
		} else {
			c.answered.Set(true)
			// The same question may come again later.
			w.ctx.After(answeredFor, func() {
				if !w.closed {
					delete(w.choices, thread+"/"+a.ID)
				}
			})
		}
		if done != nil {
			done(err)
		}
	})
}

// askCard shows what a thread waits for. Nothing is sent before 确认.
func (w *workspace) askCard(project, thread string, terminal func()) {
	type key struct {
		id     string
		on, by bool
	}
	ui.DynamicOn(func() key {
		v := w.status(thread)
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
		ui.Column().Style(s.Padding(14), s.Gap(10), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Background(s.Palette.Surface)).Label("要你定的事").Children(func() {
			if k.by {
				ui.Text("它在终端里等你处理，例如登录或勾选多项。").Style(label)
				ui.PrimaryButton("打开终端").OnClick(terminal).Style(s.AlignSelf(s.Start))
				return
			}
			a := *w.live.Peek()[thread].Ask
			c := w.choice(thread, a)
			question := a.Question
			if question == "" {
				question = "它在等你选一项"
			}
			ui.Text(question).Selectable().Style(label)
			if a.Detail != "" {
				ui.ScrollView().Style(s.MaxHeight(160), s.Padding(8), s.Radius(8), s.Background(s.Palette.Background)).Children(func() {
					ui.Text(a.Detail).Selectable().Style(mono)
				})
			}
			write := false
			ui.RadioGroup(func() {
				for i, o := range a.Options {
					if o.Write {
						write = true
						continue
					}
					name := o.Label
					if name == "" {
						name = fmt.Sprintf("第 %d 项", i+1)
					}
					ui.RadioBase(c.pick, i).Label(name).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(9, 12), s.Gap(3), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.MinWidth(0),
						s.Checked(s.BorderColor(s.Palette.Accent), s.Background(picked))).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							ui.Text(name).Style(s.MinWidth(0))
							if o.Recommended {
								ui.Text("推荐").Style(muted, s.TextColor(s.Palette.Accent), s.NoShrink(true))
							}
						})
						if o.Detail != "" {
							ui.Text(o.Detail).Style(muted)
						}
					})
				}
			}).Label(question).Style(s.Gap(6))
			if write {
				ui.Text("都不合适的话，在下面的输入框写你自己的答案。").Style(muted)
			}
			ui.Show(func() bool { return c.problem.Get() != "" }, func() {
				ui.Text(c.problem).Style(muted, s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton(func() string {
					switch {
					case c.sending.Get():
						return "正在送出…"
					case c.answered.Get():
						return "已送出"
					}
					return "确认"
				}).Disabled(func() bool {
					return c.pick.Get() < 0 || c.sending.Get() || c.answered.Get() || w.offline.Get()
				}).OnClick(func() { w.answer(project, thread, a, strconv.Itoa(c.pick.Peek()), "", nil) })
				ui.Button("打开终端").OnClick(terminal).Style(quiet)
			})
		})
	})
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(strings.TrimLeft(line, "#*- "))
}

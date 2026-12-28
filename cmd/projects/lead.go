package main

import (
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pick is an agent, model and effort that are being chosen.
type pick struct {
	agent, model, effort *ui.Signal[string]
	open                 *ui.Signal[bool]
}

func (w *window) pick(key string) *pick {
	if w.picks[key] == nil {
		w.picks[key] = &pick{ui.NewSignal(agents[0]), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false)}
	}
	return w.picks[key]
}

func (p *pick) request(op, project string) rpc.Request {
	return rpc.Request{Op: op, Project: project, Agent: p.agent.Peek(), Model: strings.TrimSpace(p.model.Peek()), Effort: p.effort.Peek()}
}

var effortNames = map[string]string{"": "默认强度", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max"}

func (p *pick) fields() {
	ui.Row().Style(s.Gap(sp8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.SelectNamed(p.agent, agents, func(a string) string { return agentNames[a] }).Label("用哪个 agent")
		ui.TextInput(p.model).Placeholder("默认模型").Label("模型").Style(s.Width(modelFieldW))
		ui.SelectNamed(p.effort, []string{"", "low", "medium", "high", "xhigh", "max"}, func(e string) string { return effortNames[e] }).Label("强度")
	})
}

func (w *window) mainView(project string) {
	if project == "" {
		return
	}
	a := w.app
	lead := ui.NewMemo(func() string { return w.project().PrimaryID })

	// Top bar (height 52): project name + agent description; bottom border shows when scrolled.
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp16), s.Gap(sp8), s.Align(s.Center),
		s.Background(colorBg), s.MinWidth(0),
		s.Dynamic(func() s.Attr {
			id := lead.Get()
			if id != "" && w.scrollState("talk:"+project+"/"+id).Y() > 0 {
				return s.Of(s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder))
			}
			return s.BorderWidth(0)
		}),
	).Children(func() {
		// Compact (<820) sidebar toggle button.
		ui.Show(func() bool { return w.widthClass() == widthCompact }, func() {
			iconBtn(icoPanelLeft, "侧栏", "打开侧栏", func() {
				w.tasksOpen.Set(false)
				w.sidebarOpen.Set(!w.sidebarOpen.Peek())
			}).KeepFocus()
		})
		ui.Column().Style(flex, s.MinWidth(0), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string { return w.project().Name }).Style(typeHeading, s.MaxLines(1), s.Ellipsis("…"))
			ui.Show(func() bool { return lead.Get() != "" }, func() {
				ui.Text(func() string {
					p := w.project()
					if p.PrimaryID == "" {
						return ""
					}
					text := engineText(threadOf(p, p.PrimaryID)) + " · " + pageStateText(a.status(p.PrimaryID))
					if l := p.Lead(); l != nil && l.Soft {
						text += " · 只靠说明约束"
					}
					return text
				}).Style(typeCaption, s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
			})
		})
		ui.DynamicOn(lead.Get, func(id string) {
			if id == "" {
				return
			}
			t := a.talk(project, id)
			term := w.terminal(project, id)
			ui.Show(term, func() {
				iconBtn(icoMessage, "对话", "返回对话", func() { term.Set(false) })
			}, func() {
				iconBtn(icoTerminal, "终端", "查看终端", func() { term.Set(true); t.fetchScreen() })
			})
			iconBtn(icoSwitch, "换 agent", "换主对话的 agent", func() {
				p := w.pick(project)
				if !p.open.Peek() {
					now := threadOf(w.peek(), id)
					if now.Agent != "" {
						p.agent.Set(now.Agent)
					}
					p.model.Set(now.Model)
					p.effort.Set(now.Effort)
				}
				p.open.Set(!p.open.Peek())
			}).Disabled(a.locked)
		})
		w.holdButton(project)
		// Medium/compact (<1140) tasks drawer toggle button with urgent warn dot.
		ui.Show(w.narrow, func() {
			hasUrgent := func() bool {
				live := a.live.Get()
				for _, f := range w.project().Features {
					if groupOf(f, live) == "needs" {
						return true
					}
				}
				return false
			}
			b := ui.Button("").Label("任务").Tooltip("打开任务栏").KeepFocus().OnClick(func() {
				w.sidebarOpen.Set(false)
				w.tasksOpen.Set(!w.tasksOpen.Peek())
			}).Style(
				quiet, motion(hoverTransition),
				s.Width(iconBtnSize), s.Height(iconBtnSize), s.Padding(0),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.TextColor(colorMuted),
				s.Hover(s.Background(colorHoverOverlay), s.TextColor(colorText)),
				s.Pressed(s.Background(colorPressOverlay), s.TextColor(colorText)),
			).Children(func() {
				glyph(icoPanelRight)
				ui.Show(hasUrgent, func() {
					urgentDot().Style(s.Position(s.Absolute), s.Top(sp4), s.Right(sp4))
				})
			})
			_ = b
		})
	})

	w.notices(project)
	ui.DynamicOn(func() bool { return lead.Get() == "" }, func(none bool) {
		if none {
			w.firstWords(project)
			return
		}
		w.switcher(project)
		w.mainTalk(project, lead)
	})
}

func (w *window) holdButton(project string) {
	a := w.app
	busy := func() bool {
		p := w.project()
		live := a.live.Get()
		any := live[p.PrimaryID].State == "working"
		p.EachThread(func(t *projects.Thread) { any = any || live[t.ID].State == "working" })
		return any && p.Held == ""
	}
	ui.Show(busy, func() {
		iconBtn(icoSquare, "全部停止", "全部停止", func() {
			w.write("全部停止", rpc.Request{Op: "hold", Project: project}, nil)
		}).Disabled(a.locked)
	})
}

// notices are states of the whole project that wait for the user.
func (w *window) notices(project string) {
	a := w.app
	centered := func(body func()) {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(sp4, sp16)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Gap(sp8)).Children(body)
		})
	}
	bar := func(on func() bool, text func() string, action string, do func()) {
		ui.Show(on, func() {
			centered(func() {
				ui.Row().Style(
					s.Gap(sp12), s.Align(s.Center), s.Padding(sp8, sp12),
					s.Radius(rad12), s.BorderWidth(1), s.BorderColor(colorBorder),
					s.Background(colorSurface),
				).Children(func() {
					ui.Text(text).Style(typeUI, flex)
					if action != "" {
						ui.Button(action).Disabled(a.locked).OnClick(do)
					}
				})
			})
		})
	}
	bar(func() bool { return w.project().Held != "" }, func() string {
		if w.project().Held == "loop" {
			return "连续 10 次都是线程回报在推动，先停下来问你。点继续，或直接说一句。"
		}
		return "已全部停止。线程的回报先留着，点继续才送给主对话。"
	}, "继续", func() { w.write("继续", rpc.Request{Op: "resume", Project: project}, nil) })
	bar(func() bool { return w.project().NextID != "" }, func() string {
		p := w.project()
		next := threadOf(p, p.NextID)
		if a.status(next.ID).State == "needs_you" {
			return "正在换成 " + engineText(next) + "，它在等你处理登录或信任提示。"
		}
		return "正在换成 " + engineText(next) + "，好了会自动接手。"
	}, "取消", func() { w.write("取消更换", rpc.Request{Op: "cancelSwitch", Project: project}, nil) })
	bar(func() bool { return w.project().Trouble != "" }, func() string { return w.project().Trouble }, "", nil)
	// The session that takes over may ask about signing in before it can.
	ui.DynamicOn(func() string { return w.project().NextID }, func(next string) {
		if next == "" {
			return
		}
		t := a.talk(project, next)
		term := w.terminal(project, next)
		centered(func() {
			w.askCard(project, next, func() { term.Set(!term.Peek()); t.fetchScreen() })
			ui.Show(term, func() {
				ui.Column().Style(s.Height(switchTermH), s.Gap(sp8)).Children(func() {
					w.follow(t)
					w.rawScreen(t, "")
					w.keys(t)
				})
			})
		})
	})
}

// switcher replaces the main chat's agent. The threads go on.
func (w *window) switcher(project string) {
	a := w.app
	p := w.pick(project)
	ui.Show(p.open, func() {
		now := threadOf(w.peek(), w.peek().PrimaryID)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(sp8, sp16)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(chatMaxW),
				s.Padding(sp16), s.Gap(sp12), s.Radius(rad12),
				s.BorderWidth(1), s.BorderColor(colorBorder),
				s.Background(colorSurface),
			).Children(func() {
				ui.Text("换主对话的 agent").Style(typeUIStrong)
				p.fields()
				ui.Text("新会话会拿到项目指令、记忆、所有线程的状态和最近几轮对话。线程照常跑，回报送给新的主对话。").Style(typeCaption)
				busy := func() bool {
					p := w.project()
					return a.locked() || a.status(p.PrimaryID).State == "working" || p.NextID != ""
				}
				ui.Show(func() bool { return a.status(w.project().PrimaryID).State == "working" }, func() {
					ui.Text("主对话这一轮还没结束，等它停下或先点「停止」。").Style(typeCaption)
				})
				ui.Row().Style(s.Gap(sp8), s.Wrap(true)).Children(func() {
					ui.PrimaryButton("切换").Disabled(busy).OnClick(func() {
						w.write("切换主对话", p.request("switchLead", project), func(rpc.Response) { p.open.Set(false) })
					})
					ui.Button("取消").OnClick(func() { p.open.Set(false) })
					// Sessions that led before can go on where they stopped.
					seen := []string{now.ID}
					for _, l := range slices.Backward(w.peek().Leads) {
						if slices.Contains(seen, l.Thread) {
							continue
						}
						seen = append(seen, l.Thread)
						ui.Button("接着上次的 " + engineText(threadOf(w.peek(), l.Thread))).Disabled(busy).OnClick(func() {
							w.write("切换主对话", rpc.Request{Op: "switchLead", Project: project, Thread: l.Thread}, func(rpc.Response) { p.open.Set(false) })
						})
					}
				})
			})
		})
	})
}

func (w *window) firstWords(project string) {
	a := w.app
	p := w.pick(project)
	t := a.talk(project, "first")
	ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24), s.Gap(sp12)).Children(func() {
		ui.Text("说目标，主对话来拆").Style(typeHeading)
		ui.Text("它只负责派活和收结果，代码由线程去写。").Style(typeCaption)
		p.fields()
		ui.Text(func() string { return w.project().Root }).Selectable().Style(typeCaption, s.NoWrap(true))
	})
	w.composer(t, func() string { return "说目标，主对话来拆" }, func() string {
		switch {
		case a.offline.Get():
			return "和 dev 断开了，可以先写着，连上后再发。"
		case a.locked():
			return "正在启动…"
		}
		return ""
	}, func(text string) {
		q := p.request("start", project)
		q.Text = text
		a.busy.Set("启动 " + agentNames[q.Agent] + "…")
		a.call(q, func(res rpc.Response, err error) {
			a.busy.Set("")
			if res.State != nil {
				a.install(res)
			}
			if err != nil {
				t.restore(text)
				if !w.closed {
					w.problem.Set("启动失败。" + explain(err))
				}
			}
		})
	}, true)
}

func (w *window) mainTalk(project string, lead *ui.Memo[string]) {
	a := w.app
	messages := w.leadMessages(project)
	ui.DynamicOn(lead.Get, func(id string) {
		if id == "" {
			return
		}
		t := a.talk(project, id)
		term := w.terminal(project, id)
		w.conversation(t, func() []row {
			p, _ := find(a.state.Get(), project)
			return append(withTimeLabels(mainRows(p, messages)), waitingRows(id, t.bubbles.Get(), a.status(id).Queue, p.Reports)...)
		}, "说目标，主对话来拆。", true)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(0, sp16)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Gap(sp8)).Children(func() {
				w.askCard(project, id, func() { term.Set(true); t.fetchScreen() })
				ui.Show(func() bool { return a.status(id).State == "ended" }, func() {
					ui.Button("恢复").Disabled(a.locked).OnClick(func() {
						w.write("恢复会话", rpc.Request{Op: "revive", Project: project, Thread: id}, nil)
					})
				})
			})
		})
		w.composer(t, func() string { return "说目标，主对话来拆。它忙的时候也能发" }, func() string { return w.whyNot(id) }, t.say, true)
		ui.Watch(func() bool { return a.status(id).State == "done" && w.ctx.WindowActive().Get() }, func(done, _ bool) {
			if done {
				a.seen(project, id)
			}
		})
	})
}

// leadMessages reads the loaded messages of any stretch of the main chat.
func (w *window) leadMessages(project string) func(string) ([]harness.Message, bool) {
	return func(thread string) ([]harness.Message, bool) {
		t := w.app.talk(project, thread)
		return t.messages.Get(), t.loaded.Get()
	}
}

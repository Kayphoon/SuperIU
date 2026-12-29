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
	look := s.Of(typeUI, s.Height(btnH), s.BorderWidth(hair), s.BorderColor(colorRule))
	hbox(s.Gap(sp8), s.Wrap(true)).Children(func() {
		ui.SelectNamed(p.agent, agents, func(a string) string { return agentNames[a] }).Label("用哪个 agent").Style(look)
		ui.TextInput(p.model).Placeholder("默认模型").Label("模型").Style(look, s.Width(modelFieldW), s.PlaceholderColor(colorFaint))
		ui.SelectNamed(p.effort, []string{"", "low", "medium", "high", "xhigh", "max"}, func(e string) string { return effortNames[e] }).Label("强度").Style(look)
	})
}

func (w *window) mainView(project string) {
	if project == "" {
		return
	}
	a := w.app
	lead := ui.NewMemo(func() string { return w.project().PrimaryID })
	titleBar(sp24, sp16, w.chatAtEdge, func() {
		w.sidebarButton()
		ui.Text(func() string {
			if p := w.project(); p.Home {
				return "SuperIU 助手"
			} else {
				return p.Name
			}
		}).Style(typeUIStrong, s.NoShrink(true))
		ui.Text(func() string {
			p := w.project()
			if p.PrimaryID == "" {
				return ""
			}
			words := engineText(threadOf(p, p.PrimaryID)) + " · " + pageStateText(a.status(p.PrimaryID))
			if l := p.Lead(); l != nil && l.Soft {
				words += " · 只靠说明约束"
			}
			return words
		}).Style(typeUI, s.TextColor(colorFaint), s.Margin(0, 0, 0, sp4), flex, oneLine)
		w.holdButton(project)
		ui.DynamicOn(lead.Get, func(id string) {
			if id != "" {
				w.termSwitch(a.talk(project, id), w.terminal(project, id))
			}
		})
		ui.Show(func() bool { return !w.project().Home }, w.taskPaneButton)
		iconBtn(icoDots, "项目更多", "更多操作", nil).Menu(func(m *ui.Menu) {
			if w.peek().Home {
				m.Item("助手设置").OnClick(func() { w.show(settings, "") })
				return
			}
			m.Item("项目设置").OnClick(func() { w.show(settings, "") })
			m.Item("在新窗口中打开任务列表").OnClick(func() { a.openTaskListWindow(project) })
		})
	})
	w.banners()
	w.notices(project)
	ui.DynamicOn(func() bool { return lead.Get() == "" }, func(none bool) {
		if none {
			w.firstWords(project)
			return
		}
		w.mainTalk(project, lead)
	})
}

// sidebarButton opens the sidebar where it has no room of its own, and says
// whether something in it waits.
func (w *window) sidebarButton() {
	waits := func() bool {
		live := w.app.live.Get()
		return slices.ContainsFunc(w.app.state.Get().Projects, func(p projects.Project) bool { return !p.Archived && projectMark(p, live) != "" })
	}
	ui.Show(func() bool { return w.widthClass() == widthCompact }, func() {
		press("侧栏", func() { w.sidebarOpen.Set(!w.sidebarOpen.Peek()) }, hoverWash, s.Width(iconBtnSize), s.Height(iconBtnSize), s.Justify(s.Center), s.NoShrink(true), s.Margin(0, sp6, 0, -sp6)).
			Tooltip("打开侧栏").KeepFocus().Children(func() {
			icon(icoSidebar, iconSize, colorSoft)
			ui.Show(waits, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(sp2), s.Right(sp2), s.Width(sp8), s.Height(sp8), s.Radius(radFull), s.Background(colorCallFill), s.BorderWidth(1), s.BorderColor(colorBg))
			})
		})
	})
}

func (w *window) taskPaneButton() {
	waits := func() bool {
		if w.isTaskPaneOpen() {
			return false
		}
		return projectTasksMark(w.project(), w.app.live.Get()) != ""
	}
	press("任务栏", func() {
		if w.peekTaskPaneOpen() {
			w.closeTaskPane()
		} else {
			w.openTaskPane()
		}
	}, hoverWash, s.Width(iconBtnSize), s.Height(iconBtnSize), s.Justify(s.Center), s.NoShrink(true)).
		Tooltip("任务栏").KeepFocus().Children(func() {
		icon(icoSidebarRight, iconSize, colorSoft)
		ui.Show(waits, func() {
			ui.Box().Label("有待处理任务").Style(s.Position(s.Absolute), s.Top(sp2), s.Right(sp2), s.Width(sp8), s.Height(sp8), s.Radius(radFull), s.Background(colorCallFill), s.BorderWidth(1), s.BorderColor(colorBg))
		})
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
		iconBtn(icoStop, "全部停止", "全部停止", func() {
			w.write("全部停止", rpc.Request{Op: "hold", Project: project}, nil)
		}).Disabled(a.locked)
	})
}

// notices are states of the whole project that wait for the user.
func (w *window) notices(project string) {
	a := w.app
	centered := func(body func()) {
		hbox(s.Width(s.Fill), s.Justify(s.Center), s.Padding(sp4, 0), s.NoShrink(true)).Children(func() {
			vbox(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Padding(0, sp36), s.Gap(sp8)).Children(body)
		})
	}
	bar := func(on func() bool, text func() string, action string, do func()) {
		ui.Show(on, func() {
			centered(func() {
				hbox(s.Gap(sp12), s.Padding(sp6, sp6, sp6, sp16), s.MinHeight(46), s.Radius(rad12), s.Background(colorWash)).Children(func() {
					ui.Text(text).Style(typeUI, flex)
					if action != "" {
						lineBtn(action, do).Disabled(a.locked)
					}
				})
			})
		})
	}
	bar(func() bool { return w.project().Held != "" }, func() string {
		if w.project().Held == "loop" {
			if w.project().Home {
				return "连续 10 次都是项目回报在推动，先停下来问你。点继续，或直接说一句。"
			}
			return "连续 10 次都是线程回报在推动，先停下来问你。点继续，或直接说一句。"
		}
		if w.project().Home {
			return "已全部停止。项目的回报先留着，点继续才送给主对话。"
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
		vbox(s.Width(s.Fill), s.Padding(sp16, sp20), s.Gap(sp12), s.Radius(rad12), s.Background(colorWash)).Children(func() {
			ui.Text("换主对话的 agent").Style(typeHeading)
			p.fields()
			ui.Text(func() string {
				if w.project().Home {
					return "新会话会拿到助手的指令、记忆、所有项目的状态和最近几轮对话。"
				}
				return "新会话会拿到项目指令、记忆、所有线程的状态和最近几轮对话。线程照常跑，回报送给新的主对话。"
			}).Style(typeUI, s.TextColor(colorSoft))
			busy := func() bool {
				p := w.project()
				return a.locked() || a.status(p.PrimaryID).State == "working" || p.NextID != ""
			}
			ui.Show(func() bool { return a.status(w.project().PrimaryID).State == "working" }, func() {
				ui.Text("主对话这一轮还没结束，等它停下或先点「停止」。").Style(typeUI)
			})
			hbox(s.Gap(sp6), s.Wrap(true)).Children(func() {
				fillBtn(always("切换"), func() {
					w.write("切换主对话", p.request("switchLead", project), func(rpc.Response) { p.open.Set(false) })
				}).Disabled(busy)
				sideBtn("取消", func() { p.open.Set(false) })
				// Sessions that led before can go on where they stopped.
				seen := []string{now.ID}
				for _, l := range slices.Backward(w.peek().Leads) {
					if slices.Contains(seen, l.Thread) {
						continue
					}
					seen = append(seen, l.Thread)
					sideBtn("接着上次的 "+engineText(threadOf(w.peek(), l.Thread)), func() {
						w.write("切换主对话", rpc.Request{Op: "switchLead", Project: project, Thread: l.Thread}, func(rpc.Response) { p.open.Set(false) })
					}).Disabled(busy)
				}
			})
		})
	})
}

// agentPicker stands in the composer: who leads, and the way to change it.
func (w *window) agentPicker(project string) {
	name := func() string { p := w.project(); return agentNames[threadOf(p, p.PrimaryID).Agent] }
	press("换 agent", func() {
		p := w.pick(project)
		if !p.open.Peek() {
			lead := w.peek()
			now := threadOf(lead, lead.PrimaryID)
			if now.Agent != "" {
				p.agent.Set(now.Agent)
			}
			p.model.Set(now.Model)
			p.effort.Set(now.Effort)
		}
		p.open.Set(!p.open.Peek())
	}, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp4), s.Margin(0, 0, 0, -sp8)).Tooltip("换主对话的 agent").Disabled(w.app.locked).Children(func() {
		ui.Text(name).Style(tx(12, 18, s.Medium, colorSoft), s.NoWrap(true))
		icon(icoChevronDown, 13, colorFaint)
	})
}

func (w *window) firstWords(project string) {
	a := w.app
	p := w.pick(project)
	t := a.talk(project, "first")
	home := w.peek().Home
	var input *ui.TextAreaElement
	vbox(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24)).Children(func() {
		if home {
			ui.Text("有什么要做的，直接说").Style(typeTitle)
			ui.Text("它看得到所有项目，替你问进展，把活转给对应的项目。").Style(typeBody, s.TextColor(colorSoft), s.Margin(sp6, 0, sp24, 0))
		} else {
			ui.Text("说目标，主对话来拆").Style(typeTitle)
			ui.Text("它只负责派活和收结果，代码由线程去写。").Style(typeBody, s.TextColor(colorSoft), s.Margin(sp6, 0, sp24, 0))
		}
		p.fields()
		if home {
			vbox(s.Align(s.Center), s.Gap(sp12), s.Margin(sp20, 0, 0, 0)).Children(func() {
				ui.DynamicOn(a.waiting, func(n int) {
					if n > 0 {
						lineBtn(fmt.Sprintf("%d 件等你批阅", n), w.goInbox)
					}
				})
				hbox(s.Gap(sp8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
					for _, ex := range []string{"各个项目现在进展怎么样", "有什么在等我定"} {
						sideBtn(ex, func() {
							if strings.TrimSpace(t.draft.Peek()) == "" {
								t.draft.Set(ex)
							}
							if input != nil {
								input.Focus()
							}
						})
					}
				})
			})
		} else {
			ui.Text(func() string { return w.project().Root }).Selectable().Style(typeCaption, s.TextColor(colorFaint), oneLine, s.Margin(sp16, 0, 0, 0))
		}
	})
	hint := always("说目标，主对话来拆")
	if home {
		hint = always("问进展，或者说要做什么")
	}
	input = w.composer(t, hint, func() string {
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
	}, nil)
}

func (w *window) mainTalk(project string, lead *ui.Memo[string]) {
	a := w.app
	messages := w.leadMessages(project)
	empty := "说目标，主对话来拆。"
	if w.peek().Home {
		empty = "问进展，或者说要做什么。"
	}
	hint := func() string {
		if w.project().Home {
			return "问进展，或者说要做什么"
		}
		return "说目标，主对话来拆"
	}
	ui.DynamicOn(lead.Get, func(id string) {
		if id == "" {
			return
		}
		t := a.talk(project, id)
		term := w.terminal(project, id)
		w.conversation(t, func() []row {
			st := a.state.Get()
			p, _ := find(st, project)
			return append(withTimeLabels(mainRowsIn(st, p, messages)), waitingRowsIn(id, t.bubbles.Get(), a.status(id).Queue, p.Reports, p.Home)...)
		}, empty, true)
		hbox(s.Width(s.Fill), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			vbox(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Padding(0, sp36), s.Gap(sp8)).Children(func() {
				show := func() { term.Set(true); t.fetchScreen() }
				w.askCard(project, id, show)
				w.stopCard(project, id, show)
				w.switcher(project)
			})
		})
		w.composer(t, hint, func() string { return w.whyNot(id) }, t.say, func() { w.agentPicker(project) })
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

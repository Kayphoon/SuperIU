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

var effortNames = map[string]string{"": "默认", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max"}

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
			v := a.status(p.PrimaryID)
			if v.State == "idle" {
				return ""
			}
			return pageStateText(v)
		}).Style(typeUI, s.TextColor(colorFaint), s.Margin(0, 0, 0, sp4), flex, oneLine)
		w.holdButton(project)
		ui.DynamicOn(lead.Get, func(id string) {
			if id != "" && threadOf(w.peek(), id).Agent != "agy-acp" {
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
	ui.Show(w.sidebarCollapsed, func() {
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
			return "已停止。项目的回报先留着，点继续才送给助手。"
		}
		return "已全部停止。线程的回报先留着，点继续才送给主对话。"
	}, "继续", func() { w.write("继续", rpc.Request{Op: "resume", Project: project}, nil) })
	ui.Show(func() bool { return w.project().NextID != "" }, func() {
		centered(func() {
			hbox(s.Gap(sp12), s.Padding(sp6, sp6, sp6, sp16), s.MinHeight(46), s.Radius(rad12), s.Background(colorWash)).Children(func() {
				type nextKey struct{ agent, model, effort string }
				ui.DynamicOn(func() nextKey {
					p := w.project()
					t := threadOf(p, p.NextID)
					return nextKey{t.Agent, t.Model, t.Effort}
				}, func(next nextKey) {
					if next.agent != "" {
						w.threadIcon(projects.Thread{Agent: next.agent, Model: next.model, Effort: next.effort}, 14, colorSoft)
					}
				})
				ui.Text(func() string {
					p := w.project()
					if a.status(p.NextID).State == "needs_you" {
						return "新的主对话在等你处理登录或信任提示。"
					}
					return "正在接手，好了会自动换过去。"
				}).Style(typeUI, flex)
				lineBtn("取消", func() { w.write("取消更换", rpc.Request{Op: "cancelSwitch", Project: project}, nil) }).Disabled(a.locked)
			})
		})
	})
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
			if threadOf(w.peek(), next).Agent != "agy-acp" {
				ui.Show(term, func() {
					ui.Column().Style(s.Height(switchTermH), s.Gap(sp8)).Children(func() {
						w.follow(t)
						w.rawScreen(t, "")
						w.keys(t)
					})
				})
			}
		})
	})
}

// agentPicker stands in the composer or assign card: an icon button that opens
// a popover to choose agent, model, effort, or switch lead sessions.
func (w *window) agentPicker(project string, hasLead bool) {
	w.agentPickerWith(project, hasLead, w.pick(project), w.pick(project).open)
}

func (w *window) agentPickerWith(project string, hasLead bool, p *pick, popOpen *ui.Signal[bool]) {
	a := w.app
	activeThread := func() projects.Thread {
		if hasLead {
			proj := w.project()
			return threadOf(proj, proj.PrimaryID)
		}
		return projects.Thread{Agent: p.agent.Get(), Model: strings.TrimSpace(p.model.Get()), Effort: p.effort.Get()}
	}
	full := func() string { return engineText(activeThread()) }
	btn := press("", func() {
		if hasLead && !popOpen.Peek() {
			lead := w.peek()
			now := threadOf(lead, lead.PrimaryID)
			if now.Agent != "" {
				p.agent.Set(now.Agent)
			}
			p.model.Set(now.Model)
			p.effort.Set(now.Effort)
		}
		popOpen.Set(!popOpen.Peek())
	}, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp4), s.Margin(0, 0, 0, -sp8)).
		Label(full).Tooltip(full).Disabled(a.locked).Children(func() {
		ui.DynamicOn(func() string { return activeThread().Agent }, func(ag string) {
			w.agentIcon(ag, iconSize, colorSoft)
		})
		icon(icoChevronDown, 13, colorFaint)
	})
	ui.Popover(btn, popOpen, func(panel ui.Element) {
		panel.Style(sheet, s.Radius(rad12), s.Padding(sp6), s.Width(popoverW), s.Shadow(s.BoxShadow{}))
		vbox(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
			rows := make([]ui.Element, len(agents))
			selIdx := 0
			for i, ag := range agents {
				idx := i
				if p.agent.Peek() == ag {
					selIdx = i
				}
				rows[i] = press(agentNames[ag], func() { p.agent.Set(ag) }, hoverWash, s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
					OnKey(func(k ui.KeyEvent) bool {
						switch k.Key {
						case ui.KeyDown:
							rows[(idx+1)%len(rows)].Focus()
							return true
						case ui.KeyUp:
							rows[(idx-1+len(rows))%len(rows)].Focus()
							return true
						}
						return false
					}).Children(func() {
					w.agentIcon(ag, iconSize, colorSoft)
					ui.Text(agentNames[ag]).Style(typeUI, flex)
					ui.Show(func() bool { return p.agent.Get() == ag }, func() {
						icon(icoCheck, iconSize, colorInk)
					})
				})
			}
			w.ctx.Post(func() {
				if popOpen.Peek() {
					rows[selIdx].Focus()
				}
			})
			popSep := func() {
				vbox(s.Padding(sp4, 0), s.Width(s.Fill), s.NoShrink(true)).Children(hline)
			}
			popSep()
			hbox(s.Height(iconBtnSize), s.Padding(0, sp10), s.Gap(sp8)).Children(func() {
				ui.Text("模型").Style(typeCaption, s.NoShrink(true))
				ui.TextInput(p.model).Placeholder("默认").Label("模型").Style(
					bare, typeUI, flex, s.Height(iconBtnSize), s.TextAlign(s.End), s.PlaceholderColor(colorFaint),
				)
			})
			hbox(s.Height(iconBtnSize), s.Padding(0, sp10), s.Gap(sp8)).Children(func() {
				ui.Text("强度").Style(typeCaption, flex)
				ui.SelectNamed(p.effort, []string{"", "low", "medium", "high", "xhigh", "max"}, func(e string) string {
					return effortNames[e]
				}).Label("强度").Style(bare, typeUI, s.Height(iconBtnSize))
			})
			if hasLead {
				changed := func() bool {
					proj := w.project()
					now := threadOf(proj, proj.PrimaryID)
					return p.agent.Get() != now.Agent || strings.TrimSpace(p.model.Get()) != now.Model || p.effort.Get() != now.Effort
				}
				busy := func() bool {
					proj := w.project()
					return a.locked() || a.status(proj.PrimaryID).State == "working" || proj.NextID != ""
				}
				ui.Show(changed, func() {
					popSep()
					vbox(s.Padding(sp6, sp10, sp4, sp10), s.Gap(sp8)).Children(func() {
						ui.Text(func() string {
							proj := w.project()
							if a.status(proj.PrimaryID).State == "working" {
								return "这一轮停下后才能换。"
							}
							if proj.Home {
								return "会带上指令、记忆和最近几轮对话。"
							}
							return "线程照常跑，回报送给新的主对话。"
						}).Style(typeCaption)
						fillBtn(always("换过去"), func() {
							w.write("切换主对话", p.request("switchLead", project), func(rpc.Response) { popOpen.Set(false) })
						}).Disabled(busy).Style(s.Width(s.Fill))
					})
				})
				now := threadOf(w.peek(), w.peek().PrimaryID)
				seen := []string{now.ID}
				var prev []projects.Lead
				for _, l := range slices.Backward(w.peek().Leads) {
					if slices.Contains(seen, l.Thread) {
						continue
					}
					seen = append(seen, l.Thread)
					prev = append(prev, l)
				}
				if len(prev) > 0 {
					popSep()
					ui.Text("接着以前的").Style(typeCaption, s.Padding(sp6, sp10, sp2, sp10))
					for _, l := range prev {
						th := threadOf(w.peek(), l.Thread)
						fullPrev := engineText(th)
						when := ago(a.now(), l.At)
						if when == "" {
							when = "之前"
						}
						press("接着上次的 "+fullPrev, func() {
							w.write("切换主对话", rpc.Request{Op: "switchLead", Project: project, Thread: l.Thread}, func(rpc.Response) { popOpen.Set(false) })
						}, hoverWash, s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10), s.Gap(sp10)).
							Tooltip(fullPrev).Disabled(busy).Children(func() {
							w.agentIcon(th.Agent, iconSize, colorSoft)
							ui.Text(when).Style(typeUI, flex)
						})
					}
				}
				peeked := w.peek()
				if l := peeked.Lead(); l != nil && l.Soft {
					popSep()
					ui.Text("这个 agent 只靠说明约束。").Style(typeCaption, s.Padding(sp6, sp10, sp4, sp10))
				}
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: sp6})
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
			vbox(s.Align(s.Center), s.Gap(sp12)).Children(func() {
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
			ui.Text("说目标，主对话来拆").Style(typeTitle)
			ui.Text("它只负责派活和收结果，代码由线程去写。").Style(typeBody, s.TextColor(colorSoft), s.Margin(sp6, 0, sp24, 0))
			ui.Text(func() string { return w.project().Root }).Selectable().Style(typeCaption, s.TextColor(colorFaint), oneLine)
		}
	})
	hint := always("说目标，主对话来拆")
	if home {
		hint = always("问进展，或者说要做什么")
	}
	w.workingStrip(project)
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
		a.busy.Set("正在启动…")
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
	}, func() { w.agentPicker(project, false) })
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
			return append(withTimeLabels(mainRows(st, p, messages)), waitingRows(p, id, t.bubbles.Get(), a.status(id).Queue)...)
		}, empty, true)
		w.chatFooter = vbox(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			hbox(s.Width(s.Fill), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				vbox(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Padding(0, sp36), s.Gap(sp8)).Children(func() {
					show := func() { term.Set(true); t.fetchScreen() }
					w.askCard(project, id, show)
					w.stopCard(project, id, show)
				})
			})
			w.workingStrip(project)
			w.composer(t, hint, func() string { return w.whyNot(id) }, t.say, func() { w.agentPicker(project, true) })
		})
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

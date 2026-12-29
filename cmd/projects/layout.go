package main

import (
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type widthClass int

const (
	widthCompact widthClass = iota // < 820
	widthMedium                    // 820..1139
	widthWide                      // >= 1140
)

var (
	stages = []struct{ key, title string }{{"todo", "待开始"}, {"doing", "进行中"}, {"review", "待验收"}, {"done", "已完成"}}
	agents = []string{"claude", "codex", "agy", "pi"}
)

func (w *window) widthClass() widthClass {
	if w.ctx == nil {
		return widthWide
	}
	width := w.ctx.Size().Get().Width
	switch {
	case width >= wideAt:
		return widthWide
	case width >= mediumAt:
		return widthMedium
	default:
		return widthCompact
	}
}

func (w *window) layout() {
	switch w.kind {
	case winTask:
		w.taskWindowLayout()
	case winTaskList:
		w.taskListWindowLayout()
	case winAllTasks:
		w.allTasksWindowLayout()
	default:
		w.mainLayout()
	}
	ui.Shortcut(0, ui.KeyEscape, func() { w.back() })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { w.close() })
}

func (w *window) isTaskPaneOpen() bool {
	if w.widthClass() == widthWide {
		return w.wideTaskOpen.Get()
	}
	return w.narrowTaskOpen.Get()
}

func (w *window) peekTaskPaneOpen() bool {
	if w.widthClass() == widthWide {
		return w.wideTaskOpen.Peek()
	}
	return w.narrowTaskOpen.Peek()
}

func (w *window) mainLayout() {
	taskWidth := ui.NewSignal[float32](taskPaneW)
	paneVisible := func() bool {
		if !w.app.ready.Get() || w.page.Get().form() {
			return false
		}
		if w.page.Get() == allTasks {
			return w.pane.Get().task != ""
		}
		p := w.project()
		return p.ID != "" && !p.Home && w.isTaskPaneOpen()
	}
	docked := func() bool { return w.widthClass() == widthWide && paneVisible() }

	ui.Watch(w.widthClass, func(cur, prev widthClass) {
		if cur != widthCompact {
			w.sidebarOpen.Set(false)
		}
		hasTask := w.page.Peek() != allTasks && w.pane.Peek().task != ""
		switch {
		case prev == widthWide && cur != widthWide:
			w.narrowTaskOpen.Set(hasTask)
		case prev != widthWide && cur == widthWide && hasTask:
			w.wideTaskOpen.Set(true)
		}
	})
	side := s.Of(s.Width(sidebarW), s.NoShrink(true), s.Background(colorSide), s.BorderWidth(0, hair, 0, 0), s.BorderColor(colorLine))

	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(colorBg)).Children(func() {
		ui.Show(func() bool { return w.widthClass() != widthCompact }, func() {
			vbox(side).Children(func() { w.sidebar(false) })
		})
		// Keep Split mounted across all three width tiers so w.middle is
		// never rebuilt and chat scroll/draft/focus survive resizing.
		ui.Split(taskWidth, func() {
			vbox(flex).Children(func() {
				ui.Show(w.app.ready, w.middle, func() {
					titleBar(sp24, sp16, w.chatAtEdge, func() {})
					w.banners()
					w.notReady()
				})
			})
		}, func() {
			ui.Show(docked, func() {
				vbox(flex, s.Padding(sp8, sp8, sp8, 0)).Children(func() {
					vbox(flex, sheet, s.Overflow(s.Clip), motion(drawerTransition), s.Enter(s.Opacity(0), s.X(sp16))).Children(w.tasks)
				})
			})
		}).Second().Reset(taskPaneW).Gap(0).Limits(ui.SplitLimits{
			FirstMin: chatMinW, SecondMin: taskPaneMinW, SecondMax: taskPaneMaxW,
		}).Label("任务页宽度").Collapsed(func() bool { return !docked() }).Style(flex)
	})

	// Compact (<820): the sidebar comes from the left.
	ui.Show(func() bool { return w.widthClass() == widthCompact && w.sidebarOpen.Get() }, func() {
		ui.Overlay(func() {
			ui.Row().Modal().Style(
				s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.Background(colorScrim),
				motion(drawerTransition), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
			).Children(func() {
				vbox(side, s.Height(s.Fill), motion(drawerTransition), s.Enter(s.X(-sidebarW)), s.Exit(s.X(-sidebarW))).
					OnPressOutside(func() { w.sidebarOpen.Set(false) }).
					OverlayShortcut(0, ui.KeyEscape, w.back).
					Children(func() { w.sidebar(true) })
			})
		})
	})

	// Medium (820..1179): the task pane lies over the chat, and the sidebar
	// stays in reach. Compact: it takes the window.
	ui.Show(func() bool { return w.widthClass() != widthWide && paneVisible() }, func() {
		ui.Overlay(func() {
			full := func() bool { return w.widthClass() == widthCompact }
			when := func(yes, no s.Attr) s.Attr {
				return s.Dynamic(func() s.Attr {
					if full() {
						return yes
					}
					return no
				})
			}
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), when(s.Left(0), s.Left(sidebarW)),
				s.Align(s.Stretch), s.Background(colorScrim),
				motion(drawerTransition), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
			).Children(func() {
				ui.Show(func() bool { return !full() }, func() {
					press("回到对话", func() {
						if w.page.Peek() == allTasks {
							w.pane.Set(pane{})
						} else {
							w.closeTaskPane()
						}
					}, flex, s.Radius(0)).Style(s.AlignSelf(s.Stretch))
				})
				vbox(
					motion(drawerTransition), s.Enter(s.X(sp36)), s.Exit(s.X(sp36)),
					when(s.Of(s.Width(s.Fill), s.Padding(0)), s.Of(s.Width(taskPaneW), s.Padding(sp8, sp8, sp8, 0))),
				).OverlayShortcut(0, ui.KeyEscape, w.back).Children(func() {
					vbox(flex, sheet, s.Overflow(s.Clip), when(s.Of(s.Radius(0), s.BorderWidth(0)), s.Attr{})).Children(w.tasks)
				})
			})
		})
	})
}

// chatAtEdge reports whether the chat starts at the window's left edge, under
// the window's own buttons.
func (w *window) chatAtEdge() bool { return w.widthClass() == widthCompact }

func (w *window) connecting() {
	w.paneBar(sp16, func() {})
	w.notReady()
}

func (w *window) notReady() {
	vbox(flex, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text("dev · 连接中").Style(typeCaption)
	})
}

func (w *window) taskWindowLayout() {
	project, taskID := w.fixedProject, w.fixedTask
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorSheet)).Children(func() {
		ui.Show(w.app.ready, func() {
			type viewState struct {
				mode    string
				editing int
			}
			ui.DynamicOn(func() viewState {
				if w.page.Get() == editTask {
					return viewState{mode: "edit", editing: w.formOpen.Get()}
				}
				p, ok := findAny(w.app.state.Get(), project)
				if !ok {
					return viewState{mode: "no_project"}
				}
				if p.Archived {
					return viewState{mode: "project_archived"}
				}
				f, ok := taskOf(p, taskID)
				if !ok {
					return viewState{mode: "no_task"}
				}
				if f.Archived {
					return viewState{mode: "task_archived"}
				}
				return viewState{mode: "ok"}
			}, func(st viewState) {
				switch st.mode {
				case "edit":
					w.editor()
				case "no_project":
					w.goneNotice("这个项目已经不在了。", "", nil)
				case "project_archived":
					p, _ := findAny(w.app.state.Peek(), project)
					w.goneNotice("所属项目「"+p.Name+"」已归档。", "恢复项目", func() {
						w.write("恢复项目", rpc.Request{Op: "archive", Project: project}, nil)
					})
				case "no_task":
					w.goneNotice("这条任务已经不在了。", "", nil)
				case "task_archived":
					p, _ := findAny(w.app.state.Peek(), project)
					f, _ := taskOf(p, taskID)
					w.archivedTaskNotice(project, f)
				default:
					ui.Column().Style(flex, s.Background(colorSheet), s.MinWidth(0)).Children(func() {
						ui.DynamicOn(w.pane.Get, func(p pane) {
							ui.Column().Style(flex, s.MinWidth(0)).Children(func() {
								switch {
								case p.output != "":
									w.outputView(project, p)
								case p.talking:
									w.threadView(project, p)
								default:
									w.taskPage(project, taskID)
								}
							})
						})
					})
				}
			})
		}, w.connecting)
	})
	ui.Watch(func() string {
		p, ok := findAny(w.app.state.Get(), project)
		if !ok {
			return ""
		}
		f, ok := taskOf(p, taskID)
		if !ok {
			return ""
		}
		return f.Title
	}, func(title, _ string) {
		if title != "" {
			w.setTitle(title)
		}
	})
}

func (w *window) taskListWindowLayout() {
	project := w.fixedProject
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorSheet)).Children(func() {
		ui.Show(w.app.ready, func() {
			type viewState struct {
				mode    string
				editing int
			}
			ui.DynamicOn(func() viewState {
				if w.page.Get() == editTask {
					return viewState{mode: "edit", editing: w.formOpen.Get()}
				}
				p, ok := findAny(w.app.state.Get(), project)
				if !ok {
					return viewState{mode: "no_project"}
				}
				if p.Archived {
					return viewState{mode: "project_archived"}
				}
				return viewState{mode: "ok"}
			}, func(st viewState) {
				switch st.mode {
				case "edit":
					w.editor()
				case "no_project":
					w.goneNotice("这个项目已经不在了。", "", nil)
				case "project_archived":
					p, _ := findAny(w.app.state.Peek(), project)
					w.goneNotice("所属项目「"+p.Name+"」已归档。", "恢复项目", func() {
						w.write("恢复项目", rpc.Request{Op: "archive", Project: project}, nil)
					})
				default:
					w.tasks()
				}
			})
		}, w.connecting)
	})
	ui.Watch(func() string {
		p, ok := findAny(w.app.state.Get(), project)
		if !ok || p.Name == "" {
			return ""
		}
		return p.Name + " · 任务"
	}, func(title, _ string) {
		if title != "" {
			w.setTitle(title)
		}
	})
}

// allTasksWindowLayout is the page of all projects. A task opens in it.
func (w *window) allTasksWindowLayout() {
	vbox(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color {
		if w.pane.Get().task != "" || w.page.Get().form() {
			return colorSheet
		}
		return colorBg
	})).Children(func() {
		ui.Show(w.app.ready, func() {
			ui.DynamicOn(func() int {
				if w.page.Get() == editTask {
					return w.formOpen.Get()
				}
				return 0
			}, func(form int) {
				if form != 0 {
					w.editor()
					return
				}
				w.tasks()
			})
		}, w.connecting)
	})
}

func (w *window) goneNotice(message, action string, do func()) {
	w.paneBar(sp16, func() {})
	vbox(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24), s.Gap(sp16)).Children(func() {
		ui.Text(message).Selectable().Style(typeUI, s.TextColor(colorSoft))
		if action != "" && do != nil {
			lineBtn(action, do).Disabled(w.app.locked)
		}
	})
}

func (w *window) archivedTaskNotice(project string, f projects.Feature) {
	w.paneBar(sp16, func() {})
	vbox(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24), s.Gap(sp8)).Children(func() {
		if f.Title != "" {
			ui.Text(f.Title).Selectable().Style(typeHeading, s.TextAlign(s.Center))
		}
		ui.Text("这条任务已归档，会话已关闭。").Selectable().Style(typeUI, s.TextColor(colorSoft))
		lineBtn("取消归档", func() {
			w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: f.ID}, nil)
		}).Disabled(w.app.locked).Style(s.Margin(sp8, 0, 0, 0))
	})
}

// banners are about the whole window: what failed, and the way to dev.
func (w *window) banners() {
	bar := func(on func() bool, back s.Color, body func()) {
		ui.Show(on, func() {
			hbox(s.Padding(sp6, sp12, sp6, sp20), s.Gap(sp10), s.MinHeight(btnH), s.NoShrink(true), s.Background(back)).Children(body)
		})
	}
	failed := func(problem *ui.Signal[string]) {
		bar(func() bool { return problem.Get() != "" }, colorBadTint, func() {
			mark("error", markSize, 0)
			ui.Text(problem).Selectable().Style(flex, typeUI)
			iconBtn(icoClose, "关闭提示", "关闭提示", func() { problem.Set("") })
		})
	}
	failed(w.problem)
	failed(w.app.problem)
	bar(w.app.outdated.Get, colorWash, func() { ui.Text(outdated).Style(typeUI, flex) })
	bar(w.app.offline.Get, colorBadTint, func() {
		mark("error", markSize, 0)
		ui.Text(func() string {
			at := w.app.lastSeen.Get()
			if at.IsZero() {
				return "连不上 dev，正在重试。"
			}
			return "和 dev 断开了，正在重连。下面是 " + at.Format("15:04") + " 的内容。"
		}).Style(typeUI, tabular, flex)
	})
	bar(w.app.locked, colorWash, func() { ui.Text(w.app.busy).Style(typeUI, s.TextColor(colorSoft)) })
}

func (w *window) middle() {
	type key struct {
		page    page
		project string
		form    int
	}
	ui.DynamicOn(func() key {
		k := key{page: w.page.Get()}
		if k.page != allTasks { // That page stays while tasks of several projects open.
			k.project = w.selected.Get()
		}
		if k.page.form() {
			k.form = w.formOpen.Get()
		}
		return k
	}, func(k key) {
		if k.page.form() {
			w.editor()
			return
		}
		vbox(flex).Children(func() {
			if k.page == allTasks {
				w.inbox()
				return
			}
			w.mainView(k.project)
		})
	})
}

// tasks is the right task pane in the main window, or a whole task list window.
// The list keeps its place while a task is open.
func (w *window) tasks() {
	// A closing sheet keeps its last content until the exit animation finishes.
	shown := ui.NewSignal(w.pane.Peek())
	ui.Watch(func() pane {
		p := w.pane.Get()
		if w.kind != winMain || (w.page.Get() != allTasks && w.isTaskPaneOpen()) || p.task != "" {
			return p
		}
		return shown.Peek()
	}, func(p, _ pane) {
		shown.Set(p)
	})
	ui.DynamicOn(w.selected.Get, func(project string) {
		vbox(flex).Children(func() {
			ui.DynamicOn(shown.Get, func(p pane) {
				vbox(flex).Children(func() {
					switch {
					case p.task == "" && w.kind == winAllTasks:
						w.inbox()
					case p.task == "" && w.kind == winMain:
						w.rightPane(project)
					case p.task == "":
						w.listWindow(project)
					case p.output != "":
						w.outputView(project, p)
					case p.talking:
						w.threadView(project, p)
					default:
						w.taskPage(project, p.task)
					}
				})
			})
		})
	})
}

func (w *window) openTaskPane() {
	if w.ctx == nil {
		w.wideTaskOpen.Set(true)
		w.narrowTaskOpen.Set(true)
		return
	}
	if w.widthClass() == widthWide {
		w.wideTaskOpen.Set(true)
	} else {
		w.narrowTaskOpen.Set(true)
	}
}

func (w *window) closeTaskPane() {
	if w.ctx == nil {
		w.wideTaskOpen.Set(false)
		w.narrowTaskOpen.Set(false)
	} else if w.widthClass() == widthWide {
		w.wideTaskOpen.Set(false)
	} else {
		w.narrowTaskOpen.Set(false)
	}
	w.pane.Set(pane{})
}

func (w *window) openTask(id string) {
	if w.kind == winMain && w.page.Peek() != mainChat {
		if !w.leave() {
			return
		}
		w.page.Set(mainChat)
	}
	w.rightTab.Set(tabTasks)
	w.pane.Set(pane{task: id})
	w.sidebarOpen.Set(false)
	if w.kind == winMain {
		w.openTaskPane()
	}
}

// back goes up one level within this window: the sidebar drawer closes first,
// then an output or conversation goes to its task, a task to the list, and an
// overlay task list collapses. It never closes a window.
func (w *window) back() {
	if w.kind == winMain && w.sidebarOpen.Peek() {
		w.sidebarOpen.Set(false)
		return
	}
	p := w.pane.Peek()
	switch {
	case w.page.Peek().form():
	case p.output != "" || p.talking:
		w.pane.Set(pane{task: p.task})
	case p.task != "" && w.kind != winTask:
		w.pane.Set(pane{})
	case w.kind == winMain && w.page.Peek() == mainChat && p.task == "" && w.rightTab.Peek() == tabContext && w.contexts[w.selected.Peek()] != nil && w.contexts[w.selected.Peek()].addOpen.Peek():
		w.contexts[w.selected.Peek()].addOpen.Set(false)
	case w.kind == winMain && w.page.Peek() != allTasks && w.peekTaskPaneOpen() && w.widthClass() != widthWide:
		w.closeTaskPane()
	}
}

func stageTitle(key string) string {
	for _, st := range stages {
		if st.key == key {
			return st.title
		}
	}
	return ""
}

func lastThread(f projects.Feature) projects.Thread {
	if len(f.Threads) == 0 {
		return projects.Thread{}
	}
	return f.Threads[len(f.Threads)-1]
}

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
	// Legacy aliases kept until all panes are migrated to token bundles.
	small   = typeUI
	muted   = typeCaption
	mono    = typeMonoUI
	heading = typeHeading
	label   = typeUIStrong
	side    = colorSidebar
	picked  = colorSelected

	stages = []struct{ key, title string }{{"todo", "待开始"}, {"doing", "进行中"}, {"review", "待验收"}, {"done", "已完成"}}
	agents = []string{"claude", "codex", "agy", "pi"}
)

func (w *window) widthClass() widthClass {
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

func (w *window) widthClassPeek() widthClass {
	if w.ctx == nil {
		return widthWide
	}
	width := w.ctx.Size().Peek().Width
	switch {
	case width >= wideAt:
		return widthWide
	case width >= mediumAt:
		return widthMedium
	default:
		return widthCompact
	}
}

func (w *window) narrow() bool { return w.widthClass() != widthWide }

func (w *window) layout() {
	switch w.kind {
	case winTask:
		w.taskWindowLayout()
	case winTaskList:
		w.taskListWindowLayout()
	default:
		w.mainLayout()
	}
	ui.Shortcut(0, ui.KeyEscape, func() { w.back() })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { w.close() })
}

func (w *window) mainLayout() {
	taskWidth := ui.NewSignal[float32](taskPaneDefaultW)
	canTasks := func() bool { return w.app.ready.Get() && w.page.Get() == mainChat && w.selected.Get() != "" }
	dockTasks := func() bool { return w.widthClass() == widthWide && canTasks() }

	ui.Watch(w.widthClass, func(cur, _ widthClass) {
		if cur == widthWide {
			w.tasksOpen.Set(false)
		}
		if cur != widthCompact {
			w.sidebarOpen.Set(false)
		}
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorBg)).Children(func() {
		w.banners()
		ui.Row().Style(flex, s.Align(s.Stretch)).Children(func() {
			ui.Show(func() bool { return w.widthClass() != widthCompact }, func() {
				ui.Column().Style(
					s.Width(sidebarW), s.NoShrink(true),
					s.Background(colorSidebar),
					s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorBorder),
				).Children(func() { w.sidebar(false) })
			})
			// Keep Split mounted across all three width tiers so w.middle is
			// never rebuilt and chat scroll/draft/focus survive resizing.
			ui.Split(taskWidth, func() {
				ui.Show(w.app.ready, w.middle, func() {
					ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text("dev · 连接中").Style(typeCaption)
					})
				})
			}, func() {
				ui.Show(dockTasks, w.tasks)
			}).Second().Reset(taskPaneDefaultW).Limits(ui.SplitLimits{
				SecondMin: taskPaneMinW, SecondMax: taskPaneMaxW,
			}).Collapsed(func() bool { return !dockTasks() }).Style(flex)
		})
	})

	// Compact (<820) left sidebar overlay drawer.
	ui.Show(func() bool { return w.widthClass() == widthCompact && w.sidebarOpen.Get() }, func() {
		ui.Overlay(func() {
			ui.Row().Modal().Style(
				s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
				s.Background(colorScrim),
				motion(drawerTransition),
				s.Enter(s.Opacity(0)),
				s.Exit(s.Opacity(0)),
			).Children(func() {
				ui.Column().Style(
					s.Width(sidebarW), s.Height(s.Fill),
					s.Background(colorSidebar),
					s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorBorder),
					motion(drawerTransition),
					s.Enter(s.X(-sidebarW)),
					s.Exit(s.X(-sidebarW)),
				).OnPressOutside(func() { w.sidebarOpen.Set(false) }).
					OverlayShortcut(0, ui.KeyEscape, func() { w.sidebarOpen.Set(false) }).
					Children(func() { w.sidebar(true) })
			})
		})
	})

	// Medium (820..1139, 420px from right) and compact (<820, full window) tasks drawer.
	ui.Show(func() bool { return w.widthClass() != widthWide && canTasks() && w.tasksOpen.Get() }, func() {
		ui.Overlay(func() {
			full := func() bool { return w.widthClass() == widthCompact }
			ui.Row().Modal().Style(
				s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
				s.Justify(s.End),
				s.Background(colorScrim),
				motion(drawerTransition),
				s.Enter(s.Opacity(0)),
				s.Exit(s.Opacity(0)),
			).Children(func() {
				panel := ui.Column().Style(
					s.Dynamic(func() s.Attr {
						if full() {
							return s.Of(s.Width(s.Fill), s.BorderWidth(0))
						}
						return s.Of(s.Width(taskPaneDefaultW), s.BorderWidth(0, 0, 0, 1), s.BorderColor(colorBorder))
					}),
					s.Height(s.Fill),
					s.Background(colorSurface),
					motion(drawerTransition),
					s.Enter(s.X(taskPaneDefaultW)),
					s.Exit(s.X(taskPaneDefaultW)),
				).OverlayShortcut(0, ui.KeyEscape, func() { w.back() }).
					Children(w.tasks)
				panel.OnPressOutside(func() {
					if !full() {
						w.tasksOpen.Set(false)
					}
				})
			})
		})
	})
}

func (w *window) taskWindowLayout() {
	project, taskID := w.fixedProject, w.fixedTask
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorSurface)).Children(func() {
		w.banners()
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
					ui.Column().Style(flex, s.Background(colorSurface), s.MinWidth(0)).Children(func() {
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
		}, func() {
			ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("dev · 连接中").Style(typeCaption)
			})
		})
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
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(colorSurface)).Children(func() {
		w.banners()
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
		}, func() {
			ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("dev · 连接中").Style(typeCaption)
			})
		})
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

func (w *window) goneNotice(message, action string, do func()) {
	ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24), s.Gap(sp12), s.Background(colorSurface)).Children(func() {
		ui.Text(message).Selectable().Style(typeUIStrong)
		if action != "" && do != nil {
			ui.Button(action).Disabled(w.app.locked).OnClick(do)
		}
	})
}

func (w *window) archivedTaskNotice(project string, f projects.Feature) {
	ui.Column().Style(flex, s.Align(s.Center), s.Justify(s.Center), s.Padding(sp24), s.Gap(sp12), s.Background(colorSurface)).Children(func() {
		if f.Title != "" {
			ui.Text(f.Title).Selectable().Style(typeHeading)
		}
		ui.Text("这条任务已归档，会话已关闭。").Selectable().Style(typeCaption)
		ui.Button("取消归档").Disabled(w.app.locked).OnClick(func() {
			w.write("取消归档", rpc.Request{Op: "archiveFeature", Project: project, Feature: f.ID}, nil)
		})
	})
}

func (w *window) banners() {
	bar := func(on func() bool, body func()) {
		ui.Show(on, func() {
			ui.Row().Style(
				s.Padding(sp8, sp16), s.Gap(sp12), s.Align(s.Center),
				s.Background(colorSidebar),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorBorder),
			).Children(body)
		})
	}
	bar(func() bool { return w.problem.Get() != "" }, func() {
		ui.Text(w.problem).Selectable().Style(flex, typeUI, s.TextColor(colorBad))
		iconBtn(icoClose, "关闭提示", "关闭提示", func() { w.problem.Set("") })
	})
	bar(func() bool { return w.app.problem.Get() != "" }, func() {
		ui.Text(w.app.problem).Selectable().Style(flex, typeUI, s.TextColor(colorBad))
		iconBtn(icoClose, "关闭提示", "关闭提示", func() { w.app.problem.Set("") })
	})
	bar(w.app.outdated.Get, func() { ui.Text(outdated).Style(typeCaption) })
	bar(w.app.offline.Get, func() {
		ui.Text(func() string {
			at := w.app.lastSeen.Get()
			if at.IsZero() {
				return "连不上 dev，正在重试。"
			}
			return "和 dev 断开了，正在重连。下面是 " + at.Format("15:04") + " 的内容。"
		}).Style(typeCaption, tabular)
	})
	bar(w.app.locked, func() { ui.Text(w.app.busy).Style(typeCaption) })
}

func (w *window) navRow(name string, selected, waits, archived bool, action func()) {
	b := ui.Button("").Label(name).OnClick(action).Style(
		motion(hoverTransition),
		s.Width(s.Fill),
		s.Height(navRowH),
		s.Padding(0, sp12),
		s.Gap(sp8),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Radius(rad8),
		s.BorderWidth(0),
		s.MinWidth(0),
	)
	if selected {
		b.Style(
			s.Background(colorSelected),
			s.Hover(s.Background(hoverOn(colorSelected))),
			s.Pressed(s.Background(pressOn(colorSelected))),
		)
	} else {
		b.Style(
			s.Background(s.Transparent),
			s.Hover(s.Background(colorHoverOverlay)),
			s.Pressed(s.Background(colorPressOverlay)),
		)
	}
	if archived {
		b.Tooltip("点击恢复项目")
	}
	b.Children(func() {
		st := typeUI
		if selected {
			st = typeUIStrong
		} else if archived {
			st = s.Of(typeUI, s.TextColor(colorMuted))
		}
		ui.Text(name).Style(st, flex, s.NoWrap(true), s.MaxLines(1)).TooltipTruncated()
		if waits {
			urgentDot()
		}
	})
}

func (w *window) sidebar(drawer bool) {
	a := w.app
	// Top bar (height 52).
	ui.Row().Style(
		s.Height(topBarH), s.NoShrink(true),
		s.Padding(0, sp12, 0, sp16), s.Gap(sp8), s.Align(s.Center),
	).Children(func() {
		ui.Text(appName).Style(typeHeading, flex, s.NoWrap(true))
		if drawer {
			iconBtn(icoClose, "关闭侧栏", "关闭侧栏", func() { w.sidebarOpen.Set(false) })
		}
	})

	// Scrollable navigation list with 8px side inset, 4px row gap.
	ui.Show(a.ready, func() {
		type navEntry struct {
			id, name           string
			head               bool
			archived, selected bool
			waits              bool
		}
		ui.ScrollView().Style(flex, s.Padding(sp4, sp8, sp12, sp8), s.Gap(sp4)).Children(func() {
			ui.For(func() []navEntry {
				var active, archived []navEntry
				live := a.live.Get()
				for _, p := range a.state.Get().Projects {
					e := navEntry{id: p.ID, name: p.Name, archived: p.Archived, selected: p.ID == w.selected.Get()}
					if !p.Archived {
						e.waits = live[p.PrimaryID].State == "needs_you"
						for _, f := range p.Features {
							e.waits = e.waits || !f.Archived && urgent(f, live)
						}
						active = append(active, e)
					} else {
						archived = append(archived, e)
					}
				}
				var out []navEntry
				if len(active) > 0 {
					out = append(out, navEntry{id: "head:active", name: "项目", head: true})
					out = append(out, active...)
				}
				if len(archived) > 0 {
					out = append(out, navEntry{id: "head:archived", name: "已归档", head: true, archived: true})
					out = append(out, archived...)
				}
				return out
			}, func(e navEntry) string { return e.id }, func(e navEntry) {
				if e.head {
					top := sp4
					if e.archived {
						top = sp12
					}
					ui.Text(e.name).Style(typeMicro, s.Padding(top, sp12, sp4, sp12))
					return
				}
				w.navRow(e.name, e.selected, e.waits, e.archived, func() {
					if e.archived {
						if w.leave() {
							w.write("恢复项目", rpc.Request{Op: "archive", Project: e.id}, func(rpc.Response) { w.selectProject(e.id) })
						}
						return
					}
					w.selectProject(e.id)
				})
			})
		})
	}, func() {
		ui.Column().Style(flex, s.Padding(sp12, sp16)).Children(func() {
			ui.Text("dev · 连接中").Style(typeCaption)
		})
	})

	// Fixed bottom bar: dev connection status, add project, project settings.
	ui.Row().Style(
		s.NoShrink(true),
		s.Padding(sp8, sp12), s.Gap(sp8), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorBorder),
	).Children(func() {
		ui.Box().Style(
			s.Width(dotSize), s.Height(dotSize), s.Radius(radFull), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				switch {
				case a.offline.Get():
					return s.Background(colorBad)
				case a.ready.Get():
					return s.Background(colorOk)
				default:
					return s.Background(colorMuted)
				}
			}),
		)
		ui.Text(func() string {
			switch {
			case a.offline.Get():
				return "dev · 已断开"
			case a.ready.Get():
				return "dev · 已连接"
			default:
				return "dev · 连接中"
			}
		}).Style(typeCaption, flex, s.NoWrap(true))
		ui.Show(a.ready, func() {
			iconBtn(icoPlus, "新增项目", "新增项目", func() { w.show(createProject, "") }).Disabled(a.locked)
			ui.Show(func() bool { return w.project().ID != "" }, func() {
				iconBtn(icoSettings, "项目设置", "项目设置", func() { w.show(settings, "") }).Disabled(a.locked)
			})
		})
	})
}

func (w *window) middle() {
	type key struct {
		page    page
		project string
		form    int
	}
	ui.DynamicOn(func() key {
		k := key{page: w.page.Get(), project: w.selected.Get()}
		if k.page != mainChat {
			k.form = w.formOpen.Get()
		}
		return k
	}, func(k key) {
		if k.page != mainChat {
			w.editor()
			return
		}
		ui.Column().Style(flex, s.MinWidth(0)).Children(func() { w.mainView(k.project) })
	})
}

// tasks is the right column, or the body of a task list window. The list
// keeps its place while a task is open.
func (w *window) tasks() {
	ui.DynamicOn(func() string { return w.selected.Get() }, func(project string) {
		ui.Column().Style(flex, s.Background(colorSurface), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(w.pane.Get, func(p pane) {
				ui.Column().Style(flex, s.MinWidth(0)).Children(func() {
					switch {
					case p.task == "":
						w.taskList(project)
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

func (w *window) openTask(id string) {
	w.pane.Set(pane{task: id})
	if w.kind == winMain && w.widthClassPeek() != widthWide {
		w.sidebarOpen.Set(false)
		w.tasksOpen.Set(true)
	}
}

// back goes up one level within this window: compact sidebar closes first,
// then output/conversation to its task, task to the list (except in a
// single-task window), and list drawer back to main chat. Never closes a window.
func (w *window) back() {
	if w.kind == winMain && w.sidebarOpen.Peek() {
		w.sidebarOpen.Set(false)
		return
	}
	p := w.pane.Peek()
	switch {
	case w.page.Peek() != mainChat:
	case p.output != "" || p.talking:
		w.pane.Set(pane{task: p.task})
	case p.task != "" && w.kind != winTask:
		w.pane.Set(pane{})
	case w.kind == winMain && w.tasksOpen.Peek():
		w.tasksOpen.Set(false)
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

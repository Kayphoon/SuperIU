package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type rightTab int

const (
	tabTasks rightTab = iota
	tabContext
)

const (
	contextInstructionsH float32 = 108
	contextMemoryH       float32 = 132
)

// contextDraft holds per-project Context panel state so switching projects
// never bleeds drafts, conflicts, add-file input, or errors across projects.
type contextDraft struct {
	instructions     *ui.Signal[string]
	memory           *ui.Signal[string]
	baseInstructions *ui.Signal[string]
	baseMemory       *ui.Signal[string]
	baseRev          *ui.Signal[int64]
	serverRev        *ui.Signal[int64]
	conflict         *ui.Signal[string]
	problem          *ui.Signal[string]
	saved            *ui.Signal[bool]

	addOpen   *ui.Signal[bool]
	addPath   *ui.Signal[string]
	addPinned *ui.Signal[bool]
}

func (d *contextDraft) dirty() bool {
	return d.instructions.Get() != d.baseInstructions.Get() || d.memory.Get() != d.baseMemory.Get()
}

func (d *contextDraft) dirtyPeek() bool {
	return d.instructions.Peek() != d.baseInstructions.Peek() || d.memory.Peek() != d.baseMemory.Peek()
}

func (w *window) contextDraft(project string) *contextDraft {
	if d := w.contexts[project]; d != nil {
		return d
	}
	p, _ := find(w.app.state.Peek(), project)
	d := &contextDraft{
		instructions:     ui.NewSignal(p.Instructions),
		memory:           ui.NewSignal(p.Memory),
		baseInstructions: ui.NewSignal(p.Instructions),
		baseMemory:       ui.NewSignal(p.Memory),
		baseRev:          ui.NewSignal(p.Rev),
		serverRev:        ui.NewSignal(p.Rev),
		conflict:         ui.NewSignal(""),
		problem:          ui.NewSignal(""),
		saved:            ui.NewSignal(false),
		addOpen:          ui.NewSignal(false),
		addPath:          ui.NewSignal(""),
		addPinned:        ui.NewSignal(false),
	}
	w.contexts[project] = d
	return d
}

// syncContexts reconciles open per-project Context drafts with a new snapshot.
// File operations do not bump Rev, so they leave text drafts untouched; remote
// text edits or agent memory updates sync cleanly when clean, or raise an
// explicit conflict notice while keeping local edits intact.
func (w *window) syncContexts(st projects.State) {
	for project, d := range w.contexts {
		p, ok := find(st, project)
		if !ok || p.Home {
			delete(w.contexts, project)
			continue
		}
		if d.serverRev.Peek() != p.Rev {
			d.serverRev.Set(p.Rev)
		}
		if p.Rev == d.baseRev.Peek() && p.Instructions == d.baseInstructions.Peek() && p.Memory == d.baseMemory.Peek() {
			continue
		}
		if !d.dirtyPeek() && d.conflict.Peek() == "" {
			d.instructions.Set(p.Instructions)
			d.memory.Set(p.Memory)
			d.baseInstructions.Set(p.Instructions)
			d.baseMemory.Set(p.Memory)
			d.baseRev.Set(p.Rev)
			continue
		}
		d.saved.Set(false)
		d.conflict.Set("指令或记忆已在别处更新，你的草稿已保留。点「覆盖保存」会盖掉那边，或点「载入最新」放弃草稿。")
	}
}

func (w *window) rightPane(project string) {
	ui.DynamicOn(w.rightTab.Get, func(tab rightTab) {
		vbox(flex).Children(func() {
			if tab == tabContext {
				w.contextPane(project)
				return
			}
			w.taskListPane(project)
		})
	})
}

func (w *window) rightTabBar(project string) {
	d := w.contextDraft(project)
	tabBtn := func(label, text string, target rightTab, badge func()) {
		active := func() bool { return w.rightTab.Get() == target }
		press(label, func() { w.rightTab.Set(target) },
			s.Height(iconBtnSize-sp4), s.Padding(0, sp10), s.Gap(sp6), s.Radius(rad8), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if active() {
					return s.Of(s.Background(colorPick), s.Hover(s.Background(colorPick)))
				}
				return hoverWash
			}),
		).Children(func() {
			ui.Text(text).Style(s.NoWrap(true), s.Dynamic(func() s.Attr {
				if active() {
					return tx(12, 18, s.Medium, colorInk)
				}
				return tx(12, 18, s.Regular, colorSoft)
			}))
			if badge != nil {
				badge()
			}
		})
	}
	hbox(s.Background(colorWash), s.Radius(rad8), s.Padding(sp2), s.Gap(sp2), s.NoShrink(true)).Children(func() {
		tabBtn("任务页", "任务", tabTasks, nil)
		tabBtn("Context", "Context", tabContext, func() {
			ui.Show(func() bool { return d.dirty() || d.conflict.Get() != "" }, func() {
				ui.Box().Label("上下文有未保存改动").Style(
					s.Width(sp6), s.Height(sp6), s.Radius(radFull), s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						if d.conflict.Get() != "" {
							return s.Background(colorCallFill)
						}
						return s.Background(colorMain)
					}),
				)
			})
		})
	})
}

func (w *window) contextPane(project string) {
	a := w.app
	d := w.contextDraft(project)
	proj := func() projects.Project {
		p, _ := find(a.state.Get(), project)
		return p
	}

	ui.Watch(func() [2]string {
		return [2]string{d.instructions.Get(), d.memory.Get()}
	}, func(_, _ [2]string) {
		if d.saved.Peek() {
			d.saved.Set(false)
		}
	})

	var panel ui.Element
	panel = vbox(flex).Role(ui.RoleRegion).Label("Context 面板")
	panel.OnPressInside(func() {
		if !panel.FocusWithin() && w.ctx != nil {
			w.ctx.Blur()
		}
	}).Children(func() {
		w.paneBar(sp16, func() {
			w.rightTabBar(project)
			ui.Spacer()
			iconBtn(icoClose, "收起任务栏", "收起面板", func() { w.closeTaskPane() })
		})
		hline()

		// Keep conflict and error banners pinned above the scroll area so they stay
		// visible even on small windows or when scrolled down to files.
		ui.Show(func() bool { return d.conflict.Get() != "" }, func() {
			vbox(s.Padding(sp10, sp16, 0, sp16), s.NoShrink(true)).Children(func() {
				vbox(s.Padding(sp10, sp12), s.Gap(sp8), s.Radius(rad8), s.Background(colorCallTint), s.BorderWidth(hair), s.BorderColor(colorRule)).Children(func() {
					hbox(s.Gap(sp8), s.Align(s.Start)).Children(func() {
						hbox(s.Height(18), s.NoShrink(true)).Children(func() { mark("needs", markSize, 0) })
						ui.Text(d.conflict).Selectable().Style(typeCaption, s.TextColor(colorInk), flex)
					})
					hbox(s.Gap(sp8), s.Wrap(true)).Children(func() {
						lineBtn("载入最新", func() { w.reloadContext(project) }).Disabled(a.locked).Style(s.Height(iconBtnSize), s.Padding(0, sp10))
						fillBtn(always("覆盖保存"), func() { w.saveContext(project, true) }).Disabled(a.locked).Style(s.Height(iconBtnSize), s.Padding(0, sp12))
					})
				})
			})
		})

		ui.Show(func() bool { return d.problem.Get() != "" }, func() {
			vbox(s.Padding(sp10, sp16, 0, sp16), s.NoShrink(true)).Children(func() {
				hbox(s.Padding(sp6, sp8, sp6, sp10), s.Gap(sp8), s.Radius(rad8), s.Background(colorBadTint)).Children(func() {
					mark("error", markSize, 0)
					ui.Text(d.problem).Selectable().Style(typeCaption, s.TextColor(colorInk), flex)
					iconBtn(icoClose, "关闭上下文提示", "关闭提示", func() { d.problem.Set("") })
				})
			})
		})

		fieldLook := s.Of(typeUI, s.Background(colorBg), s.Radius(rad8), s.BorderWidth(hair), s.BorderColor(colorRule), s.PlaceholderColor(colorFaint))

		ui.ScrollView().TrackScroll(w.scrollState("context:"+project)).Style(flex, s.Padding(sp12, sp16, sp24, sp16)).Children(func() {
			vbox(s.Width(s.Fill), s.Gap(sp16)).Children(func() {
				// Instructions
				vbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
					hbox(s.Gap(sp8)).Children(func() {
						ui.Text("项目指令").Style(typeUIStrong, s.NoShrink(true))
						ui.Text("新线程自动带入").Style(typeMicro, flex, oneLine)
					})
					ui.TextArea(d.instructions).Placeholder("约定工作方式、代码规范、验收要求…").ReadOnly(a.locked).Label("项目指令").Style(
						fieldLook, s.Width(s.Fill), s.Height(contextInstructionsH), s.Padding(sp8, sp10),
					)
				})

				// Shared Memory
				vbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
					hbox(s.Gap(sp8)).Children(func() {
						ui.Text("共享记忆").Style(typeUIStrong, s.NoShrink(true))
						ui.Text("线程间共享，agent 可读写").Style(typeMicro, flex, oneLine)
					})
					ui.TextArea(d.memory).Placeholder("记录决策、约束与踩坑，agent 也会写入这里…").ReadOnly(a.locked).Label("共享记忆").Style(
						fieldLook, s.Width(s.Fill), s.Height(contextMemoryH), s.Padding(sp8, sp10),
					)
				})

				// Save row (hidden while conflict banner holds the primary overwrite/reload actions).
				ui.Show(func() bool { return d.conflict.Get() == "" }, func() {
					hbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
						ui.Text(func() string {
							switch {
							case d.dirty():
								return "有未保存改动"
							case d.saved.Get():
								return "已保存"
							default:
								return ""
							}
						}).Style(typeCaption, flex, oneLine, s.Dynamic(func() s.Attr {
							switch {
							case d.dirty():
								return s.TextColor(colorMain)
							case d.saved.Get():
								return s.TextColor(colorReady)
							default:
								return s.TextColor(colorFaint)
							}
						}))
						ui.Show(func() bool { return d.dirty() }, func() {
							sideBtn("还原", func() { w.reloadContext(project) }).Disabled(a.locked).Style(s.Height(iconBtnSize), s.Padding(0, sp10))
						})
						fillBtn(always("保存"), func() { w.saveContext(project, false) }).Disabled(func() bool {
							return a.locked() || !d.dirty()
						}).Style(s.Height(iconBtnSize), s.Padding(0, sp12))
					})
				})

				// Memory change log: shows source (main chat or task/worker) and append/edit
				// kind so users can independently undo any note even before main chat starts.
				memoryNotes := ui.NewMemoFunc(func() []projects.Note {
					src := proj().Notes
					if len(src) == 0 {
						return nil
					}
					out := make([]projects.Note, len(src))
					for i, n := range src {
						out[len(src)-1-i] = n
					}
					return out
				}, slices.Equal)

				ui.Show(func() bool { return len(memoryNotes.Get()) > 0 }, func() {
					vbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
						hbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
							ui.Text("记忆记录").Style(typeUIStrong, s.NoShrink(true))
							ui.Text(func() string { return fmt.Sprintf("%d", len(memoryNotes.Get())) }).Style(typeCaption, s.TextColor(colorFaint), tabular, s.NoShrink(true))
							ui.Text("可按来源独立撤回").Style(typeMicro, flex, oneLine)
						})
						ui.For(memoryNotes, func(n projects.Note) string { return n.ID }, func(n projects.Note) {
							w.contextNoteRow(project, n)
						})
					})
				})
				hline()

				// Pinned Files
				pinnedFiles := ui.NewMemoFunc(func() []projects.ContextFile {
					var out []projects.ContextFile
					for _, f := range proj().Files {
						if f.Pinned {
							out = append(out, f)
						}
					}
					return out
				}, func(a, b []projects.ContextFile) bool {
					if len(a) != len(b) {
						return false
					}
					for i := range a {
						if a[i] != b[i] {
							return false
						}
					}
					return true
				})

				otherFiles := ui.NewMemoFunc(func() []projects.ContextFile {
					var out []projects.ContextFile
					for _, f := range proj().Files {
						if !f.Pinned {
							out = append(out, f)
						}
					}
					return out
				}, func(a, b []projects.ContextFile) bool {
					if len(a) != len(b) {
						return false
					}
					for i := range a {
						if a[i] != b[i] {
							return false
						}
					}
					return true
				})

				vbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
					hbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
						icon(icoPin, 14, colorMain)
						ui.Text("置顶文件").Style(typeUIStrong, s.NoShrink(true))
						ui.Text(func() string {
							if n := len(pinnedFiles.Get()); n > 0 {
								return fmt.Sprintf("%d · 线程优先读取", n)
							}
							return "线程优先读取"
						}).Style(typeMicro, tabular, flex, oneLine)
					})
					ui.Show(func() bool { return len(pinnedFiles.Get()) == 0 }, func() {
						vbox(s.Width(s.Fill), s.Padding(sp10, sp12), s.Radius(rad8), s.Background(colorWash)).Children(func() {
							ui.Text("还没有置顶文件。置顶后，所有线程会优先读取。").Style(typeCaption)
						})
					})
					ui.For(pinnedFiles, func(f projects.ContextFile) string { return "pin:" + f.Path }, func(f projects.ContextFile) {
						w.contextFileRow(project, f)
					})
				})

				// Project Files
				vbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
					hbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
						ui.Text("项目文件").Style(typeUIStrong, s.NoShrink(true))
						ui.Text(func() string {
							if n := len(otherFiles.Get()); n > 0 {
								return fmt.Sprintf("%d", n)
							}
							return ""
						}).Style(typeCaption, s.TextColor(colorFaint), tabular, flex, oneLine)
						press("添加文件", func() {
							d.problem.Set("")
							d.addOpen.Set(!d.addOpen.Peek())
						}, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp4), s.NoShrink(true)).Disabled(a.locked).Children(func() {
							icon(icoPlus, 14, colorSoft)
							ui.Text("添加").Style(tx(12, 18, s.Medium, colorSoft), s.NoWrap(true))
						})
					})

					ui.Show(d.addOpen, func() {
						submitAdd := func() { w.submitAddContextFile(project) }
						vbox(s.Width(s.Fill), s.Padding(sp10, sp12), s.Gap(sp8), s.Radius(rad8), s.Background(colorWash)).Children(func() {
							ui.TextInput(d.addPath).Placeholder("相对路径，如 docs/spec.md").ReadOnly(a.locked).OnSubmit(submitAdd).Label("文件路径").Style(
								s.Of(typeUI, s.Background(colorSheet), s.Radius(rad8), s.BorderWidth(hair), s.BorderColor(colorRule), s.PlaceholderColor(colorFaint)),
								s.Width(s.Fill), s.Height(btnH), s.Padding(0, sp10),
							)
							hbox(s.Width(s.Fill), s.Gap(sp8), s.Wrap(true)).Children(func() {
								ui.Checkbox(d.addPinned, "同时置顶").Style(typeCaption)
								ui.Spacer()
								sideBtn("取消添加", func() {
									d.addOpen.Set(false)
									d.addPath.Set("")
									d.addPinned.Set(false)
									d.problem.Set("")
								}).Disabled(a.locked).Style(s.Height(iconBtnSize), s.Padding(0, sp8))
								fillBtn(always("确认添加"), submitAdd).Disabled(func() bool {
									return a.locked() || strings.TrimSpace(d.addPath.Get()) == ""
								}).Style(s.Height(iconBtnSize), s.Padding(0, sp12))
							})
						})
					})

					ui.Show(func() bool { return len(otherFiles.Get()) == 0 }, func() {
						vbox(s.Width(s.Fill), s.Padding(sp10, sp12), s.Radius(rad8), s.Background(colorWash)).Children(func() {
							ui.Text(func() string {
								if len(pinnedFiles.Get()) > 0 {
									return "其余项目文件为空，点「添加」可继续引用路径。"
								}
								return "还没有引用文件。点「添加」输入项目内文件路径。"
							}).Style(typeCaption)
						})
					})

					ui.For(otherFiles, func(f projects.ContextFile) string { return "file:" + f.Path }, func(f projects.ContextFile) {
						w.contextFileRow(project, f)
					})

					ui.Text("仅保存相对路径引用，移除不会删除磁盘文件。").Style(typeMicro, s.Padding(sp2, 0, 0, 0))
				})
			})
		})
	})
}

func (w *window) contextNoteRow(project string, n projects.Note) {
	a := w.app
	isEdit := n.Old != ""
	kindText := "追加"
	kindStyle := s.Of(s.Background(colorSheet), s.BorderWidth(hair), s.BorderColor(colorLine), s.TextColor(colorSoft))
	if isEdit {
		kindText = "更正"
		kindStyle = s.Of(s.Background(colorPick), s.TextColor(colorMain))
	}
	source := func() string {
		p, _ := find(a.state.Get(), project)
		return noteSource(p, n)
	}
	when := func() string {
		a.minute.Get()
		return ago(a.now(), n.At)
	}

	vbox(s.Width(s.Fill), s.Padding(sp8, sp10), s.Gap(sp4), s.Radius(rad8), s.Background(colorWash)).Children(func() {
		hbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
			hbox(s.Height(18), s.Padding(0, sp6), s.Radius(radFull), s.NoShrink(true), kindStyle).Children(func() {
				ui.Text(kindText).Style(tx(11, 16, s.Medium, colorSoft), s.Dynamic(func() s.Attr {
					if isEdit {
						return s.TextColor(colorMain)
					}
					return s.TextColor(colorSoft)
				}))
			})
			ui.Text(source).Style(typeCaption, s.TextColor(colorInk), flex, oneLine).TooltipTruncated()
			ui.Show(func() bool { return when() != "" }, func() {
				ui.Text(when).Style(typeMicro, tabular, s.NoShrink(true), s.NoWrap(true))
			})
			press("撤回 "+n.ID, func() { w.forgetContextNote(project, n.ID) },
				hoverWash, s.Height(24), s.Padding(0, sp8), s.NoShrink(true),
			).Tooltip("撤回这条记忆记录").Disabled(a.locked).Children(func() {
				ui.Text("撤回").Style(tx(12, 18, s.Medium, colorSoft), s.NoWrap(true))
			})
		})
		if isEdit {
			ui.Text("原："+singleLinePreview(n.Old)).Style(typeMicro, s.TextColor(colorFaint), oneLine).Tooltip(n.Old)
			ui.Text("改："+singleLinePreview(n.Text)).Style(typeCaption, s.TextColor(colorBody), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0)).Tooltip(n.Text)
		} else {
			ui.Text(singleLinePreview(n.Text)).Style(typeCaption, s.TextColor(colorBody), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0)).Tooltip(n.Text)
		}
	})
}

func noteSource(p projects.Project, n projects.Note) string {
	if n.Thread == "" {
		return "主对话"
	}
	for _, f := range p.Features {
		for _, t := range f.Threads {
			if t.ID == n.Thread {
				switch {
				case f.Title != "" && t.N > 0:
					return fmt.Sprintf("任务「%s」· #%d", f.Title, t.N)
				case f.Title != "":
					return fmt.Sprintf("任务「%s」", f.Title)
				case t.N > 0:
					return fmt.Sprintf("线程 #%d", t.N)
				}
			}
		}
	}
	if p.PrimaryID == n.Thread ||
		slices.ContainsFunc(p.Leads, func(l projects.Lead) bool { return l.Thread == n.Thread }) ||
		slices.ContainsFunc(p.ProjectThreads, func(t projects.Thread) bool { return t.ID == n.Thread }) {
		return "主对话"
	}
	return "线程 " + n.Thread
}

func singleLinePreview(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func (w *window) contextFileRow(project string, f projects.ContextFile) {
	a := w.app
	hasDir := strings.Contains(f.Path, "/")
	base := path.Base(f.Path)
	iconColor := colorSoft
	if f.Pinned {
		iconColor = colorMain
	}
	pinLabel := "置顶 " + f.Path
	pinTip := "置顶（所有线程优先读取）"
	pinIconColor := colorFaint
	if f.Pinned {
		pinLabel = "取消置顶 " + f.Path
		pinTip = "取消置顶"
		pinIconColor = colorMain
	}

	hbox(s.MinHeight(36), s.Padding(sp4, sp4, sp4, sp8), s.Margin(0, -sp4, 0, -sp8), s.Gap(sp8), s.Radius(rad8), hoverWash).Children(func() {
		icon(contextFileIcon(f.Path), iconSize, iconColor)
		vbox(flex, s.Gap(1)).Tooltip(f.Path).Children(func() {
			if hasDir {
				ui.Text(base).Style(typeUIStrong, oneLine)
				ui.Text(f.Path).Style(typeMonoSmall, s.TextColor(colorFaint), oneLine)
			} else {
				ui.Text(f.Path).Style(typeUIStrong, oneLine)
			}
		})
		hbox(s.Gap(sp2), s.NoShrink(true)).Children(func() {
			press(pinLabel, func() {
				label := "置顶文件"
				if f.Pinned {
					label = "取消置顶"
				}
				w.contextFileOp(project, label, rpc.Request{
					Op: "pinFile", Project: project, Path: f.Path, Pinned: !f.Pinned,
				}, nil)
			}, hoverWash, s.Width(iconBtnSize), s.Height(iconBtnSize), s.Justify(s.Center), s.NoShrink(true)).
				Tooltip(pinTip).Disabled(a.locked).Children(func() {
				icon(icoPin, 14, pinIconColor)
			})
			press("移除 "+f.Path, func() {
				w.contextFileOp(project, "移除文件引用", rpc.Request{
					Op: "removeFile", Project: project, Path: f.Path,
				}, nil)
			}, hoverWash, s.Width(iconBtnSize), s.Height(iconBtnSize), s.Justify(s.Center), s.NoShrink(true)).
				Tooltip("移除引用（不删除磁盘文件）").Disabled(a.locked).Children(func() {
				icon(icoClose, 14, colorFaint)
			})
		})
	})
}

func contextFileIcon(filePath string) *ui.SVG {
	if strings.HasSuffix(filePath, "/") {
		return icoFolder
	}
	switch strings.ToLower(path.Ext(filePath)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return icoImage
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".c", ".cpp", ".h", ".css", ".html", ".json", ".yaml", ".yml", ".toml", ".sh", ".sql":
		return icoCode
	default:
		return icoFileText
	}
}

func (w *window) saveContext(project string, overwrite bool) {
	a := w.app
	if a.busy.Peek() != "" {
		return
	}
	d := w.contextDraft(project)
	rev := d.baseRev.Peek()
	if overwrite {
		rev = d.serverRev.Peek()
	}
	ins, mem := d.instructions.Peek(), d.memory.Peek()
	d.problem.Set("")
	d.saved.Set(false)
	a.busy.Set("保存上下文…")
	a.call(rpc.Request{
		Op:           "updateContext",
		Project:      project,
		Rev:          rev,
		Instructions: ins,
		Memory:       mem,
	}, func(res rpc.Response, err error) {
		a.busy.Set("")
		if w.closed {
			return
		}
		if err == nil {
			d.baseInstructions.Set(ins)
			d.baseMemory.Set(mem)
			if res.State != nil {
				if p, ok := find(*res.State, project); ok {
					d.baseRev.Set(p.Rev)
					d.serverRev.Set(p.Rev)
				}
			}
			d.conflict.Set("")
			d.saved.Set(true)
			if res.State != nil {
				a.install(res)
			}
			return
		}
		if res.State != nil {
			a.install(res)
		}
		if res.Error == projects.ErrConflict.Error() && res.State != nil {
			if p, ok := find(*res.State, project); ok {
				d.serverRev.Set(p.Rev)
			}
			d.conflict.Set("指令或记忆刚在别处改过，你的草稿已保留。点「覆盖保存」会盖掉那边，或点「载入最新」放弃草稿。")
			return
		}
		d.problem.Set("保存上下文失败。" + explain(err))
	})
}

func (w *window) reloadContext(project string) {
	d := w.contextDraft(project)
	p, ok := find(w.app.state.Peek(), project)
	if !ok {
		return
	}
	d.instructions.Set(p.Instructions)
	d.memory.Set(p.Memory)
	d.baseInstructions.Set(p.Instructions)
	d.baseMemory.Set(p.Memory)
	d.baseRev.Set(p.Rev)
	d.serverRev.Set(p.Rev)
	d.conflict.Set("")
	d.problem.Set("")
	d.saved.Set(false)
}

func (w *window) submitAddContextFile(project string) {
	d := w.contextDraft(project)
	filePath := strings.TrimSpace(d.addPath.Peek())
	if filePath == "" {
		d.problem.Set("请输入有效的文件路径。")
		return
	}
	pinned := d.addPinned.Peek()
	w.contextFileOp(project, "添加文件", rpc.Request{
		Op:      "addFile",
		Project: project,
		Path:    filePath,
		Pinned:  pinned,
	}, func() {
		d.addPath.Set("")
		d.addPinned.Set(false)
		d.addOpen.Set(false)
	})
}

func (w *window) contextFileOp(project, label string, q rpc.Request, done func()) {
	a := w.app
	if a.busy.Peek() != "" {
		return
	}
	d := w.contextDraft(project)
	d.problem.Set("")
	a.busy.Set(label + "…")
	a.call(q, func(res rpc.Response, err error) {
		a.busy.Set("")
		if err == nil || res.State != nil {
			a.install(res)
		}
		if w.closed {
			return
		}
		if err != nil {
			d.problem.Set(label + "失败。" + explain(err))
			return
		}
		if done != nil {
			done()
		}
	})
}
func (w *window) forgetContextNote(project, noteID string) {
	a := w.app
	if a.busy.Peek() != "" || noteID == "" {
		return
	}
	d := w.contextDraft(project)
	wasDirty := d.dirtyPeek()
	d.problem.Set("")
	a.busy.Set("撤回记忆…")
	a.call(rpc.Request{
		Op:      "forget",
		Project: project,
		Item:    noteID,
	}, func(res rpc.Response, err error) {
		a.busy.Set("")
		if err == nil || res.State != nil {
			a.install(res)
		}
		if w.closed {
			return
		}
		if err != nil {
			d.problem.Set("撤回记忆失败。" + explain(err))
			return
		}
		if wasDirty && d.dirtyPeek() {
			d.conflict.Set("已撤回该条记忆记录，你的未保存草稿已保留。点「覆盖保存」会用草稿覆盖，或点「载入最新」查看撤回后的记忆。")
		}
	})
}

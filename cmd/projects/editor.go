package main

import (
	"fmt"
	"path"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) editor() {
	a := w.app
	d, p, page, task := w.form, w.peek(), w.page.Peek(), w.editing
	field := func(title, hint string, value *ui.Signal[string], height float32) {
		look := s.Of(typeUI, s.Background(colorSheet), s.Radius(rad8), s.BorderWidth(hair), s.BorderColor(colorRule), s.PlaceholderColor(colorFaint))
		vbox(s.Gap(sp6)).Children(func() {
			ui.Text(title).Style(typeUIStrong)
			if height > 0 {
				ui.TextArea(value).Placeholder(hint).ReadOnly(a.locked).Label(title).Style(look, s.Height(height), s.Padding(sp10, sp12))
			} else {
				ui.TextInput(value).Placeholder(hint).ReadOnly(a.locked).Label(title).Style(look, s.Height(fieldH), s.Padding(0, sp12))
			}
		})
	}
	// Leaving the form after a save never loses what was typed meanwhile,
	// because the fields are locked while it runs.
	home := func() {
		w.original = w.form.values()
		w.page.Set(mainChat)
	}
	if w.kind == winMain {
		titleBar(sp24, sp16, w.chatAtEdge, w.sidebarButton)
		w.banners()
	} else {
		w.paneBar(sp16, func() {})
	}
	var submit string
	var save func()
	ui.ScrollView().Style(flex, s.Align(s.Center), s.Padding(sp12, sp36, sp24, sp36)).Children(func() {
		vbox(s.Width(s.Fill), s.MaxWidth(formMaxW), s.Gap(sp20)).Children(func() {
			switch page {
			case createProject:
				ui.Text("添加 dev 项目").Style(typeTitle)
				ui.Text("选择 dev 上的已有目录。任务和对话保存在 dev，归档不会删除项目文件。").Style(typeUI, s.TextColor(colorSoft))
				w.picker(d)
				field("项目目录", "粘贴 dev 目录的绝对路径", d.notes, 0)
				field("项目名称", "留空使用目录名", d.name, 0)
				submit = "添加项目"
				save = func() {
					root, name := strings.TrimSpace(d.notes.Peek()), strings.TrimSpace(d.name.Peek())
					if !path.IsAbs(root) {
						w.problem.Set("请选择目录或粘贴完整的绝对路径。")
						return
					}
					if name == "" {
						name = path.Base(path.Clean(root))
					}
					w.write("添加项目", rpc.Request{Op: "create", Name: name, Root: root}, func(res rpc.Response) {
						home()
						w.selected.Set(res.ID)
						w.pane.Set(pane{})
					})
				}
			case settings:
				if p.Home {
					ui.Text("助手设置").Style(typeTitle)
					field("指令", "约定工作方式、代码规范或验收步骤", d.notes, fieldAreaH)
					field("记忆", "记录决策与需要保留的上下文", d.memory, fieldAreaH)
					ui.Text("指令和记忆会附在每次新会话的第一条消息里。助手也能往记忆里加，加过的会在对话里显示，可以撤回。").Style(typeUI, s.TextColor(colorSoft))
					w.digestSection(p.ID)
					submit = "保存设置"
					save = func() {
						q := rpc.Request{Op: "update", Project: p.ID, Name: p.Name, Instructions: d.notes.Peek(), Memory: d.memory.Peek()}
						w.save("保存设置", q, func(st projects.State) int64 { now, _ := find(st, p.ID); return now.Rev }, func(rpc.Response) { home() })
					}
					break
				}
				ui.Text("项目设置").Style(typeTitle)
				ui.Text(p.Root).Selectable().Style(typeCaption)
				field("项目名称", "输入项目名称", d.name, 0)
				field("项目指令", "约定工作方式、代码规范或验收步骤", d.notes, fieldAreaH)
				field("项目记忆", "记录决策与需要保留的上下文", d.memory, fieldAreaH)
				ui.Text("指令和记忆会附在每条会话的第一条消息里。主对话也能往记忆里加，加过的会在对话里显示，可以撤回。").Style(typeUI, s.TextColor(colorSoft))
				w.digestSection(p.ID)
				field("派工规则", "留空用默认的分法", d.dispatch, fieldAreaH)
				submit = "保存设置"
				save = func() {
					q := rpc.Request{Op: "update", Project: p.ID, Name: d.name.Peek(), Instructions: d.notes.Peek(), Memory: d.memory.Peek(), Dispatch: d.dispatch.Peek()}
					w.save("保存设置", q, func(st projects.State) int64 { now, _ := find(st, p.ID); return now.Rev }, func(rpc.Response) { home() })
				}
			case editTask:
				submit = "创建任务"
				if task != "" {
					submit = "保存任务"
				}
				ui.Text(submit + " · " + p.Name).Style(typeTitle)
				field("任务标题", "简要描述目标", d.name, 0)
				field("任务说明", "写下范围、限制和验收条件", d.notes, fieldNotesH)
				save = func() {
					q := rpc.Request{Op: "addFeature", Project: p.ID, Title: d.name.Peek(), Notes: d.notes.Peek()}
					if task == "" {
						w.write(submit, q, func(res rpc.Response) { home(); w.openTask(res.ID) })
						return
					}
					q.Op, q.Feature = "updateFeature", task
					w.save(submit, q, func(st projects.State) int64 {
						now, _ := find(st, p.ID)
						f, _ := taskOf(now, task)
						return f.Rev
					}, func(rpc.Response) { home() })
				}
			}
		})
	})
	hline()
	hbox(s.Width(s.Fill), s.Justify(s.Center), s.Padding(sp12, sp36), s.NoShrink(true)).Children(func() {
		hbox(s.Width(s.Fill), s.MaxWidth(formMaxW), s.Gap(sp6)).Children(func() {
			if page == settings && !p.Home {
				sideBtn("归档项目", func() {
					if w.leave() {
						w.write("归档项目", rpc.Request{Op: "archive", Project: p.ID, Archived: true}, nil)
					}
				}).Disabled(a.locked).Style(s.Margin(0, 0, 0, -sp12))
			}
			ui.Spacer()
			if p.ID != "" {
				sideBtn("取消", func() { w.problem.Set(""); home() }).Disabled(a.locked)
			}
			fillBtn(always(submit), save).Disabled(func() bool {
				return a.locked() || page != createProject && !p.Home && strings.TrimSpace(d.name.Get()) == ""
			})
		})
	})
}

func (w *window) digestSection(projectID string) {
	a := w.app
	diffOpen := w.isOpened("tidyDiff:" + projectID)
	autoOn := ui.NewSignal(!w.peek().TidyOff)
	ui.Watch(func() bool { return !w.project().TidyOff }, func(on, _ bool) {
		if autoOn.Peek() != on {
			autoOn.Set(on)
		}
	})
	ui.Watch(autoOn.Get, func(on, prev bool) {
		if on == prev || on == !w.peek().TidyOff {
			return
		}
		w.write("自动整理", rpc.Request{Op: "autoTidy", Project: projectID, TidyOff: !on}, nil)
	})
	digestLines := func() []string {
		var lines []string
		for _, ln := range strings.Split(w.project().Digest, "\n") {
			if ln = strings.TrimSpace(ln); ln != "" {
				lines = append(lines, ln)
			}
		}
		return lines
	}
	vbox(s.Gap(sp10)).Children(func() {
		ui.Text("整理出的记忆").Style(typeUIStrong)
		ui.Text("后台模型归纳的，会附在新会话里；你手写的它不改。").Style(typeUI, s.TextColor(colorSoft))
		hbox(s.Gap(sp12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Switch(autoOn, "自动整理").Disabled(a.locked)
			ui.Spacer()
			button(func() string {
				if w.project().Tidying {
					return "正在整理…"
				}
				return "现在整理"
			}, func() {
				w.write("整理记忆", rpc.Request{Op: "tidy", Project: projectID}, nil)
			}, colorInk, s.Background(colorSheet), s.BorderWidth(hair), s.BorderColor(colorRule), hoverWash).
				Disabled(func() bool { return a.locked() || w.project().Tidying })
		})
		ui.Show(func() bool { return w.project().TidyTrouble != "" }, func() {
			hbox(s.Padding(sp8, sp12), s.Gap(sp8), s.Radius(rad8), s.Background(colorBadTint)).Children(func() {
				mark("error", markSize, 0)
				ui.Text(func() string { return w.project().TidyTrouble }).Selectable().Style(typeUI, flex)
			})
		})
		ui.Show(func() bool { return len(digestLines()) == 0 }, func() {
			ui.Text("还没有整理出的记忆。").Style(typeCaption)
		})
		ui.Show(func() bool { return len(digestLines()) > 0 }, func() {
			vbox(s.Radius(rad12), s.Background(colorWash), s.Padding(sp6, sp12), s.Gap(sp2)).Children(func() {
				ui.For(digestLines, func(ln string) string { return ln }, func(ln string) {
					hbox(s.Gap(sp8), s.MinHeight(btnH), s.Align(s.Center)).Children(func() {
						ui.Text(ln).Selectable().Style(typeUI, flex)
						textBtn("删掉", func() {
							w.write("删掉记忆", rpc.Request{Op: "dropDigest", Project: projectID, Text: ln}, nil)
						}).Label("删掉：" + ln).Disabled(a.locked)
					})
				})
			})
		})
		ui.Show(func() bool { return len(w.project().Tidies) > 0 }, func() {
			vbox(s.Gap(sp6)).Children(func() {
				ui.Text(func() string {
					a.minute.Get()
					tidies := w.project().Tidies
					if len(tidies) == 0 {
						return ""
					}
					last := tidies[len(tidies)-1]
					return fmt.Sprintf("%s · 加 %d 行，去 %d 行 · %d/%d tokens · $%.4f",
						ago(a.now(), last.At), len(last.Added), len(last.Removed), last.InputTokens, last.OutputTokens, last.CostUSD)
				}).Style(typeCaption, tabular)
				hbox(s.Gap(sp6), s.Align(s.Center)).Children(func() {
					press("看改动", func() { diffOpen.Set(!diffOpen.Peek()) }, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.Gap(sp4)).Children(func() {
						ui.Text("看改动").Style(tx(12, 18, s.Medium, colorSoft), s.NoWrap(true))
						turn(diffOpen.Get, 13)
					})
					ui.DynamicOn(func() string {
						tidies := w.project().Tidies
						if len(tidies) == 0 {
							return ""
						}
						last := tidies[len(tidies)-1]
						if last.Undone {
							return "undone"
						}
						return last.ID
					}, func(st string) {
						switch st {
						case "":
						case "undone":
							ui.Text("已撤回").Style(typeCaption, s.Padding(0, sp8))
						default:
							textBtn("撤回这次整理", func() {
								w.write("撤回整理", rpc.Request{Op: "undoTidy", Project: projectID, Item: st}, nil)
							}).Disabled(a.locked)
						}
					})
				})
				ui.Show(diffOpen, func() {
					ui.DynamicOn(func() string {
						tidies := w.project().Tidies
						if len(tidies) == 0 {
							return ""
						}
						last := tidies[len(tidies)-1]
						return last.ID
					}, func(id string) {
						if id == "" {
							return
						}
						tidies := w.peek().Tidies
						last := tidies[len(tidies)-1]
						vbox(s.Padding(sp10, sp12), s.Radius(rad8), s.Background(colorWash), s.Gap(sp4)).Children(func() {
							for _, ln := range last.Added {
								hbox(s.Gap(sp8), s.Background(colorAdd), s.Padding(sp2, sp6), s.Radius(rad8)).Children(func() {
									ui.Text("+").Style(typeMonoSmall, s.TextColor(colorOnAdd), s.NoShrink(true))
									ui.Text(ln).Selectable().Style(typeUI, flex)
								})
							}
							for _, ln := range last.Removed {
								hbox(s.Gap(sp8), s.Background(colorDel), s.Padding(sp2, sp6), s.Radius(rad8)).Children(func() {
									ui.Text("−").Style(typeMonoSmall, s.TextColor(colorBad), s.NoShrink(true))
									ui.Text(ln).Selectable().Style(typeUI, flex)
								})
							}
							if len(last.Absorbed) > 0 {
								ui.Text("从项目记忆并进来的行").Style(typeCaption)
								for _, n := range last.Absorbed {
									hbox(s.Gap(sp8), s.Background(colorAdd), s.Padding(sp2, sp6), s.Radius(rad8)).Children(func() {
										ui.Text("→").Style(typeMonoSmall, s.TextColor(colorOnAdd), s.NoShrink(true))
										ui.Text(n.Text).Selectable().Style(typeUI, flex)
									})
								}
							}
							if len(last.Added) == 0 && len(last.Removed) == 0 && len(last.Absorbed) == 0 {
								ui.Text("没有增删条目。").Style(typeCaption)
							}
						})
					})
				})
			})
		})
	})
}

func (w *window) picker(d form) {
	a := w.app
	current := ui.NewSignal[*rpc.Response](nil)
	loading := ui.NewSignal(false)
	locked := func() bool { return loading.Get() || a.locked() }
	alive := true
	ui.OnCleanup(func() { alive = false })
	browse := func(root string) {
		loading.Set(true)
		w.problem.Set("")
		a.call(rpc.Request{Op: "dirs", Root: root}, func(res rpc.Response, err error) {
			loading.Set(false)
			if !alive {
				return
			}
			if err != nil {
				w.problem.Set("读取 dev 目录失败。" + explain(err))
				return
			}
			current.Set(&res)
		})
	}
	lineBtn("选择目录…", func() { browse("") }).Disabled(locked).Style(s.AlignSelf(s.Start))
	ui.Show(loading.Get, func() { ui.Text("正在读取 dev 目录…").Style(typeCaption) })
	ui.DynamicOn(current.Get, func(list *rpc.Response) {
		if list == nil {
			return
		}
		ui.Text(list.Root).Selectable().Style(typeUIStrong)
		ui.Row().Style(s.Gap(sp8), s.Wrap(true)).Children(func() {
			lineBtn("上级目录", func() { browse(path.Dir(list.Root)) }).Disabled(locked)
			lineBtn("使用此目录", func() { d.notes.Set(list.Root); current.Set(nil) }).Disabled(locked)
			sideBtn("收起目录", func() { current.Set(nil) }).Disabled(locked)
		})
		ui.ScrollView().Style(s.MaxHeight(dirScrollMaxH), s.Radius(rad12), s.Background(colorWash), s.Padding(sp6)).Children(func() {
			for _, dir := range list.Dirs {
				press(path.Base(dir), func() { browse(dir) }, hoverWash, s.Width(s.Fill), s.Height(iconBtnSize), s.Padding(0, sp10), s.NoShrink(true)).Disabled(locked).Children(func() {
					ui.Text(path.Base(dir)).Style(typeUI, oneLine)
				})
			}
		})
	})
}

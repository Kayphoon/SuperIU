package main

import (
	"path"
	"strings"
	"time"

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
	ui.ScrollView().Style(flex, s.Align(s.Center), s.Padding(sp12, sp36, sp36, sp36)).Children(func() {
		vbox(s.Width(s.Fill), s.MaxWidth(formMaxW), s.Gap(sp20)).Children(func() {
			var submit string
			var save func()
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
					w.tidyChanges(p)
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
				w.tidyChanges(p)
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
			hbox(s.Gap(sp6), s.Padding(sp4, 0, 0, 0)).Children(func() {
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

func (w *window) tidyChanges(p projects.Project) {
	if len(p.Tidies) == 0 {
		return
	}
	open := ui.NewSignal(false)
	hbox(s.Align(s.Center)).Children(func() {
		textBtn("看改动", func() { open.Set(!open.Peek()) })
	})
	ui.Show(open, func() {
		vbox(s.Padding(sp12), s.Gap(sp10), s.Radius(rad8), s.Background(colorSheet), s.BorderWidth(hair), s.BorderColor(colorRule)).Children(func() {
			for i := len(p.Tidies) - 1; i >= 0; i-- {
				tidy := p.Tidies[i]
				if i < len(p.Tidies)-1 {
					hline()
				}
				head := time.UnixMilli(tidy.At).Format("01-02 15:04")
				if tidy.Model != "" {
					head += " · " + tidy.Model
				}
				if tidy.Undone {
					head += "（已撤回）"
				}
				ui.Text(head).Style(typeCaption)
				if len(tidy.Added) > 0 {
					ui.Text("新增").Style(typeCaption)
					for _, line := range tidy.Added {
						ui.Text("+ " + line).Selectable().Style(typeUI)
					}
				}
				if len(tidy.Removed) > 0 {
					ui.Text("移除").Style(typeCaption)
					for _, line := range tidy.Removed {
						ui.Text("- "+line).Selectable().Style(typeUI, s.TextColor(colorSoft))
					}
				}
				if len(tidy.Absorbed) > 0 {
					ui.Text("从项目记忆并进来的行").Style(typeCaption)
					for _, n := range tidy.Absorbed {
						ui.Text(n.Text).Selectable().Style(typeUI)
					}
				}
				if len(tidy.Added) == 0 && len(tidy.Removed) == 0 && len(tidy.Absorbed) == 0 {
					ui.Text("无条目变动").Style(typeCaption)
				}
			}
		})
	})
}

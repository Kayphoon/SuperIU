package main

import (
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
		ui.Column().Style(s.Gap(sp8)).Children(func() {
			ui.Text(title).Style(typeUIStrong)
			if height > 0 {
				ui.TextArea(value).Placeholder(hint).ReadOnly(a.locked).Label(title).Style(
					s.Height(height), s.Background(colorRaised), s.Radius(rad12),
					s.BorderWidth(1), s.BorderColor(colorBorder),
				)
			} else {
				ui.TextInput(value).Placeholder(hint).ReadOnly(a.locked).Label(title).Style(
					s.Height(composerMinH), s.Background(colorRaised), s.Radius(rad8),
					s.BorderWidth(1), s.BorderColor(colorBorder),
				)
			}
		})
	}
	// Leaving the form after a save never loses what was typed meanwhile,
	// because the fields are locked while it runs.
	home := func() {
		w.original = w.form.values()
		w.page.Set(mainChat)
	}
	ui.ScrollView().Style(flex, s.Align(s.Center), s.Padding(sp32)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(formMaxW), s.Gap(sp16)).Children(func() {
			var submit string
			var save func()
			switch page {
			case createProject:
				ui.Text("添加 dev 项目").Style(typeHeading)
				ui.Text("选择 dev 上的已有目录。任务和对话保存在 dev，归档不会删除项目文件。").Style(typeCaption)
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
				ui.Text("项目设置").Style(typeHeading)
				ui.Text(p.Root).Selectable().Style(typeCaption)
				field("项目名称", "输入项目名称", d.name, 0)
				field("项目指令", "约定工作方式、代码规范或验收步骤", d.notes, fieldAreaH)
				field("项目记忆", "记录决策与需要保留的上下文", d.memory, fieldAreaH)
				ui.Text("指令和记忆会附在每条会话的第一条消息里。主对话也能往记忆里加，加过的会在对话里显示，可以撤回。").Style(typeCaption)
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
				ui.Text(submit + " · " + p.Name).Style(typeHeading)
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
			ui.Row().Style(s.Gap(sp8), s.Padding(sp8, 0, 0, 0)).Children(func() {
				if page == settings {
					ui.Button("归档项目").Disabled(a.locked).OnClick(func() {
						if w.leave() {
							w.write("归档项目", rpc.Request{Op: "archive", Project: p.ID, Archived: true}, nil)
						}
					})
				}
				ui.Spacer()
				if p.ID != "" {
					ui.Button("取消").Disabled(a.locked).OnClick(func() { w.problem.Set(""); home() })
				}
				ui.PrimaryButton(submit).Disabled(func() bool {
					return a.locked() || page != createProject && strings.TrimSpace(d.name.Get()) == ""
				}).OnClick(save)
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
	ui.Button("选择目录…").Disabled(locked).OnClick(func() { browse("") }).Style(s.Height(composerMinH))
	ui.Show(loading.Get, func() { ui.Text("正在读取 dev 目录…").Style(typeCaption) })
	ui.DynamicOn(current.Get, func(list *rpc.Response) {
		if list == nil {
			return
		}
		ui.Text(list.Root).Selectable().Style(typeUIStrong)
		ui.Row().Style(s.Gap(sp8), s.Wrap(true)).Children(func() {
			ui.Button("上级目录").Disabled(locked).OnClick(func() { browse(path.Dir(list.Root)) })
			ui.Button("使用此目录").Disabled(locked).OnClick(func() { d.notes.Set(list.Root); current.Set(nil) })
			ui.Button("收起目录").Disabled(locked).OnClick(func() { current.Set(nil) })
		})
		ui.ScrollView().Style(s.MaxHeight(dirScrollMaxH), s.Gap(sp4)).Children(func() {
			for _, dir := range list.Dirs {
				ui.Button(path.Base(dir)).Disabled(locked).OnClick(func() { browse(dir) })
			}
		})
	})
}

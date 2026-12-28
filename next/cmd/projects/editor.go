package main

import (
	"path"
	"strings"

	"github.com/Kayphoon/SuperIU/next/internal/projects"
	"github.com/Kayphoon/SuperIU/next/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *workspace) editor(p projects.Project, f projects.Feature) {
	d := w.form
	field := func(title, hint string, value *ui.Signal[string], multiline bool) {
		ui.Text(title).Style(label)
		if multiline {
			ui.TextArea(value).Placeholder(hint).ReadOnly(w.locked).Label(title).Style(s.Height(132))
		} else {
			ui.TextInput(value).Placeholder(hint).ReadOnly(w.locked).Label(title).Style(s.Height(38))
		}
	}
	ui.ScrollView().Style(flex, s.Align(s.Center), s.Padding(32)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(660), s.Gap(16)).Children(func() {
			var submit string
			var save func()
			switch w.route.page {
			case createProject:
				ui.Text("添加 dev 项目").Style(heading)
				ui.Text("选择 dev 上的已有目录。需求和线程保存在 dev，归档不会删除项目文件。").Style(muted)
				w.picker(d)
				field("项目目录", "粘贴 dev 目录的绝对路径", d.notes, false)
				field("项目名称", "留空使用目录名", d.name, false)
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
					w.change("添加项目", rpc.Request{Op: "create", Name: name, Root: root}, route{})
				}
			case settings:
				ui.Text("项目设置").Style(heading)
				ui.Text(p.Root).Selectable().Style(muted)
				field("项目名称", "输入项目名称", d.name, false)
				field("项目指令", "约定工作方式、代码规范或验收步骤", d.notes, true)
				field("项目记忆", "记录决策与需要保留的上下文", d.memory, true)
				ui.Text("指令和记忆保存在 dev，不会自动发送给执行器。").Style(muted)
				submit = "保存设置"
				save = func() {
					name, notes, memory := d.name.Peek(), d.notes.Peek(), d.memory.Peek()
					w.change("保存设置", rpc.Request{Op: "update", Project: p.ID, Name: name, Instructions: notes, Memory: memory}, route{})
				}
			case editFeature:
				submit = "创建需求"
				if f.ID != "" {
					submit = "保存需求"
				}
				ui.Text(submit + "  ·  " + p.Name).Style(heading)
				field("需求标题", "简要描述目标", d.name, false)
				field("需求描述", "写下范围、限制和验收条件", d.notes, true)
				save = func() {
					title, notes := d.name.Peek(), d.notes.Peek()
					q := rpc.Request{Op: "addFeature", Project: p.ID, Title: title, Notes: notes}
					if f.ID != "" {
						q.Op, q.Feature, q.Status = "updateFeature", f.ID, f.Status
					}
					w.change(submit, q, route{page: details, feature: f.ID})
				}
			}
			ui.Row().Style(s.Gap(10)).Children(func() {
				if w.route.page == settings {
					ui.Button("归档项目").Disabled(w.locked).OnClick(func() {
						if w.canLeave() {
							w.change("归档项目", rpc.Request{Op: "archive", Project: p.ID, Archived: true}, route{})
						}
					})
				}
				ui.Spacer()
				ui.Button("取消").Disabled(w.locked).OnClick(func() {
					if w.route.page == editFeature {
						w.display(route{page: board, feature: f.ID})
					} else {
						w.display(route{})
					}
				})
				ui.PrimaryButton(submit).Disabled(func() bool {
					return w.locked() || (w.route.page != createProject && strings.TrimSpace(d.name.Get()) == "")
				}).OnClick(save)
			})
		})
	})
}

func (w *workspace) picker(d form) {
	current := ui.NewSignal[*rpc.Response](nil)
	loading := ui.NewSignal(false)
	locked := func() bool { return loading.Get() || w.locked() }
	alive := true
	ui.OnCleanup(func() { alive = false })
	browse := func(root string) {
		loading.Set(true)
		w.problem.Set("")
		w.call(rpc.Request{Op: "dirs", Root: root}, func(res rpc.Response, err error) {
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
	ui.Button("选择目录…").Disabled(locked).OnClick(func() { browse("") }).Style(s.Height(46))
	ui.Show(loading.Get, func() { ui.Text("正在读取 dev 目录…").Style(muted) })
	ui.DynamicOn(current.Get, func(list *rpc.Response) {
		if list == nil {
			return
		}
		ui.Text(list.Root).Selectable().Style(label)
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button("上级目录").Disabled(locked).OnClick(func() { browse(path.Dir(list.Root)) })
			ui.Button("使用此目录").Disabled(locked).OnClick(func() { d.notes.Set(list.Root); current.Set(nil) })
			ui.Button("收起目录").Disabled(locked).OnClick(func() { current.Set(nil) })
		})
		ui.ScrollView().Style(s.MaxHeight(180), s.Gap(4)).Children(func() {
			for _, dir := range list.Dirs {
				ui.Button(path.Base(dir)).Disabled(locked).OnClick(func() { browse(dir) })
			}
		})
	})
}

package main

import (
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	narrowAt    = 1060
	answeredFor = 15 * time.Second
)

var (
	flex    = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	small   = s.Of(s.FontSize(13), s.LineHeight(1.5))
	muted   = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	mono    = s.Of(s.FontSize(12), s.Font("Menlo, monospace"), s.LineHeight(1.45))
	heading = s.Of(s.FontSize(19), s.FontWeight(s.Bold))
	label   = s.Of(s.FontSize(14), s.FontWeight(s.Bold))
	quiet   = s.Of(s.BorderWidth(0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))
	side    = s.LightDark(s.Hex("#eee9df"), s.Hex("#1e1c19"))
	picked  = s.LightDark(s.Hex("#ead9c5"), s.Hex("#523c2c"))
	stages  = []struct{ key, title string }{{"todo", "待开始"}, {"doing", "进行中"}, {"review", "待验收"}, {"done", "已完成"}}
	agents  = []string{"claude", "codex", "agy", "pi"}
)

func nav(text string, selected bool, action func()) {
	b := ui.Button(text).OnClick(action)
	b.Style(s.Justify(s.Start), s.Padding(8, 10), s.BorderWidth(0), s.MinWidth(0), s.Background(s.Transparent))
	if selected {
		b.Style(s.Background(picked), s.FontWeight(s.Bold))
	}
}

func (w *workspace) narrow() bool { return w.ctx.Size().Get().Width < narrowAt }

func (w *workspace) layout() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		w.banners()
		width := ui.NewSignal[float32](380)
		ui.Row().Style(flex, s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Width(206), s.NoShrink(true), s.Padding(18, 12), s.Gap(12), s.Background(side)).Children(w.sidebar)
			ui.Show(w.ready, func() {
				// The middle and the right column are separate, so opening a
				// task never touches the conversation next to it.
				right := func() bool { return w.page.Get() == mainChat && w.selected.Get() != "" }
				ui.DynamicOn(func() bool { return w.narrow() || !right() }, func(one bool) {
					if one {
						ui.Column().Style(flex).Children(func() {
							ui.Show(func() bool { return right() && (w.tasksUp.Get() || w.pane.Get().task != "") }, w.tasks, w.middle)
						})
						return
					}
					ui.Split(width, w.middle, w.tasks).Second().Reset(380).Style(flex)
				})
			})
		})
	})
	ui.Shortcut(0, ui.KeyEscape, func() { w.back() })
}

func (w *workspace) banners() {
	bar := func(on func() bool, body func()) {
		ui.Show(on, func() {
			ui.Row().Style(s.Padding(8, 16), s.Gap(12), s.Align(s.Center), s.Background(side)).Children(body)
		})
	}
	bar(func() bool { return w.problem.Get() != "" }, func() {
		ui.Text(w.problem).Selectable().Style(flex, s.TextColor(s.Palette.Danger))
		ui.Button("关闭提示").OnClick(func() { w.problem.Set("") })
	})
	bar(w.outdated.Get, func() { ui.Text(outdated).Style(muted) })
	bar(w.offline.Get, func() {
		ui.Text(func() string {
			at := w.lastSeen.Get()
			if at.IsZero() {
				return "连不上 dev，正在重试。"
			}
			return "和 dev 断开了，正在重连。下面是 " + at.Format("15:04") + " 的内容。"
		}).Style(muted)
	})
	bar(w.locked, func() { ui.Text(w.busy).Style(muted) })
}

func (w *workspace) sidebar() {
	ui.Text(appName).Style(s.FontSize(16), s.FontWeight(s.Bold))
	ui.Show(w.ready, func() {
		ui.ScrollView().Style(flex, s.Gap(4)).Children(func() {
			type item struct {
				id, name           string
				archived, selected bool
				waits              bool
			}
			ui.For(func() []item {
				var out []item
				live := w.live.Get()
				for _, archived := range []bool{false, true} {
					for _, p := range w.state.Get().Projects {
						if p.Archived != archived {
							continue
						}
						i := item{id: p.ID, name: p.Name, archived: archived, selected: p.ID == w.selected.Get()}
						if !archived {
							i.waits = live[p.PrimaryID].State == "needs_you"
							for _, f := range p.Features {
								i.waits = i.waits || !f.Archived && urgent(f, live)
							}
						}
						out = append(out, i)
					}
				}
				return out
			}, func(i item) string { return i.id }, func(i item) {
				name := i.name
				if i.archived {
					name += "（已归档，点击恢复）"
				} else if i.waits {
					name += " ●"
				}
				nav(name, i.selected, func() {
					if i.archived {
						if w.leave() {
							w.write("恢复项目", rpc.Request{Op: "archive", Project: i.id}, func(rpc.Response) { w.selectProject(i.id) })
						}
						return
					}
					w.selectProject(i.id)
				})
			})
		})
		ui.Button("＋ 新增项目").Disabled(w.locked).OnClick(func() { w.show(createProject, "") })
		ui.Show(func() bool { return w.project().ID != "" }, func() {
			ui.Button("项目设置").Disabled(w.locked).OnClick(func() { w.show(settings, "") })
		})
	}, func() { ui.Text("dev · 连接中").Style(muted) })
}

func (w *workspace) middle() {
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
		ui.Column().Style(flex, s.Padding(16, 20), s.Gap(12)).Children(func() { w.mainView(k.project) })
	})
}

// tasks is the right column. The list keeps its place while a task is open.
func (w *workspace) tasks() {
	ui.DynamicOn(func() string { return w.selected.Get() }, func(project string) {
		ui.Column().Style(flex, s.Background(s.Palette.Surface), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(w.pane.Get, func(p pane) {
				ui.Column().Style(flex, s.Padding(14, 16), s.Gap(12), s.MinWidth(0)).Children(func() {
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

func (w *workspace) openTask(id string) {
	w.pane.Set(pane{task: id})
	if w.ctx.Size().Peek().Width < narrowAt {
		w.tasksUp.Set(true)
	}
}

// back goes up one level: an output or a conversation to its task, a task to
// the list, and in a narrow window the list to the main chat.
func (w *workspace) back() {
	p := w.pane.Peek()
	switch {
	case w.page.Peek() != mainChat:
	case p.output != "" || p.talking:
		w.pane.Set(pane{task: p.task})
	case p.task != "":
		if w.ctx.Size().Peek().Width < narrowAt {
			w.tasksUp.Set(true)
		}
		w.pane.Set(pane{})
	case w.tasksUp.Peek():
		w.tasksUp.Set(false)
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

package main

import (
	"errors"
	"log"
	"slices"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const appName = "SuperIU Projects"

func main() {
	mygo.App.SetName(appName)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: appName, Width: 1280, Height: 820, MinWidth: 740, MinHeight: 550,
			Content: ui.View(view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type client interface {
	Call(rpc.Request) (rpc.Response, error)
}

type page int

const (
	primary page = iota
	choosePrimary
	newPrimary
	board
	createProject
	settings
	editFeature
	details
	conversation
)

type route struct {
	page            page
	feature, thread string
}

type form struct {
	name, notes, memory *ui.Signal[string]
}

// All fields belong to the UI thread. Workers receive immutable targets and
// submit one completion through Post, including on failure.
type workspace struct {
	ctx               *ui.Context
	selected, version string
	ready, stale      bool
	connection        *ui.Signal[string]
	refreshing        *ui.Signal[bool]
	snapshotID        int
	original          [3]string
	state             projects.State
	route             route
	form              form
	generation        *ui.Signal[int]
	busy              *ui.Signal[string]
	problem           *ui.Signal[string]
	sessions          map[target]*session
	api               client
	live              *ui.Signal[map[string]rpc.Live]
	outdated          *ui.Signal[bool]
	watching, closed  bool
}

func view() { render(rpc.NewClient()) }

func render(api client) {
	c := ui.Current()
	light, dark := *ui.LightTheme(), *ui.DarkTheme()
	light.Background, light.Surface, light.Text = s.Hex("#f8f5ee"), s.Hex("#fffdf8"), s.Hex("#342f29")
	light.Border, light.TextMuted = s.Hex("#ded7ca"), s.Hex("#756b5e")
	light.Accent, light.AccentHover, light.AccentPressed = s.Hex("#93512e"), s.Hex("#804023"), s.Hex("#64331e")
	dark.Background, dark.Surface, dark.Text = s.Hex("#24221f"), s.Hex("#312e29"), s.Hex("#f7efe1")
	dark.Border, dark.TextMuted = s.Hex("#4a443c"), s.Hex("#c3b7a6")
	dark.Accent, dark.AccentHover, dark.AccentPressed = s.Hex("#efb288"), s.Hex("#ffc8a1"), s.Hex("#dc9a70")
	for _, t := range []*ui.Theme{&light, &dark} {
		t.Focus, t.AccentText, t.Radius = t.Accent, t.Background, 8
		t.SurfaceHover = t.Accent.Alpha(0.14)
		t.SurfacePressed = t.Accent.Alpha(0.22)
	}
	c.SetThemes(&light, &dark)
	w := &workspace{
		api: api, ctx: c, connection: ui.NewSignal("dev · 连接中"), refreshing: ui.NewSignal(false),
		busy: ui.NewSignal(""), problem: ui.NewSignal(""), generation: ui.NewSignal(0), sessions: make(map[target]*session),
		live: newLiveSignal(), outdated: ui.NewSignal(false),
	}
	ui.OnCleanup(func() { w.closed = true })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Show(func() bool { return w.problem.Get() != "" }, func() {
			ui.Row().Style(s.Padding(10, 18), s.Gap(12)).Children(func() {
				ui.ScrollView().Style(flex, s.MaxHeight(88)).Children(func() {
					ui.Text(w.problem).Selectable().Style(s.TextColor(s.Palette.Danger))
				})
				ui.Button("关闭提示").OnClick(func() { w.problem.Set("") })
			})
		})
		ui.Show(w.outdated, func() { ui.Text(outdated).Style(muted, s.Padding(8, 18)) })
		ui.Show(w.locked, func() { ui.Text(w.busy).Style(muted, s.Padding(8, 18)) })
		type layoutKey struct {
			version int
			narrow  bool
		}
		ui.DynamicOn(func() layoutKey {
			return layoutKey{w.generation.Get(), c.Size().Get().Width < 1060}
		}, func(k layoutKey) { w.layout(k.narrow) })
	})
	c.Post(w.open)
}

func (w *workspace) locked() bool { return w.busy.Get() != "" }

func (w *workspace) open() {
	if !w.canLeave() {
		return
	}
	if w.refreshing.Peek() {
		return
	}
	w.problem.Set("")
	w.refreshing.Set(true)
	id := w.snapshotID
	w.call(rpc.Request{Op: "snapshot"}, func(res rpc.Response, err error) {
		if id != w.snapshotID {
			return
		}
		w.refreshing.Set(false)
		if err != nil {
			w.problem.Set("刷新项目失败，请重试。" + explain(err))
			return
		}
		if !w.canLeave() {
			return
		}
		r, old := w.route, w.selected
		if !w.install(res) {
			return
		}
		p := w.active()
		w.selected = p.ID
		if old != p.ID {
			r = route{}
		} else if r.feature != "" && !slices.ContainsFunc(p.Features, func(f projects.Feature) bool { return f.ID == r.feature }) {
			r = route{page: board}
		}
		w.display(r)
	})
}

func (w *workspace) active() projects.Project {
	var first projects.Project
	for _, p := range w.state.Projects {
		if p.Archived {
			continue
		}
		if p.ID == w.selected {
			return p
		}
		if first.ID == "" || p.ID == w.state.Active {
			first = p
		}
	}
	return first
}

func (w *workspace) dirty() bool {
	d := w.form
	return d.name != nil && w.original != [3]string{d.name.Peek(), d.notes.Peek(), d.memory.Peek()}
}

func (w *workspace) canLeave() bool {
	if w.busy.Peek() != "" {
		return false
	}
	if w.dirty() {
		w.problem.Set("编辑草稿尚未保存，请先保存或取消编辑，再切换或刷新。")
		return false
	}
	return true
}

func (w *workspace) show(r route) {
	if w.canLeave() {
		w.display(r)
	}
}

func (w *workspace) display(r route) {
	if w.busy.Peek() != "" {
		return
	}
	w.problem.Set("")
	p := w.active()
	if p.ID == "" {
		r = route{page: createProject}
	}
	var name, notes, memory string
	if r.page == settings {
		name, notes, memory = p.Name, p.Instructions, p.Memory
	}
	if r.page == editFeature {
		for _, f := range p.Features {
			if f.ID == r.feature {
				name, notes = f.Title, f.Notes
			}
		}
	}
	w.original = [3]string{name, notes, memory}
	w.form = form{ui.NewSignal(name), ui.NewSignal(notes), ui.NewSignal(memory)}
	w.route = r
	w.generation.Set(w.generation.Peek() + 1)
}

func (w *workspace) install(res rpc.Response) bool {
	if res.State == nil || res.Revision == "" {
		w.stale = true
		w.problem.Set("dev 未返回完整项目版本，请刷新项目。")
		return false
	}
	w.state, w.version, w.ready, w.stale = *res.State, res.Revision, true, false
	if res.Protocol != 0 {
		w.live.Set(res.Live)
		w.watch(res.Cursor)
	}
	w.outdated.Set(res.Protocol == 0)
	return true
}

// A rejected write must not advance the revision underneath an edit.
func (w *workspace) change(label string, q rpc.Request, r route) {
	if w.busy.Peek() != "" {
		return
	}
	if w.stale {
		w.problem.Set("请先刷新项目，核对 dev 上的最新内容后再操作。编辑中的草稿请先复制并取消编辑。")
		return
	}
	// Retire any snapshot requested before this write.
	w.snapshotID++
	w.refreshing.Set(false)
	q.Revision = w.version
	w.problem.Set("")
	w.busy.Set(label + "…")
	w.call(q, func(res rpc.Response, err error) {
		w.busy.Set("")
		partial := q.Op == "start" && res.ID != "" && res.Error != ""
		if err != nil && !partial {
			msg := label + "失败。" + explain(err)
			if res.Error == "" || res.Error == "revision conflict" {
				w.stale = true
				msg += " 请刷新项目核对结果，避免重复提交。"
				if w.dirty() {
					msg += " 草稿已保留，请复制后取消编辑再刷新。"
				}
			}
			w.problem.Set(msg)
			return
		}
		if !w.install(res) {
			return
		}
		switch q.Op {
		case "create":
			w.selected = res.ID
		case "archive":
			if !q.Archived {
				w.selected = q.Project
			}
		case "addFeature":
			r.feature = res.ID
		case "start":
			if q.Feature != "" {
				r.thread = res.ID
			} else {
				key := target{project: q.Project}
				ch := w.session(key)
				delete(w.sessions, key)
				key.thread = res.ID
				w.sessions[key] = ch
				if !partial && ch.draft.Peek() == q.Text {
					ch.draft.Set("")
				}
			}
		}
		w.selected = w.active().ID
		w.display(r)
		if partial {
			w.problem.Set("会话已创建。" + explain(err) + " 草稿已保留，请先检查终端，勿重复开启或发送。")
		}
	})
}

func (w *workspace) connected(err error) {
	if err != nil {
		w.connection.Set("dev · 连接失败")
	} else {
		w.connection.Set("dev · 已连接")
	}
}

func (w *workspace) call(q rpc.Request, done func(rpc.Response, error)) {
	go func() {
		res, err := w.api.Call(q)
		w.ctx.Post(func() {
			w.connected(err)
			if err == nil && res.Error != "" {
				err = errors.New(res.Error)
			}
			done(res, err)
		})
	}()
}

func explain(err error) string {
	switch err.Error() {
	case "revision conflict":
		return "项目版本冲突。"
	case "thread start failed":
		return "dev 上的执行器启动失败，请检查项目目录和执行器。"
	case "thread saved, first message delivery uncertain":
		return "无法确认首条消息是否送达。"
	case "duplicate project name":
		return "已有同名项目，请更换名称或恢复已归档的项目。"
	case "duplicate project directory":
		return "此目录已添加，请从项目列表选择或恢复。"
	case "project root must be a directory":
		return "请选择文件夹。"
	case "duplicate feature title":
		return "当前项目中已有同名需求，请修改标题。"
	case "Herdr agent identity or foreground process changed, refusing access":
		return "执行器身份已变化或线程已结束，已停止访问。请检查 Herdr 或新建线程。"
	case "thread waits for a choice":
		return "线程正在等你选择，这时发文字会被当成答案。请先在终端里回答。"
	case "message not sent":
		return "终端没有接收，消息未发出，可以重试。"
	case "invalid prompt":
		return "消息含有不支持的控制字符。"
	}
	return err.Error()
}

package main

import (
	"errors"
	"log"
	"maps"
	"reflect"
	"slices"
	"time"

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
		var window *mygo.Window
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: appName, Width: 1360, Height: 860, MinWidth: 740, MinHeight: 550,
			Content: ui.View(func() {
				render(rpc.NewClient(), func(id, title, body string, open func()) {
					notify(id, title, body, func() { window.Focus(); open() })
				})
			}),
		})
	})
	mygo.App.OnDidBecomeActive(func() { mygo.ClearNotifications() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type client interface {
	Call(rpc.Request) (rpc.Response, error)
}

// page is what the middle shows.
type page int

const (
	mainChat page = iota
	createProject
	settings
	editTask
)

// pane is what the right column shows: the list, a task's page, one of its
// outputs, or a thread's whole conversation.
type pane struct {
	task, thread, output string
	talking              bool
}

type form struct {
	name, notes, memory, dispatch *ui.Signal[string]
}

func (f form) values() [4]string {
	return [4]string{f.name.Peek(), f.notes.Peek(), f.memory.Peek(), f.dispatch.Peek()}
}

// All fields belong to the UI thread. Workers receive immutable targets and
// submit one completion through Post, including on failure.
type workspace struct {
	ctx *ui.Context
	api client
	// state is replaced when dev says that it changed. The views read what
	// they need from it, so a change elsewhere never rebuilds an open draft.
	state    *ui.Signal[projects.State]
	revision string
	ready    *ui.Signal[bool]
	live     *ui.Signal[map[string]rpc.Live]
	offline  *ui.Signal[bool]
	lastSeen *ui.Signal[time.Time]
	outdated *ui.Signal[bool]
	minute   *ui.Signal[int]

	selected *ui.Signal[string]
	page     *ui.Signal[page]
	pane     *ui.Signal[pane]
	tasksUp  *ui.Signal[bool] // a narrow window shows the right column instead
	editing  string           // the task in the form, empty for a new one
	form     form
	original [4]string
	rev      int64
	formOpen *ui.Signal[int]

	busy, problem *ui.Signal[string]
	talks         map[string]*talk
	pages         map[string]*ui.Signal[*rpc.Task]
	choices       map[string]*choice
	picks         map[string]*pick
	lists         map[string]*ui.ScrollState
	search        *ui.Signal[string]
	filter        *ui.Signal[string]
	notify        func(id, title, body string, open func())

	watching, closed bool
}

func render(api client, notify func(id, title, body string, open func())) {
	c := ui.Current()
	theme(c)
	w := &workspace{
		ctx: c, api: api, notify: notify,
		state: ui.NewSignalFunc[projects.State](projects.State{}, nil), ready: ui.NewSignal(false), live: newLiveSignal(),
		offline: ui.NewSignal(false), lastSeen: ui.NewSignal(time.Time{}), outdated: ui.NewSignal(false), minute: ui.NewSignal(0),
		selected: ui.NewSignal(""), page: ui.NewSignal(mainChat), pane: ui.NewSignal(pane{}), tasksUp: ui.NewSignal(false),
		form:     form{ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")},
		formOpen: ui.NewSignal(0),
		busy:     ui.NewSignal(""), problem: ui.NewSignal(""), search: ui.NewSignal(""), filter: ui.NewSignal(""),
		talks: map[string]*talk{}, pages: map[string]*ui.Signal[*rpc.Task]{}, choices: map[string]*choice{}, picks: map[string]*pick{}, lists: map[string]*ui.ScrollState{},
	}
	ui.OnCleanup(func() { w.closed = true })
	w.layout()
	w.tick()
	c.Post(w.open)
}

func (w *workspace) tick() {
	w.ctx.After(time.Minute, func() {
		if !w.closed {
			w.minute.Set(w.minute.Peek() + 1)
			w.tick()
		}
	})
}

func (w *workspace) locked() bool { return w.busy.Get() != "" }

// project follows the selected project.
func (w *workspace) project() projects.Project {
	p, _ := find(w.state.Get(), w.selected.Get())
	return p
}

func (w *workspace) peek() projects.Project {
	p, _ := find(w.state.Peek(), w.selected.Peek())
	return p
}

func find(state projects.State, id string) (projects.Project, bool) {
	for _, p := range state.Projects {
		if p.ID == id && !p.Archived {
			return p, true
		}
	}
	return projects.Project{}, false
}

func taskOf(p projects.Project, id string) (projects.Feature, bool) {
	i := slices.IndexFunc(p.Features, func(f projects.Feature) bool { return f.ID == id && id != "" })
	if i < 0 {
		return projects.Feature{}, false
	}
	return p.Features[i], true
}

func (w *workspace) open() {
	w.call(rpc.Request{Op: "snapshot"}, func(res rpc.Response, err error) {
		if err != nil {
			w.problem.Set("读取 dev 的项目失败，正在重试。" + explain(err))
			w.ctx.After(5*time.Second, func() {
				if !w.closed && !w.ready.Peek() {
					w.open()
				}
			})
			return
		}
		w.problem.Set("")
		w.install(res)
		w.outdated.Set(res.Protocol < rpc.Protocol)
		if res.Protocol >= rpc.Protocol {
			w.watch(res.Cursor)
		}
	})
}

// install takes a newer state. It keeps the selection, and says so when what
// is open has gone.
func (w *workspace) install(res rpc.Response) {
	if res.State == nil {
		return
	}
	before := w.live.Peek()
	if res.Protocol != 0 {
		w.live.Set(res.Live)
	}
	first := !w.ready.Peek()
	old := w.state.Peek()
	if res.Revision != w.revision || first {
		w.revision = res.Revision
		w.state.Set(*res.State)
	}
	if _, ok := find(*res.State, w.selected.Peek()); !ok {
		id := ""
		if _, ok := find(*res.State, res.State.Active); ok {
			id = res.State.Active
		} else if i := slices.IndexFunc(res.State.Projects, func(p projects.Project) bool { return !p.Archived }); i >= 0 {
			id = res.State.Projects[i].ID
		}
		w.selected.Set(id)
		w.pane.Set(pane{})
		if id == "" {
			w.resetForm([4]string{}, 0)
			w.page.Set(createProject)
		} else if w.page.Peek() != createProject || first {
			w.page.Set(mainChat)
		}
	}
	if _, ok := taskOf(w.peek(), w.pane.Peek().task); !ok && w.pane.Peek() != (pane{}) {
		w.pane.Set(pane{})
	}
	w.ready.Set(true)
	if !first {
		w.announce(old, *res.State, before, res.Live)
	}
}

func (w *workspace) dirty() bool { return w.page.Peek() != mainChat && w.form.values() != w.original }

func (w *workspace) resetForm(v [4]string, rev int64) {
	w.original, w.rev = v, rev
	w.form = form{ui.NewSignal(v[0]), ui.NewSignal(v[1]), ui.NewSignal(v[2]), ui.NewSignal(v[3])}
	w.formOpen.Set(w.formOpen.Peek() + 1)
}

// leave checks for an unsaved form before the middle changes.
func (w *workspace) leave() bool {
	if w.busy.Peek() != "" {
		return false
	}
	if w.dirty() {
		w.problem.Set("编辑草稿尚未保存，请先保存或取消编辑，再切换。")
		return false
	}
	return true
}

func (w *workspace) show(p page, task string) {
	if !w.leave() {
		return
	}
	w.problem.Set("")
	w.editing = task
	project := w.peek()
	v, rev := [4]string{}, int64(0)
	switch p {
	case settings:
		v, rev = [4]string{project.Name, project.Instructions, project.Memory, project.Rules()}, project.Rev
	case editTask:
		if f, ok := taskOf(project, task); ok {
			v, rev = [4]string{f.Title, f.Notes}, f.Rev
		}
	}
	w.resetForm(v, rev)
	w.page.Set(p)
	w.tasksUp.Set(false)
}

func (w *workspace) selectProject(id string) {
	if !w.leave() {
		return
	}
	w.problem.Set("")
	w.selected.Set(id)
	w.page.Set(mainChat)
	w.pane.Set(pane{})
	w.tasksUp.Set(false)
}

func (w *workspace) connected(err error) {
	w.offline.Set(err != nil)
	if err == nil {
		w.lastSeen.Set(w.ctx.Now())
	}
}

// call runs one request on a goroutine. An answer that names an error arrives
// with err set too.
func (w *workspace) call(q rpc.Request, done func(rpc.Response, error)) {
	go func() {
		res, err := w.api.Call(q)
		w.ctx.Post(func() {
			if w.closed {
				return
			}
			w.connected(err)
			if err == nil && res.Error != "" {
				err = errors.New(res.Error)
			}
			done(res, err)
		})
	}()
}

// write changes something on dev and shows a failure. One such change runs at
// a time. Sending messages does not go through here.
func (w *workspace) write(label string, q rpc.Request, done func(rpc.Response)) {
	if w.busy.Peek() != "" {
		return
	}
	w.problem.Set("")
	w.busy.Set(label + "…")
	w.call(q, func(res rpc.Response, err error) {
		w.busy.Set("")
		if err == nil || res.State != nil {
			w.install(res)
		}
		if err != nil {
			w.problem.Set(label + "失败。" + explain(err))
			return
		}
		if done != nil {
			done(res)
		}
	})
}

// save writes the open form. When someone else changed the same thing, the
// draft stays, and saving again replaces their version knowingly.
func (w *workspace) save(label string, q rpc.Request, rev func(projects.State) int64, done func(rpc.Response)) {
	if w.busy.Peek() != "" {
		return
	}
	q.Rev = w.rev
	w.problem.Set("")
	w.busy.Set(label + "…")
	w.call(q, func(res rpc.Response, err error) {
		w.busy.Set("")
		if res.State != nil {
			w.install(res)
		}
		switch {
		case err == nil:
			w.original = w.form.values()
			done(res)
		case res.Error == projects.ErrConflict.Error() && res.State != nil:
			w.rev = rev(*res.State)
			w.problem.Set("这一项刚在别处改过，你的草稿还在。再点一次保存，会用你的盖掉那边的。")
		default:
			w.problem.Set(label + "失败。" + explain(err))
		}
	})
}

func explain(err error) string {
	switch err.Error() {
	case "revision conflict":
		return "这一项刚在别处改过。"
	case "thread start failed":
		return "dev 上的执行器启动失败，请检查它有没有装好和登录。"
	case "worktree failed":
		return "没能建 worktree，请看看 dev 上的仓库。"
	case "thread saved, first message delivery uncertain":
		return "无法确认首条消息是否送达。"
	case "duplicate project name":
		return "已有同名项目，请更换名称或恢复已归档的项目。"
	case "duplicate project directory":
		return "此目录已添加，请从项目列表选择或恢复。"
	case "project root must be a directory":
		return "请选择文件夹。"
	case "duplicate feature title":
		return "当前项目中已有同名任务，请修改标题。"
	case "thread waits for a choice":
		return "它正在等你选择，这时发文字会被当成答案，请先回答。"
	case "thread ended":
		return "这条会话已退出，请先恢复。"
	case "thread busy", "main chat is busy":
		return "它还在忙，等这一轮结束或先点「停止」。"
	case "switch already under way":
		return "正在换另一个，先等它或取消。"
	case "old session did not end":
		return "原来的会话没有关掉，请到终端里看。"
	case "message not sent":
		return "终端没有接收，消息未发出。"
	case "send failed":
		return "请先看看对话里有没有，再决定要不要重发。"
	case "invalid prompt":
		return "消息含有不支持的控制字符。"
	case "invalid model":
		return "模型名写法不对。"
	case "question changed":
		return "问题已经变了，请看新的问题。"
	case "question already answered":
		return "这个问题刚答过。"
	case "answer failed", "answer unconfirmed", "invalid choice":
		return "没能确认选上了，请到「终端」里看。"
	case "task is still running":
		return "任务还在跑，先停下再归档。"
	case "output unavailable":
		return "这个文件现在读不到，可能太大、是二进制，或已经被删。"
	case "no unambiguous current session record":
		return "还不能确认是哪条会话。"
	case "some threads did not stop":
		return "有线程没能停下，请到它的「终端」里看。"
	}
	return err.Error()
}

func newLiveSignal() *ui.Signal[map[string]rpc.Live] {
	return ui.NewSignalFunc(map[string]rpc.Live{}, func(a, b map[string]rpc.Live) bool {
		return maps.EqualFunc(a, b, func(x, y rpc.Live) bool { return reflect.DeepEqual(x, y) })
	})
}

func theme(c *ui.Context) {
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
}

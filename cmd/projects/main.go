package main

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const appName = "SuperIU Projects"

func main() {
	mygo.App.SetName(appName)
	a := newApp(appConfig{
		api: rpc.NewClient(),
		post: func(fn func()) {
			mygo.RunOnMain(fn)
		},
		after: func(d time.Duration, fn func()) func() {
			tm := time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
			return func() { tm.Stop() }
		},
		now:    time.Now,
		notify: notify,
		open:   desktopOpen,
	})
	mygo.App.WhenReady(func() {
		a.openMainWindow()
	})
	mygo.App.OnDidBecomeActive(func() { mygo.ClearNotifications() })
	mygo.App.OnQuit(func() { a.shutdown() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func desktopOpen(spec windowSpec, view func(), onClosed func()) windowHandle {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     spec.title,
		Width:     spec.width,
		Height:    spec.height,
		MinWidth:  spec.minWidth,
		MinHeight: spec.minHeight,
		StateKey:  spec.stateKey,
		// The view draws the top of the window, under its own buttons.
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: int(topBarH),
		Content:        ui.View(view),
	})
	win.OnClosed(onClosed)
	return windowHandle{
		focus: func() {
			if win.IsMinimized() {
				win.Restore()
			}
			win.Focus()
		},
		close:    win.Close,
		setTitle: win.SetTitle,
	}
}

type client interface {
	Call(rpc.Request) (rpc.Response, error)
}

// page is what the middle shows.
type page int

const (
	mainChat page = iota
	allTasks
	createProject
	settings
	editTask
)

// form reports whether the page is one to fill in.
func (p page) form() bool { return p != mainChat && p != allTasks }

// pane is what the sheet (or a task window) shows: nothing, a task's
// page, one of its outputs, or a thread's whole conversation.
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

type windowKind int

const (
	winMain windowKind = iota
	winTaskList
	winTask
	winAllTasks
)

type windowSpec struct {
	kind                windowKind
	project, task       string
	title               string
	width, height       int
	minWidth, minHeight int
	stateKey            string
}

type windowHandle struct {
	focus    func()
	close    func()
	setTitle func(string)
}

type appConfig struct {
	api       client
	post      func(func())
	after     func(time.Duration, func()) func()
	now       func() time.Time
	notify    func(id, title, body string, open func())
	open      func(spec windowSpec, view func(), onClosed func()) windowHandle
	configDir string
}

// app holds the live state shared by every window. All fields belong to the
// UI thread; workers receive immutable targets and submit one completion
// through post, including on failure.
type app struct {
	api       client
	post      func(func())
	after     func(time.Duration, func()) func()
	now       func() time.Time
	notify    func(id, title, body string, open func())
	open      func(spec windowSpec, view func(), onClosed func()) windowHandle
	configDir string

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
	busy     *ui.Signal[string]
	problem  *ui.Signal[string]

	talks   map[string]*talk
	pages   map[string]*taskCache
	choices map[string]*choice

	agentColor *ui.Signal[bool]

	windows  []*window
	mainWin  *window
	allWin   *window
	taskWins map[string]*window
	listWins map[string]*window

	started, watching, closed bool
	stopTick                  func()
}

// window holds view state local to one window: selection, navigation, scroll
// positions, expanded rows, and in-progress forms.
type window struct {
	app                     *app
	kind                    windowKind
	fixedProject, fixedTask string
	host                    windowHandle
	ctx                     *ui.Context

	selected       *ui.Signal[string]
	page           *ui.Signal[page]
	pane           *ui.Signal[pane]
	sidebarOpen    *ui.Signal[bool] // compact overlay sidebar drawer
	wideTaskOpen   *ui.Signal[bool]
	narrowTaskOpen *ui.Signal[bool]
	rightTab       *ui.Signal[rightTab]
	sidebarAll     *ui.Signal[bool]
	archivedOpen   *ui.Signal[bool]
	editing        string // the task in the form, empty for a new one
	form           form
	original       [4]string
	rev            int64
	formOpen       *ui.Signal[int]
	problem        *ui.Signal[string]

	picks           map[string]*pick
	contexts        map[string]*contextDraft
	lists           map[string]*ui.ScrollState
	opened          map[string]*ui.Signal[bool]
	terminals       map[string]*ui.Signal[bool]
	collapsedGroups map[string]*ui.Signal[bool]
	search          *ui.Signal[string]
	order           []ref // what 下一条 goes through, from the page of all projects
	chatFooter      ui.Element

	closed bool
}

func newApp(cfg appConfig) *app {
	if cfg.now == nil {
		cfg.now = time.Now
	}
	a := &app{
		api: cfg.api, post: cfg.post, after: cfg.after, now: cfg.now, notify: cfg.notify, open: cfg.open,
		configDir: cfg.configDir,
		state:     ui.NewSignalFunc[projects.State](projects.State{}, nil), ready: ui.NewSignal(false), live: newLiveSignal(),
		offline: ui.NewSignal(false), lastSeen: ui.NewSignal(time.Time{}), outdated: ui.NewSignal(false), minute: ui.NewSignal(0),
		busy: ui.NewSignal(""), problem: ui.NewSignal(""),
		talks: map[string]*talk{}, pages: map[string]*taskCache{}, choices: map[string]*choice{},
		taskWins: map[string]*window{}, listWins: map[string]*window{},
		agentColor: ui.NewSignal(readAgentColor(cfg.configDir)),
	}
	return a
}

type clientConfig struct {
	AgentIcons string `json:"agentIcons,omitempty"`
}

func clientConfigPath(configDir string) string {
	dir := configDir
	if dir == "" {
		var err error
		dir, err = os.UserConfigDir()
		if err != nil {
			return ""
		}
	}
	return filepath.Join(dir, "SuperIU", "client.json")
}

func readAgentColor(configDir string) bool {
	if p := clientConfigPath(configDir); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			var cfg clientConfig
			if json.Unmarshal(b, &cfg) == nil && cfg.AgentIcons == "color" {
				return true
			}
		}
	}
	return false
}

func writeClientConfig(dir string, color bool) error {
	p := clientConfigPath(dir)
	if p == "" {
		return errors.New("config dir unavailable")
	}
	val := "mono"
	if color {
		val = "color"
	}
	data, err := json.Marshal(clientConfig{AgentIcons: val})
	if err != nil {
		return err
	}
	parent := filepath.Dir(p)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, "client.*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (a *app) setAgentColor(color bool, problem *ui.Signal[string]) {
	a.agentColor.Set(color)
	if err := writeClientConfig(a.configDir, color); err != nil && problem != nil {
		problem.Set("设置没存上")
	}
}

// render mounts a single main window inside the current view context.
func render(api client, notify func(id, title, body string, open func()), configDir ...string) {
	c := ui.Current()
	dir := ""
	if len(configDir) > 0 {
		dir = configDir[0]
	}
	a := newApp(appConfig{
		api:       api,
		post:      c.Post,
		after:     c.After,
		now:       c.Now,
		notify:    notify,
		configDir: dir,
	})
	w := a.newWindow(winMain, "", "")
	a.register(w)
	w.mount()
	a.start()
	ui.OnCleanup(func() { a.shutdown() })
}

func (a *app) newWindow(kind windowKind, project, task string) *window {
	p := pane{}
	if kind == winTask {
		p = pane{task: task}
	}
	return &window{
		app: a, kind: kind, fixedProject: project, fixedTask: task,
		selected: ui.NewSignal(project), page: ui.NewSignal(mainChat), pane: ui.NewSignal(p),
		sidebarOpen: ui.NewSignal(false), wideTaskOpen: ui.NewSignal(true), narrowTaskOpen: ui.NewSignal(false),
		rightTab:   ui.NewSignal(tabTasks),
		sidebarAll: ui.NewSignal(false), archivedOpen: ui.NewSignal(false),
		form:     form{ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")},
		formOpen: ui.NewSignal(0), problem: ui.NewSignal(""),
		picks:           map[string]*pick{},
		contexts:        map[string]*contextDraft{},
		lists:           map[string]*ui.ScrollState{},
		opened:          map[string]*ui.Signal[bool]{},
		terminals:       map[string]*ui.Signal[bool]{},
		collapsedGroups: map[string]*ui.Signal[bool]{},
		search:          ui.NewSignal(""),
	}
}

func (a *app) register(w *window) {
	a.windows = append(a.windows, w)
	switch w.kind {
	case winMain:
		a.mainWin = w
	case winTask:
		a.taskWins[w.fixedProject+"/"+w.fixedTask] = w
	case winTaskList:
		a.listWins[w.fixedProject] = w
	case winAllTasks:
		a.allWin = w
	}
}

func (a *app) unregister(w *window) {
	w.closed = true
	a.windows = slices.DeleteFunc(a.windows, func(o *window) bool { return o == w })
	switch w.kind {
	case winMain:
		if a.mainWin == w {
			a.mainWin = nil
		}
	case winTask:
		key := w.fixedProject + "/" + w.fixedTask
		if a.taskWins[key] == w {
			delete(a.taskWins, key)
		}
	case winTaskList:
		if a.listWins[w.fixedProject] == w {
			delete(a.listWins, w.fixedProject)
		}
	case winAllTasks:
		if a.allWin == w {
			a.allWin = nil
		}
	}
}

func (a *app) openMainWindow() *window {
	if a.mainWin != nil && !a.mainWin.closed {
		a.mainWin.focus()
		return a.mainWin
	}
	if a.open == nil {
		return nil
	}
	w := a.newWindow(winMain, "", "")
	a.register(w)
	if a.ready.Peek() {
		w.reconcileMain(true)
	}
	spec := windowSpec{
		kind: winMain, title: appName,
		width: mainWinW, height: mainWinH, minWidth: mainWinMinW, minHeight: mainWinMinH, stateKey: "main",
	}
	w.host = a.open(spec, w.mount, func() { a.unregister(w) })
	a.start()
	return w
}

func (a *app) openAllTasksWindow() *window {
	if a.allWin != nil && !a.allWin.closed {
		a.allWin.focus()
		return a.allWin
	}
	if a.open == nil {
		return nil
	}
	w := a.newWindow(winAllTasks, "", "")
	a.register(w)
	spec := windowSpec{
		kind: winAllTasks, title: inboxTitle,
		width: taskWinW, height: taskWinH, minWidth: taskListWinMinW, minHeight: taskListWinMinH, stateKey: "all-tasks",
	}
	w.host = a.open(spec, w.mount, func() { a.unregister(w) })
	a.start()
	return w
}

func (a *app) openTaskListWindow(project string) *window {
	if project == "" {
		return nil
	}
	if w := a.listWins[project]; w != nil && !w.closed {
		w.focus()
		return w
	}
	if a.open == nil {
		return nil
	}
	title := "任务"
	if p, ok := findAny(a.state.Peek(), project); ok && p.Name != "" {
		title = p.Name + " · 任务"
	}
	w := a.newWindow(winTaskList, project, "")
	a.register(w)
	spec := windowSpec{
		kind: winTaskList, project: project, title: title,
		width: taskListWinW, height: taskListWinH, minWidth: taskListWinMinW, minHeight: taskListWinMinH, stateKey: "tasks",
	}
	w.host = a.open(spec, w.mount, func() { a.unregister(w) })
	a.start()
	return w
}

func (a *app) openTaskWindow(project, id string) *window {
	if project == "" || id == "" {
		return nil
	}
	key := project + "/" + id
	if w := a.taskWins[key]; w != nil && !w.closed {
		w.focus()
		return w
	}
	if a.open == nil {
		return nil
	}
	title := appName
	if p, ok := findAny(a.state.Peek(), project); ok {
		if f, ok := taskOf(p, id); ok && f.Title != "" {
			title = f.Title
		}
	}
	w := a.newWindow(winTask, project, id)
	a.register(w)
	spec := windowSpec{
		kind: winTask, project: project, task: id, title: title,
		width: taskWinW, height: taskWinH, minWidth: taskWinMinW, minHeight: taskWinMinH, stateKey: "task",
	}
	w.host = a.open(spec, w.mount, func() { a.unregister(w) })
	a.start()
	return w
}

func (a *app) start() {
	if a.started {
		return
	}
	a.started = true
	a.tick()
	a.openSnapshot()
}

func (a *app) shutdown() {
	a.closed = true
	if a.stopTick != nil {
		a.stopTick()
		a.stopTick = nil
	}
}

func (a *app) tick() {
	a.stopTick = a.after(time.Minute, func() {
		if !a.closed {
			a.minute.Set(a.minute.Peek() + 1)
			a.tick()
		}
	})
}

func (a *app) locked() bool { return a.busy.Get() != "" }

func (a *app) openSnapshot() {
	a.call(rpc.Request{Op: "snapshot"}, func(res rpc.Response, err error) {
		if err != nil {
			a.problem.Set("读取 dev 的项目失败，正在重试。" + explain(err))
			a.after(5*time.Second, func() {
				if !a.closed && !a.ready.Peek() {
					a.openSnapshot()
				}
			})
			return
		}
		a.problem.Set("")
		a.install(res)
		a.outdated.Set(res.Protocol < rpc.Protocol)
		if res.Protocol >= rpc.Protocol {
			a.watch(res.Cursor)
		}
	})
}

// install takes a newer state. Every open window sees it; main keeps its
// selection unless what is open has gone, while task windows stay put.
func (a *app) install(res rpc.Response) {
	if res.State == nil {
		return
	}
	before := a.live.Peek()
	if res.Protocol != 0 {
		a.live.Set(res.Live)
	}
	first := !a.ready.Peek()
	old := a.state.Peek()
	if res.Revision != a.revision || first {
		a.revision = res.Revision
		a.state.Set(*res.State)
	}
	for _, w := range a.windows {
		if !w.closed {
			w.syncContexts(*res.State)
		}
	}
	if a.mainWin != nil && !a.mainWin.closed {
		a.mainWin.reconcileMain(first)
	}
	a.ready.Set(true)
	if !first {
		a.announce(old, *res.State, before, res.Live)
	}
}

func (a *app) connected(err error) {
	a.offline.Set(err != nil)
	if err == nil {
		a.lastSeen.Set(a.now())
	}
}

// call runs one request on a goroutine. An answer that names an error arrives
// with err set too.
func (a *app) call(q rpc.Request, done func(rpc.Response, error)) {
	go func() {
		res, err := a.api.Call(q)
		a.post(func() {
			if a.closed {
				return
			}
			a.connected(err)
			if err == nil && res.Error != "" {
				err = errors.New(res.Error)
			}
			done(res, err)
		})
	}()
}

func (w *window) mount() {
	c := ui.Current()
	w.ctx = c
	theme(c)
	ui.OnCleanup(func() {
		w.app.unregister(w)
	})
	w.layout()
}

func (w *window) focus() {
	if w.host.focus != nil {
		w.host.focus()
	}
}

func (w *window) close() {
	if w.host.close != nil {
		w.host.close()
	}
}

func (w *window) setTitle(title string) {
	if w.host.setTitle != nil {
		w.host.setTitle(title)
	}
}

func (w *window) scrollState(key string) *ui.ScrollState {
	if w.lists[key] == nil {
		w.lists[key] = ui.NewScrollState()
	}
	return w.lists[key]
}

func (w *window) isOpened(key string) *ui.Signal[bool] {
	if w.opened[key] == nil {
		w.opened[key] = ui.NewSignal(false)
	}
	return w.opened[key]
}

func (w *window) terminal(project, thread string) *ui.Signal[bool] {
	key := project + "/" + thread
	if w.terminals[key] == nil {
		w.terminals[key] = ui.NewSignal(false)
	}
	return w.terminals[key]
}

func (w *window) groupCollapsed(project, group string) *ui.Signal[bool] {
	key := project + "/" + group
	if w.collapsedGroups[key] == nil {
		w.collapsedGroups[key] = ui.NewSignal(group == "done" || group == "archived")
	}
	return w.collapsedGroups[key]
}

// project follows the selected project.
func (w *window) project() projects.Project {
	p, _ := find(w.app.state.Get(), w.selected.Get())
	return p
}

func (w *window) peek() projects.Project {
	p, _ := find(w.app.state.Peek(), w.selected.Peek())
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

func findAny(state projects.State, id string) (projects.Project, bool) {
	for _, p := range state.Projects {
		if p.ID == id {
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

// regularProjects returns all projects except the home assistant.
func regularProjects(state projects.State) []projects.Project {
	var out []projects.Project
	for _, p := range state.Projects {
		if !p.Home {
			out = append(out, p)
		}
	}
	return out
}

func (w *window) reconcileMain(first bool) {
	st := w.app.state.Peek()
	if _, ok := find(st, w.selected.Peek()); !ok {
		id := ""
		if first {
			if home, ok := st.Home(); ok && !home.Archived {
				id = home.ID
			}
		}
		if id == "" {
			for _, p := range regularProjects(st) {
				if p.Archived {
					continue
				}
				if p.ID == st.Active {
					id = p.ID
					break
				}
				if id == "" {
					id = p.ID
				}
			}
		}
		if id == "" {
			if home, ok := st.Home(); ok && !home.Archived {
				id = home.ID
			}
		}
		w.selected.Set(id)
		w.pane.Set(pane{})
		if id == "" {
			w.resetForm([4]string{}, 0)
			w.page.Set(createProject)
		} else if p := w.page.Peek(); p != createProject && p != allTasks || first {
			w.page.Set(mainChat)
		}
	}
	if _, ok := taskOf(w.peek(), w.pane.Peek().task); !ok && w.pane.Peek() != (pane{}) {
		w.pane.Set(pane{})
	}
	w.syncSettingsForm(st)
}

func (w *window) syncSettingsForm(st projects.State) {
	if w.page.Peek() != settings || w.dirty() {
		return
	}
	p, ok := find(st, w.selected.Peek())
	if !ok {
		return
	}
	next := [4]string{p.Name, p.Instructions, p.Memory, p.Rules()}
	if p.Rev == w.rev && next == w.original {
		return
	}
	w.original, w.rev = next, p.Rev
	w.form.name.Set(next[0])
	w.form.notes.Set(next[1])
	w.form.memory.Set(next[2])
	w.form.dispatch.Set(next[3])
}

func (w *window) dirty() bool { return w.page.Peek().form() && w.form.values() != w.original }

func (w *window) resetForm(v [4]string, rev int64) {
	w.original, w.rev = v, rev
	w.form = form{ui.NewSignal(v[0]), ui.NewSignal(v[1]), ui.NewSignal(v[2]), ui.NewSignal(v[3])}
	w.formOpen.Set(w.formOpen.Peek() + 1)
}

// leave checks for an unsaved form before the view changes.
func (w *window) leave() bool {
	if w.app.busy.Peek() != "" {
		return false
	}
	if w.dirty() {
		w.problem.Set("编辑草稿尚未保存，请先保存或取消编辑，再切换。")
		return false
	}
	return true
}

func (w *window) show(p page, task string) {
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
	w.sidebarOpen.Set(false)
}

func (w *window) selectProject(id string) {
	if !w.leave() {
		return
	}
	w.problem.Set("")
	w.selected.Set(id)
	w.page.Set(mainChat)
	w.pane.Set(pane{})
	w.sidebarOpen.Set(false)
}

func (w *window) reveal(project, taskID string) {
	if w.selected.Peek() != project {
		w.selectProject(project)
		if w.selected.Peek() != project {
			return
		}
	}
	if taskID != "" {
		w.openTask(taskID)
	}
}

// write changes something on dev and shows a failure. One such change runs at
// a time across the app. Sending messages does not go through here.
func (w *window) write(label string, q rpc.Request, done func(rpc.Response)) {
	if w.app.busy.Peek() != "" {
		return
	}
	w.problem.Set("")
	w.app.busy.Set(label + "…")
	w.app.call(q, func(res rpc.Response, err error) {
		w.app.busy.Set("")
		if err == nil || res.State != nil {
			w.app.install(res)
		}
		if w.closed {
			return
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
func (w *window) save(label string, q rpc.Request, rev func(projects.State) int64, done func(rpc.Response)) {
	if w.app.busy.Peek() != "" {
		return
	}
	q.Rev = w.rev
	w.problem.Set("")
	w.app.busy.Set(label + "…")
	w.app.call(q, func(res rpc.Response, err error) {
		w.app.busy.Set("")
		if res.State != nil {
			w.app.install(res)
		}
		if w.closed {
			return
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
	case "project context unavailable":
		return "当前项目不可编辑上下文。"
	case "unknown note":
		return "这条记忆记录已不存在或已被撤回。"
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

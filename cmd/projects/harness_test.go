package main

import (
	"errors"
	"fmt"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

// A machine without the Mac's own fonts names one that has Chinese weights.
func init() { uiFont = os.Getenv("SIU_FONT") }

type recordedNotif struct {
	id, title, body string
	open            func()
}

type fakeServer struct {
	t             *testing.T
	mu            sync.Mutex
	state         projects.State
	live          map[string]rpc.Live
	messages      map[string][]harness.Message
	screens       map[string]string
	tasks         map[string]*rpc.Task
	outputs       map[string]rpc.Response
	calls         []rpc.Request
	notifs        []recordedNotif
	activeWatches int
	maxWatches    int
	watchCalls    int
	version       int
	cursor        int
	offline       bool
	hook          func(rpc.Request) (rpc.Response, error, bool)

	wake chan struct{}
	done chan struct{}
	once sync.Once
}

func newFakeServer(t *testing.T, state projects.State, live map[string]rpc.Live) *fakeServer {
	t.Helper()
	if live == nil {
		live = map[string]rpc.Live{}
	}
	s := &fakeServer{
		t: t, state: state, live: maps.Clone(live),
		messages: map[string][]harness.Message{},
		screens:  map[string]string{},
		tasks:    map[string]*rpc.Task{},
		outputs:  map[string]rpc.Response{},
		version:  1, cursor: 1,
		wake: make(chan struct{}, 16),
		done: make(chan struct{}),
	}
	t.Cleanup(func() { s.once.Do(func() { close(s.done) }) })
	return s
}

func (s *fakeServer) cloneState() projects.State {
	st := s.state
	st.Projects = slices.Clone(st.Projects)
	for i := range st.Projects {
		p := &st.Projects[i]
		p.ProjectThreads = slices.Clone(p.ProjectThreads)
		p.Leads = slices.Clone(p.Leads)
		p.Reports = slices.Clone(p.Reports)
		p.Notes = slices.Clone(p.Notes)
		p.Asks = slices.Clone(p.Asks)
		p.Files = slices.Clone(p.Files)
		p.Dropped = slices.Clone(p.Dropped)
		p.Tidies = slices.Clone(p.Tidies)
		for j := range p.Tidies {
			p.Tidies[j].Added = slices.Clone(p.Tidies[j].Added)
			p.Tidies[j].Removed = slices.Clone(p.Tidies[j].Removed)
			p.Tidies[j].Absorbed = slices.Clone(p.Tidies[j].Absorbed)
		}
		p.Features = slices.Clone(p.Features)
		for j := range p.Features {
			p.Features[j].Threads = slices.Clone(p.Features[j].Threads)
		}
	}
	return st
}

func (s *fakeServer) cloneLive() map[string]rpc.Live {
	out := make(map[string]rpc.Live, len(s.live))
	for k, v := range s.live {
		v.Queue = slices.Clone(v.Queue)
		v.Todos = slices.Clone(v.Todos)
		if v.Ask != nil {
			a := *v.Ask
			a.Options = slices.Clone(a.Options)
			v.Ask = &a
		}
		out[k] = v
	}
	return out
}

func (s *fakeServer) snapLocked() rpc.Response {
	st := s.cloneState()
	return rpc.Response{
		State:    &st,
		Revision: fmt.Sprintf("r%d", s.version),
		Protocol: rpc.Protocol,
		Cursor:   fmt.Sprintf("c:%d", s.cursor),
		Live:     s.cloneLive(),
	}
}

// push updates server state/live and wakes the open watch call.
func (s *fakeServer) push(change func()) {
	s.mu.Lock()
	if change != nil {
		change()
	}
	s.cursor++
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *fakeServer) setOffline(off bool) {
	s.mu.Lock()
	s.offline = off
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *fakeServer) callsOf(op string) []rpc.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []rpc.Request
	for _, q := range s.calls {
		if q.Op == op {
			out = append(out, q)
		}
	}
	return out
}

func (s *fakeServer) notifications() []recordedNotif {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.notifs)
}

func (s *fakeServer) recordNotif(id, title, body string, open func()) {
	s.mu.Lock()
	s.notifs = append(s.notifs, recordedNotif{id: id, title: title, body: body, open: open})
	s.mu.Unlock()
}

func (s *fakeServer) watchStats() (active, maxActive, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeWatches, s.maxWatches, s.watchCalls
}

func (s *fakeServer) Call(q rpc.Request) (rpc.Response, error) {
	if q.Op == "watch" {
		s.mu.Lock()
		s.watchCalls++
		s.activeWatches++
		if s.activeWatches > s.maxWatches {
			s.maxWatches = s.activeWatches
		}
		off := s.offline
		cur := fmt.Sprintf("c:%d", s.cursor)
		if !off && q.Cursor != cur {
			res := s.snapLocked()
			s.activeWatches--
			s.mu.Unlock()
			return res, nil
		}
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.activeWatches--
			s.mu.Unlock()
		}()
		if off {
			return rpc.Response{}, errors.New("无法读取 dev 的数据")
		}
		select {
		case <-s.done:
			return rpc.Response{}, errors.New("closed")
		case <-s.wake:
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.offline {
				return rpc.Response{}, errors.New("无法读取 dev 的数据")
			}
			return s.snapLocked(), nil
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, q)
	hook := s.hook
	off := s.offline
	s.mu.Unlock()
	if hook != nil {
		if res, err, ok := hook(q); ok {
			return res, err
		}
	}
	if off {
		return rpc.Response{}, errors.New("无法读取 dev 的数据")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch q.Op {
	case "snapshot":
		return s.snapLocked(), nil
	case "messages":
		msgs, ok := s.messages[q.Thread]
		if !ok {
			return rpc.Response{Error: "no unambiguous current session record"}, nil
		}
		return rpc.Response{Reset: true, Next: fmt.Sprintf("n:%d", len(msgs)), Messages: slices.Clone(msgs)}, nil
	case "screen":
		return rpc.Response{Text: s.screens[q.Thread]}, nil
	case "task":
		if task := s.tasks[q.Feature]; task != nil {
			cp := *task
			cp.Outputs = slices.Clone(cp.Outputs)
			return rpc.Response{Task: &cp}, nil
		}
		return rpc.Response{Task: &rpc.Task{}}, nil
	case "output":
		if out, ok := s.outputs[q.Path]; ok {
			return out, nil
		}
		return rpc.Response{Error: "output unavailable"}, nil
	case "send":
		return rpc.Response{Delivery: "sent"}, nil
	case "answer", "stop", "seen", "key", "resend", "discard":
		return rpc.Response{}, nil
	case "hold":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				s.state.Projects[i].Held = "user"
				s.version++
				s.cursor++
			}
		}
		return s.snapLocked(), nil
	case "resume":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				s.state.Projects[i].Held = ""
				s.version++
				s.cursor++
			}
		}
		return s.snapLocked(), nil
	case "setStatus":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				for j := range s.state.Projects[i].Features {
					if s.state.Projects[i].Features[j].ID == q.Feature {
						s.state.Projects[i].Features[j].Status = q.Status
						s.version++
						s.cursor++
					}
				}
			}
		}
		return s.snapLocked(), nil
	case "archiveFeature":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				for j := range s.state.Projects[i].Features {
					if s.state.Projects[i].Features[j].ID == q.Feature {
						s.state.Projects[i].Features[j].Archived = q.Archived
						s.version++
						s.cursor++
					}
				}
			}
		}
		return s.snapLocked(), nil
	case "archive":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				s.state.Projects[i].Archived = q.Archived
				s.version++
				s.cursor++
			}
		}
		return s.snapLocked(), nil
	case "pin":
		for i := range s.state.Projects {
			if s.state.Projects[i].ID == q.Project {
				s.state.Projects[i].Pinned = q.Pinned
				s.version++
				s.cursor++
			}
		}
		return s.snapLocked(), nil
	case "tidy", "undoTidy", "dropDigest", "autoTidy":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				switch q.Op {
				case "autoTidy":
					p.TidyOff = q.TidyOff
				case "undoTidy":
					for j := range p.Tidies {
						if p.Tidies[j].ID == q.Item {
							p.Tidies[j].Undone = true
						}
					}
				case "dropDigest":
					var kept []string
					for _, ln := range strings.Split(p.Digest, "\n") {
						if strings.TrimSpace(ln) != q.Text && strings.TrimSpace(ln) != "" {
							kept = append(kept, ln)
						}
					}
					p.Digest = strings.Join(kept, "\n")
				}
				s.version++
				s.cursor++
			}
		}
		return s.snapLocked(), nil
	case "update":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				if p.Rev != q.Rev {
					res := s.snapLocked()
					res.Error = projects.ErrConflict.Error()
					return res, nil
				}
				p.Name, p.Instructions, p.Memory, p.Dispatch = q.Name, q.Instructions, q.Memory, q.Dispatch
				p.Rev++
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "updateContext":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				if p.Home || p.Archived {
					res := s.snapLocked()
					res.Error = "project context unavailable"
					return res, nil
				}
				if p.Rev != q.Rev {
					res := s.snapLocked()
					res.Error = projects.ErrConflict.Error()
					return res, nil
				}
				p.Instructions, p.Memory = q.Instructions, q.Memory
				p.Rev++
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "forget":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				if err := p.Forget(q.Item); err != nil {
					res := s.snapLocked()
					res.Error = err.Error()
					return res, nil
				}
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "addFile":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				if p.Home || p.Archived {
					res := s.snapLocked()
					res.Error = "项目目录不可用"
					return res, nil
				}
				raw := strings.TrimSpace(q.Path)
				if raw == "" || strings.HasSuffix(raw, "/") {
					res := s.snapLocked()
					res.Error = "请输入有效的文件路径"
					return res, nil
				}
				for part := range strings.SplitSeq(raw, "/") {
					if part == ".." {
						res := s.snapLocked()
						res.Error = "文件路径不能含有上级目录"
						return res, nil
					}
				}
				cleaned := filepath.Clean(raw)
				if slices.ContainsFunc(p.Files, func(f projects.ContextFile) bool { return f.Path == cleaned }) {
					res := s.snapLocked()
					res.Error = "文件已添加或本次选择有重复"
					return res, nil
				}
				p.Files = append(p.Files, projects.ContextFile{Path: cleaned, Pinned: q.Pinned})
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "pinFile":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				cleaned := filepath.Clean(strings.TrimSpace(q.Path))
				idx := slices.IndexFunc(p.Files, func(f projects.ContextFile) bool { return f.Path == cleaned })
				if idx < 0 {
					res := s.snapLocked()
					res.Error = "项目中没有这条文件引用"
					return res, nil
				}
				p.Files[idx].Pinned = q.Pinned
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "removeFile":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				cleaned := filepath.Clean(strings.TrimSpace(q.Path))
				idx := slices.IndexFunc(p.Files, func(f projects.ContextFile) bool { return f.Path == cleaned })
				if idx < 0 {
					res := s.snapLocked()
					res.Error = "项目中没有这条文件引用"
					return res, nil
				}
				p.Files = slices.Delete(p.Files, idx, idx+1)
				s.version++
				s.cursor++
				return s.snapLocked(), nil
			}
		}
	case "updateFeature":
		for i := range s.state.Projects {
			p := &s.state.Projects[i]
			if p.ID == q.Project {
				for j := range p.Features {
					f := &p.Features[j]
					if f.ID == q.Feature {
						if f.Rev != q.Rev {
							res := s.snapLocked()
							res.Error = projects.ErrConflict.Error()
							return res, nil
						}
						f.Title, f.Notes = q.Title, q.Notes
						f.Rev++
						s.version++
						s.cursor++
						return s.snapLocked(), nil
					}
				}
			}
		}
	}
	return s.snapLocked(), nil
}

func openTestUI(t *testing.T, s *fakeServer, w, h float32, opts ...ui.TesterOptions) *ui.Tester {
	t.Helper()
	var opt ui.TesterOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	tt := ui.NewTesterWith(func() { render(s, s.recordNotif, t.TempDir()) }, w, h, opt)
	t.Cleanup(func() {
		checkClean(t, tt)
		tt.Close()
	})
	return tt
}

func checkClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned writes: %v", w)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("static effects: %v", e)
	}
	if m := tt.DisposedMemos(); len(m) > 0 {
		t.Errorf("disposed memos: %v", m)
	}
}

func waitCond(t *testing.T, tt *ui.Tester, desc string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); tt.Frame() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s; texts=%q", desc, tt.Texts())
		}
		runtime.Gosched()
	}
}

func waitText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	waitCond(t, tt, fmt.Sprintf("text %q", text), func() bool { return tt.HasText(text) })
}

func waitGone(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	waitCond(t, tt, fmt.Sprintf("gone %q", text), func() bool { return !tt.HasText(text) })
}

func mustClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v; texts=%q", label, err, tt.Texts())
	}
}

func countSubstring(texts []string, sub string) int {
	n := 0
	for _, s := range texts {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func saveShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SIU_SCREENSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.SetScale(2)
	tt.Advance(time.Second)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tt.Image()); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type testTimer struct {
	at       time.Time
	fn       func()
	canceled bool
}

type testWindow struct {
	ta         *testApp
	spec       windowSpec
	view       func()
	onClosed   func()
	title      string
	tt         *ui.Tester
	closed     bool
	focusCount int
	wantFocus  bool
}

type testApp struct {
	t       *testing.T
	app     *app
	opts    ui.TesterOptions
	now     time.Time
	mu      sync.Mutex
	posted  []func()
	timers  []*testTimer
	windows []*testWindow
}

func openTestApp(t *testing.T, s *fakeServer, opts ...ui.TesterOptions) (*testApp, *testWindow) {
	t.Helper()
	var opt ui.TesterOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	now := opt.Now
	if now.IsZero() {
		now = time.Unix(1_000_000, 0)
	}
	ta := &testApp{t: t, opts: opt, now: now}
	ta.app = newApp(appConfig{
		api:       s,
		post:      ta.post,
		after:     ta.after,
		now:       func() time.Time { return ta.now },
		notify:    s.recordNotif,
		open:      ta.open,
		configDir: t.TempDir(),
	})
	ta.app.openMainWindow()
	main := ta.waitWindow(winMain, "", "")
	t.Cleanup(func() {
		ta.app.shutdown()
		for _, w := range ta.windows {
			if !w.closed {
				w.closeNow()
			}
		}
	})
	return ta, main
}

func (ta *testApp) post(fn func()) {
	ta.mu.Lock()
	ta.posted = append(ta.posted, fn)
	ta.mu.Unlock()
}

func (ta *testApp) takePosted() []func() {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	p := ta.posted
	ta.posted = nil
	return p
}

func (ta *testApp) after(d time.Duration, fn func()) func() {
	tm := &testTimer{at: ta.now.Add(d), fn: fn}
	ta.timers = append(ta.timers, tm)
	return func() { tm.canceled = true }
}

func (ta *testApp) open(spec windowSpec, view func(), onClosed func()) windowHandle {
	tw := &testWindow{
		ta: ta, spec: spec, view: view, onClosed: onClosed,
		title: spec.title, wantFocus: true,
	}
	ta.windows = append(ta.windows, tw)
	ta.post(tw.mount)
	return windowHandle{
		focus:    tw.focus,
		close:    func() { ta.post(tw.closeNow) },
		setTitle: func(title string) { tw.title = title },
	}
}

func (tw *testWindow) mount() {
	if tw.closed || tw.tt != nil {
		return
	}
	opt := tw.ta.opts
	opt.Now = tw.ta.now
	tw.tt = ui.NewTesterWith(tw.view, float32(tw.spec.width), float32(tw.spec.height), opt)
	if tw.wantFocus {
		tw.ta.setActive(tw)
	}
}

func (tw *testWindow) focus() {
	tw.focusCount++
	if tw.tt == nil {
		tw.wantFocus = true
		return
	}
	tw.ta.setActive(tw)
}

func (tw *testWindow) closeNow() {
	if tw.closed {
		return
	}
	tw.closed = true
	if tw.tt != nil {
		checkClean(tw.ta.t, tw.tt)
		tw.tt.Close()
		tw.tt = nil
	}
	if tw.onClosed != nil {
		tw.onClosed()
	}
}

func (ta *testApp) setActive(target *testWindow) {
	for _, w := range ta.windows {
		if w.closed || w.tt == nil {
			continue
		}
		w.tt.SetWindowActive(w == target)
	}
}

func (ta *testApp) deactivateAll() {
	ta.setActive(nil)
}

func (ta *testApp) drainPosted() {
	for p := ta.takePosted(); len(p) > 0; p = ta.takePosted() {
		for _, fn := range p {
			fn()
		}
	}
}

func (ta *testApp) frame() {
	ta.drainPosted()
	ta.now = ta.now.Add(16 * time.Millisecond)
	var keep []*testTimer
	var due []*testTimer
	for _, tm := range ta.timers {
		if tm.canceled {
			continue
		}
		if !tm.at.After(ta.now) {
			due = append(due, tm)
		} else {
			keep = append(keep, tm)
		}
	}
	ta.timers = keep
	for _, tm := range due {
		if !tm.canceled {
			tm.fn()
		}
	}
	for _, w := range slices.Clone(ta.windows) {
		if !w.closed && w.tt != nil {
			w.tt.Frame()
		}
	}
	ta.drainPosted()
}

func (ta *testApp) waitCond(desc string, ok func() bool) {
	ta.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); ta.frame() {
		if time.Now().After(deadline) {
			var dump []string
			for i, w := range ta.windows {
				if !w.closed && w.tt != nil {
					dump = append(dump, fmt.Sprintf("win[%d](%s)=%q", i, w.title, w.tt.Texts()))
				}
			}
			ta.t.Fatalf("timeout waiting for %s; %s", desc, strings.Join(dump, " | "))
		}
		runtime.Gosched()
	}
}

func (ta *testApp) waitText(tw *testWindow, text string) {
	ta.t.Helper()
	ta.waitCond(fmt.Sprintf("window %q text %q", tw.title, text), func() bool {
		return !tw.closed && tw.tt != nil && tw.tt.HasText(text)
	})
}

func (ta *testApp) waitGone(tw *testWindow, text string) {
	ta.t.Helper()
	ta.waitCond(fmt.Sprintf("window %q gone %q", tw.title, text), func() bool {
		return !tw.closed && tw.tt != nil && !tw.tt.HasText(text)
	})
}

func (ta *testApp) waitWindow(kind windowKind, project, task string) *testWindow {
	ta.t.Helper()
	var found *testWindow
	ta.waitCond(fmt.Sprintf("window kind=%d project=%q task=%q", kind, project, task), func() bool {
		for _, w := range ta.windows {
			if !w.closed && w.tt != nil && w.spec.kind == kind && w.spec.project == project && w.spec.task == task {
				found = w
				return true
			}
		}
		return false
	})
	return found
}

func (ta *testApp) openCount() int {
	n := 0
	for _, w := range ta.windows {
		if !w.closed {
			n++
		}
	}
	return n
}

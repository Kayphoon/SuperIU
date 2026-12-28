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

type recordedNotif struct {
	id, title, body string
	open            func()
}

type fakeServer struct {
	t        *testing.T
	mu       sync.Mutex
	state    projects.State
	live     map[string]rpc.Live
	messages map[string][]harness.Message
	screens  map[string]string
	tasks    map[string]*rpc.Task
	outputs  map[string]rpc.Response
	calls    []rpc.Request
	notifs   []recordedNotif
	version  int
	cursor   int
	offline  bool
	hook     func(rpc.Request) (rpc.Response, error, bool)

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

func (s *fakeServer) Call(q rpc.Request) (rpc.Response, error) {
	if q.Op == "watch" {
		s.mu.Lock()
		off := s.offline
		cur := fmt.Sprintf("c:%d", s.cursor)
		if !off && q.Cursor != cur {
			res := s.snapLocked()
			s.mu.Unlock()
			return res, nil
		}
		s.mu.Unlock()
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
	tt := ui.NewTesterWith(func() { render(s, s.recordNotif) }, w, h, opt)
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

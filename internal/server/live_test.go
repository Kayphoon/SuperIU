package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const choice = "旧入口要保留吗？\n\n❯ 1. 保留\n  2. 去掉\n\nEnter to select · Esc to cancel"

func TestJudge(t *testing.T) {
	const now = 1_000_000
	turn := func(state string, at int64) harness.Turn { return harness.Turn{State: state, At: at, Step: "读 a.go"} }
	asks := turn("working", now-9000)
	asks.Pending, asks.Asks = true, true
	pending := turn("working", now-9000)
	pending.Pending = true
	old := record{screen: ">", stillSince: 1, sizeAt: now - 9000, hookSize: 0}
	with := func(edit func(*record)) record { r := old; edit(&r); return r }
	for _, tc := range []struct {
		name   string
		r      record
		o      harness.Observation
		seen   int64
		screen string
		want   string
		since  int64
	}{
		{"ended wins", old, harness.Observation{Ended: true, Program: "working"}, 0, "", "ended", 0},
		{"another program in front", old, harness.Observation{Unclear: true}, 0, "", "unknown", 0},
		{"own report", old, harness.Observation{Program: "working", ProgramAt: 5}, 0, "", "working", 5},
		{"blocked shows the choice", old, harness.Observation{Program: "blocked"}, 0, choice, "needs_you", 0},
		{"blocked without a known choice", old, harness.Observation{Program: "blocked"}, 0, "Paste code here if prompted >", "needs_you", 0},
		{"own error", old, harness.Observation{Program: "error", ProgramAt: 7}, 0, "", "error", 7},
		{"finished turn", old, harness.Observation{Program: "done", ProgramAt: now - 5000}, 0, "", "done", now - 5000},
		{"not settled", old, harness.Observation{Program: "done", ProgramAt: now - 1000}, 0, "", "working", 0},
		{"already seen", old, harness.Observation{Program: "done", ProgramAt: now - 5000}, now - 1, "", "idle", now - 5000},
		{"idle before any turn", old, harness.Observation{Program: "idle", ProgramAt: 3}, 0, "", "idle", 0},
		{"idle ends the turn in the record", old, harness.Observation{Program: "idle", ProgramAt: now - 5000, Turn: turn("working", now-9000)}, 0, "", "done", now - 5000},
		{"record only, working", old, harness.Observation{Turn: turn("working", 9)}, 0, "", "working", 9},
		{"record only, done", old, harness.Observation{Turn: turn("done", now-6000)}, 0, "", "done", now - 6000},
		{"record asks although hc says done", old, harness.Observation{Program: "done", ProgramAt: now - 5000, Turn: asks}, 0, choice, "needs_you", 0},
		{"tool waits for approval", old, harness.Observation{Turn: pending}, 0, choice, "needs_you", 0},
		{"tool just runs", old, harness.Observation{Turn: pending}, 0, "⏺ Bash(go test)", "working", now - 9000},
		{"approval hook", with(func(r *record) { r.hook, r.hookAt = "ask", now-100 }), harness.Observation{Turn: pending}, 0, choice, "needs_you", 0},
		{"approval hook is over", with(func(r *record) { r.hook, r.hookAt, r.hookSize = "ask", now-9000, 10 }), harness.Observation{Size: 20, Turn: turn("working", now-50)}, 0, "", "working", now - 50},
		{"stop hook", with(func(r *record) { r.hook, r.hookAt = "stop", now-5000 }), harness.Observation{Turn: turn("working", now-6000)}, 0, "", "done", now - 5000},
		{"prompt hook", with(func(r *record) { r.hook, r.hookAt = "prompt", now-10 }), harness.Observation{Turn: turn("done", now-60000)}, 0, "", "working", now - 10},
		{"input box is ready", old, harness.Observation{}, 0, ">", "idle", 0},
		{"still drawing", with(func(r *record) { r.screen = "" }), harness.Observation{}, 0, "Welcome", "starting", 0},
		{"trust dialog", old, harness.Observation{}, 0, "Do you trust the files here?\n\n❯ 1. Yes, proceed\n  2. No, exit", "needs_you", 0},
		{"no evidence is not success", with(func(r *record) { r.ready, r.sent = true, true }), harness.Observation{}, 0, ">", "unknown", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.r.judge(now, projects.Thread{ID: "t", Seen: tc.seen}, tc.o, func() string { return tc.screen })
			if v.State != tc.want || tc.since != 0 && v.Since != tc.since {
				t.Fatalf("%+v", v)
			}
			if v.State == "needs_you" && (v.Ask != nil) == v.Terminal {
				t.Fatalf("a wait needs either a choice or the terminal: %+v", v)
			}
			if v.State != "working" && v.Step != "" {
				t.Fatal("step shown on a stopped thread")
			}
		})
	}
}

func TestJudgeApprovalSignals(t *testing.T) {
	const now = 1_000_000
	piScreen := "────────────────────────────────────────\n\n Allow bash?\n\n   echo hello\n\n → Allow\n   Allow all for this session\n   Deny\n\n ↑↓ navigate  enter select  escape/ctrl+c cancel\n\n────────────────────────────────────────\n/tmp/project (master)\nmodel • high"
	pending := harness.Turn{State: "working", At: now - 9000, Pending: true}
	base := record{screenAt: 1, sizeAt: now - 9000, hookSize: 0}
	judge := func(r record, o harness.Observation, screen string) rpc.Live {
		return r.judge(now, projects.Thread{ID: "t", Agent: "pi", CreatedAt: now - 20000}, o, func() string { return screen })
	}

	// Real Pi terminal-only permission wait: needs_you + Terminal=true,
	// Ask stays nil, NeedsApproval marks the permission request.
	v := judge(base, harness.Observation{Program: "blocked", Turn: pending}, piScreen)
	if v.State != "needs_you" || v.Terminal != true || v.Ask != nil || !v.NeedsApproval {
		t.Fatalf("pi terminal approval = %+v", v)
	}

	// Ordinary output mentioning Allow/Deny is not a permission dialog.
	plain := "The tool said:\n\n  Allow bash?\n\n  Allow\n  Deny\n\nDone."
	v = judge(base, harness.Observation{Program: "blocked", Turn: pending}, plain)
	if v.State != "needs_you" || v.Ask != nil || !v.Terminal || v.NeedsApproval {
		t.Fatalf("plain text wait = %+v", v)
	}

	// Structured Ask keeps its Approval flag and maps it to NeedsApproval.
	ask := &harness.Ask{ID: "a1", Question: "Run?", Options: []harness.Option{{Label: "Allow"}, {Label: "Deny"}}, Approval: true}
	v = judge(base, harness.Observation{Ask: ask}, "")
	if v.State != "needs_you" || v.Ask == nil || v.Terminal || !v.NeedsApproval {
		t.Fatalf("structured approval = %+v", v)
	}
	question := &harness.Ask{ID: "q1", Question: "Pick?", Options: []harness.Option{{Label: "A"}, {Label: "B"}}}
	v = judge(base, harness.Observation{Ask: question}, "")
	if v.State != "needs_you" || v.Ask == nil || v.Terminal || v.NeedsApproval {
		t.Fatalf("structured question = %+v", v)
	}

	// Once the wait ends the permission marker is cleared.
	v = judge(base, harness.Observation{Program: "idle", ProgramAt: now - 5000}, ">")
	if v.State != "idle" || v.NeedsApproval {
		t.Fatalf("cleared wait = %+v", v)
	}
}

// fakeRun stands in for hc and four CLIs.
type fakeRun struct {
	sync.Mutex
	seen    map[string]harness.Observation
	screens map[string]string
	sent    []string // without what superiud attached
	whole   []string
	keys    []string
	specs   []harness.Spec
	ended   []string
	pages   map[string][]harness.Message // by session or handle
	fail    error
	refuse  bool // starting fails
	key     func(handle, key string)
}

func (f *fakeRun) runner() Runner {
	return Runner{
		Start: func(spec harness.Spec) (string, error) {
			f.Lock()
			defer f.Unlock()
			if f.refuse {
				return "", errors.New("no such program")
			}
			f.specs = append(f.specs, spec)
			// The first of a kind keeps a plain name.
			name, n := "pane-"+spec.Agent, 0
			for _, s := range f.specs {
				if s.Agent == spec.Agent {
					n++
				}
			}
			if n > 1 {
				name = fmt.Sprintf("%s%d", name, n)
			}
			return name, nil
		},
		Send: func(h, text string) error {
			f.Lock()
			defer f.Unlock()
			f.whole = append(f.whole, text)
			text, _, _ = strings.Cut(text, "\n\n"+briefHead)
			f.sent = append(f.sent, h+":"+text)
			return f.fail
		},
		Write: func(h, text string) error {
			f.Lock()
			defer f.Unlock()
			f.keys = append(f.keys, "write "+text)
			return nil
		},
		Key: func(h string, keys ...string) error {
			for _, k := range keys {
				f.Lock()
				f.keys = append(f.keys, k)
				f.Unlock()
				if f.key != nil {
					f.key(h, k)
				}
			}
			return nil
		},
		Messages: func(_, _, h, session, _ string) (harness.Page, error) {
			f.Lock()
			defer f.Unlock()
			if m, ok := f.pages[h]; ok && h != "" {
				return harness.Page{Messages: m}, nil
			}
			if m, ok := f.pages[session]; ok && session != "" {
				return harness.Page{Messages: m}, nil
			}
			return harness.Page{}, errors.New("no record")
		},
		Interrupt: func(h string) error {
			f.Lock()
			defer f.Unlock()
			f.keys = append(f.keys, "interrupt "+h)
			return nil
		},
		End: func(h string) error {
			f.Lock()
			defer f.Unlock()
			f.ended = append(f.ended, h)
			return nil
		},
		Terminal: func(h string) string { return "t-" + h },
		Screen: func(h string) (string, error) {
			f.Lock()
			defer f.Unlock()
			return f.screens[h], nil
		},
		Observe: func(handles []string) ([]harness.Observation, error) {
			f.Lock()
			defer f.Unlock()
			out := make([]harness.Observation, len(handles))
			for i, h := range handles {
				out[i] = f.seen[h]
			}
			return out, nil
		},
		Session: func(h string) string { return "session-" + h },
	}
}

func (f *fakeRun) set(handle string, o harness.Observation, screen string) {
	f.Lock()
	defer f.Unlock()
	f.seen[handle], f.screens[handle] = o, screen
}

func (f *fakeRun) history() string {
	f.Lock()
	defer f.Unlock()
	return strings.Join(f.sent, ",")
}

func liveServer(t *testing.T) (*Server, *fakeRun, string) {
	t.Helper()
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s := setup(t, f.runner())
	p, err := s.store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s, f, p
}

func (s *Server) startForTest(t *testing.T, project, agent, text string) string {
	t.Helper()
	out := s.call(rpc.Request{Op: "start", Project: project, Agent: agent, Text: text})
	if out.Error != "" || out.ID == "" {
		t.Fatal(out.Error)
	}
	return out.ID
}

func (s *Server) settle() { s.sweep(); s.Wait(); s.sweep() }

// The first message must never answer a trust or sign-in dialog.
func TestFirstMessageWaitsForInputBox(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "codex", "first")
	f.set("pane-codex", harness.Observation{}, "Do you trust this directory?\n\n› 1. Yes, continue\n  2. No, quit")
	s.settle()
	if v := s.view(id); v.State != "needs_you" || v.Ask == nil || f.history() != "" {
		t.Fatalf("%+v %s", v, f.history())
	}
	if out := s.call(rpc.Request{Op: "send", Project: p, Thread: id, Text: "2"}); out.Error == "" || f.history() != "" {
		t.Fatal("text answered the dialog", out)
	}
	f.set("pane-codex", harness.Observation{Program: "idle", ProgramAt: 1}, "› ")
	s.settle()
	if f.history() != "pane-codex:first" || len(s.thread(id).Queue) != 0 {
		t.Fatal(f.history(), s.thread(id))
	}
	if out := s.call(rpc.Request{Op: "send", Project: p, Thread: id, Text: "next"}); out.Delivery != "sent" && out.Delivery != "queued" {
		t.Fatal(out)
	}
	if f.history() != "pane-codex:first,pane-codex:next" {
		t.Fatal(f.history())
	}
}

func TestDeliveryOutcomes(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "pi", "a")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	f.fail = harness.ErrNotSent
	s.settle()
	if q := s.thread(id).Queue; len(q) != 1 || q[0].State != "queued" || f.history() != "pane-pi:a" {
		t.Fatal("refused message was lost or retried at once", q, f.history())
	}
	if out := s.call(rpc.Request{Op: "send", Project: p, Thread: id, Text: "b"}); out.Delivery != "waiting" {
		t.Fatal("overtook the queue", out)
	}
	s.live.record(id).retryAt = 0
	f.fail = errors.New("timeout")
	s.settle()
	q := s.thread(id).Queue
	if len(q) != 2 || q[0].State != "uncertain" || f.history() != "pane-pi:a,pane-pi:a" {
		t.Fatal(q, f.history())
	}
	s.settle()
	if f.history() != "pane-pi:a,pane-pi:a" {
		t.Fatal("uncertain message typed again")
	}
	if v := s.snapshot().Live[id]; len(v.Queue) != 2 {
		t.Fatal(v)
	}
	f.fail = nil
	if out := s.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: q[0].ID}); out.Error != "" {
		t.Fatal(out)
	}
	s.settle()
	s.settle()
	if f.history() != "pane-pi:a,pane-pi:a,pane-pi:a,pane-pi:b" || len(s.thread(id).Queue) != 0 {
		t.Fatal(f.history())
	}
}

// A crash while typing leaves the message for the user, not for a retry.
func TestRestartDuringDelivery(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "pi", "once")
	s.setQueued(id, s.thread(id).Queue[0].ID, "sending")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	again := New(s.store, f.runner())
	again.recoverQueues()
	again.settle()
	if q := again.thread(id).Queue; len(q) != 1 || q[0].State != "uncertain" || f.history() != "" {
		t.Fatal(q, f.history())
	}
}

func TestHooksAndWatch(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "claude", "")
	ctx, stop := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { s.Run(ctx); close(ran) }()
	wait := func(want string) rpc.Live {
		t.Helper()
		cursor := ""
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
			out := s.call(rpc.Request{Op: "watch", Cursor: cursor})
			if out.Protocol != rpc.Protocol || out.Cursor == "" || out.State == nil {
				t.Fatal(out)
			}
			if v := out.Live[id]; v.State == want {
				return v
			}
			cursor = out.Cursor
		}
		t.Fatalf("no %s, last %+v", want, s.view(id))
		return rpc.Live{}
	}
	s.call(rpc.Request{Op: "hook", Event: "SessionStart", Session: "session-pane-claude"})
	wait("idle")
	began := time.Now()
	s.call(rpc.Request{Op: "hook", Event: "UserPromptSubmit", Session: "session-pane-claude"})
	wait("working")
	f.set("pane-claude", harness.Observation{}, choice)
	s.call(rpc.Request{Op: "hook", Event: "PermissionRequest", Session: "session-pane-claude"})
	if v := wait("needs_you"); v.Ask == nil || len(v.Ask.Options) != 2 {
		t.Fatalf("%+v", v)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatal("changes took", took)
	}
	s.call(rpc.Request{Op: "hook", Event: "Stop", Session: "someone-else"})
	if s.view(id).State != "needs_you" {
		t.Fatal("another session changed this thread")
	}
	s.call(rpc.Request{Op: "hook", Event: "Stop", Session: "session-pane-claude"})
	wait("done")
	if out := s.call(rpc.Request{Op: "seen", Project: p, Thread: id}); out.Error != "" {
		t.Fatal(out)
	}
	wait("idle")
	before := s.snapshot()
	quiet := make(chan rpc.Response, 1)
	go func() { quiet <- s.call(rpc.Request{Op: "watch", Cursor: before.Cursor}) }()
	select {
	case out := <-quiet:
		t.Fatal("watch returned without a change", out.Live)
	case <-time.After(1500 * time.Millisecond):
	}
	stop()
	<-ran
	select {
	case <-quiet:
	case <-time.After(time.Second):
		t.Fatal("watch keeps a stopping server alive")
	}
}

func TestStateFileBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("p", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(path + ".v*.bak"); len(m) > 1 {
		t.Fatal(m)
	}
}

func TestJudgeAfterStop(t *testing.T) {
	const stopped = 100000
	th := projects.Thread{Busy: true, BusyAt: stopped - 5000, StoppedAt: stopped}
	started := harness.Turn{State: "working", At: th.BusyAt, Reply: "半截回复"}
	aborted := harness.Turn{State: "interrupted", At: stopped + 1}
	for _, tc := range []struct {
		name         string
		o            harness.Observation
		screen, want string
		hook         string
	}{
		{"empty prompt", harness.Observation{}, "output\n❯ ", "idle", ""},
		{"nothing visible", harness.Observation{}, "", "unknown", ""},
		{"static output", harness.Observation{}, "running", "unknown", ""},
		{"still working", harness.Observation{Program: "working", ProgramAt: th.BusyAt}, ">", "working", ""},
		{"choice", harness.Observation{}, choice, "needs_you", ""},
		{"no final event", harness.Observation{Program: "idle", ProgramAt: stopped + 1, Turn: started}, ">", "idle", ""},
		{"stop hook after interrupt", harness.Observation{Turn: aborted}, ">", "idle", "stop"},
		{"later prompt", harness.Observation{Turn: aborted}, ">", "working", "prompt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := record{ready: true, sent: true, hook: tc.hook, hookAt: stopped + 2}
			screen := func() string { return tc.screen }
			r.view = r.judge(stopped+10, th, tc.o, screen)
			now := int64(stopped + stopMS + 100)
			v := r.judge(now, th, tc.o, screen)
			n := newsOf(r.view.State, v, tc.o, r)
			if v.State != tc.want || n.stopped(&th, now) != (tc.want == "idle") || v.State == "idle" && v.Reply != "" {
				t.Fatal(v, n)
			}
		})
	}
}

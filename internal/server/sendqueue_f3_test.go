package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// Helpers below intentionally use only pre-existing Thread/Server surface so
// the exact same regression files compile and fail on the old HEAD, then pass
// unchanged on the fixed HEAD.

func newF3StoreServer(t *testing.T, path string, f *fakeRun) (*Server, string) {
	t.Helper()
	store, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s := New(store, f.runner())
	p, err := s.store.Create("f3-project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func f3SetWorking(t *testing.T, s *Server, f *fakeRun, id string, at int64) {
	t.Helper()
	pane := s.thread(id).Pane
	f.set(pane, harness.Observation{Program: "working", ProgramAt: at}, ">")
	s.settle()
	if st := s.view(id).State; st != "working" {
		t.Fatalf("want working for %s, got %s (%+v)", id, st, s.view(id))
	}
}

func f3SetIdle(t *testing.T, s *Server, f *fakeRun, id string, at int64) {
	t.Helper()
	pane := s.thread(id).Pane
	f.set(pane, harness.Observation{Program: "idle", ProgramAt: at}, ">")
	s.settle()
}

func f3WqID(ms int64, tag string) string {
	return "wq-" + strconv.FormatInt(ms, 36) + "-" + tag
}

// P1-1: per-thread bounded receipt history; unrelated thread overflow, v5
// upgrade, restart and late old IDs must have deterministic boundaries.
func TestF3ReceiptPruneScopedAndBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s, pA := newF3StoreServer(t, path, f)
	tidA := s.startForTest(t, pA, "pi", "firstA")
	f.set(s.thread(tidA).Pane, harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	tidB := s.startForTest(t, pA, "pi", "initB")
	f.set(s.thread(tidB).Pane, harness.Observation{Program: "idle", ProgramAt: 3}, ">")
	s.settle()

	// Evict receipts on thread A past the 256 bound.
	for i := 0; i < 257; i++ {
		s.store.ChangeThread(tidA, func(t *projects.Thread) error {
			t.AddQueueReceipt(fmt.Sprintf("evict-a-%03d", i), "delivered", time.Now().UnixMilli()-int64(257-i))
			return nil
		})
	}

	// A brand-new thread C created after A overflowed: its own history is clean.
	tidC := s.startForTest(t, pA, "pi", "initC")
	f.set(s.thread(tidC).Pane, harness.Observation{Program: "idle", ProgramAt: 4}, ">")
	s.settle()

	freshMs := time.Now().Add(15 * time.Minute).UnixMilli()
	oldMs := time.Now().Add(-2 * time.Hour).UnixMilli()

	// Unrelated thread B (never overflowed) and fresh thread C must report never.
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidB, Item: f3WqID(freshMs, "b-new")}); st.Error != "" || st.Delivery != "never" {
		t.Errorf("unrelated thread B fresh ID polluted by A overflow: %+v", st)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidC, Item: "plain-fresh-id-on-c"}); st.Error != "" || st.Delivery != "never" {
		t.Errorf("new thread C fresh ID polluted by A overflow: %+v", st)
	}
	// F4 conflict resolution (see F4 evidence): a client wq- timestamp never proves
	// never on an overflowed thread. Unknown stays absent; new enqueue on A still
	// works idempotently and server queue/receipts prove the real state.
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidA, Item: f3WqID(freshMs, "a-new")}); st.Error != "" || st.Delivery != "absent" {
		t.Errorf("overflowed thread A unknown post-floor wq- ID must be absent, not never: %+v", st)
	}
	aFresh := f3WqID(freshMs, "a-new-server-evidence")
	if enq := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: aFresh, Text: "F3保留目标：溢出线程新消息用服务端证据核实"}); enq.Error != "" {
		t.Fatalf("new enqueue on overflowed thread A must stay usable: %+v", enq)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidA, Item: aFresh}); st.Error != "" || st.Delivery != "waiting" {
		t.Errorf("real enqueue on overflowed thread A must be proven by server queue (waiting): %+v", st)
	}
	if enq2 := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: aFresh, Text: "F3保留目标：溢出线程新消息用服务端证据核实"}); enq2.Error != "" {
		t.Errorf("idempotent retry on overflowed thread A failed: %+v", enq2)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidA, Item: "evict-a-000"}); st.Error != "" || st.Delivery != "absent" {
		t.Errorf("evicted old ID must stay absent, got: %+v", st)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidA, Item: f3WqID(oldMs, "late-old")}); st.Error != "" || st.Delivery != "absent" {
		t.Errorf("pre-floor old ID must stay absent, got: %+v", st)
	}

	// Restart from disk: boundaries must persist.
	s.Wait()
	st2, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := New(st2, s.run)
	if st := s2.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidB, Item: f3WqID(freshMs, "b-new-after-restart")}); st.Error != "" || st.Delivery != "never" {
		t.Errorf("after restart unrelated thread B fresh ID should be never: %+v", st)
	}
	if st := s2.call(rpc.Request{Op: "queueStatus", Project: pA, Thread: tidA, Item: "evict-a-000"}); st.Error != "" || st.Delivery != "absent" {
		t.Errorf("after restart evicted ID must stay absent: %+v", st)
	}

	// Same ID cross-project ownership is still refused even if unretained locally.
	out := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: "cross-owned-id", Text: "原文一", RequestID: "f3-own-1"})
	if out.Error != "" {
		t.Fatalf("enqueue cross-owned-id failed: %+v", out)
	}
	pB, err := s.store.Create("f3-project-b", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tidP2 := s.startForTest(t, pB, "pi", "firstP2")
	f.set(s.thread(tidP2).Pane, harness.Observation{Program: "idle", ProgramAt: 5}, ">")
	s.settle()
	if out := s.call(rpc.Request{Op: "enqueue", Project: pB, Thread: tidP2, Item: "cross-owned-id", Text: "跨项目抢ID", RequestID: "f3-own-2"}); out.Error == "" {
		t.Errorf("cross-project same ID must be rejected: %+v", out)
	}
	// Same text with different IDs stays independent (no text dedup).
	if out := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: "same-text-1", Text: "同文不同ID", RequestID: "f3-st1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: "same-text-2", Text: "同文不同ID", RequestID: "f3-st2"}); out.Error != "" {
		t.Fatal(out)
	}
	ids := map[string]bool{}
	for _, q := range s.thread(tidA).Queue {
		ids[q.ID] = true
	}
	if !ids["same-text-1"] || !ids["same-text-2"] {
		t.Errorf("same text different IDs merged: %+v", ids)
	}
}

// P1-3: global lock must not span slow Send/Interrupt/Start IO.
func TestF3GlobalQueueLockNotHeldAcrossSlowIO(t *testing.T) {
	t.Run("steer-send-barrier", func(t *testing.T) {
		f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
		s, pA := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
		tidA := s.startForTest(t, pA, "pi", "initA")
		f.set(s.thread(tidA).Pane, harness.Observation{Program: "idle", ProgramAt: 1}, ">")
		s.settle()
		tidB := s.startForTest(t, pA, "pi", "initB")
		f.set(s.thread(tidB).Pane, harness.Observation{Program: "idle", ProgramAt: 3}, ">")
		s.settle()
		pB, err := s.store.Create("f3-other-project", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		tidC := s.startForTest(t, pB, "pi", "initC")
		f.set(s.thread(tidC).Pane, harness.Observation{Program: "idle", ProgramAt: 5}, ">")
		s.settle()

		// Keep B and C busy so seeded items stay queued (not auto-delivered).
		f3SetWorking(t, s, f, tidB, 4)
		f3SetWorking(t, s, f, tidC, 6)
		// Pre-populate editable and discardable items on B and cross-project C.
		for _, x := range []struct{ p, th, id string }{
			{pA, tidB, "b-edit"}, {pA, tidB, "b-drop"}, {pB, tidC, "c-edit"}, {pB, tidC, "c-drop"},
		} {
			if out := s.call(rpc.Request{Op: "enqueue", Project: x.p, Thread: x.th, Item: x.id, Text: "初始" + x.id}); out.Error != "" {
				t.Fatalf("seed %s: %+v", x.id, out)
			}
		}
		f3SetWorking(t, s, f, tidA, 10)

		origSend := s.run.Send
		var once sync.Once
		started := make(chan struct{})
		releaseA := make(chan struct{})
		s.run.Send = func(h, text string) error {
			if strings.Contains(text, "F3-BARRIER-A-SLOW") {
				once.Do(func() { close(started) })
				<-releaseA
			}
			return origSend(h, text)
		}
		defer func() {
			s.Wait()
			s.run.Send = origSend
		}()

		steerDone := make(chan rpc.Response, 1)
		go func() {
			steerDone <- s.call(rpc.Request{Op: "steer", Project: pA, Thread: tidA, Item: "a-slow-steer", Text: "F3-BARRIER-A-SLOW 插话", RequestID: "f3-slow-steer"})
		}()
		<-started

		type opRes struct {
			name string
			err  string
		}
		ops := []struct {
			name string
			req  rpc.Request
		}{
			{"B enqueue", rpc.Request{Op: "enqueue", Project: pA, Thread: tidB, Item: "b-enq-during-a", Text: "B 入队"}},
			{"B edit", rpc.Request{Op: "editQueued", Project: pA, Thread: tidB, Item: "b-edit", Text: "B 改过"}},
			{"B discard", rpc.Request{Op: "discard", Project: pA, Thread: tidB, Item: "b-drop"}},
			{"C enqueue", rpc.Request{Op: "enqueue", Project: pB, Thread: tidC, Item: "c-enq-during-a", Text: "C 入队"}},
			{"C edit", rpc.Request{Op: "editQueued", Project: pB, Thread: tidC, Item: "c-edit", Text: "C 改过"}},
			{"C discard", rpc.Request{Op: "discard", Project: pB, Thread: tidC, Item: "c-drop"}},
		}
		resCh := make(chan opRes, len(ops))
		for _, op := range ops {
			go func(name string, req rpc.Request) {
				out := s.call(req)
				resCh <- opRes{name, out.Error}
			}(op.name, op.req)
		}

		got := map[string]string{}
		deadline := time.After(600 * time.Millisecond)
	loopGot:
		for range ops {
			select {
			case r := <-resCh:
				got[r.name] = r.err
			case <-deadline:
				break loopGot
			}
		}
		// Verify mutations committed BEFORE releasing A.
		var foundBBeforeRelease bool
		for _, q := range s.thread(tidB).Queue {
			if q.ID == "b-enq-during-a" {
				foundBBeforeRelease = true
			}
		}
		if len(got) == len(ops) && !foundBBeforeRelease {
			t.Errorf("B enqueue not committed while A still blocked")
		}
		// Always release A and drain so nothing leaks or races after the test.
		close(releaseA)
		<-steerDone
		for i := len(got); i < len(ops); i++ {
			<-resCh
		}
		if len(got) != len(ops) {
			t.Errorf("unrelated thread/project queue ops blocked on A slow Send: completed=%d/%d (map=%v)", len(got), len(ops), got)
		}
		for k, e := range got {
			if e != "" {
				t.Errorf("%s returned error: %s", k, e)
			}
		}
		// Verify mutations actually committed while A was still blocked (checked on stored state).
		var foundBNew, foundCNew bool
		for _, q := range s.thread(tidB).Queue {
			if q.ID == "b-enq-during-a" {
				foundBNew = true
			}
		}
		for _, q := range s.thread(tidC).Queue {
			if q.ID == "c-enq-during-a" {
				foundCNew = true
			}
		}
		if !foundBNew || !foundCNew {
			t.Errorf("B/C enqueues not committed: foundB=%v foundC=%v", foundBNew, foundCNew)
		}
	})

	t.Run("revive-start-and-interrupt-barriers", func(t *testing.T) {
		for _, mode := range []string{"start", "interrupt"} {
			t.Run(mode, func(t *testing.T) {
				f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
				s, pA := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
				tidA := s.startForTest(t, pA, "pi", "initA")
				f.set(s.thread(tidA).Pane, harness.Observation{Program: "idle", ProgramAt: 1}, ">")
				s.settle()
				tidB := s.startForTest(t, pA, "pi", "initB")
				f.set(s.thread(tidB).Pane, harness.Observation{Program: "idle", ProgramAt: 3}, ">")
				s.settle()
				f3SetWorking(t, s, f, tidB, 4)
				if out := s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidB, Item: "b-ed-idle", Text: "B 待改"}); out.Error != "" {
					t.Fatal(out)
				}

				origStart, origInterrupt := s.run.Start, s.run.Interrupt
				releaseA := make(chan struct{})
				started := make(chan struct{})
				var once, releaseOnce sync.Once
				if mode == "start" {
					s.run.Start = func(spec harness.Spec) (string, error) {
						if spec.Resume != "" {
							once.Do(func() { close(started) })
							<-releaseA
						}
						return origStart(spec)
					}
				} else {
					s.run.Interrupt = func(h string) error {
						once.Do(func() { close(started) })
						<-releaseA
						return origInterrupt(h)
					}
				}
				defer func() {
					releaseOnce.Do(func() { close(releaseA) })
					s.Wait()
					s.run.Start, s.run.Interrupt = origStart, origInterrupt
				}()

				blockDone := make(chan rpc.Response, 1)
				if mode == "start" {
					s.run.Messages = func(_, _, _, session string, _ string) (harness.Page, error) {
						return harness.Page{Messages: []harness.Message{{Role: "user", Text: session}}}, nil
					}
					s.store.ChangeThread(tidA, func(t *projects.Thread) error { t.Record = "rec-f3-barrier"; return nil })
					f3SetIdle(t, s, f, tidA, 6)
					f.set(s.thread(tidA).Pane, harness.Observation{Ended: true}, ">")
					s.settle()
					go func() {
						blockDone <- s.call(rpc.Request{Op: "enqueue", Project: pA, Thread: tidA, Item: "a-revive-id", Text: "A 恢复入队"})
					}()
				} else {
					f3SetWorking(t, s, f, tidA, 10)
					go func() {
						blockDone <- s.call(rpc.Request{Op: "stop", Project: pA, Thread: tidA})
					}()
				}
				<-started

				quick := make(chan rpc.Response, 1)
				go func() {
					quick <- s.call(rpc.Request{Op: "editQueued", Project: pA, Thread: tidB, Item: "b-ed-idle", Text: "B 在 A 慢 IO 时修改"})
				}()
				select {
				case out := <-quick:
					if out.Error != "" {
						t.Errorf("B edit failed while A blocked: %+v", out)
					}
				case <-time.After(500 * time.Millisecond):
					t.Errorf("B edit blocked by unrelated A slow %s IO", mode)
				}
				releaseOnce.Do(func() { close(releaseA) })
				<-blockDone
			})
		}
	})
}

// P1-4: revive on unreadable/empty/unknown/mismatched session must not wipe
// Record/Briefs or start a blank session; recovers once after record readable.
func TestF3ReviveSessionIdentityAndRecoverOnce(t *testing.T) {
	runCase := func(t *testing.T, isWorker bool) {
		f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
		s, p := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
		var tid string
		if isWorker {
			out := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Model: "model-f3-fixed", Title: "F3 Worker", Text: "initW"})
			if out.Error != "" || out.ID == "" {
				t.Fatal(out)
			}
			tid = out.ID
		} else {
			tid = s.startForTest(t, p, "pi", "initM")
		}
		rec := "11111111-2222-4333-8444-555555555555"
		f.pages[rec] = []harness.Message{{Role: "user", Text: "earlier context"}}
		s.store.ChangeThread(tid, func(th *projects.Thread) error {
			th.Record, th.Model, th.Briefs = rec, "model-f3-fixed", []string{"brief-token"}
			return nil
		})
		f3SetIdle(t, s, f, tid, 2)
		f3SetWorking(t, s, f, tid, 5)
		if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "f3-q-keep", Text: "保留队列标记F3Q", RequestID: "f3-qk"}); out.Error != "" {
			t.Fatal(out)
		}
		f.set(s.thread(tid).Pane, harness.Observation{Ended: true}, ">")
		s.settle()
		if st := s.view(tid).State; st != "ended" {
			t.Fatalf("want ended, got %s", st)
		}

		origMsg := s.run.Messages
		t.Cleanup(func() {
			s.Wait()
			s.run.Messages = origMsg
		})
		specsBefore := len(f.specs)

		// 1. Temporary Messages read error: must refuse, no new process, keep Record/Briefs/queue.
		s.run.Messages = func(_, _, _, session string, _ string) (harness.Page, error) {
			return harness.Page{}, errors.New("temporary session file read error")
		}
		out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "f3-new-during-err", Text: "暂不可读续发"})
		if out.Error == "" || len(f.specs) != specsBefore {
			t.Errorf("unreadable session triggered revive: out=%+v specsDelta=%d", out, len(f.specs)-specsBefore)
		}
		if th := s.thread(tid); th.Record != rec || len(th.Briefs) != 1 || len(th.Queue) != 1 {
			t.Errorf("unreadable session altered context/queue: rec=%q briefs=%v qlen=%d", th.Record, th.Briefs, len(th.Queue))
		}

		// 2. Empty session record: must refuse.
		s.run.Messages = func(_, _, _, _ string, _ string) (harness.Page, error) {
			return harness.Page{}, nil
		}
		out = s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "f3-empty-rec", Text: "空记录续发"})
		if out.Error == "" || len(f.specs) != specsBefore || s.thread(tid).Record != rec {
			t.Errorf("empty session triggered fresh revive: out=%+v", out)
		}

		// 3. Mismatched session record (IDs belong to another session): must refuse.
		s.run.Messages = func(_, _, _, _ string, _ string) (harness.Page, error) {
			return harness.Page{Messages: []harness.Message{{ID: "99999999-9999-4999-8999-999999999999:10:0", Role: "user", Text: "other session"}}}, nil
		}
		out = s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "f3-mismatch-rec", Text: "错配记录续发"})
		if out.Error == "" || len(f.specs) != specsBefore || s.thread(tid).Record != rec {
			t.Errorf("mismatched session triggered revive: out=%+v", out)
		}
		// 4. Record becomes readable again: revives once on same thread/model/session.
		f.pages[rec] = []harness.Message{{ID: rec + ":1:0", Role: "user", Text: "earlier context"}}
		s.run.Messages = func(_, _, _, session string, _ string) (harness.Page, error) {
			if session != rec {
				return harness.Page{}, errors.New("unexpected session " + session)
			}
			return harness.Page{Messages: f.pages[rec]}, nil
		}
		// Use explicit resumeQueue (also covers resume of queued item on ended thread).
		res := s.call(rpc.Request{Op: "resumeQueue", Project: p, Thread: tid, RequestID: "f3-resume-ok"})
		if res.Error != "" || len(f.specs) != specsBefore+1 {
			t.Fatalf("recoverable resume failed or count wrong: res=%+v specsDelta=%d", res, len(f.specs)-specsBefore)
		}
		th := s.thread(tid)
		lastSpec := f.specs[len(f.specs)-1]
		if lastSpec.Resume != rec || lastSpec.Model != "model-f3-fixed" || th.Record != rec || len(th.Briefs) != 1 || th.ID != tid {
			t.Fatalf("resumed thread lost identity: spec=%+v th.Record=%q model=%q briefs=%v", lastSpec, th.Record, th.Model, th.Briefs)
		}
		// Retrying same enqueue ID must not revive a second time.
		out2 := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "f3-q-keep", Text: "保留队列标记F3Q", RequestID: "f3-qk-retry"})
		if out2.Error != "" || len(f.specs) != specsBefore+1 {
			t.Fatalf("retry after revive re-started thread: out=%+v specs=%d", out2, len(f.specs)-specsBefore)
		}
		f3SetIdle(t, s, f, tid, 50)
		for range 3 {
			s.settle()
		}
		if got := strings.Count(f.history(), "保留队列标记F3Q"); got != 1 {
			t.Errorf("queued item delivered %d times after recovery, want 1; history=%s", got, f.history())
		}
		s.Wait()
		s.run.Messages = origMsg
	}
	t.Run("main", func(t *testing.T) { runCase(t, false) })
	t.Run("worker", func(t *testing.T) { runCase(t, true) })
}

func TestF3UnknownSessionIdentityNoAutoRevive(t *testing.T) {
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s, p := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
	tid := s.startForTest(t, p, "pi", "initA")
	f3SetIdle(t, s, f, tid, 2)
	f3SetWorking(t, s, f, tid, 5)
	s.call(rpc.Request{Op: "enqueue", Project: p, Thread: tid, Item: "q-no-rec", Text: "身份未知队列项标记", RequestID: "f3-unk1"})
	s.store.ChangeThread(tid, func(th *projects.Thread) error { th.Record = ""; return nil })
	specsBefore := len(f.specs)
	f.set(s.thread(tid).Pane, harness.Observation{Ended: true}, ">")
	s.settle()
	time.Sleep(time.Duration(recoverSettleMS+80) * time.Millisecond)
	s.settle()
	if len(f.specs) != specsBefore || strings.Contains(f.history(), "身份未知队列项标记") {
		t.Errorf("unknown session identity auto-started and/or delivered: specsDelta=%d hist=%q", len(f.specs)-specsBefore, f.history())
	}
	if th := s.thread(tid); len(th.Queue) != 1 || th.Queue[0].ID != "q-no-rec" {
		t.Errorf("queue not preserved on unknown session identity: %+v", th.Queue)
	}
}

// New worker first brief with unconfirmed identity: zero delivery and no false
// revive; once identity becomes trustworthy original item delivers once.
func TestF3FirstBriefUnknownIdentityZeroThenSingleDelivery(t *testing.T) {
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s, p := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
	out := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Title: "New Worker Brief", Text: "FIRST_BRIEF_UNIQUE_MARK"})
	if out.Error != "" || out.ID == "" {
		t.Fatal(out)
	}
	tid := out.ID
	specsBefore := len(f.specs)
	// Simulate unconfirmed identity (Unclear) before brief delivery (past the
	// brand-new startup grace window so judge reports unknown).
	pane := s.thread(tid).Pane
	s.store.ChangeThread(tid, func(th *projects.Thread) error {
		th.CreatedAt = time.Now().Add(-30 * time.Second).UnixMilli()
		return nil
	})
	f.set(pane, harness.Observation{Unclear: true}, ">")
	s.settle()
	if st := s.view(tid).State; st != "unknown" {
		t.Fatalf("want unknown under Unclear, got %s", st)
	}
	if strings.Contains(f.history(), "FIRST_BRIEF_UNIQUE_MARK") || len(f.specs) != specsBefore {
		t.Fatalf("unknown identity brief was delivered or revived: hist=%q specs=%d", f.history(), len(f.specs))
	}
	// Identity becomes trustworthy: brief delivers once, no extra Start.
	f.set(pane, harness.Observation{Program: "idle", ProgramAt: 10}, ">")
	s.settle()
	for range 4 {
		s.settle()
	}
	if got := strings.Count(f.history(), "FIRST_BRIEF_UNIQUE_MARK"); got != 1 {
		t.Errorf("first brief delivered %d times after identity trusted: hist=%q", got, f.history())
	}
	if len(f.specs) != specsBefore {
		t.Errorf("false revive during brief recovery: specs %d -> %d", specsBefore, len(f.specs))
	}
}

// P1-5: manual Stop on A is never cleared by project hold/resume (any order,
// restart, concurrency, failure rollback, unknown/uncertain not dragged).
func TestF3ProjectHoldResumePreservesManualStopPause(t *testing.T) {
	newTwoThread := func(t *testing.T, path string) (*Server, *fakeRun, string, string, string) {
		f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
		s, p := newF3StoreServer(t, path, f)
		idA := s.startForTest(t, p, "pi", "initA")
		f.set(s.thread(idA).Pane, harness.Observation{Program: "idle", ProgramAt: 1}, ">")
		s.settle()
		idB := s.threadStartWorkerF3(t, p)
		f.set(s.thread(idB).Pane, harness.Observation{Program: "idle", ProgramAt: 2}, ">")
		s.settle()
		return s, f, p, idA, idB
	}
	queueAB := func(t *testing.T, s *Server, f *fakeRun, p, idA, idB string) {
		f3SetWorking(t, s, f, idA, 10)
		f3SetWorking(t, s, f, idB, 11)
		s.call(rpc.Request{Op: "enqueue", Project: p, Thread: idA, Item: "a-pause-1", Text: "A暂停队列项一", RequestID: "f3-pa1"})
		s.call(rpc.Request{Op: "enqueue", Project: p, Thread: idA, Item: "a-pause-2", Text: "A暂停队列项二", RequestID: "f3-pa2"})
		s.call(rpc.Request{Op: "enqueue", Project: p, Thread: idB, Item: "b-proj-1", Text: "B项目暂停项一", RequestID: "f3-pb1"})
	}

	t.Run("manual-stop-then-hold-resume-and-restart", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "projects.json")
		s, f, p, idA, idB := newTwoThread(t, path)
		queueAB(t, s, f, p, idA, idB)
		if out := s.call(rpc.Request{Op: "stop", Project: p, Thread: idA}); out.Error != "" {
			t.Fatal(out)
		}
		f3SetIdle(t, s, f, idA, 20)
		if out := s.call(rpc.Request{Op: "hold", Project: p}); out.Error != "" {
			t.Fatal(out)
		}
		f3SetIdle(t, s, f, idB, 21)
		if out := s.call(rpc.Request{Op: "resume", Project: p}); out.Error != "" {
			t.Fatal(out)
		}
		for range 4 {
			s.settle()
		}
		if !s.thread(idA).QueuePaused || strings.Contains(f.history(), "A暂停队列项") {
			t.Errorf("project resume cleared A manual stop pause or delivered A: paused=%v hist=%q", s.thread(idA).QueuePaused, f.history())
		}
		// B was only project-paused -> must resume and receive b-proj-1 once.
		if strings.Count(f.history(), "B项目暂停项一") != 1 {
			t.Errorf("project-only paused B did not resume normally: hist=%q", f.history())
		}
		// Restart from disk and repeat hold/resume.
		s.Wait()
		st2, err := projects.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s2 := New(st2, s.run)
		s2.call(rpc.Request{Op: "hold", Project: p})
		s2.call(rpc.Request{Op: "resume", Project: p})
		for range 3 {
			s2.settle()
		}
		if !s2.thread(idA).QueuePaused || strings.Contains(f.history(), "A暂停队列项") {
			t.Errorf("after restart project hold/resume cleared manual pause: %+v", s2.thread(idA))
		}
		// Explicit continue on A delivers A's two items once in order.
		s2.call(rpc.Request{Op: "resumeQueue", Project: p, Thread: idA, RequestID: "f3-resumeA"})
		f3SetIdle(t, s2, f, idA, 40)
		for range 4 {
			s2.settle()
		}
		h := f.history()
		if strings.Count(h, "A暂停队列项一") != 1 || strings.Count(h, "A暂停队列项二") != 1 || strings.Index(h, "A暂停队列项一") > strings.Index(h, "A暂停队列项二") {
			t.Errorf("A explicit resume order/count wrong: %q", h)
		}
	})

	t.Run("hold-then-manual-stop-and-concurrent", func(t *testing.T) {
		s, f, p, idA, idB := newTwoThread(t, filepath.Join(t.TempDir(), "projects.json"))
		queueAB(t, s, f, p, idA, idB)
		if out := s.call(rpc.Request{Op: "hold", Project: p}); out.Error != "" {
			t.Fatal(out)
		}
		// Manual stop on A while project already held.
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); s.call(rpc.Request{Op: "stop", Project: p, Thread: idA}) }()
		wg.Wait()
		if out := s.call(rpc.Request{Op: "resume", Project: p}); out.Error != "" {
			t.Fatal(out)
		}
		f3SetIdle(t, s, f, idA, 30)
		f3SetIdle(t, s, f, idB, 31)
		for range 3 {
			s.settle()
		}
		if !s.thread(idA).QueuePaused || strings.Contains(f.history(), "A暂停队列项") {
			t.Errorf("hold->manualStop->resume unpaused A: paused=%v hist=%q", s.thread(idA).QueuePaused, f.history())
		}
		if strings.Count(f.history(), "B项目暂停项一") != 1 {
			t.Errorf("B not resumed after hold->resume: %q", f.history())
		}
	})

	t.Run("interrupt-failure-rollback-and-uncertain-not-dragged", func(t *testing.T) {
		s, f, p, idA, idB := newTwoThread(t, filepath.Join(t.TempDir(), "projects.json"))
		queueAB(t, s, f, p, idA, idB)
		// Pre-pause queue manually via stop on A with working state (Interrupt succeeds).
		s.call(rpc.Request{Op: "stop", Project: p, Thread: idA})
		pausedBefore := s.thread(idA).QueuePaused
		// Inject Interrupt failure on a second stop with source changes: rollback must restore prior flags.
		origInt := s.run.Interrupt
		s.run.Interrupt = func(h string) error { return errors.New("interrupt transport failed") }
		_ = s.call(rpc.Request{Op: "stop", Project: p, Thread: idA})
		s.run.Interrupt = origInt
		if s.thread(idA).QueuePaused != pausedBefore || !s.thread(idA).QueuePaused {
			t.Errorf("failed stop rollback changed pause state: %+v", s.thread(idA))
		}
		// Mark B's queued item uncertain and make A unknown: resumeQueue/hold-resume must not deliver uncertain/unknown.
		s.store.ChangeThread(idB, func(th *projects.Thread) error {
			if len(th.Queue) > 0 {
				th.Queue[0].State = "uncertain"
			}
			return nil
		})
		s.call(rpc.Request{Op: "resume", Project: p})
		f.set(s.thread(idB).Pane, harness.Observation{Program: "idle", ProgramAt: 35}, ">")
		s.settle()
		if strings.Contains(f.history(), "B项目暂停项一") {
			t.Errorf("uncertain item was dragged into delivery by resume: %q", f.history())
		}
	})
}

func (s *Server) threadStartWorkerF3(t *testing.T, p string) string {
	out := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Title: "F3 Worker B", Text: "initWB"})
	if out.Error != "" || out.ID == "" {
		t.Fatal(out)
	}
	return out.ID
}

// P1-1 explicit v5 upgrade floor boundary + cross-thread isolation after reopen.
func TestF3V5UpgradeFloorBoundaryAndLateIDs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.json")
	// Hand-craft a v5 store JSON with two threads and one pre-upgrade queue.
	v5 := `{"Version":5,"Projects":[{"ID":"pv5","Name":"v5","Root":"` + t.TempDir() + `","PrimaryID":"tA","ProjectThreads":[{"ID":"tA","Agent":"pi","CreatedAt":1},{"ID":"tB","Agent":"pi","CreatedAt":1}]}]}`
	if err := os.WriteFile(path, []byte(v5), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s := New(store, f.runner())
	beforeFloor := time.Now().Add(-time.Hour).UnixMilli()
	afterFloor := time.Now().Add(15 * time.Minute).UnixMilli()

	// Pre-floor / old timestamp ID on upgraded tA: absent (cannot prove never).
	if st := s.call(rpc.Request{Op: "queueStatus", Project: "pv5", Thread: "tA", Item: f3WqID(beforeFloor, "pre-v5")}); st.Delivery != "absent" {
		t.Errorf("v5 pre-floor ID should be absent, got %+v", st)
	}
	// Non-timestamp old ID on upgraded tA: absent.
	if st := s.call(rpc.Request{Op: "queueStatus", Project: "pv5", Thread: "tA", Item: "legacy-id-xyz"}); st.Delivery != "absent" {
		t.Errorf("v5 non-timestamp unknown ID should be absent, got %+v", st)
	}
	// F4 conflict resolution: upgraded tA lacks complete history, so even a post-floor
	// wq- ID is conservatively absent; server-side enqueue/status proves real state.
	postID := f3WqID(afterFloor, "post-v5")
	if st := s.call(rpc.Request{Op: "queueStatus", Project: "pv5", Thread: "tA", Item: postID}); st.Delivery != "absent" {
		t.Errorf("v5 incomplete-history unknown post-floor ID must be absent, got %+v", st)
	}
	pv5p := s.project("pv5")
	tAv := s.thread("tA")
	if _, _, err := s.appendQueued(pv5p, tAv, postID, "v5线程可信服务端入队证据", "user", false); err != nil {
		t.Fatalf("v5 incomplete thread new appendQueued failed: %+v", err)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: "pv5", Thread: "tA", Item: postID}); st.Delivery != "waiting" {
		t.Errorf("v5 real enqueued item must report server waiting, got %+v", st)
	}
	// Sibling thread tB was never upgraded/pruned individually? Both v5 threads got floor; a fresh v6-style thread tNew created later is complete:
	s.store.ChangeThread("tB", func(th *projects.Thread) error {
		th.ReceiptsOverflow = false
		th.ReceiptsFloorAt = 0
		return nil
	})
	if st := s.call(rpc.Request{Op: "queueStatus", Project: "pv5", Thread: "tB", Item: "any-new-id-on-b"}); st.Delivery != "never" {
		t.Errorf("tB clean history polluted by tA v5 floor: %+v", st)
	}
}

// P1-3 cross-target concurrent same-ID: exactly one owner in durable state, loser
// refused without appending, and the winner delivers at most once.
func TestF3ConcurrentCrossTargetSameIDSingleOwner(t *testing.T) {
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s, pA := newF3StoreServer(t, filepath.Join(t.TempDir(), "projects.json"), f)
	idA := s.startForTest(t, pA, "pi", "initA")
	f.set(s.thread(idA).Pane, harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	pB, err := s.store.Create("f3-second", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idB := s.startForTest(t, pB, "pi", "initB")
	f.set(s.thread(idB).Pane, harness.Observation{Program: "idle", ProgramAt: 2}, ">")
	s.settle()

	var wg sync.WaitGroup
	var okA, okB, foreignReject int32
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		targetP, targetT, flag := pA, idA, &okA
		if i%2 == 1 {
			targetP, targetT, flag = pB, idB, &okB
		}
		wg.Add(1)
		go func(p, th string, out *int32) {
			defer wg.Done()
			r := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: th, Item: "race-same-cross-id", Text: "跨目标同ID竞争标记", RequestID: "f3-race"})
			mu.Lock()
			defer mu.Unlock()
			if r.Error == "" {
				*out++
			} else if strings.Contains(r.Error, "其他项目") {
				foreignReject++
			}
		}(targetP, targetT, flag)
	}
	wg.Wait()
	owners := 0
	for _, thID := range []string{idA, idB} {
		for _, q := range s.thread(thID).Queue {
			if q.ID == "race-same-cross-id" {
				owners++
			}
		}
	}
	if owners != 1 || (okA == 0 && okB == 0) {
		t.Errorf("cross-target same ID produced owners=%d (okA=%d okB=%d foreignReject=%d)", owners, okA, okB, foreignReject)
	}
	s.settle()
	s.Wait()
	if strings.Count(f.history(), "跨目标同ID竞争标记") != 1 {
		t.Errorf("cross-target winner delivered !=1 times: %q", f.history())
	}
}

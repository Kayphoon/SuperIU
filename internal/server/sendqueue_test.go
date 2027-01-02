package server

import (
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func workingMain(t *testing.T) (*Server, *fakeRun, string, string) {
	t.Helper()
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "pi", "first")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("first delivery = %q", got)
	}
	f.set("pane-pi", harness.Observation{Program: "working", ProgramAt: 2}, ">")
	s.settle()
	if v := s.view(id); v.State != "working" {
		t.Fatalf("want working, got %+v", v)
	}
	return s, f, p, id
}

func TestSendQueueEnqueueEditDiscardDedupAndOrder(t *testing.T) {
	s, f, p, id := workingMain(t)
	sentBefore := len(f.specs)

	q := func(item, text, req string) rpc.Response {
		return s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: item, Text: text, RequestID: req})
	}
	if out := q("m1", "one", "r1"); out.Error != "" || out.ID != "m1" || out.Delivery != "waiting" {
		t.Fatalf("enqueue m1 = %+v", out)
	}
	if out := q("m2", "two", "r2"); out.Error != "" || out.ID != "m2" {
		t.Fatalf("enqueue m2 = %+v", out)
	}
	if out := q("m3", "three", "r3"); out.Error != "" || out.ID != "m3" {
		t.Fatalf("enqueue m3 = %+v", out)
	}
	// Same request ID (lost answer retry) and same item ID must not duplicate.
	if out := q("m1", "one", "r1"); out.Error != "" || out.ID != "m1" {
		t.Fatalf("repeat request = %+v", out)
	}
	if out := q("m1", "one", "r-other"); out.Error != "" || out.ID != "m1" {
		t.Fatalf("repeat item = %+v", out)
	}
	live := s.snapshot().Live[id]
	if len(live.Queue) != 3 || live.Queue[0].Text != "one" || live.Queue[1].Text != "two" || live.Queue[2].Text != "three" {
		t.Fatalf("queue order = %+v", live.Queue)
	}

	// Edit keeps the order and state; discard removes only its item.
	if out := s.call(rpc.Request{Op: "editQueued", Project: p, Thread: id, Item: "m2", Text: "two-edited"}); out.Error != "" {
		t.Fatalf("editQueued = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "discard", Project: p, Thread: id, Item: "m3", RequestID: "rd3"}); out.Error != "" {
		t.Fatalf("discard = %+v", out)
	}
	live = s.snapshot().Live[id]
	if len(live.Queue) != 2 || live.Queue[0].Text != "one" || live.Queue[1].Text != "two-edited" {
		t.Fatalf("queue after edit/discard = %+v", live.Queue)
	}
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("working thread typed while queueing: %q", got)
	}

	// A retry after a restart reuses the durable item ID without duplicating.
	again := New(s.store, f.runner())
	out := again.once(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m1", Text: "one", RequestID: "r1", Retry: true, Cursor: "old:1"})
	if out.Error != "" || out.ID != "m1" || out.Delivery != "waiting" {
		t.Fatalf("restart retry = %+v", out)
	}
	if live := again.snapshot().Live[id]; len(live.Queue) != 2 {
		t.Fatalf("restart retry duplicated queue item: %+v", live.Queue)
	}

	// Delivering in order removes each item only after Send succeeds.
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 3}, ">")
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:one,pane-pi:two-edited" {
		t.Fatalf("delivery order = %q", got)
	}
	if items := s.thread(id).Queue; len(items) != 0 {
		t.Fatalf("queue not drained: %+v", items)
	}
	if len(f.specs) != sentBefore {
		t.Fatalf("queue started another thread: specs %d -> %d", sentBefore, len(f.specs))
	}
}

func TestSendQueueStopPausesAndResumeContinues(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "q1", Text: "queued one", RequestID: "rq1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "q2", Text: "queued two", RequestID: "rq2"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "stop", Project: p, Thread: id, RequestID: "rs1"}); out.Error != "" {
		t.Fatalf("stop = %+v", out)
	}
	if !s.thread(id).QueuePaused {
		t.Fatal("stop did not pause pending queue")
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 4}, ">")
	s.settle()
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("stop silently delivered next message: %q", got)
	}
	if out := s.call(rpc.Request{Op: "resumeQueue", Project: p, Thread: id, RequestID: "rr1"}); out.Error != "" {
		t.Fatalf("resumeQueue = %+v", out)
	}
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:queued one,pane-pi:queued two" {
		t.Fatalf("resume order = %q", got)
	}
}

func TestSendQueueSteerNativeAndRefusesChoice(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "old", Text: "later", RequestID: "rold"}); out.Error != "" {
		t.Fatal(out)
	}
	specsBefore := len(f.specs)
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "interject", RequestID: "rsteer"}); out.Error != "" || out.ID != "urgent" {
		t.Fatalf("steer = %+v", out)
	}
	f.Lock()
	for _, k := range f.keys {
		if k == "interrupt pane-pi" {
			f.Unlock()
			t.Fatalf("native steer interrupted current turn: %+v", f.keys)
		}
	}
	f.Unlock()
	live := s.snapshot().Live[id]
	if len(live.Queue) != 1 || live.Queue[0].ID != "old" || live.QueuePaused {
		t.Fatalf("steer queue = %+v paused=%v", live.Queue, live.QueuePaused)
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:interject" {
		t.Fatalf("native steer did not reach current turn: %q", got)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 5}, ">")
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:interject,pane-pi:later" {
		t.Fatalf("steer order = %q", got)
	}
	if len(f.specs) != specsBefore {
		t.Fatal("steer started another thread")
	}

	// A choice dialog must never be answered by steer/enqueue text.
	f.set("pane-pi", harness.Observation{Program: "blocked", ProgramAt: 6, Turn: harness.Turn{State: "working", Asks: true, Pending: true}}, "Keep it?\n\n❯ 1. Yes\n  2. No")
	s.settle()
	if v := s.view(id); v.State != "needs_you" {
		t.Fatalf("want needs_you, got %+v", v)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Text: "yes", RequestID: "rchoice"}); out.Error == "" {
		t.Fatalf("steer answered choice: %+v", out)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Text: "yes", RequestID: "rchoice2"}); out.Error == "" {
		t.Fatalf("enqueue answered choice: %+v", out)
	}
}

func TestSendQueueUncertainStaysUncertainOnEdit(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "u1", Text: "maybe", RequestID: "ru1"}); out.Error != "" {
		t.Fatal(out)
	}
	if err := s.setQueued(id, "u1", "uncertain"); err != nil {
		t.Fatal(err)
	}
	if out := s.call(rpc.Request{Op: "editQueued", Project: p, Thread: id, Item: "u1", Text: "maybe edited"}); out.Error != "" {
		t.Fatalf("editQueued = %+v", out)
	}
	items := s.thread(id).Queue
	if len(items) != 1 || items[0].State != "uncertain" || items[0].Text != "maybe edited" {
		t.Fatalf("uncertain edit = %+v", items)
	}
	// No automatic resend while uncertain.
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 7}, ">")
	s.settle()
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("uncertain message retried automatically: %q", got)
	}
}

var _ = projects.Outgoing{}

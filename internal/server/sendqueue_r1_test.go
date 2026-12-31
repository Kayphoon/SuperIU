package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// R1 regression: a delivered item is gone from Queue. Retrying the same
// logical ID after the response was lost must not enqueue or type it again.
func TestR1DeliveredItemRetryDoesNotDuplicate(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-delivered", Text: "一次", RequestID: "r1"}); out.Error != "" {
		t.Fatal(out)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 10}, ">")
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:一次" {
		t.Fatalf("initial delivery = %q", got)
	}
	// Verify reports the durable delivered receipt, not "not in queue".
	status := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "m-delivered"})
	if status.Error != "" || status.Delivery != "delivered" || status.Receipt == nil || status.Receipt.ID != "m-delivered" || status.Receipt.At == 0 {
		t.Fatalf("delivered receipt status = %+v", status)
	}
	// Retry the same ID after delivery with a new request ID (lost response).
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-delivered", Text: "一次", RequestID: "r2"}); out.Error != "" || out.Delivery != "delivered" || out.Receipt == nil {
		t.Fatalf("retry delivered enqueue = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: "m-delivered", RequestID: "r3"}); out.Error != "" || out.Delivery != "delivered" {
		t.Fatalf("retry delivered resend = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "m-delivered", Text: "一次", RequestID: "r3b"}); out.Error != "" || out.Delivery != "delivered" {
		t.Fatalf("retry delivered steer = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "discard", Project: p, Thread: id, Item: "m-delivered", RequestID: "r3c"}); out.Error != "" || out.Delivery != "delivered" {
		t.Fatalf("discard delivered outcome = %+v", out)
	}
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:一次" {
		t.Fatalf("retry duplicated delivery: %q", got)
	}
	th := s.thread(id)
	if receipt := th.QueueReceipt("m-delivered"); receipt == nil || receipt.State != "delivered" {
		t.Fatalf("receipt was overwritten: %+v", receipt)
	}
	// Same text, different ID is an independent request.
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-second", Text: "一次", RequestID: "r4"}); out.Error != "" {
		t.Fatal(out)
	}
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:一次,pane-pi:一次" {
		t.Fatalf("distinct id with same text = %q", got)
	}
}

// R1 regression: retry after daemon restart uses the durable record.
func TestR1DeliveredRetryAcrossRestartDoesNotDuplicate(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-restart", Text: "跨重启", RequestID: "rr1"}); out.Error != "" {
		t.Fatal(out)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 11}, ">")
	for range 3 {
		s.settle()
	}
	again := New(s.store, f.runner())
	out := again.once(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-restart", Text: "跨重启", RequestID: "rr2"})
	if out.Error != "" || out.Delivery != "delivered" {
		t.Fatalf("restart retry outcome = %+v", out)
	}
	for range 3 {
		again.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:跨重启" {
		t.Fatalf("restart retry duplicated delivery: %q", got)
	}
}

// R1 regression: discard is a terminal decision; retry must not resurrect it.
func TestR1DiscardedItemRetryDoesNotResurrect(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-discard", Text: "撤回", RequestID: "d1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "discard", Project: p, Thread: id, Item: "m-discard", RequestID: "d2"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "m-discard", Text: "撤回", RequestID: "d3"}); out.Error != "" || out.Delivery != "discarded" || out.Receipt == nil {
		t.Fatalf("retry discarded enqueue = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: "m-discard", RequestID: "d4"}); out.Error != "" || out.Delivery != "discarded" {
		t.Fatalf("retry discarded resend = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "m-discard", Text: "撤回", RequestID: "d5"}); out.Error != "" || out.Delivery != "discarded" {
		t.Fatalf("retry discarded steer = %+v", out)
	}
	if out := s.call(rpc.Request{Op: "editQueued", Project: p, Thread: id, Item: "m-discard", Text: "复活", RequestID: "d6"}); out.Error == "" {
		t.Fatalf("discarded edit succeeded: %+v", out)
	}
	if status := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "m-discard"}); status.Error != "" || status.Delivery != "discarded" {
		t.Fatalf("discarded status = %+v", status)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 12}, ">")
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("discarded item resurrected: %q", got)
	}
}

// R1 regression: a native-steer capable engine receives the interjection as
// same-thread input without an interrupt; older pending items stay intact.
func TestR1NativeSteerDoesNotInterruptAndKeepsPending(t *testing.T) {
	s, f, p, id := workingMain(t)
	for _, item := range []struct{ id, text string }{{"q1", "待发一"}, {"q2", "待发二"}} {
		if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: item.id, Text: item.text, RequestID: "e-" + item.id}); out.Error != "" {
			t.Fatal(out)
		}
	}
	specsBefore := len(f.specs)
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "插话", RequestID: "st1"}); out.Error != "" {
		t.Fatalf("native steer = %+v", out)
	}
	f.Lock()
	for _, k := range f.keys {
		if strings.HasPrefix(k, "interrupt ") {
			f.Unlock()
			t.Fatalf("native steer interrupted current turn: %v", f.keys)
		}
	}
	f.Unlock()
	live := s.snapshot().Live[id]
	if len(live.Queue) != 2 || live.Queue[0].ID != "q1" || live.Queue[1].ID != "q2" {
		t.Fatalf("pending queue reordered/lost: %+v", live.Queue)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 13}, ">")
	for range 6 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:插话,pane-pi:待发一,pane-pi:待发二" {
		t.Fatalf("native steer order = %q", got)
	}
	if len(f.specs) != specsBefore {
		t.Fatalf("steer started another thread: specs %d -> %d", specsBefore, len(f.specs))
	}
}

// R1 regression: engines without verified native steering require an explicit
// confirmation; without it nothing is interrupted or queued.
func TestR1InterruptSteerRequiresExplicitConfirmation(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "agy", "first")
	f.set("pane-agy", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	f.set("pane-agy", harness.Observation{Program: "working", ProgramAt: 2}, ">")
	s.settle()
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "old", Text: "旧待发", RequestID: "a1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "插话", RequestID: "s1"}); out.Error == "" {
		t.Fatalf("unconfirmed interrupt steer succeeded: %+v", out)
	}
	f.Lock()
	for _, k := range f.keys {
		if strings.HasPrefix(k, "interrupt ") {
			f.Unlock()
			t.Fatalf("unconfirmed steer interrupted: %v", f.keys)
		}
	}
	f.Unlock()
	if live := s.snapshot().Live[id]; len(live.Queue) != 1 || live.Queue[0].ID != "old" {
		t.Fatalf("unconfirmed steer changed queue: %+v", live.Queue)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "插话", RequestID: "s2", ConfirmInterrupt: true}); out.Error != "" {
		t.Fatalf("confirmed interrupt steer = %+v", out)
	}
	f.Lock()
	interrupts := 0
	for _, k := range f.keys {
		if k == "interrupt pane-agy" {
			interrupts++
		}
	}
	f.Unlock()
	if interrupts != 1 {
		t.Fatalf("interrupt count = %d, want 1", interrupts)
	}
	// Retrying the same confirmed steer after a lost response must not interrupt again.
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "插话", RequestID: "s3", ConfirmInterrupt: true}); out.Error != "" {
		t.Fatalf("retry confirmed steer = %+v", out)
	}
	f.Lock()
	interrupts = 0
	for _, k := range f.keys {
		if k == "interrupt pane-agy" {
			interrupts++
		}
	}
	f.Unlock()
	if interrupts != 1 {
		t.Fatalf("retry interrupted again: %d", interrupts)
	}
	live := s.snapshot().Live[id]
	if len(live.Queue) != 2 || live.Queue[0].ID != "urgent" || live.Queue[1].ID != "old" {
		t.Fatalf("confirmed steer queue = %+v", live.Queue)
	}
	// Pending items are neither dropped nor reordered: urgent first, then old.
	f.set("pane-agy", harness.Observation{Program: "idle", ProgramAt: 3}, ">")
	for range 5 {
		s.settle()
	}
	if got := f.history(); got != "pane-agy:first,pane-agy:插话,pane-agy:旧待发" {
		t.Fatalf("confirmed steer delivery order = %q", got)
	}
	if got := len(s.thread(id).Queue); got != 0 {
		t.Fatalf("pending items left after drain: %d", got)
	}
}

// R1 regression: item IDs are scoped to one project/thread; retry in another
// target is rejected before any side effect.
func TestR1QueueIDOwnershipRejectedAcrossTargets(t *testing.T) {
	s, f, p := liveServer(t)
	p2, err := s.store.Create("p2", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := s.startForTest(t, p, "pi", "first")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	f.set("pane-pi", harness.Observation{Program: "working", ProgramAt: 2}, ">")
	s.settle()
	id2 := s.startForTest(t, p2, "pi", "")
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "shared-id", Text: "一", RequestID: "o1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p2, Thread: id2, Item: "shared-id", Text: "二", RequestID: "o2"}); out.Error == "" {
		t.Fatalf("cross-project same ID accepted: %+v", out)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p2, Thread: id2, Item: "shared-id", Text: "二", RequestID: "o3"}); out.Error == "" {
		t.Fatalf("cross-project steer accepted: %+v", out)
	}
	if got := s.thread(id2).Queue; len(got) != 0 {
		t.Fatalf("cross-project side effect: %+v", got)
	}
	if got := s.thread(id).Queue; len(got) != 1 || got[0].Text != "一" {
		t.Fatalf("original queue changed: %+v", got)
	}
}

func TestR1QueueStatusUnknownAndCrashWindow(t *testing.T) {
	s, f, p, id := workingMain(t)
	if status := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "never-seen"}); status.Error != "" || status.Delivery != "never" {
		t.Fatalf("never-seen status = %+v", status)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "crash", Text: "崩溃窗口", RequestID: "c1"}); out.Error != "" {
		t.Fatal(out)
	}
	// Simulate SIGKILL after state sending was persisted but before ack.
	if err := s.setQueued(id, "crash", "sending"); err != nil {
		t.Fatal(err)
	}
	again := New(s.store, f.runner())
	again.recoverQueues()
	again.settle()
	items := again.thread(id).Queue
	if len(items) != 1 || items[0].ID != "crash" || items[0].State != "uncertain" {
		t.Fatalf("crash recovery = %+v", items)
	}
	th2 := again.thread(id)
	if receipt := th2.QueueReceipt("crash"); receipt != nil {
		t.Fatalf("uncertain item got a false receipt: %+v", receipt)
	}
	status := again.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "crash"})
	if status.Error != "" || status.Delivery != "uncertain" {
		t.Fatalf("uncertain status = %+v", status)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 20}, ">")
	for range 3 {
		again.settle()
	}
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("uncertain item auto-retried: %q", got)
	}
	// Retrying while queue is paused (Stop) must not deliver.
	again.store.ChangeThread(id, func(t *projects.Thread) error { t.QueuePaused = true; return nil })
	if out := again.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: "crash", RequestID: "c2"}); out.Error == "" {
		t.Fatalf("paused resend accepted: %+v", out)
	}
	again.store.ChangeThread(id, func(t *projects.Thread) error { t.QueuePaused = false; return nil })
	if out := again.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: "crash", RequestID: "c3"}); out.Error != "" {
		t.Fatalf("explicit resend = %+v", out)
	}
	for range 4 {
		again.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:崩溃窗口" {
		t.Fatalf("explicit resend delivery = %q", got)
	}
	// After delivery, retrying the same ID is terminal and never re-delivers.
	restarted := New(again.store, f.runner())
	if out := restarted.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "crash", Text: "崩溃窗口", RequestID: "c4"}); out.Error != "" || out.Delivery != "delivered" {
		t.Fatalf("retry after restart = %+v", out)
	}
	for range 3 {
		restarted.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:崩溃窗口" {
		t.Fatalf("restart duplicated = %q", got)
	}
}

func TestR1ReceiptCapacityAndNoBodyStored(t *testing.T) {
	state := projects.State{Projects: []projects.Project{{ID: "p", ProjectThreads: []projects.Thread{{ID: "t"}}}}}
	th := &state.Projects[0].ProjectThreads[0]
	for i := 0; i < 256+10; i++ {
		id := fmt.Sprintf("r-%03d", i)
		th.AddQueueReceipt(id, "delivered", int64(i+1))
	}
	if len(th.Receipts) != 256 {
		t.Fatalf("receipts len = %d, want %d", len(th.Receipts), 256)
	}
	if th.QueueReceipt("r-000") != nil || th.QueueReceipt("r-265") == nil {
		t.Fatalf("receipt pruning wrong: first=%v last=%v", th.QueueReceipt("r-000"), th.QueueReceipt("r-265"))
	}
	// Receipts only carry ID/state/time, never a message body.
	raw, _ := json.Marshal(th.Receipts[0])
	if strings.Contains(string(raw), "Text") || strings.Contains(string(raw), "r-265") {
		t.Fatalf("receipt body shape = %s", raw)
	}
}

func TestR1SteerFailureDoesNotStealPendingOrInterrupt(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "old", Text: "待发旧项", RequestID: "f1"}); out.Error != "" {
		t.Fatal(out)
	}
	f.Lock()
	f.fail = harness.ErrNotSent
	f.Unlock()
	out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "urgent", Text: "插话失败", RequestID: "f2"})
	if out.Error == "" {
		t.Fatalf("refused steer succeeded: %+v", out)
	}
	f.Lock()
	f.fail = nil
	interrupted := false
	for _, k := range f.keys {
		if strings.HasPrefix(k, "interrupt ") {
			interrupted = true
		}
	}
	f.Unlock()
	if interrupted {
		t.Fatal("failed native steer interrupted current turn")
	}
	th := s.thread(id)
	if receipt := th.QueueReceipt("urgent"); receipt != nil {
		t.Fatalf("before-send refusal got receipt: %+v", receipt)
	}
	if items := s.thread(id).Queue; len(items) != 1 || items[0].ID != "old" {
		t.Fatalf("failed steer changed pending queue: %+v", items)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 30}, ">")
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:插话失败,pane-pi:待发旧项" {
		t.Fatalf("failed steer history = %q", got)
	}
}

func TestR1StopPausesQueueAndBlocksSteer(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "q1", Text: "待发一", RequestID: "p1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "stop", Project: p, Thread: id, RequestID: "p2"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "s1", Text: "停止后插话", RequestID: "p3"}); out.Error == "" {
		t.Fatalf("steer accepted while paused: %+v", out)
	}
	th := s.thread(id)
	if receipt := th.QueueReceipt("s1"); receipt != nil {
		t.Fatalf("paused steer got receipt: %+v", receipt)
	}
	if items := s.thread(id).Queue; len(items) != 1 || items[0].ID != "q1" || !s.thread(id).QueuePaused {
		t.Fatalf("paused queue changed: %+v paused=%v", items, s.thread(id).QueuePaused)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 40}, ">")
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first" {
		t.Fatalf("stop delivered pending queue: %q", got)
	}
	if out := s.call(rpc.Request{Op: "resumeQueue", Project: p, Thread: id, RequestID: "p4"}); out.Error != "" {
		t.Fatal(out)
	}
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi:待发一" {
		t.Fatalf("resume delivery = %q", got)
	}
}

func TestR1StartWithQueueIDDedupAndOwnership(t *testing.T) {
	s, f, p := liveServer(t)
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	out := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Item: "first-item", RequestID: "first-item"})
	if out.Error != "" || out.ID == "" {
		t.Fatalf("start main = %+v", out)
	}
	firstID := out.ID
	specs := len(f.specs)
	out2 := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Item: "first-item", RequestID: "first-item"})
	if out2.Error != "" || out2.ID != firstID || len(f.specs) != specs {
		t.Fatalf("duplicate start = %+v specs=%d", out2, len(f.specs))
	}
	p2, err := s.store.Create("p2", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out3 := s.call(rpc.Request{Op: "start", Project: p2, Agent: "pi", Item: "first-item", RequestID: "first-item"})
	if out3.Error == "" || len(f.specs) != specs {
		t.Fatalf("cross-project start accepted: %+v", out3)
	}
}

func TestR1QueueStatusOwnershipAndEditReceipt(t *testing.T) {
	s, f, p := liveServer(t)
	p2, err := s.store.Create("p2", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := s.startForTest(t, p, "pi", "")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	id2 := s.startForTest(t, p2, "pi", "")
	f.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "own-1", Text: "归属", RequestID: "e1"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s.call(rpc.Request{Op: "queueStatus", Project: p2, Thread: id2, Item: "own-1"}); out.Error == "" {
		t.Fatalf("cross-target status accepted: %+v", out)
	}
	if out := s.call(rpc.Request{Op: "editQueued", Project: p2, Thread: id2, Item: "own-1", Text: "改"}); out.Error == "" {
		t.Fatalf("cross-target edit accepted: %+v", out)
	}
	if out := s.call(rpc.Request{Op: "discard", Project: p2, Thread: id2, Item: "own-1"}); out.Error == "" {
		t.Fatalf("cross-target discard accepted: %+v", out)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 2}, ">")
	for range 4 {
		s.settle()
	}
	if out := s.call(rpc.Request{Op: "editQueued", Project: p, Thread: id, Item: "own-1", Text: "改"}); out.Error == "" {
		t.Fatalf("edit delivered accepted: %+v", out)
	}
	if status := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "own-1"}); status.Delivery != "delivered" {
		t.Fatalf("queued status after delivery = %+v", status)
	}
}

func TestR1SameProjectCrossThreadOwnershipRejected(t *testing.T) {
	s, f, p := liveServer(t)
	main := s.startForTest(t, p, "pi", "")
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	s.settle()
	out := s.call(rpc.Request{Op: "start", Project: p, Agent: "pi", Title: "隔离线程", Text: "worker", ReadOnly: true})
	if out.Error != "" || out.ID == "" {
		t.Fatalf("start worker = %+v", out)
	}
	worker := out.ID
	f.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 1}, ">")
	for range 3 {
		s.settle()
	}
	if main == worker {
		t.Fatal("worker reused main thread id")
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: main, Item: "main-owner", Text: "主线程消息", RequestID: "e1"}); out.Error != "" {
		t.Fatal(out)
	}
	for _, q := range []rpc.Request{
		{Op: "queueStatus", Project: p, Thread: worker, Item: "main-owner"},
		{Op: "editQueued", Project: p, Thread: worker, Item: "main-owner", Text: "改"},
		{Op: "discard", Project: p, Thread: worker, Item: "main-owner"},
		{Op: "resend", Project: p, Thread: worker, Item: "main-owner", Text: "重发"},
		{Op: "steer", Project: p, Thread: worker, Item: "main-owner", Text: "插话"},
		{Op: "enqueue", Project: p, Thread: worker, Item: "main-owner", Text: "换个线程"},
	} {
		if resp := s.call(q); resp.Error == "" {
			t.Fatalf("cross-thread %s accepted: %+v", q.Op, resp)
		}
	}
	items := s.thread(main).Queue
	if len(items) != 1 || items[0].ID != "main-owner" || !strings.HasPrefix(items[0].Text, "主线程消息") {
		t.Fatalf("cross-thread operations changed main queue: %+v", items)
	}
	if got := s.thread(worker).Queue; len(got) != 0 {
		t.Fatalf("worker got main item: %+v", got)
	}
}

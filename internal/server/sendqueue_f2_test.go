package server

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func giveF2Record(t *testing.T, s *Server, f *fakeRun, id string) {
	t.Helper()
	rec := "rec-" + id
	f.Lock()
	f.pages[rec] = []harness.Message{{ID: rec + ":1:0", Role: "user", Text: "earlier"}}
	f.Unlock()
	if err := s.store.ChangeThread(id, func(th *projects.Thread) error {
		th.Record = rec
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func fastReviveSettle(t *testing.T) {
	t.Helper()
	oldRecover, oldRevive := recoverSettleMS, reviveSettleMS
	recoverSettleMS, reviveSettleMS = 0, 0
	t.Cleanup(func() { recoverSettleMS, reviveSettleMS = oldRecover, oldRevive })
}

// F2 regression 1: verification must distinguish known-never from unknown /
// absent, and expose the authoritative queued text for safe editing.
func TestF2QueueStatusDistinguishesNeverAbsentAndText(t *testing.T) {
	s, f, p, id := workingMain(t)
	status := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "never-seen"})
	if status.Error != "" || status.Delivery != "never" {
		t.Fatalf("never-seen status = %+v", status)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "f2-item", Text: "原始文本", RequestID: "f2-e1"}); out.Error != "" {
		t.Fatal(out)
	}
	st := s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "f2-item"})
	if st.Error != "" || st.Delivery != "waiting" || st.Text != "原始文本" {
		t.Fatalf("queued status = %+v", st)
	}
	if out := s.call(rpc.Request{Op: "editQueued", Project: p, Thread: id, Item: "f2-item", Text: "修改文本"}); out.Error != "" {
		t.Fatal(out)
	}
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "f2-item"})
	if st.Error != "" || st.Text != "修改文本" {
		t.Fatalf("edited status = %+v", st)
	}
	if err := s.setQueued(id, "f2-item", "sending"); err != nil {
		t.Fatal(err)
	}
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "f2-item"})
	if st.Error != "" || st.Delivery != "sending" || st.Text != "修改文本" {
		t.Fatalf("sending status = %+v", st)
	}
	if err := s.setQueued(id, "f2-item", "uncertain"); err != nil {
		t.Fatal(err)
	}
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "f2-item"})
	if st.Error != "" || st.Delivery != "uncertain" || st.Text != "修改文本" {
		t.Fatalf("uncertain status = %+v", st)
	}
	if out := s.call(rpc.Request{Op: "discard", Project: p, Thread: id, Item: "f2-item", RequestID: "f2-d1"}); out.Error != "" || out.Delivery != "discarded" {
		t.Fatalf("discard = %+v", out)
	}
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "f2-item"})
	if st.Error != "" || st.Delivery != "discarded" || st.Text != "" {
		t.Fatalf("discarded status = %+v", st)
	}

	// One thread reaching receipt capacity proves its history is incomplete:
	// an unseen ID must read absent (not never, and not a terminal outcome).
	th := s.thread(id)
	for i := 0; i < 256+3; i++ {
		s.store.ChangeThread(id, func(t *projects.Thread) error {
			t.AddQueueReceipt(fmt.Sprintf("cap-%03d", i), "delivered", int64(i+1))
			return nil
		})
	}
	_ = th
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "definitely-evicted"})
	if st.Error != "" || st.Delivery != "absent" {
		t.Fatalf("absent status = %+v", st)
	}
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "after-evict", Text: "新项", RequestID: "f2-e2"}); out.Error != "" {
		t.Fatal(out)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 30}, ">")
	for range 3 {
		s.settle()
	}
	st = s.call(rpc.Request{Op: "queueStatus", Project: p, Thread: id, Item: "after-evict"})
	if st.Error != "" || st.Delivery != "delivered" {
		t.Fatalf("delivered status = %+v", st)
	}
}

// F2 regression 2: an explicit send to a known-ended thread revives the same
// thread (target/agent/model/session) once, keeping the logical item ID.
func TestF2EndedThreadActiveEnqueueRevivesSameThreadAndID(t *testing.T) {
	fastReviveSettle(t)
	s, f, p, id := workingMain(t)
	const record = "11111111-1111-4111-8111-111111111111"
	f.Lock()
	f.pages[record] = []harness.Message{{Role: "user", Text: "earlier"}}
	f.Unlock()
	if err := s.store.ChangeThread(id, func(t *projects.Thread) error {
		t.Record, t.Model, t.Effort = record, "deepseek-test", "high"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.set("pane-pi", harness.Observation{Ended: true}, ">")
	s.settle()
	if v := s.view(id); v.State != "ended" {
		t.Fatalf("want ended, got %+v", v)
	}
	specsBefore := len(f.specs)
	out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "f2-ended-id", Text: "续发", RequestID: "f2-r1"})
	if out.Error != "" || out.ID != "f2-ended-id" {
		t.Fatalf("active enqueue to ended = %+v", out)
	}
	if len(f.specs) != specsBefore+1 {
		t.Fatalf("revive count = %d, want 1", len(f.specs)-specsBefore)
	}
	spec := f.specs[len(f.specs)-1]
	if spec.Agent != "pi" || spec.Model != "deepseek-test" || spec.Effort != "high" || spec.Resume != record {
		t.Fatalf("revive did not preserve target/engine/model/session: %+v", spec)
	}
	th := s.thread(id)
	if th.ID != id || th.Record != record || th.Model != "deepseek-test" || th.Effort != "high" {
		t.Fatalf("thread identity changed: %+v", th)
	}
	if len(th.Queue) != 1 || th.Queue[0].ID != "f2-ended-id" {
		t.Fatalf("queue after revival = %+v", th.Queue)
	}
	// A retry with the same item ID must not revive or enqueue again.
	out2 := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "f2-ended-id", Text: "续发", RequestID: "f2-r2"})
	if out2.Error != "" || out2.ID != "f2-ended-id" || len(f.specs) != specsBefore+1 {
		t.Fatalf("retry after revival = %+v specs=%d", out2, len(f.specs))
	}
	f.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 41}, ">")
	for range 4 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi2:续发" {
		t.Fatalf("revived delivery = %q", got)
	}
	thAfter := s.thread(id)
	if r := thAfter.QueueReceipt("f2-ended-id"); r == nil || r.State != "delivered" {
		t.Fatalf("receipt after revived delivery = %+v", r)
	}
}

// F2 regression 3: queued items on a thread that exits unexpectedly recover
// once; explicit pause or unknown identity must not auto-start/re-deliver.
func TestF2EndedQueueRecoveryHonorsPauseUnknownAndRunsOnce(t *testing.T) {
	fastReviveSettle(t)
	// Unexpected exit with a known queued item: recover and deliver once.
	s, f, p, id := workingMain(t)
	giveF2Record(t, s, f, id)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "q-exit", Text: "队列恢复", RequestID: "f2-q1"}); out.Error != "" {
		t.Fatal(out)
	}
	specsBefore := len(f.specs)
	f.set("pane-pi", harness.Observation{Ended: true}, ">")
	f.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 50}, ">")
	s.settle()
	if len(f.specs) != specsBefore+1 {
		t.Fatalf("auto recovery revive count = %d, want 1", len(f.specs)-specsBefore)
	}
	for range 3 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi2:队列恢复" {
		t.Fatalf("auto recovery delivery = %q", got)
	}
	thExit := s.thread(id)
	if r := thExit.QueueReceipt("q-exit"); r == nil || r.State != "delivered" {
		t.Fatalf("auto recovery receipt = %+v", r)
	}

	// Explicit pause/stop: exiting must not auto-start or deliver.
	s2, f2, p2, id2 := workingMain(t)
	giveF2Record(t, s2, f2, id2)
	if out := s2.call(rpc.Request{Op: "enqueue", Project: p2, Thread: id2, Item: "q-paused", Text: "暂停恢复", RequestID: "f2-q2"}); out.Error != "" {
		t.Fatal(out)
	}
	if out := s2.call(rpc.Request{Op: "stop", Project: p2, Thread: id2, RequestID: "f2-stop"}); out.Error != "" {
		t.Fatalf("stop = %+v", out)
	}
	if out := s2.call(rpc.Request{Op: "enqueue", Project: p2, Thread: id2, Item: "q-paused-2", Text: "暂停第二", RequestID: "f2-q2b"}); out.Error == "" {
		t.Fatalf("enqueue while paused should be rejected: %+v", out)
	}
	f2.set("pane-pi", harness.Observation{Ended: true}, ">")
	s2.settle()
	time.Sleep(20 * time.Millisecond)
	s2.Wait()
	for range 2 {
		s2.settle()
	}
	if len(f2.specs) != 1 {
		t.Fatalf("paused ended thread revived: specs=%d", len(f2.specs))
	}
	pausedThread := s2.thread(id2)
	if len(pausedThread.Queue) != 1 || pausedThread.Queue[0].ID != "q-paused" || !pausedThread.QueuePaused {
		t.Fatalf("paused queue changed: %+v paused=%v", pausedThread.Queue, pausedThread.QueuePaused)
	}
	if strings.Contains(f2.history(), "暂停恢复") {
		t.Fatalf("paused ended message delivered: %q", f2.history())
	}
	// Explicit resume revives the same thread and delivers once.
	f2.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 60}, ">")
	if out := s2.call(rpc.Request{Op: "resumeQueue", Project: p2, Thread: id2, RequestID: "f2-resume"}); out.Error != "" {
		t.Fatalf("resume = %+v", out)
	}
	for range 5 {
		s2.settle()
	}
	if len(f2.specs) != 2 {
		t.Fatalf("resume revive specs=%d, want 2", len(f2.specs))
	}
	if got := f2.history(); got != "pane-pi:first,pane-pi2:暂停恢复" {
		t.Fatalf("resume delivery = %q", got)
	}

	// Unknown identity: must not auto-start or deliver, and active enqueue is
	// rejected without side effects.
	s3, f3, p3, id3 := workingMain(t)
	if out := s3.call(rpc.Request{Op: "enqueue", Project: p3, Thread: id3, Item: "q-unknown", Text: "未知恢复", RequestID: "f2-q3"}); out.Error != "" {
		t.Fatal(out)
	}
	if err := s3.store.ChangeThread(id3, func(t *projects.Thread) error {
		t.CreatedAt = time.Now().Add(-30 * time.Second).UnixMilli()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f3.set("pane-pi", harness.Observation{Unclear: true}, ">")
	for range 2 {
		s3.settle()
	}
	if v := s3.view(id3); v.State != "unknown" {
		t.Fatalf("want unknown, got %+v", v)
	}
	specs3 := len(f3.specs)
	for range 2 {
		s3.settle()
	}
	if len(f3.specs) != specs3 || strings.Contains(f3.history(), "未知恢复") {
		t.Fatalf("unknown ended auto recovered: specs=%d history=%q", len(f3.specs), f3.history())
	}
	if out := s3.call(rpc.Request{Op: "enqueue", Project: p3, Thread: id3, Item: "q-unknown-2", Text: "续发未知", RequestID: "f2-q3b"}); out.Error == "" {
		t.Fatalf("enqueue to unknown thread accepted: %+v", out)
	}
	if items := s3.thread(id3).Queue; len(items) != 1 || items[0].ID != "q-unknown" {
		t.Fatalf("unknown queue changed: %+v", items)
	}
}

// F2 regression 3b: recovery must wait a beat after an ended observation so
// the previous terminal is released before a new program is started.
func TestF2EndedQueueRecoveryWaitsForTerminalSettle(t *testing.T) {
	fastReviveSettle(t)
	recoverSettleMS = 50
	s, f, p, id := workingMain(t)
	giveF2Record(t, s, f, id)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "q-settle", Text: "等待终端释放", RequestID: "f2-s1"}); out.Error != "" {
		t.Fatal(out)
	}
	specsBefore := len(f.specs)
	f.set("pane-pi", harness.Observation{Ended: true}, ">")
	s.settle()
	if len(f.specs) != specsBefore {
		t.Fatalf("revived immediately on first ended look: specs=%d", len(f.specs))
	}
	time.Sleep(60 * time.Millisecond)
	s.settle()
	if len(f.specs) != specsBefore+1 {
		t.Fatalf("did not revive after settle window: specs=%d", len(f.specs))
	}
}

// F2 regression 4: steer to an ended thread stays on the same thread; it must
// not be delivered to another thread, and concurrent requests revive once.
func TestF2EndedConcurrentAndSteerTargetSameThread(t *testing.T) {
	fastReviveSettle(t)
	s, f, p, id := workingMain(t)
	giveF2Record(t, s, f, id)
	f.set("pane-pi", harness.Observation{Ended: true}, ">")
	s.settle()
	specsBefore := len(f.specs)
	var wg sync.WaitGroup
	idA := make([]rpc.Response, 3)
	for i := range idA {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			idA[i] = s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "same-id", Text: "并发同ID", RequestID: fmt.Sprintf("f2-c%d", i)})
		}(i)
	}
	var steered rpc.Response
	wg.Add(1)
	go func() {
		defer wg.Done()
		steered = s.call(rpc.Request{Op: "steer", Project: p, Thread: id, Item: "steer-ended", Text: "插话目标", RequestID: "f2-steer"})
	}()
	wg.Wait()
	for i, out := range idA {
		if out.Error != "" || out.ID != "same-id" {
			t.Fatalf("concurrent enqueue %d = %+v", i, out)
		}
	}
	if steered.Error != "" || steered.ID != "steer-ended" {
		t.Fatalf("steer ended = %+v", steered)
	}
	if len(f.specs) != specsBefore+1 {
		t.Fatalf("concurrent revive count = %d, want 1", len(f.specs)-specsBefore)
	}
	th := s.thread(id)
	if len(th.Queue) != 2 || th.Queue[0].ID != "steer-ended" || th.Queue[1].ID != "same-id" {
		t.Fatalf("ended steer queue = %+v", th.Queue)
	}
	// Only the target thread's new pane must receive the messages.
	f.set("pane-pi2", harness.Observation{Program: "idle", ProgramAt: 70}, ">")
	for range 5 {
		s.settle()
	}
	if got := f.history(); got != "pane-pi:first,pane-pi2:插话目标,pane-pi2:并发同ID" {
		t.Fatalf("ended steer/send history = %q", got)
	}
}

// F2 regression 5: two tabs retrying the same uncertain ID concurrently must
// converge on one queued item and one delivery.
func TestF2ConcurrentResendSameIDDeliversOnce(t *testing.T) {
	s, f, p, id := workingMain(t)
	if out := s.call(rpc.Request{Op: "enqueue", Project: p, Thread: id, Item: "dual-tab-id", Text: "双标签同ID重试", RequestID: "f2-dt0"}); out.Error != "" {
		t.Fatal(out)
	}
	if err := s.setQueued(id, "dual-tab-id", "uncertain"); err != nil {
		t.Fatal(err)
	}
	f.set("pane-pi", harness.Observation{Program: "idle", ProgramAt: 80}, ">")
	var wg sync.WaitGroup
	outs := make([]rpc.Response, 6)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outs[i] = s.call(rpc.Request{Op: "resend", Project: p, Thread: id, Item: "dual-tab-id", RequestID: fmt.Sprintf("f2-dtr%d", i)})
		}(i)
	}
	wg.Wait()
	for i, out := range outs {
		if out.Error != "" || out.ID != "dual-tab-id" || out.Delivery != "waiting" {
			t.Fatalf("concurrent resend %d = %+v", i, out)
		}
	}
	for range 6 {
		s.settle()
	}
	hist := f.history()
	if strings.Count(hist, "双标签同ID重试") != 1 {
		t.Fatalf("dual-tab resend delivered more than once: %q", hist)
	}
	th := s.thread(id)
	if len(th.Queue) != 0 {
		t.Fatalf("dual-tab queue not drained: %+v", th.Queue)
	}
	if r := th.QueueReceipt("dual-tab-id"); r == nil || r.State != "delivered" {
		t.Fatalf("dual-tab receipt = %+v", r)
	}
}

package server

import (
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

// F4 tests intentionally use only pre-existing Thread/Server fields and
// helpers so the same files compile on old HEAD 658fd5c8 (and fail there) and
// pass unchanged on the fixed HEAD.

func f4Whole(f *fakeRun) []string {
	f.Lock()
	defer f.Unlock()
	return append([]string(nil), f.whole...)
}

func f4CountTokenInWhole(f *fakeRun, token string) int {
	n := 0
	for _, w := range f4Whole(f) {
		n += strings.Count(w, token)
	}
	return n
}

func f4MakeMain(t *testing.T, s *Server, f *fakeRun, pid string) string {
	t.Helper()
	id := s.startForTest(t, pid, "pi", "f4-init")
	f3SetIdle(t, s, f, id, 10)
	return id
}

func f4DrainIdle(t *testing.T, s *Server, f *fakeRun, tid string, iters int) {
	t.Helper()
	pane := s.thread(tid).Pane
	for i := 0; i < iters; i++ {
		f.set(pane, harness.Observation{Program: "idle", ProgramAt: int64(1000 + i)}, ">")
		s.settle()
		time.Sleep(8 * time.Millisecond)
	}
}

func f4ResetUnbriefedLead(t *testing.T, s *Server, pid, id string) {
	t.Helper()
	if err := s.store.Change(pid, func(p *projects.Project) error {
		if l := p.Lead(); l != nil && l.Thread == id {
			l.Briefed = false
		}
		return p.ChangeThread(id, func(th *projects.Thread) { th.Briefs = nil })
	}); err != nil {
		t.Fatal(err)
	}
}

func f4AppendAsk(t *testing.T, s *Server, pid, tid, askID, text string) {
	t.Helper()
	a := projects.Ask{ID: askID, At: time.Now().UnixMilli(), Text: text}
	if err := s.store.Change(pid, func(p *projects.Project) error {
		p.AddAsk(a)
		return p.ChangeThread(tid, func(th *projects.Thread) {
			th.Queue = append(th.Queue, projects.Outgoing{ID: askID, Text: relayText(a), State: "queued"})
		})
	}); err != nil {
		t.Fatal(err)
	}
}

func f4AppendReport(t *testing.T, s *Server, pid, tid, repID, body string) {
	t.Helper()
	r := projects.Report{ID: repID, At: time.Now().UnixMilli(), Items: []projects.Result{{Thread: "ext", Title: "任务", State: "done", Text: body}}}
	if err := s.store.Change(pid, func(p *projects.Project) error {
		p.Reports = append(p.Reports, r)
		return p.ChangeThread(tid, func(th *projects.Thread) {
			th.Queue = append(th.Queue, projects.Outgoing{ID: repID, Text: reportText(r), State: "queued"})
		})
	}); err != nil {
		t.Fatal(err)
	}
}

func f4CallDeliver(s *Server, pid, tid string) {
	if len(s.thread(tid).Queue) > 0 {
		s.deliver(pid, s.thread(tid))
	}
	s.Wait()
}

func f4CanDeliver(s *Server, pid, tid, state string) bool {
	p := s.project(pid)
	cur := s.thread(tid)
	return len(cur.Queue) > 0 && canDeliver(&p, cur, state)
}

func f4Base36(n int64) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte(digits[n%36])}, b...)
		n /= 36
	}
	return string(b)
}

// P1-1 Ask and Report individually gated by manual Stop at both canDeliver and deliver().
func TestF4StopBlocksAskAndReportAtScheduleAndFinalSend(t *testing.T) {
	for _, kind := range []string{"ask", "report"} {
		t.Run(kind, func(t *testing.T) {
			s, f, pid := liveServer(t)
			mid := f4MakeMain(t, s, f, pid)
			f3SetWorking(t, s, f, mid, 20)
			s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-usr-pending", Text: "用户排队标记F4U1"})
			if kind == "ask" {
				f4AppendAsk(t, s, pid, mid, "f4-ask-single", "内部Ask转交正文标记")
			} else {
				f4AppendReport(t, s, pid, mid, "f4-rep-single", "内部Report汇报正文标记")
			}
			s.store.ChangeThread(mid, func(th *projects.Thread) error {
				if len(th.Queue) > 1 {
					th.Queue[0], th.Queue[1] = th.Queue[1], th.Queue[0]
				}
				return nil
			})
			if outStop := s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid}); outStop.Error != "" {
				t.Fatal(outStop)
			}
			f.set(s.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 30}, ">")
			// Do NOT settle before assertions: keep head item in queue to test gates directly.
			wholeBefore := len(f4Whole(f))
			if f4CanDeliver(s, pid, mid, "idle") {
				t.Errorf("canDeliver returned true while manually paused for %s", kind)
			}
			f4CallDeliver(s, pid, mid)
			s.Wait()
			s.settle()
			s.Wait()
			joined := strings.Join(f4Whole(f)[wholeBefore:], "\n")
			if strings.Contains(joined, "内部Ask转交正文标记") || strings.Contains(joined, "内部Report汇报正文标记") || strings.Contains(joined, "用户排队标记F4U1") {
				t.Errorf("%s delivered while manual Stop paused: %q", kind, joined)
			}
			if res := s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid}); res.Error != "" {
				t.Fatal(res)
			}
			f4DrainIdle(t, s, f, mid, 12)
			ss := strings.Join(f4Whole(f), "\n")
			wantAsk := 0
			if kind == "ask" {
				wantAsk = 1
			}
			if strings.Count(ss, "用户排队标记F4U1") != 1 {
				t.Errorf("after resume user item count = %d, want 1", strings.Count(ss, "用户排队标记F4U1"))
			}
			if strings.Count(ss, "内部Ask转交正文标记") != wantAsk {
				t.Errorf("Ask count after resume = %d, want %d", strings.Count(ss, "内部Ask转交正文标记"), wantAsk)
			}
		})
	}
}

func TestF4ProjectHoldBlocksPrimaryUserAndResumeQueueWhileHeld(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	s.store.Change(pid, func(p *projects.Project) error { p.Held = "user"; return nil })
	s.store.ChangeThread(mid, func(th *projects.Thread) error {
		th.Queue = append(th.Queue, projects.Outgoing{ID: "f4-held-u1", Text: "项目暂停期间用户消息标记", State: "queued", Mode: "user"})
		th.QueuePaused = false
		return nil
	})
	f.set(s.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 60}, ">")
	s.settle()
	s.Wait()
	if f4CanDeliver(s, pid, mid, "idle") {
		t.Errorf("canDeliver allowed user item during project hold on primary thread")
	}
	f4CallDeliver(s, pid, mid)
	s.Wait()
	if f4CountTokenInWhole(f, "项目暂停期间用户消息标记") != 0 {
		t.Errorf("user queue item delivered during project hold")
	}
	res := s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid})
	stillDeliverable := f4CanDeliver(s, pid, mid, "idle")
	if res.Error == "" || stillDeliverable {
		t.Errorf("resumeQueue while project held succeeded or left deliverable: res=%+v", res)
	}
	s.store.Change(pid, func(p *projects.Project) error { p.Held = ""; return nil })
	f4DrainIdle(t, s, f, mid, 8)
	if cnt := f4CountTokenInWhole(f, "项目暂停期间用户消息标记"); cnt != 1 {
		t.Errorf("after project resume item delivered %d times, want 1", cnt)
	}
}

func TestF4EmptyQueueStopHoldsLaterAskAndResolvedAskNotRedelivered(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	if out := s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid}); out.Error != "" {
		t.Fatal(out)
	}
	if !s.thread(mid).QueuePaused {
		t.Errorf("manual stop on empty queue did not set QueuePaused")
	}
	f4AppendAsk(t, s, pid, mid, "f4-late-ask", "停止确认后才到达的内部Ask标记")
	f4AppendAsk(t, s, pid, mid, "f4-stale-ask", "已解决Ask不应再投递标记")
	s.store.Change(pid, func(p *projects.Project) error {
		for i := range p.Asks {
			if p.Asks[i].ID == "f4-stale-ask" {
				p.Asks[i].Done = true
			}
		}
		p.ChangeThread(mid, func(th *projects.Thread) {
			th.Queue = append(th.Queue, projects.Outgoing{ID: "f4-after-stale-user", Text: "有效用户项在已解决Ask后", State: "queued", Mode: "user"})
		})
		return nil
	})
	f.set(s.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 80}, ">")
	for range 3 {
		s.settle()
	}
	allTxt := strings.Join(f4Whole(f), "\n")
	if strings.Contains(allTxt, "停止确认后才到达的内部Ask标记") || strings.Contains(allTxt, "已解决Ask不应再投递标记") || strings.Contains(allTxt, "有效用户项在已解决Ask后") {
		t.Errorf("manual pause bypassed after empty-queue stop: %q", allTxt)
	}
	if res := s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid}); res.Error != "" {
		t.Fatal(res)
	}
	f4DrainIdle(t, s, f, mid, 16)
	allTxt = strings.Join(f4Whole(f), "\n")
	if got := strings.Count(allTxt, "停止确认后才到达的内部Ask标记"); got != 1 {
		t.Errorf("late Ask delivered %d times after resume, want 1", got)
	}
	if got := strings.Count(allTxt, "已解决Ask不应再投递标记"); got != 0 {
		t.Errorf("resolved Ask redelivered %d times, want 0", got)
	}
	if got := strings.Count(allTxt, "有效用户项在已解决Ask后"); got != 1 {
		t.Errorf("valid user item after stale Ask delivered %d times, want 1", got)
	}
}

func TestF4NormalSendAndRestartWhileManuallyPaused(t *testing.T) {
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	path := filepath.Join(t.TempDir(), "projects.json")
	s, pid := newF3StoreServer(t, path, f)
	mid := f4MakeMain(t, s, f, pid)
	s.call(rpc.Request{Op: "send", Project: pid, Thread: mid, Text: "未暂停时普通聊天正常发送"})
	s.Wait()
	if f4CountTokenInWhole(f, "未暂停时普通聊天正常发送") != 1 {
		t.Errorf("normal chat failed when unpaused: %q", strings.Join(f4Whole(f), "|"))
	}
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-rst-u", Text: "重启后仍暂停项"})
	f4AppendAsk(t, s, pid, mid, "f4-rst-ask", "重启后仍暂停Ask")
	s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid})
	st2, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := New(st2, s.run)
	if !s2.thread(mid).QueuePaused {
		t.Fatalf("manual pause lost on disk reopen")
	}
	f.set(s2.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 300}, ">")
	for range 4 {
		s2.settle()
		s2.Wait()
	}
	before := strings.Join(f4Whole(f), "\n")
	if strings.Contains(before, "重启后仍暂停项") || strings.Contains(before, "重启后仍暂停Ask") {
		// Exclude prior unpaused send text; only assert the two paused tokens absent.
		if f4CountTokenInWhole(f, "重启后仍暂停Ask") != 0 {
			t.Errorf("paused Ask delivered after reopen without resume")
		}
	}
	if f4CountTokenInWhole(f, "重启后仍暂停Ask") != 0 || strings.Count(strings.Join(f4Whole(f), "\n"), "重启后仍暂停项") > 1 {
		t.Errorf("paused items delivered after disk reopen: %q", before)
	}
	s2.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid})
	f4DrainIdle(t, s2, f, mid, 14)
	ss := strings.Join(f4Whole(f), "\n")
	if strings.Count(ss, "重启后仍暂停Ask") != 1 || strings.Count(ss, "重启后仍暂停项") != 1 {
		t.Errorf("after explicit resume counts wrong: %q", ss)
	}
}

func TestF4SlowInterruptFailureRollbackKeepsConcurrentResumeAndPause(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	f3SetWorking(t, s, f, mid, 10)
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-rollback-q1", Text: "回滚测试排队项"})
	s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid})
	if !s.thread(mid).QueuePaused {
		t.Fatalf("precondition: expected manual pause")
	}
	f3SetIdle(t, s, f, mid, 15)

	origInt := s.run.Interrupt
	started := make(chan struct{})
	release := make(chan struct{})
	s.run.Interrupt = func(h string) error {
		close(started)
		<-release
		return errors.New("interrupt timed out")
	}
	defer func() { s.run.Interrupt = origInt }()

	stopDone := make(chan rpc.Response, 1)
	go func() { stopDone <- s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid}) }()
	<-started

	resCh := make(chan rpc.Response, 1)
	go func() { resCh <- s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid}) }()
	var resumeRes rpc.Response
	select {
	case resumeRes = <-resCh:
	case <-time.After(700 * time.Millisecond):
		close(release)
		<-stopDone
		t.Fatal("resumeQueue blocked behind slow Interrupt instead of completing independently")
	}
	if resumeRes.Error != "" {
		close(release)
		<-stopDone
		t.Fatalf("concurrent resumeQueue failed: %+v", resumeRes)
	}
	close(release)
	<-stopDone
	th := s.thread(mid)
	if th.QueuePaused || th.QueuePauseSource == "manual" {
		t.Errorf("failed Interrupt rollback overwrote newer confirmed resume: paused=%v src=%q stoppedAt=%d", th.QueuePaused, th.QueuePauseSource, th.StoppedAt)
	}

	// Stop re-entry with failing Interrupt preserves prior manual pause.
	origInt2 := s.run.Interrupt
	s.run.Interrupt = func(h string) error { return errors.New("interrupt failed again") }
	t.Cleanup(func() { s.run.Interrupt = origInt2 })
	s.store.ChangeThread(mid, func(th *projects.Thread) error { th.QueuePaused = true; th.QueuePauseSource = "manual"; return nil })
	s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid})
	s.run.Interrupt = origInt2
	if thAfter := s.thread(mid); !thAfter.QueuePaused || thAfter.QueuePauseSource != "manual" {
		t.Errorf("stop re-entry with Interrupt failure lost prior manual pause: %+v", thAfter)
	}
}

func TestF4DeliveryFirstVsStopFirstWithSendBarrier(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	f3SetWorking(t, s, f, mid, 10)
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-df-one", Text: "先投递方向项一标记"})
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-df-two", Text: "先投递方向项二标记"})

	origSend := s.run.Send
	sendStarted := make(chan struct{})
	releaseSend := make(chan struct{})
	var once sync.Once
	s.run.Send = func(h, text string) error {
		if strings.Contains(text, "先投递方向项一标记") {
			once.Do(func() { close(sendStarted) })
			<-releaseSend
		}
		return origSend(h, text)
	}
	t.Cleanup(func() { s.run.Send = origSend })

	f.set(s.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 25}, ">")
	s.sweep()
	<-sendStarted

	if stopOut := s.call(rpc.Request{Op: "stop", Project: pid, Thread: mid}); stopOut.Error != "" {
		close(releaseSend)
		t.Fatal(stopOut)
	}
	close(releaseSend)
	s.Wait()
	for range 3 {
		s.settle()
	}
	txt := strings.Join(f4Whole(f), "\n")
	if strings.Count(txt, "先投递方向项二标记") != 0 {
		t.Errorf("item2 delivered after Stop confirmed during item1 Send: %q", txt)
	}
	if th := s.thread(mid); !th.QueuePaused || th.QueuePauseSource != "manual" {
		t.Errorf("manual pause lost after partial delivery: paused=%v src=%q", th.QueuePaused, th.QueuePauseSource)
	}
	s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid})
	f4DrainIdle(t, s, f, mid, 10)
	txt = strings.Join(f4Whole(f), "\n")
	if strings.Count(txt, "先投递方向项一标记") != 1 || strings.Count(txt, "先投递方向项二标记") != 1 {
		t.Errorf("deliver-first after resume counts wrong: %q", txt)
	}

	// Drain-retention: last in-flight item finishes after Stop -> manual pause survives empty queue.
	s2, f2, pid2 := liveServer(t)
	mid2 := f4MakeMain(t, s2, f2, pid2)
	f3SetWorking(t, s2, f2, mid2, 10)
	s2.call(rpc.Request{Op: "enqueue", Project: pid2, Thread: mid2, Item: "f4-drain-1", Text: "单项在途投递标记"})
	origSend2 := s2.run.Send
	started2, release2 := make(chan struct{}), make(chan struct{})
	s2.run.Send = func(h, text string) error {
		if strings.Contains(text, "单项在途投递标记") {
			close(started2)
			<-release2
		}
		return origSend2(h, text)
	}
	t.Cleanup(func() { s2.run.Send = origSend2 })
	f2.set(s2.thread(mid2).Pane, harness.Observation{Program: "idle", ProgramAt: 25}, ">")
	s2.sweep()
	<-started2
	s2.call(rpc.Request{Op: "stop", Project: pid2, Thread: mid2})
	close(release2)
	s2.Wait()
	if th := s2.thread(mid2); !th.QueuePaused || th.QueuePauseSource != "manual" {
		t.Errorf("manual pause cleared when last in-flight item finished after Stop: paused=%v src=%q", th.QueuePaused, th.QueuePauseSource)
	}
	s2.store.ChangeThread(mid2, func(th *projects.Thread) error {
		th.Queue = append(th.Queue, projects.Outgoing{ID: "f4-sf-1b", Text: "停止先直接入队项", State: "queued", Mode: "user"})
		return nil
	})
	s2.settle()
	if f4CountTokenInWhole(f2, "停止先直接入队项") != 0 {
		t.Errorf("stop-first direction delivered item while paused")
	}
}

// P1-2: never may NEVER come from client ID timestamps (fast or slow clocks).
func TestF4ClockSkewNeverProvenByServerOnly(t *testing.T) {
	s, f, pid := liveServer(t)
	tidA := f4MakeMain(t, s, f, pid)
	tidB := f4MakeMain(t, s, f, pid)

	nowMs := time.Now().UnixMilli()
	fastClientBase := nowMs + 12*60*1000
	evictedFastID := fmt.Sprintf("wq-%s-evicted-fast", f4Base36(fastClientBase-1000))
	s.store.ChangeThread(tidA, func(th *projects.Thread) error {
		th.AddQueueReceipt(evictedFastID, "delivered", nowMs)
		return nil
	})
	for i := 0; i < 260; i++ {
		s.store.ChangeThread(tidA, func(th *projects.Thread) error {
			th.AddQueueReceipt(fmt.Sprintf("f4-prune-%03d", i), "delivered", nowMs+int64(i))
			return nil
		})
	}
	thA := s.thread(tidA)
	if thA.ReceiptsComplete() {
		t.Fatalf("expected overflowed thread A")
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: tidA, Item: evictedFastID}); st.Delivery != "absent" {
		t.Errorf("evicted delivered fast-clock ID reported as %q, must be absent", st.Delivery)
	}
	freshFastID := fmt.Sprintf("wq-%s-unseen-fast", f4Base36(fastClientBase))
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: tidA, Item: freshFastID}); st.Delivery != "absent" {
		t.Errorf("overflowed thread fast-clock unseen ID = %q, want absent", st.Delivery)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: tidB, Item: freshFastID}); st.Delivery != "never" {
		t.Errorf("clean thread B unseen ID = %q, want never", st.Delivery)
	}
	enq := s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: tidA, Item: freshFastID, Text: "溢出线程新项仍可用标记"})
	if enq.Error != "" {
		t.Fatalf("new enqueue on overflowed thread failed: %+v", enq)
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: tidA, Item: freshFastID}); st.Delivery != "waiting" {
		t.Errorf("after real enqueue queueStatus=%q, want waiting (server-side proof)", st.Delivery)
	}
	if enq2 := s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: tidA, Item: freshFastID, Text: "溢出线程新项仍可用标记"}); enq2.Error != "" {
		t.Errorf("idempotent retry on overflowed thread failed: %+v", enq2)
	}
	nCopies := 0
	for _, q := range s.thread(tidA).Queue {
		if q.ID == freshFastID {
			nCopies++
		}
	}
	if nCopies != 1 {
		t.Errorf("fast-clock ID copies in queue = %d, want 1", nCopies)
	}
}

// P1-3: brief consumed ONLY on confirmed delivery; user text pure; first delivered item gets it once.
func TestF4BriefConsumedAtDeliveryEditKeepsBriefAndPureText(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	f4ResetUnbriefedLead(t, s, pid, mid)
	pane := s.thread(mid).Pane

	wholeBefore := len(f4Whole(f))
	if enq := s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-brief-b1", Text: "首条用户原文A"}); enq.Error != "" {
		t.Fatal(enq)
	}
	q := s.thread(mid).Queue
	if len(q) != 1 || q[0].Text != "首条用户原文A" {
		t.Fatalf("queue item Text leaked system brief or wrong text: %q", q)
	}
	if p := s.project(pid); p.Lead() == nil || p.Lead().Briefed || len(s.thread(mid).Briefs) != 0 {
		t.Fatalf("brief consumed at enqueue time")
	}
	if st := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: mid, Item: "f4-brief-b1"}); st.Text != "首条用户原文A" || strings.Contains(st.Text, briefHead) {
		t.Errorf("queueStatus Text leaked brief: %q", st.Text)
	}
	if ed := s.call(rpc.Request{Op: "editQueued", Project: pid, Thread: mid, Item: "f4-brief-b1", Text: "首条用户原文A-编辑后"}); ed.Error != "" {
		t.Fatal(ed)
	}
	if st2 := s.call(rpc.Request{Op: "queueStatus", Project: pid, Thread: mid, Item: "f4-brief-b1"}); st2.Text != "首条用户原文A-编辑后" || strings.Contains(st2.Text, briefHead) {
		t.Fatalf("after edit queueStatus Text wrong: %q", st2.Text)
	}
	f.set(pane, harness.Observation{Program: "idle", ProgramAt: 50}, ">")
	s.settle()
	s.Wait()
	var b1Wires []string
	for _, w := range f4Whole(f)[wholeBefore:] {
		if strings.Contains(w, "首条用户原文A-编辑后") {
			b1Wires = append(b1Wires, w)
		}
	}
	if len(b1Wires) != 1 || strings.Count(b1Wires[0], briefHead) != 1 {
		t.Fatalf("edited first brief delivery wires=%v, want 1 wire with 1 briefHead", b1Wires)
	}
	if p := s.project(pid); p.Lead() == nil || !p.Lead().Briefed || len(s.thread(mid).Briefs) != 1 {
		t.Fatalf("brief not marked consumed after confirmed delivery")
	}
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-brief-b2", Text: "第二条用户原文B"})
	f4DrainIdle(t, s, f, mid, 6)
	for _, w := range f4Whole(f)[wholeBefore:] {
		if strings.Contains(w, "第二条用户原文B") && strings.Contains(w, briefHead) {
			t.Errorf("second user item also got brief")
		}
	}
}

func TestF4BriefDiscardFirstThenExistingAndResendUncertain(t *testing.T) {
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	f4ResetUnbriefedLead(t, s, pid, mid)
	wholeBefore := len(f4Whole(f))

	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-disc-first", Text: "将被撤回的首项原文"})
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-disc-second", Text: "撤回后接棒的第二项原文"})
	if out := s.call(rpc.Request{Op: "discard", Project: pid, Thread: mid, Item: "f4-disc-first"}); out.Error != "" {
		t.Fatal(out)
	}
	if p := s.project(pid); p.Lead() == nil || p.Lead().Briefed || len(s.thread(mid).Briefs) != 0 {
		t.Fatalf("discarding undelivered first item consumed brief")
	}
	f4DrainIdle(t, s, f, mid, 12)
	wires := f4Whole(f)[wholeBefore:]
	briefBlocks, secondCount := 0, 0
	for _, w := range wires {
		briefBlocks += strings.Count(w, briefHead)
		if strings.Contains(w, "将被撤回的首项原文") {
			t.Errorf("discarded item delivered")
		}
		if strings.Contains(w, "撤回后接棒的第二项原文") {
			secondCount++
			if strings.Count(w, briefHead) != 1 {
				t.Errorf("next item after discard briefHead count != 1")
			}
		}
	}
	if secondCount != 1 || briefBlocks != 1 {
		t.Errorf("discard-then-next briefBlocks=%d secondCount=%d, want 1/1", briefBlocks, secondCount)
	}

	// Uncertain retry: brief not consumed on failed Send, no double brief on retry wire.
	s2, f2, pid2 := liveServer(t)
	mid2 := f4MakeMain(t, s2, f2, pid2)
	f4ResetUnbriefedLead(t, s2, pid2, mid2)
	pane2 := s2.thread(mid2).Pane
	origSend2 := s2.run.Send
	attempts := 0
	s2.run.Send = func(h, txt string) error {
		attempts++
		if attempts == 1 {
			// Ambiguous transport timeout before bytes reached the CLI: uncertain,
			// never auto-retried by server, and must not consume the system brief.
			return errors.New("simulated transport timeout before write")
		}
		return origSend2(h, txt)
	}
	t.Cleanup(func() { s2.run.Send = origSend2 })
	s2.call(rpc.Request{Op: "enqueue", Project: pid2, Thread: mid2, Item: "f4-unc-1", Text: "丢回执重试的用户原文"})
	f2.set(pane2, harness.Observation{Program: "idle", ProgramAt: 50}, ">")
	s2.settle()
	s2.Wait()
	uState := ""
	for _, q := range s2.thread(mid2).Queue {
		if q.ID == "f4-unc-1" {
			uState = q.State
		}
	}
	if uState != "uncertain" {
		t.Fatalf("want uncertain after failed Send, got %q", uState)
	}
	if p := s2.project(pid2); p.Lead().Briefed {
		t.Errorf("brief marked consumed on failed/uncertain Send")
	}
	if qs := s2.call(rpc.Request{Op: "queueStatus", Project: pid2, Thread: mid2, Item: "f4-unc-1"}); strings.Contains(qs.Text, briefHead) {
		t.Errorf("uncertain queueStatus Text contains brief")
	}
	if out := s2.call(rpc.Request{Op: "resend", Project: pid2, Thread: mid2, Item: "f4-unc-1"}); out.Error != "" {
		t.Fatal(out)
	}
	f4DrainIdle(t, s2, f2, mid2, 12)
	deliveredWithBrief := 0
	for _, w := range f4Whole(f2) {
		if strings.Contains(w, "丢回执重试的用户原文") && strings.Contains(w, briefHead) {
			deliveredWithBrief++
		}
		if strings.Contains(w, "丢回执重试的用户原文") && strings.Count(w, briefHead) > 1 {
			t.Errorf("double brief inside one wire message")
		}
	}
	thUnc := s2.thread(mid2)
	if deliveredWithBrief != 1 || thUnc.QueueReceipt("f4-unc-1") == nil {
		t.Errorf("uncertain retry delivered-with-brief wires=%d, want 1 (and delivered receipt)", deliveredWithBrief)
	}
}

func TestF4BriefRestartPersistenceConcurrentAndWorker(t *testing.T) {
	fastReviveSettle(t)
	// True disk reopen before delivery keeps user text pure and brief unconsumed.
	path := filepath.Join(t.TempDir(), "projects.json")
	f := &fakeRun{seen: map[string]harness.Observation{}, screens: map[string]string{}, pages: map[string][]harness.Message{}}
	s, pid := newF3StoreServer(t, path, f)
	mid := f4MakeMain(t, s, f, pid)
	f4ResetUnbriefedLead(t, s, pid, mid)
	s.call(rpc.Request{Op: "enqueue", Project: pid, Thread: mid, Item: "f4-persist-b1", Text: "重启后仍需带说明的首条"})
	st2, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := New(st2, s.run)
	if q := s2.thread(mid).Queue; len(q) != 1 || q[0].Text != "重启后仍需带说明的首条" {
		t.Fatalf("after restart queue Text wrong/brief embedded: %+v", q)
	}
	if p := s2.project(pid); p.Lead().Briefed {
		t.Fatalf("after restart brief consumed before any delivery")
	}
	f.set(s2.thread(mid).Pane, harness.Observation{Program: "idle", ProgramAt: 50}, ">")
	for range 6 {
		s2.settle()
		s2.Wait()
		time.Sleep(8 * time.Millisecond)
	}
	if n := f4CountTokenInWhole(f, "重启后仍需带说明的首条"); n != 1 {
		t.Errorf("persisted first brief item delivered %d times after restart, want 1", n)
	}

	// Concurrent 6 distinct items on fresh unbriefed lead: total briefHead across all wires == 1.
	s3, f3, pid3 := liveServer(t)
	mid3 := f4MakeMain(t, s3, f3, pid3)
	f4ResetUnbriefedLead(t, s3, pid3, mid3)
	wholeBefore3 := len(f4Whole(f3))
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s3.call(rpc.Request{Op: "enqueue", Project: pid3, Thread: mid3, Item: fmt.Sprintf("f4-conc-%d", i), Text: fmt.Sprintf("并发第%d条内容", i)})
		}(i)
	}
	wg.Wait()
	f4DrainIdle(t, s3, f3, mid3, 20)
	briefsInAll := 0
	deliveredItems := 0
	for _, w := range f4Whole(f3)[wholeBefore3:] {
		briefsInAll += strings.Count(w, briefHead)
		if strings.Contains(w, "并发第") {
			deliveredItems++
		}
	}
	if briefsInAll != 1 || deliveredItems != 6 {
		t.Errorf("concurrent enqueue brief blocks=%d deliveredItemWires=%d, want 1 brief and 6 items", briefsInAll, deliveredItems)
	}

	// Worker thread with unconsumed brief also attaches once on delivery, never in queue Text.
	s4, f4, pid4 := liveServer(t)
	out := s4.call(rpc.Request{Op: "start", Project: pid4, Agent: "pi", Title: "Brief Worker", Text: "w-first-init"})
	if out.Error != "" {
		t.Fatal(out)
	}
	wid := out.ID
	f4DrainIdle(t, s4, f4, wid, 8)
	s4.store.ChangeThread(wid, func(th *projects.Thread) error { th.Briefs = nil; return nil })
	s4.store.Change(pid4, func(p *projects.Project) error {
		// Clear worker brief consumption marker only (lead unaffected).
		return nil
	})
	wpane := s4.thread(wid).Pane
	f4.set(wpane, harness.Observation{Program: "idle", ProgramAt: 300}, ">")
	s4.settle()
	wholeBeforeW := len(f4Whole(f4))
	s4.call(rpc.Request{Op: "enqueue", Project: pid4, Thread: wid, Item: "f4-worker-brief-q", Text: "worker首条队列原文"})
	if q := s4.thread(wid).Queue; len(q) == 0 || q[len(q)-1].Text != "worker首条队列原文" {
		t.Fatalf("worker queue Text not raw user text: %+v", s4.thread(wid).Queue)
	}
	f4DrainIdle(t, s4, f4, wid, 10)
	bw := 0
	for _, w := range f4Whole(f4)[wholeBeforeW:] {
		if strings.Contains(w, "worker首条队列原文") {
			bw += strings.Count(w, briefHead)
		}
	}
	if bw != 1 {
		t.Errorf("worker first queue item briefHead count = %d, want 1", bw)
	}
}

func TestF4BriefOnUnknownSessionReviveDoesNotDoubleOrLose(t *testing.T) {
	fastReviveSettle(t)
	s, f, pid := liveServer(t)
	mid := f4MakeMain(t, s, f, pid)
	f4ResetUnbriefedLead(t, s, pid, mid)
	rec := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	f.Lock()
	f.pages[rec] = []harness.Message{{ID: rec + ":1:0", Role: "user", Text: "earlier"}}
	f.Unlock()
	s.store.ChangeThread(mid, func(th *projects.Thread) error {
		th.Record = rec
		th.Queue = append(th.Queue, projects.Outgoing{ID: "f4-revive-brief", Text: "恢复后首条带说明原文", State: "queued", Mode: "user"})
		th.QueuePaused = true
		th.QueuePauseSource = "manual"
		return nil
	})
	for range 4 {
		f.set(s.thread(mid).Pane, harness.Observation{Ended: true}, ">")
		s.settle()
	}
	if st := s.view(mid).State; st != "ended" {
		t.Fatalf("expected ended state before revive test, got %q", st)
	}

	origMsg := s.run.Messages
	s.run.Messages = func(_, _, _, _ string, _ string) (harness.Page, error) {
		return harness.Page{}, errors.New("session file temporarily unavailable")
	}
	t.Cleanup(func() { s.run.Messages = origMsg })
	// First explicit resume fails to revive: manual pause, queue and brief state all stay intact.
	r1 := s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid})
	thMidFail := s.thread(mid)
	pCur := s.project(pid)
	if r1.Error == "" || !thMidFail.QueuePaused || len(thMidFail.Queue) != 1 || pCur.Lead().Briefed {
		t.Fatalf("failed resume must keep manual pause + queue + unconsumed brief: err=%q paused=%v qlen=%d", r1.Error, thMidFail.QueuePaused, len(thMidFail.Queue))
	}
	// Restore readable original session, then explicit resume revives once and delivers brief once.
	s.run.Messages = func(_, _, _, session string, _ string) (harness.Page, error) {
		if session != rec {
			return harness.Page{}, errors.New("wrong session")
		}
		return harness.Page{Messages: []harness.Message{{ID: rec + ":1:0", Role: "user", Text: "earlier"}}}, nil
	}
	if r := s.call(rpc.Request{Op: "resumeQueue", Project: pid, Thread: mid}); r.Error != "" {
		t.Fatal(r)
	}
	paneAfter := s.thread(mid).Pane
	wholeBefore := len(f4Whole(f))
	f.set(paneAfter, harness.Observation{Program: "idle", ProgramAt: 500}, ">")
	for range 8 {
		s.settle()
		s.Wait()
		time.Sleep(10 * time.Millisecond)
	}
	if th := s.thread(mid); th.Record != rec {
		t.Errorf("Record changed after revive: got %q want %q", th.Record, rec)
	}
	var wires []string
	for _, w := range f4Whole(f)[wholeBefore:] {
		if strings.Contains(w, "恢复后首条带说明原文") {
			wires = append(wires, w)
		}
	}
	if len(wires) != 1 || strings.Count(wires[0], briefHead) != 1 {
		t.Errorf("revived first brief wires=%v, want 1 wire with 1 briefHead", wires)
	}
}

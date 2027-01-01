package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func f5SnapFixture(withSecondAsk bool) rpc.Response {
	mkThread := func(id, task string, n int) projects.Thread {
		return projects.Thread{ID: id, N: n, Task: task, Agent: "pi"}
	}
	threads := []projects.Thread{mkThread("t1", "主对话任务", 1), mkThread("t2", "工作线程二", 2)}
	p := projects.Project{
		ID: "p1", Name: "ProjF5", PrimaryID: "t1", Root: "/tmp/f5-p1",
		ProjectThreads: threads,
	}
	live := map[string]rpc.Live{
		"t2": {
			Thread: "t2", State: "needs_you",
			Ask: &harness.Ask{ID: "ask1", Question: "允许执行吗？", Detail: "go test", Approval: true, Options: []harness.Option{{Label: "允许"}, {Label: "拒绝"}}},
		},
	}
	if withSecondAsk {
		live["t1"] = rpc.Live{
			Thread: "t1", State: "needs_you",
			Ask: &harness.Ask{ID: "ask2", Question: "第二个问题", Approval: false, Options: []harness.Option{{Label: "A"}, {Label: "B"}}},
		}
	}
	// Terminal-only Pi approval (NeedsApproval with nil Ask) must NEVER become a structured Inbox item.
	live["t3-terminal-only"] = rpc.Live{Thread: "t3-terminal-only", State: "needs_you", NeedsApproval: true, Terminal: true}
	return rpc.Response{State: &projects.State{Projects: []projects.Project{p}}, Live: live}
}

func newF5TestBridge() *RPCBridge {
	return &RPCBridge{
		ctx:     context.Background(),
		hub:     NewEventHub(),
		inboxTr: newInboxTracker(),
		tpCache: newTranscriptCache(),
	}
}

func TestF5InboxStableIdentitySeqAndTerminalExclusion(t *testing.T) {
	b := newF5TestBridge()
	snap1 := f5SnapFixture(false)
	b.rememberSnapshot(snap1)
	items1 := b.inboxItemsFromSnapshot(snap1)
	if len(items1) != 1 {
		t.Fatalf("expected 1 structured Ask item (terminal-only excluded), got %d: %+v", len(items1), items1)
	}
	firstCreated := items1[0].CreatedAt
	firstSeq := items1[0].InboxSeq
	if firstSeq == 0 || firstCreated == "" {
		t.Fatalf("missing inboxSeq or createdAt: %+v", items1[0])
	}
	time.Sleep(15 * time.Millisecond)
	items2 := b.inboxItemsFromSnapshot(snap1)
	if items2[0].CreatedAt != firstCreated || items2[0].InboxSeq != firstSeq {
		t.Fatalf("existing inbox item identity/timestamp rewritten: before=%+v after=%+v", items1[0], items2[0])
	}
	// Add second structured Ask -> new higher inboxSeq, first item unchanged.
	snap3 := f5SnapFixture(true)
	items3 := b.inboxItemsFromSnapshot(snap3)
	if len(items3) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items3))
	}
	for _, it := range items3 {
		if it.ID == items1[0].ID {
			if it.CreatedAt != firstCreated || it.InboxSeq != firstSeq {
				t.Fatalf("first item changed on second arrival: %+v", it)
			}
		} else if it.InboxSeq <= firstSeq {
			t.Fatalf("new item seq %d must exceed %d", it.InboxSeq, firstSeq)
		}
	}
	// Direct inboxFromLive also untouched semantics: nil Ask -> false.
	if _, ok := inboxFromLive("p1", &projects.Thread{ID: "x"}, "x", rpc.Live{State: "needs_you", NeedsApproval: true}, "x"); ok {
		t.Fatal("terminal-only Pi approval (nil Ask) must never become inbox item")
	}
}

func TestF5PublishInboxOnlyOnIDSetChange(t *testing.T) {
	b := newF5TestBridge()
	evCh := make(chan PushEvent, 16)
	unsub, err := b.OnEvent(func(ev PushEvent) { evCh <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	snap1 := f5SnapFixture(false)
	b.rememberSnapshot(snap1)
	b.publishInboxIfChanged(snap1, false)
	select {
	case ev := <-evCh:
		t.Fatalf("startup existing items must not push change events: %+v", ev)
	case <-time.After(40 * time.Millisecond):
	}

	// Same open item IDs, changed Detail text only -> no push.
	snapDetail := f5SnapFixture(false)
	ask := snapDetail.Live["t2"].Ask
	askCopy := *ask
	askCopy.Detail = "changed detail only"
	liveMap := snapDetail.Live
	liveMap["t2"] = rpc.Live{Thread: "t2", State: "needs_you", Ask: &askCopy}
	snapDetail.Live = liveMap
	b.publishInboxIfChanged(snapDetail, false)
	select {
	case ev := <-evCh:
		t.Fatalf("detail-only change must not push inbox event: %+v", ev)
	case <-time.After(40 * time.Millisecond):
	}

	// Add second item -> exactly 1 push, carries epoch & maxSeq, non-baseline.
	snap2 := f5SnapFixture(true)
	b.publishInboxIfChanged(snap2, false)
	select {
	case ev := <-evCh:
		if ev.Type != "inbox" || ev.InboxBaseline || len(ev.Items) != 2 || ev.InboxEpoch == "" || ev.InboxMaxSeq < 2 {
			t.Fatalf("unexpected change push: %+v", ev)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected change push after new item ID added")
	}
	// Repeat same set -> no duplicate push.
	b.publishInboxIfChanged(snap2, false)
	select {
	case ev := <-evCh:
		t.Fatalf("duplicate open ID set pushed again: %+v", ev)
	case <-time.After(40 * time.Millisecond):
	}
}

type f5SafeRecorder struct {
	mu   sync.Mutex
	hdr  http.Header
	buf  bytes.Buffer
	code int
}

func (r *f5SafeRecorder) Header() http.Header { return r.hdr }
func (r *f5SafeRecorder) WriteHeader(c int) {
	r.mu.Lock()
	r.code = c
	r.mu.Unlock()
}
func (r *f5SafeRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}
func (r *f5SafeRecorder) Flush() {}
func (r *f5SafeRecorder) snapshot() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func TestF5SSEFirstFrameIsInboxBaselineBeforeChangePush(t *testing.T) {
	b := newF5TestBridge()
	snap1 := f5SnapFixture(false)
	b.rememberSnapshot(snap1) // cached snapshot present: baseline needs zero RPC calls

	srv := &HTTPServer{Bridge: b}
	rec := &f5SafeRecorder{hdr: http.Header{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		req := (&http.Request{Method: http.MethodGet}).WithContext(ctx)
		srv.handleEvents(rec, req)
	}()

	waitForFrames := func(n int, timeout time.Duration) []string {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			s := rec.snapshot()
			var datas []string
			for _, line := range strings.Split(s, "\n") {
				if strings.HasPrefix(line, "data: ") {
					datas = append(datas, strings.TrimPrefix(line, "data: "))
				}
			}
			if len(datas) >= n {
				return datas
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timeout waiting for %d SSE data frames, got body=%q", n, rec.snapshot())
		return nil
	}

	d1 := waitForFrames(1, 2*time.Second)
	var ev1 PushEvent
	if err := json.Unmarshal([]byte(d1[0]), &ev1); err != nil {
		t.Fatalf("frame1 unmarshal: %v (%s)", err, d1[0])
	}
	if ev1.Type != "inbox" || !ev1.InboxBaseline || len(ev1.Items) != 1 || ev1.InboxEpoch == "" {
		t.Fatalf("first SSE frame must be inbox baseline with existing items and epoch: %+v", ev1)
	}
	if !strings.Contains(d1[0], `"inboxBaseline":true`) {
		t.Fatalf("raw first frame missing inboxBaseline:true: %s", d1[0])
	}

	// Push a real change after subscription: arrives second on this connection.
	snap2 := f5SnapFixture(true)
	b.publishInboxIfChanged(snap2, false)
	d2 := waitForFrames(2, 2*time.Second)
	var ev2 PushEvent
	if err := json.Unmarshal([]byte(d2[1]), &ev2); err != nil {
		t.Fatal(err)
	}
	if ev2.Type != "inbox" || ev2.InboxBaseline || len(ev2.Items) != 2 {
		t.Fatalf("second frame must be change push with new set and no baseline flag: %+v", ev2)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE handler did not exit on context cancel")
	}
}

func TestF5MessageSignatureSameLengthChangesAndPagination(t *testing.T) {
	mk := func(txt, sum, res string, streaming bool) []ChatMessage {
		return []ChatMessage{{
			ID: "m1", Role: "assistant", CreatedAt: "2026-01-01T00:00:00Z", Streaming: streaming,
			Parts: []ContentPart{{Type: "text", Text: txt}, {Type: "tool", Summary: sum, Tool: &ToolPart{Name: "Bash", Status: "running", Summary: sum, Result: res}}},
		}}
	}
	base := messageSignature(mk("foo", "abc", "out", true))
	if base == messageSignature(mk("bar", "abc", "out", true)) {
		t.Fatal("same-length text change must change messageSignature")
	}
	if base == messageSignature(mk("foo", "xyz", "out", true)) {
		t.Fatal("same-length summary change must change messageSignature")
	}
	if base == messageSignature(mk("foo", "abc", "OUT", true)) {
		t.Fatal("same-length tool result change must change messageSignature")
	}
	if base == messageSignature(mk("foo", "abc", "out", false)) {
		t.Fatal("streaming flag change must change messageSignature")
	}
	if base != messageSignature(mk("foo", "abc", "out", true)) {
		t.Fatal("signature must be deterministic for identical messages")
	}

	all := make([]ChatMessage, 250)
	for i := range all {
		all[i] = ChatMessage{ID: fmt.Sprintf("msg_%04d", i), CreatedAt: "2026-01-01T00:00:00Z"}
	}
	page1, more1 := paginateMessages(all, "", 200)
	if len(page1) != 200 || !more1 {
		t.Fatalf("limit pagination broken: got %d more=%v", len(page1), more1)
	}
	// Before cursor returns older messages only, never duplicates page1 boundary ID.
	page2, _ := paginateMessages(all, page1[0].ID, 200)
	for _, m := range page2 {
		for _, m1 := range page1 {
			if m.ID == m1.ID {
				t.Fatalf("pagination before cursor returned overlapping ID %s", m.ID)
			}
		}
	}
}

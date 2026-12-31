package webui

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func queueSnapshotJSON() string {
	project := realProjectJSON("p1", "Demo", 3,
		`,"PrimaryID":"lead1","ProjectThreads":[`+
			`{"ID":"lead1","Agent":"pi","Pane":"pane-lead","CreatedAt":1700000000000,"N":0,"Model":"","Led":true},`+
			`{"ID":"w1","Agent":"codex","Pane":"pane-w1","CreatedAt":1700000003000,"N":1,"Task":"工位"}`+
			`]`)
	live := `{` +
		`"lead1":{"Thread":"lead1","State":"working","Since":1700000000100,"Queue":[{"ID":"q1","Text":"第一条","State":"queued"}],"QueuePaused":true},` +
		`"w1":{"Thread":"w1","State":"working","Since":1700000003100,"Queue":[{"ID":"wq1","Text":"工位消息","State":"uncertain"}]}` +
		`}`
	return realSnapshotJSON("p1", project, live)
}

func TestSendQueueRPCBridgeMapsQueueAndOperations(t *testing.T) {
	snap := queueSnapshotJSON()
	srv, seen := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return snap
		case "enqueue":
			return `{"Delivery":"waiting","ID":"` + q.Item + `","Cursor":"e:2"}`
		case "steer":
			return `{"Delivery":"waiting","ID":"` + q.Item + `"}`
		case "editQueued":
			return `{"Delivery":"edited","ID":"` + q.Item + `"}`
		case "discard":
			return `{}`
		case "resend":
			return `{}`
		case "resumeQueue":
			return `{"Delivery":"resumed"}`
		case "queueStatus":
			return `{"ID":"` + q.Item + `","Delivery":"delivered","Receipt":{"ID":"` + q.Item + `","State":"delivered","At":1700000999000}}`
		}
		return `{"Error":"unexpected op: ` + q.Op + `"}`
	})
	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	boot, err := bridge.GetBootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(boot.Projects) != 1 || len(boot.Projects[0].Queue) != 1 || boot.Projects[0].Queue[0].ID != "q1" || !boot.Projects[0].QueuePaused {
		t.Fatalf("main queue bootstrap = %+v", boot.Projects)
	}
	var worker *WorkerThread
	for i := range boot.Threads {
		if boot.Threads[i].ID == "w1" {
			worker = &boot.Threads[i]
		}
	}
	if worker == nil || len(worker.Queue) != 1 || worker.Queue[0].State != "uncertain" {
		t.Fatalf("worker queue bootstrap = %+v", worker)
	}

	ctx := context.Background()
	if res, err := bridge.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", Text: "hello", ItemID: "item-1", RequestID: "req-1"}); err != nil || !res.Ok || res.ID != "item-1" {
		t.Fatalf("EnqueueMessage = %+v err=%v", res, err)
	}
	if res, err := bridge.EditQueuedMessage(ctx, QueueEditParams{ProjectID: "p1", ItemID: "q1", Text: "改过", RequestID: "req-2"}); err != nil || !res.Ok {
		t.Fatalf("EditQueuedMessage = %+v err=%v", res, err)
	}
	if res, err := bridge.DiscardQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ItemID: "q1", RequestID: "req-3"}); err != nil || !res.Ok {
		t.Fatalf("DiscardQueuedMessage = %+v err=%v", res, err)
	}
	if res, err := bridge.ResendQueuedMessage(ctx, QueueEditParams{ProjectID: "p1", ItemID: "q1", Text: "重试文本", RequestID: "req-4"}); err != nil || !res.Ok {
		t.Fatalf("ResendQueuedMessage = %+v err=%v", res, err)
	}
	if res, err := bridge.SteerMessage(ctx, QueueMessageParams{ProjectID: "p1", Text: "插话", ItemID: "item-2", RequestID: "req-5"}); err != nil || !res.Ok || res.ID != "item-2" {
		t.Fatalf("SteerMessage = %+v err=%v", res, err)
	}
	if res, err := bridge.ResumeQueue(ctx, QueueItemParams{ProjectID: "p1", RequestID: "req-6"}); err != nil || !res.Ok {
		t.Fatalf("ResumeQueue = %+v err=%v", res, err)
	}
	if res, err := bridge.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ItemID: "item-1"}); err != nil || !res.Ok || res.Delivery != "delivered" || res.At != 1700000999000 {
		t.Fatalf("VerifyQueuedMessage = %+v err=%v", res, err)
	}

	var ops []string
	byOp := map[string]rpc.Request{}
	for _, q := range seen() {
		switch q.Op {
		case "enqueue", "editQueued", "discard", "resend", "steer", "resumeQueue", "queueStatus":
		default:
			continue
		}
		ops = append(ops, q.Op)
		byOp[q.Op] = q
	}
	if strings.Join(ops, ",") != "enqueue,editQueued,discard,resend,steer,resumeQueue,queueStatus" {
		t.Fatalf("rpc ops = %v", ops)
	}
	if q := byOp["enqueue"]; q.Project != "p1" || q.Thread != "lead1" || q.Item != "item-1" || q.RequestID != "req-1" || q.Text != "hello" {
		t.Fatalf("enqueue request = %+v", q)
	}
	if q := byOp["steer"]; q.Thread != "lead1" || q.Item != "item-2" || q.RequestID != "req-5" {
		t.Fatalf("steer request = %+v", q)
	}
	if q := byOp["editQueued"]; q.Item != "q1" || q.Text != "改过" || q.RequestID != "req-2" {
		t.Fatalf("editQueued request = %+v", q)
	}
	if q := byOp["resend"]; q.Item != "q1" || q.Text != "重试文本" || q.RequestID != "req-4" {
		t.Fatalf("resend request = %+v", q)
	}
	if q := byOp["resumeQueue"]; q.Thread != "lead1" || q.RequestID != "req-6" {
		t.Fatalf("resumeQueue request = %+v", q)
	}
	if q := byOp["queueStatus"]; q.Thread != "lead1" || q.Item != "item-1" {
		t.Fatalf("queueStatus request = %+v", q)
	}
}

func TestSendQueueRPCBridgeUnsupportedDaemon(t *testing.T) {
	snap := queueSnapshotJSON()
	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		if q.Op == "snapshot" {
			return snap
		}
		return `{"Error":"unknown operation"}`
	})
	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	_, err = bridge.EnqueueMessage(context.Background(), QueueMessageParams{ProjectID: "p1", Text: "hi", ItemID: "m1"})
	if err == nil || !strings.Contains(err.Error(), "不支持排队") {
		t.Fatalf("unsupported enqueue err = %v", err)
	}
}

func TestSendQueueMockFlowAndPause(t *testing.T) {
	m := NewMockBridge()
	ctx := context.Background()
	// t1 is a seeded working worker thread so a queued message stays pending.
	res, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第一条", ItemID: "m1", RequestID: "r1"})
	if err != nil || !res.Ok || res.ID != "m1" {
		t.Fatalf("EnqueueMessage = %+v err=%v", res, err)
	}
	// Same item ID must not duplicate.
	if _, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第一条", ItemID: "m1", RequestID: "r1b"}); err != nil {
		t.Fatal(err)
	}
	boot, _ := m.GetBootstrap(ctx)
	var t1 *WorkerThread
	for i := range boot.Threads {
		if boot.Threads[i].ID == "t1" {
			t1 = &boot.Threads[i]
		}
	}
	if t1 == nil || len(t1.Queue) != 1 || t1.Queue[0].Text != "第一条" {
		t.Fatalf("mock worker queue = %+v", t1)
	}
	if _, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第二条", ItemID: "m2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EditQueuedMessage(ctx, QueueEditParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m1", Text: "改过的第一条"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DiscardQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m2"}); err != nil {
		t.Fatal(err)
	}
	boot, _ = m.GetBootstrap(ctx)
	for i := range boot.Threads {
		if boot.Threads[i].ID == "t1" {
			t1 = &boot.Threads[i]
		}
	}
	if len(t1.Queue) != 1 || t1.Queue[0].Text != "改过的第一条" {
		t.Fatalf("after edit/discard queue = %+v", t1.Queue)
	}
	// Stop pauses delivery; resume explicitly delivers it in order.
	if _, err := m.Interrupt(ctx, InterruptParams{ProjectID: "p1", ThreadID: "t1"}); err != nil {
		t.Fatal(err)
	}
	boot, _ = m.GetBootstrap(ctx)
	for i := range boot.Threads {
		if boot.Threads[i].ID == "t1" {
			t1 = &boot.Threads[i]
		}
	}
	if !t1.QueuePaused || t1.Status == "working" {
		t.Fatalf("interrupt did not pause queue: %+v", t1)
	}
	if _, err := m.ResumeQueue(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", RequestID: "r-resume"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	m.mu.Lock()
	q := len(m.queues["p1/t1"])
	m.mu.Unlock()
	if q != 0 {
		t.Fatalf("resume did not deliver queued item, remaining=%d", q)
	}
	// Stop interrupts the mock stream spawned by resume.
	_, _ = m.Interrupt(ctx, InterruptParams{ProjectID: "p1", ThreadID: "t1"})
}

func TestSendQueueHTTPFlow(t *testing.T) {
	srv := newTestServer(t, NewMockBridge())
	out := mustOK(t, srv.URL, "enqueueMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "text": "排队 A", "itemId": "h1", "requestId": "hr1",
	})
	if out["ok"] != true || out["id"] != "h1" {
		t.Fatalf("enqueue response = %+v", out)
	}
	if edit := mustOK(t, srv.URL, "editQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "h1", "text": "排队 A 改",
	}); edit["ok"] != true {
		t.Fatalf("edit response = %+v", edit)
	}
	boot := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	threads := boot["threads"].([]any)
	found := false
	for _, raw := range threads {
		th := raw.(map[string]any)
		if th["id"] == "t1" {
			q, _ := th["queue"].([]any)
			if len(q) == 1 && q[0].(map[string]any)["text"] == "排队 A 改" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("bootstrap queue missing edit: %+v", threads)
	}
	if verify := mustOK(t, srv.URL, "verifyQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "h1",
	}); verify["ok"] != true || verify["delivery"] != "waiting" || verify["text"] != "排队 A 改" {
		t.Fatalf("verify response = %+v", verify)
	}
	if discard := mustOK(t, srv.URL, "discardQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "h1",
	}); discard["ok"] != true || discard["delivery"] != "discarded" {
		t.Fatalf("discard response = %+v", discard)
	}
	if verify := mustOK(t, srv.URL, "verifyQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "h1",
	}); verify["ok"] != true || verify["delivery"] != "discarded" {
		t.Fatalf("verify after discard = %+v", verify)
	}
	if never := mustOK(t, srv.URL, "verifyQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "never-seen",
	}); never["ok"] != true || never["delivery"] != "never" {
		t.Fatalf("verify never = %+v", never)
	}
}

func TestSendQueueRPCBridgeMainStartDedup(t *testing.T) {
	var started bool
	projectNoMain := realProjectJSON("p1", "Empty", 1, "")
	projectWithMain := realProjectJSON("p1", "Empty", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"pi","Pane":"pane-lead","CreatedAt":1700000000000,"N":0,"Led":true}]`)
	srv, seen := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			if started {
				return realSnapshotJSON("p1", projectWithMain, `{"lead1":{"Thread":"lead1","State":"starting"}}`)
			}
			return realSnapshotJSON("p1", projectNoMain, `{}`)
		case "start":
			if q.Item != "m-main" || q.RequestID != "m-main" || q.Agent != "pi" {
				return `{"Error":"bad start request"}`
			}
			started = true
			return `{"ID":"lead1"}`
		case "enqueue":
			if q.Thread != "lead1" || q.Item != "m-main" || q.Text != "首条" {
				return `{"Error":"bad enqueue request"}`
			}
			return `{"ID":"m-main","Delivery":"waiting"}`
		}
		return `{"Error":"unexpected op: ` + q.Op + `"}`
	})
	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	ctx := context.Background()
	if res, err := bridge.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", Text: "首条", ItemID: "m-main", RequestID: "r1", Agent: "pi"}); err != nil || !res.Ok || res.ID != "m-main" {
		t.Fatalf("first enqueue = %+v err=%v", res, err)
	}
	if res, err := bridge.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", Text: "首条", ItemID: "m-main", RequestID: "r2", Agent: "pi"}); err != nil || !res.Ok || res.ID != "m-main" {
		t.Fatalf("retry enqueue = %+v err=%v", res, err)
	}
	starts, enqueues := 0, 0
	for _, q := range seen() {
		switch q.Op {
		case "start":
			starts++
		case "enqueue":
			enqueues++
		}
	}
	if starts != 1 || enqueues != 2 {
		t.Fatalf("start/enqueue counts = %d/%d, ops=%+v", starts, enqueues, seen())
	}
}

func TestSendQueueMockReceiptsOwnershipAndSteerModes(t *testing.T) {
	m := NewMockBridge()
	ctx := context.Background()
	// t1 is seeded working as claude (native steer).
	res, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第一条", ItemID: "m1", RequestID: "r1"})
	if err != nil || res.Delivery != "waiting" {
		t.Fatalf("enqueue m1 = %+v err=%v", res, err)
	}
	if out, err := m.SteerMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "插话", ItemID: "u1", RequestID: "ru"}); err != nil || out.Delivery != "waiting" {
		t.Fatalf("native mock steer = %+v err=%v", out, err)
	}
	// Native steer must not stop the current mock stream.
	boot, _ := m.GetBootstrap(ctx)
	var t1 *WorkerThread
	for i := range boot.Threads {
		if boot.Threads[i].ID == "t1" {
			t1 = &boot.Threads[i]
		}
	}
	if t1 == nil || t1.Status != "working" || len(t1.Queue) != 2 || t1.Queue[0].ID != "u1" || t1.Queue[1].ID != "m1" || !t1.NativeSteer {
		t.Fatalf("native steer mock state = %+v", t1)
	}
	if st, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m1"}); err != nil || st.Delivery != "waiting" || st.Text != "第一条" {
		t.Fatalf("verify pending = %+v err=%v", st, err)
	}
	// Discard m1 -> terminal tombstone; retries do not resurrect.
	if out, err := m.DiscardQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m1"}); err != nil || out.Delivery != "discarded" || out.At == 0 {
		t.Fatalf("discard m1 = %+v err=%v", out, err)
	}
	if out, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第一条", ItemID: "m1"}); err != nil || out.Delivery != "discarded" {
		t.Fatalf("retry discarded = %+v err=%v", out, err)
	}
	if out, err := m.ResendQueuedMessage(ctx, QueueEditParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m1"}); err != nil || out.Delivery != "discarded" {
		t.Fatalf("resend discarded = %+v err=%v", out, err)
	}
	if st, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "m1"}); err != nil || st.Delivery != "discarded" {
		t.Fatalf("verify discarded = %+v err=%v", st, err)
	}
	// Cross-project reuse of the ID is rejected before side effects.
	if out, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p2", Text: "x", ItemID: "m1"}); err == nil || !strings.Contains(err.Error(), "其他项目") {
		t.Fatalf("cross-project mock enqueue = %+v err=%v", out, err)
	}
	// Same text with a different ID is independent.
	if out, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: "p1", ThreadID: "t1", Text: "第一条", ItemID: "m2"}); err != nil || out.Delivery != "waiting" {
		t.Fatalf("same text new id = %+v err=%v", out, err)
	}
	// Proven never and truncated absent are distinct states; neither is guessed
	// from a delivered/discarded receipt.
	if st, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "never"}); err != nil || st.Delivery != "never" {
		t.Fatalf("verify never = %+v err=%v", st, err)
	}
	m.mu.Lock()
	for i := 0; i < 260; i++ {
		m.addQueueReceiptLocked("p1/t1", fmt.Sprintf("cap-%d", i), "delivered")
	}
	m.mu.Unlock()
	if st, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: "p1", ThreadID: "t1", ItemID: "evicted"}); err != nil || st.Delivery != "absent" {
		t.Fatalf("verify absent = %+v err=%v", st, err)
	}
}

func newTestServer(t *testing.T, b Bridge) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(NewHTTPServer(b))
	t.Cleanup(srv.Close)
	return srv
}

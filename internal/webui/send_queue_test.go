package webui

import (
	"context"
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

	var ops []string
	byOp := map[string]rpc.Request{}
	for _, q := range seen() {
		switch q.Op {
		case "enqueue", "editQueued", "discard", "resend", "steer", "resumeQueue":
		default:
			continue
		}
		ops = append(ops, q.Op)
		byOp[q.Op] = q
	}
	if strings.Join(ops, ",") != "enqueue,editQueued,discard,resend,steer,resumeQueue" {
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
	if discard := mustOK(t, srv.URL, "discardQueuedMessage", map[string]any{
		"projectId": "p1", "threadId": "t1", "itemId": "h1",
	}); discard["ok"] != true {
		t.Fatalf("discard response = %+v", discard)
	}
}

func newTestServer(t *testing.T, b Bridge) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(NewHTTPServer(b))
	t.Cleanup(srv.Close)
	return srv
}

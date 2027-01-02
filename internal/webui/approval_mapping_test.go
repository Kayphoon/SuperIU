package webui

import (
	"net/http/httptest"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestRPCBridgeApprovalMappingAndThreadIdentity(t *testing.T) {
	p1 := realProjectJSON("p1", "Pi Approval", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[`+
			`{"ID":"lead1","Agent":"pi","Pane":"pane-lead1","CreatedAt":1700000000000,"Led":true}`+
			`],"Features":[{"ID":"f1","Title":"Feature","Status":"doing","Threads":[`+
			`{"ID":"w1","Agent":"pi","Pane":"pane-w1","CreatedAt":1700000001000,"N":1,"Task":"worker"}`+
			`]}]`)
	p2 := realProjectJSON("p2", "Main Question", 1,
		`,"PrimaryID":"lead2","ProjectThreads":[`+
			`{"ID":"lead2","Agent":"claude","Pane":"pane-lead2","CreatedAt":1700000000000,"Led":true}`+
			`]`)
	p3 := realProjectJSON("p3", "Main Approval", 1,
		`,"PrimaryID":"lead3","ProjectThreads":[`+
			`{"ID":"lead3","Agent":"pi","Pane":"pane-lead3","CreatedAt":1700000000000,"Led":true}`+
			`]`)
	p4 := realProjectJSON("p4", "Unknown State", 1,
		`,"PrimaryID":"lead4","ProjectThreads":[`+
			`{"ID":"lead4","Agent":"pi","Pane":"pane-lead4","CreatedAt":1700000000000,"Led":true}`+
			`],"Features":[{"ID":"f4","Title":"Unknown Worker","Status":"doing","Threads":[`+
			`{"ID":"w4","Agent":"pi","Pane":"pane-w4","CreatedAt":1700000001000,"N":1,"Task":"worker"}`+
			`]}]`)
	live := `{` +
		`"lead1":{"Thread":"lead1","State":"needs_you","Terminal":true,"NeedsApproval":true},` +
		`"w1":{"Thread":"w1","State":"needs_you","Ask":{"ID":"ask-w1","Question":"Allow bash?","Detail":"echo hi","Options":[{"Label":"Allow"},{"Label":"Deny"}],"Approval":true}},` +
		`"lead2":{"Thread":"lead2","State":"needs_you","Ask":{"ID":"ask-q2","Question":"Which layout?","Options":[{"Label":"A"},{"Label":"B"}]}},` +
		`"lead3":{"Thread":"lead3","State":"needs_you","Ask":{"ID":"ask-a3","Question":"Allow edit?","Options":[{"Label":"Allow"},{"Label":"Deny"}],"Approval":true}},` +
		`"lead4":{"Thread":"lead4","State":"unknown","NeedsApproval":true},` +
		`"w4":{"Thread":"w4","State":"unknown","NeedsApproval":true}` +
		`}`
	snap := realSnapshotJSON("p1", p1+","+p2+","+p3+","+p4, live)
	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		if q.Op == "snapshot" {
			return snap
		}
		return `{"Error":"unexpected op: ` + q.Op + `"}`
	})
	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	httpSrv := httptest.NewServer(NewHTTPServer(bridge))
	defer httpSrv.Close()

	boot := mustOK(t, httpSrv.URL, "getBootstrap", nil)
	projects := boot["projects"].([]any)
	byProject := map[string]map[string]any{}
	for _, raw := range projects {
		p := raw.(map[string]any)
		byProject[p["id"].(string)] = p
	}
	if byProject["p1"]["leadStatus"] != "needs_input" || byProject["p1"]["leadNeedsApproval"] != true {
		t.Fatalf("p1 terminal approval mapping = %+v", byProject["p1"])
	}
	if byProject["p2"]["leadStatus"] != "needs_input" || byProject["p2"]["leadNeedsApproval"] == true {
		t.Fatalf("p2 question mapping = %+v", byProject["p2"])
	}
	if byProject["p3"]["leadStatus"] != "needs_input" || byProject["p3"]["leadNeedsApproval"] != true {
		t.Fatalf("p3 main approval mapping = %+v", byProject["p3"])
	}
	if byProject["p4"]["leadStatus"] != "unknown" || byProject["p4"]["leadNeedsApproval"] == true {
		t.Fatalf("p4 unknown mapping = %+v", byProject["p4"])
	}
	threads := boot["threads"].([]any)
	var worker, unknownWorker map[string]any
	for _, raw := range threads {
		th := raw.(map[string]any)
		if th["id"] == "w1" {
			worker = th
		}
		if th["id"] == "w4" {
			unknownWorker = th
		}
	}
	if worker == nil || worker["needsApproval"] != true || worker["status"] != "needs_input" {
		t.Fatalf("worker approval mapping = %+v", worker)
	}
	if unknownWorker == nil || unknownWorker["status"] != "unknown" || unknownWorker["needsApproval"] == true {
		t.Fatalf("unknown worker mapping = %+v", unknownWorker)
	}

	inbox := boot["inbox"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range inbox {
		it := raw.(map[string]any)
		byID[it["id"].(string)] = it
	}
	if len(inbox) != 3 {
		t.Fatalf("inbox len = %d, items = %+v", len(inbox), inbox)
	}
	// Terminal-only Pi main approval must not create a clickable inbox item.
	if _, ok := byID["p1|lead1|"]; ok {
		t.Fatalf("terminal-only main approval leaked into inbox: %+v", inbox)
	}
	w1, ok := byID["p1|w1|ask-w1"]
	if !ok || w1["kind"] != "approval" || w1["threadId"] != "w1" || w1["threadTitle"] != "Feature" {
		t.Fatalf("worker approval inbox = %+v", w1)
	}
	q2, ok := byID["p2|lead2|ask-q2"]
	if !ok || q2["kind"] != "question" || q2["threadId"] != nil {
		t.Fatalf("main question inbox identity = %+v", q2)
	}
	a3, ok := byID["p3|lead3|ask-a3"]
	if !ok || a3["kind"] != "approval" || a3["threadId"] != nil {
		t.Fatalf("main approval inbox identity = %+v", a3)
	}
}

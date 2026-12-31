package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// rawRPCDaemon serves hand-written responses in the exact JSON shape that a
// real superiud emits: capitalized rpc.Response / projects.State fields and
// lower-camel flattened payload fields for WebUI extension RPCs.
func rawRPCDaemon(t *testing.T, handle func(q rpc.Request) string) (*httptest.Server, func() []rpc.Request) {
	t.Helper()
	var mu sync.Mutex
	var seen []rpc.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != rpc.Endpoint || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q rpc.Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, handle(q))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []rpc.Request {
		mu.Lock()
		defer mu.Unlock()
		out := make([]rpc.Request, len(seen))
		copy(out, seen)
		return out
	}
}

func realSnapshotJSON(active string, projects string, live string) string {
	if live == "" {
		live = "{}"
	}
	return `{"State":{"Active":"` + active + `","Version":4,"Projects":[` + projects + `]},` +
		`"Revision":"rev1","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"Protocol":3,"Cursor":"e:1","Live":` + live + `}`
}

func realProjectJSON(id, name string, rev int, extra string) string {
	return `{"ID":"` + id + `","Name":"` + name + `","Root":"/tmp/real-rpc-` + id + `","Instructions":"do it",` +
		`"Memory":"- first line\n- second line\n","Rev":` + fmt.Sprint(rev) + extra + `}`
}

func TestRPCBridgeRealSnapshotContractAndCORS(t *testing.T) {
	project := realProjectJSON("p1", "Demo", 3,
		`,"PrimaryID":"lead1","ProjectThreads":[`+
			`{"ID":"lead1","Agent":"claude","Pane":"pane-lead","CreatedAt":1700000000000,"N":0,"Model":"claude-sonnet-4","Led":true},`+
			`{"ID":"side","Agent":"codex","Pane":"","CreatedAt":1700000000500,"Task":"侧边线程"}`+
			`],"Notes":[{"ID":"n1","Text":"first line","At":1700000001000}],`+
			`"Files":[{"Path":"README.md","Pinned":true}],`+
			`"Features":[{"ID":"f1","Title":"Real RPC","Notes":"desc","Status":"doing","UpdatedAt":1700000002000,"Threads":[`+
			`{"ID":"w1","Agent":"codex","Pane":"pane-w1","CreatedAt":1700000003000,"N":1,"Task":"实现真实协议","Model":"gpt-5-codex","Batch":"b1"}`+
			`]}]`)
	live := `{` +
		`"lead1":{"Thread":"lead1","State":"working","Since":1700000000100,"Step":"thinking","Reply":"hello"},` +
		`"w1":{"Thread":"w1","State":"needs_you","Since":1700000003100,"Step":"waiting",` +
		`"Ask":{"ID":"ask1","Question":"Continue?","Detail":"d","Options":[{"Label":"Yes"},{"Label":"No"}],"Approval":false},` +
		`"Todos":[{"Text":"a","State":"done"},{"Text":"b","State":"working"}]}` +
		`}`
	snap := realSnapshotJSON("p1", project, live)

	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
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

	boot := mustOK(t, httpSrv.URL, "getBootstrap", map[string]any{})
	projects := boot["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	proj := projects[0].(map[string]any)
	if proj["id"] != "p1" || proj["leadAgent"] != "claude" || proj["leadModel"] != "claude-sonnet-4" || proj["leadStatus"] != "working" {
		t.Fatalf("project mapping = %+v", proj)
	}
	// The main chat is represented by project.lead*; it must not appear as a
	// duplicate worker thread. Non-feature project threads and feature workers
	// are both real worker threads.
	threads := boot["threads"].([]any)
	if len(threads) != 2 {
		t.Fatalf("threads = %+v", threads)
	}
	byID := map[string]map[string]any{}
	for _, raw := range threads {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if _, dup := byID["lead1"]; dup {
		t.Fatalf("main thread leaked into worker threads: %+v", threads)
	}
	w1 := byID["w1"]
	if w1["status"] != "needs_input" || w1["taskId"] != "f1" || w1["batch"] != "b1" ||
		w1["agent"] != "codex" || w1["model"] != "gpt-5-codex" || w1["stepDone"].(float64) != 1 || w1["stepTotal"].(float64) != 2 {
		t.Fatalf("worker thread mapping = %+v", w1)
	}
	if w1["title"] != "Real RPC" || w1["gtd"] != "inbox" {
		t.Fatalf("worker title/gtd = %+v", w1)
	}
	if side := byID["side"]; side == nil || side["title"] != "侧边线程" {
		t.Fatalf("project thread mapping = %+v", side)
	}
	tasks := boot["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	task := tasks[0].(map[string]any)
	if task["status"] != "running" || task["description"] != "desc" || len(task["threadIds"].([]any)) != 1 {
		t.Fatalf("task mapping = %+v", task)
	}
	inbox := boot["inbox"].([]any)
	if len(inbox) != 1 {
		t.Fatalf("inbox = %+v", inbox)
	}
	item := inbox[0].(map[string]any)
	if item["kind"] != "question" || item["title"] != "Continue?" || len(item["options"].([]any)) != 2 {
		t.Fatalf("inbox item = %+v", item)
	}

	// CORS still rejects foreign origins with RPCBridge attached.
	status, hdr, body := requestWithOrigin(t, http.MethodPost, httpSrv.URL+"/api/getBootstrap", "https://evil.example", map[string]any{})
	if status != http.StatusForbidden || body["error"] != "forbidden origin" || hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign origin = %d %q %v", status, hdr.Get("Access-Control-Allow-Origin"), body)
	}
	status, hdr, _ = requestWithOrigin(t, http.MethodPost, httpSrv.URL+"/api/getBootstrap", httpSrv.URL, map[string]any{})
	if status != http.StatusOK || hdr.Get("Access-Control-Allow-Origin") != httpSrv.URL {
		t.Fatalf("same origin = %d ACAO=%q", status, hdr.Get("Access-Control-Allow-Origin"))
	}
}

func TestRPCBridgeRealMessagesContractAndToolPairing(t *testing.T) {
	snap := realSnapshotJSON("p1", realProjectJSON("p1", "Demo", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":"pane-lead"}]`), "")
	// A real assistant message can contain several tool_use blocks followed by
	// several tool_result rows. Messages are capitalized harness.Message JSON.
	msgs := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":[` +
		`{"ID":"m1","Role":"user","Text":"hi","At":1700000000000},` +
		`{"ID":"m2","Role":"thinking","Text":"plan","At":1700000001000},` +
		`{"ID":"m3","Role":"tool","Kind":"run","Title":"运行 go test","Text":"{\"command\":\"go test\"}","At":1700000002000},` +
		`{"ID":"m4","Role":"tool","Kind":"edit","Title":"改 main.go","Text":"{\"file_path\":\"main.go\"}","At":1700000003000},` +
		`{"ID":"m5","Role":"tool","Kind":"result","Text":"ok","At":1700000004000},` +
		`{"ID":"m6","Role":"tool","Kind":"result","Text":"boom","Failed":true,"At":1700000005000},` +
		`{"ID":"m7","Role":"tool","Kind":"result","Text":"orphan","At":1700000006000},` +
		`{"ID":"m8","Role":"notice","Text":"已中断","At":1700000007000},` +
		`{"ID":"m9","Role":"assistant","Text":"done","At":1700000008000}` +
		`],"Dirs":null,"Root":"","Next":"n1","Reset":true,"More":false}`

	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return snap
		case "messages":
			return msgs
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

	out := mustOK(t, httpSrv.URL, "getMessages", map[string]any{"projectId": "p1"})
	list := out["messages"].([]any)
	// user, thinking, call1, call2, orphan result, notice, assistant
	if len(list) != 7 {
		t.Fatalf("messages len = %d: %+v", len(list), list)
	}
	if out["hasMore"] != false {
		t.Fatalf("hasMore = %v", out["hasMore"])
	}
	// Locate the two tool calls and assert FIFO pairing: first result -> call1,
	// failed second result -> call2, third result -> orphan card.
	var toolMsgs []map[string]any
	for _, raw := range list {
		m := raw.(map[string]any)
		if m["role"] != "assistant" {
			continue
		}
		parts := m["parts"].([]any)
		if len(parts) == 1 {
			if p, ok := parts[0].(map[string]any); ok && p["type"] == "tool" {
				toolMsgs = append(toolMsgs, m)
			}
		}
	}
	if len(toolMsgs) != 3 {
		t.Fatalf("tool messages = %d: %+v", len(toolMsgs), toolMsgs)
	}
	getTool := func(m map[string]any) map[string]any {
		part := m["parts"].([]any)[0].(map[string]any)
		if _, nested := part["tool"]; !nested {
			t.Fatalf("tool part must use flat type=tool with nested tool payload: %+v", part)
		}
		return part["tool"].(map[string]any)
	}
	t0, t1, t2 := getTool(toolMsgs[0]), getTool(toolMsgs[1]), getTool(toolMsgs[2])
	if t0["name"] != "运行 go test" || t0["status"] != "done" || t0["result"] != "ok" {
		t.Fatalf("first tool = %+v", t0)
	}
	if t1["name"] != "改 main.go" || t1["status"] != "error" || t1["result"] != "boom" {
		t.Fatalf("second tool = %+v", t1)
	}
	if t2["name"] != "Result" || t2["status"] != "done" || t2["result"] != "orphan" {
		t.Fatalf("orphan result tool = %+v", t2)
	}
	// Check part union fields and ISO timestamps.
	first := list[0].(map[string]any)
	if first["role"] != "user" || first["createdAt"] != "2023-11-14T22:13:20Z" {
		t.Fatalf("first message = %+v", first)
	}
	second := list[1].(map[string]any)
	if second["role"] != "assistant" || second["parts"].([]any)[0].(map[string]any)["type"] != "thinking" {
		t.Fatalf("thinking message = %+v", second)
	}
	last := list[len(list)-1].(map[string]any)
	if last["role"] != "assistant" || last["parts"].([]any)[0].(map[string]any)["text"] != "done" {
		t.Fatalf("assistant message = %+v", last)
	}
	var notice map[string]any
	for _, raw := range list {
		m := raw.(map[string]any)
		if m["role"] == "system" {
			notice = m
		}
	}
	if notice == nil || notice["parts"].([]any)[0].(map[string]any)["text"] != "已中断" {
		t.Fatalf("notice message = %+v", notice)
	}
}

func TestRPCBridgeRealMessagesNoRecordIsEmptyNot502(t *testing.T) {
	snap := realSnapshotJSON("p1", realProjectJSON("p1", "Demo", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":"pane-lead"}]`), "")
	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return snap
		case "messages":
			// Exact real superiud error for a thread whose session record is
			// not readable yet.
			return `{"State":null,"Revision":"","ID":"","Text":"","Error":"no unambiguous current session record","Messages":null,"Dirs":null,"Root":""}`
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

	status, out := postJSON(t, httpSrv.URL, "getMessages", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v, want 200 empty conversation", status, out)
	}
	msgs, ok := out["messages"].([]any)
	if !ok || len(msgs) != 0 {
		t.Fatalf("messages = %#v, want empty array", out["messages"])
	}
	if out["hasMore"] != false {
		t.Fatalf("hasMore = %v", out["hasMore"])
	}
	if out["title"] != "Demo · 主对话" {
		t.Fatalf("title = %v", out["title"])
	}
}

func TestRPCBridgeRealTaskStatusAndContextRev(t *testing.T) {
	project := realProjectJSON("p1", "Demo", 7,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":"pane-lead"}],`+
			`"Notes":[{"ID":"n1","Text":"first line","At":1700000001000,"Thread":"lead1"},`+
			`{"ID":"n2","Text":"digest line","At":1700000002000,"Digest":true}],`+
			`"Features":[{"ID":"f1","Title":"Task","Status":"doing","UpdatedAt":1700000002000,"Threads":[{"ID":"w1","Agent":"codex","Pane":"pane-w1","N":1,"Task":"work","Branch":"feat/x","Base":"abc"}]}]`)
	snap := realSnapshotJSON("p1", project, "")
	task := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"Task":{"Summary":"summary","Outputs":[` +
		`{"Thread":"w1","Path":"new.txt","Kind":"code","Status":"new","Added":2,"Preview":"+new"},` +
		`{"Thread":"w1","Path":"old.txt","Kind":"code","Status":"deleted","Removed":3,"Preview":"-old"},` +
		`{"Thread":"w1","Path":"mod.go","Kind":"code","Status":"changed","Added":1,"Removed":1,"Preview":"-a\n+b"}` +
		`],"Dirty":true}}`
	editState := realSnapshotJSON("p1", realProjectJSON("p1", "Demo", 8,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":"pane-lead"}],`+
			`"Notes":[{"ID":"n1","Text":"first line","At":1700000001000,"Thread":"lead1"},`+
			`{"ID":"n2","Text":"digest line","At":1700000002000,"Digest":true},`+
			`{"ID":"n3","Text":"edited second","Old":"second line","At":1700000003000}],`+
			`"Features":[{"ID":"f1","Title":"Task","Status":"doing","UpdatedAt":1700000002000,"Threads":[{"ID":"w1","Agent":"codex","Pane":"pane-w1","N":1,"Task":"work","Branch":"feat/x","Base":"abc"}]}]`), "")
	srv, seen := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return snap
		case "task":
			return task
		case "editMemory":
			return editState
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

	ctxData := mustOK(t, httpSrv.URL, "getContext", map[string]any{"projectId": "p1"})
	notes := ctxData["notes"].([]any)
	// n1 (real), n2 (digest real), synthetic "second line" from Memory; "first line" is covered.
	if len(notes) != 3 {
		t.Fatalf("notes = %+v", notes)
	}
	byText := map[string]map[string]any{}
	for _, raw := range notes {
		n := raw.(map[string]any)
		byText[n["text"].(string)] = n
		if n["rev"].(float64) != 7 {
			t.Fatalf("note rev must be project Rev 7, got %v: %+v", n["rev"], n)
		}
	}
	if byText["first line"]["source"] != "lead" || byText["digest line"]["source"] != "digest" {
		t.Fatalf("note sources = %+v", byText)
	}
	synth := byText["second line"]
	if synth == nil || !strings.HasPrefix(synth["id"].(string), "memory:") || synth["source"] != "user" {
		t.Fatalf("synthetic memory note = %+v", synth)
	}

	// Editing the synthetic note uses editMemory with old text and no ID, plus
	// the project Rev that the Context panel exposed.
	edited := mustOK(t, httpSrv.URL, "editMemory", map[string]any{
		"projectId": "p1", "id": synth["id"], "text": "edited second", "rev": 7,
	})
	if edited["ok"] != true {
		t.Fatalf("editMemory = %+v", edited)
	}
	note := edited["note"].(map[string]any)
	if note["id"] != "n3" || note["text"] != "edited second" || note["rev"].(float64) != 8 {
		t.Fatalf("editMemory note = %+v", note)
	}
	var sawEdit bool
	for _, q := range seen() {
		if q.Op == "editMemory" {
			sawEdit = true
			if q.Project != "p1" || q.ID != "" || q.Old != "second line" || q.New != "edited second" || q.Rev != 7 {
				t.Fatalf("editMemory request = %+v", q)
			}
		}
	}
	if !sawEdit {
		t.Fatal("editMemory RPC not called")
	}

	detail := mustOK(t, httpSrv.URL, "getTaskDetail", map[string]any{"taskId": "f1"})
	diff := detail["diff"].([]any)
	if len(diff) != 3 {
		t.Fatalf("task diff = %+v", diff)
	}
	statuses := map[string]string{}
	for _, raw := range diff {
		f := raw.(map[string]any)
		statuses[f["path"].(string)] = f["status"].(string)
	}
	if statuses["new.txt"] != "A" || statuses["old.txt"] != "D" || statuses["mod.go"] != "M" {
		t.Fatalf("task diff statuses = %+v", statuses)
	}
}

func TestRPCBridgeRealSearchTimestampAndExtraResults(t *testing.T) {
	search := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"results":[{"projectId":"p1","threadId":"lead1","threadTitle":"Demo","messageId":"m1",` +
		`"snippet":"请检查 API 超时问题","role":"user","createdAt":"2023-11-14T22:13:20Z"}]}`
	diff := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"branch":"main","ahead":1,"behind":2,"files":[{"path":"a.go","status":"M","additions":3,"deletions":1,"diff":"@@"}]}`
	list := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"files":[{"path":"src","name":"src","type":"dir"},{"path":"README.md","name":"README.md","type":"file","size":27}],"truncated":true}`
	read := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"binary":false,"content":"# Demo\n","filePath":"README.md","totalLines":2,"truncated":false}`
	screen := `{"State":null,"Revision":"","ID":"","Text":"fake screen\n","Error":"","Messages":null,"Dirs":null,"Root":""}`
	workerDiff := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":null,"Dirs":null,"Root":"",` +
		`"branch":"feat/worker","ahead":0,"behind":0,"files":[{"path":"worker.go","status":"A","additions":5,"deletions":0,"diff":"+x"}]}`
	workerSnap := realSnapshotJSON("p1", realProjectJSON("p1", "Demo", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":"pane-lead"}],`+
			`"Features":[{"ID":"f1","Title":"Task","Status":"doing","Threads":[{"ID":"w1","Agent":"codex","Pane":"pane-w1","N":1,"Task":"work","Dir":"/tmp/missing-worktree","Branch":"feat/worker"}]}]`), "")
	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return workerSnap
		case "searchMessages":
			return search
		case "projectDiff":
			if q.Thread == "w1" {
				return workerDiff
			}
			return diff
		case "listProjectFiles":
			return list
		case "readFile":
			return read
		case "screen":
			return screen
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

	// searchMessages returns a bare array and includes the timestamp field the
	// SearchView adapter reads (while keeping createdAt from the RPC).
	status, rawSearch := postJSONArray(t, httpSrv.URL, "searchMessages", map[string]any{"query": "api"})
	if status != http.StatusOK || len(rawSearch) != 1 {
		t.Fatalf("search = %d %+v", status, rawSearch)
	}
	sr := rawSearch[0].(map[string]any)
	if sr["timestamp"] != "2023-11-14T22:13:20Z" || sr["createdAt"] != "2023-11-14T22:13:20Z" ||
		sr["threadTitle"] != "Demo" || sr["role"] != "user" || sr["projectId"] != "p1" {
		t.Fatalf("search result = %+v", sr)
	}

	diffOut := mustOK(t, httpSrv.URL, "getProjectDiff", map[string]any{"projectId": "p1"})
	if diffOut["branch"] != "main" || diffOut["ahead"].(float64) != 1 || diffOut["behind"].(float64) != 2 {
		t.Fatalf("diff = %+v", diffOut)
	}
	if files := diffOut["files"].([]any); len(files) != 1 || files[0].(map[string]any)["additions"].(float64) != 3 {
		t.Fatalf("diff files = %+v", diffOut["files"])
	}

	listOut := mustOK(t, httpSrv.URL, "listProjectFiles", map[string]any{"projectId": "p1"})
	if listOut["truncated"] != true || len(listOut["files"].([]any)) != 2 {
		t.Fatalf("listProjectFiles = %+v", listOut)
	}
	readOut := mustOK(t, httpSrv.URL, "readFile", map[string]any{"projectId": "p1", "path": "README.md"})
	if readOut["filePath"] != "README.md" || readOut["content"] != "# Demo\n" || readOut["totalLines"].(float64) != 2 || readOut["binary"] != false {
		t.Fatalf("readFile = %+v", readOut)
	}

	scr := mustOK(t, httpSrv.URL, "getScreen", map[string]any{"projectId": "p1"})
	if scr["text"] != "fake screen\n" {
		t.Fatalf("getScreen = %+v", scr)
	}

	// Worker detail uses projectDiff for the thread worktree, not local git.
	wd := mustOK(t, httpSrv.URL, "getWorkerDetail", map[string]any{"threadId": "w1"})
	git := wd["git"].(map[string]any)
	if git["branch"] != "feat/worker" || len(git["files"].([]any)) != 1 {
		t.Fatalf("worker git = %+v", git)
	}

}

func TestRPCBridgeRealScreenUnavailableIsEmpty(t *testing.T) {
	snap := realSnapshotJSON("p1", realProjectJSON("p1", "Demo", 1,
		`,"PrimaryID":"lead1","ProjectThreads":[{"ID":"lead1","Agent":"claude","Pane":""}]`), "")
	srv, _ := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			return snap
		case "screen":
			return `{"State":null,"Revision":"","ID":"","Text":"","Error":"screen failed","Messages":null,"Dirs":null,"Root":""}`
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
	status, out := postJSON(t, httpSrv.URL, "getScreen", map[string]any{"projectId": "p1"})
	if status != http.StatusOK || out["text"] != "" {
		t.Fatalf("getScreen = %d %+v, want 200 empty text", status, out)
	}
}

func TestRPCBridgeRealCreateProjectAndFirstMessageStartsMainChat(t *testing.T) {
	// First snapshot: newly created project has no main chat yet. The lead
	// agent/model from the create form are remembered and exposed in bootstrap.
	snapEmpty := realSnapshotJSON("p2", realProjectJSON("p2", "NewProj", 0, ""), "")
	createResp := realSnapshotJSON("p2", realProjectJSON("p2", "NewProj", 0, ""), "")
	createResp = strings.Replace(createResp, `"Error":""`, `"Error":"","ID":"p2"`, 1)
	snapStarted := realSnapshotJSON("p2", realProjectJSON("p2", "NewProj", 0,
		`,"PrimaryID":"newlead","ProjectThreads":[{"ID":"newlead","Agent":"codex","Pane":"pane-new","Model":"gpt-5-codex","Led":true}]`), "")
	startResp := realSnapshotJSON("p2", realProjectJSON("p2", "NewProj", 0,
		`,"PrimaryID":"newlead","ProjectThreads":[{"ID":"newlead","Agent":"codex","Pane":"pane-new","Model":"gpt-5-codex","Led":true}]`), "")
	startResp = strings.Replace(startResp, `"Error":""`, `"Error":"","ID":"newlead"`, 1)
	msgsResp := `{"State":null,"Revision":"","ID":"","Text":"","Error":"","Messages":[{"ID":"m1","Role":"user","Text":"hello","At":1700000000000}],"Dirs":null,"Root":""}`

	var started bool
	var mu sync.Mutex
	srv, seen := rawRPCDaemon(t, func(q rpc.Request) string {
		switch q.Op {
		case "snapshot":
			mu.Lock()
			startedNow := started
			mu.Unlock()
			if startedNow {
				return snapStarted
			}
			return snapEmpty
		case "create":
			return createResp
		case "start":
			mu.Lock()
			started = true
			mu.Unlock()
			return startResp
		case "messages":
			return msgsResp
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

	created := mustOK(t, httpSrv.URL, "createProject", map[string]any{
		"name": "NewProj", "path": "/tmp/newproj", "leadAgent": "codex", "leadModel": "gpt-5-codex",
	})
	if created["id"] != "p2" || created["leadAgent"] != "codex" || created["leadModel"] != "gpt-5-codex" {
		t.Fatalf("createProject = %+v", created)
	}
	// Bootstrap before the first message keeps the chosen lead visible.
	boot := mustOK(t, httpSrv.URL, "getBootstrap", map[string]any{})
	projects := boot["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	proj := projects[0].(map[string]any)
	if proj["leadAgent"] != "codex" || proj["leadModel"] != "gpt-5-codex" {
		t.Fatalf("project lead prefs lost: %+v", proj)
	}
	if threads := boot["threads"].([]any); len(threads) != 0 {
		t.Fatalf("new project should have no worker threads: %+v", threads)
	}

	sent := mustOK(t, httpSrv.URL, "sendMessage", map[string]any{
		"projectId": "p2", "text": "hello", "model": "gpt-5-codex",
	})
	if sent["ok"] != true {
		t.Fatalf("sendMessage = %+v", sent)
	}
	var sawStart, sawSend bool
	for _, q := range seen() {
		if q.Op == "start" {
			sawStart = true
			if q.Project != "p2" || q.Agent != "codex" || q.Model != "gpt-5-codex" || q.Text != "hello" {
				t.Fatalf("start request = %+v", q)
			}
		}
		if q.Op == "send" {
			sawSend = true
		}
	}
	if !sawStart || sawSend {
		t.Fatalf("first message must use start, not send: start=%v send=%v seen=%+v", sawStart, sawSend, seen())
	}
}

func postJSONArray(t *testing.T, base, method string, body any) (int, []any) {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(base+"/api/"+method, "application/json", strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s returned non-array JSON (%d): %s: %v", method, resp.StatusCode, raw, err)
	}
	return resp.StatusCode, out
}

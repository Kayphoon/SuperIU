package webui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func postJSON(t *testing.T, base, method string, body any) (int, map[string]any) {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal %s: %v", method, err)
	}
	resp, err := http.Post(base+"/api/"+method, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("POST %s: %v", method, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", method, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s returned non-object JSON (%d): %s: %v", method, resp.StatusCode, raw, err)
	}
	return resp.StatusCode, out
}

func mustOK(t *testing.T, base, method string, body any) map[string]any {
	t.Helper()
	status, out := postJSON(t, base, method, body)
	if status != http.StatusOK {
		t.Fatalf("%s: status %d, body %v", method, status, out)
	}
	return out
}

func requestWithOrigin(t *testing.T, method, rawURL, origin string, body any) (int, http.Header, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, rawURL, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, resp.Header, out
}

func TestMockBridgeHTTPEndpoints(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	// OPTIONS without Origin (non-browser client) is allowed, without ACAO.
	req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/api/getBootstrap", nil)
	optResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS: %v", err)
	}
	optResp.Body.Close()
	if optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d", optResp.StatusCode)
	}
	if got := optResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("OPTIONS without Origin ACAO = %q, want empty", got)
	}

	boot := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	projects := boot["projects"].([]any)
	if len(projects) != 3 {
		t.Fatalf("projects = %d, want 3", len(projects))
	}
	if got := len(boot["threads"].([]any)); got != 8 {
		t.Fatalf("threads = %d, want 8", got)
	}
	if got := len(boot["tasks"].([]any)); got != 6 {
		t.Fatalf("tasks = %d, want 6", got)
	}
	if got := len(boot["inbox"].([]any)); got != 3 {
		t.Fatalf("inbox = %d, want 3", got)
	}
	if got := len(boot["models"].([]any)); got == 0 {
		t.Fatal("models is empty")
	}
	conn := boot["connection"].(map[string]any)
	if conn["ok"] != true || !strings.Contains(conn["label"].(string), "Mock") {
		t.Fatalf("connection = %v", conn)
	}
	if boot["activeProjectId"] != "p1" {
		t.Fatalf("activeProjectId = %v", boot["activeProjectId"])
	}

	msgs := mustOK(t, srv.URL, "getMessages", map[string]any{"projectId": "p1"})
	msgList := msgs["messages"].([]any)
	if len(msgList) < 20 {
		t.Fatalf("main chat messages = %d, want >= 20", len(msgList))
	}
	if msgs["hasMore"] != false {
		t.Fatalf("hasMore = %v", msgs["hasMore"])
	}

	detail := mustOK(t, srv.URL, "getWorkerDetail", map[string]any{"threadId": "t1"})
	if detail["thread"].(map[string]any)["id"] != "t1" {
		t.Fatalf("worker thread = %v", detail["thread"])
	}
	if len(detail["messages"].([]any)) == 0 {
		t.Fatal("worker messages empty")
	}
	if len(detail["git"].(map[string]any)["files"].([]any)) != 3 {
		t.Fatalf("worker git files = %v", detail["git"])
	}
	if len(detail["todos"].([]any)) != 4 {
		t.Fatalf("worker todos = %v", detail["todos"])
	}

	taskDetail := mustOK(t, srv.URL, "getTaskDetail", map[string]any{"taskId": "task1"})
	if taskDetail["task"].(map[string]any)["id"] != "task1" {
		t.Fatalf("task = %v", taskDetail["task"])
	}
	if len(taskDetail["threads"].([]any)) != 2 {
		t.Fatalf("task threads = %d, want 2", len(taskDetail["threads"].([]any)))
	}
	if len(taskDetail["diff"].([]any)) != 3 {
		t.Fatalf("task diff = %d, want 3", len(taskDetail["diff"].([]any)))
	}

	ctxData := mustOK(t, srv.URL, "getContext", map[string]any{"projectId": "p1"})
	notes := ctxData["notes"].([]any)
	files := ctxData["files"].([]any)
	if len(notes) != 4 || len(files) != 3 {
		t.Fatalf("context notes/files = %d/%d, want 4/3", len(notes), len(files))
	}
	pinned := 0
	previews := 0
	for _, f := range files {
		fm := f.(map[string]any)
		if fm["pinned"] == true {
			pinned++
		}
		if s, _ := fm["preview"].(string); s != "" {
			previews++
		}
	}
	if pinned != 2 || previews < 2 {
		t.Fatalf("context pinned=%d previews=%d, want pinned 2 and previews >=2", pinned, previews)
	}

	diff := mustOK(t, srv.URL, "getProjectDiff", map[string]any{"projectId": "p1"})
	if diff["branch"] != "feat/webui-shell" {
		t.Fatalf("diff branch = %v", diff["branch"])
	}
	diffFiles := diff["files"].([]any)
	if len(diffFiles) != 3 {
		t.Fatalf("diff files = %d, want 3", len(diffFiles))
	}
	if !strings.Contains(diffFiles[0].(map[string]any)["diff"].(string), "@@") {
		t.Fatalf("diff missing unified hunk: %v", diffFiles[0])
	}

	beforeMsgs := len(msgList)
	sent := mustOK(t, srv.URL, "sendMessage", map[string]any{
		"projectId": "p1", "text": "hello from test", "model": "claude-opus-4-6",
	})
	sentMsg := sent["message"].(map[string]any)
	if sent["ok"] != true || sentMsg["id"] == "" || sentMsg["role"] != "user" {
		t.Fatalf("sendMessage = %v", sent)
	}
	if parts := sentMsg["parts"].([]any); len(parts) == 0 || parts[0].(map[string]any)["text"] != "hello from test" {
		t.Fatalf("sendMessage message parts = %v", sentMsg["parts"])
	}
	afterMsgs := mustOK(t, srv.URL, "getMessages", map[string]any{"projectId": "p1"})
	if got := len(afterMsgs["messages"].([]any)); got != beforeMsgs+2 {
		t.Fatalf("messages after send = %d, want %d", got, beforeMsgs+2)
	}

	if out := mustOK(t, srv.URL, "interrupt", map[string]any{"projectId": "p1", "threadId": "t1"}); out["ok"] != true {
		t.Fatalf("interrupt = %v", out)
	}
	interrupted := mustOK(t, srv.URL, "getWorkerDetail", map[string]any{"threadId": "t1"})
	if interrupted["thread"].(map[string]any)["status"] != "idle" {
		t.Fatalf("interrupted status = %v", interrupted["thread"].(map[string]any)["status"])
	}

	if out := mustOK(t, srv.URL, "answerInbox", map[string]any{"inboxId": "inbox-1", "optionIndex": 1}); out["ok"] != true {
		t.Fatalf("answerInbox = %v", out)
	}
	boot2 := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	if got := len(boot2["inbox"].([]any)); got != 2 {
		t.Fatalf("inbox after answer = %d, want 2", got)
	}

	created := mustOK(t, srv.URL, "createTask", map[string]any{
		"projectId": "p1", "title": "测试任务", "description": "来自测试",
	})
	taskID, _ := created["id"].(string)
	if taskID == "" || created["status"] != "todo" {
		t.Fatalf("createTask = %v", created)
	}
	boot3 := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	if got := len(boot3["tasks"].([]any)); got != 7 {
		t.Fatalf("tasks after create = %d, want 7", got)
	}
	if out := mustOK(t, srv.URL, "updateTaskStatus", map[string]any{"taskId": taskID, "status": "done"}); out["ok"] != true {
		t.Fatalf("updateTaskStatus = %v", out)
	}
	updatedTask := mustOK(t, srv.URL, "getTaskDetail", map[string]any{"taskId": taskID})
	if updatedTask["task"].(map[string]any)["status"] != "done" {
		t.Fatalf("updated task = %v", updatedTask["task"])
	}

	rem := mustOK(t, srv.URL, "remember", map[string]any{"projectId": "p1", "text": "新记忆测试"})
	if rem["ok"] != true || rem["note"].(map[string]any)["id"] == "" {
		t.Fatalf("remember = %v", rem)
	}
	note := rem["note"].(map[string]any)
	ctxAfterRemember := mustOK(t, srv.URL, "getContext", map[string]any{"projectId": "p1"})
	if got := len(ctxAfterRemember["notes"].([]any)); got != 5 {
		t.Fatalf("notes after remember = %d, want 5", got)
	}
	edited := mustOK(t, srv.URL, "editMemory", map[string]any{
		"projectId": "p1", "id": note["id"], "text": "修改后的记忆", "rev": note["rev"],
	})
	if edited["ok"] != true || edited["note"].(map[string]any)["text"] != "修改后的记忆" {
		t.Fatalf("editMemory = %v", edited)
	}
	ctxAfterEdit := mustOK(t, srv.URL, "getContext", map[string]any{"projectId": "p1"})
	foundEdited := false
	for _, n := range ctxAfterEdit["notes"].([]any) {
		if n.(map[string]any)["text"] == "修改后的记忆" {
			foundEdited = true
		}
	}
	if !foundEdited {
		t.Fatal("edited memory not found in context")
	}

	if out := mustOK(t, srv.URL, "setPinnedFile", map[string]any{
		"projectId": "p1", "path": "web/src/api/types.ts", "pinned": false,
	}); out["ok"] != true {
		t.Fatalf("setPinnedFile = %v", out)
	}
	if out := mustOK(t, srv.URL, "addContextFile", map[string]any{"projectId": "p1", "path": "docs/new.md"}); out["ok"] != true {
		t.Fatalf("addContextFile = %v", out)
	}
	ctxFiles := mustOK(t, srv.URL, "getContext", map[string]any{"projectId": "p1"})
	if got := len(ctxFiles["files"].([]any)); got != 4 {
		t.Fatalf("files after add = %d, want 4", got)
	}
	if out := mustOK(t, srv.URL, "removeContextFile", map[string]any{"projectId": "p1", "path": "docs/new.md"}); out["ok"] != true {
		t.Fatalf("removeContextFile = %v", out)
	}
	ctxFiles2 := mustOK(t, srv.URL, "getContext", map[string]any{"projectId": "p1"})
	if got := len(ctxFiles2["files"].([]any)); got != 3 {
		t.Fatalf("files after remove = %d, want 3", got)
	}

	proj := mustOK(t, srv.URL, "createProject", map[string]any{
		"name": "TestProj", "path": "/tmp/testproj", "machine": "本机", "leadAgent": "pi", "leadModel": "pi-4",
	})
	if proj["id"] == "" || proj["name"] != "TestProj" {
		t.Fatalf("createProject = %v", proj)
	}
	boot4 := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	if got := len(boot4["projects"].([]any)); got != 4 {
		t.Fatalf("projects after create = %d, want 4", got)
	}

	if out := mustOK(t, srv.URL, "setLead", map[string]any{
		"projectId": "p1", "agent": "codex", "model": "gpt-5.3-codex",
	}); out["ok"] != true {
		t.Fatalf("setLead = %v", out)
	}
	boot5 := mustOK(t, srv.URL, "getBootstrap", map[string]any{})
	for _, p := range boot5["projects"].([]any) {
		pm := p.(map[string]any)
		if pm["id"] == "p1" {
			if pm["leadAgent"] != "codex" || pm["leadModel"] != "gpt-5.3-codex" {
				t.Fatalf("lead after setLead = %v", pm)
			}
		}
	}

	if out := mustOK(t, srv.URL, "setRightPanel", map[string]any{"width": 420, "open": true}); out["ok"] != true {
		t.Fatalf("setRightPanel = %v", out)
	}
}

func TestSSEPushEvents(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE content-type = %q", ct)
	}

	eventCh := make(chan PushEvent, 4)
	readErr := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev PushEvent
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				readErr <- err
				return
			}
			eventCh <- ev
		}
		readErr <- scanner.Err()
	}()

	// Give the handler a moment to finish subscribing before triggering.
	time.Sleep(50 * time.Millisecond)
	if out := mustOK(t, srv.URL, "remember", map[string]any{"projectId": "p1", "text": "SSE 测试记忆"}); out["ok"] != true {
		t.Fatalf("remember = %v", out)
	}

	select {
	case ev := <-eventCh:
		if ev.Type != "context" || ev.ProjectID != "p1" {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case err := <-readErr:
		t.Fatalf("SSE read error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for context SSE event")
	}
}

func TestProgressCardSerialization(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	status, msgs := postJSON(t, srv.URL, "getMessages", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("getMessages status = %d", status)
	}
	var sawThinking, sawTextMarkdown, sawToolDone, sawToolRunning, sawToolEdit, sawToolError, sawProgress, sawReport bool
	for _, rawMsg := range msgs["messages"].([]any) {
		msg := rawMsg.(map[string]any)
		for _, rawPart := range msg["parts"].([]any) {
			part := rawPart.(map[string]any)
			typ, _ := part["type"].(string)
			switch typ {
			case "thinking":
				if part["text"].(string) != "" && part["durationMs"].(float64) > 0 {
					sawThinking = true
				}
			case "text":
				text, _ := part["text"].(string)
				if strings.Contains(text, "# ") && strings.Contains(text, "```") && strings.Contains(text, "| ---") {
					sawTextMarkdown = true
				}
			case "tool":
				tool, ok := part["tool"].(map[string]any)
				if !ok {
					t.Fatalf("tool part missing nested tool: %v", part)
				}
				if tool["name"] == "Bash" && tool["status"] == "done" {
					sawToolDone = true
				}
				if tool["name"] == "Bash" && tool["status"] == "running" {
					sawToolRunning = true
				}
				if tool["name"] == "Edit" && tool["additions"].(float64) > 0 && tool["deletions"].(float64) > 0 {
					sawToolEdit = true
				}
				if tool["status"] == "error" {
					sawToolError = true
				}
			case "progress_card":
				// Must be flat: batchId/items live on the part itself, never
				// under a nested progress_card wrapper.
				if _, nested := part["progress_card"]; nested {
					t.Fatalf("progress_card is nested: %v", part)
				}
				items, ok := part["items"].([]any)
				if !ok || len(items) == 0 {
					t.Fatalf("progress items = %v", part["items"])
				}
				for _, rawItem := range items {
					item := rawItem.(map[string]any)
					for _, key := range []string{"threadId", "title", "agent", "status", "stepDone", "stepTotal", "currentLine"} {
						if _, ok := item[key]; !ok {
							t.Fatalf("progress item missing %q: %v", key, item)
						}
					}
				}
				if part["batchId"] == "b1" {
					if part["summary"] != "4 threads" {
						t.Fatalf("summary = %v", part["summary"])
					}
					if part["doneCount"].(float64) != 2 || part["totalCount"].(float64) != 4 {
						t.Fatalf("progress counts = %v/%v", part["doneCount"], part["totalCount"])
					}
					if len(items) != 4 {
						t.Fatalf("progress b1 items = %d, want 4", len(items))
					}
					sawProgress = true
				}
			case "report":
				for _, key := range []string{"threadId", "threadTitle", "taskId", "summary", "status"} {
					if _, ok := part[key]; !ok {
						t.Fatalf("report part missing %q: %v", key, part)
					}
				}
				sawReport = true
			}
		}
	}
	if !sawThinking || !sawTextMarkdown || !sawToolDone || !sawToolRunning || !sawToolEdit || !sawToolError || !sawProgress || !sawReport {
		t.Fatalf("missing part kinds: thinking=%v text=%v toolDone=%v toolRunning=%v toolEdit=%v toolError=%v progress=%v report=%v",
			sawThinking, sawTextMarkdown, sawToolDone, sawToolRunning, sawToolEdit, sawToolError, sawProgress, sawReport)
	}
}

func TestBridgeScriptAndIndexInjection(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/bridge.js")
	if err != nil {
		t.Fatalf("GET /bridge.js: %v", err)
	}
	defer resp.Body.Close()
	js, _ := io.ReadAll(resp.Body)
	script := string(js)
	if !strings.Contains(script, "window.superiu") {
		t.Fatal("bridge.js does not define window.superiu")
	}
	for _, method := range []string{
		"getBootstrap", "getMessages", "getWorkerDetail", "getTaskDetail", "getContext",
		"getProjectDiff", "sendMessage", "interrupt", "answerInbox", "createTask",
		"updateTaskStatus", "remember", "editMemory", "setPinnedFile", "addContextFile",
		"removeContextFile", "createProject", "setLead", "setRightPanel", "onEvent",
		"enqueueMessage", "editQueuedMessage", "discardQueuedMessage", "resendQueuedMessage",
		"steerMessage", "resumeQueue", "verifyQueuedMessage",
	} {
		if !strings.Contains(script, method) {
			t.Fatalf("bridge.js missing method %s", method)
		}
	}
	if !strings.Contains(script, "/api/events") || !strings.Contains(script, "EventSource") {
		t.Fatal("bridge.js onEvent does not use EventSource /api/events")
	}

	idxResp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer idxResp.Body.Close()
	html, _ := io.ReadAll(idxResp.Body)
	idx := string(html)
	tagPos := strings.Index(idx, `<script src="/bridge.js"></script>`)
	headEnd := strings.Index(strings.ToLower(idx), "</head>")
	if tagPos < 0 || headEnd < 0 || tagPos > headEnd {
		t.Fatalf("bridge.js script not injected before </head>: %s", idx)
	}
}

func TestRPCBridgeMapsSnapshotAndWrites(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []rpc.Request
	)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		state := &projects.State{
			Active: "p1",
			Projects: []projects.Project{{
				ID: "p1", Name: "SuperIU", Root: "/tmp/superiu-rpc-test",
				Instructions: "do the thing",
				Notes:        []projects.Note{{ID: "n1", Text: "remember this", At: 1700000000000}},
				Files:        []projects.ContextFile{{Path: "README.md", Pinned: true}},
				ProjectThreads: []projects.Thread{{
					ID: "lead1", Agent: "claude", Model: "claude-opus-4-6", N: 1, CreatedAt: 1700000000000,
				}},
				Features: []projects.Feature{{
					ID: "f1", Title: "Skeleton", Notes: "task notes", Status: "doing",
					UpdatedAt: 1700000000000,
					Threads: []projects.Thread{{
						ID: "w1", Agent: "codex", Model: "gpt-5.3-codex", N: 2, Batch: "b1",
						Branch: "feat/x", CreatedAt: 1700000001000,
					}},
				}},
				PrimaryID: "lead1",
			}},
		}
		live := map[string]rpc.Live{
			"lead1": {Thread: "lead1", State: "working", Step: "thinking"},
			"w1": {
				Thread: "w1", State: "needs_you", Step: "waiting",
				Todos: []harness.Todo{{Text: "a", State: "done"}, {Text: "b", State: "pending"}},
				Ask:   &harness.Ask{ID: "ask1", Question: "Continue?", Options: []harness.Option{{Label: "Yes"}, {Label: "No"}}},
			},
		}
		resp := rpc.Response{Protocol: rpc.Protocol, Revision: "rev1", State: state, Live: live}
		switch q.Op {
		case "messages":
			resp.Messages = []harness.Message{{ID: "m1", Role: "assistant", Text: "hello", At: 1700000002000}}
		case "send":
			resp.Delivery = "sent"
		case "task":
			resp.Task = &rpc.Task{Summary: "summary", Outputs: []rpc.Output{{Path: "a.go", Kind: "code", Status: "M", Added: 2, Removed: 1, Preview: "@@"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()

	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatalf("NewRPCBridge: %v", err)
	}
	defer bridge.Close()
	ctx := context.Background()

	boot, err := bridge.GetBootstrap(ctx)
	if err != nil {
		t.Fatalf("GetBootstrap: %v", err)
	}
	if len(boot.Projects) != 1 || boot.Projects[0].LeadAgent != "claude" || boot.Projects[0].LeadStatus != "working" {
		t.Fatalf("projects = %+v", boot.Projects)
	}
	if len(boot.Threads) != 1 || len(boot.Tasks) != 1 || len(boot.Inbox) != 1 {
		t.Fatalf("threads/tasks/inbox = %d/%d/%d", len(boot.Threads), len(boot.Tasks), len(boot.Inbox))
	}
	if boot.Threads[0].ID == "lead1" {
		t.Fatalf("main chat leaked into worker threads: %+v", boot.Threads)
	}
	if boot.Inbox[0].Title != "Continue?" || len(boot.Inbox[0].Options) != 2 {
		t.Fatalf("inbox = %+v", boot.Inbox[0])
	}
	for _, th := range boot.Threads {
		if th.ID == "w1" {
			if th.Status != "needs_input" || th.StepDone != 1 || th.StepTotal != 2 || th.Batch != "b1" {
				t.Fatalf("worker thread = %+v", th)
			}
		}
	}

	msgs, err := bridge.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs.Messages) != 1 || msgs.Messages[0].Parts[0].Text != "hello" {
		t.Fatalf("messages = %+v", msgs.Messages)
	}

	events := make(chan PushEvent, 16)
	unsub, err := bridge.OnEvent(func(ev PushEvent) { events <- ev })
	if err != nil {
		t.Fatalf("OnEvent: %v", err)
	}
	defer unsub()

	if _, err := bridge.SendMessage(ctx, SendMessageParams{ProjectID: "p1", Text: "hi"}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	gotMessagesEvent := false
	deadline := time.After(2 * time.Second)
	for !gotMessagesEvent {
		select {
		case ev := <-events:
			if ev.Type == "messages" {
				if ev.ProjectID != "p1" || ev.ThreadID != "" {
					t.Fatalf("messages event project/thread = %q/%q, want p1/\"\"", ev.ProjectID, ev.ThreadID)
				}
				if len(ev.Messages) != 1 || ev.Messages[0].Parts[0].Text != "hello" {
					t.Fatalf("messages event payload = %+v", ev.Messages)
				}
				gotMessagesEvent = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for messages event after SendMessage")
		}
	}
	taskDetail, err := bridge.GetTaskDetail(ctx, TaskDetailParams{TaskID: "f1"})
	if err != nil {
		t.Fatalf("GetTaskDetail: %v", err)
	}
	if len(taskDetail.Diff) != 1 || taskDetail.Diff[0].Additions != 2 {
		t.Fatalf("task diff = %+v", taskDetail.Diff)
	}
	ctxData, err := bridge.GetContext(ctx, ProjectParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("GetContext: %v", err)
	}
	if len(ctxData.Notes) != 1 || len(ctxData.Files) != 1 {
		t.Fatalf("context = %+v", ctxData)
	}

	mu.Lock()
	defer mu.Unlock()
	sawSend := false
	for _, q := range seen {
		if q.Op == "send" && q.Project == "p1" && q.Thread == "lead1" && q.Text == "hi" {
			sawSend = true
		}
		if q.Op == "messages" && q.Project != "p1" {
			t.Fatalf("messages request missing project: %+v", q)
		}
	}
	if !sawSend {
		t.Fatalf("no send request with resolved main thread: %+v", seen)
	}
}

func TestCORSOriginPolicy(t *testing.T) {
	srv := httptest.NewServer(NewHTTPServer(NewMockBridge()))
	defer srv.Close()
	origin := srv.URL // http://127.0.0.1:<port>
	evil := "https://evil.example.com"

	status, hdr, body := requestWithOrigin(t, http.MethodPost, srv.URL+"/api/sendMessage", evil,
		map[string]any{"projectId": "p1", "text": "pwn"})
	if status != http.StatusForbidden || body["error"] != "forbidden origin" {
		t.Fatalf("evil POST = %d %v, want 403 forbidden origin", status, body)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("evil POST ACAO = %q, want empty", got)
	}

	status, hdr, body = requestWithOrigin(t, http.MethodOptions, srv.URL+"/api/sendMessage", evil, nil)
	if status != http.StatusForbidden || body["error"] != "forbidden origin" {
		t.Fatalf("evil OPTIONS = %d %v, want 403 forbidden origin", status, body)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("evil OPTIONS ACAO = %q, want empty", got)
	}

	status, hdr, body = requestWithOrigin(t, http.MethodPost, srv.URL+"/api/sendMessage", origin,
		map[string]any{"projectId": "p1", "text": "same origin"})
	if status != http.StatusOK || body["ok"] != true {
		t.Fatalf("same-origin POST = %d %v", status, body)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("same-origin ACAO = %q, want %q", got, origin)
	}
	if !strings.Contains(hdr.Get("Vary"), "Origin") {
		t.Fatalf("same-origin Vary = %q, want Origin", hdr.Get("Vary"))
	}

	status, hdr, body = requestWithOrigin(t, http.MethodOptions, srv.URL+"/api/getBootstrap", origin, nil)
	if status != http.StatusNoContent {
		t.Fatalf("same-origin OPTIONS = %d %v, want 204", status, body)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("same-origin OPTIONS ACAO = %q, want %q", got, origin)
	}

	status, hdr, _ = requestWithOrigin(t, http.MethodPost, srv.URL+"/api/getBootstrap", "", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("no-Origin POST = %d, want 200", status)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("no-Origin ACAO = %q, want empty", got)
	}

	status, _, _ = requestWithOrigin(t, http.MethodPost, srv.URL+"/api/getBootstrap", "http://127.0.0.1:1", map[string]any{})
	if status != http.StatusForbidden {
		t.Fatalf("different loopback port POST = %d, want 403", status)
	}

	allowed := "http://dev.local:5173"
	allowedSrv := httptest.NewServer(NewHTTPServerWithAllowedOrigin(NewMockBridge(), allowed))
	defer allowedSrv.Close()
	status, hdr, _ = requestWithOrigin(t, http.MethodPost, allowedSrv.URL+"/api/getBootstrap", allowed, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("allowed-origin POST = %d, want 200", status)
	}
	if got := hdr.Get("Access-Control-Allow-Origin"); got != allowed {
		t.Fatalf("allowed-origin ACAO = %q, want %q", got, allowed)
	}
	status, _, _ = requestWithOrigin(t, http.MethodPost, allowedSrv.URL+"/api/getBootstrap", evil, map[string]any{})
	if status != http.StatusForbidden {
		t.Fatalf("evil POST on allowed server = %d, want 403", status)
	}
}

func TestMockSendMessageReturnsUserAndSSEBroadcast(t *testing.T) {
	srv := httptest.NewServer(NewHTTPServer(NewMockBridge()))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()
	eventCh := make(chan PushEvent, 8)
	readErr := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev PushEvent
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				readErr <- err
				return
			}
			eventCh <- ev
		}
		readErr <- scanner.Err()
	}()
	time.Sleep(50 * time.Millisecond)

	status, sent := postJSON(t, srv.URL, "sendMessage", map[string]any{
		"projectId": "p1", "threadId": "", "text": "SSE 消息测试",
	})
	if status != http.StatusOK {
		t.Fatalf("sendMessage status = %d", status)
	}
	msg := sent["message"].(map[string]any)
	if msg["role"] != "user" {
		t.Fatalf("SendMessageResult.Message role = %v, want user", msg["role"])
	}
	if parts := msg["parts"].([]any); len(parts) == 0 || parts[0].(map[string]any)["text"] != "SSE 消息测试" {
		t.Fatalf("SendMessageResult.Message parts = %v", msg["parts"])
	}

	select {
	case ev := <-eventCh:
		if ev.Type != "messages" || ev.ProjectID != "p1" || ev.ThreadID != "" {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
		if len(ev.Messages) != 2 {
			t.Fatalf("messages event len = %d, want 2", len(ev.Messages))
		}
		if ev.Messages[0].Role != "user" || ev.Messages[1].Role != "assistant" {
			t.Fatalf("messages event roles = %q/%q", ev.Messages[0].Role, ev.Messages[1].Role)
		}
		if ev.Messages[0].Parts[0].Text != "SSE 消息测试" {
			t.Fatalf("messages event user text = %q", ev.Messages[0].Parts[0].Text)
		}
	case err := <-readErr:
		t.Fatalf("SSE read error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for messages SSE event")
	}
}

func TestRPCBridgeToolCallResultPairing(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != rpc.Endpoint || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q rpc.Request
		_ = json.NewDecoder(r.Body).Decode(&q)
		resp := rpc.Response{State: &projects.State{
			Active: "p1",
			Projects: []projects.Project{{
				ID: "p1", Name: "SuperIU", PrimaryID: "lead1",
				ProjectThreads: []projects.Thread{{ID: "lead1"}},
			}},
		}}
		switch q.Op {
		case "messages":
			resp.Messages = []harness.Message{
				{ID: "call-1", Role: "tool", Kind: "run", Title: "运行 go test", Text: `{"command":"go test"}`, At: 1700000000000},
				{ID: "res-1", Role: "tool", Kind: "result", Text: "ok", At: 1700000001000},
				{ID: "call-2", Role: "tool", Kind: "edit", Title: "改 main.go", Text: `{"file_path":"main.go"}`, At: 1700000002000},
				{ID: "res-2", Role: "tool", Kind: "result", Text: "boom", Failed: true, At: 1700000003000},
				{ID: "res-3", Role: "tool", Kind: "result", Text: "orphan output", At: 1700000004000},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()

	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatalf("NewRPCBridge: %v", err)
	}
	defer bridge.Close()
	res, err := bridge.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1", ThreadID: "lead1"})
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(res.Messages) != 3 {
		t.Fatalf("messages = %d, want 3 (2 paired calls + 1 orphan result): %+v", len(res.Messages), res.Messages)
	}
	checks := []struct {
		idx     int
		name    string
		status  string
		result  string
		summary string
	}{
		{0, "运行 go test", "done", "ok", ""},
		{1, "改 main.go", "error", "boom", ""},
		{2, "Result", "done", "orphan output", "工具返回结果"},
	}
	for _, c := range checks {
		msg := res.Messages[c.idx]
		if len(msg.Parts) != 1 || msg.Parts[0].Tool == nil {
			t.Fatalf("message %d parts = %+v, want one tool part", c.idx, msg.Parts)
		}
		tool := msg.Parts[0].Tool
		if tool.Name == "" {
			t.Fatalf("message %d tool has empty name", c.idx)
		}
		if tool.Name != c.name || tool.Status != c.status || tool.Result != c.result {
			t.Fatalf("message %d tool = %+v, want name=%q status=%q result=%q", c.idx, tool, c.name, c.status, c.result)
		}
		if c.summary != "" && tool.Summary != c.summary {
			t.Fatalf("message %d summary = %q, want %q", c.idx, tool.Summary, c.summary)
		}
	}
	for _, msg := range res.Messages {
		for _, part := range msg.Parts {
			if part.Type == "tool" && (part.Tool == nil || part.Tool.Name == "") {
				t.Fatalf("found tool part with empty name: %+v", part)
			}
		}
	}
}

func TestGetMessagesPagination(t *testing.T) {
	mock := NewMockBridge()
	full, err := mock.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("GetMessages full: %v", err)
	}
	if len(full.Messages) < 20 {
		t.Fatalf("full messages = %d, want >= 20", len(full.Messages))
	}
	page, err := mock.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1", Limit: 5})
	if err != nil {
		t.Fatalf("GetMessages limit: %v", err)
	}
	if len(page.Messages) != 5 || !page.HasMore {
		t.Fatalf("limit page len=%d hasMore=%v, want 5/true", len(page.Messages), page.HasMore)
	}
	beforeID := full.Messages[3].ID
	older, err := mock.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1", Before: beforeID})
	if err != nil {
		t.Fatalf("GetMessages before: %v", err)
	}
	if len(older.Messages) != 3 {
		t.Fatalf("before page len = %d, want 3", len(older.Messages))
	}
	cut, trimmed := paginateMessages(full.Messages, full.Messages[len(full.Messages)-1].ID, 3)
	if len(cut) != 3 || !trimmed {
		t.Fatalf("paginateMessages = len %d trimmed %v, want 3/true", len(cut), trimmed)
	}
}

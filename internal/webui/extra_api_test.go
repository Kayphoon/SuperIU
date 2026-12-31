package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestMockExtraEndpoints(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	// readFile: normal text file.
	read := mustOK(t, srv.URL, "readFile", map[string]any{
		"projectId": "p1", "path": "internal/webui/extra_api.go",
	})
	if read["filePath"] != "internal/webui/extra_api.go" {
		t.Fatalf("readFile filePath = %v", read["filePath"])
	}
	content, _ := read["content"].(string)
	if !strings.Contains(content, "package webui") || strings.Count(content, "\n") < 25 {
		t.Fatalf("readFile content is not a ~30 line Go snippet: %q", content)
	}
	if read["truncated"] != false || read["binary"] != false {
		t.Fatalf("readFile flags = truncated:%v binary:%v", read["truncated"], read["binary"])
	}
	totalLines, _ := read["totalLines"].(float64)
	if int(totalLines) != mockCountLines(content) || totalLines < 25 {
		t.Fatalf("readFile totalLines = %v, want %d", read["totalLines"], mockCountLines(content))
	}

	// readFile: binary extensions.
	for _, p := range []string{"assets/logo.png", "web/favicon.ico"} {
		bin := mustOK(t, srv.URL, "readFile", map[string]any{"projectId": "p1", "path": p})
		if bin["binary"] != true || bin["content"] != "" || bin["totalLines"].(float64) != 0 {
			t.Fatalf("binary readFile %s = %v", p, bin)
		}
		if bin["filePath"] != p {
			t.Fatalf("binary readFile filePath = %v, want %s", bin["filePath"], p)
		}
	}

	// writeFile: simulated save.
	saved := mustOK(t, srv.URL, "writeFile", map[string]any{
		"projectId": "p1", "path": "README.md", "content": "hello\n",
	})
	if saved["ok"] != true || saved["saved"] != true || saved["filePath"] != "README.md" {
		t.Fatalf("writeFile = %v", saved)
	}
	if int(saved["bytesWritten"].(float64)) != len("hello\n") {
		t.Fatalf("writeFile bytesWritten = %v", saved["bytesWritten"])
	}

	// searchMessages: case-insensitive substring search with snippets and limit.
	search := mustOK(t, srv.URL, "searchMessages", map[string]any{
		"query": "webui", "projectId": "p1", "limit": 3,
	})
	results, ok := search["results"].([]any)
	if !ok || len(results) == 0 || len(results) > 3 {
		t.Fatalf("searchMessages results = %v", search["results"])
	}
	for _, raw := range results {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("search result is not an object: %v", raw)
		}
		if item["projectId"] != "p1" {
			t.Fatalf("search result projectId = %v", item["projectId"])
		}
		for _, key := range []string{"projectId", "threadId", "threadTitle", "messageId", "snippet", "role", "createdAt"} {
			if _, exists := item[key]; !exists {
				t.Fatalf("search result missing %q: %v", key, item)
			}
		}
		snippet, _ := item["snippet"].(string)
		if !strings.Contains(strings.ToLower(snippet), "webui") {
			t.Fatalf("search snippet = %q", snippet)
		}
		if len([]rune(snippet)) > len([]rune("webui"))+80 {
			t.Fatalf("search snippet too long (%d runes): %q", len([]rune(snippet)), snippet)
		}
		if item["role"] == "" || item["createdAt"] == "" || item["threadTitle"] == "" || item["messageId"] == "" {
			t.Fatalf("search result has empty fields: %v", item)
		}
	}
	emptySearch := mustOK(t, srv.URL, "searchMessages", map[string]any{"query": "   "})
	if list, ok := emptySearch["results"].([]any); !ok || len(list) != 0 {
		t.Fatalf("empty query results = %v", emptySearch["results"])
	}

	// listProjectFiles: root tree and directory filtering.
	root := mustOK(t, srv.URL, "listProjectFiles", map[string]any{"projectId": "p1"})
	rootFiles, ok := root["files"].([]any)
	if !ok || len(rootFiles) < 5 {
		t.Fatalf("root listProjectFiles = %v", root["files"])
	}
	rootTypes := map[string]string{}
	for _, raw := range rootFiles {
		item := raw.(map[string]any)
		p, _ := item["path"].(string)
		name, _ := item["name"].(string)
		typ, _ := item["type"].(string)
		size, hasSize := item["size"].(float64)
		if p == "" || name == "" || (typ != "dir" && typ != "file") || !hasSize {
			t.Fatalf("bad file entry: %v", item)
		}
		if typ == "file" && size <= 0 {
			t.Fatalf("file entry size = %v", item)
		}
		rootTypes[p] = typ
	}
	for _, dir := range []string{"cmd", "internal", "web"} {
		if rootTypes[dir] != "dir" {
			t.Fatalf("root missing dir %q: %v", dir, rootTypes)
		}
	}
	if rootTypes["README.md"] != "file" {
		t.Fatalf("root missing README.md: %v", rootTypes)
	}
	if root["truncated"] != false {
		t.Fatalf("root truncated = %v", root["truncated"])
	}

	sub := mustOK(t, srv.URL, "listProjectFiles", map[string]any{
		"projectId": "p1", "path": "internal/webui",
	})
	subPaths := map[string]bool{}
	for _, raw := range sub["files"].([]any) {
		item := raw.(map[string]any)
		subPaths[item["path"].(string)] = true
	}
	for _, want := range []string{"internal/webui/bridge.go", "internal/webui/extra_api.go", "internal/webui/dist"} {
		if !subPaths[want] {
			t.Fatalf("internal/webui listing missing %q: %v", want, subPaths)
		}
	}
	if subPaths["internal/webui/dist/app.js"] {
		t.Fatalf("listing should only include direct children: %v", subPaths)
	}

	subPathWins := mustOK(t, srv.URL, "listProjectFiles", map[string]any{
		"projectId": "p1", "path": "cmd", "subPath": "web/src",
	})
	subPathWinsPaths := map[string]bool{}
	for _, raw := range subPathWins["files"].([]any) {
		subPathWinsPaths[raw.(map[string]any)["path"].(string)] = true
	}
	if !subPathWinsPaths["web/src/App.tsx"] || subPathWinsPaths["cmd/webui"] {
		t.Fatalf("subPath should take precedence over path: %v", subPathWinsPaths)
	}

	// getFileDiff: mock unified diff.
	diff := mustOK(t, srv.URL, "getFileDiff", map[string]any{
		"projectId": "p1", "taskId": "task1", "path": "cmd/webui/main.go",
	})
	if diff["ok"] != true {
		t.Fatalf("getFileDiff ok = %v", diff)
	}
	diffText, _ := diff["diff"].(string)
	if !strings.Contains(diffText, "@@ -1,4 +1,5 @@") || !strings.Contains(diffText, "fmt.Println") {
		t.Fatalf("mock diff = %q", diffText)
	}
	if diff["text"] != diffText {
		t.Fatalf("mock diff text differs: %v", diff)
	}
}

func TestExtraAPIUnsupportedBridgeReturns501(t *testing.T) {
	// Embedding the Bridge interface promotes only its 20 methods, so this
	// wrapper intentionally does not implement ExtraAPIBridge.
	type bridgeOnly struct{ Bridge }
	srv := httptest.NewServer(NewHTTPServer(bridgeOnly{Bridge: NewMockBridge()}))
	defer srv.Close()

	cases := []struct {
		method string
		body   map[string]any
	}{
		{"readFile", map[string]any{"projectId": "p1", "path": "README.md"}},
		{"writeFile", map[string]any{"projectId": "p1", "path": "README.md", "content": "x"}},
		{"searchMessages", map[string]any{"query": "webui"}},
		{"listProjectFiles", map[string]any{"projectId": "p1"}},
		{"getFileDiff", map[string]any{"projectId": "p1", "taskId": "task1", "path": "README.md"}},
	}
	for _, tc := range cases {
		status, out := postJSON(t, srv.URL, tc.method, tc.body)
		if status != http.StatusNotImplemented {
			t.Fatalf("%s status = %d, body = %v", tc.method, status, out)
		}
		if msg, _ := out["error"].(string); msg == "" {
			t.Fatalf("%s 501 missing error: %v", tc.method, out)
		}
	}
}

func TestExtraAPICORSRejectsEvilOrigin(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	cases := []struct {
		method string
		body   map[string]any
	}{
		{"readFile", map[string]any{"projectId": "p1", "path": "README.md"}},
		{"writeFile", map[string]any{"projectId": "p1", "path": "README.md", "content": "x"}},
		{"searchMessages", map[string]any{"query": "webui"}},
		{"listProjectFiles", map[string]any{"projectId": "p1"}},
		{"getFileDiff", map[string]any{"projectId": "p1", "taskId": "task1", "path": "cmd/webui/main.go"}},
	}
	for _, tc := range cases {
		status, headers, out := requestWithOrigin(
			t, http.MethodPost, srv.URL+"/api/"+tc.method, "https://evil.example.com", tc.body,
		)
		if status != http.StatusForbidden {
			t.Fatalf("%s evil origin status = %d, body = %v", tc.method, status, out)
		}
		if headers.Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("%s leaked ACAO on forbidden origin", tc.method)
		}
		if msg, _ := out["error"].(string); msg == "" {
			t.Fatalf("%s 403 missing error: %v", tc.method, out)
		}
	}
}

type seenExtraRPC struct {
	Op      string
	Project string
	Thread  string
	Path    string
	SubPath string
	Query   string
	Content string
	Limit   int
}

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("git is required for local diff fallback test: %v", err)
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "fallback.txt"), []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "fallback.txt")
	run("commit", "-q", "-m", "initial")
	if err := os.WriteFile(filepath.Join(dir, "fallback.txt"), []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRPCBridgeExtraEndpoints(t *testing.T) {
	repoRoot := initTestGitRepo(t)

	var (
		mu       sync.Mutex
		requests []seenExtraRPC
	)
	record := func(q seenExtraRPC) {
		mu.Lock()
		requests = append(requests, q)
		mu.Unlock()
	}
	lastRequest := func(op string) (seenExtraRPC, bool) {
		mu.Lock()
		defer mu.Unlock()
		for i := len(requests) - 1; i >= 0; i-- {
			if requests[i].Op == op {
				return requests[i], true
			}
		}
		return seenExtraRPC{}, false
	}

	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != rpc.Endpoint || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var q seenExtraRPC
		if err := json.Unmarshal(body, &q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		record(q)
		w.Header().Set("Content-Type", "application/json")
		switch q.Op {
		case "snapshot":
			_ = json.NewEncoder(w).Encode(rpc.Response{State: &projects.State{
				Active: "p1",
				Projects: []projects.Project{{
					ID: "p1", Name: "SuperIU", Root: repoRoot, PrimaryID: "lead1",
					ProjectThreads: []projects.Thread{{ID: "lead1"}},
					Features: []projects.Feature{{
						ID: "task1", Title: "Task one",
						Threads: []projects.Thread{{ID: "t1"}},
					}},
				}},
			}})
		case "readFile":
			// Mixed PascalCase/camelCase response.
			_, _ = io.WriteString(w, `{"FilePath":"internal/webui/bridge.go","content":"package webui\n","Truncated":true,"Binary":false,"TotalLines":42}`)
		case "writeFile":
			if q.Path == "missing.txt" {
				_, _ = io.WriteString(w, `{"Error":"文件不存在"}`)
				return
			}
			_, _ = io.WriteString(w, `{"filePath":"README.md","BytesWritten":7,"saved":true}`)
		case "searchMessages":
			_, _ = io.WriteString(w, `{"Results":[{"ProjectId":"p1","ThreadID":"t1","ThreadTitle":"标题","MessageID":"m1","Snippet":"命中片段","Role":"assistant","CreatedAt":"2026-01-01T00:00:00Z"},{"projectId":"p1","threadId":"t1","threadTitle":"标题2","messageId":"m2","snippet":"片段2","role":"user","createdAt":"2026-01-02T00:00:00Z"}]}`)
		case "listProjectFiles":
			_, _ = io.WriteString(w, `{"files":[{"Path":"cmd","name":"cmd","Type":"dir","size":0},{"path":"cmd/main.go","Name":"main.go","type":"file","Size":321}],"Truncated":true}`)
		case "output":
			if q.Project == "p-missing" || q.Path == "fallback.txt" {
				_, _ = io.WriteString(w, `{"Error":"output unavailable"}`)
				return
			}
			_, _ = io.WriteString(w, `{"Kind":"diff","Text":"diff --git a/internal/webui/bridge.go b/internal/webui/bridge.go\n@@ -1,4 +1,5 @@\n-old\n+new\n"}`)
		default:
			_, _ = io.WriteString(w, `{"Error":"unexpected op"}`)
		}
	}))
	defer daemon.Close()

	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatalf("NewRPCBridge: %v", err)
	}
	defer bridge.Close()
	srv := httptest.NewServer(NewHTTPServer(bridge))
	defer srv.Close()

	// readFile forwards Project/Path and normalizes mixed-case result fields.
	read := mustOK(t, srv.URL, "readFile", map[string]any{
		"projectId": "p1", "path": "internal/webui/bridge.go",
	})
	if read["filePath"] != "internal/webui/bridge.go" || read["content"] != "package webui\n" ||
		read["truncated"] != true || read["binary"] != false || int(read["totalLines"].(float64)) != 42 {
		t.Fatalf("RPC readFile = %v", read)
	}
	req, ok := lastRequest("readFile")
	if !ok || req.Project != "p1" || req.Path != "internal/webui/bridge.go" {
		t.Fatalf("readFile RPC request = %+v (found=%v)", req, ok)
	}

	// writeFile forwards Content and normalizes PascalCase result fields.
	written := mustOK(t, srv.URL, "writeFile", map[string]any{
		"projectId": "p1", "path": "README.md", "content": "hello\n",
	})
	if written["ok"] != true || written["saved"] != true ||
		written["filePath"] != "README.md" || int(written["bytesWritten"].(float64)) != 7 {
		t.Fatalf("RPC writeFile = %v", written)
	}
	req, ok = lastRequest("writeFile")
	if !ok || req.Project != "p1" || req.Path != "README.md" || req.Content != "hello\n" {
		t.Fatalf("writeFile RPC request = %+v (found=%v)", req, ok)
	}

	// writeFile maps an RPC Error to HTTP 200 {ok:false,error:...}.
	writeErr := mustOK(t, srv.URL, "writeFile", map[string]any{
		"projectId": "p1", "path": "missing.txt", "content": "x",
	})
	if writeErr["ok"] != false || writeErr["error"] != "文件不存在" {
		t.Fatalf("RPC writeFile error = %v", writeErr)
	}

	// searchMessages forwards Query/Project/Limit and normalizes each result.
	search := mustOK(t, srv.URL, "searchMessages", map[string]any{
		"query": "api", "projectId": "p1", "limit": 2,
	})
	results, ok := search["results"].([]any)
	if !ok || len(results) != 2 {
		t.Fatalf("RPC searchMessages results = %v", search["results"])
	}
	first := results[0].(map[string]any)
	if first["projectId"] != "p1" || first["threadId"] != "t1" || first["threadTitle"] != "标题" ||
		first["messageId"] != "m1" || first["snippet"] != "命中片段" || first["role"] != "assistant" ||
		first["createdAt"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("RPC searchMessages first = %v", first)
	}
	second := results[1].(map[string]any)
	if second["projectId"] != "p1" || second["threadId"] != "t1" || second["threadTitle"] != "标题2" ||
		second["messageId"] != "m2" || second["snippet"] != "片段2" || second["role"] != "user" ||
		second["createdAt"] != "2026-01-02T00:00:00Z" {
		t.Fatalf("RPC searchMessages second = %v", second)
	}
	req, ok = lastRequest("searchMessages")
	if !ok || req.Query != "api" || req.Project != "p1" || req.Limit != 2 {
		t.Fatalf("searchMessages RPC request = %+v (found=%v)", req, ok)
	}

	// listProjectFiles forwards subPath and normalizes entries.
	listed := mustOK(t, srv.URL, "listProjectFiles", map[string]any{
		"projectId": "p1", "path": "cmd", "subPath": "cmd",
	})
	files, ok := listed["files"].([]any)
	if !ok || len(files) != 2 || listed["truncated"] != true {
		t.Fatalf("RPC listProjectFiles = %v", listed)
	}
	dirEntry := files[0].(map[string]any)
	if dirEntry["path"] != "cmd" || dirEntry["name"] != "cmd" || dirEntry["type"] != "dir" || dirEntry["size"].(float64) != 0 {
		t.Fatalf("RPC listProjectFiles dir = %v", dirEntry)
	}
	fileEntry := files[1].(map[string]any)
	if fileEntry["path"] != "cmd/main.go" || fileEntry["name"] != "main.go" || fileEntry["type"] != "file" || fileEntry["size"].(float64) != 321 {
		t.Fatalf("RPC listProjectFiles file = %v", fileEntry)
	}
	req, ok = lastRequest("listProjectFiles")
	if !ok || req.Project != "p1" || req.SubPath != "cmd" {
		t.Fatalf("listProjectFiles RPC request = %+v (found=%v)", req, ok)
	}

	// getFileDiff uses Op:"output" with Project/Thread/Path first.
	diff := mustOK(t, srv.URL, "getFileDiff", map[string]any{
		"projectId": "p1", "taskId": "task1", "path": "internal/webui/bridge.go",
	})
	if diff["ok"] != true || !strings.Contains(diff["diff"].(string), "@@ -1,4 +1,5 @@") ||
		diff["text"] != diff["diff"] {
		t.Fatalf("RPC getFileDiff output = %v", diff)
	}
	req, ok = lastRequest("output")
	if !ok || req.Project != "p1" || req.Thread != "t1" || req.Path != "internal/webui/bridge.go" {
		t.Fatalf("output RPC request = %+v (found=%v)", req, ok)
	}

	// getFileDiff falls back to local git diff when output RPC fails.
	fallback := mustOK(t, srv.URL, "getFileDiff", map[string]any{
		"projectId": "p1", "taskId": "task1", "path": "fallback.txt",
	})
	if fallback["ok"] != true {
		t.Fatalf("RPC getFileDiff fallback = %v", fallback)
	}
	fallbackDiff, _ := fallback["diff"].(string)
	if !strings.Contains(fallbackDiff, "-before") || !strings.Contains(fallbackDiff, "+after") ||
		fallback["text"] != fallbackDiff {
		t.Fatalf("RPC getFileDiff fallback diff = %q", fallbackDiff)
	}

	// getFileDiff returns {ok:false,error} when both RPC and local git fail.
	failed := mustOK(t, srv.URL, "getFileDiff", map[string]any{
		"projectId": "p-missing", "taskId": "task-x", "path": "x.txt",
	})
	if failed["ok"] != false {
		t.Fatalf("RPC getFileDiff failure = %v", failed)
	}
	if msg, _ := failed["error"].(string); msg == "" {
		t.Fatalf("RPC getFileDiff failure missing error: %v", failed)
	}
}

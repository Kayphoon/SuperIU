package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestWriteFileRPC(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "demo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	id := created.ID
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "sub", "hello.txt")
	webUIWrite(t, target, "old\n")
	if err := os.Chmod(target, 0640); err != nil {
		t.Fatal(err)
	}

	// Normal overwrite preserves content, mode, and reports camelCase JSON.
	out := s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub/hello.txt", Content: "new content\n"})
	if out.Error != "" || out.WriteFileResult == nil {
		t.Fatalf("writeFile: %+v", out)
	}
	w := out.WriteFileResult
	if w.FilePath != "sub/hello.txt" || w.BytesWritten != len("new content\n") || !w.Saved {
		t.Fatalf("writeFile result = %+v", w)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new content\n" {
		t.Fatalf("content = %q", data)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0640 {
		t.Fatalf("mode = %o, want 0640", st.Mode().Perm())
	}
	// No temp files left behind.
	entries, err := os.ReadDir(filepath.Join(root, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".superiu-write-") {
			t.Fatalf("leftover temp file %q", e.Name())
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"filePath":"sub/hello.txt"`, `"bytesWritten":12`, `"saved":true`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("response JSON missing %s: %s", want, raw)
		}
	}

	// Absolute path inside project, project name resolution, and thread worktree.
	out = s.call(rpc.Request{Op: "writeFile", Project: "demo", Path: target, Content: "abs\n"})
	if out.Error != "" || out.WriteFileResult == nil || out.WriteFileResult.FilePath != "sub/hello.txt" {
		t.Fatalf("absolute/name write = %+v", out)
	}
	threadDir := t.TempDir()
	threadTarget := filepath.Join(threadDir, "thread.txt")
	webUIWrite(t, threadTarget, "thread old\n")
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "thread-1", Dir: threadDir})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Thread: "thread-1", Path: "thread.txt", Content: "thread new\n"})
	if out.Error != "" || out.WriteFileResult == nil || out.WriteFileResult.FilePath != "thread.txt" {
		t.Fatalf("thread write = %+v", out)
	}
	if b, _ := os.ReadFile(threadTarget); string(b) != "thread new\n" {
		t.Fatalf("thread content = %q", b)
	}

	// .git files are rejected, by relative, ./ and absolute paths.
	gitConfig := filepath.Join(root, ".git", "config")
	if err := os.MkdirAll(filepath.Dir(gitConfig), 0700); err != nil {
		t.Fatal(err)
	}
	webUIWrite(t, gitConfig, "[core]\n")
	for _, path := range []string{".git/config", "./.git/config", gitConfig} {
		out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: path, Content: "pwned\n"})
		if out.Error == "" || out.WriteFileResult != nil || !strings.Contains(out.Error, ".git") {
			t.Fatalf("git path %q accepted: %+v", path, out)
		}
	}
	if b, _ := os.ReadFile(gitConfig); string(b) != "[core]\n" {
		t.Fatalf("git config changed: %q", b)
	}
	subGit := filepath.Join(root, "sub", ".git", "config")
	if err := os.MkdirAll(filepath.Dir(subGit), 0700); err != nil {
		t.Fatal(err)
	}
	webUIWrite(t, subGit, "[sub]\n")
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub/.git/config", Content: "pwned\n"})
	if out.Error == "" || out.WriteFileResult != nil || !strings.Contains(out.Error, ".git") {
		t.Fatalf("nested git path accepted: %+v", out)
	}
	if b, _ := os.ReadFile(subGit); string(b) != "[sub]\n" {
		t.Fatalf("nested git config changed: %q", b)
	}

	// New files are refused.
	missing := filepath.Join(root, "new.txt")
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "new.txt", Content: "new\n"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("new file accepted: %+v", out)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("new file was created: %v", err)
	}

	// Traversal and absolute paths outside the project are refused.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	webUIWrite(t, outside, "outside\n")
	for _, path := range []string{"../outside.txt", "../../../etc/passwd", outside} {
		out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: path, Content: "bad\n"})
		if out.Error == "" || out.WriteFileResult != nil {
			t.Fatalf("outside path %q accepted: %+v", path, out)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "outside\n" {
		t.Fatalf("outside file changed: %q", b)
	}

	// Symlink escape and symlink target are both refused.
	escape := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outside, escape); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "escape.txt", Content: "bad\n"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("symlink escape accepted: %+v", out)
	}
	if b, _ := os.ReadFile(outside); string(b) != "outside\n" {
		t.Fatalf("symlink escape wrote outside: %q", b)
	}
	real := filepath.Join(root, "real.txt")
	webUIWrite(t, real, "real\n")
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "link.txt", Content: "via link\n"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("symlink target accepted: %+v", out)
	}
	if b, _ := os.ReadFile(real); string(b) != "real\n" {
		t.Fatalf("symlink write changed real file: %q", b)
	}

	// Directories and binary files are refused.
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub", Content: "x"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("directory accepted: %+v", out)
	}
	bin := filepath.Join(root, "bin.dat")
	if err := os.WriteFile(bin, []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01}, 0600); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "bin.dat", Content: "text"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("binary file accepted: %+v", out)
	}
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub/hello.txt", Content: "a\x00b"})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("binary content accepted: %+v", out)
	}

	// 1MB limit.
	big := strings.Repeat("a", (1<<20)+1)
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub/hello.txt", Content: big})
	if out.Error == "" || out.WriteFileResult != nil {
		t.Fatalf("oversized content accepted: %+v", out)
	}
	exact := strings.Repeat("b", 1<<20)
	out = s.call(rpc.Request{Op: "writeFile", Project: id, Path: "sub/hello.txt", Content: exact})
	if out.Error != "" || out.WriteFileResult == nil || out.WriteFileResult.BytesWritten != 1<<20 {
		t.Fatalf("exact 1MB write = %+v", out)
	}

	// Validation: empty path, terminal token, unknown project/thread.
	for _, req := range []rpc.Request{
		{Op: "writeFile", Project: id, Path: "   ", Content: "x"},
		{Op: "writeFile", Project: id, Path: "sub/hello.txt", Content: "x", Terminal: "term-x"},
		{Op: "writeFile", Project: "missing", Path: "sub/hello.txt", Content: "x"},
		{Op: "writeFile", Project: id, Thread: "missing", Path: "sub/hello.txt", Content: "x"},
	} {
		out = s.call(req)
		if out.Error == "" || out.WriteFileResult != nil {
			t.Fatalf("invalid request %+v accepted: %+v", req, out)
		}
	}
	if (rpc.Request{Op: "writeFile"}).Reads() {
		t.Fatal("writeFile must not be a read-only operation")
	}
}

func TestWriteFileRPCHTTPDecode(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "demo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	webUIWrite(t, filepath.Join(root, "a.txt"), "old\n")
	body := `{"Op":"writeFile","Project":"` + created.ID + `","Path":"a.txt","Content":"http new\n"}`
	r := httptest.NewRequest(http.MethodPost, rpc.Endpoint, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"saved":true`) || !strings.Contains(w.Body.String(), `"filePath":"a.txt"`) {
		t.Fatalf("body = %s", w.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "http new\n" {
		t.Fatalf("content = %q", b)
	}
}

func TestSearchMessagesRPC(t *testing.T) {
	pages := map[string][]harness.Message{
		"pane-main": {
			{ID: "m1", Role: "user", Text: "请检查 API 超时问题", At: 1700000000000},
			{ID: "m2", Role: "assistant", Text: "原因在 api 客户端重试", At: 1700000001000},
			{ID: "m3", Role: "assistant", Text: "无关消息", At: 1700000002000},
		},
		"pane-w1": {
			{ID: "w-1", Role: "assistant", Text: "worker 发现 API 超时", At: 1700000003000},
		},
		"pane-b1": {
			{ID: "b-1", Role: "user", Text: "beta api", At: 1700000004000},
		},
	}
	s := setup(t, Runner{
		Messages: func(root, agent, handle, session, after string) (harness.Page, error) {
			return harness.Page{Messages: pages[handle]}, nil
		},
	})
	alphaRoot := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "alpha", Root: alphaRoot})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	alphaID := created.ID
	if err := s.store.Change(alphaID, func(p *projects.Project) error {
		p.PrimaryID = "main"
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "main", Agent: "claude", Pane: "pane-main"})
		p.Features = append(p.Features, projects.Feature{
			ID: "f1", Title: "查登录", Status: "doing",
			Threads: []projects.Thread{{ID: "w1", Agent: "claude", Pane: "pane-w1", Task: "修复 API 超时"}},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	betaRoot := t.TempDir()
	createdBeta := s.call(rpc.Request{Op: "create", Name: "beta", Root: betaRoot})
	if createdBeta.Error != "" {
		t.Fatal(createdBeta.Error)
	}
	betaID := createdBeta.ID
	if err := s.store.Change(betaID, func(p *projects.Project) error {
		p.PrimaryID = "b1"
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "b1", Agent: "claude", Pane: "pane-b1"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if !(rpc.Request{Op: "searchMessages"}).Reads() {
		t.Fatal("searchMessages must be read-only")
	}

	// All projects, case-insensitive query.
	out := s.call(rpc.Request{Op: "searchMessages", Query: "api"})
	if out.Error != "" || out.SearchMessagesResult == nil {
		t.Fatalf("searchMessages: %+v", out)
	}
	res := out.SearchMessagesResult.Results
	if len(res) != 4 {
		t.Fatalf("results = %+v", res)
	}
	first := res[0]
	if first.ProjectID != alphaID || first.ThreadID != "main" || first.ThreadTitle != "alpha" ||
		first.MessageID != "m1" || first.Role != "user" || first.CreatedAt != "2023-11-14T22:13:20Z" ||
		first.Snippet != "请检查 API 超时问题" {
		t.Fatalf("first result = %+v", first)
	}
	if res[2].ThreadID != "w1" || res[2].ThreadTitle != "查登录" || res[2].Role != "assistant" {
		t.Fatalf("worker result = %+v", res[2])
	}
	if res[3].ProjectID != betaID || res[3].ThreadID != "b1" || res[3].ThreadTitle != "beta" {
		t.Fatalf("beta result = %+v", res[3])
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"results":[`,
		`"projectId":"` + alphaID + `"`,
		`"threadId":"main"`,
		`"threadTitle":"alpha"`,
		`"messageId":"m1"`,
		`"snippet":"请检查 API 超时问题"`,
		`"role":"user"`,
		`"createdAt":"2023-11-14T22:13:20Z"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("response JSON missing %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"Results"`) || strings.Contains(string(raw), `"ProjectID"`) {
		t.Fatalf("response JSON leaked Go field names: %s", raw)
	}

	// Project filter by ID and name.
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Project: alphaID})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 3 {
		t.Fatalf("project filter = %+v", out)
	}
	for _, r := range out.SearchMessagesResult.Results {
		if r.ProjectID != alphaID {
			t.Fatalf("leaked project %+v", r)
		}
	}
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Project: "alpha"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 3 {
		t.Fatalf("project name filter = %+v", out)
	}

	// Thread filter with and without project.
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Project: alphaID, Thread: "w1"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 1 || out.SearchMessagesResult.Results[0].MessageID != "w-1" {
		t.Fatalf("thread filter = %+v", out)
	}
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Thread: "b1"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 1 || out.SearchMessagesResult.Results[0].ProjectID != betaID {
		t.Fatalf("thread-only filter = %+v", out)
	}

	// Limit.
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Limit: 2})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 2 {
		t.Fatalf("limit = %+v", out)
	}

	// No match returns an empty JSON array, not null.
	out = s.call(rpc.Request{Op: "searchMessages", Query: "不存在的关键词"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 0 {
		t.Fatalf("no match = %+v", out)
	}
	raw, _ = json.Marshal(out)
	if !strings.Contains(string(raw), `"results":[]`) {
		t.Fatalf("empty results JSON = %s", raw)
	}

	// Parameter validation.
	for _, req := range []rpc.Request{
		{Op: "searchMessages", Query: ""},
		{Op: "searchMessages", Query: "   "},
		{Op: "searchMessages", Query: strings.Repeat("字", 201)},
		{Op: "searchMessages", Query: "api", Project: "missing"},
		{Op: "searchMessages", Query: "api", Project: alphaID, Thread: "missing"},
		{Op: "searchMessages", Query: "api", Thread: "missing"},
		{Op: "searchMessages", Query: "api", Terminal: "term-x"},
	} {
		out = s.call(req)
		if out.Error == "" || out.SearchMessagesResult != nil {
			t.Fatalf("invalid request %+v accepted: %+v", req, out)
		}
	}
	// 200-rune query is accepted.
	out = s.call(rpc.Request{Op: "searchMessages", Query: strings.Repeat("字", 200)})
	if out.Error != "" || out.SearchMessagesResult == nil {
		t.Fatalf("200-rune query = %+v", out)
	}

	// Thread title falls back to task line for non-feature threads.
	if err := s.store.Change(alphaID, func(p *projects.Project) error {
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "t-task", Agent: "claude", Pane: "pane-main", Task: "临时任务标题\n细节"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "searchMessages", Query: "api", Project: alphaID, Thread: "t-task"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 2 || out.SearchMessagesResult.Results[0].ThreadTitle != "临时任务标题" {
		t.Fatalf("task title = %+v", out)
	}
}

func TestSearchMessagesSnippetAndLimits(t *testing.T) {
	// Snippet slices 60 runes before and after the match, preserving UTF-8.
	text := strings.Repeat("前", 100) + "关键Needle词" + strings.Repeat("后", 100)
	snippet, ok := searchSnippet(text, "needle", 60)
	if !ok {
		t.Fatal("snippet not found")
	}
	want := strings.Repeat("前", 58) + "关键Needle词" + strings.Repeat("后", 59)
	if snippet != want {
		t.Fatalf("snippet = %q (runes=%d), want %q", snippet, len([]rune(snippet)), want)
	}
	if _, ok := searchSnippet("abc", "zzz", 60); ok {
		t.Fatal("false match")
	}

	// Recent-200 window and max limit 200.
	var recent []harness.Message
	for i := 0; i < 50; i++ {
		recent = append(recent, harness.Message{ID: "old-" + string(rune('a'+i%26)), Role: "user", Text: "needle old", At: 1700000000000})
	}
	for i := 0; i < 210; i++ {
		recent = append(recent, harness.Message{ID: "hit", Role: "user", Text: "needle recent", At: 1700000001000})
	}
	s := setup(t, Runner{
		Messages: func(root, agent, handle, session, after string) (harness.Page, error) {
			return harness.Page{Messages: recent}, nil
		},
	})
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "recent", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	if err := s.store.Change(created.ID, func(p *projects.Project) error {
		p.PrimaryID = "main"
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "main", Agent: "claude", Pane: "pane-main"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Only the last 200 messages are scanned: all 200 are hits.
	out := s.call(rpc.Request{Op: "searchMessages", Query: "needle", Limit: 999})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 200 {
		t.Fatalf("limit cap = %+v (len=%d)", out.Error, len(out.SearchMessagesResult.Results))
	}
	// The oldest 50 messages are outside the window; querying only them finds nothing.
	pages := map[string][]harness.Message{
		"pane-main": append(
			[]harness.Message{{ID: "ancient", Role: "user", Text: "ancient-token", At: 1700000000000}},
			make([]harness.Message, 205)...,
		),
	}
	for i := range pages["pane-main"][1:] {
		pages["pane-main"][i+1] = harness.Message{ID: "plain", Role: "assistant", Text: "no match here", At: 1700000001000}
	}
	s2 := setup(t, Runner{
		Messages: func(root, agent, handle, session, after string) (harness.Page, error) {
			return harness.Page{Messages: pages[handle]}, nil
		},
	})
	created2 := s2.call(rpc.Request{Op: "create", Name: "window", Root: t.TempDir()})
	if created2.Error != "" {
		t.Fatal(created2.Error)
	}
	if err := s2.store.Change(created2.ID, func(p *projects.Project) error {
		p.PrimaryID = "main"
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "main", Agent: "claude", Pane: "pane-main"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s2.call(rpc.Request{Op: "searchMessages", Query: "ancient-token"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 0 {
		t.Fatalf("old message scanned: %+v", out)
	}

	// Session scan cap: at most 100 threads are inspected.
	pageCalls := 0
	s3 := setup(t, Runner{
		Messages: func(root, agent, handle, session, after string) (harness.Page, error) {
			pageCalls++
			if handle == "pane-100" {
				return harness.Page{Messages: []harness.Message{{ID: "last", Role: "user", Text: "cap-token", At: 1}}}, nil
			}
			return harness.Page{}, nil
		},
	})
	created3 := s3.call(rpc.Request{Op: "create", Name: "many", Root: t.TempDir()})
	if created3.Error != "" {
		t.Fatal(created3.Error)
	}
	if err := s3.store.Change(created3.ID, func(p *projects.Project) error {
		p.PrimaryID = "t0"
		for i := 0; i <= 100; i++ {
			p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "t" + strconv.Itoa(i), Agent: "claude", Pane: "pane-" + strconv.Itoa(i)})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s3.call(rpc.Request{Op: "searchMessages", Query: "cap-token"})
	if out.Error != "" || out.SearchMessagesResult == nil || len(out.SearchMessagesResult.Results) != 0 {
		t.Fatalf("session cap not enforced: %+v", out)
	}
	if pageCalls != 100 {
		t.Fatalf("session scan count = %d, want 100", pageCalls)
	}
}

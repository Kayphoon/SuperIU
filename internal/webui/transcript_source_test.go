package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func isolateWebUIHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{
		"CLAUDE_CONFIG_DIR", "CODEX_HOME", "PI_CODING_AGENT_DIR",
		"ANTIGRAVITY_APP_DATA_DIR", "JETSKI_APP_DATA_DIR", "ANTIGRAVITY_GEMINI_DIR",
	} {
		t.Setenv(key, "")
	}
	return home
}

func claudeEscapedDir(cwd string) string {
	var b strings.Builder
	for _, r := range cwd {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func writeClaudeSession(t *testing.T, home, cwd, id, content string) string {
	t.Helper()
	dir := filepath.Join(home, ".claude", "projects", claudeEscapedDir(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const transcriptFixture = `{"type":"user","uuid":"u1","timestamp":"2026-01-01T10:00:00Z","message":{"role":"user","content":"fix the tests"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-01-01T10:00:01Z","message":{"role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":100,"output_tokens":20},"content":[{"type":"thinking","thinking":"Let me inspect the failures"},{"type":"text","text":"Running the suite now."},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"go test ./..."}},{"type":"tool_use","id":"toolu_2","name":"Edit","input":{"file_path":"internal/webui/bridge.go","old_string":"a\nb\nc","new_string":"a\nB\nc\nd"}}]}}
{"type":"user","uuid":"u2","timestamp":"2026-01-01T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok all tests pass"},{"type":"tool_result","tool_use_id":"toolu_2","content":"Updated bridge.go"}]}}
`

func TestTranscriptMessagesStructuredConversion(t *testing.T) {
	home := isolateWebUIHome(t)
	cwd := "/tmp/superiu-transcript-proj"
	sessionID := "11111111-2222-3333-4444-555555555555"
	writeClaudeSession(t, home, cwd, sessionID, transcriptFixture)

	p := projects.Project{
		ID: "p1", Name: "SuperIU", Root: cwd,
		ProjectThreads: []projects.Thread{
			{
				ID: "lead1", Agent: "claude", Record: sessionID, Batch: "b1",
				Dir: cwd, CreatedAt: 1767261600000,
			},
			{
				ID: "w2", Agent: "codex", Batch: "b1", CreatedAt: 1767261601000,
			},
		},
	}
	resp := rpc.Response{
		State: &projects.State{Projects: []projects.Project{p}},
		Live: map[string]rpc.Live{
			"w2": {
				Thread: "w2", State: "working", Step: "go vet ./...",
				Todos: []harness.Todo{{Text: "parse", State: "done"}, {Text: "test", State: "pending"}},
			},
		},
	}
	b := &RPCBridge{}
	thread, _ := p.Thread("lead1")
	msgs, ok := b.transcriptMessages(resp, &p, &thread)
	if !ok {
		t.Fatal("transcriptMessages did not use the local session file")
	}

	var a1 *ChatMessage
	var card *ChatMessage
	for i := range msgs {
		switch msgs[i].ID {
		case "a1":
			a1 = &msgs[i]
		case "batch-b1":
			card = &msgs[i]
		}
	}
	if a1 == nil {
		t.Fatalf("assistant message a1 missing: %+v", msgs)
	}
	var sawThinking, sawText, sawBash, sawEdit bool
	for _, part := range a1.Parts {
		switch part.Type {
		case "thinking":
			sawThinking = strings.Contains(part.Text, "inspect the failures")
		case "text":
			sawText = strings.Contains(part.Text, "Running the suite")
		case "tool":
			if part.Tool == nil {
				t.Fatalf("tool part without payload: %+v", part)
			}
			switch part.Tool.Name {
			case "Bash":
				sawBash = part.Tool.Result == "ok all tests pass" && part.Tool.Status == "done"
			case "Edit":
				sawEdit = part.Tool.Result == "Updated bridge.go" &&
					part.Tool.FilePath == "internal/webui/bridge.go" &&
					part.Tool.Additions == 2 && part.Tool.Deletions == 1
			}
		}
	}
	if !sawThinking || !sawText || !sawBash || !sawEdit {
		t.Fatalf("parts wrong: thinking=%v text=%v bash=%v edit=%v parts=%+v",
			sawThinking, sawText, sawBash, sawEdit, a1.Parts)
	}
	if card == nil || len(card.Parts) != 1 || card.Parts[0].Type != "progress_card" {
		t.Fatalf("progress card missing: %+v", msgs)
	}
	pc := card.Parts[0]
	if pc.BatchID != "b1" || pc.TotalCount != 2 || len(pc.Items) != 2 {
		t.Fatalf("progress card = %+v", pc)
	}
	for _, item := range pc.Items {
		if item.ThreadID == "w2" {
			if item.Status != "working" || item.StepDone != 1 || item.StepTotal != 2 {
				t.Fatalf("worker progress item = %+v", item)
			}
		}
	}

	// Ensure the serialized parts keep the flat contract from types.ts.
	raw, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, m := range decoded {
		for _, p := range m["parts"].([]any) {
			part := p.(map[string]any)
			if part["type"] == "progress_card" {
				if _, nested := part["progress_card"]; nested {
					t.Fatalf("progress_card nested: %v", part)
				}
				if part["batchId"] != "b1" {
					t.Fatalf("progress_card missing flat batchId: %v", part)
				}
			}
			if part["type"] == "tool" {
				tool := part["tool"].(map[string]any)
				if tool["result"] == nil || tool["status"] == nil {
					t.Fatalf("tool part missing result/status: %v", part)
				}
			}
		}
	}
}

func TestTranscriptMessagesFallbackWhenFileMissing(t *testing.T) {
	isolateWebUIHome(t)
	p := projects.Project{
		ID: "p1", Name: "SuperIU", Root: "/tmp/superiu-missing-proj",
		ProjectThreads: []projects.Thread{{ID: "lead1", Agent: "claude", Record: "11111111-2222-3333-4444-555555555555"}},
	}
	thread, _ := p.Thread("lead1")
	b := &RPCBridge{}
	if _, ok := b.transcriptMessages(rpc.Response{State: &projects.State{Projects: []projects.Project{p}}}, &p, &thread); ok {
		t.Fatal("transcriptMessages unexpectedly succeeded without a session file")
	}
}

func TestRPCBridgeGetMessagesPrefersTranscriptAndFallsBackWithProgressCard(t *testing.T) {
	home := isolateWebUIHome(t)
	cwd := "/tmp/superiu-rpc-transcript-test"
	sessionID := "22222222-3333-4444-5555-666666666666"
	writeClaudeSession(t, home, cwd, sessionID, transcriptFixture)

	var mu sync.Mutex
	seen := []rpc.Request{}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q rpc.Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		p := projects.Project{
			ID: "p1", Name: "SuperIU", Root: cwd,
			ProjectThreads: []projects.Thread{
				{ID: "lead1", Agent: "claude", Record: sessionID, CreatedAt: 1700000000000},
				{ID: "w1", Agent: "claude", Batch: "b1", Dir: "/tmp/superiu-worker-worktree", CreatedAt: 1700000001000},
				{ID: "w2", Agent: "codex", Batch: "b1", CreatedAt: 1700000002000},
			},
			PrimaryID: "lead1",
		}
		state := &projects.State{Active: "p1", Projects: []projects.Project{p}}
		resp := rpc.Response{
			Protocol: rpc.Protocol, State: state,
			Live: map[string]rpc.Live{
				"w1": {Thread: "w1", State: "working", Step: "running tests"},
				"w2": {Thread: "w2", State: "needs_you", Todos: []harness.Todo{{Text: "a", State: "done"}}},
			},
		}
		switch q.Op {
		case "messages":
			resp.Messages = []harness.Message{{ID: "rpc-m1", Role: "assistant", Text: "from rpc", At: 1700000003000}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()

	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	ctx := context.Background()

	// Main thread has a local session file: structured transcript wins.
	res, err := bridge.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	sawTranscript, sawRPC := false, false
	for _, m := range res.Messages {
		for _, p := range m.Parts {
			if p.Type == "text" && strings.Contains(p.Text, "Running the suite") {
				sawTranscript = true
			}
			if p.Type == "text" && p.Text == "from rpc" {
				sawRPC = true
			}
		}
	}
	if !sawTranscript || sawRPC {
		t.Fatalf("transcript preference failed: transcript=%v rpc=%v msgs=%+v", sawTranscript, sawRPC, res.Messages)
	}

	// Worker thread w1 has no local session file (Record empty, no file for
	// cwd): fall back to RPC messages and still inject its batch progress card.
	res, err = bridge.GetMessages(ctx, GetMessagesParams{ProjectID: "p1", ThreadID: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	var sawRPCMsg, sawCard bool
	for _, m := range res.Messages {
		for _, p := range m.Parts {
			if p.Type == "text" && p.Text == "from rpc" {
				sawRPCMsg = true
			}
			if p.Type == "progress_card" {
				sawCard = true
				if p.BatchID != "b1" || p.TotalCount != 2 || len(p.Items) != 2 {
					t.Fatalf("progress card wrong: %+v", p)
				}
			}
		}
	}
	if !sawRPCMsg || !sawCard {
		t.Fatalf("fallback with progress card failed: rpc=%v card=%v msgs=%+v", sawRPCMsg, sawCard, res.Messages)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, q := range seen {
		if q.Op == "messages" && q.Project != "p1" {
			t.Fatalf("messages request missing project: %+v", q)
		}
	}
}

func TestRPCBridgeGetMessagesLimitKeepsHasMore(t *testing.T) {
	isolateWebUIHome(t)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q rpc.Request
		_ = json.NewDecoder(r.Body).Decode(&q)
		p := projects.Project{ID: "p1", Name: "SuperIU", Root: "/tmp/none",
			ProjectThreads: []projects.Thread{{ID: "lead1", Agent: "claude"}}, PrimaryID: "lead1"}
		resp := rpc.Response{State: &projects.State{Projects: []projects.Project{p}}}
		if q.Op == "messages" {
			resp.Messages = []harness.Message{
				{ID: "m1", Role: "assistant", Text: "one", At: 1700000001000},
				{ID: "m2", Role: "assistant", Text: "two", At: 1700000002000},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()
	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	res, err := bridge.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 1 || !res.HasMore {
		t.Fatalf("limit result = %+v", res)
	}
	_ = time.Now()
}

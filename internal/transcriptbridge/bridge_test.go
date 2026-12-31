package transcriptbridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/transcript"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func isolateHome(t *testing.T) string {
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

func TestLocateClaude(t *testing.T) {
	home := isolateHome(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(home, ".claude", "projects", claudeProjectDir("/tmp/proj"))
	id := "11111111-2222-3333-4444-555555555555"
	path := filepath.Join(dir, id+".jsonl")
	writeFile(t, path, `{"type":"user","uuid":"u1","cwd":"/tmp/proj","message":{"role":"user","content":"hi"}}`+"\n")

	got, err := LocateFile("claude", "/tmp/proj", id, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile claude by id = %q, %v; want %q", got, err, path)
	}
	// cwd escaping is Claude's: /tmp/proj -> -tmp-proj
	if claudeProjectDir("/tmp/proj") != "-tmp-proj" {
		t.Fatalf("claudeProjectDir = %q", claudeProjectDir("/tmp/proj"))
	}
	got, err = LocateFile("claude", "/tmp/proj", "", now)
	if err != nil || got != path {
		t.Fatalf("LocateFile claude by cwd = %q, %v; want %q", got, err, path)
	}
	// Explicit absolute path inside the allowed projects root is accepted.
	got, err = LocateFile("claude", "", path, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile claude absolute in-root path = %q, %v; want %q", got, err, path)
	}
	// Explicit path outside the allowed roots is rejected even if it is a .jsonl.
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "secret.jsonl")
	writeFile(t, outside, "{}\n")
	if _, err := LocateFile("claude", "", outside, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude outside path err = %v, want ErrNotFound", err)
	}
	// A symlink inside projects pointing outside must not escape the root.
	link := filepath.Join(dir, "linked.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LocateFile("claude", "", link, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude symlink escape err = %v, want ErrNotFound", err)
	}
	// Non-.jsonl and relative slash paths are rejected.
	if _, err := LocateFile("claude", "", filepath.Join(dir, "note.txt"), now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude non-jsonl err = %v, want ErrNotFound", err)
	}
	if _, err := LocateFile("claude", "", "../secret.jsonl", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude relative slash err = %v, want ErrNotFound", err)
	}
	// CLAUDE_CONFIG_DIR projects root is also allowed.
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	cfgPath := filepath.Join(cfg, "projects", "-tmp-proj", id+".jsonl")
	writeFile(t, cfgPath, `{"type":"user","uuid":"u1","cwd":"/tmp/proj"}`+"\n")
	got, err = LocateFile("claude", "", cfgPath, now)
	if err != nil || got != cfgPath {
		t.Fatalf("LocateFile claude CLAUDE_CONFIG_DIR path = %q, %v; want %q", got, err, cfgPath)
	}
	if _, err := LocateFile("claude", "/tmp/other", "", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude wrong cwd err = %v, want ErrNotFound", err)
	}
	if _, err := LocateFile("claude", "", "bad/id", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile claude invalid id err = %v, want ErrNotFound", err)
	}
}

func TestLocateCodex(t *testing.T) {
	home := isolateHome(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	id := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	path := filepath.Join(home, ".codex", "sessions", "2026", "01", "02",
		"rollout-2026-01-02T00-00-00-"+id+".jsonl")
	writeFile(t, path, `{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/tmp/proj"}}`+"\n")

	got, err := LocateFile("codex", "", id, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile codex by id = %q, %v; want %q", got, err, path)
	}
	got, err = LocateFile("codex", "/tmp/proj", "", now)
	if err != nil || got != path {
		t.Fatalf("LocateFile codex by cwd = %q, %v; want %q", got, err, path)
	}
	if _, err := LocateFile("codex", "/tmp/other", "", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile codex wrong cwd err = %v, want ErrNotFound", err)
	}
	// Older rollout folder (not today's) still found by walking.
	oldID := "99999999-8888-7777-6666-555555555555"
	oldPath := filepath.Join(home, ".codex", "sessions", "2025", "12", "30",
		"rollout-2025-12-30T00-00-00-"+oldID+".jsonl")
	writeFile(t, oldPath, `{"type":"session_meta","payload":{"id":"`+oldID+`","cwd":"/tmp/old"}}`+"\n")
	got, err = LocateFile("codex", "", oldID, now)
	if err != nil || got != oldPath {
		t.Fatalf("LocateFile codex old = %q, %v; want %q", got, err, oldPath)
	}
}

func TestLocatePi(t *testing.T) {
	home := isolateHome(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	id := "11111111-2222-3333-4444-555555555555"
	path := filepath.Join(home, ".pi", "agent", "sessions", "--tmp-proj--",
		"2026-01-02T00-00-00_"+id+".jsonl")
	writeFile(t, path, `{"type":"session","id":"`+id+`","cwd":"/tmp/proj"}`+"\n")

	got, err := LocateFile("pi", "", id, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile pi by id = %q, %v; want %q", got, err, path)
	}
	got, err = LocateFile("pi", "/tmp/proj", "", now)
	if err != nil || got != path {
		t.Fatalf("LocateFile pi by cwd = %q, %v; want %q", got, err, path)
	}
	got, err = LocateFile("pi", "", path, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile pi absolute path = %q, %v; want %q", got, err, path)
	}
	// omp sessions root.
	ompID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	ompPath := filepath.Join(home, ".omp", "agent", "sessions", "--tmp-omp--",
		"2026-01-02T00-00-00_"+ompID+".jsonl")
	writeFile(t, ompPath, `{"type":"session","id":"`+ompID+`","cwd":"/tmp/omp"}`+"\n")
	got, err = LocateFile("pi", "", ompID, now)
	if err != nil || got != ompPath {
		t.Fatalf("LocateFile omp by id = %q, %v; want %q", got, err, ompPath)
	}
	if _, err := LocateFile("pi", "/tmp/none", "", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile pi missing cwd err = %v, want ErrNotFound", err)
	}
}

func TestLocateAgy(t *testing.T) {
	home := isolateHome(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	id := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	path := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id,
		".system_generated", "logs", "transcript.jsonl")
	writeFile(t, path, `{"step_index":0,"type":"USER_INPUT","content":"hi"}`+"\n")

	got, err := LocateFile("agy", "", id, now)
	if err != nil || got != path {
		t.Fatalf("LocateFile agy by id = %q, %v; want %q", got, err, path)
	}
	// Upper-case UUID resolves to the lower-case folder.
	got, err = LocateFile("agy", "", "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE", now)
	if err != nil || got != path {
		t.Fatalf("LocateFile agy uppercase = %q, %v", got, err)
	}
	// History json fallback.
	id2 := "99999999-8888-7777-6666-555555555555"
	hist := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", id2+".json")
	writeFile(t, hist, `{"steps":[]}`)
	got, err = LocateFile("agy", "", id2, now)
	if err != nil || got != hist {
		t.Fatalf("LocateFile agy history = %q, %v; want %q", got, err, hist)
	}
	if _, err := LocateFile("agy", "", "not-a-uuid", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LocateFile agy invalid id err = %v, want ErrNotFound", err)
	}
}

func TestLocateUnsupported(t *testing.T) {
	isolateHome(t)
	if _, err := LocateFile("mystery", "", "", time.Now()); !errors.Is(err, ErrUnsupportedAgent) {
		t.Fatalf("LocateFile unsupported err = %v, want ErrUnsupportedAgent", err)
	}
}

func TestProgressCardPartMatchesTypesContract(t *testing.T) {
	info := BatchInfo{
		BatchID:    "b1",
		Summary:    "3 threads",
		DoneCount:  2,
		TotalCount: 3,
		Items: []BatchItem{
			{ThreadID: "t1", Title: "Parse transcript", Agent: "claude", Status: "working", StepDone: 1, StepTotal: 2, CurrentLine: "running tests"},
			{ThreadID: "t2", Title: "Bridge", Agent: "codex", Status: "done"},
		},
	}
	part := ProgressCardPart(info)
	if part.Type != "progress_card" || part.Batch == nil {
		t.Fatalf("ProgressCardPart wrong: %#v", part)
	}
	if part.Batch.BatchID != "b1" || part.Batch.Summary != "3 threads" || part.Batch.DoneCount != 2 || part.Batch.TotalCount != 3 || len(part.Batch.Items) != 2 {
		t.Fatalf("batch payload wrong: %#v", part.Batch)
	}
	b, err := json.Marshal(part)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["type"] != "progress_card" || raw["batchId"] != "b1" || raw["summary"] != "3 threads" || raw["doneCount"].(float64) != 2 || raw["totalCount"].(float64) != 3 {
		t.Fatalf("flat progress_card JSON wrong: %s", b)
	}
	if _, nested := raw["batch"]; nested {
		t.Fatalf("progress_card JSON must not nest under batch: %s", b)
	}
	items := raw["items"].([]any)
	first := items[0].(map[string]any)
	for _, key := range []string{"threadId", "title", "agent", "status", "stepDone", "stepTotal", "currentLine"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("progress item JSON missing %q: %s", key, b)
		}
	}
	// Round-trip through UnmarshalJSON.
	var back transcript.Part
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Type != "progress_card" || back.Batch == nil || back.Batch.BatchID != "b1" || len(back.Batch.Items) != 2 {
		t.Fatalf("progress_card round-trip wrong: %#v", back)
	}
}

func TestProgressCardMessageMerge(t *testing.T) {
	first := ProgressCardMessage(BatchInfo{
		BatchID: "b1", Summary: "1 thread", DoneCount: 0, TotalCount: 1,
		Items: []BatchItem{{ThreadID: "t1", Title: "Work", Agent: "claude", Status: "working"}},
	}, "2026-01-01T00:00:00Z")
	merged := transcript.MergeMessages(nil, []transcript.Message{first})
	update := ProgressCardMessage(BatchInfo{
		BatchID: "b1", Summary: "1 thread", DoneCount: 1, TotalCount: 1,
		Items: []BatchItem{{ThreadID: "t1", Title: "Work", Agent: "claude", Status: "done"}},
	}, "2026-01-01T00:00:00Z")
	merged = transcript.MergeMessages(merged, []transcript.Message{update})
	if len(merged) != 1 {
		t.Fatalf("progress card message duplicated: %#v", merged)
	}
	if merged[0].ID != "progress:b1" || len(merged[0].Parts) != 1 || merged[0].Parts[0].Batch.DoneCount != 1 || merged[0].Parts[0].Batch.Items[0].Status != "done" {
		t.Fatalf("progress card merge wrong: %#v", merged[0])
	}
}

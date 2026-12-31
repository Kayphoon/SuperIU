package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestMockBridgeUsageStatsHTTP(t *testing.T) {
	srv := httptest.NewServer(NewHTTPServer(NewMockBridge()))
	defer srv.Close()

	status, out := postJSON(t, srv.URL, "getUsageStats", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("getUsageStats status = %d, body=%v", status, out)
	}
	raw, _ := json.Marshal(out)
	for _, key := range []string{
		"ok", "totalTokens", "inputTokens", "outputTokens", "cacheReadTokens",
		"cacheWriteTokens", "costUSD", "contextWindow", "lastContextTokens",
		"sessions", "updatedAt",
	} {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("response missing %q: %s", key, raw)
		}
	}
	var stats UsageStats
	if err := json.Unmarshal(raw, &stats); err != nil {
		t.Fatalf("decode usage stats: %v", err)
	}
	if !stats.Ok {
		t.Fatal("ok = false")
	}
	if len(stats.Sessions) != 3 {
		t.Fatalf("sessions = %d, want 3", len(stats.Sessions))
	}
	if stats.LastContextTokens != 78000 || stats.ContextWindow != 200000 {
		t.Fatalf("context = %d/%d, want 78000/200000", stats.LastContextTokens, stats.ContextWindow)
	}
	if stats.CostUSD <= 0 || stats.TotalTokens <= 0 {
		t.Fatalf("totals = %+v", stats)
	}
	var sumTotal, sumIn, sumOut, sumCR int64
	var sumCost float64
	for _, s := range stats.Sessions {
		if s.ThreadID == "" || s.Title == "" {
			t.Fatalf("incomplete session: %+v", s)
		}
		sumTotal += s.TotalTokens
		sumIn += s.InputTokens
		sumOut += s.OutputTokens
		sumCR += s.CacheReadTokens
		sumCost += s.CostUSD
	}
	if stats.TotalTokens != sumTotal || stats.InputTokens != sumIn ||
		stats.OutputTokens != sumOut || stats.CacheReadTokens != sumCR ||
		roundCost(stats.CostUSD) != roundCost(sumCost) {
		t.Fatalf("aggregate mismatch: %+v vs sums %d/%d/%d/%d/%v",
			stats, sumTotal, sumIn, sumOut, sumCR, sumCost)
	}

	// Single-thread mode returns only that session.
	status, singleOut := postJSON(t, srv.URL, "getUsageStats", map[string]any{
		"projectId": "p1", "threadId": "t1",
	})
	if status != http.StatusOK {
		t.Fatalf("single getUsageStats status = %d body=%v", status, singleOut)
	}
	raw, _ = json.Marshal(singleOut)
	var single UsageStats
	if err := json.Unmarshal(raw, &single); err != nil {
		t.Fatalf("decode single usage stats: %v", err)
	}
	if len(single.Sessions) != 1 || single.Sessions[0].ThreadID != "t1" {
		t.Fatalf("single sessions = %+v", single.Sessions)
	}
	if single.TotalTokens != single.Sessions[0].TotalTokens ||
		single.LastContextTokens != 78000 || single.ContextWindow != 200000 {
		t.Fatalf("single stats = %+v", single)
	}
}

func TestUsageAPIForeignOriginRejected(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	body := []byte(`{"projectId":"p1"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/getUsageStats", bytes.NewReader(body))
	req.Host = "127.0.0.1:4189"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

type bridgeWithoutUsage struct{ Bridge }

func TestUsageAPIUnsupportedBridge(t *testing.T) {
	srv := NewHTTPServer(bridgeWithoutUsage{Bridge: NewMockBridge()})
	rec := postExtraJSON(t, srv, "/api/getUsageStats", map[string]any{"projectId": "p1"})
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestUsageScanGenericCaseAndCodex(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "generic.jsonl")
	content := strings.Join([]string{
		`{"type":"message","message":{"role":"assistant","model":"claude-sonnet-4","Usage":{"inputTokens":11,"outputTokens":22,"cacheReadTokens":33,"cacheWriteTokens":44,"totalTokens":110}}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":400000,"last_token_usage":{"input_tokens":100,"output_tokens":50,"cached_input_tokens":20,"total_tokens":150}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	tot, err := scanUsageFile(context.Background(), "claude", path)
	if err != nil {
		t.Fatal(err)
	}
	if tot.Input != 111 || tot.Output != 72 || tot.CacheRead != 53 || tot.CacheWrite != 44 {
		t.Fatalf("totals wrong: %+v", tot)
	}
	if tot.Total != 260 {
		t.Fatalf("total = %d, want 260 (110 + codex 150)", tot.Total)
	}
	if tot.LastContext != 150 || tot.ContextWindow != 400000 {
		t.Fatalf("context = %d/%d, want 150/400000", tot.LastContext, tot.ContextWindow)
	}
	if tot.Model != "claude-sonnet-4" {
		t.Fatalf("model = %q", tot.Model)
	}
}

func TestRPCBridgeUsageStatsAggregatesThreads(t *testing.T) {
	home := isolateWebUIHome(t)
	cwd := "/tmp/superiu-usage-proj"

	// Pi session file (located by cwd folder when Record is empty).
	piDir := filepath.Join(home, ".pi", "agent", "sessions", "--tmp-superiu-usage-proj--")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	piFile := filepath.Join(piDir, "2026-01-01T10-00-00-000Z_11111111-2222-3333-4444-555555555555.jsonl")
	piContent := strings.Join([]string{
		`{"type":"session","version":3,"id":"11111111-2222-3333-4444-555555555555","cwd":"/tmp/superiu-usage-proj"}`,
		`{"type":"model_change","id":"mc1","modelId":"deepseek-flash"}`,
		`{"type":"message","id":"l1","message":{"role":"assistant","model":"deepseek-flash","usage":{"input":100,"output":20,"cacheRead":30,"cacheWrite":10,"totalTokens":160,"cost":{"total":0.012}},"content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"message","id":"l2","message":{"role":"assistant","model":"deepseek-flash","usage":{"input":200,"output":40,"cacheRead":50,"cacheWrite":0,"totalTokens":290,"cost":{"total":0.02}},"content":[{"type":"text","text":"bye"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(piFile, []byte(piContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Claude session file (located by explicit Record id).
	claudeID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	claudeFile := writeClaudeSession(t, home, cwd, claudeID, strings.Join([]string{
		`{"type":"assistant","uuid":"a1","timestamp":"2026-01-01T10:00:01Z","message":{"id":"msg_1","role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":500,"cache_creation_input_tokens":200,"cost_usd":0.05},"content":[{"type":"text","text":"one"}]}}`,
		`{"type":"assistant","uuid":"a2","timestamp":"2026-01-01T10:00:02Z","message":{"id":"msg_2","role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":20,"output_tokens":30,"cache_read_input_tokens":1800,"cache_creation_input_tokens":0,"cost_usd":0.06},"content":[{"type":"text","text":"two"}]}}`,
		// Duplicate message.id from another block must not be counted twice.
		`{"type":"assistant","uuid":"a3","timestamp":"2026-01-01T10:00:03Z","message":{"id":"msg_2","role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":20,"output_tokens":30,"cache_read_input_tokens":1800,"cache_creation_input_tokens":0,"cost_usd":0.06},"content":[{"type":"text","text":"two again"}]}}`,
	}, "\n")+"\n")
	if !strings.HasSuffix(claudeFile, claudeID+".jsonl") {
		t.Fatalf("unexpected claude fixture path %s", claudeFile)
	}

	// Direct scanner assertions for each format.
	piTot, err := scanUsageFile(context.Background(), "pi", piFile)
	if err != nil {
		t.Fatal(err)
	}
	if piTot.Input != 300 || piTot.Output != 60 || piTot.CacheRead != 80 ||
		piTot.CacheWrite != 10 || piTot.Total != 450 || roundCost(piTot.Cost) != 0.032 {
		t.Fatalf("pi totals wrong: %+v", piTot)
	}
	if piTot.LastContext != 250 {
		t.Fatalf("pi lastContext = %d, want 250", piTot.LastContext)
	}
	claudeTot, err := scanUsageFile(context.Background(), "claude", claudeFile)
	if err != nil {
		t.Fatal(err)
	}
	if claudeTot.Input != 1020 || claudeTot.Output != 130 || claudeTot.CacheRead != 2300 ||
		claudeTot.CacheWrite != 200 || claudeTot.Total != 3650 || roundCost(claudeTot.Cost) != 0.11 {
		t.Fatalf("claude totals wrong: %+v", claudeTot)
	}
	if claudeTot.LastContext != 1820 || claudeTot.Model != "claude-sonnet-4" {
		t.Fatalf("claude context/model wrong: %+v", claudeTot)
	}

	// Aggregate across two threads through the RPC bridge snapshot.
	p := projects.Project{
		ID: "p1", Name: "SuperIU", Root: cwd,
		ProjectThreads: []projects.Thread{
			{ID: "pi-thread", Agent: "pi", Dir: cwd, Task: "Pi thread"},
		},
		Features: []projects.Feature{{
			ID: "f1", Title: "Claude feature",
			Threads: []projects.Thread{
				{ID: "claude-thread", Agent: "claude", Dir: cwd, Record: claudeID},
			},
		}},
	}
	daemon, _ := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
		if q.Op != "snapshot" {
			t.Fatalf("unexpected rpc op %q", q.Op)
		}
		return rpc.Response{State: &projects.State{Active: "p1", Projects: []projects.Project{p}}}
	})
	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	stats, err := bridge.GetUsageStats(context.Background(), GetUsageStatsParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Sessions) != 2 {
		t.Fatalf("sessions = %d, want 2: %+v", len(stats.Sessions), stats.Sessions)
	}
	if stats.TotalTokens != 4100 || stats.InputTokens != 1320 || stats.OutputTokens != 190 ||
		stats.CacheReadTokens != 2380 || stats.CacheWriteTokens != 210 ||
		roundCost(stats.CostUSD) != 0.142 {
		t.Fatalf("aggregate wrong: %+v", stats)
	}
	if stats.LastContextTokens != 1820 || stats.ContextWindow != 200000 {
		t.Fatalf("aggregate context = %d/%d, want 1820/200000",
			stats.LastContextTokens, stats.ContextWindow)
	}
	byThread := map[string]UsageSessionStats{}
	for _, s := range stats.Sessions {
		byThread[s.ThreadID] = s
	}
	if s := byThread["pi-thread"]; s.TotalTokens != 450 || s.Title != "Pi thread" || s.Agent != "pi" || s.Model != "deepseek-flash" {
		t.Fatalf("pi session = %+v", s)
	}
	if s := byThread["claude-thread"]; s.TotalTokens != 3650 || s.Title != "Claude feature" || s.Agent != "claude" || s.Model != "claude-sonnet-4" {
		t.Fatalf("claude session = %+v", s)
	}

	// Filtering to one thread returns only that session.
	one, err := bridge.GetUsageStats(context.Background(), GetUsageStatsParams{
		ProjectID: "p1", ThreadID: "claude-thread",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Sessions) != 1 || one.TotalTokens != 3650 || one.LastContextTokens != 1820 {
		t.Fatalf("thread filter = %+v", one)
	}
}

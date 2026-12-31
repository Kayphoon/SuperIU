package chatmerge

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestMergeEmpty(t *testing.T) {
	for _, in := range []Input{{}, {Raw: []RawMessage{}, Batches: []BatchGroup{}, Reports: []ReportEntry{}}} {
		got := Merge(in)
		if got == nil {
			t.Fatalf("Merge returned nil slice")
		}
		if len(got) != 0 {
			t.Fatalf("len = %d, want 0", len(got))
		}
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if string(raw) != "[]" {
			t.Fatalf("json = %s, want []", raw)
		}
	}
}

func TestMergeRawPartsAndFiltering(t *testing.T) {
	in := Input{Raw: []RawMessage{
		{
			ID:             "m1",
			Role:           "assistant",
			Author:         "Claude Code",
			Agent:          "claude",
			Model:          "claude-sonnet",
			CreatedAt:      "2025-01-01T10:00:00Z",
			Thinkings:      []string{"let me think", "   "},
			Texts:          []string{"hello", "  \n\t "},
			Streaming:      true,
			ContextPercent: 42.5,
			InputTokens:    100,
			OutputTokens:   20,
			Tools: []RawTool{
				{ID: "t1", Name: "Bash", Summary: "run tests", ArgsPreview: "go test ./...", Result: "", Status: "running"},
				{ID: "t2", Name: "Edit", Summary: "edit file", ArgsPreview: "a.go", Result: "ok", Status: "done", FilePath: "a.go", Additions: 3, Deletions: 1},
				{ID: "t3", Name: "Read", Status: "weird"},
			},
		},
		// Blank text with no other parts must be dropped.
		{ID: "m2", Role: "assistant", CreatedAt: "2025-01-01T10:01:00Z", Texts: []string{"   ", "\n\t"}, Thinkings: []string{"  "}},
		// Whitespace-only tool-less user message is dropped too.
		{ID: "m3", Role: "user", CreatedAt: "2025-01-01T10:02:00Z", Texts: []string{" "}},
		// Real user message kept; default role when unknown is assistant.
		{ID: "m4", Role: "user", CreatedAt: "2025-01-01T10:03:00Z", Texts: []string{"hi"}},
		{ID: "m5", Role: "bogus", CreatedAt: "2025-01-01T10:04:00Z", Texts: []string{"fallback role"}},
	}}

	got := Merge(in)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (blank messages filtered)", len(got))
	}

	m := got[0]
	if m.ID != "m1" || m.Role != "assistant" || m.AuthorLabel != "Claude Code" || m.Agent != "claude" || m.Model != "claude-sonnet" {
		t.Fatalf("unexpected message metadata: %+v", m)
	}
	if !m.Streaming || m.ContextPercent != 42.5 {
		t.Fatalf("streaming/context not carried: %+v", m)
	}
	if m.Usage == nil || m.Usage.Input != 100 || m.Usage.Output != 20 {
		t.Fatalf("usage = %+v, want input 100 output 20", m.Usage)
	}

	var types []string
	for _, p := range m.Parts {
		types = append(types, p.Type)
	}
	wantTypes := []string{"thinking", "text", "tool", "tool", "tool"}
	if !reflect.DeepEqual(types, wantTypes) {
		t.Fatalf("part types = %v, want %v", types, wantTypes)
	}
	if m.Parts[0].Text != "let me think" || m.Parts[1].Text != "hello" {
		t.Fatalf("unexpected thinking/text parts: %+v", m.Parts[:2])
	}
	tool1 := m.Parts[2].Tool
	if tool1 == nil || tool1.ID != "t1" || tool1.Result != "" || tool1.Status != "running" {
		t.Fatalf("tool1 = %+v", tool1)
	}
	tool2 := m.Parts[3].Tool
	if tool2 == nil || tool2.Result != "ok" || tool2.Status != "done" || tool2.FilePath != "a.go" || tool2.Additions != 3 || tool2.Deletions != 1 {
		t.Fatalf("tool2 = %+v", tool2)
	}
	if m.Parts[4].Tool == nil || m.Parts[4].Tool.Status != "done" {
		t.Fatalf("tool3 status default = %+v", m.Parts[4].Tool)
	}

	if got[1].ID != "m4" || got[1].Role != "user" {
		t.Fatalf("user message = %+v", got[1])
	}
	if got[2].ID != "m5" || got[2].Role != "assistant" {
		t.Fatalf("fallback role message = %+v", got[2])
	}
	if got[1].Usage != nil {
		t.Fatalf("expected nil usage for zero tokens, got %+v", got[1].Usage)
	}

	// Empty result must not serialize a "result" key.
	b, err := json.Marshal(m.Parts[2])
	if err != nil {
		t.Fatalf("marshal tool part: %v", err)
	}
	if bytes.Contains(b, []byte(`"result"`)) {
		t.Fatalf("empty tool result serialized: %s", b)
	}
}

func TestMergeBatchCards(t *testing.T) {
	in := Input{
		Raw: []RawMessage{
			// Batch B3 is already present in raw; must not be inserted again.
			{ID: "batch-B3", Role: "assistant", CreatedAt: "2025-01-01T09:00:00Z", Texts: []string{"pre-existing batch card"}},
			// Bare batch ID also counts as already present.
			{ID: "B4", Role: "assistant", CreatedAt: "2025-01-01T09:30:00Z", Texts: []string{"pre-existing B4"}},
		},
		Batches: []BatchGroup{
			{
				BatchID:   "B1",
				StartedAt: "2025-01-01T10:00:00Z",
				Workers: []BatchWorker{
					{ThreadID: "w1", Title: "API", Agent: "claude", Status: "done", StepDone: intPtr(2), StepTotal: intPtr(3), CurrentLine: "tests passing"},
					{ThreadID: "w2", Title: "UI", Agent: "codex", Status: "working"},
					{ThreadID: "w3", Title: "", Agent: "pi", Status: "error", CurrentLine: "boom"},
				},
			},
			{
				BatchID:   "B2",
				StartedAt: "2025-01-01T10:05:00Z",
				Workers: []BatchWorker{
					{ThreadID: "w4", Title: "Docs", Agent: "claude", Status: "working"},
				},
			},
			{
				BatchID:   "B3",
				StartedAt: "2025-01-01T10:10:00Z",
				Workers:   []BatchWorker{{ThreadID: "w5", Status: "done"}},
			},
			{
				BatchID:   "B4",
				StartedAt: "2025-01-01T10:15:00Z",
				Workers:   []BatchWorker{{ThreadID: "w6", Status: "done"}},
			},
		},
	}

	got := Merge(in)
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4 (2 raw + B1 + B2, B3/B4 deduped)", len(got))
	}

	// Locate batch-B1 card.
	var b1 *ChatMessage
	for i := range got {
		if got[i].ID == "batch-B1" {
			b1 = &got[i]
		}
	}
	if b1 == nil {
		t.Fatalf("batch-B1 card missing: %+v", got)
	}
	if b1.Role != "assistant" {
		t.Fatalf("batch card role = %q, want assistant", b1.Role)
	}
	if len(b1.Parts) != 1 || b1.Parts[0].Type != "progress_card" {
		t.Fatalf("batch card parts = %+v", b1.Parts)
	}
	p := b1.Parts[0]
	if p.BatchID != "B1" || p.Summary != "3 threads" || p.DoneCount != 1 || p.TotalCount != 3 {
		t.Fatalf("progress card = %+v", p)
	}
	if len(p.Items) != 3 {
		t.Fatalf("items len = %d, want 3", len(p.Items))
	}
	it0 := p.Items[0]
	if it0.ThreadID != "w1" || it0.Title != "API" || it0.Agent != "claude" || it0.Status != "done" ||
		it0.StepDone == nil || *it0.StepDone != 2 || it0.StepTotal == nil || *it0.StepTotal != 3 ||
		it0.CurrentLine != "tests passing" {
		t.Fatalf("item0 = %+v", it0)
	}
	it1 := p.Items[1]
	if it1.ThreadID != "w2" || it1.Status != "working" || it1.StepDone != nil || it1.StepTotal != nil || it1.CurrentLine != "" {
		t.Fatalf("item1 = %+v", it1)
	}
	it2 := p.Items[2]
	if it2.Title != "w3" || it2.Status != "error" || it2.CurrentLine != "boom" {
		t.Fatalf("item2 (title fallback/currentLine) = %+v", it2)
	}

	var b2 *ChatMessage
	for i := range got {
		if got[i].ID == "batch-B2" {
			b2 = &got[i]
		}
	}
	if b2 == nil {
		t.Fatalf("batch-B2 card missing: %+v", got)
	}
	p2 := b2.Parts[0]
	if p2.Summary != "1 thread" || p2.DoneCount != 0 || p2.TotalCount != 1 || len(p2.Items) != 1 {
		t.Fatalf("B2 progress card = %+v", p2)
	}

	// Ensure no synthetic card for B3/B4 besides the raw messages.
	countB3, countB4Raw, countB4Card := 0, 0, 0
	for _, m := range got {
		switch m.ID {
		case "batch-B3":
			countB3++
		case "B4":
			countB4Raw++
		case "batch-B4":
			countB4Card++
		}
	}
	if countB3 != 1 || countB4Raw != 1 || countB4Card != 0 {
		t.Fatalf("B3/B4 count = %d/%d/%d, want 1/1/0 (raw only, no synthetic card)", countB3, countB4Raw, countB4Card)
	}

	// doneCount=0 must still serialize (required field in types.ts).
	rawB2, err := json.Marshal(b2.Parts[0])
	if err != nil {
		t.Fatalf("marshal B2 card: %v", err)
	}
	if !bytes.Contains(rawB2, []byte(`"doneCount":0`)) {
		t.Fatalf("doneCount:0 missing from JSON: %s", rawB2)
	}
	if !bytes.Contains(rawB2, []byte(`"totalCount":1`)) {
		t.Fatalf("totalCount:1 missing from JSON: %s", rawB2)
	}
	if !bytes.Contains(rawB2, []byte(`"items":[`)) {
		t.Fatalf("items missing from JSON: %s", rawB2)
	}
}

func TestMergeBatchEmptyWorkersNonNilItems(t *testing.T) {
	got := Merge(Input{Batches: []BatchGroup{{BatchID: "B0", StartedAt: "2025-01-01T00:00:00Z"}}})
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	p := got[0].Parts[0]
	if p.Items == nil {
		t.Fatalf("items must be non-nil empty slice")
	}
	if p.Summary != "0 threads" || p.DoneCount != 0 || p.TotalCount != 0 {
		t.Fatalf("card = %+v", p)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !bytes.Contains(b, []byte(`"items":[]`)) {
		t.Fatalf("want items:[], got %s", b)
	}
}

func TestMergeReportsTimelineAndStatusNormalization(t *testing.T) {
	in := Input{
		Raw: []RawMessage{
			{ID: "m-early", Role: "user", CreatedAt: "2025-01-01T10:00:00Z", Texts: []string{"start"}},
			{ID: "m-late", Role: "assistant", CreatedAt: "2025-01-01T10:10:00Z", Texts: []string{"end"}},
		},
		Batches: []BatchGroup{{
			BatchID:   "B1",
			StartedAt: "2025-01-01T10:05:00Z",
			Workers:   []BatchWorker{{ThreadID: "w1", Title: "T1", Agent: "claude", Status: "done"}},
		}},
		Reports: []ReportEntry{
			{ID: "r1", ThreadID: "w1", ThreadTitle: "T1", TaskID: "task-9", Summary: "all good", Status: "completed", CreatedAt: "2025-01-01T10:03:00Z"},
			{ID: "r2", ThreadID: "w2", ThreadTitle: "T2", Summary: "need answer", Status: "needs_input", CreatedAt: "2025-01-01T10:07:00Z"},
			{ID: "r3", ThreadID: "w3", Summary: "broke", Status: "ERROR", CreatedAt: "2025-01-01T10:01:00Z"},
		},
	}

	got := Merge(in)
	wantIDs := []string{"m-early", "report-r3", "report-r1", "batch-B1", "report-r2", "m-late"}
	if len(got) != len(wantIDs) {
		t.Fatalf("len = %d, want %d: %+v", len(got), len(wantIDs), got)
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("order[%d] = %q, want %q (all: %v)", i, got[i].ID, want, ids(got))
		}
	}

	byID := map[string]ChatMessage{}
	for _, m := range got {
		byID[m.ID] = m
	}

	r1 := byID["report-r1"]
	if r1.Role != "assistant" || r1.CreatedAt != "2025-01-01T10:03:00Z" {
		t.Fatalf("r1 message = %+v", r1)
	}
	p1 := r1.Parts[0]
	if p1.Type != "report" || p1.ThreadID != "w1" || p1.ThreadTitle != "T1" || p1.TaskID != "task-9" ||
		p1.Summary != "all good" || p1.Status != "done" {
		t.Fatalf("r1 part = %+v", p1)
	}
	if byID["report-r2"].Parts[0].Status != "needs_you" {
		t.Fatalf("r2 status = %q, want needs_you", byID["report-r2"].Parts[0].Status)
	}
	if byID["report-r3"].Parts[0].Status != "failed" {
		t.Fatalf("r3 status = %q, want failed", byID["report-r3"].Parts[0].Status)
	}
	if byID["report-r3"].Parts[0].ThreadTitle != "w3" {
		t.Fatalf("r3 threadTitle fallback = %q, want w3", byID["report-r3"].Parts[0].ThreadTitle)
	}

	cases := map[string]string{
		"done":         "done",
		"completed":    "done",
		"OK":           "done",
		"":             "done",
		"unknown":      "done",
		"needs_you":    "needs_you",
		"needs-you":    "needs_you",
		"needs you":    "needs_you",
		"needs_input":  "needs_you",
		"blocked":      "needs_you",
		"failed":       "failed",
		"error":        "failed",
		"cancelled":    "failed",
		"timed_out":    "failed",
		"  FAILED  ":   "failed",
		"needs_review": "needs_you",
	}
	for in, want := range cases {
		if got := normalizeReportStatus(in); got != want {
			t.Errorf("normalizeReportStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMergeReportDedupesRawID(t *testing.T) {
	got := Merge(Input{
		Raw:     []RawMessage{{ID: "report-r1", Role: "assistant", CreatedAt: "2025-01-01T10:00:00Z", Texts: []string{"raw report"}}},
		Reports: []ReportEntry{{ID: "r1", ThreadID: "w1", ThreadTitle: "T1", Summary: "s", Status: "done", CreatedAt: "2025-01-01T10:00:00Z"}},
	})
	if len(got) != 1 || got[0].Parts[0].Type != "text" {
		t.Fatalf("raw report should not be duplicated: %+v", got)
	}
}

func TestMergeStableOrderSameTimestampAndTimezones(t *testing.T) {
	ts := "2025-01-01T10:00:00Z"
	got := Merge(Input{
		Raw: []RawMessage{
			{ID: "a", Role: "assistant", CreatedAt: ts, Texts: []string{"a"}},
			{ID: "b", Role: "assistant", CreatedAt: ts, Texts: []string{"b"}},
			// Same instant expressed in +02:00.
			{ID: "c", Role: "assistant", CreatedAt: "2025-01-01T12:00:00+02:00", Texts: []string{"c"}},
		},
		Batches: []BatchGroup{{BatchID: "B1", StartedAt: ts, Workers: []BatchWorker{{ThreadID: "w1", Status: "working"}}}},
		Reports: []ReportEntry{{ID: "r1", ThreadID: "w1", ThreadTitle: "T1", Summary: "s", Status: "done", CreatedAt: ts}},
	})
	wantIDs := []string{"a", "b", "c", "batch-B1", "report-r1"}
	if len(got) != len(wantIDs) {
		t.Fatalf("len = %d, want %d", len(got), len(wantIDs))
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("order[%d] = %q, want %q (all: %v)", i, got[i].ID, want, ids(got))
		}
	}

	// Unparsable timestamps sort after valid ones, keeping relative order.
	got = Merge(Input{Raw: []RawMessage{
		{ID: "bad1", Role: "assistant", CreatedAt: "not-a-time", Texts: []string{"x"}},
		{ID: "good", Role: "assistant", CreatedAt: "2025-01-01T00:00:00Z", Texts: []string{"y"}},
		{ID: "bad2", Role: "assistant", CreatedAt: "not-a-time", Texts: []string{"z"}},
	}})
	wantBad := []string{"good", "bad1", "bad2"}
	for i, want := range wantBad {
		if got[i].ID != want {
			t.Fatalf("unparsable order[%d] = %q, want %q (all: %v)", i, got[i].ID, want, ids(got))
		}
	}
}

func TestMergeJSONShapeMatchesTypesTS(t *testing.T) {
	in := Input{
		Raw: []RawMessage{{
			ID:             "m1",
			Role:           "assistant",
			Author:         "Claude Code",
			Agent:          "claude",
			Model:          "claude-sonnet",
			CreatedAt:      "2025-01-01T10:00:00Z",
			Thinkings:      []string{"thinking text"},
			Texts:          []string{"answer text"},
			Tools:          []RawTool{{ID: "t1", Name: "Bash", Summary: "ls", Status: "running"}, {ID: "t2", Name: "Edit", Result: "ok", Status: "done"}},
			Streaming:      true,
			ContextPercent: 10,
			InputTokens:    5,
			OutputTokens:   6,
		}},
		Batches: []BatchGroup{{
			BatchID:   "B1",
			StartedAt: "2025-01-01T10:01:00Z",
			Workers: []BatchWorker{
				{ThreadID: "w1", Title: "T1", Agent: "claude", Status: "done", StepDone: intPtr(1), StepTotal: intPtr(2), CurrentLine: "done line"},
				{ThreadID: "w2", Title: "T2", Agent: "codex", Status: "working"},
			},
		}},
		Reports: []ReportEntry{{
			ID:          "r1",
			ThreadID:    "w1",
			ThreadTitle: "T1",
			Summary:     "report summary",
			Status:      "needs_you",
			CreatedAt:   "2025-01-01T10:02:00Z",
		}},
	}

	got := Merge(in)
	blob, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// No nested "Parts" level anywhere (must be lowercase "parts").
	if bytes.Contains(blob, []byte(`"Parts"`)) {
		t.Fatalf("unexpected capital Parts key in JSON: %s", blob)
	}

	var msgs []map[string]any
	if err := json.Unmarshal(blob, &msgs); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("messages len = %d, want 3", len(msgs))
	}

	// Locate messages by id.
	byID := map[string]map[string]any{}
	for _, m := range msgs {
		byID[m["id"].(string)] = m
	}

	// Top-level ChatMessage keys must be in the types.ts set.
	allowedMsgKeys := setOf("id", "role", "authorLabel", "agent", "model", "createdAt", "parts", "streaming", "usage", "costUsd", "contextPercent")
	for id, m := range byID {
		for k := range m {
			if !allowedMsgKeys[k] {
				t.Fatalf("message %s has unexpected key %q", id, k)
			}
		}
		for _, req := range []string{"id", "role", "createdAt", "parts"} {
			if _, ok := m[req]; !ok {
				t.Fatalf("message %s missing required key %q", id, req)
			}
		}
	}

	rawParts := byID["m1"]["parts"].([]any)
	if len(rawParts) != 4 {
		t.Fatalf("m1 parts len = %d, want 4 (thinking,text,tool,tool)", len(rawParts))
	}
	thinking := rawParts[0].(map[string]any)
	assertKeys(t, "thinking part", thinking, setOf("type", "text"), []string{"type", "text"})
	if thinking["type"] != "thinking" || thinking["text"] != "thinking text" {
		t.Fatalf("thinking part = %+v", thinking)
	}

	text := rawParts[1].(map[string]any)
	assertKeys(t, "text part", text, setOf("type", "text"), []string{"type", "text"})
	if text["type"] != "text" || text["text"] != "answer text" {
		t.Fatalf("text part = %+v", text)
	}

	toolPart := rawParts[2].(map[string]any)
	assertKeys(t, "tool part", toolPart, setOf("type", "tool"), []string{"type", "tool"})
	tool := toolPart["tool"].(map[string]any)
	allowedToolKeys := setOf("id", "name", "summary", "argsPreview", "input", "result", "status", "durationMs", "filePath", "additions", "deletions")
	for k := range tool {
		if !allowedToolKeys[k] {
			t.Fatalf("tool has unexpected key %q: %+v", k, tool)
		}
	}
	for _, req := range []string{"id", "name", "status"} {
		if _, ok := tool[req]; !ok {
			t.Fatalf("tool missing required key %q: %+v", req, tool)
		}
	}
	if _, ok := tool["result"]; ok {
		t.Fatalf("empty result must not be serialized: %+v", tool)
	}
	if tool["id"] != "t1" || tool["name"] != "Bash" || tool["status"] != "running" {
		t.Fatalf("tool = %+v", tool)
	}
	tool2 := rawParts[3].(map[string]any)["tool"].(map[string]any)
	if tool2["result"] != "ok" {
		t.Fatalf("tool2 result = %+v", tool2)
	}

	batchParts := byID["batch-B1"]["parts"].([]any)
	if len(batchParts) != 1 {
		t.Fatalf("batch parts len = %d, want 1", len(batchParts))
	}
	card := batchParts[0].(map[string]any)
	assertKeys(t, "progress_card part", card,
		setOf("type", "batchId", "summary", "doneCount", "totalCount", "items"),
		[]string{"type", "batchId", "summary", "doneCount", "totalCount", "items"})
	if card["type"] != "progress_card" || card["batchId"] != "B1" || card["summary"] != "2 threads" {
		t.Fatalf("progress card = %+v", card)
	}
	if card["doneCount"].(float64) != 1 || card["totalCount"].(float64) != 2 {
		t.Fatalf("progress card counts = %+v", card)
	}
	items := card["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items len = %d, want 2", len(items))
	}
	allowedItemKeys := setOf("threadId", "title", "agent", "status", "stepDone", "stepTotal", "currentLine")
	item0 := items[0].(map[string]any)
	for k := range item0 {
		if !allowedItemKeys[k] {
			t.Fatalf("item0 unexpected key %q: %+v", k, item0)
		}
	}
	for _, req := range []string{"threadId", "title", "agent", "status"} {
		if _, ok := item0[req]; !ok {
			t.Fatalf("item0 missing required key %q: %+v", req, item0)
		}
	}
	if item0["threadId"] != "w1" || item0["title"] != "T1" || item0["agent"] != "claude" || item0["status"] != "done" ||
		item0["stepDone"].(float64) != 1 || item0["stepTotal"].(float64) != 2 || item0["currentLine"] != "done line" {
		t.Fatalf("item0 = %+v", item0)
	}
	item1 := items[1].(map[string]any)
	if _, ok := item1["stepDone"]; ok {
		t.Fatalf("item1 stepDone should be omitted: %+v", item1)
	}
	if _, ok := item1["stepTotal"]; ok {
		t.Fatalf("item1 stepTotal should be omitted: %+v", item1)
	}
	if _, ok := item1["currentLine"]; ok {
		t.Fatalf("item1 currentLine should be omitted: %+v", item1)
	}

	reportParts := byID["report-r1"]["parts"].([]any)
	report := reportParts[0].(map[string]any)
	assertKeys(t, "report part", report,
		setOf("type", "threadId", "threadTitle", "taskId", "summary", "status"),
		[]string{"type", "threadId", "threadTitle", "summary", "status"})
	if report["type"] != "report" || report["threadId"] != "w1" || report["threadTitle"] != "T1" ||
		report["summary"] != "report summary" || report["status"] != "needs_you" {
		t.Fatalf("report part = %+v", report)
	}
	if _, ok := report["taskId"]; ok {
		t.Fatalf("empty taskId should be omitted: %+v", report)
	}
}

func TestMergeDoesNotMutateInput(t *testing.T) {
	done := 2
	total := 3
	in := Input{
		Raw: []RawMessage{
			{ID: "b", Role: "assistant", CreatedAt: "2025-01-01T10:02:00Z", Texts: []string{"b"}},
			{ID: "a", Role: "assistant", CreatedAt: "2025-01-01T10:00:00Z", Texts: []string{"a"}},
		},
		Batches: []BatchGroup{{
			BatchID:   "B1",
			StartedAt: "2025-01-01T10:01:00Z",
			Workers:   []BatchWorker{{ThreadID: "w1", Title: "T", Agent: "claude", Status: "working", StepDone: &done, StepTotal: &total}},
		}},
	}
	rawBefore := append([]RawMessage(nil), in.Raw...)

	got := Merge(in)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if in.Raw[0].ID != rawBefore[0].ID || in.Raw[1].ID != rawBefore[1].ID {
		t.Fatalf("input raw slice was mutated: %+v", in.Raw)
	}
	if done != 2 || total != 3 {
		t.Fatalf("input worker step pointers mutated: %d/%d", done, total)
	}
	// Output pointers must be independent copies.
	item := got[1].Parts[0].Items[0]
	if item.StepDone == &done || item.StepTotal == &total {
		t.Fatalf("output aliases input step pointers")
	}
	*item.StepDone = 99
	if done != 2 {
		t.Fatalf("mutating output changed input: done = %d", done)
	}
}

func TestMergeDeterministicIDs(t *testing.T) {
	// Empty raw/report IDs still yield deterministic IDs.
	got := Merge(Input{
		Raw:     []RawMessage{{Role: "user", CreatedAt: "2025-01-01T10:00:00Z", Texts: []string{"x"}}},
		Reports: []ReportEntry{{ThreadID: "w1", ThreadTitle: "T", Summary: "s", Status: "done", CreatedAt: "2025-01-01T10:01:00Z"}},
	})
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ID != "raw-0" {
		t.Fatalf("raw fallback id = %q, want raw-0", got[0].ID)
	}
	if got[1].ID != "report-0" {
		t.Fatalf("report fallback id = %q, want report-0", got[1].ID)
	}
}

func ids(msgs []ChatMessage) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.ID
	}
	return out
}

func setOf(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func assertKeys(t *testing.T, label string, obj map[string]any, allowed map[string]bool, required []string) {
	t.Helper()
	for k := range obj {
		if !allowed[k] {
			t.Fatalf("%s has unexpected key %q: %+v", label, k, obj)
		}
	}
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			t.Fatalf("%s missing required key %q: %+v", label, k, obj)
		}
	}
}

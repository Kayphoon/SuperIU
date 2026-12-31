package transcript

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	t0 = "2026-01-01T10:00:00Z"
	t1 = "2026-01-01T10:00:01Z"
	t2 = "2026-01-01T10:00:05Z"
	t3 = "2026-01-01T10:00:06Z"
	t4 = "2026-01-01T10:00:08Z"
)

func mustMessages(t *testing.T, kind, data string) []Message {
	t.Helper()
	msgs, err := ParseBytes(kind, []byte(data))
	if err != nil {
		t.Fatalf("ParseBytes(%s): %v", kind, err)
	}
	return msgs
}

func findMessage(msgs []Message, id string) *Message {
	for i := range msgs {
		if msgs[i].ID == id {
			return &msgs[i]
		}
	}
	return nil
}

func findTool(m *Message, id string) *ToolInfo {
	if m == nil {
		return nil
	}
	for _, p := range m.Parts {
		if p.Type == "tool" && p.Tool != nil && p.Tool.ID == id {
			return p.Tool
		}
	}
	return nil
}

func TestParseClaude(t *testing.T) {
	data := strings.Join([]string{
		`{"type":"user","uuid":"u1","timestamp":"` + t0 + `","message":{"role":"user","content":"Hello **markdown**"}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"` + t1 + `","message":{"role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":10,"cache_creation_input_tokens":5},"content":[{"type":"thinking","thinking":"Let me think"},{"type":"text","text":"Here is the plan\n\n` + "```go" + `\nfmt.Println()\n` + "```" + `"},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"npm test"}}]}}`,
		`{"type":"user","uuid":"u2","timestamp":"` + t2 + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"all tests pass"},{"type":"text","text":"thanks"}]}}`,
		`{"type":"assistant","uuid":"a2","timestamp":"` + t3 + `","message":{"role":"assistant","model":"claude-sonnet-4","content":[{"type":"tool_use","id":"toolu_2","name":"Edit","input":{"file_path":"internal/server/brief.go","old_string":"a\nb\nc","new_string":"a\nB\nc\nd"}},{"type":"tool_use","id":"toolu_3","name":"Read","input":{"file_path":"README.md"}}]}}`,
		`{"type":"user","uuid":"u3","timestamp":"` + t4 + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_2","content":"ok"},{"type":"tool_result","tool_use_id":"toolu_3","content":"Error: no such file","is_error":true}]}}`,
		`{not json at all`,
		``,
	}, "\n")
	msgs := mustMessages(t, "claude", data)
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4: %#v", len(msgs), msgs)
	}
	u1 := findMessage(msgs, "u1")
	if u1 == nil || u1.Role != "user" || u1.Parts[0].Text != "Hello **markdown**" {
		t.Fatalf("user message wrong: %#v", u1)
	}
	a1 := findMessage(msgs, "a1")
	if a1 == nil || a1.Role != "assistant" || a1.Model != "claude-sonnet-4" {
		t.Fatalf("assistant message wrong: %#v", a1)
	}
	if len(a1.Parts) != 3 || a1.Parts[0].Type != "thinking" || a1.Parts[1].Type != "text" || a1.Parts[2].Type != "tool" {
		t.Fatalf("a1 parts wrong: %#v", a1.Parts)
	}
	if !strings.Contains(a1.Parts[1].Text, "Here is the plan") || !strings.Contains(a1.Parts[1].Text, "```go") {
		t.Fatalf("markdown text not preserved: %q", a1.Parts[1].Text)
	}
	if a1.Usage["input"] != 100 || a1.Usage["output"] != 20 || a1.Usage["cacheRead"] != 10 || a1.Usage["cacheWrite"] != 5 {
		t.Fatalf("usage wrong: %#v", a1.Usage)
	}
	bash := findTool(a1, "toolu_1")
	if bash == nil || bash.Summary != "Bash · npm test" || bash.Status != StatusDone || bash.Result != "all tests pass" || bash.DurationMs != 4000 {
		t.Fatalf("bash tool wrong: %#v", bash)
	}
	if bash.ArgsPreview != "npm test" {
		t.Fatalf("bash argsPreview = %q", bash.ArgsPreview)
	}
	u2 := findMessage(msgs, "u2")
	if u2 == nil || u2.Role != "user" || len(u2.Parts) != 1 || u2.Parts[0].Text != "thanks" {
		t.Fatalf("u2 wrong: %#v", u2)
	}
	a2 := findMessage(msgs, "a2")
	if a2 == nil || len(a2.Parts) != 2 {
		t.Fatalf("a2 wrong: %#v", a2)
	}
	edit := findTool(a2, "toolu_2")
	if edit == nil || edit.Status != StatusDone || edit.FilePath != "internal/server/brief.go" {
		t.Fatalf("edit wrong: %#v", edit)
	}
	if edit.Additions != 2 || edit.Deletions != 1 || edit.Summary != "Edit · internal/server/brief.go (+2 -1)" {
		t.Fatalf("edit diff wrong: summary=%q adds=%d dels=%d", edit.Summary, edit.Additions, edit.Deletions)
	}
	read := findTool(a2, "toolu_3")
	if read == nil || read.Status != StatusError || read.Result != "Error: no such file" || read.Summary != "Read · README.md" {
		t.Fatalf("parallel read wrong: %#v", read)
	}
	if findMessage(msgs, "u3") != nil {
		t.Fatalf("tool_result-only line became an orphan message")
	}
}

func TestParseClaudeRunningAndSystem(t *testing.T) {
	data := strings.Join([]string{
		`{"type":"user","uuid":"u1","timestamp":"` + t0 + `","message":{"role":"user","content":"run"}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"` + t1 + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"sleep 10"}}]}}`,
		`{"type":"system","subtype":"local_command","uuid":"s1","timestamp":"` + t2 + `","content":"<command-name>/status</command-name>"}`,
	}, "\n")
	msgs := mustMessages(t, "claude", data)
	if len(msgs) != 3 {
		t.Fatalf("got %d messages, want 3", len(msgs))
	}
	a1 := findMessage(msgs, "a1")
	if a1 == nil || !a1.Streaming {
		t.Fatalf("trailing assistant with running tool should be streaming: %#v", a1)
	}
	tool := findTool(a1, "t1")
	if tool == nil || tool.Status != StatusRunning {
		t.Fatalf("running tool wrong: %#v", tool)
	}
	s1 := findMessage(msgs, "s1")
	if s1 == nil || s1.Role != "user" || s1.Parts[0].Text != "/status" {
		t.Fatalf("local command wrong: %#v", s1)
	}
}

func TestParseCodex(t *testing.T) {
	data := strings.Join([]string{
		`{"type":"session_meta","timestamp":"` + t0 + `","payload":{"id":"sess-1","cwd":"/tmp/proj"}}`,
		`{"type":"turn_context","timestamp":"` + t0 + `","payload":{"model":"gpt-5-codex","cwd":"/tmp/proj"}}`,
		`{"type":"response_item","timestamp":"` + t0 + `","payload":{"id":"item-u0","type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions for /tmp/proj"}]}}`,
		`{"type":"response_item","timestamp":"` + t0 + `","payload":{"id":"item-u1","type":"message","role":"user","content":[{"type":"input_text","text":"fix the bug"}]}}`,
		`{"type":"response_item","timestamp":"` + t1 + `","payload":{"id":"item-r1","type":"reasoning","summary":[{"type":"summary_text","text":"Thinking about it"}]}}`,
		`{"type":"response_item","timestamp":"` + t1 + `","payload":{"id":"item-a1","type":"message","role":"assistant","content":[{"type":"output_text","text":"Fixed it <oai-mem-citation>cite</oai-mem-citation>"}]}}`,
		`{"type":"response_item","timestamp":"` + t1 + `","payload":{"id":"item-c1","type":"function_call","name":"shell","call_id":"call_1","arguments":"{\"command\":[\"bash\",\"-lc\",\"go test ./...\"],\"workdir\":\"/tmp/proj\"}"}}`,
		`{"type":"response_item","timestamp":"` + t2 + `","payload":{"type":"function_call_output","call_id":"call_1","output":"{\"output\":\"ok\\n\",\"metadata\":{\"exit_code\":0}}"}}`,
		`{"type":"response_item","timestamp":"` + t2 + `","payload":{"id":"item-c2","type":"function_call","name":"exec_command","call_id":"call_2","arguments":"{\"cmd\":[\"ls\",\"-la\"],\"workdir\":\"/tmp/proj\"}"}}`,
		`{"type":"response_item","timestamp":"` + t3 + `","payload":{"type":"function_call_output","call_id":"call_2","output":"Exit code: 2\nboom"}}`,
		`{"type":"event_msg","timestamp":"` + t3 + `","payload":{"type":"token_count","info":{"model_context_window":1000,"last_token_usage":{"input_tokens":100,"output_tokens":50,"cached_input_tokens":20,"total_tokens":150}}}}`,
		`{"type":"event_msg","timestamp":"` + t4 + `","payload":{"type":"turn_aborted"}}`,
	}, "\n")
	msgs := mustMessages(t, "codex", data)
	if findMessage(msgs, "item-u0") != nil {
		t.Fatalf("AGENTS.md context message should be skipped")
	}
	u1 := findMessage(msgs, "item-u1")
	if u1 == nil || u1.Role != "user" || u1.Parts[0].Text != "fix the bug" {
		t.Fatalf("codex user wrong: %#v", u1)
	}
	r1 := findMessage(msgs, "item-r1")
	if r1 == nil || len(r1.Parts) != 1 || r1.Parts[0].Type != "thinking" || r1.Parts[0].Text != "Thinking about it" {
		t.Fatalf("codex reasoning wrong: %#v", r1)
	}
	a1 := findMessage(msgs, "item-a1")
	if a1 == nil || a1.Parts[0].Text != "Fixed it" || a1.Model != "gpt-5-codex" {
		t.Fatalf("codex assistant wrong: %#v", a1)
	}
	c1 := findMessage(msgs, "item-c1")
	if c1 == nil {
		t.Fatalf("codex function_call message missing")
	}
	bash := findTool(c1, "call_1")
	if bash == nil || bash.Name != "Bash" || bash.Summary != "Bash · go test ./..." || bash.Status != StatusDone || bash.Result != "ok\n" || bash.DurationMs != 4000 {
		t.Fatalf("codex bash wrong: %#v", bash)
	}
	c2 := findMessage(msgs, "item-c2")
	ls := findTool(c2, "call_2")
	if ls == nil || ls.Status != StatusError || !strings.Contains(ls.Result, "boom") {
		t.Fatalf("codex error tool wrong: %#v", ls)
	}
	if c2.Usage["input"] != 100 || c2.Usage["output"] != 50 || c2.Usage["cacheRead"] != 20 || c2.ContextPercent != 15 {
		t.Fatalf("codex usage/context wrong: %#v", c2)
	}
	aborted := findMessage(msgs, hashID("codex", []byte(`{"type":"event_msg","timestamp":"`+t4+`","payload":{"type":"turn_aborted"}}`)))
	if aborted == nil || aborted.Parts[0].Text != "Interrupted" {
		t.Fatalf("turn_aborted notice wrong: %#v", aborted)
	}
}

func TestParsePi(t *testing.T) {
	data := strings.Join([]string{
		`{"type":"session","id":"s1","cwd":"/tmp/p","timestamp":"` + t0 + `"}`,
		`{"type":"model_change","id":"m1","modelId":"claude-sonnet-4"}`,
		`{"type":"message","id":"u1","timestamp":"` + t0 + `","message":{"role":"user","content":[{"type":"text","text":"hi pi"}]}}`,
		`{"type":"message","id":"a1","timestamp":"` + t1 + `","message":{"role":"assistant","model":"claude-sonnet-4","timestamp":1700000000000,"usage":{"input":10,"output":5,"cacheRead":2,"cacheWrite":1,"cost":{"total":0.012}},"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"running"},{"type":"toolCall","id":"tc1","name":"bash","arguments":{"command":"go test ./...","i":"run tests"}},{"type":"toolCall","id":"tc2","name":"edit","arguments":{"path":"x.go","oldText":"a","newText":"b"}}]}}`,
		`{"type":"message","id":"r1","timestamp":"` + t3 + `","message":{"role":"toolResult","toolCallId":"tc1","content":[{"type":"text","text":"PASS"}],"isError":false}}`,
		`{"type":"message","id":"r2","timestamp":"` + t4 + `","message":{"role":"toolResult","toolCallId":"tc2","content":[{"type":"text","text":"failed"}],"isError":true,"details":{"oldText":"a","newText":"b","path":"x.go"}}}`,
		`{"type":"message","id":"a2","timestamp":"` + t4 + `","message":{"role":"assistant","content":[{"type":"text","text":"done"}],"stopReason":"error","errorMessage":"rate limit"}}`,
	}, "\n")
	msgs := mustMessages(t, "pi", data)
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4: %#v", len(msgs), msgs)
	}
	u1 := findMessage(msgs, "u1")
	if u1 == nil || u1.Parts[0].Text != "hi pi" {
		t.Fatalf("pi user wrong: %#v", u1)
	}
	a1 := findMessage(msgs, "pi:1700000000000")
	if a1 == nil || a1.Model != "claude-sonnet-4" {
		t.Fatalf("pi assistant wrong: %#v", a1)
	}
	if len(a1.Parts) != 4 || a1.Parts[0].Type != "thinking" || a1.Parts[1].Text != "running" {
		t.Fatalf("pi assistant parts wrong: %#v", a1.Parts)
	}
	if a1.Usage["input"] != 10 || a1.Usage["output"] != 5 || a1.Usage["cacheRead"] != 2 || a1.Usage["cacheWrite"] != 1 || a1.CostUSD != 0.012 {
		t.Fatalf("pi usage/cost wrong: %#v cost=%v", a1.Usage, a1.CostUSD)
	}
	bash := findTool(a1, "tc1")
	if bash == nil || bash.Name != "Bash" || bash.Summary != "Bash · run tests" || bash.Status != StatusDone || bash.Result != "PASS" {
		t.Fatalf("pi bash wrong: %#v", bash)
	}
	if bash.DurationMs != 5000 {
		t.Fatalf("pi bash duration = %d, want 5000", bash.DurationMs)
	}
	edit := findTool(a1, "tc2")
	if edit == nil || edit.Name != "Edit" || edit.Status != StatusError || edit.Result != "failed" {
		t.Fatalf("pi edit wrong: %#v", edit)
	}
	if edit.Summary != "Edit · x.go (+1 -1)" || edit.Additions != 1 || edit.Deletions != 1 {
		t.Fatalf("pi edit diff wrong: %q %d %d", edit.Summary, edit.Additions, edit.Deletions)
	}
	sys := findMessage(msgs, "a2:error")
	if sys == nil || sys.Role != "system" || sys.Parts[0].Text != "rate limit" {
		t.Fatalf("pi error notice wrong: %#v", sys)
	}
}

func TestParsePiCompactionAndBashExecution(t *testing.T) {
	data := strings.Join([]string{
		`{"type":"compaction","id":"c1","timestamp":"` + t0 + `"}`,
		`{"type":"message","id":"b1","timestamp":"` + t1 + `","message":{"role":"bashExecution","command":"pwd","output":"/tmp","exitCode":0}}`,
	}, "\n")
	msgs := mustMessages(t, "pi", data)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Parts[0].Text != "Context compacted" {
		t.Fatalf("compaction notice wrong: %#v", msgs[0])
	}
	tool := findTool(&msgs[1], "b1")
	if tool == nil || tool.Name != "Bash" || tool.Summary != "Bash · pwd" || tool.Status != StatusDone || tool.Result != "/tmp" {
		t.Fatalf("bashExecution wrong: %#v", tool)
	}
}

func TestParseAgy(t *testing.T) {
	data := strings.Join([]string{
		`{"step_index":0,"type":"USER_INPUT","created_at":"` + t0 + `","content":"<USER_REQUEST>\nhello agy\n</USER_REQUEST>\n<ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + t1 + `","content":"working on it","thinking":"plan","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"npm test\"","toolAction":"\"run tests\"","Cwd":"\"/tmp\""}},{"name":"replace_file_content","args":{"Path":"\"a.go\"","Target":"\"old\\nline\"","Replacement":"\"new\\nline\\nextra\""}}]}`,
		`{"step_index":2,"type":"GENERIC","created_at":"` + t2 + `","status":"DONE","content":"Created At: x\nCompleted At: y\n\nPASS"}`,
		`{"step_index":3,"type":"GENERIC","created_at":"` + t3 + `","status":"ERROR","content":"Created At: x\nCompleted At: y\n\nERR"}`,
		`{"step_index":4,"type":"ERROR_MESSAGE","created_at":"` + t3 + `","error":"old error"}`,
		`{"step_index":5,"type":"CHECKPOINT","created_at":"` + t4 + `"}`,
		`{"step_index":4,"type":"ERROR_MESSAGE","created_at":"` + t4 + `","error":"new error"}`,
	}, "\n")
	msgs := mustMessages(t, "agy", data)
	if len(msgs) != 3 {
		t.Fatalf("got %d messages, want 3: %#v", len(msgs), msgs)
	}
	u := findMessage(msgs, "agy:0")
	if u == nil || u.Role != "user" || u.Parts[0].Text != "hello agy" {
		t.Fatalf("agy user wrong: %#v", u)
	}
	a := findMessage(msgs, "agy:1")
	if a == nil || len(a.Parts) != 4 {
		t.Fatalf("agy planner wrong: %#v", a)
	}
	if a.Parts[0].Type != "thinking" || a.Parts[0].Text != "plan" || a.Parts[1].Text != "working on it" {
		t.Fatalf("agy thinking/text wrong: %#v", a.Parts)
	}
	bash := findTool(a, "agy:1:0")
	if bash == nil || bash.Name != "Bash" || bash.Summary != "Bash · run tests" || bash.Status != StatusDone || bash.Result != "PASS" {
		t.Fatalf("agy bash wrong: %#v", bash)
	}
	if bash.DurationMs != 4000 {
		t.Fatalf("agy bash duration = %d, want 4000", bash.DurationMs)
	}
	edit := findTool(a, "agy:1:1")
	if edit == nil || edit.Name != "Edit" || edit.Status != StatusError || edit.Result != "ERR" {
		t.Fatalf("agy edit wrong: %#v", edit)
	}
	if edit.Summary != "Edit · a.go (+2 -1)" || edit.Additions != 2 || edit.Deletions != 1 {
		t.Fatalf("agy edit diff wrong: %q %d %d", edit.Summary, edit.Additions, edit.Deletions)
	}
	sys := findMessage(msgs, "agy:4")
	if sys == nil || sys.Parts[0].Text != "new error" {
		t.Fatalf("agy rewind error wrong: %#v", sys)
	}
	if strings.Contains(strings.Join(collectTexts(msgs), "|"), "Context compacted") {
		t.Fatalf("rewound CHECKPOINT step should be dropped")
	}
}

func TestParseAgyJSONHistory(t *testing.T) {
	// Array of role-based history rows.
	msgs := mustMessages(t, "agy", `[{"role":"user","content":"hi"},{"role":"assistant","content":"hello","reasoning":"why"},{"role":"tool","tool_call_id":"x","content":"orphan"}]`)
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Parts[1].Type != "thinking" {
		t.Fatalf("role history wrong: %#v", msgs)
	}
	// Object with steps array.
	obj := `{"steps":[{"step_index":0,"type":"USER_INPUT","content":"from object"},{"step_index":1,"type":"PLANNER_RESPONSE","content":"reply"}]}`
	msgs = mustMessages(t, "agy", obj)
	if len(msgs) != 2 || msgs[0].Parts[0].Text != "from object" || msgs[1].Parts[0].Text != "reply" {
		t.Fatalf("object history wrong: %#v", msgs)
	}
}

func collectTexts(msgs []Message) []string {
	var out []string
	for _, m := range msgs {
		for _, p := range m.Parts {
			out = append(out, p.Text)
		}
	}
	return out
}

func TestMergeMessages(t *testing.T) {
	existing := []Message{{
		ID: "u1", Role: "user", Agent: "claude", Parts: []Part{{Type: "text", Text: "hello"}},
	}, {
		ID: "a1", Role: "assistant", Agent: "claude", Streaming: true,
		Usage: map[string]int64{"input": 5},
		Parts: []Part{
			{Type: "text", Text: "Hel"},
			{Type: "tool", Tool: &ToolInfo{ID: "t1", Name: "Bash", Input: map[string]any{"command": "npm test"}, Summary: "Bash · npm test", Status: StatusRunning}},
		},
	}}
	stream := []Message{{
		ID: "a1", Role: "assistant", Streaming: true,
		Parts: []Part{
			{Type: "text", Text: "Hello world"},
			{Type: "tool", Tool: &ToolInfo{ID: "t1", Name: "Bash", Status: StatusRunning, Result: "partial"}},
		},
	}}
	merged := MergeMessages(existing, stream)
	if len(merged) != 2 {
		t.Fatalf("got %d messages, want 2", len(merged))
	}
	a1 := findMessage(merged, "a1")
	if a1 == nil || !a1.Streaming || a1.Parts[0].Text != "Hello world" {
		t.Fatalf("streaming merge wrong: %#v", a1)
	}
	tool := findTool(a1, "t1")
	if tool == nil || tool.Status != StatusRunning || tool.Result != "partial" || tool.Summary != "Bash · npm test" {
		t.Fatalf("streaming tool merge wrong: %#v", tool)
	}
	// Existing input must not have been mutated by the merge.
	if existing[1].Parts[0].Text != "Hel" {
		t.Fatalf("MergeMessages mutated existing slice")
	}
	final := []Message{{
		ID: "a1", Role: "assistant", Streaming: false,
		Usage: map[string]int64{"output": 7},
		Parts: []Part{
			{Type: "text", Text: "Hello world!"},
			{Type: "tool", Tool: &ToolInfo{ID: "t1", Name: "Bash", Status: StatusDone, Result: "ok", DurationMs: 1234}},
		},
	}, {
		ID: "u2", Role: "user", Parts: []Part{{Type: "text", Text: "next"}},
	}}
	merged = MergeMessages(merged, final)
	if len(merged) != 3 || merged[2].ID != "u2" {
		t.Fatalf("append merge wrong: %#v", merged)
	}
	a1 = findMessage(merged, "a1")
	if a1.Streaming || a1.Parts[0].Text != "Hello world!" {
		t.Fatalf("final merge wrong: %#v", a1)
	}
	if a1.Usage["input"] != 5 || a1.Usage["output"] != 7 {
		t.Fatalf("usage merge wrong: %#v", a1.Usage)
	}
	tool = findTool(a1, "t1")
	if tool == nil || tool.Status != StatusDone || tool.Result != "ok" || tool.DurationMs != 1234 {
		t.Fatalf("final tool merge wrong: %#v", tool)
	}
	if len(a1.Parts) != 2 {
		t.Fatalf("tool part duplicated: %#v", a1.Parts)
	}
}

func TestParseScreenText(t *testing.T) {
	screen := "\x1b[32m❯ hello\x1b[0m\nHi there\nsecond line\n> follow up\nok\n"
	msgs := ParseScreenText("claude", screen)
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4: %#v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Parts[0].Text != "hello" || msgs[0].Agent != "claude" {
		t.Fatalf("screen user 1 wrong: %#v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Parts[0].Text != "Hi there\nsecond line" {
		t.Fatalf("screen assistant 1 wrong: %#v", msgs[1])
	}
	if msgs[2].Role != "user" || msgs[2].Parts[0].Text != "follow up" {
		t.Fatalf("screen user 2 wrong: %#v", msgs[2])
	}
	if msgs[3].Role != "assistant" || msgs[3].Parts[0].Text != "ok" {
		t.Fatalf("screen assistant 2 wrong: %#v", msgs[3])
	}
	if msgs[0].ID != ParseScreenText("claude", screen)[0].ID {
		t.Fatalf("screen IDs should be stable")
	}
	noPrompt := ParseScreenText("codex", "just output\nlines")
	if len(noPrompt) != 1 || noPrompt[0].Role != "assistant" || noPrompt[0].Parts[0].Text != "just output\nlines" {
		t.Fatalf("no-prompt screen wrong: %#v", noPrompt)
	}
	if got := ParseScreenText("codex", "   \n\t"); len(got) != 0 {
		t.Fatalf("blank screen should be empty: %#v", got)
	}
}

func TestParseFileAndTolerance(t *testing.T) {
	msgs, err := ParseFile("claude", filepath.Join("testdata", "claude.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("testdata messages = %d, want 2", len(msgs))
	}
	tool := findTool(&msgs[1], "file-tool-1")
	if tool == nil || tool.Status != StatusDone || tool.Result != "package server" || tool.Summary != "Read · internal/server/brief.go" {
		t.Fatalf("testdata tool wrong: %#v", tool)
	}
	if msgs[1].Model != "claude-sonnet-4" {
		t.Fatalf("testdata model = %q", msgs[1].Model)
	}

	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"claude", "codex", "pi", "agy"} {
		got, err := ParseFile(kind, empty)
		if err != nil {
			t.Fatalf("ParseFile(%s, empty): %v", kind, err)
		}
		if len(got) != 0 {
			t.Fatalf("ParseFile(%s, empty) = %d messages", kind, len(got))
		}
	}
	if _, err := ParseFile("claude", filepath.Join(dir, "missing.jsonl")); err == nil {
		t.Fatalf("ParseFile(missing) should fail")
	}
	if _, err := ParseBytes("unknown", []byte("{}")); !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("ParseBytes(unknown) err = %v, want ErrUnsupportedKind", err)
	}
	if _, err := ParseBytes("", nil); !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("ParseBytes(empty kind) err = %v, want ErrUnsupportedKind", err)
	}
	bad := mustMessages(t, "claude", "garbage\n{\"broken\"\n[1,2,3]\n")
	if len(bad) != 0 {
		t.Fatalf("bad lines produced messages: %#v", bad)
	}
}

func TestAuthorLabelConventions(t *testing.T) {
	if got := authorFor("claude", "user"); got != "User" {
		t.Fatalf("user authorLabel = %q, want User", got)
	}
	if got := authorFor("claude", "system"); got != "System" {
		t.Fatalf("system authorLabel = %q, want System", got)
	}
	for agent, want := range map[string]string{
		"claude": "Claude Code",
		"codex":  "Codex",
		"pi":     "Pi",
		"agy":    "agy",
	} {
		if got := authorFor(agent, "assistant"); got != want {
			t.Fatalf("assistant authorLabel for %s = %q, want %q", agent, got, want)
		}
	}
	msgs := mustMessages(t, "claude", strings.Join([]string{
		`{"type":"user","uuid":"u1","timestamp":"` + t0 + `","message":{"role":"user","content":"hi"}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"` + t1 + `","message":{"role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
	}, "\n"))
	if len(msgs) != 2 || msgs[0].AuthorLabel != "User" || msgs[1].AuthorLabel != "Claude Code" {
		t.Fatalf("parsed authorLabels wrong: %#v", msgs)
	}
}

func TestMergeMessagesStreamingSemantics(t *testing.T) {
	existing := []Message{{ID: "a1", Role: "assistant", Streaming: true, Parts: []Part{{Type: "text", Text: "part"}}}}
	// An empty non-streaming delta must not freeze a streaming message.
	merged := MergeMessages(existing, []Message{{ID: "a1", Streaming: false}})
	if !merged[0].Streaming {
		t.Fatalf("empty non-streaming delta cleared streaming: %#v", merged[0])
	}
	// A running tool (no result yet) is not a final state either.
	merged = MergeMessages(merged, []Message{{ID: "a1", Streaming: false, Parts: []Part{{Type: "tool", Tool: &ToolInfo{ID: "t1", Name: "Bash", Status: StatusRunning}}}}})
	if !merged[0].Streaming {
		t.Fatalf("running-tool non-streaming delta cleared streaming: %#v", merged[0])
	}
	// A non-streaming update carrying final text clears streaming.
	merged = MergeMessages(merged, []Message{{ID: "a1", Streaming: false, Parts: []Part{{Type: "text", Text: "final"}}}})
	if merged[0].Streaming || merged[0].Parts[0].Text != "final" {
		t.Fatalf("final non-streaming update did not clear streaming: %#v", merged[0])
	}
	// Once settled, an empty non-streaming delta keeps it settled.
	merged = MergeMessages(merged, []Message{{ID: "a1", Streaming: false}})
	if merged[0].Streaming {
		t.Fatalf("settled message became streaming: %#v", merged[0])
	}
	// An incoming streaming update turns streaming back on.
	merged = MergeMessages(merged, []Message{{ID: "a1", Streaming: true, Parts: []Part{{Type: "text", Text: "more"}}}})
	if !merged[0].Streaming {
		t.Fatalf("streaming update did not set streaming: %#v", merged[0])
	}
}

func TestMergeMessagesMultiPartOrdinal(t *testing.T) {
	existing := []Message{{ID: "a1", Role: "assistant", Parts: []Part{
		{Type: "text", Text: "a1"},
		{Type: "tool", Tool: &ToolInfo{ID: "t1", Name: "Bash", Status: StatusDone, Result: "ok"}},
		{Type: "text", Text: "a2"},
		{Type: "thinking", Text: "th1"},
	}}}
	// Fewer incoming texts: only the first text updates, second and thinking stay.
	merged := MergeMessages(existing, []Message{{ID: "a1", Parts: []Part{{Type: "text", Text: "b1"}}}})
	p := merged[0].Parts
	if p[0].Text != "b1" || p[2].Text != "a2" || p[3].Text != "th1" {
		t.Fatalf("single text update misaligned: %#v", p)
	}
	if p[1].Type != "tool" || p[1].Tool == nil || p[1].Tool.Result != "ok" {
		t.Fatalf("tool part disturbed by text merge: %#v", p)
	}
	// Two incoming texts map to the 1st and 2nd text in order (skipping the tool).
	merged = MergeMessages(existing, []Message{{ID: "a1", Parts: []Part{{Type: "text", Text: "c1"}, {Type: "text", Text: "c2"}}}})
	p = merged[0].Parts
	if p[0].Text != "c1" || p[2].Text != "c2" || p[3].Text != "th1" {
		t.Fatalf("two text ordinal merge wrong: %#v", p)
	}
	// More incoming texts than existing: extra parts append at the end.
	merged = MergeMessages(existing, []Message{{ID: "a1", Parts: []Part{{Type: "text", Text: "d1"}, {Type: "text", Text: "d2"}, {Type: "text", Text: "d3"}}}})
	p = merged[0].Parts
	if len(p) != 5 || p[0].Text != "d1" || p[2].Text != "d2" || p[4].Text != "d3" || p[3].Text != "th1" {
		t.Fatalf("extra text append wrong: %#v", p)
	}
	// Thinking ordinal update leaves text parts untouched.
	merged = MergeMessages(existing, []Message{{ID: "a1", Parts: []Part{{Type: "thinking", Text: "th2"}}}})
	p = merged[0].Parts
	if p[3].Text != "th2" || p[0].Text != "a1" || p[2].Text != "a2" {
		t.Fatalf("thinking ordinal update wrong: %#v", p)
	}
}

func TestJSONContract(t *testing.T) {
	msg := Message{
		ID: "m1", Role: "assistant", AuthorLabel: "Claude Code", Agent: "claude", Model: "claude-sonnet-4",
		CreatedAt: t0, Streaming: true, Usage: map[string]int64{"input": 1, "output": 2, "cacheRead": 3, "cacheWrite": 4},
		CostUSD: 0.5, ContextPercent: 42.5,
		Parts: []Part{
			{Type: "text", Text: "hi"},
			{Type: "thinking", Text: "hmm", DurationMs: 120},
			{Type: "tool", Tool: &ToolInfo{
				ID: "t1", Name: "Edit", Summary: "Edit · a.go (+1 -1)", ArgsPreview: "a.go",
				Input: map[string]any{"file_path": "a.go"}, Result: "ok", Status: StatusDone,
				FilePath: "a.go", Additions: 1, Deletions: 1, DurationMs: 50,
			}},
		},
	}
	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "role", "authorLabel", "agent", "model", "createdAt", "parts", "streaming", "usage", "costUsd", "contextPercent"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("message JSON missing %q: %s", key, b)
		}
	}
	if _, legacy := raw["author"]; legacy {
		t.Fatalf("message JSON must not use legacy \"author\" key: %s", b)
	}
	if raw["authorLabel"] != "Claude Code" {
		t.Fatalf("authorLabel JSON = %v, want Claude Code", raw["authorLabel"])
	}
	emptyLabel, err := json.Marshal(Message{ID: "x", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(emptyLabel), "authorLabel") {
		t.Fatalf("empty authorLabel should be omitted: %s", emptyLabel)
	}
	usage := raw["usage"].(map[string]any)
	for _, key := range []string{"input", "output", "cacheRead", "cacheWrite"} {
		if _, ok := usage[key]; !ok {
			t.Fatalf("usage JSON missing %q: %s", key, b)
		}
	}
	parts := raw["parts"].([]any)
	toolPart := parts[2].(map[string]any)
	tool := toolPart["tool"].(map[string]any)
	for _, key := range []string{"id", "name", "summary", "argsPreview", "input", "result", "status", "filePath", "additions", "deletions", "durationMs"} {
		if _, ok := tool[key]; !ok {
			t.Fatalf("tool JSON missing %q: %s", key, b)
		}
	}
	if tool["status"] != "done" {
		t.Fatalf("tool status JSON = %v", tool["status"])
	}
}

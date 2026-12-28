package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const testID = "018cc251-f400-7000-8000-000000000001"

func shown(messages []Message) []string {
	var out []string
	for _, m := range messages {
		s := m.Role + ":" + m.Text
		if m.Role == "tool" {
			s = m.Kind + ":" + m.Title
			if m.Kind == "result" {
				s = "result:" + m.Text
			}
			if m.Failed {
				s += "!"
			}
		}
		out = append(out, s)
	}
	return out
}

func TestConversation(t *testing.T) {
	for _, tc := range []struct {
		agent, body string
		want        []string
	}{
		{"claude", `{"type":"user","message":{"role":"user","content":"改登录"}}
{"type":"user","isMeta":true,"message":{"role":"user","content":"Caveat"}}
{"type":"user","message":{"role":"user","content":"<command-name>/model</command-name>"}}
{"type":"assistant","timestamp":"2026-12-28T08:00:00Z","message":{"content":[{"type":"thinking","thinking":"plan"},{"type":"redacted_thinking","data":"x"},{"type":"tool_use","id":"1","name":"Read","input":{"file_path":"/a/b.go"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","is_error":true,"content":[{"type":"text","text":"no file"}]}]}}
{"type":"attachment","attachment":{"type":"queued_command","prompt":"顺便改文档"}}
{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"子代理"}]}}
{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"好了"}]}}
{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}
`, []string{"user:改登录", "thinking:plan", "read:读 b.go", "result:no file!", "user:顺便改文档", "assistant:好了", "notice:已中断"}},
		{"codex", `{"type":"session_meta","payload":{"id":"x","cwd":"/a"}}
{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"rules"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}
{"type":"response_item","payload":{"type":"reasoning","encrypted_content":"secret","summary":[{"type":"summary_text","text":"plan"}]}}
{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"go test ./...\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","output":"ok"}}
{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"await tools.exec_command({cmd: \"git status\", yield_time_ms: 1000})"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}}
`, []string{"user:hi", "thinking:plan", "run:运行 go test ./...", "result:ok", "run:运行 git status", "assistant:done"}},
		{"pi", `{"type":"session","id":"x","cwd":"/a"}
{"type":"message","message":{"role":"user","content":[{"type":"text","text":"hi"}]}}
{"type":"message","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"toolCall","name":"bash","arguments":{"command":"ls"}}]}}
{"type":"message","message":{"role":"toolResult","isError":false,"content":[{"type":"text","text":"dir"}]}}
{"type":"message","message":{"role":"assistant","stopReason":"error","errorMessage":"限额","content":[]}}
`, []string{"user:hi", "run:运行 ls", "result:dir", "notice:出错：限额"}},
		{"agy", `{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>\n改颜色\n</USER_REQUEST><ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}
{"step_index":1,"type":"PLANNER_RESPONSE","content":"旧回答"}
{"step_index":1,"type":"PLANNER_RESPONSE","thinking":"plan","tool_calls":[{"name":"run_command","args":{"CommandLine":"ls"}}]}
{"step_index":2,"type":"GENERIC","content":"Created At: 1\nCompleted At: 2\n\nout"}
{"step_index":3,"type":"PLANNER_RESPONSE","content":"新回答"}
`, []string{"user:改颜色", "thinking:plan", "run:运行 ls", "result:out", "assistant:新回答"}},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "record.jsonl")
			fixture(t, path, tc.body+`{"type":"half`)
			s := source{path, testID}
			page, err := readPage(tc.agent, s, "")
			if err != nil || !page.Reset || page.More || !reflect.DeepEqual(shown(page.Messages), tc.want) {
				t.Fatal(err, page.Reset, shown(page.Messages))
			}
			ids := map[string]bool{}
			for _, m := range page.Messages {
				if ids[m.ID] || m.ID == "" {
					t.Fatal("bad ID", m)
				}
				ids[m.ID] = true
			}
			again, err := readPage(tc.agent, s, page.Next)
			if err != nil || tc.agent != "agy" && (again.Reset || len(again.Messages) != 0 || again.Next != page.Next) {
				t.Fatal(err, again)
			}
		})
	}
}

func TestConversationIncrement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record.jsonl")
	line := func(text string) string {
		return `{"type":"user","message":{"content":"` + text + `"}}` + "\n"
	}
	s := source{path, testID}
	fixture(t, path, line("一")+line("二"))
	first, err := readPage("claude", s, "")
	if err != nil || len(first.Messages) != 2 {
		t.Fatal(err, first)
	}
	fixture(t, path, line("一")+line("二")+line("三"))
	next, err := readPage("claude", s, first.Next)
	if err != nil || next.Reset || len(next.Messages) != 1 || next.Messages[0].Text != "三" {
		t.Fatal(err, next)
	}
	whole, _ := readPage("claude", s, "")
	if whole.Messages[2].ID != next.Messages[0].ID {
		t.Fatal("ID depends on where reading began")
	}
	for name, body := range map[string]string{"rewritten": line("一") + line("乙") + line("三"), "shorter": line("一")} {
		fixture(t, path, body)
		if page, err := readPage("claude", s, next.Next); err != nil || !page.Reset {
			t.Fatal(name, err, page)
		}
	}
	if page, err := readPage("claude", source{path, "other-session"}, first.Next); err != nil || !page.Reset {
		t.Fatal("mark accepted for another session", err)
	}
	// A long record opens at its end.
	fixture(t, path, strings.Repeat(line(strings.Repeat("长", 1000)), firstPage/3000+100)+line("末尾"))
	page, err := readPage("claude", s, "")
	if err != nil || !page.More || page.Messages[len(page.Messages)-1].Text != "末尾" {
		t.Fatal(err, page.More)
	}
}

// procEntry builds a /proc entry with open files and children.
func procEntry(t *testing.T, proc, pid, children string, files ...string) {
	t.Helper()
	dir := filepath.Join(proc, pid)
	fixture(t, filepath.Join(dir, "task", pid, "children"), children)
	if err := os.MkdirAll(filepath.Join(dir, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if err := os.Symlink(f, filepath.Join(dir, "fd", string(rune('3'+i)))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenSource(t *testing.T) {
	home, proc := t.TempDir(), t.TempDir()
	const root = "/work"
	ids := []string{testID, "018cc251-f400-7000-8000-000000000002", "018cc251-f400-7000-8000-000000000003", "018cc251-f400-7000-8000-000000000004"}
	rollout := func(id, meta string) string {
		path := filepath.Join(home, ".codex/sessions/2026/12/28/rollout-2026-12-28T08-00-00-"+id+".jsonl")
		fixture(t, path, `{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/work"`+meta)
		return path
	}
	one, two := rollout(ids[0], "}}\n"), rollout(ids[1], `,"source":"cli"}}`+"\n")
	guardian := rollout(ids[2], `,"source":{"subagent":"review"}}}`+"\n")
	half := rollout(ids[3], "")
	procEntry(t, proc, "10", "11 ", "/dev/null")
	procEntry(t, proc, "11", "", one, guardian)
	procEntry(t, proc, "20", "", two)
	procEntry(t, proc, "30", "", one, two)
	procEntry(t, proc, "40", "", half)
	procEntry(t, proc, "50", "")
	for _, tc := range []struct {
		name string
		pid  int64
		root string
		want string
	}{
		{"launcher with a child and its reviewer", 10, root, ids[0]},
		{"second terminal in the same folder", 20, root, ids[1]},
		{"two main sessions", 30, root, ""},
		{"first line unfinished", 40, root, ""},
		{"nothing open", 50, root, ""},
		{"another folder", 20, "/other", ""},
		{"no process", 99, root, ""},
	} {
		s, err := openSource(proc, "codex", tc.pid, tc.root)
		if s.id != tc.want || (err == nil) != (tc.want != "") {
			t.Fatal(tc.name, s, err)
		}
	}
	base := filepath.Join(home, ".gemini/antigravity-cli")
	fixture(t, filepath.Join(base, "brain", ids[0], ".system_generated/logs/transcript.jsonl"), "")
	procEntry(t, proc, "60", "", filepath.Join(base, "presence", ids[0]+".lock"))
	procEntry(t, proc, "61", "", filepath.Join(base, "presence", ids[1]+".lock"))
	if s, err := openSource(proc, "agy", 60, root); err != nil || s.id != ids[0] {
		t.Fatal(s, err)
	}
	if s, err := openSource(proc, "agy", 61, root); err == nil {
		t.Fatal("record that does not exist yet", s)
	}
}

func TestTurns(t *testing.T) {
	for _, tc := range []struct {
		agent, name, body, state string
		pending, asks            bool
		step                     string
	}{
		{"claude", "tool", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go vet ./..."}}]}}`, "working", true, false, "运行 go vet ./..."},
		{"claude", "question", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion","input":{}}]}}`, "working", true, true, "提问"},
		{"claude", "end", `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}}`, "done", false, false, ""},
		{"claude", "limit", `{"type":"assistant","isApiErrorMessage":true,"message":{"stop_reason":"stop_sequence","content":[{"type":"text","text":"limit"}]}}`, "error", false, false, ""},
		{"claude", "sidechain", `{"type":"user","message":{"content":"go"}}` + "\n" + `{"type":"assistant","isSidechain":true,"message":{"stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}}`, "working", false, false, ""},
		{"codex", "started", `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n" + `{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}}`, "working", true, false, "运行 ls"},
		{"codex", "complete", `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n" + `{"type":"event_msg","payload":{"type":"task_complete"}}`, "done", false, false, ""},
		{"pi", "stop", `{"type":"message","message":{"role":"assistant","stopReason":"stop","content":[]}}`, "done", false, false, ""},
		{"pi", "result", `{"type":"message","message":{"role":"toolResult","content":[]}}`, "working", false, false, ""},
		{"agy", "waiting", `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"view_file","args":{"AbsolutePath":"/a/x.ts"}}]}`, "working", true, false, "读 x.ts"},
		{"agy", "question", `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"ask_question","args":{}}]}`, "working", true, true, "提问"},
		{"agy", "tool canceled", `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"read","args":{"path":"a"}}]}` + "\n" + `{"step_index":2,"type":"GENERIC","status":"CANCELED"}`, "working", false, false, "读 a"},
		{"agy", "error", `{"step_index":1,"type":"ERROR_MESSAGE","error":"unknown"}`, "error", false, false, ""},
		{"agy", "end", `{"step_index":1,"type":"PLANNER_RESPONSE","content":"ok"}`, "done", false, false, ""},
		{"agy", "rewound", `{"step_index":3,"type":"PLANNER_RESPONSE","content":"ok"}` + "\n" + `{"step_index":2,"type":"USER_INPUT","content":"again"}`, "working", false, false, ""},
		{"claude", "nothing", `{"type":"summary"}`, "", false, false, ""},
	} {
		path := filepath.Join(t.TempDir(), "r.jsonl")
		fixture(t, path, tc.body)
		turn, size, err := fileTurn(tc.agent, path)
		if err != nil || size == 0 || turn.State != tc.state || turn.Pending != tc.pending || turn.Asks != tc.asks || turn.Step != tc.step {
			t.Errorf("%s %s: %+v %v", tc.agent, tc.name, turn, err)
		}
	}
}

func TestInterruptedTurns(t *testing.T) {
	for _, tc := range []struct{ agent, body string }{
		{"claude", `{"type":"assistant","message":{"content":"partial"}}
{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}
{"type":"system","subtype":"turn_duration"}`},
		{"codex", `{"type":"response_item","payload":{"type":"message","role":"assistant","content":"partial"}}
{"type":"event_msg","payload":{"type":"turn_aborted","reason":"interrupted"}}`},
		{"pi", `{"type":"message","message":{"role":"assistant","content":"partial","stopReason":"aborted"}}`},
		{"agy", `{"step_index":1,"type":"PLANNER_RESPONSE","content":"partial","status":"CANCELED"}`},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "record.jsonl")
			fixture(t, path, tc.body+"\n")
			turn, _, err := fileTurn(tc.agent, path)
			if err != nil || turn.State != "interrupted" || turn.At == 0 || turn.Reply != "" || turn.Step != "" || turn.Pending || turn.Asks {
				t.Fatal(turn, err)
			}
		})
	}
}

func TestTodos(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.jsonl")
	create := func(id, n, subject string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"TaskCreate","input":{"subject":"` + subject + `"}}]}}` + "\n" +
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"Task #` + n + ` created successfully: ` + subject + `"}]}}` + "\n"
	}
	update := func(n, status string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"u","name":"TaskUpdate","input":{"taskId":"` + n + `","status":"` + status + `"}}]}}` + "\n"
	}
	body := create("a", "1", "读代码") + create("b", "2", "改登录") + create("c", "3", "多余的")
	fixture(t, path, body)
	if got := fileTodos("claude", path); len(got) != 3 || got[0].State != "pending" {
		t.Fatal(got)
	}
	body += update("1", "completed") + update("2", "in_progress") + update("3", "deleted") + update("9", "completed")
	fixture(t, path, body)
	want := []Todo{{"读代码", "done"}, {"改登录", "working"}}
	for range 2 {
		if got := fileTodos("claude", path); !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
	}
	for agent, body := range map[string]string{
		"codex":  `{"type":"response_item","payload":{"type":"function_call","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"读代码\",\"status\":\"completed\"},{\"step\":\"改登录\",\"status\":\"in_progress\"}]}"}}`,
		"agy":    `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"todo_write","args":{"todos":[{"content":"读代码","status":"done"},{"content":"改登录","status":"in_progress"}]}}]}`,
		"pi":     `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","name":"todo","arguments":{"todos":[{"content":"读代码","status":"completed"},{"content":"改登录","status":"in_progress"}]}}]}}`,
		"claude": `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"读代码","status":"completed"},{"content":"改登录","status":"in_progress"}]}}]}}`,
	} {
		path := filepath.Join(t.TempDir(), agent+".jsonl")
		fixture(t, path, body+"\n")
		if got := fileTodos(agent, path); !reflect.DeepEqual(got, want) {
			t.Error(agent, got)
		}
	}
	fixture(t, path, "{}\n")
	if got := fileTodos("claude", path); got != nil {
		t.Fatal("invented steps", got)
	}
}

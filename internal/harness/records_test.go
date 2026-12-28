package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMessages(t *testing.T) {
	const id = "018cc251-f400-7000-8000-000000000001"
	for _, tc := range []struct {
		agent, file, body string
		want              []string
	}{
		{"codex", ".codex/sessions/2024/01/01/rollout-2024-01-01-" + id + ".jsonl", `{"type":"session_meta","payload":{"id":"ID","cwd":"ROOT"}}
{"type":"event_msg","payload":{"type":"user_message","message":"skip duplicate"}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}
{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}]}}
{"type":"response_item","payload":{"type":"function_call","name":"ls","arguments":"{}"}}
{"type":"response_item","payload":{"type":"function_call_output","output":"dir"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}}`, []string{"user:hi", "thinking:plan", "tool:ls {}", "tool:dir", "assistant:done"}},
		{"claude", ".claude/projects/CLAUDE/" + id + ".jsonl", `{"type":"user","sessionId":"ID","cwd":"ROOT","message":{"role":"user","content":"hi"}}
{"type":"assistant","sessionId":"ID","cwd":"ROOT","message":{"role":"assistant","content":[{"type":"thinking","thinking":"plan"},{"type":"tool_use","name":"ls","input":{}},{"type":"text","text":"done"}]}}
{"type":"user","sessionId":"ID","cwd":"ROOT","message":{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":"dir"}]}]}}`, []string{"user:hi", "thinking:plan", "tool:ls {}", "assistant:done", "tool:dir"}},
		{"pi", ".pi/agent/sessions/PI/2026-01-01_" + id + ".jsonl", `{"type":"session","id":"ID","cwd":"ROOT"}
{"type":"message","message":{"role":"user","content":"hi"}}
{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"plan"},{"type":"toolCall","name":"ls","arguments":{}},{"type":"text","text":"done"}]}}
{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"dir"}]}}`, []string{"user:hi", "thinking:plan", "tool:ls {}", "assistant:done", "tool:dir"}},
		{"agy", ".gemini/antigravity-cli/brain/" + id + "/.system_generated/logs/transcript.jsonl", `{"conversationId":"ID","type":"USER_INPUT","content":"hi"}
{"conversationId":"ID","type":"PLANNER_RESPONSE","content":"done"}`, []string{"user:hi", "assistant:done"}},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			f := setup(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			token, err := Start(root, tc.agent)
			if err != nil {
				t.Fatal(err)
			}
			name := strings.NewReplacer("CLAUDE", claudeEscape.ReplaceAllString(root, "-"), "PI", "--"+strings.ReplaceAll(root[1:], "/", "-")+"--").Replace(tc.file)
			path := filepath.Join(home, name)
			body := strings.NewReplacer("ROOT", root, "ID", id).Replace(tc.body)
			fixture(t, path, body)
			fallback := func() {
				t.Helper()
				if got, err := Messages(root, tc.agent, token); err == nil || got != nil {
					t.Fatal("unexpected transcript", got)
				}
				if _, err := Screen(token); err != nil {
					t.Fatal(err)
				}
			}
			fallback()
			source := "herdr:" + tc.agent
			if tc.agent == "agy" {
				source = "herdr:antigravity_cli"
			}
			f.agent.Session = &reference{source, tc.agent, "id", id}
			messages, err := Messages(root, tc.agent, token)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			var got []string
			for _, msg := range messages {
				if msg.ID == "" || seen[msg.ID] {
					t.Fatal("invalid ID")
				}
				seen[msg.ID] = true
				got = append(got, msg.Role+":"+msg.Text)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got)
			}
			if _, err := Messages(home, tc.agent, token); err == nil {
				t.Fatal("wrong project")
			}
			if tc.agent == "pi" {
				fixture(t, filepath.Join(filepath.Dir(path), "duplicate_"+id+".jsonl"), body)
				fallback()
				f.agent.Session = &reference{source, "pi", "path", path}
				again, err := Messages(root, "pi", token)
				if err != nil || !reflect.DeepEqual(again, messages) {
					t.Fatal(err, again)
				}
			}
			fixture(t, path, strings.ReplaceAll(body, id, "different"))
			fallback()
			fixture(t, path, body+"\n{")
			fallback()
			f.agent.Session.Value = "../../etc/passwd"
			fallback()
		})
	}
}

func TestRecordIsolation(t *testing.T) {
	for _, body := range []string{`{"type":"session","cwd":"/other","id":"wanted"}`, `{"type":"session","cwd":"/project","id":"other"}`, `{}`} {
		if _, err := parse(strings.NewReader(body+"\n"+`{"type":"message","message":{"role":"assistant","content":"x"}}`), "pi", "wanted", "/project"); err == nil {
			t.Fatal("mismatched record")
		}
	}
	home := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(home, ".pi")); err != nil {
		t.Fatal(err)
	}
	if safePath(home, filepath.Join(home, ".pi")) {
		t.Fatal("followed symlink")
	}
}

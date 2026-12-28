package harness

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHCRejectInvalid(t *testing.T) {
	for _, s := range []string{"default", "../core", "/tmp/socket", "bad name"} {
		t.Setenv("SUPERIU_HC_SESSION", s)
		if _, err := localHC(); err == nil {
			t.Fatal(s)
		}
	}
	t.Setenv("SUPERIU_HC_SESSION", "")
	if c, err := localHC(); err != nil || c.session != "superiu" {
		t.Fatal(c, err)
	}
	if HCSend("t1", "test") == nil || HCKey("t1", "enter") == nil {
		t.Fatal("accepted raw address")
	}
}

func TestHCIntegration(t *testing.T) {
	if os.Getenv("SUPERIU_HC_INTEGRATION") != "1" {
		t.Skip("see HC.md")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// Keep the Unix socket path short even on hosts with a long TMPDIR.
	dir, err := os.MkdirTemp("/tmp", "siu-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	bin := filepath.Join(dir, ".local/bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".local/bin/hc"), filepath.Join(bin, "hc")); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "XDG_DATA_HOME"} {
		t.Setenv(k, dir)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HC_SOCKET", filepath.Join(dir, "must-not-use"))
	t.Setenv("HC_SESSION", "must-not-use")
	session := "superiu-test-" + strings.ToLower(rand.Text()[:12])
	t.Setenv("SUPERIU_HC_SESSION", session)
	c, err := localHC()
	if err != nil || c.session != session {
		t.Fatal(c, err)
	}
	defer func() {
		var result struct{ Stopped bool }
		if err := c.call(&result, "server", "stop"); err != nil || !result.Stopped {
			t.Errorf("stop test core: %v %+v", err, result)
		}
	}()
	hooked := filepath.Join(dir, "hooked")
	SetHookCommand("/bin/cat >> '" + hooked + "' #")
	defer SetHookCommand("")
	// The simulated CLIs report through OSC 7501 and run session hooks the way
	// the real ones are documented to.
	const fake = `#!/usr/bin/python3
import json, os, subprocess, sys
print('SIMULATED', os.path.basename(sys.argv[0]), *[a for a in sys.argv[1:] if a[0] != '{'], flush=True)
for line in sys.stdin:
    word = line.split()
    if word[:1] == ['state']:
        print('\033]7501;state=' + word[1] + '\033\\', end='', flush=True)
    if word[:1] == ['hook']:
        settings = json.loads(sys.argv[sys.argv.index('--settings') + 1])
        for group in settings['hooks'][word[1]]:
            for h in group['hooks']:
                subprocess.run(['/bin/sh', '-c', h['command']], input=json.dumps({'hook_event_name': word[1], 'terminal': os.environ.get('HC_TERMINAL_ID')}).encode())
    if word[:1] == ['open']:
        kept = open(word[1])
    if line.strip() == 'exit':
        sys.exit(0)
    if line.strip() == 'switch':
        os.execl('/bin/sh', 'sh', '-s')
    print('RECEIVED[' + line.rstrip() + ']', flush=True)
`
	start := func(agent string) string {
		t.Helper()
		path := filepath.Join(bin, agent)
		if err := os.WriteFile(path, []byte(fake), 0700); err != nil {
			t.Fatal(err)
		}
		token, err := HCStart(Spec{Root: dir, Agent: agent})
		if err != nil {
			t.Fatal(agent, err)
		}
		return token
	}
	waitScreen := func(token, want string) {
		t.Helper()
		var text string
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			text, err = HCScreen(token)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(text, want) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("missing %q in %q", want, text)
	}
	observe := func(token string, ok func(Observation) bool) Observation {
		t.Helper()
		var seen []Observation
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			seen, err = HCObserve([]string{token, "invalid"})
			if err != nil {
				t.Fatal(err)
			}
			if !seen[1].Ended {
				t.Fatal("observed an invalid handle")
			}
			if ok(seen[0]) {
				return seen[0]
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("last observation %+v", seen)
		return Observation{}
	}
	reject := func(token string) {
		t.Helper()
		if HCSend(token, "# forbidden") == nil || HCKey(token, "enter") == nil {
			t.Fatal("accepted stale identity")
		}
	}
	var live string
	for _, agent := range []string{"claude", "agy", "pi", "codex"} {
		token := start(agent)
		live = token
		want := "SIMULATED " + agent
		if agent == "codex" {
			want += " --no-daemon"
		}
		waitScreen(token, want)
		if err := HCSend(token, "--force"); err != nil {
			t.Fatal(err)
		}
		waitScreen(token, "RECEIVED[--force]")
		if err := HCKey(token, "enter"); err != nil {
			t.Fatal(err)
		}
		waitScreen(token, "RECEIVED[]")
		if o := observe(token, func(o Observation) bool { return true }); o.Program != "" || o.Ended || o.Unclear {
			t.Fatalf("no report must read as no evidence: %+v", o)
		}
		for _, state := range []string{"working", "blocked", "done"} {
			if state == "done" {
				// hc refuses text while the program is blocked, before typing it.
				if err := HCSend(token, "state done"); !errors.Is(err, ErrNotSent) {
					t.Fatal("typed into a dialog", err)
				}
				if err := c.call(new(any), "send", "--force", token2address(t, token), "state done"); err != nil {
					t.Fatal(err)
				}
			} else if err := HCSend(token, "state "+state); err != nil {
				t.Fatal(err)
			}
			if o := observe(token, func(o Observation) bool { return o.Program == state }); o.ProgramAt == 0 {
				t.Fatalf("%+v", o)
			}
		}
		if _, err := HCMessages(dir, agent, token, "", ""); !errors.Is(err, errRecord) {
			t.Fatal(err)
		}
		_, h, err := hcCheck(token)
		if err != nil {
			t.Fatal(err)
		}
		if agent == "codex" || agent == "agy" {
			// Both keep a file of their session open. Two in one folder differ.
			id := newUUID()
			held := filepath.Join(dir, ".codex/sessions/2026/12/28/rollout-x-"+id+".jsonl")
			body := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q}}`+"\n"+`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"%s"}]}}`+"\n", id, dir, agent)
			if agent == "agy" {
				held = filepath.Join(dir, ".gemini/antigravity-cli/presence", id+".lock")
				fixture(t, filepath.Join(dir, ".gemini/antigravity-cli/brain", id, ".system_generated/logs/transcript.jsonl"), `{"step_index":0,"type":"PLANNER_RESPONSE","content":"agy"}`+"\n")
				body = ""
			}
			fixture(t, held, body)
			if err := HCSend(token, "open "+held); err != nil {
				t.Fatal(err)
			}
			if o := observe(token, func(o Observation) bool { return o.Session == id }); o.Turn.Reply != agent {
				t.Fatalf("%+v", o)
			}
			if m, err := HCMessages(dir, agent, token, "", ""); err != nil || len(m.Messages) != 1 || m.Messages[0].Text != agent {
				t.Fatal(m, err)
			}
		}
		if agent == "agy" {
			var killed any
			if err := c.call(&killed, "kill", h.Address); err != nil {
				t.Fatal(err)
			}
			var replacement struct{ Address, Name string }
			if err := c.call(&replacement, "run", "--bg", "--no-parent", "--name", h.Name, "--cwd", dir, "--", h.Argv[0]); err != nil {
				t.Fatal(err)
			}
			if replacement.Address == h.Address || replacement.Name != h.Name {
				t.Fatal(replacement)
			}
			reject(token)
			if _, err := HCScreen(token); err == nil {
				t.Fatal("read replacement terminal")
			}
		}
		if agent == "claude" {
			file := filepath.Join(dir, ".claude/projects", claudeEscape.ReplaceAllString(dir, "-"), h.Record+".jsonl")
			fixture(t, file, fmt.Sprintf(`{"type":"user","sessionId":%q,"cwd":%q,"message":{"role":"user","content":"hello"}}`+"\n", h.Record, dir))
			if o := observe(token, func(o Observation) bool { return o.Size > 0 }); o.Turn.State != "working" || o.Session != h.Record || HCSession(token) != h.Record {
				t.Fatalf("%+v", o)
			}
			if err := HCSend(token, "hook Stop"); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				if b, _ := os.ReadFile(hooked); strings.Contains(string(b), `"Stop"`) && strings.Contains(string(b), `"`+h.Address+`"`) {
					break
				} else if time.Now().After(deadline) {
					t.Fatalf("hook did not run with HC_TERMINAL_ID: %s", b)
				}
			}
			if m, err := HCMessages(dir, agent, token, "", ""); err != nil || len(m.Messages) != 1 || m.Messages[0].Text != "hello" {
				t.Fatal(m, err)
			}
			if err := HCSend(token, "switch"); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(3 * time.Second); ; {
				exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", h.PID))
				if strings.HasSuffix(exe, "sh") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("no shell transition", exe)
				}
				time.Sleep(10 * time.Millisecond)
			}
			reject(token)
			var screen struct{ Text string }
			if err := c.call(&screen, "read", h.Address); err != nil || strings.Contains(screen.Text, "forbidden") {
				t.Fatal(err, screen.Text)
			}
		}
	}
	if err := HCSend(live, "exit"); err != nil {
		t.Fatal(err)
	}
	observe(live, func(o Observation) bool { return o.Ended })
	live = start("codex")
	reject("!" + live)
	t.Setenv("SUPERIU_HC_SESSION", session+"-other")
	reject(live)
	t.Setenv("SUPERIU_HC_SESSION", session)
	var result any
	if err := c.call(&result, "server", "restart"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.generation(); err != nil {
		t.Fatal("restarted core unavailable", err)
	}
	reject(live)
}

func token2address(t *testing.T, token string) string {
	t.Helper()
	_, h, err := hcCheck(token)
	if err != nil {
		t.Fatal(err)
	}
	return h.Address
}

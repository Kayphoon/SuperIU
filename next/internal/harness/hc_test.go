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
	const fake = `#!/usr/bin/python3
import os, sys
print('SIMULATED', os.path.basename(sys.argv[0]), *sys.argv[1:], flush=True)
for line in sys.stdin:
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
		token, err := HCStart(dir, agent)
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
		if _, err := HCMessages(dir, agent, token); !errors.Is(err, errRecord) {
			t.Fatal(err)
		}
		_, h, err := hcCheck(token)
		if err != nil {
			t.Fatal(err)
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
			fixture(t, file, fmt.Sprintf(`{"type":"user","sessionId":%q,"cwd":%q,"message":{"role":"user","content":"hello"}}`, h.Record, dir))
			if m, err := HCMessages(dir, agent, token); err != nil || len(m) != 1 || m[0].Text != "hello" {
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

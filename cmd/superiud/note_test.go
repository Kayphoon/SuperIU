package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func TestParseNote(t *testing.T) {
	n, err := parseNote([]string{"--line", "正在验证", "--step=实现", "--step", "验证", "--done", "0"})
	if err != nil || *n.Line != "正在验证" || !slices.Equal(n.Steps, []string{"实现", "验证"}) || *n.Done != 0 {
		t.Fatal(n, err)
	}
	n, err = parseNote([]string{"--done=2"})
	if err != nil || n.Line != nil || n.Steps != nil || *n.Done != 2 {
		t.Fatal(n, err)
	}
	for _, args := range [][]string{
		{}, {"--line"}, {"--line", "--done", "1"}, {"--line="}, {"--step", "  "}, {"--done="},
		{"--line", "a\nb"}, {"--step", "a\x1b"}, {"--done", "-1"}, {"--done=1.1"}, {"--done=999999999999999999999999"},
		{"--thread", "other"}, {"--line=a", "--line=b"}, {"--done=1", "--done=0"}, {"--step=x", "--done=2"},
		{"--line", strings.Repeat("字", 201)}, {"--step", strings.Repeat("字", 201)},
		strings.Fields(strings.Repeat("--step=x ", rpc.MaxSteps+1)),
	} {
		if _, err := parseNote(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if _, err := parseNote([]string{"--line", strings.Repeat("字", 200)}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HC_TERMINAL_ID", "")
	var out bytes.Buffer
	if err := note("", []string{"--line=x"}, &out); err == nil || out.Len() > 0 {
		t.Fatal("missing terminal accepted")
	}
}

// Exercise the exact shell examples with a real CLI and a private daemon.
// Only the four agent processes and the terminal backend are simulated.
func TestNoteWorkerCommands(t *testing.T) {
	if testing.Short() {
		t.Skip("builds superiud")
	}
	base := t.TempDir()
	exe, dir := filepath.Join(base, "my 'superiud"), filepath.Join(base, "my 'data")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	briefs := make(chan string, 4)
	launch(t, dir, server.Runner{
		Start:    func(s harness.Spec) (string, error) { return s.Agent, nil },
		Terminal: func(h string) string { return "hc-" + h },
		Send:     func(_, text string) error { briefs <- text; return nil },
		Observe: func(handles []string) ([]harness.Observation, error) {
			out := make([]harness.Observation, len(handles))
			for i := range out {
				out[i].Program = "idle"
			}
			return out, nil
		},
		Screen: func(string) (string, error) { return ">", nil },
	})
	project := local(t, dir, rpc.Request{Op: "create", Name: "test", Root: base}).ID
	for _, agent := range []string{"claude", "codex", "pi", "agy"} {
		id := local(t, dir, rpc.Request{Op: "start", Agent: agent, Project: project, ReadOnly: true, Title: agent, Text: "检查"}).ID
		var brief string
		select {
		case brief = <-briefs:
		case <-time.After(5 * time.Second):
			t.Fatalf("no brief for %s", agent)
		}
		// launch uses the current test executable. Substitute only that path
		// with the built binary, leaving the daemon's quoting intact.
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, line := range strings.Split(brief, "\n") {
			if !strings.HasPrefix(line, "SUPERIU_HOME=") || !strings.Contains(line, " note --") {
				continue
			}
			quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
			if !strings.Contains(line, quoted(self)+" note ") {
				t.Fatalf("missing absolute command: %s", line)
			}
			cmd := exec.Command("/bin/sh", "-c", strings.Replace(line, quoted(self), quoted(exe), 1))
			cmd.Env = []string{"PATH=/nonexistent", "HOME=" + base, "HC_TERMINAL_ID=hc-" + agent}
			if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "进度已更新") {
				t.Fatal(agent, err, string(out))
			}
			count++
			v := local(t, dir, rpc.Request{Op: "snapshot"}).Live[id]
			if v.Step != "正在验证" || len(v.Todos) != 2 || v.Todos[0].State != "done" || (v.Todos[1].State == "done") != (count == 2) {
				t.Fatalf("%s after %d: %+v", agent, count, v)
			}
		}
		if count != 2 {
			t.Fatalf("%s got %d note commands", agent, count)
		}
	}
}

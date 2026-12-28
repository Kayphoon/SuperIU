package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

type fake struct {
	running          bool
	launches, writes int
	agent            info
	group            int
	program          string
	last             []string
}

func setup(t *testing.T) *fake {
	t.Helper()
	f := &fake{group: 42}
	old := native
	native = client{run: f.run, launch: func() error { f.launches++; f.running = true; return nil }}
	t.Cleanup(func() { native = old })
	return f
}
func (f *fake) run(a ...string) ([]byte, error) {
	f.last = a
	switch a[0] + " " + a[1] {
	case "status server":
		if f.running {
			return []byte(`{"status":"running","running":true}`), nil
		}
		return []byte(`{"status":"not_running","running":false}`), nil
	case "workspace create":
		if a[2] != "--no-focus" || a[5] != "--label" {
			return nil, fmt.Errorf("unexpected create %v", a)
		}
		f.agent = info{location: location{"w1:p1", "term1", "w1", "w1:t1"}, Name: a[6]}
		return []byte(fmt.Sprintf(`{"result":{"workspace":{"workspace_id":"w1","label":%q},"tab":{"tab_id":"w1:t1"},"root_pane":{"pane_id":"w1:p1","terminal_id":"term1","workspace_id":"w1","tab_id":"w1:t1"}}}`, a[6])), nil
	case "agent start":
		if !slices.Equal(a, []string{"agent", "start", f.agent.Name, "--kind", a[4], "--pane", "w1:p1"}) {
			return nil, fmt.Errorf("unexpected launch %v", a)
		}
		f.program = a[4]
		f.agent.Agent = f.program
		fallthrough
	case "agent get":
		return json.Marshal(map[string]any{"result": map[string]any{"agent": f.agent}})
	case "pane process-info":
		return []byte(fmt.Sprintf(`{"result":{"process_info":{"pane_id":"w1:p1","shell_pid":12,"foreground_process_group_id":%d,"foreground_processes":[{"pid":%d,"name":%q}]}}}`, f.group, f.group, f.program)), nil
	case "agent read":
		return []byte("terminal"), nil
	case "agent prompt", "agent send-keys":
		f.writes++
		return []byte(`{"result":{"type":"ok"}}`), nil
	default:
		panic(fmt.Sprint(a))
	}
}
func TestControl(t *testing.T) {
	f := setup(t)
	if !slices.Equal(commandArgs("server"), []string{"--session", "superiu-projects", "server"}) {
		t.Fatal("shared session")
	}
	root := t.TempDir()
	if _, err := Start(root, "bash"); err == nil || f.launches != 0 {
		t.Fatal("invalid agent launched")
	}
	for _, agent := range []string{"claude", "agy", "codex", "pi"} {
		before := f.writes
		pane, err := Start(root, agent)
		if err != nil {
			t.Fatal(err)
		}
		if f.launches != 1 || f.writes != before || f.program != agent {
			t.Fatal("unexpected startup")
		}
		if s, err := Screen(pane); err != nil || s != "terminal" {
			t.Fatal(s, err)
		}
		if err := Send(pane, "--wait\n'$x'"); err != nil || !slices.Equal(f.last, []string{"agent", "prompt", f.agent.Name, "--wait\n'$x'"}) {
			t.Fatal(f.last, err)
		}
		for key, want := range map[string]string{"escape": "esc", "up": "up", "down": "down", "enter": "enter", "ctrl+c": "ctrl+c"} {
			if err := Key(pane, key); err != nil || !slices.Equal(f.last, []string{"agent", "send-keys", f.agent.Name, want}) {
				t.Fatal(f.last, err)
			}
		}
	}
}
func TestNoInput(t *testing.T) {
	f := setup(t)
	token, err := Start(t.TempDir(), "claude")
	if err != nil {
		t.Fatal(err)
	}
	if Key(token, "ctrl+d") == nil || Send(token, "\x1b") == nil || Send("w1:p1", "x") == nil {
		t.Fatal("accepted invalid input")
	}
	saved := *f
	for _, change := range []func(){func() { f.group = 12 }, func() { f.program = "zsh" }, func() { f.group++ }, func() { f.agent.Agent = "pi" }, func() { f.agent.Name = "" }, func() { f.agent.Terminal = "reused" }, func() { f.agent.Workspace = "w2" }, func() { f.agent.Pending = true }} {
		*f = saved
		change()
		if Send(token, "x") == nil || Key(token, "enter") == nil || f.writes != 0 {
			t.Fatal("unsafe send", f)
		}
	}
}

func TestBlockedAndSessionChange(t *testing.T) {
	f := setup(t)
	native.run = func(a ...string) ([]byte, error) {
		out, err := f.run(a...)
		if a[0] == "agent" && a[1] == "start" {
			f.agent.Status = "blocked"
			f.agent.Session = &reference{"herdr:pi", "pi", "id", "session1"}
			return nil, fmt.Errorf("agent_not_ready")
		}
		return out, err
	}
	token, err := Start(t.TempDir(), "pi")
	if err != nil || f.writes != 0 {
		t.Fatal("unexpected trust dialog input", err)
	}
	if err := Key(token, "escape"); err != nil {
		t.Fatal(err)
	}
	f.agent.Session.Value = "session2"
	if Send(token, "hello") == nil || Key(token, "enter") == nil || f.writes != 1 {
		t.Fatal("sent after session switch")
	}
}

func TestInvalidServerStatus(t *testing.T) {
	f := setup(t)
	native.run = func(...string) ([]byte, error) { return []byte(`{"status":"unknown"}`), nil }
	if _, err := Start(t.TempDir(), "agy"); err == nil || f.launches != 0 {
		t.Fatal("started a server on ambiguous status")
	}
}

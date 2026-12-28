package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

// The simulated main chat really runs superiud lead in its terminal, and the
// simulated thread really keeps a Codex record open.
const simulated = `#!/usr/bin/python3
import json, os, subprocess, sys, time
from pathlib import Path
home = Path(__file__).parents[2]
sys.stderr = open(home / 'cli.log', 'a', buffering=1)
print(sys.argv[0], 'TEST_SUPERIUD' in os.environ, os.getenv('SUPERIU_HOME'), os.getenv('HC_TERMINAL_ID'), file=sys.stderr)
name = os.path.basename(sys.argv[0])
def state(word):
    print('\033]7501;state=' + word + '\033\\', end='', flush=True)
print('READY ' + name, flush=True)
state('idle')
kept = None
for line in sys.stdin:
    line = line.rstrip()
    if line.startswith('dispatch'):
        state('working')
        r = subprocess.run([home / 'superiud', 'lead', 'start', '--agent', 'codex', '做一件事', '--file', '-'], input=b'begin', capture_output=True, env=dict(os.environ, SUPERIU_HOME=str(home / 'home')))
        print('LEAD', r.returncode, (r.stdout + r.stderr).decode(), flush=True)
        state('idle')
    if line == 'begin':
        state('working')
        me = '018cc251-f400-7000-8000-000000000001'
        path = os.path.join(os.environ['HOME'], '.codex/sessions/2026/12/28/rollout-x-' + me + '.jsonl')
        os.makedirs(os.path.dirname(path), exist_ok=True)
        kept = open(path, 'w')
        now = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
        for row in [{'type': 'session_meta', 'payload': {'id': me, 'cwd': os.getcwd()}},
                    {'type': 'event_msg', 'timestamp': now, 'payload': {'type': 'task_started'}},
                    {'type': 'response_item', 'timestamp': now, 'payload': {'type': 'message', 'role': 'assistant', 'content': [{'type': 'output_text', 'text': 'finished in ' + os.getcwd()}]}}]:
            kept.write(json.dumps(row) + '\n')
        kept.flush()
        time.sleep(2)
        kept.write(json.dumps({'type': 'event_msg', 'timestamp': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), 'payload': {'type': 'task_complete'}}) + '\n')
        kept.flush()
        state('done')
`

func TestHCLead(t *testing.T) {
	if os.Getenv("SUPERIU_HC_INTEGRATION") != "1" {
		t.Skip("set SUPERIU_HC_INTEGRATION=1 on a machine for tests")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("", "siu")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	if tmp, err = filepath.EvalSymlinks(tmp); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, ".local/bin")
	os.MkdirAll(bin, 0700)
	if err := os.Symlink(filepath.Join(home, ".local/bin/hc"), filepath.Join(bin, "hc")); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(tmp, "superiud")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	root, dir := filepath.Join(tmp, "work"), filepath.Join(tmp, "home")
	os.MkdirAll(root, 0700)
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	for _, agent := range []string{"claude", "codex", "agy"} {
		if err := os.WriteFile(filepath.Join(bin, agent), []byte(simulated), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "XDG_DATA_HOME"} {
		t.Setenv(k, tmp)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("SUPERIU_HC_SESSION", "superiu-lead-test")
	t.Setenv("TEST_SUPERIUD", exe)
	t.Setenv("SUPERIU_HOME", dir)
	defer func() {
		if data, err := os.ReadFile(filepath.Join(tmp, "cli.log")); err == nil {
			t.Logf("simulated CLIs (path, TEST_SUPERIUD present, SUPERIU_HOME, terminal):\n%s", data)
		}
		stop := exec.Command(filepath.Join(bin, "hc"), "--json", "server", "stop")
		stop.Env = append(os.Environ(), "HC_SESSION="+os.Getenv("SUPERIU_HC_SESSION"))
		if out, err := stop.CombinedOutput(); err != nil {
			t.Error(err, string(out))
		}
	}()

	runner := server.Runner{
		Start: harness.HCStart, Send: harness.HCSend, Write: harness.HCWrite, Key: harness.HCKey,
		Screen: harness.HCScreen, Messages: harness.HCMessages, Interrupt: harness.HCInterrupt, End: harness.HCEnd,
		Observe: harness.HCObserve, Session: harness.HCSession, Terminal: harness.HCTerminal,
	}
	var stop context.CancelFunc
	var done chan error
	up := func() {
		var ctx context.Context
		ctx, stop = context.WithCancel(context.Background())
		done = make(chan error, 1)
		go func() { done <- serve(ctx, dir, runner) }()
	}
	up()
	defer func() { stop(); <-done }()
	call := func(q rpc.Request) rpc.Response {
		t.Helper()
		var out rpc.Response
		for try := 0; ; try++ {
			if err := post(dir, q, &out, 30*time.Second); err == nil {
				break
			} else if try > 50 {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
		return out
	}
	wait := func(what string, ok func(projects.Project, map[string]rpc.Live) bool) projects.Project {
		t.Helper()
		var out rpc.Response
		for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
			out = call(rpc.Request{Op: "snapshot"})
			if ok(out.State.Projects[0], out.Live) {
				return out.State.Projects[0]
			}
		}
		p := out.State.Projects[0]
		screen := call(rpc.Request{Op: "screen", Project: p.ID, Thread: p.PrimaryID})
		t.Fatalf("no %s\n%+v\n%+v\n%s", what, p, out.Live, screen.Text)
		return p
	}
	project := call(rpc.Request{Op: "create", Name: "p", Root: root}).ID
	if out := call(rpc.Request{Op: "start", Project: project, Agent: "claude", Text: "dispatch"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	p := wait("thread from superiud lead", func(p projects.Project, _ map[string]rpc.Live) bool { return len(p.Features) == 1 })
	worker := p.Features[0].Threads[0]
	if worker.Branch != "superiu/1-做一件事" || worker.Parent != p.PrimaryID {
		t.Fatalf("%+v", worker)
	}
	p = wait("report", func(p projects.Project, live map[string]rpc.Live) bool {
		return len(p.Reports) == 1 && p.Reports[0].Sent && len(live[p.PrimaryID].Queue) == 0
	})
	if p.Features[0].Status != "review" {
		t.Fatal(p.Features[0].Status)
	}
	screen := call(rpc.Request{Op: "screen", Project: project, Thread: p.PrimaryID}).Text
	if !strings.Contains(screen, "SuperIU 回报 "+p.Reports[0].ID) || !strings.Contains(strings.ReplaceAll(screen, "\n", ""), "finished in "+worker.Dir) {
		t.Fatal(screen)
	}
	// A restart of superiud keeps the threads and repeats nothing.
	before := strings.Count(screen, "SuperIU 回报")
	stop()
	<-done
	up()
	time.Sleep(12 * time.Second)
	screen = call(rpc.Request{Op: "screen", Project: project, Thread: p.PrimaryID}).Text
	p = call(rpc.Request{Op: "snapshot"}).State.Projects[0]
	if strings.Count(screen, "SuperIU 回报") != before || len(p.Reports) != 1 {
		t.Fatal("reported again after a restart", screen)
	}
	// Another agent takes over, and the old session may no longer command.
	if out := call(rpc.Request{Op: "switchLead", Project: project, Agent: "agy"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	old := p.PrimaryID
	p = wait("switch", func(p projects.Project, _ map[string]rpc.Live) bool { return p.PrimaryID != old && p.NextID == "" })
	call(rpc.Request{Op: "send", Project: project, Thread: old, Text: "dispatch again"})
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if screen = call(rpc.Request{Op: "screen", Project: project, Thread: old}).Text; strings.Contains(screen, "不是项目现在的主对话") {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the old main chat was not refused", screen)
		}
	}

}

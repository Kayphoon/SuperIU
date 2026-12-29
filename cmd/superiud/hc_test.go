package main

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// The simulated main chat really runs superiud lead in its terminal, and the
// simulated thread really keeps a Codex record open.
const simulated = `#!/usr/bin/python3
import json, os, subprocess, sys, time, tty
from datetime import datetime, timezone
from pathlib import Path
home = Path(__file__).parents[2]
sys.stderr = open(home / 'cli.log', 'a', buffering=1)
name = os.path.basename(sys.argv[0])
def state(word):
    print('\033]7501;state=' + word + '\033\\', end='', flush=True)
if 'fail-start' in sys.argv:
    state('blocked')
    time.sleep(2)
    sys.exit(1)
print('READY ' + name, *sys.argv[1:], flush=True)
state('idle')
kept = None
received = open(home / (name + '.input'), 'a', buffering=1)
for line in sys.stdin:
    received.write(line)
    line = line.rstrip()
    if line == 'check':
        r = subprocess.run([home / '.local/bin/superiud', 'lead', 'status'], capture_output=True)
        print('STATUS', r.returncode, (r.stdout + r.stderr).decode(), flush=True)
    if line == 'relay':
        state('working')
        r = subprocess.run([home / '.local/bin/superiud', 'lead', 'tell', 'p', '--agent', 'codex', '--file', '-'], input=b'begin\n', capture_output=True)
        if r.returncode:
            print('tell failed:', r.stderr.decode(), file=sys.stderr)
        state('idle')
    if line.startswith('dispatch'):
        state('working')
        r = subprocess.run([home / '.local/bin/superiud', 'lead', 'start', '--agent', 'codex', '做一件事', '--file', '-'], input=(home / 'task').read_bytes(), capture_output=True)
        print('LEAD', r.returncode, (r.stdout + r.stderr).decode(), flush=True)
        state('idle')
    if line == 'late':
        while not (home / 'finish').exists():
            time.sleep(0.05)
    if line in ('begin', 'late', 'interrupt'):
        waiting = line == 'interrupt'
        if waiting:
            tty.setraw(0)
        state('working')
        me = '018cc251-f400-7000-8000-000000000002' if waiting else '018cc251-f400-7000-8000-000000000001'
        reply = 'unfinished draft' if waiting else 'finished in ' + os.getcwd()
        path = home / ('.codex/sessions/2024/01/01/rollout-x-' + me + '.jsonl')
        os.makedirs(os.path.dirname(path), exist_ok=True)
        kept = open(path, 'w')
        now = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
        for row in [{'type': 'session_meta', 'payload': {'id': me, 'cwd': os.getcwd()}},
                    {'type': 'event_msg', 'timestamp': now, 'payload': {'type': 'task_started'}},
                    {'type': 'response_item', 'timestamp': now, 'payload': {'type': 'message', 'role': 'assistant', 'content': [{'type': 'output_text', 'text': reply}]}}]:
            kept.write(json.dumps(row) + '\n')
        kept.flush()
        if waiting:
            while True:
                key = os.read(0, 1)
                if not key:
                    sys.exit(1)
                if key in (b'\x1b', b'\x03'):
                    break
        else:
            time.sleep(2)
        end = 'turn_aborted' if waiting else 'task_complete'
        kept.write(json.dumps({'type': 'event_msg', 'timestamp': datetime.now(timezone.utc).isoformat(), 'payload': {'type': end}}) + '\n')
        kept.flush()
        state('idle' if waiting else 'done')
`

type hcTest struct {
	t                   *testing.T
	tmp, bin, root, dir string
	daemon              *exec.Cmd
}

func newHCTest(t *testing.T) *hcTest {
	t.Helper()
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
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".local/bin/hc"), filepath.Join(bin, "hc")); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "superiud")
	if out, err := exec.Command("go", "build", "-race", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	root, dir := filepath.Join(tmp, "work"), filepath.Join(tmp, ".local/share/superiu-next")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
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
	t.Setenv("SUPERIU_HC_SESSION", "superiu-test-"+strings.ToLower(rand.Text()[:10]))
	t.Setenv("SUPERIU_HOME", dir)
	key := filepath.Join(tmp, "hc.key")
	secret := make([]byte, 32)
	rand.Read(secret)
	if err := os.WriteFile(key, secret, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPERIU_KEY_FILE", key)
	h := &hcTest{t: t, tmp: tmp, bin: bin, root: root, dir: dir}
	t.Cleanup(func() {
		h.down()
		if data, err := os.ReadFile(filepath.Join(tmp, "cli.log")); err == nil && len(data) > 0 {
			t.Logf("simulated CLI errors:\n%s", data)
		}
		h.core("stop")
	})
	h.up()
	return h
}

func (h *hcTest) core(action string) {
	h.t.Helper()
	cmd := exec.Command(filepath.Join(h.bin, "hc"), "--json", "server", action)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "HC_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "HC_SESSION="+os.Getenv("SUPERIU_HC_SESSION"))
	if out, err := cmd.CombinedOutput(); err != nil {
		h.t.Fatalf("hc server %s: %v %s", action, err, out)
	}
}

func (h *hcTest) up() {
	cmd := exec.Command(filepath.Join(h.bin, "superiud"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.daemon = cmd
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if conn, err := dial(h.dir); err == nil {
			conn.Close()
			return
		} else if time.Now().After(deadline) {
			h.t.Fatal(err)
		}
	}
}

func (h *hcTest) down() {
	if h.daemon == nil {
		return
	}
	if err := h.daemon.Process.Signal(syscall.SIGTERM); err != nil {
		h.t.Error(err)
	}
	if err := h.daemon.Wait(); err != nil {
		h.t.Error(err)
	}
	h.daemon = nil
}

func (h *hcTest) crash() {
	h.t.Helper()
	if err := h.daemon.Process.Kill(); err != nil {
		h.t.Fatal(err)
	}
	err := h.daemon.Wait()
	status := h.daemon.ProcessState.Sys().(syscall.WaitStatus)
	h.daemon = nil
	if status.Signal() != syscall.SIGKILL {
		h.t.Fatal("expected SIGKILL", err)
	}
}

func (h *hcTest) call(q rpc.Request) rpc.Response {
	h.t.Helper()
	var out rpc.Response
	if err := post(h.dir, q, &out, 30*time.Second); err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *hcTest) wait(what string, ok func(projects.Project, map[string]rpc.Live) bool) projects.Project {
	t, call := h.t, h.call
	t.Helper()
	var out rpc.Response
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		out = call(rpc.Request{Op: "snapshot"})
		p := activeProject(t, out.State)
		if ok(p, out.Live) {
			return p
		}
	}
	p := activeProject(t, out.State)
	screen := call(rpc.Request{Op: "screen", Project: p.ID, Thread: p.PrimaryID})
	t.Fatalf("no %s\n%+v\n%+v\n%s", what, p, out.Live, screen.Text)
	return p
}

func TestHCAssistant(t *testing.T) {
	h := newHCTest(t)
	created := h.call(rpc.Request{Op: "create", Name: "p", Root: h.root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	home, ok := created.State.Home()
	if !ok {
		t.Fatal("assistant missing")
	}
	start := h.call(rpc.Request{Op: "start", Project: home.ID, Agent: "claude", Text: "relay"})
	if start.Error != "" {
		t.Fatal(start.Error)
	}
	reply := "finished in " + h.root
	p := h.wait("project reply in assistant terminal", func(p projects.Project, live map[string]rpc.Live) bool {
		b, _ := os.ReadFile(filepath.Join(h.tmp, "claude.input"))
		return len(p.Asks) == 1 && p.Asks[0].Done && strings.Contains(string(b), reply) && len(live[start.ID].Queue) == 0
	})
	if p.ID != created.ID || p.Asks[0].Text != "begin" || len(p.ProjectThreads) != 1 || !p.ProjectThreads[0].Led || p.PrimaryID != p.ProjectThreads[0].ID {
		t.Fatal(p)
	}
	projectInput, err := os.ReadFile(filepath.Join(h.tmp, "codex.input"))
	if err != nil || !strings.HasPrefix(string(projectInput), "[SuperIU 转交 "+p.Asks[0].ID+"]\n") ||
		!strings.Contains(string(projectInput), "\n\nbegin\n\n[SuperIU 说明 ") || strings.Count(string(projectInput), "[SuperIU 转交 "+p.Asks[0].ID+"]") != 1 {
		t.Fatal(err, string(projectInput))
	}
	home, ok = h.call(rpc.Request{Op: "snapshot"}).State.Home()
	if !ok || len(home.Reports) != 1 || !home.Reports[0].Sent || len(home.Reports[0].Items) != 1 {
		t.Fatal(home)
	}
	result := home.Reports[0].Items[0]
	if result.Project != p.ID || result.Title != p.Name || result.Thread != p.PrimaryID || result.N != 0 || result.State != "done" {
		t.Fatal(result)
	}
	input, err := os.ReadFile(filepath.Join(h.tmp, "claude.input"))
	if err != nil || !strings.HasPrefix(string(input), "relay\n\n[SuperIU 说明 ") || !strings.Contains(string(input), "lead tell") ||
		strings.Count(string(input), "[SuperIU 回报 "+home.Reports[0].ID+"]") != 1 || !strings.Contains(string(input), "项目「p」做完了") || strings.Count(string(input), reply) != 1 {
		t.Fatal(err, string(input))
	}
}

func TestHCLead(t *testing.T) {
	h := newHCTest(t)
	call, wait := h.call, h.wait
	task := "begin\n" + strings.Repeat("  保留 '单引号'、\"双引号\"、`代码` 和 $(字面量)  \n\n", 100) + "最后一行  "
	if err := os.WriteFile(filepath.Join(h.tmp, "task"), []byte(task), 0600); err != nil {
		t.Fatal(err)
	}
	project := call(rpc.Request{Op: "create", Name: "p", Root: h.root}).ID
	if out := call(rpc.Request{Op: "start", Project: project, Agent: "claude", Text: "dispatch"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	p := wait("thread from superiud lead", func(p projects.Project, _ map[string]rpc.Live) bool {
		return len(p.Features) == 1 && p.Features[0].Threads[0].Branch != ""
	})
	worker := p.Features[0].Threads[0]
	if worker.Branch != "superiu/1-做一件事" || worker.Parent != p.PrimaryID {
		t.Fatalf("%+v", worker)
	}
	p = wait("report", func(p projects.Project, live map[string]rpc.Live) bool {
		return len(p.Reports) == 1 && p.Reports[0].Sent && len(live[p.PrimaryID].Queue) == 0
	})
	received, err := os.ReadFile(filepath.Join(h.tmp, "codex.input"))
	if err != nil || worker.Task != task || !strings.HasPrefix(string(received), task+"\n\n[SuperIU 说明 ") {
		t.Fatalf("task changed: %v %q", err, received)
	}
	if p.Features[0].Status != "review" {
		t.Fatal(p.Features[0].Status)
	}
	screen := call(rpc.Request{Op: "screen", Project: project, Thread: p.PrimaryID}).Text
	if !strings.Contains(screen, "SuperIU 回报 "+p.Reports[0].ID) || !strings.Contains(strings.ReplaceAll(screen, "\n", ""), "finished in "+worker.Dir) {
		t.Fatal(screen)
	}
	// A restart of superiud keeps the threads and repeats nothing.
	before := strings.Count(screen, "SuperIU 回报")
	h.down()
	h.up()
	time.Sleep(12 * time.Second)
	screen = call(rpc.Request{Op: "screen", Project: project, Thread: p.PrimaryID}).Text
	p = activeProject(t, call(rpc.Request{Op: "snapshot"}).State)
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

func TestHCRevive(t *testing.T) {
	h := newHCTest(t)
	p := activeProject(t, h.call(rpc.Request{Op: "create", Name: "p", Root: h.root}).State)
	call := func(q rpc.Request) rpc.Response {
		t.Helper()
		q.Project = p.ID
		out := h.call(q)
		if out.Error != "" {
			t.Fatal(q.Op, out.Error)
		}
		return out
	}
	call(rpc.Request{Op: "update", Name: "p", Rev: p.Rev, Instructions: "不删旧入口", Memory: "每分钟五次", Dispatch: "先查日志"})
	old := call(rpc.Request{Op: "start", Agent: "codex", Model: "gpt-6.3-astra", Effort: "high", Text: "begin"}).ID
	h.wait("a saved session", func(_ projects.Project, live map[string]rpc.Live) bool {
		return live[old].State == "done" && live[old].Size > 0
	})
	call(rpc.Request{Op: "switchLead", Agent: "agy", Model: "fail-start"})
	h.wait("failed switch", func(p projects.Project, _ map[string]rpc.Live) bool {
		return p.Trouble != "" && p.PrimaryID == old && p.NextID == ""
	})
	call(rpc.Request{Op: "send", Thread: old, Text: "check"})
	h.wait("old lead still commands", func(_ projects.Project, _ map[string]rpc.Live) bool {
		return strings.Contains(call(rpc.Request{Op: "screen", Thread: old}).Text, "STATUS 0 还没有任务")
	})
	next := call(rpc.Request{Op: "switchLead", Agent: "claude"}).ID
	h.wait("new lead", func(p projects.Project, _ map[string]rpc.Live) bool { return p.PrimaryID == next })
	call(rpc.Request{Op: "send", Thread: next, Text: "接手"})
	h.wait("first hand-over", func(_ projects.Project, _ map[string]rpc.Live) bool {
		b, _ := os.ReadFile(filepath.Join(h.tmp, "claude.input"))
		return strings.Contains(string(b), "finished in "+h.root)
	})

	h.core("restart")
	h.wait("old terminals ended", func(_ projects.Project, live map[string]rpc.Live) bool {
		return live[old].State == "ended" && live[next].State == "ended"
	})
	if out := call(rpc.Request{Op: "messages", Thread: old}); len(out.Messages) == 0 {
		t.Fatal("lost the saved session")
	}
	call(rpc.Request{Op: "revive", Thread: old})
	call(rpc.Request{Op: "revive", Thread: next})
	h.wait("revived terminals", func(_ projects.Project, live map[string]rpc.Live) bool {
		return live[old].State == "idle" && live[next].State == "idle"
	})
	screen := call(rpc.Request{Op: "screen", Thread: old}).Text
	// Check the guard hook, model/effort and resume arguments independently of
	// the production option builder (MCP config also appears on the line).
	guard := `hooks.PreToolUse=[{matcher="^Bash$",hooks=[{type="command",command="SUPERIU_HOME='` + h.dir +
		`' '` + filepath.Join(h.bin, "superiud") + `' guard codex",timeout=5}]}]`
	if !strings.Contains(screen, "READY codex ") || !strings.Contains(screen, " -c "+guard+" ") ||
		!strings.Contains(screen, " -m gpt-6.3-astra -c model_reasoning_effort=high ") ||
		!strings.Contains(screen, " resume 018cc251-f400-7000-8000-000000000001") {
		t.Fatalf("revived Codex screen = %q, want guard %q", screen, guard)
	}
	screen = call(rpc.Request{Op: "screen", Thread: next}).Text
	if !strings.Contains(screen, "READY claude --session-id ") || strings.Contains(screen, "--resume") {
		t.Fatal(screen)
	}
	call(rpc.Request{Op: "send", Thread: old, Text: "继续查"})
	call(rpc.Request{Op: "send", Thread: next, Text: "新对话"})
	h.wait("new input", func(_ projects.Project, _ map[string]rpc.Live) bool {
		a, _ := os.ReadFile(filepath.Join(h.tmp, "codex.input"))
		b, _ := os.ReadFile(filepath.Join(h.tmp, "claude.input"))
		return strings.Contains(string(a), "继续查") && strings.Count(string(b), "finished in "+h.root) >= 2
	})
	saved, err := os.ReadFile(filepath.Join(h.tmp, "codex.input"))
	if err != nil || strings.Count(string(saved), "begin\n") != 1 || strings.Count(string(saved), "[SuperIU 说明 ") != 1 || !strings.HasSuffix(string(saved), "check\n继续查\n") {
		t.Fatal(err, string(saved))
	}
	fresh, err := os.ReadFile(filepath.Join(h.tmp, "claude.input"))
	_, hand, ok := strings.Cut(string(fresh), "新对话\n\n")
	if err != nil || !ok || strings.Count(string(fresh), "接手\n\n[SuperIU 说明 ") != 1 {
		t.Fatal(err, string(fresh))
	}
	for _, want := range []string{"[SuperIU 说明 ", "lead start", "先查日志", "不删旧入口", "每分钟五次", "你接手之前最近的对话", "finished in " + h.root} {
		if !strings.Contains(hand, want) {
			t.Fatalf("missing %q in %q", want, hand)
		}
	}
}

func TestHCHoldSwitch(t *testing.T) {
	h := newHCTest(t)
	if err := os.WriteFile(filepath.Join(h.tmp, "task"), []byte("不该启动"), 0600); err != nil {
		t.Fatal(err)
	}
	project := h.call(rpc.Request{Op: "create", Name: "p", Root: h.root}).ID
	call := func(q rpc.Request) rpc.Response {
		t.Helper()
		q.Project = project
		out := h.call(q)
		if out.Error != "" {
			t.Fatal(q.Op, out.Error)
		}
		return out
	}
	old := call(rpc.Request{Op: "start", Agent: "claude"}).ID
	worker := call(rpc.Request{Op: "start", Agent: "codex", Title: "查日志", Text: "late", ReadOnly: true}).ID
	h.wait("thread input", func(_ projects.Project, live map[string]rpc.Live) bool {
		data, _ := os.ReadFile(filepath.Join(h.tmp, "codex.input"))
		return strings.HasPrefix(string(data), "late\n") && len(live[worker].Queue) == 0 && live[old].State == "idle"
	})
	stopped := call(rpc.Request{Op: "start", Agent: "codex", Title: "中途停止", Text: "interrupt", ReadOnly: true}).ID
	h.wait("partial response", func(p projects.Project, live map[string]rpc.Live) bool {
		v := live[stopped]
		return v.State == "working" && v.Reply == "unfinished draft" && len(v.Queue) == 0 && p.Owner(stopped).Status == "doing"
	})
	call(rpc.Request{Op: "hold"})
	h.wait("terminal interruption", func(_ projects.Project, live map[string]rpc.Live) bool {
		b, _ := os.ReadFile(filepath.Join(h.tmp, ".codex/sessions/2024/01/01/rollout-x-018cc251-f400-7000-8000-000000000002.jsonl"))
		return strings.Contains(string(b), "turn_aborted") && live[stopped].State == "idle"
	})
	if err := os.WriteFile(filepath.Join(h.tmp, "finish"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	call(rpc.Request{Op: "send", Thread: old, Text: "dispatch"})
	h.wait("dispatch refused", func(_ projects.Project, _ map[string]rpc.Live) bool {
		return strings.Contains(strings.ReplaceAll(call(rpc.Request{Op: "screen", Thread: old}).Text, "\n", ""), "继续之前不能派工")
	})
	p := h.wait("late result held past merge window", func(p projects.Project, _ map[string]rpc.Live) bool {
		return len(p.Reports) > 0 && time.Since(time.UnixMilli(p.Reports[0].At)) > 9*time.Second
	})
	checkResults := func(p projects.Project) {
		t.Helper()
		if len(p.Features) != 2 || p.Owner(stopped).Status != "doing" || p.Owner(worker).Status != "review" ||
			len(p.Reports) != 1 || len(p.Reports[0].Items) != 1 || p.Reports[0].Items[0].Thread != worker {
			t.Fatal(p)
		}
	}
	checkResults(p)
	if p.Reports[0].Sent || p.Held != "user" {
		t.Fatal(p)
	}
	h.crash()
	h.up()
	h.wait("held report after restart", func(current projects.Project, live map[string]rpc.Live) bool {
		return current.Held == "user" && len(current.Reports) == 1 && current.Reports[0].ID == p.Reports[0].ID && !current.Reports[0].Sent && live[old].State == "idle"
	})
	next := call(rpc.Request{Op: "switchLead", Agent: "agy"}).ID
	h.wait("replacement while paused", func(p projects.Project, _ map[string]rpc.Live) bool { return p.PrimaryID == next })
	call(rpc.Request{Op: "resume"})
	delivered := h.wait("report delivered to new main chat", func(p projects.Project, live map[string]rpc.Live) bool {
		return p.Reports[0].Sent && len(live[next].Queue) == 0 && live[stopped].State == "idle"
	})
	checkResults(delivered)
	report := "[SuperIU 回报 " + p.Reports[0].ID
	for _, agent := range []string{"claude", "agy"} {
		b, err := os.ReadFile(filepath.Join(h.tmp, agent+".input"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(b)
		if strings.Contains(got, "unfinished draft") {
			t.Fatal("interrupted answer was sent", got)
		}
		if agent == "claude" && strings.Contains(got, report) || agent == "agy" && (strings.Count(got, report) != 1 || !strings.Contains(got, "finished in "+h.root) || !strings.Contains(got, "lead start")) {
			t.Fatal(agent, got)
		}
	}
}

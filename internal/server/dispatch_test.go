package server

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

var (
	idle    = harness.Observation{Program: "idle", ProgramAt: 1}
	working = harness.Observation{Turn: harness.Turn{State: "working", At: 5}}
)

func finished(reply string) harness.Observation {
	return harness.Observation{Turn: harness.Turn{State: "done", At: time.Now().UnixMilli(), Reply: reply}}
}

// desk is a project with a main chat that is ready to dispatch.
type desk struct {
	*testing.T
	s       *Server
	f       *fakeRun
	project string
	root    string
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	merge, settle := mergeMS, settleMS
	mergeMS, settleMS = 100000, 20
	t.Cleanup(func() { mergeMS, settleMS = merge, settle })
	s, f, _ := liveServer(t)
	s.Dir = t.TempDir()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	id, err := s.store.Create("商店", root)
	if err != nil {
		t.Fatal(err)
	}
	d := &desk{t, s, f, id, root}
	d.call(rpc.Request{Op: "update", Name: "商店", Instructions: "用 pnpm", Memory: "- 接口超时 5 秒"})
	d.call(rpc.Request{Op: "start", Agent: "claude", Text: "加上登录限流"})
	d.show("pane-claude", idle)
	return d
}

func (d *desk) call(q rpc.Request) rpc.Response {
	d.Helper()
	out := d.try(q)
	if out.Error != "" {
		d.Fatalf("%s: %s", q.Op, out.Error)
	}
	return out
}

func (d *desk) try(q rpc.Request) rpc.Response {
	q.Project = d.project
	if q.Op == "update" {
		q.Rev = d.state().Rev
	}
	return d.s.once(q)
}

func (d *desk) lead(terminal string, q rpc.Request) rpc.Response {
	q.Op, q.Terminal = "lead", "t-"+terminal
	return d.s.once(q)
}

func (d *desk) state() projects.Project { return d.s.project(d.project) }

func (d *desk) show(handle string, o harness.Observation) {
	d.f.set(handle, o, ">")
	d.s.settle()
	if o.Turn.State == "done" {
		time.Sleep(time.Duration(2*settleMS) * time.Millisecond)
		d.s.settle()
	}
}

// later pretends that the waiting report is old enough.
func (d *desk) later() {
	d.s.store.Change(d.project, func(p *projects.Project) error {
		p.Reports[len(p.Reports)-1].At -= mergeMS
		return nil
	})
	d.s.settle()
	d.s.settle()
}

func (d *desk) last() string {
	d.f.Lock()
	defer d.f.Unlock()
	return d.f.whole[len(d.f.whole)-1]
}

func TestDispatch(t *testing.T) {
	d := newDesk(t)
	first := d.last()
	for _, want := range []string{"加上登录限流\n\n" + briefHead, "superiud lead start", "gpt-6.3-astra", "用 pnpm", "- 接口超时 5 秒"} {
		if !strings.Contains(first, want) {
			t.Fatalf("main chat not told %q in\n%s", want, first)
		}
	}
	if spec := d.f.specs[0]; !spec.Lead || spec.Root != d.root {
		t.Fatal(spec)
	}

	// One goal becomes two threads on their own branches.
	start := rpc.Request{Event: "start", Agent: "codex", Model: "gpt-6.3-astra", Effort: "high", Title: "登录限流", Text: "每分钟 5 次", RequestID: "one"}
	for range 2 {
		if out := d.lead("pane-claude", start); !strings.HasPrefix(out.Text, "#1 已开工：登录限流") || !strings.Contains(out.Text, "superiu/1-登录限流") {
			t.Fatal(out)
		}
	}
	// An open form of another task still saves.
	other := d.call(rpc.Request{Op: "addFeature", Title: "手写的", Notes: "x"}).ID
	if out := d.lead("pane-claude", rpc.Request{Event: "start", Agent: "agy", ReadOnly: true, Title: "查日志", Text: "找到写日志的地方"}); !strings.Contains(out.Text, "#2") || !strings.Contains(out.Text, "只读") {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "updateFeature", Feature: other, Title: "手写的", Notes: "改过"})
	p := d.state()
	if len(p.Features) != 3 || len(d.f.specs) != 3 {
		t.Fatal(p.Features, d.f.specs)
	}
	one, two := p.Features[0].Threads[0], p.Features[2].Threads[0]
	if one.Branch != "superiu/1-登录限流" || !strings.HasPrefix(one.Dir, filepath.Join(d.s.Dir, "worktrees")) || d.f.specs[1].Root != one.Dir || d.f.specs[1].Model != "gpt-6.3-astra" || two.Dir != "" || d.f.specs[2].Root != d.root {
		t.Fatal(one, two, d.f.specs)
	}
	d.show("pane-codex", idle)
	d.show("pane-agy", idle)
	if !strings.Contains(d.f.history(), "pane-codex:每分钟 5 次,pane-agy:找到写日志的地方") {
		t.Fatal(d.f.history())
	}
	if brief := d.f.whole[len(d.f.whole)-2]; !strings.Contains(brief, "分支 superiu/1-登录限流") || !strings.Contains(brief, "用 pnpm") || !strings.Contains(brief, "最后一条回复就是报告") {
		t.Fatal(brief)
	}
	if !strings.Contains(d.last(), "只查不改") {
		t.Fatal(d.last())
	}

	// Only the main chat commands.
	for _, terminal := range []string{"pane-codex", "pane-agy", "elsewhere"} {
		if out := d.lead(terminal, rpc.Request{Event: "start", Agent: "pi", Title: "x", Text: "y"}); out.Error == "" {
			t.Fatal(terminal, out)
		}
	}
	for _, q := range []rpc.Request{
		{Event: "done", Item: "1"}, {Event: "answer", Item: "1"}, {Event: "send", Item: "9", Text: "x"}, {Event: "send", Item: "1"},
		{Event: "start", Agent: "codex", Title: "登录限流", Text: "again"}, {Event: "start", Agent: "sh", Title: "a", Text: "b"},
		{Event: "start", Agent: "codex", Title: "a", Text: "b", Model: "--yolo"}, {Event: "start", Agent: "codex", Title: "a", Text: "b", Effort: "most"},
		{Event: "read", Item: "main"},
	} {
		if out := d.lead("pane-claude", q); out.Error == "" {
			t.Fatal(q, out)
		}
	}
	d.f.set("pane-codex", working, ">")
	d.s.settle()
	if out := d.lead("pane-claude", rpc.Request{Event: "status"}); !strings.Contains(out.Text, "#1 进行中：登录限流（Codex gpt-6.3-astra high，正在做") {
		t.Fatal(out)
	}
	d.f.pages["pane-codex"] = []harness.Message{{Role: "user", Text: "每分钟 5 次"}, {Role: "tool", Text: "ls"}, {Role: "assistant", Text: "在看"}}
	if out := d.lead("pane-claude", rpc.Request{Event: "read", Item: "#1"}); out.Text != "用户：每分钟 5 次\n\n回复：在看" {
		t.Fatal(out)
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "stop", Item: "1"}); out.Error != "" || strings.Join(d.f.keys, ",") != "interrupt pane-codex" {
		t.Fatal(out, d.f.keys)
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "remember", Text: "登录用短信"}); out.Error != "" || !strings.HasSuffix(d.state().Memory, "\n- 登录用短信") {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "forget", Item: d.state().Notes[0].ID})
	if strings.Contains(d.state().Memory, "短信") {
		t.Fatal(d.state().Memory)
	}
}

// Nothing is left of a thread whose program does not start.
func TestFailedStart(t *testing.T) {
	d := newDesk(t)
	d.f.refuse = true
	if out := d.lead("pane-claude", rpc.Request{Event: "start", Agent: "codex", Title: "x", Text: "y"}); out.Error == "" {
		t.Fatal(out)
	}
	if out := d.try(rpc.Request{Op: "start", Agent: "pi", Text: "x"}); out.Error == "" {
		t.Fatal(out)
	}
	p := d.state()
	trees, _ := filepath.Glob(filepath.Join(d.s.Dir, "worktrees/*/*"))
	branches, _ := exec.Command("git", "-C", d.root, "branch", "--list", "superiu/*").Output()
	if len(p.Features) != 0 || len(p.ProjectThreads) != 1 || len(trees) != 0 || len(branches) != 0 {
		t.Fatal(p, trees, string(branches))
	}
}

func TestReports(t *testing.T) {
	d := newDesk(t)
	for i, agent := range []string{"codex", "agy", "pi"} {
		d.lead("pane-claude", rpc.Request{Event: "start", Agent: agent, ReadOnly: true, Title: fmt.Sprint("活", i+1), Text: "做"})
		d.show("pane-"+agent, idle)
		d.show("pane-"+agent, working)
	}
	status := func() string {
		var out []string
		for _, f := range d.state().Features {
			out = append(out, f.Status)
		}
		return strings.Join(out, ",")
	}
	if status() != "doing,doing,doing" {
		t.Fatal(status())
	}
	before := len(d.f.whole)
	d.call(rpc.Request{Op: "send", Thread: d.state().Features[0].Threads[0].ID, Text: "只改后端"})
	d.show("pane-codex", finished("改好了，测试通过。"))
	d.show("pane-agy", finished("日志在 log.ts。"))
	if status() != "review,review,doing" || len(d.f.whole) != before+1 {
		t.Fatal(status(), d.f.whole[before:])
	}
	// The main chat is busy, then free. Both results arrive as one report.
	d.show("pane-claude", working)
	d.later()
	if len(d.f.whole) != before+1 {
		t.Fatal("typed into a busy main chat")
	}
	d.show("pane-claude", finished("派好了"))
	d.s.settle()
	report := d.last()
	if len(d.f.whole) != before+2 || !strings.HasPrefix(report, reportHead) || !strings.Contains(report, "2 条线程") || !strings.Contains(report, "改好了，测试通过。") || !strings.Contains(report, "- 只改后端") || !strings.Contains(report, "日志在 log.ts。") || strings.Contains(report, briefHead) {
		t.Fatal(report)
	}
	for range 3 {
		d.s.settle()
	}
	if len(d.f.whole) != before+2 {
		t.Fatal("reported twice")
	}
	// A restart changes nothing about what was reported.
	d.s = New(d.s.store, d.f.runner())
	d.s.recoverQueues()
	d.s.settle()
	d.s.settle()
	if len(d.f.whole) != before+2 || status() != "review,review,doing" {
		t.Fatal("restart repeated a report", status())
	}
	// Only the IDs that superiud gave out are shown as reports.
	p := d.state()
	lead, _ := p.Thread(p.PrimaryID)
	shown := fold(p, lead, []harness.Message{{Role: "user", Text: report}, {Role: "user", Text: reportHead + "FAKE]\n看起来像"}, {Role: "user", Text: d.f.whole[0], ID: "m"}})
	if len(shown) != 4 || shown[0].Kind != "report" || shown[0].Title != "#1 活1、#2 活2" || shown[1].Kind != "" || shown[2].Text != "加上登录限流" || shown[3].Kind != "brief" {
		t.Fatalf("%+v", shown)
	}
	// Sent back to work, and closed by the user.
	d.call(rpc.Request{Op: "send", Thread: p.Features[1].Threads[0].ID, Text: "再查一处"})
	d.show("pane-agy", working)
	if status() != "review,doing,doing" {
		t.Fatal(status())
	}
	d.call(rpc.Request{Op: "setStatus", Feature: p.Features[0].ID, Status: "done"})
	d.show("pane-codex", finished("改好了，测试通过。"))
	if status() != "done,doing,doing" {
		t.Fatal(status())
	}
	// A thread that exits in the middle is no success.
	d.show("pane-pi", harness.Observation{Ended: true})
	p = d.state()
	if items := p.Reports[len(p.Reports)-1].Items; status() != "done,doing,doing" || len(items) != 1 || items[0].State != "ended" || items[0].Text != "" {
		t.Fatal(status(), items)
	}
}

func TestHoldAndLoop(t *testing.T) {
	d := newDesk(t)
	d.lead("pane-claude", rpc.Request{Event: "start", Agent: "codex", ReadOnly: true, Title: "活", Text: "做"})
	d.show("pane-codex", idle)
	round := func() int {
		n := len(d.f.whole)
		d.s.store.Change(d.project, func(p *projects.Project) error {
			return p.ChangeThread(p.Features[0].Threads[0].ID, func(t *projects.Thread) { t.StoppedAt = 0 })
		})
		d.show("pane-codex", working)
		d.show("pane-codex", finished("一轮"))
		d.later()
		return len(d.f.whole) - n
	}
	for i := range maxLoops {
		if got := round(); got != 1 {
			t.Fatal(i, got)
		}
	}
	if got := round(); got != 0 || d.state().Held != "loop" {
		t.Fatal("kept talking to itself", got, d.state().Held)
	}
	d.call(rpc.Request{Op: "send", Thread: d.state().PrimaryID, Text: "接着做"})
	d.s.settle()
	d.s.settle()
	if d.state().Held != "" || !strings.HasPrefix(d.last(), reportHead) {
		t.Fatal("waiting report lost", d.state().Held, d.last())
	}
	d.show("pane-codex", working)
	d.f.keys = nil
	d.call(rpc.Request{Op: "hold"})
	if len(d.f.keys) != 1 || d.state().Held != "user" {
		t.Fatal(d.f.keys)
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "start", Agent: "pi", Title: "晚到的", Text: "x"}); out.Error == "" {
		t.Fatal("started work while everything is stopped")
	}
	if got := round(); got != 0 {
		t.Fatal("report sent while everything is stopped")
	}
	d.call(rpc.Request{Op: "resume"})
	n := len(d.f.whole)
	d.s.settle()
	d.s.settle()
	if len(d.f.whole) != n+1 {
		t.Fatal("report not sent after resume")
	}
}

func TestSwitchLead(t *testing.T) {
	d := newDesk(t)
	old := d.state().PrimaryID
	d.lead("pane-claude", rpc.Request{Event: "start", Agent: "pi", ReadOnly: true, Title: "活", Text: "做"})
	d.show("pane-pi", idle)
	d.show("pane-pi", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", Text: d.f.whole[0]}, {Role: "assistant", Text: "派了一条"}}

	d.show("pane-claude", working)
	if out := d.try(rpc.Request{Op: "switchLead", Agent: "codex"}); out.Error == "" {
		t.Fatal("switched in the middle of a turn")
	}
	d.show("pane-claude", idle)
	next := d.call(rpc.Request{Op: "switchLead", Agent: "codex", Model: "gpt-6.3-astra"}).ID
	d.show("pane-codex", harness.Observation{Ended: true})
	if p := d.state(); p.PrimaryID != old || p.NextID != "" || p.Trouble == "" {
		t.Fatal("lost the main chat", p)
	}
	next = d.call(rpc.Request{Op: "switchLead", Agent: "codex", Model: "gpt-6.3-astra"}).ID
	d.show("pane-pi", finished("二十处"))
	d.later()
	if p := d.state(); p.PrimaryID != old || p.NextID != next || strings.Contains(d.last(), "二十处") {
		t.Fatal("report went to a main chat that is being replaced", p.PrimaryID, old, p.NextID, next, d.last())
	}
	d.show("pane-codex2", idle)
	d.s.settle()
	d.s.settle()
	p := d.state()
	if p.PrimaryID != next || p.Trouble != "" || len(p.Leads) != 2 || !p.Leads[1].Soft {
		t.Fatal(p.Leads, p.Trouble)
	}
	got := d.last()
	for _, want := range []string{reportHead, "二十处", briefHead, "superiud lead start", "用户：加上登录限流\n\n回复：派了一条", "#1 待验收：活（Pi，"} {
		if !strings.Contains(got, want) {
			t.Fatalf("hand-over lacks %q:\n%s", want, got)
		}
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "status"}); out.Error == "" {
		t.Fatal("the old main chat still commands")
	}
	if out := d.lead("pane-codex2", rpc.Request{Event: "read", Item: "main"}); !strings.Contains(out.Text, "派了一条") {
		t.Fatal(out)
	}
	// And back, to the same session.
	d.show("pane-codex2", idle)
	d.call(rpc.Request{Op: "switchLead", Thread: old})
	d.s.settle()
	if p := d.state(); p.PrimaryID != old || len(p.Leads) != 3 || p.Leads[2].Soft || len(d.f.specs) != 4 {
		t.Fatal(p.Leads, d.f.specs)
	}
	next = d.call(rpc.Request{Op: "switchLead", Agent: "agy"}).ID
	d.call(rpc.Request{Op: "cancelSwitch"})
	if p := d.state(); p.NextID != "" || p.PrimaryID != old || strings.Join(d.f.ended, ",") != "pane-agy" {
		t.Fatal(p.NextID, d.f.ended)
	}
}

func TestRevive(t *testing.T) {
	d := newDesk(t)
	lead := d.state().PrimaryID
	o := idle
	o.Session = "11111111-1111-4111-8111-111111111111"
	d.show("pane-claude", o)
	if d.s.thread(lead).Record != o.Session {
		t.Fatal("session not kept")
	}
	d.f.pages[o.Session] = []harness.Message{{Role: "user", Text: "hi"}}
	// Another model goes on in the same session.
	d.call(rpc.Request{Op: "switchLead", Agent: "claude", Model: "opus"})
	if spec := d.f.specs[1]; spec.Resume != o.Session || spec.Model != "opus" || !spec.Lead || strings.Join(d.f.ended, ",") != "pane-claude" || len(d.state().Leads) != 1 {
		t.Fatal(spec, d.f.ended)
	}
	// dev restarts. The conversation can be read, and goes on.
	n := len(d.f.whole)
	d.show("pane-claude2", harness.Observation{Ended: true})
	if out := d.try(rpc.Request{Op: "send", Thread: lead, Text: "x"}); out.Error != "thread ended" {
		t.Fatal(out)
	}
	if out := d.call(rpc.Request{Op: "messages", Thread: lead}); len(out.Messages) != 1 {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "revive", Thread: lead})
	if spec := d.f.specs[2]; spec.Resume != o.Session || spec.Model != "opus" {
		t.Fatal(spec)
	}
	d.show("pane-claude3", o)
	d.s.settle()
	if len(d.f.whole) != n {
		t.Fatal("typed an old message again", d.f.whole[n:])
	}
	d.call(rpc.Request{Op: "send", Thread: lead, Text: "接着说"})
	if d.last() != "接着说" {
		t.Fatal("told the same session twice", d.last())
	}
	// Without a saved session a new one takes over with the full hand-over.
	delete(d.f.pages, o.Session)
	d.show("pane-claude3", harness.Observation{Ended: true})
	d.call(rpc.Request{Op: "revive", Thread: lead})
	d.show("pane-claude4", idle)
	d.call(rpc.Request{Op: "send", Thread: lead, Text: "在吗"})
	if spec := d.f.specs[3]; spec.Resume != "" || !strings.Contains(d.last(), "superiud lead start") {
		t.Fatal(spec, d.last())
	}
}

func screenWith(cursor int, question string) string {
	rows := []string{"保留", "去掉", "Type something."}
	out := question + "\n\n"
	for i, r := range rows {
		mark := " "
		if i == cursor {
			mark = "❯"
		}
		out += fmt.Sprintf("%s %d. %s\n", mark, i+1, r)
	}
	return out + "\nEnter to select · Esc to cancel"
}

func TestAnswer(t *testing.T) {
	old := answerWait
	answerWait = 300 * time.Millisecond
	defer func() { answerWait = old }()
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "codex", "")
	cursor, question := 0, "旧入口要保留吗？"
	draw := func() { f.set("pane-codex", harness.Observation{Program: "blocked"}, screenWith(cursor, question)) }
	f.key = func(_, key string) {
		switch key {
		case "down":
			cursor++
		case "up":
			cursor--
		case "enter":
			f.set("pane-codex", working, "⏺")
			return
		}
		draw()
	}
	draw()
	s.sweep()
	ask := s.view(id).Ask
	if ask == nil || len(ask.Options) != 3 || !ask.Options[2].Write {
		t.Fatalf("%+v", s.view(id))
	}
	answer := func(q rpc.Request) rpc.Response {
		q.Op, q.Project, q.Thread = "answer", p, id
		return s.once(q)
	}
	for _, q := range []rpc.Request{{Item: "other", Choice: "0"}, {Item: ask.ID, Choice: "7"}, {Item: ask.ID, Choice: "2"}, {Item: ask.ID}} {
		if out := answer(q); out.Error == "" || len(f.keys) != 0 {
			t.Fatal(q, out, f.keys)
		}
	}
	if out := answer(rpc.Request{Item: ask.ID, Choice: "1"}); out.Error != "" || strings.Join(f.keys, ",") != "down,enter" {
		t.Fatal(out, f.keys)
	}
	// A second click finds another question, or the same one still closing.
	question, cursor = "删掉旧数据吗？", 0
	draw()
	if out := answer(rpc.Request{Item: ask.ID, Choice: "1"}); out.Error == "" || len(f.keys) != 2 {
		t.Fatal(out, f.keys)
	}
	s.live.record(id).screenAt = 0
	s.sweep()
	next := s.view(id).Ask
	// The question changes while the cursor moves.
	f.keys, f.key = nil, func(string, string) {
		f.set("pane-codex", harness.Observation{Program: "blocked"}, screenWith(1, "真的删掉吗？"))
	}
	if out := answer(rpc.Request{Item: next.ID, Choice: "1"}); out.Error != "question changed" || strings.Join(f.keys, ",") != "down" {
		t.Fatal(out, f.keys)
	}
	// Own words go into the row for them.
	f.keys, f.key = nil, func(string, string) { cursor++; draw() }
	question, cursor = "用哪个库？", 0
	draw()
	s.live.record(id).screenAt = 0
	s.sweep()
	if out := answer(rpc.Request{Item: s.view(id).Ask.ID, Text: "都不要"}); out.Error != "" || strings.Join(f.keys, ",") != "down,down,write 都不要" {
		t.Fatal(out, f.keys)
	}
}

func TestTaskPage(t *testing.T) {
	d := newDesk(t)
	d.lead("pane-claude", rpc.Request{Event: "start", Agent: "codex", Title: "改首页", Text: "把标题改大。只动首页。其余别碰。"})
	f := d.state().Features[0]
	page := func() *rpc.Task { return d.call(rpc.Request{Op: "task", Feature: f.ID}).Task }
	if got := page(); got.Summary != "把标题改大。 只动首页。" || len(got.Outputs) != 0 {
		t.Fatalf("%+v", got)
	}
	dir := f.Threads[0].Dir
	os.MkdirAll(filepath.Join(dir, "docs"), 0700)
	os.WriteFile(filepath.Join(dir, "docs/说明.md"), []byte("# 首页\n标题 32px"), 0600)
	os.WriteFile(filepath.Join(dir, "logo.png"), []byte("\x89PNG\r\n\x1a\n0000"), 0600)
	d.f.pages["pane-codex"] = []harness.Message{{Role: "assistant", Text: "**改好了**。见 `docs/说明.md` 和 https://github.com/a/b/pull/7 。`../../secret.txt` 没动。"}}
	got := page()
	if got.Summary != "改好了。 见 docs/说明.md 和 https://github.com/a/b/pull/7 。" || !got.Dirty || len(got.Outputs) != 3 || got.Outputs[0].Kind != "link" || got.Outputs[1].Preview != "# 首页\n标题 32px" || got.Outputs[2].Kind != "image" {
		t.Fatalf("%+v", got)
	}
	open := func(path string) rpc.Response {
		return d.try(rpc.Request{Op: "output", Thread: f.Threads[0].ID, Path: path})
	}
	if out := open("docs/说明.md"); out.Kind != "doc" || out.Text != "# 首页\n标题 32px" {
		t.Fatal(out)
	}
	if out := open("logo.png"); out.Kind != "image" || len(out.Data) != 12 {
		t.Fatal(out)
	}
	for _, path := range []string{"../../secret.txt", "/etc/passwd", "missing"} {
		if out := open(path); out.Error == "" {
			t.Fatal(path, out)
		}
	}
	d.show("pane-codex", working)
	if out := d.try(rpc.Request{Op: "archiveFeature", Feature: f.ID, Archived: true}); out.Error == "" {
		t.Fatal("archived a running task")
	}
	d.show("pane-codex", finished("ok"))
	d.call(rpc.Request{Op: "archiveFeature", Feature: f.ID, Archived: true})
	if _, err := os.Stat(filepath.Join(dir, "docs/说明.md")); err != nil || strings.Join(d.f.ended, ",") != "pane-codex" {
		t.Fatal(err, d.f.ended)
	}
}

// The report is already on disk, but the next sweep has not typed it yet.
func TestSwitchWithQueuedReport(t *testing.T) {
	d := newDesk(t)
	old := d.state().PrimaryID
	if err := d.s.store.Change(d.project, func(p *projects.Project) error {
		p.AddResult(projects.Result{Thread: "w", N: 1, Title: "查入口", State: "done", Text: "在这里"})
		p.Reports[0].At -= mergeMS
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.s.sweep()
	d.s.Wait()
	before := len(d.f.sent)
	thread := d.s.thread(old)
	if len(thread.Queue) != 1 || thread.Queue[0].State != "queued" {
		t.Fatal(thread.Queue)
	}

	d.call(rpc.Request{Op: "hold"})
	// Even a goroutine scheduled before the stop must check again.
	d.s.deliver(d.project, thread)
	d.s.settle()
	if len(d.f.sent) != before {
		t.Fatal(d.f.history())
	}
	d.call(rpc.Request{Op: "resume"})
	next := d.call(rpc.Request{Op: "switchLead", Agent: "agy"}).ID
	d.s.settle()
	if d.state().PrimaryID != old || len(d.f.sent) != before {
		t.Fatal(d.f.history())
	}
	d.show("pane-agy", idle)
	d.s.settle()
	d.s.settle()
	if d.state().PrimaryID != next || len(d.s.thread(old).Queue) != 0 || len(d.s.thread(next).Queue) != 0 ||
		len(d.f.sent) != before+1 || !strings.HasPrefix(d.f.sent[before], "pane-agy:"+reportHead+thread.Queue[0].ID) ||
		!strings.Contains(d.last(), "在这里") || strings.Count(d.last(), briefHead) != 1 || !d.state().Leads[1].Briefed {
		t.Fatal(d.f.history(), d.state())
	}
}

func TestLateResultDuringHold(t *testing.T) {
	d := newDesk(t)
	start := rpc.Request{Event: "start", Agent: "codex", Title: "查入口", ReadOnly: true, Text: "找"}
	if out := d.lead("pane-claude", start); out.Error != "" {
		t.Fatal(out.Error)
	}
	d.show("pane-codex", idle)
	d.show("pane-codex", working)
	d.call(rpc.Request{Op: "hold"})
	n := len(d.f.sent)
	d.show("pane-codex", finished("晚到的结果"))
	if p := d.state(); len(p.Reports) != 1 || p.Reports[0].Sent || p.Reports[0].Items[0].Text != "晚到的结果" {
		t.Fatal(p)
	}
	d.later()
	start.Title = "不该启动"
	if out := d.lead("pane-claude", start); out.Error == "" || len(d.state().Features) != 1 || len(d.f.sent) != n {
		t.Fatal(out, d.f.history())
	}
	d.call(rpc.Request{Op: "resume"})
	d.s.settle()
	d.s.settle()
	if len(d.f.sent) != n+1 || !strings.Contains(d.last(), "晚到的结果") {
		t.Fatal(d.f.history())
	}
}

func TestIdleIsNotAResult(t *testing.T) {
	for _, prev := range []string{"working", "idle", ""} {
		p := projects.Project{Features: []projects.Feature{{Status: "doing", Threads: []projects.Thread{{ID: "worker", Busy: true, BusyAt: 1}}}}}
		step(&p, map[string]news{"worker": {state: "idle", prev: prev, since: 2}}, 60000)
		if len(p.Reports) != 0 || p.Features[0].Status != "doing" || !p.Features[0].Threads[0].Busy {
			t.Fatal(prev, p)
		}
	}
}

func TestLeadRetryAfterRestart(t *testing.T) {
	d := newDesk(t)
	start := rpc.Request{Event: "start", Agent: "codex", ReadOnly: true, Title: "查记录", Text: "找", RequestID: "start"}
	if out := d.lead("pane-claude", start); out.Error != "" {
		t.Fatal(out.Error)
	}
	d.show("pane-codex", idle)
	send := rpc.Request{Event: "send", Item: "1", Text: "补充", RequestID: "follow-up"}
	if out := d.lead("pane-claude", send); out.Error != "" {
		t.Fatal(out.Error)
	}
	before := d.f.history()
	d.s = New(d.s.store, d.f.runner())
	d.s.settle()
	start.Retry, send.Retry = true, true
	if out := d.lead("pane-claude", start); out.Error != "" || len(d.f.specs) != 2 {
		t.Fatal(out, d.f.specs)
	}
	if out := d.lead("pane-claude", send); out.Error != "result unknown" || d.f.history() != before {
		t.Fatal(out, d.f.history())
	}
}

func TestCodingNeedsAWorktree(t *testing.T) {
	d := newDesk(t)
	id, err := d.s.store.Create("空目录", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d.project = id
	d.call(rpc.Request{Op: "start", Agent: "pi"})
	d.show("pane-pi", idle)
	q := rpc.Request{Event: "start", Agent: "codex", Title: "查入口", Text: "找"}
	if out := d.lead("pane-pi", q); !strings.Contains(out.Error, "Git") || len(d.state().Features) > 0 || len(d.f.specs) != 2 {
		t.Fatal(out, d.state())
	}
	q.ReadOnly = true
	if out := d.lead("pane-pi", q); out.Error != "" || d.f.specs[2].Root != d.state().Root {
		t.Fatal(out, d.f.specs)
	}
}

func TestStopOutcomes(t *testing.T) {
	for _, op := range []string{"stop", "hold"} {
		for _, outcome := range []string{"interrupted", "finished", "no record"} {
			t.Run(op+"/"+outcome, func(t *testing.T) {
				d := newDesk(t)
				id := d.call(rpc.Request{Op: "start", Agent: "codex", ReadOnly: true, Title: "查入口", Text: "找"}).ID
				d.show("pane-codex", idle)
				d.show("pane-codex", working)
				before := len(d.f.whole)
				// The final record can already exist when the user clicks,
				// even though the last sweep still showed a busy thread.
				result := finished("完整结果")
				if outcome == "finished" {
					d.f.set("pane-codex", result, ">")
				}
				d.call(rpc.Request{Op: op, Thread: id})
				th := d.s.thread(id)
				if !th.Busy || th.StoppedAt == 0 || strings.Join(d.f.keys, ",") != "interrupt pane-codex" {
					t.Fatal(th, d.f.keys)
				}
				switch outcome {
				case "interrupted":
					d.show("pane-codex", harness.Observation{
						Program: "done", ProgramAt: th.StoppedAt + 1,
						Turn: harness.Turn{State: "interrupted", At: th.StoppedAt, Reply: "半截回复"},
					})
				case "finished":
					d.show("pane-codex", result)
				case "no record":
					d.show("pane-codex", idle)
					view := d.s.view(id)
					deadline := max(th.StoppedAt, view.Since) + stopMS
					for _, now := range []int64{deadline - 1, deadline} {
						d.s.advance(d.s.store.Snapshot(), map[string]news{id: {state: view.State, since: view.Since}}, now)
						if d.s.thread(id).Busy != (now < deadline) {
							t.Fatal("wrong idle grace period", now, deadline, d.s.thread(id))
						}
					}
				}
				p := d.state()
				if d.s.thread(id).Busy {
					t.Fatal("still busy", p)
				}
				if outcome == "finished" {
					if p.Features[0].Status != "review" || len(p.Reports) != 1 || len(p.Reports[0].Items) != 1 || p.Reports[0].Items[0].Text != "完整结果" {
						t.Fatal(p)
					}
				} else if len(p.Reports) != 0 || p.Features[0].Status != "doing" || d.s.view(id).State != "idle" || d.s.view(id).Reply != "" {
					t.Fatal(p, d.s.view(id))
				}
				mergeMS = 0
				d.s.settle()
				d.s.settle()
				if op == "hold" {
					if len(d.f.whole) != before {
						t.Fatal("sent before resume", d.f.history())
					}
					d.call(rpc.Request{Op: "resume"})
				}
				d.s.settle()
				d.s.settle()
				if outcome == "finished" {
					if len(d.f.whole) != before+1 || !strings.Contains(d.last(), "完整结果") {
						t.Fatal(d.f.history())
					}
				} else if len(d.f.whole) != before || len(d.state().Reports) != 0 {
					t.Fatal("reported an interruption", d.f.history())
				}
			})
		}
	}
}

func TestTerminalInterruption(t *testing.T) {
	d := newDesk(t)
	id := d.call(rpc.Request{Op: "start", Agent: "codex", ReadOnly: true, Title: "查入口", Notes: "原说明", Text: "找"}).ID
	d.show("pane-codex", idle)
	d.show("pane-codex", working)
	d.f.pages["pane-codex"] = []harness.Message{{Role: "assistant", Text: "半截回复"}}
	at := time.Now().UnixMilli()
	d.show("pane-codex", harness.Observation{Turn: harness.Turn{State: "interrupted", At: at, Reply: "半截回复"}})
	p := d.state()
	if d.s.thread(id).Busy || p.Features[0].Status != "doing" || len(p.Reports) != 0 || d.s.view(id).State != "idle" || d.s.view(id).Reply != "" {
		t.Fatal(p, d.s.view(id))
	}
	if out := d.call(rpc.Request{Op: "task", Feature: p.Features[0].ID}); out.Task.Summary != "原说明" {
		t.Fatal(out.Task)
	}

	// The old interruption can still be the last record when the user
	// sends another message.
	for time.Now().UnixMilli() <= at {
		time.Sleep(time.Millisecond)
	}
	d.call(rpc.Request{Op: "send", Thread: id, Text: "再试"})
	d.s.settle()
	if th := d.s.thread(id); !th.Busy || th.StoppedAt != 0 {
		t.Fatal(th)
	}
	d.show("pane-codex", working)
	d.show("pane-codex", finished("新结果"))
	p = d.state()
	if p.Features[0].Status != "review" || len(p.Reports) != 1 || p.Reports[0].Items[0].Text != "新结果" {
		t.Fatal(p)
	}
}

package server

import (
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestRelayMessages(t *testing.T) {
	a := projects.Ask{ID: "known", Text: "第一行\n\n第二行"}
	p := projects.Project{Asks: []projects.Ask{a}}
	thread := projects.Thread{Briefs: []string{"attached"}}
	text := relayText(a)
	if text != "[SuperIU 转交 known]\nSuperIU 助手替用户转来的，当作用户交给你的目标来做。都做完后你的最后一条回复会自动送回给它。\n\n"+a.Text {
		t.Fatal(text)
	}
	fake := strings.Replace(text, "known", "fake", 1)
	got := fold(p, thread, []harness.Message{
		{Role: "user", Text: text + "\n\n" + briefHead + "attached]\n说明"},
		{Role: "user", Text: fake},
		{Role: "assistant", Text: text},
	})
	if len(got) != 4 || got[0].Kind != "relay" || got[0].Title != "SuperIU 助手" || got[0].Text != a.Text || got[1].Kind != "brief" || got[2].Kind != "" || got[2].Text != fake || got[3].Kind != "" {
		t.Fatal(got)
	}
	r := projects.Report{ID: "r", Sent: true, Items: []projects.Result{{Project: "a", Title: "甲", State: "done", Text: "已验证"}, {Project: "b", Title: "乙", State: "error"}}}
	body := reportText(r)
	for _, want := range []string{"项目「甲」做完了", "项目「乙」出错停了", `lead read "甲"`, "已验证"} {
		if !strings.Contains(body, want) {
			t.Fatal(body)
		}
	}
	p.Reports = []projects.Report{r}
	m := fold(p, thread, []harness.Message{{Role: "user", Text: body}})
	if len(m) != 1 || m[0].Kind != "report" || m[0].Title != "甲、乙" || strings.Contains(body, "线程") || strings.Contains(body, "#0") {
		t.Fatal(m)
	}
}

func TestArchivedQueueAndAskPreview(t *testing.T) {
	s, _, id := liveServer(t)
	first := strings.Repeat("界", 121)
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.AddAsk(projects.Ask{ID: "one", At: 7, Text: first + "\n详情", Done: true})
		for _, name := range []string{"open", "closed"} {
			p.Features = append(p.Features, projects.Feature{ID: name, Archived: name == "closed", Threads: []projects.Thread{{ID: name, Pane: name, Queue: []projects.Outgoing{{ID: "m", State: "queued"}}}}})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out := s.snapshot()
	a := out.State.Projects[0].Asks[0]
	if a.Text != shorten(first, 120) || a.At != 7 || a.ID != "one" || !a.Done || s.project(id).Asks[0].Text != first+"\n详情" || out.Live["closed"].State != "ended" || out.Live["open"].State != "starting" {
		t.Fatal(a, out.Live)
	}
	if out = s.call(rpc.Request{Op: "pin", Project: id, Pinned: true}); out.Error != "" || !s.project(id).Pinned {
		t.Fatal(out)
	}
	if err := s.store.Archive(id, true); err != nil {
		t.Fatal(err)
	}
	if s.snapshot().Live["open"].State != "ended" || s.project(id).Pinned || s.call(rpc.Request{Op: "pin", Project: id, Pinned: true}).Error == "" {
		t.Fatal(s.snapshot())
	}
}

func TestProjectWaitsForSummary(t *testing.T) {
	s, _, id := liveServer(t)
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	home, _ := s.store.Snapshot().Home()
	main := s.startForTest(t, id, "claude", "")
	change := func(fn func(*projects.Project)) {
		t.Helper()
		if err := s.store.Change(id, func(p *projects.Project) error { fn(p); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	change(func(p *projects.Project) {
		p.Asks = []projects.Ask{{ID: "a", At: 1}, {ID: "b", At: 2}}
		p.ProjectThreads[0].Busy, p.ProjectThreads[0].BusyAt = true, 3
		p.Features = []projects.Feature{{Title: "查资料", Status: "doing", Threads: []projects.Thread{{ID: "worker", Pane: "w", Busy: true, BusyAt: 4, N: 1}}}}
	})
	all := map[string]news{main: {state: "done", turnEnd: 5, reply: "已派工"}, "worker": {state: "working"}}
	now := time.Now().UnixMilli() + mergeMS + 10000
	advance := func() { s.advance(s.store.Snapshot(), all, now) }
	waiting := func() {
		t.Helper()
		advance()
		if len(s.project(home.ID).Reports) != 0 || s.project(id).Asks[0].Done || s.project(id).Asks[1].Done {
			t.Fatal(s.store.Snapshot())
		}
	}
	waiting()
	all["worker"] = news{state: "needs_you"}
	waiting()
	all["worker"] = news{state: "done", turnEnd: 6, reply: "资料"}
	waiting()
	waiting()
	if q := s.thread(main).Queue; len(q) != 1 || !strings.Contains(q[0].Text, "资料") {
		t.Fatal(q)
	}
	waiting()
	change(func(p *projects.Project) { p.ProjectThreads[0].Queue = nil; p.ProjectThreads[0].BusyAt = 7 })
	waiting()
	all[main] = news{state: "idle", turnEnd: 8, reply: "总结"}
	change(func(p *projects.Project) { p.Held = "user" })
	waiting()
	change(func(p *projects.Project) { p.Held = ""; p.NextID = "new" })
	waiting()
	change(func(p *projects.Project) { p.NextID = "" })
	advance()
	advance()
	r := s.project(home.ID).Reports
	if len(r) != 1 || len(r[0].Items) != 1 || r[0].Sent || !s.project(id).Asks[0].Done || !s.project(id).Asks[1].Done {
		t.Fatal(r)
	}
	item := r[0].Items[0]
	if item.Project != id || item.Thread != main || item.N != 0 || item.Title != "p" || item.State != "done" || item.Text != "总结" {
		t.Fatal(item)
	}
	h := s.startForTest(t, home.ID, "codex", "")
	all[h] = news{state: "idle"}
	if err := s.store.Change(home.ID, func(p *projects.Project) error { p.Loops = maxLoops; p.Held = "user"; return nil }); err != nil {
		t.Fatal(err)
	}
	advance()
	if s.project(home.ID).Held != "user" || len(s.thread(h).Queue) != 0 {
		t.Fatal(s.project(home.ID))
	}
	if err := s.store.Change(home.ID, func(p *projects.Project) error { p.Held = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	advance()
	if s.project(home.ID).Held != "loop" || len(s.thread(h).Queue) != 0 {
		t.Fatal(s.project(home.ID))
	}
	if err := s.resume(s.project(home.ID)); err != nil {
		t.Fatal(err)
	}
	advance()
	if q := s.thread(h).Queue; len(q) != 1 || !strings.Contains(q[0].Text, "总结") || !strings.Contains(q[0].Text, "你是 SuperIU 助手") {
		t.Fatal(q)
	}
}

func TestRelayTurnEvidence(t *testing.T) {
	s := &Server{live: newLive()}
	p := projects.Project{ID: "p", PrimaryID: "m", ProjectThreads: []projects.Thread{{ID: "m", Busy: true, BusyAt: 10}}, Asks: []projects.Ask{{ID: "a", At: 8}}}
	for _, n := range []news{{state: "idle"}, {state: "done", turnEnd: 9}, {state: "needs_you"}, {state: "idle", turnEnd: 11, interrupted: true}, {state: "error", turnEnd: 9}} {
		if _, ok := s.projectResult(&p, map[string]news{"m": n}); ok {
			t.Fatal(n)
		}
	}
	for _, state := range []string{"error", "ended"} {
		r, ok := s.projectResult(&p, map[string]news{"m": {state: state, turnEnd: 11, reply: "旧回复"}})
		if !ok || r.State != state || r.Text != "" {
			t.Fatal(r)
		}
	}
	n := map[string]news{"m": {state: "done", turnEnd: 12}}
	p.ProjectThreads[0].Queue = []projects.Outgoing{{ID: "a", State: "uncertain"}}
	if _, ok := s.projectResult(&p, n); ok {
		t.Fatal("uncertain delivery")
	}
	p.ProjectThreads[0].Queue = nil
	p.ProjectThreads[0].StoppedAt = 11
	if _, ok := s.projectResult(&p, n); ok {
		t.Fatal("stopped turn")
	}
}

func TestDiscardRelay(t *testing.T) {
	s, _, id := liveServer(t)
	main := s.startForTest(t, id, "claude", "")
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.AddAsk(projects.Ask{ID: "a", Text: "目标"})
		return p.ChangeThread(main, func(t *projects.Thread) {
			t.Queue = []projects.Outgoing{{ID: "a", State: "uncertain"}}
		})
	}); err != nil {
		t.Fatal(err)
	}
	q := rpc.Request{Op: "discard", Project: id, Thread: main, Item: "a"}
	if out := s.call(q); out.Error != "" || len(s.thread(main).Queue) != 0 || !s.project(id).Asks[0].Done {
		t.Fatal(out, s.project(id))
	}
}

func TestHomeReportGrowsBeforeFlush(t *testing.T) {
	s, _, id := liveServer(t)
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	home, _ := s.store.Snapshot().Home()
	h := s.startForTest(t, home.ID, "codex", "")
	m := s.startForTest(t, id, "claude", "")
	if err := s.store.ChangeWithHome(id, func(p, home *projects.Project) error {
		p.AddAsk(projects.Ask{ID: "a", At: 2})
		home.AddResult(projects.Result{Project: "other", Title: "另一个", State: "done", Text: "旧回报"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	all := map[string]news{h: {state: "idle"}, m: {state: "done", turnEnd: 5, reply: "新回报"}}
	now := time.Now().UnixMilli() + mergeMS + 10000
	s.advance(s.store.Snapshot(), all, now)
	if len(s.thread(h).Queue) != 0 || s.project(home.ID).Reports[0].Sent {
		t.Fatal("sent a stale report")
	}
	s.advance(s.store.Snapshot(), all, now)
	if q := s.thread(h).Queue; len(q) != 1 || !strings.Contains(q[0].Text, "旧回报") || !strings.Contains(q[0].Text, "新回报") {
		t.Fatal(q)
	}
}

func TestRelayInterruptedLaunch(t *testing.T) {
	s := &Server{live: newLive()}
	p := projects.Project{ID: "p", PrimaryID: "m", ProjectThreads: []projects.Thread{{ID: "m", Pane: "main"}}, Asks: []projects.Ask{{ID: "a", At: 1}},
		Features: []projects.Feature{{Threads: []projects.Thread{{ID: "w"}}}}}
	all := map[string]news{"m": {state: "done", turnEnd: 5, reply: "已总结"}}
	s.live.starting("w", true)
	if _, ok := s.projectResult(&p, all); ok {
		t.Fatal("reported while the worker was starting")
	}
	restarted := &Server{live: newLive()}
	if r, ok := restarted.projectResult(&p, all); !ok || r.Text != "已总结" {
		t.Fatal("abandoned launch blocked report", r)
	}
}

func TestRelayAfterWorkerStop(t *testing.T) {
	s, _, id := liveServer(t)
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	home, _ := s.store.Snapshot().Home()
	main := s.startForTest(t, id, "claude", "")
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.AddAsk(projects.Ask{ID: "a", At: 1})
		p.Features = []projects.Feature{{Status: "doing", Threads: []projects.Thread{{ID: "w", Pane: "worker", Busy: true, BusyAt: 2, StoppedAt: 4}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	all := map[string]news{main: {state: "done", turnEnd: 3, reply: "已派工"}, "w": {state: "idle", turnEnd: 5, interrupted: true}}
	s.advance(s.store.Snapshot(), all, 6)
	if w := s.thread("w"); w.Busy || w.StoppedAt != 6 {
		t.Fatal(w)
	}
	for _, end := range []int64{3, 6} {
		all[main] = news{state: "done", turnEnd: end, reply: "旧回复"}
		s.advance(s.store.Snapshot(), all, 7)
		if s.project(id).Asks[0].Done || len(s.project(home.ID).Reports) != 0 {
			t.Fatal("reported before summary", end)
		}
	}
	all[main] = news{state: "done", turnEnd: 8, reply: "停下后的总结"}
	s.advance(s.store.Snapshot(), all, 9)
	r := s.project(home.ID).Reports
	if !s.project(id).Asks[0].Done || len(r) != 1 || len(r[0].Items) != 1 || r[0].Items[0].Text != "停下后的总结" {
		t.Fatal(r)
	}
}

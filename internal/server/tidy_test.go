package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestTidyConditions(t *testing.T) {
	s, _, id := liveServer(t)
	const now = 10_000_000
	p := s.project(id)
	p.TidyAt, p.TidyDue = now-tidyInterval, now-tidyQuiet
	p.PrimaryID = "main"
	p.ProjectThreads = []projects.Thread{{ID: "main", Pane: "chat"}}
	p.Features = []projects.Feature{{Threads: []projects.Thread{{ID: "worker", Pane: "pane"}}}}
	if !s.readyToTidy(p, now) {
		t.Fatal("exact interval should qualify")
	}
	for _, block := range []func(*projects.Project){
		func(p *projects.Project) { p.Home = true },
		func(p *projects.Project) { p.Archived = true },
		func(p *projects.Project) { p.TidyOff = true },
		func(p *projects.Project) { p.Held = "user" },
		func(p *projects.Project) { p.TidyDue = 0 },
		func(p *projects.Project) { p.TidyDue++ },
		func(p *projects.Project) { p.TidyAt++ },
	} {
		current := p
		block(&current)
		if s.readyToTidy(current, now) {
			t.Fatal(current)
		}
	}
	for _, thread := range []string{"main", "worker"} {
		s.live.starting(thread, true)
		if s.readyToTidy(p, now) {
			t.Fatal("launch in progress", thread)
		}
		s.live.starting(thread, false)
		for _, state := range []string{"starting", "working", "needs_you", "idle", "ended"} {
			s.live.record(thread).view.State = state
			want := state != "working" && state != "starting"
			if s.readyToTidy(p, now) != want {
				t.Fatal(thread, state)
			}
		}
	}
	p.Held = "loop"
	if !s.readyToTidy(p, now) {
		t.Fatal("loop pause should not block tidy")
	}
	if out := s.call(rpc.Request{Op: "tidy", Project: id}); out.Error == "" {
		t.Fatal("missing runner")
	}
}

func TestTidyTriggers(t *testing.T) {
	s, f, id := liveServer(t)
	d := desk{T: t, s: s, project: id, f: f}
	main := s.startForTest(t, id, "claude", "第一句")
	due := d.state().TidyDue
	if due == 0 {
		t.Fatal("first message not scheduled")
	}
	d.show("pane-claude", idle)
	d.call(rpc.Request{Op: "send", Thread: main, Text: "新的要求"})
	if d.state().TidyDue <= due {
		t.Fatal("send not scheduled")
	}
	due = d.state().TidyDue
	if out := d.lead("pane-claude", rpc.Request{Event: "remember", Text: "偏好"}); out.Error != "" || d.state().TidyDue <= due {
		t.Fatal(out, d.state())
	}
	due = d.state().TidyDue
	if err := s.store.Change(id, func(p *projects.Project) error { p.AddResult(projects.Result{N: 1, Text: "验证完毕"}); return nil }); err != nil || d.state().TidyDue <= due {
		t.Fatal(err, d.state())
	}
}

func TestTidyScanAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *projects.Store {
		t.Helper()
		store, err := projects.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := open()
	id, err := store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Change(id, func(p *projects.Project) error {
		p.Memory, p.Digest = "手写", "- 摘要"
		if _, err := p.Remember("记录"); err != nil {
			return err
		}
		p.Reports = []projects.Report{{At: 1, Items: []projects.Result{{Text: "旧的"}}}, {At: 3, Items: []projects.Result{{Text: "重试要读"}}}}
		p.TidyAt, p.TidyDue = 2, 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls int
	runner := Runner{Tidy: func(ctx context.Context, system, prompt string) (harness.TidyResult, error) {
		calls++
		if system != tidySystem || !strings.Contains(prompt, "重试要读") || strings.Contains(prompt, "旧的") {
			t.Error(prompt)
		}
		switch calls {
		case 1:
			return harness.TidyResult{Text: "这不是列表"}, nil
		case 2:
			return harness.TidyResult{}, errors.New("private diagnostic")
		default:
			return harness.TidyResult{Text: "无变化"}, nil
		}
	}}
	s := New(open(), runner)
	s.sweep()
	s.Wait()
	p := s.project(id)
	if calls != 1 || p.TidyTrouble == "" || p.TidyAt <= 3 || p.TidyDue != 3 || p.Digest != "- 摘要" || p.Memory != "手写\n- 记录" || len(p.Notes) != 1 || len(p.Tidies) != 0 || p.Rev != 1 {
		t.Fatal(calls, p)
	}
	s = New(open(), runner)
	s.sweep()
	s.Wait()
	if calls != 1 || s.snapshot().State.Projects[0].TidySince != 0 {
		t.Fatal("retry not throttled or private state leaked")
	}
	for i := 2; i <= 3; i++ {
		if out := s.call(rpc.Request{Op: "tidy", Project: id}); out.Error != "" {
			t.Fatal(out)
		}
		s.Wait()
		p = s.project(id)
		if calls != i || p.Digest != "- 摘要" || len(p.Tidies) != 0 || len(p.Notes) != 1 {
			t.Fatal(p)
		}
		if i == 2 && (p.TidyTrouble == "" || strings.Contains(p.TidyTrouble, "private") || p.TidyDue != 3) {
			t.Fatal(p)
		}
	}
	if p.TidyTrouble != "" || p.TidyDue != 0 || p.TidySince != 0 {
		t.Fatal(p)
	}
}

func TestTidyInFlight(t *testing.T) {
	s, _, id := liveServer(t)
	d := desk{T: t, s: s, project: id}
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	home, _ := s.store.Snapshot().Home()
	other, err := s.store.Create("other", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}, 1), make(chan struct{})
	s.run.Tidy = func(ctx context.Context, system, prompt string) (harness.TidyResult, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return harness.TidyResult{}, ctx.Err()
		case <-release:
		}
		return harness.TidyResult{Text: "- 归纳\n- 手写", Model: "resolved", InputTokens: 42, OutputTokens: 7, CostUSD: 0.01}, nil
	}
	t.Cleanup(func() { s.tidier.cancel(); s.Wait() })
	for _, op := range []string{"tidy", "autoTidy", "dropDigest", "undoTidy"} {
		if out := s.call(rpc.Request{Op: op, Project: home.ID}); out.Error == "" {
			t.Fatal("assistant", op)
		}
	}
	d.call(rpc.Request{Op: "autoTidy", TidyOff: true})
	d.call(rpc.Request{Op: "update", Name: "p", Memory: "- 手写"})
	d.call(rpc.Request{Op: "remember", Text: "记录"})
	before := d.state()
	if !before.TidyOff || !d.call(rpc.Request{Op: "tidy"}).State.Projects[0].Tidying {
		t.Fatal("manual tidy did not start")
	}
	<-started
	if d.state().Tidying || s.call(rpc.Request{Op: "tidy", Project: other}).Error == "" || d.try(rpc.Request{Op: "tidy"}).Error == "" {
		t.Fatal("slot not exclusive")
	}
	s.sweep()
	d.call(rpc.Request{Op: "remember", Text: "后来"})
	due := d.state().TidyDue
	release <- struct{}{}
	s.Wait()
	p := d.state()
	if s.snapshot().State.Projects[0].Tidying || p.Digest != "- 归纳" || p.Memory != "- 手写\n- 后来" || len(p.Notes) != 1 || p.TidyDue != due || due <= before.TidyDue || len(p.Tidies) != 1 || p.Rev != before.Rev+2 {
		t.Fatal(p)
	}
	r := p.Tidies[0]
	if r.Model != "resolved" || r.InputTokens != 42 || r.OutputTokens != 7 || r.CostUSD != 0.01 || len(r.Absorbed) != 1 {
		t.Fatal(r)
	}
	d.call(rpc.Request{Op: "tidy"})
	<-started
	d.call(rpc.Request{Op: "dropDigest", Text: "- 归纳"})
	release <- struct{}{}
	s.Wait()
	if p = d.state(); p.Digest != "" || p.TidyDue != due || len(p.Tidies) != 1 || len(p.Notes) != 1 {
		t.Fatal(p)
	}
	if out := d.try(rpc.Request{Op: "undoTidy", Item: r.ID}); !strings.Contains(out.Error, "改过") {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "tidy"})
	<-started
	release <- struct{}{}
	s.Wait()
	if p = d.state(); p.Digest != "" || len(p.Dropped) != 1 || len(p.Notes) != 1 {
		t.Fatal(p)
	}
}

func TestTidyHistoryAndUndo(t *testing.T) {
	s, _, id := liveServer(t)
	d := desk{T: t, s: s, project: id}
	answer := "- 第一版"
	s.run.Tidy = func(context.Context, string, string) (harness.TidyResult, error) {
		return harness.TidyResult{Text: answer}, nil
	}
	d.call(rpc.Request{Op: "tidy"})
	s.Wait()
	d.call(rpc.Request{Op: "remember", Text: "新记录"})
	answer = "- 第二版"
	d.call(rpc.Request{Op: "tidy"})
	s.Wait()
	h := s.snapshot().State.Projects[0].Tidies
	if len(h) != 2 || h[0].Before != "" || h[0].After != "" || len(h[0].Added) != 1 || h[1].Before != "- 第一版" || h[1].After != answer || len(h[1].Removed) != 1 || d.state().Tidies[0].After != "- 第一版" {
		t.Fatal(h)
	}
	if d.try(rpc.Request{Op: "undoTidy", Item: h[0].ID}).Error == "" {
		t.Fatal("undid older run")
	}
	d.call(rpc.Request{Op: "undoTidy", Item: h[1].ID})
	if p := d.state(); p.Digest != "- 第一版" || !p.Tidies[1].Undone || p.Memory != "- 新记录" || len(p.Notes) != 1 || p.TidyDue != 0 {
		t.Fatal(p)
	}
}

func TestTidyShutdown(t *testing.T) {
	s, _, id := liveServer(t)
	started := make(chan struct{})
	s.run.Tidy = func(ctx context.Context, system, prompt string) (harness.TidyResult, error) {
		close(started)
		<-ctx.Done()
		return harness.TidyResult{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	if out := s.call(rpc.Request{Op: "tidy", Project: id}); out.Error != "" {
		t.Fatal(out)
	}
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("sweep blocked")
	}
	s.Wait()
	if p := s.project(id); p.TidyTrouble != "" || p.TidyAt != 0 || len(p.Tidies) != 0 {
		t.Fatal(p)
	}
}

func TestTidyWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	store, err := projects.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Change(id, func(p *projects.Project) error { p.TidyDue = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := New(store, Runner{Tidy: func(context.Context, string, string) (harness.TidyResult, error) {
		calls++
		if calls == 1 {
			if err := os.Rename(path, path+".offline"); err != nil {
				t.Error(err)
			}
		}
		return harness.TidyResult{Text: "- 结论"}, nil
	}})
	s.sweep()
	s.Wait()
	if err := os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	s.sweep()
	s.Wait()
	if calls != 1 || s.snapshot().State.Projects[0].TidyTrouble == "" || s.project(id).TidyDue != 1 {
		t.Fatal(calls, s.project(id))
	}
	if out := s.call(rpc.Request{Op: "tidy", Project: id}); out.Error != "" {
		t.Fatal(out)
	}
	s.Wait()
	if calls != 2 || s.snapshot().State.Projects[0].TidyTrouble != "" || s.project(id).Digest != "- 结论" {
		t.Fatal(calls, s.project(id))
	}
}

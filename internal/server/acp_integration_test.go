package server

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestACPLifecycle(t *testing.T) {
	s, f, pid := liveServer(t)
	var (
		mu          sync.Mutex
		screenCalls int
		answers     []string
		tokenSeq    int
		tokens      = map[string]string{}
	)
	run := f.runner()
	origStart := run.Start
	run.Start = func(spec harness.Spec) (string, error) {
		h, err := origStart(spec)
		if err != nil {
			return "", err
		}
		if spec.Agent == "agy-acp" {
			h = "acp:" + h
			mu.Lock()
			tokenSeq++
			tokens[h] = "tok-" + string(rune('0'+tokenSeq))
			mu.Unlock()
		}
		return h, nil
	}
	run.Token = func(handle string) string {
		mu.Lock()
		defer mu.Unlock()
		return tokens[handle]
	}
	run.Answer = func(handle, item, choice, text string) error {
		mu.Lock()
		defer mu.Unlock()
		answers = append(answers, handle+":"+item+":"+choice+":"+text)
		return nil
	}
	run.Screen = func(handle string) (string, error) {
		mu.Lock()
		screenCalls++
		mu.Unlock()
		return "", errors.New("acp has no terminal")
	}
	s.run = run

	out := s.call(rpc.Request{
		Op:      "start",
		Project: pid,
		Agent:   "agy-acp",
		Title:   "ACP 任务",
		Text:    "做一件事",
	})
	if out.Error != "" || out.ID == "" {
		t.Fatalf("start agy-acp failed: %+v", out)
	}
	tid := out.ID
	th, ok := s.project(pid).Thread(tid)
	if !ok {
		t.Fatal("thread not found")
	}
	if th.Pane != "acp:pane-agy-acp" {
		t.Fatalf("unexpected pane: %q", th.Pane)
	}
	if th.ACPToken != "tok-1" {
		t.Fatalf("unexpected ACPToken: %q", th.ACPToken)
	}

	// Initial observe with no turn yet: should become idle and deliver task without Screen.
	f.set(th.Pane, harness.Observation{Session: "sess-acp-1"}, "")
	s.settle()
	if !strings.Contains(f.history(), th.Pane+":做一件事") {
		t.Fatalf("expected initial task delivered, got %q", f.history())
	}

	// Pending permission request via Observation.Ask.
	f.set(th.Pane, harness.Observation{
		Session: "sess-acp-1",
		Turn:    harness.Turn{State: "working", At: 10, Asks: true},
		Ask: &harness.Ask{
			ID:       "perm-1",
			Question: "允许写入吗？",
			Options:  []harness.Option{{Label: "允许"}, {Label: "拒绝"}},
		},
	}, "")
	s.settle()
	v := s.view(tid)
	if v.State != "needs_you" || v.Ask == nil || v.Ask.ID != "perm-1" || v.Terminal {
		t.Fatalf("unexpected view for Ask: %+v", v)
	}

	// Answer goes directly to Runner.Answer.
	ans := s.once(rpc.Request{Op: "answer", Project: pid, Thread: tid, Item: "perm-1", Choice: "0"})
	if ans.Error != "" || ans.Delivery != "sent" {
		t.Fatalf("answer failed: %+v", ans)
	}
	mu.Lock()
	if len(answers) != 1 || answers[0] != th.Pane+":perm-1:0:" {
		mu.Unlock()
		t.Fatalf("unexpected answers: %v", answers)
	}
	mu.Unlock()

	// Interrupt while working.
	f.set(th.Pane, harness.Observation{
		Session: "sess-acp-1",
		Turn:    harness.Turn{State: "working", At: 20},
	}, "")
	s.settle()
	stop := s.once(rpc.Request{Op: "stop", Project: pid, Thread: tid})
	if stop.Error != "" {
		t.Fatalf("stop failed: %+v", stop)
	}
	f.Lock()
	keys := strings.Join(f.keys, ",")
	f.Unlock()
	if !strings.Contains(keys, "interrupt "+th.Pane) {
		t.Fatalf("expected interrupt, got %q", keys)
	}

	// Simulate restart/exit: Ended: true preserves Session in t.Record.
	f.set(th.Pane, harness.Observation{Ended: true, Session: "sess-acp-1"}, "")
	s.settle()
	if got := s.view(tid).State; got != "ended" {
		t.Fatalf("expected ended state, got %q", got)
	}
	th, _ = s.project(pid).Thread(tid)
	if th.Record != "sess-acp-1" {
		t.Fatalf("expected Record sess-acp-1, got %q", th.Record)
	}

	// Revive should pass Resume: sess-acp-1 and refresh ACPToken.
	f.Lock()
	f.pages["sess-acp-1"] = []harness.Message{{Role: "user", Text: "做一件事"}}
	f.Unlock()
	rev := s.once(rpc.Request{Op: "revive", Project: pid, Thread: tid})
	if rev.Error != "" {
		t.Fatalf("revive failed: %+v", rev)
	}
	f.Lock()
	lastSpec := f.specs[len(f.specs)-1]
	f.Unlock()
	if lastSpec.Resume != "sess-acp-1" {
		t.Fatalf("expected Resume sess-acp-1, got %+v", lastSpec)
	}
	th, _ = s.project(pid).Thread(tid)
	if th.ACPToken != "tok-2" {
		t.Fatalf("expected refreshed ACPToken tok-2, got %q", th.ACPToken)
	}

	mu.Lock()
	if screenCalls != 0 {
		mu.Unlock()
		t.Fatalf("Screen should never be called for agy-acp, got %d calls", screenCalls)
	}
	mu.Unlock()
}

func TestBriefMCPDocs(t *testing.T) {
	s, _, pid := liveServer(t)
	p := s.project(pid)
	f := &projects.Feature{ID: "f1", Title: "实现功能"}

	for _, agent := range []string{"claude", "codex", "pi", "agy-acp"} {
		_, text := s.workerBrief(p, f, projects.Thread{N: 1, Agent: agent})
		if !strings.Contains(text, "memory_read") {
			t.Errorf("workerBrief(%s) missing memory_read:\n%s", agent, text)
		}
	}
	if _, text := s.workerBrief(p, f, projects.Thread{N: 1, Agent: "agy"}); strings.Contains(text, "memory_read") {
		t.Errorf("workerBrief(agy) should omit memory_read:\n%s", text)
	}

	for _, agent := range []string{"claude", "codex", "pi", "agy-acp"} {
		proj := projects.Project{
			Name:      "测试项目",
			PrimaryID: "lead-1",
			Leads:     []projects.Lead{{Thread: "lead-1"}},
			Features: []projects.Feature{{
				Threads: []projects.Thread{{ID: "lead-1", Agent: agent}},
			}},
		}
		_, text := s.leadBrief(proj)
		for _, tool := range []string{"memory_read", "memory_add", "memory_edit"} {
			if !strings.Contains(text, tool) {
				t.Errorf("leadBrief(%s) missing %s:\n%s", agent, tool, text)
			}
		}
	}

	agyProj := projects.Project{
		Name:      "测试项目",
		PrimaryID: "lead-1",
		Leads:     []projects.Lead{{Thread: "lead-1"}},
		Features: []projects.Feature{{
			Threads: []projects.Thread{{ID: "lead-1", Agent: "agy"}},
		}},
	}
	_, agyLead := s.leadBrief(agyProj)
	for _, tool := range []string{"memory_read", "memory_add", "memory_edit"} {
		if strings.Contains(agyLead, tool) {
			t.Errorf("leadBrief(agy) should omit %s:\n%s", tool, agyLead)
		}
	}
	if !strings.Contains(agyLead, "lead remember") {
		t.Errorf("leadBrief(agy) should keep lead remember:\n%s", agyLead)
	}

	_, home := s.homeBrief(projects.Project{Name: "SuperIU", Home: true})
	for _, tool := range []string{"memory_read", "memory_add", "memory_edit"} {
		if !strings.Contains(home, tool) {
			t.Errorf("homeBrief missing %s:\n%s", tool, home)
		}
	}
}

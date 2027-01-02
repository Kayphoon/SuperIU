package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func (s *Store) lead(t *testing.T, project, agent string) string {
	t.Helper()
	th, _, err := s.AddThread(project, NewThread{Thread: Thread{Agent: agent, Pane: "pane-" + agent}})
	check(t, err)
	check(t, s.setLead(project, th.ID))
	return th.ID
}

func (s *Store) setLead(project, id string) error {
	return s.Change(project, func(p *Project) error { return p.SetLead(id, true) })
}

func TestLeads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	const old = `{"Active":"old","Projects":[{"ID":"old","Root":"/old","Name":"Old","PrimaryID":"p","ProjectThreads":[{"ID":"p","Agent":"pi","Pane":"x"}],"Features":[{"ID":"f","Title":"旧需求","Status":"doing","Threads":[{"ID":"a","Agent":"pi","Pane":"y"},{"ID":"b","Agent":"pi","Pane":"z"}]}]}]}`
	check(t, os.WriteFile(path, []byte(old), 0600))
	s := openStore(t, path)
	if b, err := os.ReadFile(path + ".v1.bak"); err != nil || string(b) != old {
		t.Fatal("no backup of the old file", err)
	}
	p := s.Snapshot().Projects[0]
	if l := p.Lead(); l == nil || l.Thread != "p" || !l.Soft || p.Count != 2 || p.Features[0].Threads[1].N != 2 {
		t.Fatalf("%+v", p)
	}
	first := s.lead(t, "old", "claude")
	p = s.Snapshot().Projects[0]
	p.ProjectThreads[1].Pane = "modified"
	if s.Snapshot().Projects[0].ProjectThreads[1].Pane != "pane-claude" {
		t.Fatal("shared snapshot")
	}
	// A report that waits goes on to the next main chat. What the user wrote
	// to the old one, or what is being typed, stays there.
	check(t, s.Change("old", func(p *Project) error {
		p.AddResult(Result{Thread: "a"})
		p.Reports[0].Sent = true
		return p.ChangeThread(first, func(t *Thread) {
			t.Queue = []Outgoing{{ID: p.Reports[0].ID, Text: "report", State: "queued"}, {ID: "mine", Text: "text", State: "queued"}, {ID: p.Reports[0].ID, Text: "report", State: "uncertain"}}
		})
	}))
	second := s.lead(t, "old", "agy")
	p = s.Snapshot().Projects[0]
	a, _ := p.Thread(first)
	b, _ := p.Thread(second)
	if len(a.Queue) != 2 || len(b.Queue) != 1 || b.Queue[0].Text != "report" || p.PrimaryID != second || len(p.Leads) != 3 {
		t.Fatal(a.Queue, b.Queue, p.Leads)
	}
	other, err := s.Create("Other", t.TempDir())
	check(t, err)
	if s.setLead(other, first) == nil || s.setLead("old", "") == nil {
		t.Fatal("accepted unrelated thread")
	}
	check(t, s.setLead("old", "a"))
	check(t, s.setLead("old", first))
	got, _ := json.Marshal(openStore(t, path).Snapshot())
	want, _ := json.Marshal(s.Snapshot())
	if string(got) != string(want) || s.Snapshot().Projects[0].PrimaryID != first {
		t.Fatal("lost history")
	}
}

func TestThreads(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "projects.json"))
	p, err := s.Create("P", t.TempDir())
	check(t, err)
	n := NewThread{Title: "登录", Notes: "限流", Thread: Thread{Agent: "codex", Request: "r1"}}
	one, existed, err := s.AddThread(p, n)
	check(t, err)
	again, twice, err := s.AddThread(p, n)
	check(t, err)
	if existed || !twice || again.ID != one.ID || one.N != 1 {
		t.Fatal(one, again, twice)
	}
	if _, _, err := s.AddThread(p, NewThread{Title: " 登录 "}); err == nil {
		t.Fatal("duplicate title")
	}
	two, _, err := s.AddThread(p, NewThread{Feature: s.Snapshot().Projects[0].Features[0].ID, Thread: Thread{Agent: "pi", Request: "r2"}})
	check(t, err)
	check(t, s.DropThread(p, two.ID))
	if f := s.Snapshot().Projects[0].Features; len(f) != 1 || len(f[0].Threads) != 1 {
		t.Fatal("dropped more than the thread", f)
	}
	check(t, s.DropThread(p, one.ID))
	if f := s.Snapshot().Projects[0].Features; len(f) != 0 {
		t.Fatal("task of a thread that never started stayed", f)
	}
	three, _, err := s.AddThread(p, n)
	check(t, err)
	if three.N != 3 {
		t.Fatal("number given out twice", three.N)
	}
}

func TestMemory(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "projects.json"))
	id, err := s.Create("P", t.TempDir())
	check(t, err)
	check(t, s.Update(id, 0, "P", "", "手写的\n", ""))
	var a, b Note
	check(t, s.Change(id, func(p *Project) error {
		a, _ = p.Remember("  接口超时\n一律 5 秒 ")
		b, _ = p.Remember("用 pnpm")
		if n, err := p.Remember("用 pnpm"); err != nil || n.ID != "" {
			t.Error("remembered twice")
		}
		if _, err := p.Remember(" "); err == nil {
			t.Error("empty note")
		}
		return nil
	}))
	p := s.Snapshot().Projects[0]
	if p.Memory != "手写的\n- 接口超时 一律 5 秒\n- 用 pnpm" || p.Rev != 3 {
		t.Fatalf("%q %d", p.Memory, p.Rev)
	}
	if err := s.Update(id, 1, "P", "", "表单里的旧内容", ""); err != ErrConflict {
		t.Fatal("overwrote a new note", err)
	}
	check(t, s.Change(id, func(p *Project) error { return p.Forget(a.ID) }))
	check(t, s.Update(id, 4, "P", "", "手写的", DefaultDispatch))
	p = s.Snapshot().Projects[0]
	if p.Memory != "手写的" || len(p.Notes) != 0 || p.Dispatch != "" || p.Rules() != DefaultDispatch {
		t.Fatalf("%+v", p)
	}
	if s.Change(id, func(p *Project) error { return p.Forget(b.ID) }) == nil {
		t.Fatal("took back a line that is gone")
	}
}

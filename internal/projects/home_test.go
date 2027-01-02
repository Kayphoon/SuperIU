package projects

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestEnsureHome(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	const old = `{"Version":2,"Active":"b","Projects":[{"ID":"a","Name":"A"},{"ID":"b","Name":"B","PrimaryID":"x","Leads":[{"Thread":"x","Briefed":true}]}]}`
	check(t, os.WriteFile(path, []byte(old), 0600))
	s := openStore(t, path)
	before := s.Snapshot()
	if _, ok := before.Home(); ok || before.Version != stateVersion || !before.Projects[1].Lead().Briefed {
		t.Fatal(before)
	}
	check(t, s.EnsureHome())
	got := s.Snapshot()
	home, ok := got.Home()
	root := filepath.Join(filepath.Dir(path), "assistant")
	if !ok || home.ID == "" || home.Root != root || home.Name != "SuperIU 助手" ||
		got.Active != "b" || len(got.Projects) != 3 || !reflect.DeepEqual(got.Projects[:2], before.Projects) {
		t.Fatal(got)
	}
	check(t, os.Remove(root))
	reopened := openStore(t, path)
	check(t, reopened.EnsureHome())
	check(t, s.EnsureHome())
	info, err := os.Stat(root)
	check(t, err)
	if !info.IsDir() || info.Mode().Perm() != 0700 || !reflect.DeepEqual(got, s.Snapshot()) {
		t.Fatal(info, s.Snapshot())
	}
	data, err := os.ReadFile(path + ".v2.bak")
	check(t, err)
	if string(data) != old {
		t.Fatal(string(data))
	}
}

func TestHomeOperations(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "projects.json"))
	check(t, s.EnsureHome())
	home, ok := s.Snapshot().Home()
	if !ok || s.Snapshot().Active != "" {
		t.Fatal(s.Snapshot())
	}
	id := home.ID
	a, err := s.Create(home.Name, t.TempDir())
	check(t, err)
	if s.Snapshot().Active != a {
		t.Fatal(s.Snapshot())
	}
	check(t, s.Update(a, 0, home.Name, "", "", ""))
	check(t, s.Update(id, 0, "different", "instructions", "memory", "dispatch"))
	s.lead(t, id, "claude")
	check(t, s.EnsureHome())
	home, _ = s.Snapshot().Home()
	if home.Name != "SuperIU 助手" || home.Rev != 1 || home.Instructions != "instructions" ||
		home.Memory != "memory" || home.Dispatch != "dispatch" || home.PrimaryID == "" {
		t.Fatal(home)
	}
	before := s.Snapshot()
	if s.Select(id) == nil || s.Archive(id, true) == nil || s.Archive(id, false) == nil ||
		s.Pin(id, true) == nil || s.SetStatus(id, "f", "doing") == nil {
		t.Fatal("accepted forbidden operation")
	}
	if _, err := s.AddFeature(id, "task", "", ""); err == nil {
		t.Fatal("added a task to the assistant")
	}
	for _, n := range []NewThread{{Title: "task"}, {Feature: "f"}, {Title: " "}} {
		if _, _, err := s.AddThread(id, n); err == nil {
			t.Fatal("started a worker", n)
		}
	}
	if !reflect.DeepEqual(before, s.Snapshot()) {
		t.Fatal(s.Snapshot())
	}
	b, err := s.Create("B", t.TempDir())
	check(t, err)
	check(t, s.Archive(b, true))
	if s.Snapshot().Active != a {
		t.Fatal(s.Snapshot())
	}
	check(t, s.Archive(a, true))
	if s.Snapshot().Active != "" {
		t.Fatal(s.Snapshot())
	}
}

func TestPinAndArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	s := openStore(t, path)
	check(t, s.EnsureHome())
	_, err := s.Create("A", t.TempDir())
	check(t, err)
	id, err := s.Create("B", t.TempDir())
	check(t, err)
	lead := s.lead(t, id, "claude")
	before := s.Snapshot()
	for _, pinned := range []bool{true, false, true} {
		check(t, s.Pin(id, pinned))
		before.Projects[2].Pinned = pinned
		if got := openStore(t, path).Snapshot(); !reflect.DeepEqual(before, got) {
			t.Fatal(got)
		}
	}
	check(t, s.Change(id, func(p *Project) error {
		p.AddAsk(Ask{ID: "request"})
		return p.ChangeThread(lead, func(t *Thread) {
			t.Queue = []Outgoing{{ID: "request", Text: "relay", State: "queued"}, {ID: "user", Text: "mine", State: "queued"}}
		})
	}))
	check(t, s.Archive(id, true))
	if s.Pin(id, true) == nil {
		t.Fatal("pinned archived project")
	}
	check(t, s.Archive(id, false))
	state := openStore(t, path).Snapshot()
	home, _ := state.Home()
	p := state.Projects[2]
	th, _ := p.Thread(lead)
	if p.Pinned || !p.Asks[0].Done || len(home.Reports) != 0 || len(th.Queue) != 1 || th.Queue[0].ID != "user" {
		t.Fatal(state)
	}
}

func TestAskHistoryAndHandover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	s := openStore(t, path)
	id, err := s.Create("A", t.TempDir())
	check(t, err)
	first := s.lead(t, id, "claude")
	check(t, s.Change(id, func(p *Project) error {
		for i := range 101 {
			p.AddAsk(Ask{ID: fmt.Sprint(i), Text: "text", Done: i < 100})
		}
		return p.ChangeThread(first, func(t *Thread) {
			t.Queue = []Outgoing{{ID: "100", Text: "message", State: "queued"}, {ID: "x", Text: "user", State: "queued"}}
		})
	}))
	second := s.lead(t, id, "codex")
	p := s.Snapshot().Projects[0]
	old, _ := p.Thread(first)
	next, _ := p.Thread(second)
	if len(p.Asks) != 100 || p.Ask("0") != nil || p.Asks[0].ID != "1" || p.Ask("100").Done ||
		len(old.Queue) != 1 || old.Queue[0].ID != "x" || len(next.Queue) != 1 || next.Queue[0].ID != "100" {
		t.Fatal(p)
	}
	p.Ask("100").Text = "modified"
	if s.Snapshot().Projects[0].Asks[99].Text != "text" {
		t.Fatal("shared ask history")
	}
}

func TestChangeWithHome(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	s := openStore(t, path)
	id, err := s.Create("A", t.TempDir())
	check(t, err)
	check(t, s.Change(id, func(p *Project) error {
		p.AddAsk(Ask{ID: "one"})
		return nil
	}))
	finish := func(p, home *Project) error {
		p.Ask("one").Done = true
		home.AddResult(Result{Project: p.ID, Title: p.Name, State: "done"})
		return nil
	}
	if s.ChangeWithHome(id, finish) == nil {
		t.Fatal("lost answer without assistant")
	}
	check(t, s.EnsureHome())
	before := s.Snapshot()
	stop := errors.New("failed")
	if err := s.ChangeWithHome(id, func(p, home *Project) error {
		finish(p, home)
		return stop
	}); err != stop || !reflect.DeepEqual(before, openStore(t, path).Snapshot()) {
		t.Fatal(err, s.Snapshot())
	}
	check(t, s.ChangeWithHome(id, finish))
	got := openStore(t, path).Snapshot()
	home, _ := got.Home()
	if !got.Projects[0].Asks[0].Done || len(home.Reports) != 1 || home.Reports[0].Items[0].Project != id {
		t.Fatal(got)
	}
}

package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	check(t, err)
	return s
}

func TestBoard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	s := openStore(t, path)
	a, err := s.Create(" A ", t.TempDir())
	check(t, err)
	b, err := s.Create("B", t.TempDir())
	check(t, err)
	if a == "" || b == a || b == "" || s.Snapshot().Active != b {
		t.Fatal(s.Snapshot())
	}
	check(t, s.Select(a))
	check(t, s.Update(a, 0, "Alpha", "instructions", "memory", ""))
	f, err := s.AddFeature(a, " Task ", "notes", "")
	check(t, err)
	_, err = s.AddFeature(b, "Task", "", "")
	check(t, err)
	if got := s.Snapshot().Projects[0].Features[0]; got.Title != "Task" || got.Status != "todo" {
		t.Fatal(got)
	}
	for i, agent := range []string{"claude", "agy", "codex", "pi"} {
		th, _, err := s.AddThread(a, NewThread{Feature: f, Thread: Thread{Agent: agent, Pane: fmt.Sprint(i)}})
		check(t, err)
		if th.ID == "" || th.N != i+1 {
			t.Fatal("empty thread ID")
		}
	}
	for _, status := range []string{"todo", "doing", "review", "done"} {
		check(t, s.SetStatus(a, f, status))
	}
	check(t, s.UpdateFeature(a, f, 0, "Next", "updated"))
	copy := s.Snapshot()
	copy.Projects[0].Name = "changed"
	copy.Projects[0].Features[0].Title = "changed"
	copy.Projects[0].Features[0].Threads[0].Agent = "changed"
	got := openStore(t, path).Snapshot()
	p := got.Projects[0]
	feature := p.Features[0]
	if !reflect.DeepEqual(got, s.Snapshot()) || got.Active != a || p.Name != "Alpha" || p.Instructions != "instructions" || p.Memory != "memory" || feature.Status != "done" || feature.Notes != "updated" || len(feature.Threads) != 4 || len(got.Projects[1].Features[0].Threads) != 0 {
		t.Fatalf("unexpected state: %+v", got)
	}
	info, err := os.Stat(path)
	check(t, err)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	check(t, s.Archive(a, true))
	if s.Snapshot().Active != b || s.Select(a) == nil {
		t.Fatal("archived project selectable or wrong fallback")
	}
	check(t, s.Archive(b, true))
	if openStore(t, path).Snapshot().Active != "" {
		t.Fatal("all projects archived")
	}
	check(t, s.Archive(a, false))
	check(t, s.Select(a))
}

func TestRejectedChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := openStore(t, path)
	root := t.TempDir()
	a, err := s.Create("A", root)
	check(t, err)
	b, err := s.Create("B", t.TempDir())
	check(t, err)
	f, err := s.AddFeature(a, "task", "", "")
	check(t, err)
	before := s.Snapshot()
	reject := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("invalid operation accepted")
		}
	}
	for _, dir := range []string{"", ".", path, path + ".missing", root} {
		_, err := s.Create("C", dir)
		reject(err)
	}
	for _, name := range []string{" \t", " a "} {
		_, err := s.Create(name, t.TempDir())
		reject(err)
		reject(s.Update(b, 0, name, "", "", ""))
	}
	for _, title := range []string{"\n", " Task "} {
		_, err := s.AddFeature(a, title, "", "")
		reject(err)
	}
	reject(s.Select(""))
	reject(s.Archive("missing", true))
	reject(s.UpdateFeature(b, f, 0, "other", ""))
	reject(s.UpdateFeature(a, f, 0, " ", ""))
	reject(s.UpdateFeature(a, f, 1, "valid", ""))
	reject(s.SetStatus(a, f, "invalid"))
	_, _, err = s.AddThread(b, NewThread{Feature: f, Thread: Thread{Agent: "pi"}})
	reject(err)
	if !reflect.DeepEqual(before, s.Snapshot()) || !reflect.DeepEqual(before, openStore(t, path).Snapshot()) {
		t.Fatal("failed change modified state")
	}
}

func TestConcurrentStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	stores := []*Store{openStore(t, path), openStore(t, path)}
	id, err := stores[0].Create("test", t.TempDir())
	check(t, err)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			s := stores[i%2]
			if _, err := s.AddFeature(id, fmt.Sprint(i), "", ""); err != nil {
				t.Error(err)
			}
			s.Snapshot()
		})
	}
	wg.Wait()
	if got := len(openStore(t, path).Snapshot().Projects[0].Features); got != 20 {
		t.Fatalf("retained %d of 20 features", got)
	}
}

func TestCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	s := openStore(t, path)
	check(t, os.WriteFile(path, []byte("{"), 0600))
	if _, err := Open(path); err == nil {
		t.Fatal("opened corrupt file")
	}
	if _, err := s.Create("A", t.TempDir()); err == nil {
		t.Fatal("overwrote corrupt file")
	}
	data, err := os.ReadFile(path)
	check(t, err)
	if string(data) != "{" {
		t.Fatal(string(data))
	}
}

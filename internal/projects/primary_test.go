package projects

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPrimaryHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	check(t, os.WriteFile(path, []byte(`{"Active":"old","Projects":[{"ID":"old","Root":"/old","Name":"Old","Features":[]}]}`), 0600))
	s := openStore(t, path)
	first, err := s.AddPrimary("old", "claude", "one")
	check(t, err)
	p := s.Snapshot().Projects[0]
	if p.PrimaryID != first || len(p.Features) != 0 || len(p.ProjectThreads) != 1 {
		t.Fatal(p)
	}
	p.ProjectThreads[0].Pane = "modified"
	if s.Snapshot().Projects[0].ProjectThreads[0].Pane != "one" {
		t.Fatal("shared snapshot")
	}
	second, err := s.AddPrimary("old", "agy", "two")
	check(t, err)
	fid, err := s.AddFeature("old", "需求", "")
	check(t, err)
	task, err := s.AddThread("old", fid, "codex", "three")
	check(t, err)
	other, err := s.Create("Other", t.TempDir())
	check(t, err)
	if s.SetPrimary(other, first) == nil || s.SetPrimary(other, task) == nil || s.SetPrimary("old", "") == nil {
		t.Fatal("accepted unrelated thread")
	}
	for _, bad := range [][2]string{{"unknown", "pane"}, {"pi", " "}} {
		if _, err := s.AddPrimary("old", bad[0], bad[1]); err == nil {
			t.Fatal(bad)
		}
	}
	if s.Snapshot().Projects[0].PrimaryID != second {
		t.Fatal("primary changed")
	}
	check(t, s.SetPrimary("old", task))
	check(t, s.Archive("old", true))
	check(t, s.Archive("old", false))
	state := openStore(t, path).Snapshot()
	p = state.Projects[0]
	if state.Active != "old" || p.PrimaryID != task || len(p.ProjectThreads) != 2 || len(p.Features[0].Threads) != 1 || state.Projects[1].PrimaryID != "" {
		t.Fatal(state)
	}
	if got, ok := p.Thread(task); !ok || !reflect.DeepEqual(got, p.Features[0].Threads[0]) {
		t.Fatal(got)
	}
	check(t, s.SetPrimary("old", first))
	if openStore(t, path).Snapshot().Projects[0].PrimaryID != first {
		t.Fatal("lost history")
	}
}

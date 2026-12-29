package projects

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgressUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	const old = `{"Version":3,"Projects":[{"ID":"p","Count":1,"Features":[{"ID":"f","Threads":[{"ID":"worker","N":1,"Parent":"lead"}]}]}]}`
	check(t, os.WriteFile(path, []byte(old), 0600))
	s := openStore(t, path)
	legacy, ok := s.Snapshot().Projects[0].Thread("worker")
	if !ok || legacy.Batch != "" || legacy.Progress != nil || legacy.Parent != "lead" {
		t.Fatal(legacy)
	}
	check(t, s.ChangeThread("worker", func(th *Thread) error {
		th.Progress = &Progress{Line: "结束", Steps: []string{"检查"}, Done: 1}
		return nil
	}))
	changed, _ := openStore(t, path).Snapshot().Projects[0].Thread("worker")
	if changed.Batch != "" || changed.Progress == nil || changed.Progress.Done != 1 || changed.Progress.Steps[0] != "检查" {
		t.Fatal(changed)
	}
	backup, err := os.ReadFile(path + ".v3.bak")
	if err != nil || string(backup) != old {
		t.Fatal(err, string(backup))
	}
}

package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestContextPersistence(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	state := filepath.Join(t.TempDir(), "projects.json")
	old := fmt.Sprintf(`{"Version":3,"Projects":[{"ID":"a","Name":"A","Root":%q,"Memory":"- legacy","Notes":[{"ID":"n","Text":"legacy"}]}]}`, root)
	check(t, os.WriteFile(state, []byte(old), 0600))
	s := openStore(t, state)
	data, err := os.ReadFile(state + ".v3.bak")
	check(t, err)
	if string(data) != old || s.Snapshot().Version != 4 {
		t.Fatal("old data not backed up")
	}
	file := filepath.Join(root, "说明 文档.md")
	check(t, os.WriteFile(file, []byte("unchanged"), 0600))
	check(t, s.Change("a", func(p *Project) error {
		if err := p.Forget("n"); err != nil {
			return err
		}
		return p.AddFiles([]string{file}, true)
	}))
	check(t, s.Update("a", 1, "renamed", "guide", "旧约定", "rules"))
	check(t, s.Change("a", func(p *Project) error {
		_, err := p.EditMemory("thread", "旧", "新")
		return err
	}))
	p := openStore(t, state).Snapshot().Projects[0]
	if !slices.Equal(p.Files, []ContextFile{{Path: filepath.Base(file), Pinned: true}}) || p.Memory != "新约定" || p.Notes[0].Thread != "thread" || p.Rev != 3 {
		t.Fatal(p)
	}
	p.Files[0].Path, p.Notes[0].Text = "bad", "bad"
	if got := s.Snapshot().Projects[0]; got.Files[0].Path != filepath.Base(file) || got.Notes[0].Text != "新" {
		t.Fatal("shared snapshot", got)
	}
	check(t, s.Change("a", func(p *Project) error {
		if err := p.Forget(p.Notes[0].ID); err != nil {
			return err
		}
		return p.RemoveFile(file)
	}))
	data, err = os.ReadFile(file)
	check(t, err)
	if got := openStore(t, state).Snapshot().Projects[0]; string(data) != "unchanged" || len(got.Files) != 0 || got.Memory != "旧约定" {
		t.Fatal(got)
	}
}

func TestContextFileBoundaries(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	root := filepath.Join(base, "project")
	outside := root + "2"
	for _, dir := range []string{root, outside} {
		check(t, os.Mkdir(dir, 0700))
		check(t, os.WriteFile(filepath.Join(dir, "f"), nil, 0600))
	}
	check(t, os.Symlink(outside, filepath.Join(root, "dir")))
	check(t, os.Symlink(filepath.Join(outside, "f"), filepath.Join(root, "out")))
	check(t, os.Symlink("f", filepath.Join(root, "alias")))
	p := Project{Root: root}
	for _, paths := range [][]string{nil, {""}, {" "}, {"."}, {root}, {"../project2/f"}, {"dir/../f"}, {outside + "/f"}, {"dir/f"}, {"alias"}, {"out"}, {"f/"}, {"n\n"}, {"f", "missing"}, {"f", "./f"}, {"f", filepath.Join(root, "f")}} {
		if err := p.AddFiles(paths, false); err == nil || len(p.Files) != 0 {
			t.Fatal(paths, err, p.Files)
		}
	}
	check(t, p.AddFiles([]string{"./f"}, true))
	if p.AddFiles([]string{"f"}, false) == nil || !p.Files[0].Pinned || p.PinFile("../f", false) == nil || p.RemoveFile("missing") == nil {
		t.Fatal(p.Files)
	}
	check(t, os.Rename(root, root+".old"))
	check(t, os.Symlink(outside, root))
	if p.PinFile("f", true) == nil || len(p.AvailableFiles()) != 0 {
		t.Fatal("followed replaced project root")
	}
	check(t, p.RemoveFile("f"))
	p.Root = root + ".old"
	check(t, p.AddFiles([]string{"f"}, true))
	check(t, os.Rename(filepath.Join(p.Root, "f"), filepath.Join(p.Root, "moved")))
	if p.PinFile("f", true) == nil || len(p.AvailableFiles()) != 0 {
		t.Fatal("accepted a missing file")
	}
	check(t, p.PinFile("f", false))
	check(t, p.RemoveFile("f"))
	if p.Rev != 0 || len(p.Files) != 0 {
		t.Fatal(p)
	}
}

func TestContextEditAndUndo(t *testing.T) {
	p := Project{Memory: "前言 aaa\n值=5，值=6"}
	before := p
	for _, pair := range [][2]string{{"", "x"}, {"值", "x"}, {"aa", "x"}, {"missing", "x"}, {"前言", "前言"}, {"前言", ""}} {
		if _, err := p.EditMemory("x", pair[0], pair[1]); err == nil || !reflect.DeepEqual(before, p) {
			t.Fatal(pair, p)
		}
	}
	a, err := p.EditMemory("worker", "值=5", "值=6")
	check(t, err)
	b, err := p.EditMemory("lead", "前言 ", "团队约定 ")
	check(t, err)
	c, err := p.RememberFrom("worker", "另外一条")
	check(t, err)
	if p.Memory != "团队约定 aaa\n值=6，值=6\n- 另外一条" || p.Rev != 3 || a.Thread != "worker" || b.Thread != "lead" || c.Thread != "worker" {
		t.Fatal(p)
	}
	check(t, p.Forget(a.ID))
	check(t, p.Forget(b.ID))
	check(t, p.Forget(c.ID))
	if p.Memory != before.Memory || p.Rev != 6 || len(p.Notes) != 0 {
		t.Fatal(p)
	}
	n, err := p.RememberFrom("worker", "命令")
	check(t, err)
	edit, err := p.EditMemory("lead", "命令", "指令")
	check(t, err)
	if p.Forget(n.ID) == nil {
		t.Fatal("stale note removed the edit")
	}
	check(t, p.UpdateContext(p.Rev, "i", "用户的新指令"))
	if p.Forget(edit.ID) == nil || p.Memory != "用户的新指令" {
		t.Fatal("stale edit overwrote user content")
	}
}

func TestContextConcurrentChanges(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "state.json"))
	id, err := s.Create("context", t.TempDir())
	check(t, err)
	root := s.Snapshot().Projects[0].Root
	var wg sync.WaitGroup
	for i := range 12 {
		name := fmt.Sprintf("file-%02d", i)
		check(t, os.WriteFile(filepath.Join(root, name), nil, 0600))
		wg.Go(func() {
			if err := s.Change(id, func(p *Project) error { return p.AddFiles([]string{name}, true) }); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := s.Change(id, func(p *Project) error { _, err := p.RememberFrom(name, name); return err }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p := s.Snapshot().Projects[0]
	if p.Rev != 12 || len(p.Files) != 12 || len(p.Notes) != 12 || strings.Count(p.Memory, "- file-") != 12 {
		t.Fatal(p)
	}
}

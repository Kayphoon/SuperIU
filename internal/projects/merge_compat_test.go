package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Context-panel exact edits and MCP line edits share one Note model and byte
// offsets. Undoing them in mixed order must keep both memories intact.
func TestMergedMemoryToolsCoexist(t *testing.T) {
	p := Project{Memory: "手写", Digest: "- 摘要"}
	a, err := p.RememberFrom("main", "规则")
	check(t, err)
	b, err := p.RememberFrom("worker", "补充")
	check(t, err)
	e, err := p.EditMemory("main", "手写", "用户手写")
	check(t, err)
	m, err := p.MemoryEdit("规则", "规则改")
	check(t, err)
	if a.ID == m.ID {
		t.Fatal("MCP edit should replace the old agent note")
	}
	d, err := p.MemoryEdit("摘要", "摘要改")
	check(t, err)
	if !d.Digest || p.Digest != "- 摘要改" {
		t.Fatal(d, p.Digest)
	}
	if p.Memory != "用户手写\n- 规则改\n- 补充" {
		t.Fatalf("memory after mixed edits = %q", p.Memory)
	}
	for _, n := range []Note{e, m, b, d} {
		check(t, p.Forget(n.ID))
	}
	if p.Memory != "手写\n- 规则" || p.Digest != "- 摘要" || len(p.Notes) != 0 || len(p.Dropped) != 0 {
		t.Fatalf("after mixed undo: memory=%q digest=%q notes=%+v dropped=%v", p.Memory, p.Digest, p.Notes, p.Dropped)
	}
}

// A tidy run removing an appended line must not invalidate the byte offset
// of an independent context edit below it.
func TestMergedTidyKeepsContextEditUndo(t *testing.T) {
	p := Project{Memory: "头\n- 记录\n尾", Notes: []Note{{ID: "n1", Text: "记录"}}}
	e, err := p.EditMemory("main", "尾", "尾巴")
	check(t, err)
	start := p
	n1 := p.Notes[0]
	if !p.ApplyTidy(start, Tidy{ID: "t1", At: 10, After: "- 记录", Absorbed: []Note{n1}}) {
		t.Fatal("ApplyTidy failed")
	}
	if p.Memory != "头\n尾巴" || p.Digest != "- 记录" {
		t.Fatalf("after tidy: memory=%q digest=%q notes=%+v", p.Memory, p.Digest, p.Notes)
	}
	check(t, p.Forget(e.ID))
	if p.Memory != "头\n尾" {
		t.Fatalf("edit undo after tidy = %q", p.Memory)
	}
}

// A state written by either pre-merge branch has Version 4 but only one of
// the two field sets. Opening it must still back it up and keep both sets.
func TestVersion4BackupKeepsMergedFields(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	path := filepath.Join(t.TempDir(), "projects.json")
	old := fmt.Sprintf(`{"Version":4,"Projects":[{"ID":"p","Name":"A","Root":%q,"Memory":"- 手写","Digest":"- 摘要","Files":[{"Path":"a.md","Pinned":true}],"Notes":[{"ID":"n","Text":"记录","Old":"旧","Offset":1,"Join":"native"}],"ProjectThreads":[{"ID":"w","Progress":{"Line":"做","Steps":["一"],"Done":1}}]}]}`, root)
	check(t, os.WriteFile(path, []byte(old), 0600))
	s := openStore(t, path)
	got := s.Snapshot()
	if got.Version != stateVersion || len(got.Projects) != 1 {
		t.Fatal(got)
	}
	p := got.Projects[0]
	if p.Digest != "- 摘要" || len(p.Files) != 1 || p.Files[0].Path != "a.md" || len(p.Notes) != 1 || p.Notes[0].Join != joinNative {
		t.Fatalf("v4 fields lost on open: %+v", p)
	}
	if th, ok := p.Thread("w"); !ok || th.Progress == nil || th.Progress.Done != 1 || th.Progress.Steps[0] != "一" {
		t.Fatalf("v4 progress lost on open: %+v", th)
	}
	backup, err := os.ReadFile(path + ".v4.bak")
	check(t, err)
	if string(backup) != old {
		t.Fatal("v4 data not backed up verbatim")
	}
	check(t, s.Change("p", func(p *Project) error { return p.PinFile("a.md", false) }))
	reopened := openStore(t, path).Snapshot().Projects[0]
	if reopened.Digest != "- 摘要" || len(reopened.Files) != 1 || reopened.Files[0].Pinned || reopened.Notes[0].Old != "旧" {
		t.Fatalf("fields lost after write: %+v", reopened)
	}
	if th, ok := reopened.Thread("w"); !ok || th.Progress == nil || th.Progress.Line != "做" {
		t.Fatalf("progress lost after write: %+v", th)
	}
}

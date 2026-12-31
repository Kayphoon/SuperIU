package projects

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTidyUpgradeAndEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	const old = `{"Version":3,"Active":"p","Projects":[{"ID":"p","Name":"A","Memory":"手写"}]}`
	check(t, os.WriteFile(path, []byte(old), 0600))
	s := openStore(t, path)
	if s.Snapshot().Version != stateVersion {
		t.Fatal(s.Snapshot())
	}
	b, err := os.ReadFile(path + ".v3.bak")
	check(t, err)
	if string(b) != old {
		t.Fatal(string(b))
	}
	check(t, s.Change("p", func(p *Project) error {
		p.AddResult(Result{Thread: "t", Text: "完成"})
		first := p.TidyDue
		_, err := p.Remember("新规则")
		if first == 0 || p.TidyDue <= first {
			t.Fatal(first, p.TidyDue)
		}
		return err
	}))
	due := s.Snapshot().Projects[0].TidyDue
	if p := openStore(t, path).Snapshot().Projects[0]; p.TidyDue != due || p.TidyDue == 0 {
		t.Fatal(p)
	}
	home := Project{Home: true}
	home.AddResult(Result{Project: "p"})
	_, err = home.Remember("助手的记忆")
	check(t, err)
	if home.TidyDue != 0 {
		t.Fatal(home)
	}
}

func TestTidyMemoryAndUndo(t *testing.T) {
	const handwritten = "项目说明\n\n- 手写规则\n  缩进"
	p := Project{Memory: handwritten, Digest: "- 旧规则\n- 保留", TidyTrouble: "上次失败", TidySince: 1}
	a, err := p.Remember("新规则")
	check(t, err)
	b, err := p.Remember("另一条")
	check(t, err)
	hand, notes := p.TidyMemory()
	if hand != handwritten || !slices.Equal(notes, []Note{a, b}) {
		t.Fatal(hand, notes)
	}
	start := p
	p.MarkTidyDue(start.TidyDue)
	due := p.TidyDue
	run := Tidy{At: 9, Model: "test", InputTokens: 21, OutputTokens: 5, CostUSD: 0.01, Absorbed: notes[:1],
		After: "- 保留\n- 手写规则\n- 项目说明\n- 新规则\n- 新规则"}
	if !p.ApplyTidy(start, run) {
		t.Fatal("rejected valid run")
	}
	if p.Digest != "- 保留\n- 新规则" || p.Memory != handwritten+"\n- 另一条" || !slices.Equal(p.Notes, []Note{b}) ||
		p.Rev != 3 || p.TidyDue != due || len(p.Tidies) != 1 || p.TidyAt != 9 || p.TidySince != 0 || p.TidyTrouble != "" {
		t.Fatal(p)
	}
	h := p.Tidies[0]
	if h.ID == "" || h.At != 9 || h.Model != "test" || h.InputTokens != 21 || h.OutputTokens != 5 || h.CostUSD != 0.01 ||
		h.Before != start.Digest || h.After != p.Digest || !slices.Equal(h.Added, []string{"- 新规则"}) ||
		!slices.Equal(h.Removed, []string{"- 旧规则"}) || !slices.Equal(h.Absorbed, []Note{a}) {
		t.Fatal(h)
	}
	if !p.ApplyTidy(p, Tidy{At: 10, After: p.Digest}) || len(p.Tidies) != 1 || p.TidyDue != 0 || p.TidyAt != 10 {
		t.Fatal(p)
	}
	if !p.ApplyTidy(p, Tidy{At: 11, After: "- 改版"}) || len(p.Tidies) != 2 || p.Rev != 3 {
		t.Fatal(p)
	}
	if p.UndoTidy(h.ID) == nil {
		t.Fatal("undid out of order")
	}
	check(t, p.UndoTidy(p.Tidies[1].ID))
	p.MarkTidyDue(12)
	check(t, p.UndoTidy(h.ID))
	if p.Digest != start.Digest || p.Memory != handwritten+"\n- 另一条\n- 新规则" || !slices.Equal(p.Notes, []Note{b, a}) ||
		!p.Tidies[0].Undone || !p.Tidies[1].Undone || p.Rev != 4 || p.TidyDue != 0 || p.UndoTidy(h.ID) == nil {
		t.Fatal(p)
	}
}

func TestTidyConflictsAndDrop(t *testing.T) {
	p := Project{Memory: "手写", Digest: "- 旧"}
	a, err := p.Remember("一条")
	check(t, err)
	if !p.ApplyTidy(p, Tidy{At: 1, After: "- 旧\n- 删掉"}) {
		t.Fatal(p)
	}
	p.MarkTidyDue(10)
	start := p
	start.Notes = slices.Clone(p.Notes)
	if p.DropDigest("删掉") == nil {
		t.Fatal("accepted a partial line")
	}
	check(t, p.DropDigest("- 删掉"))
	if err := p.UndoTidy(p.Tidies[0].ID); err == nil || !strings.Contains(err.Error(), "已改过") {
		t.Fatal(err)
	}
	run := Tidy{At: 11, After: "- 删掉\n- 新", Absorbed: []Note{a}}
	if p.ApplyTidy(start, run) || p.Digest != "- 旧" || p.TidyDue != 10 || p.TidyAt != 1 || len(p.Notes) != 1 {
		t.Fatal(p)
	}
	if !p.ApplyTidy(p, Tidy{At: 12, After: "- 手写\n- 删掉", Absorbed: []Note{a}}) || p.Digest != "- 旧" || len(p.Notes) != 1 || len(p.Tidies) != 1 {
		t.Fatal(p)
	}
	p.MarkTidyDue(14)
	start = p
	p.Memory = "手写\n- 一条（改写）"
	if hand, notes := p.TidyMemory(); hand != p.Memory || len(notes) != 0 {
		t.Fatal(hand, notes)
	}
	if p.ApplyTidy(start, run) || p.TidyDue != 14 || p.Memory != "手写\n- 一条（改写）" {
		t.Fatal(p)
	}
	run.Absorbed = nil
	if !p.ApplyTidy(p, run) || p.Digest != "- 新" || p.Memory != "手写\n- 一条（改写）" {
		t.Fatal(p)
	}
}

func TestTidyHistorySnapshot(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "projects.json"))
	id, err := s.Create("p", t.TempDir())
	check(t, err)
	check(t, s.Change(id, func(p *Project) error {
		for i := range 51 {
			line := fmt.Sprintf("- 删 %d", i)
			p.Digest = line
			if err := p.DropDigest(line); err != nil {
				return err
			}
		}
		for i := range 11 {
			n, err := p.Remember(fmt.Sprintf("记 %d", i))
			if err != nil {
				return err
			}
			if !p.ApplyTidy(*p, Tidy{At: int64(i + 1), After: "- " + n.Text, Absorbed: p.Notes}) {
				t.Fatal("rejected run")
			}
		}
		return nil
	}))
	want := openStore(t, s.path).Snapshot().Projects[0]
	got := s.Snapshot().Projects[0]
	if len(got.Tidies) != 10 || got.Tidies[0].At != 2 || len(got.Dropped) != 50 || got.Dropped[0] != "- 删 1" {
		t.Fatal(got)
	}
	got.Tidies[0].Undone = true
	got.Tidies[0].Added[0] = "x"
	got.Tidies[0].Removed[0] = "x"
	got.Tidies[0].Absorbed[0].Text = "x"
	got.Dropped[0] = "x"
	now := s.Snapshot().Projects[0]
	if !reflect.DeepEqual(now.Tidies, want.Tidies) || !slices.Equal(now.Dropped, want.Dropped) {
		t.Fatal("snapshot shares tidy data")
	}
}

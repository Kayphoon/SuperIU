package projects

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Walk every undo order. Rebuild expectations from the original text and the
// surviving actions, without using any of the production splice/undo logic.
func TestMemoryUndoReplay(t *testing.T) {
	endings := []string{"", "\n", "\n\n", "\r\n", "\r\n\r\n", "\r"}
	for _, from := range endings {
		for _, to := range endings {
			t.Run(fmt.Sprintf("%q-to-%q", from, to), func(t *testing.T) {
				old, newText := "old"+from, "new"+to
				p := Project{Memory: "头|" + old}
				actions := []Note{
					{Thread: "lead", Old: old, Text: newText},
					{Thread: "worker1", Text: "补充"},
					{Thread: "worker2", Old: "头", Text: "新的开头\r\n"},
					{Thread: "worker3", Text: "第二行"},
					{Thread: "lead", Text: "第三行"},
				}
				for i, a := range actions {
					var n Note
					var err error
					if a.Old == "" {
						n, err = p.RememberFrom(a.Thread, a.Text)
					} else {
						n, err = p.EditMemory(a.Thread, a.Old, a.Text)
					}
					check(t, err)
					if n.ID == "" {
						t.Fatal("missing note", i)
					}
					actions[i].ID, actions[i].At = n.ID, n.At
				}
				var walk func(Project, []int)
				walk = func(got Project, removed []int) {
					prefix := "头|"
					if !slices.Contains(removed, 2) {
						prefix = actions[2].Text + "|"
					}
					body := prefix + old
					var want []Note
					for i, n := range actions {
						if slices.Contains(removed, i) {
							continue
						}
						if n.Old != "" {
							n.Join = joinNative
						}
						if i == 0 {
							body, n.Offset = prefix+newText, len(prefix)
							if !slices.Contains(removed, 1) || !slices.Contains(removed, 3) || !slices.Contains(removed, 4) {
								n.Join = joinAdded
								if strings.HasSuffix(newText, "\n") {
									n.Join = joinReused
								}
							}
						} else if n.Old == "" {
							n.KeepLF = strings.HasSuffix(body, "\n")
							n.KeepCR = strings.HasSuffix(body, "\r")
							if !n.KeepLF {
								body += "\n"
							}
							body += "- " + n.Text
						}
						want = append(want, n)
					}
					if got.Memory != body || !slices.Equal(got.Notes, want) || got.Rev != int64(len(actions)+len(removed)) {
						t.Fatalf("undo %v: got %q %+v rev %d, want %q %+v", removed, got.Memory, got.Notes, got.Rev, body, want)
					}
					// Round-trip the persisted representation before every branch.
					data, err := json.Marshal(got)
					check(t, err)
					for i, n := range actions {
						if !slices.Contains(removed, i) {
							var next Project
							check(t, json.Unmarshal(data, &next))
							check(t, next.Forget(n.ID))
							walk(next, append(removed, i))
						}
					}
				}
				walk(p, nil)
			})
		}
	}
}

func TestMemoryEditFirstRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := openStore(t, path)
	id, err := s.Create("P", t.TempDir())
	check(t, err)
	check(t, s.Update(id, 0, "P", "", "old", ""))
	check(t, s.Change(id, func(p *Project) error {
		if _, err := p.EditMemory("A", "old", "new\r\n"); err != nil {
			return err
		}
		_, err := p.RememberFrom("B", "补充")
		return err
	}))
	notes := s.Snapshot().Projects[0].Notes
	for i, want := range []string{"old\n- 补充", "old"} {
		s = openStore(t, path)
		check(t, s.Change(id, func(p *Project) error { return p.Forget(notes[i].ID) }))
		p := openStore(t, path).Snapshot().Projects[0]
		if p.Memory != want || len(p.Notes) != 1-i || i == 0 && (p.Notes[0].ID != notes[1].ID || p.Notes[0].Thread != "B") {
			t.Fatalf("after restart %d: %q %+v", i, p.Memory, p.Notes)
		}
	}
}

func TestMemoryCRLF(t *testing.T) {
	for _, body := range []string{"- 用 pnpm\r\n", "前\n- 用 pnpm\r\n后", "- 用 pnpm\r\n- 用 pnpm\n"} {
		p := Project{Memory: body}
		n, err := p.RememberFrom("B", " 用\r\npnpm ")
		check(t, err)
		if n.ID != "" || p.Rev != 0 || p.Memory != body || len(p.Notes) != 0 {
			t.Errorf("duplicate changed %q to %q", body, p.Memory)
		}
	}
	for _, prefix := range []string{"", "手写", "手写\n", "手写\n\n"} {
		for _, order := range [][2]int{{0, 1}, {1, 0}} {
			p := Project{Memory: prefix}
			a, err := p.RememberFrom("A", "用 pnpm")
			check(t, err)
			b, err := p.RememberFrom("B", "补充")
			check(t, err)
			converted := strings.ReplaceAll(p.Memory, "\n", "\r\n")
			check(t, p.UpdateContext(p.Rev, "", converted))
			notes := []Note{a, b}
			if !slices.Equal(p.Notes, notes) {
				t.Fatalf("lost sources on conversion: %+v", p.Notes)
			}
			check(t, p.Forget(notes[order[0]].ID))
			left := notes[order[1]]
			want := strings.ReplaceAll(prefix, "\n", "\r\n")
			sep := ""
			if prefix == "手写" {
				sep = "\r\n"
			}
			if p.Memory != want+sep+"- "+left.Text || len(p.Notes) != 1 || p.Notes[0].ID != left.ID || p.Notes[0].Thread != left.Thread {
				t.Fatalf("undo %v: %q %+v", order, p.Memory, p.Notes)
			}
			check(t, p.Forget(left.ID))
			if p.Memory != want || len(p.Notes) != 0 {
				t.Fatalf("undo %v: %q, want %q", order, p.Memory, want)
			}
		}
	}
}

func TestMemoryIndependentBoundaries(t *testing.T) {
	for _, gap := range []string{"\n", "\r\n", "\n\n", "\n- 手写\r\n"} {
		p := Project{Memory: "old" + gap}
		a, err := p.EditMemory("A", "old", "new\n")
		check(t, err)
		b, err := p.RememberFrom("B", "补充")
		check(t, err)
		check(t, p.Forget(a.ID))
		if p.Memory != "old"+gap+"- 补充" || !slices.Equal(p.Notes, []Note{b}) {
			t.Fatalf("changed independent gap %q: %q %+v", gap, p.Memory, p.Notes)
		}
		check(t, p.Forget(b.ID))
		if p.Memory != "old"+gap {
			t.Fatalf("lost %q in %q", gap, p.Memory)
		}
	}
}

func TestMemoryCRLFWholeLines(t *testing.T) {
	p := Project{Memory: "正文\n"}
	a, err := p.RememberFrom("A", "用 pnpm")
	check(t, err)
	b, err := p.RememberFrom("B", "补充")
	check(t, err)
	check(t, p.UpdateContext(p.Rev, "", "正文\r\n- 用 pnpm\r\n- 补充\r\n尾行\n"))
	check(t, p.Forget(a.ID))
	if p.Memory != "正文\r\n- 补充\r\n尾行\n" || len(p.Notes) != 1 || p.Notes[0].ID != b.ID {
		t.Fatalf("middle line: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.UpdateContext(p.Rev, "", strings.ReplaceAll(p.Memory, "\r\n", "\n")))
	check(t, p.Forget(b.ID))
	if p.Memory != "正文\n尾行\n" {
		t.Fatalf("converted back: %q", p.Memory)
	}
	for _, body := range []string{"- 用 pnpm\r\n- 用 pnpm\n", "- 用 pnpm 更多\r\n", "- 用 pnpm\r"} {
		p := Project{}
		n, err := p.RememberFrom("A", "用 pnpm")
		check(t, err)
		check(t, p.UpdateContext(p.Rev, "", body))
		if len(p.Notes) != 0 || p.Forget(n.ID) == nil || p.Memory != body {
			t.Fatalf("ambiguous or partial match: %q %+v", p.Memory, p.Notes)
		}
	}
}

func TestMemoryAppendBesideEdit(t *testing.T) {
	// A later edit must not consume an earlier append's own separator.
	p := Project{Memory: "old"}
	b, err := p.RememberFrom("B", "补充")
	check(t, err)
	a, err := p.EditMemory("A", "old", "new\r\n")
	check(t, err)
	check(t, p.Forget(a.ID))
	if p.Memory != "old\n- 补充" || !slices.Equal(p.Notes, []Note{b}) {
		t.Fatalf("earlier append: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.Forget(b.ID))
	// A lone CR in the original text is not part of the generated LF.
	a, err = p.EditMemory("A", "old", "new\r")
	check(t, err)
	b, err = p.RememberFrom("B", "补充")
	check(t, err)
	check(t, p.Forget(b.ID))
	if p.Memory != "new\r" || !slices.Equal(p.Notes, []Note{a}) {
		t.Fatalf("lost CR from edit: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.Forget(a.ID))
	// The CR can also be introduced after the append.
	b, err = p.RememberFrom("B", "补充")
	check(t, err)
	a, err = p.EditMemory("A", "old", "new\r")
	check(t, err)
	check(t, p.Forget(b.ID))
	if p.Memory != "new\r" || !slices.Equal(p.Notes, []Note{a}) {
		t.Fatalf("lost CR from later edit: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.Forget(a.ID))
}

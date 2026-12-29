package projects

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMemoryEditedSuccessor(t *testing.T) {
	// B is superseded. Walk all orders of the surviving changes, including
	// removal of an intervening bullet and a second edited append after C.
	endings := []string{"", "\n", "\n\n", "\r\n", "\r\n\r\n", "\r"}
	var pairs [][2]string
	for _, from := range endings {
		for _, to := range endings {
			pairs = append(pairs, [2]string{"old" + from, "new" + to})
		}
	}
	for _, pair := range pairs {
		for _, change := range [][2]string{
			{"8080", "8081"}, {"- 端口 8080", "- 地址 8081"},
			{"- 端口 8080", "整条替换\r\n"}, {"8081", "8082"},
		} {
			t.Run(fmt.Sprintf("%q/%q", pair, change), func(t *testing.T) {
				p := Project{Memory: "前|" + pair[0]}
				edit := func(thread, old, text string) Note {
					n, err := p.EditMemory(thread, old, text)
					check(t, err)
					return n
				}
				add := func(text string) Note {
					n, err := p.RememberFrom("B", text)
					check(t, err)
					return n
				}
				a := edit("A", pair[0], pair[1])
				first := add("过渡")
				add("端口 8080")
				line := "- 端口 8080"
				if change[0] == "8081" {
					edit("C1", "8080", "8081")
					line = "- 端口 8081"
				}
				c := edit("C", change[0], change[1])
				prefix := edit("前缀", "前", "更长的前缀")
				add("后续 1")
				e := edit("E", "后续 1", "后续 2")
				active := []Note{a, first, c, prefix, e}
				paths := 0
				var walk func(Project, []int)
				walk = func(got Project, removed []int) {
					live := func(i int) bool { return !slices.Contains(removed, i) }
					body := "前|"
					if live(3) {
						body = prefix.Text + "|"
					}
					if live(0) {
						body += pair[1]
					} else {
						body += pair[0]
					}
					appendLine := func(text string) {
						if !strings.HasSuffix(body, "\n") {
							body += "\n"
						}
						body += text
					}
					beforeFirst := body
					if live(1) {
						appendLine("- 过渡")
					}
					current := line
					if live(2) {
						current = strings.Replace(line, c.Old, c.Text, 1)
					}
					appendLine(current)
					if live(4) {
						appendLine("- 后续 2")
					} else {
						appendLine("- 后续 1")
					}
					if got.Memory != body || got.Rev != p.Rev+int64(len(removed)) || len(got.Notes) != len(active)-len(removed) {
						t.Fatalf("undo %v: got %q, want %q, rev %d notes %+v", removed, got.Memory, body, got.Rev, got.Notes)
					}
					for i, j := 0, 0; i < len(active); i++ {
						if !live(i) {
							continue
						}
						n, want := got.Notes[j], active[i]
						if want.Old != "" {
							want.Offset = strings.Index(body, want.Text)
							want.Join = joinNative
						} else {
							want.KeepLF = strings.HasSuffix(beforeFirst, "\n")
							want.KeepCR = strings.HasSuffix(beforeFirst, "\r")
						}
						if i == 0 || i == 2 {
							want.Join = joinAdded
							if strings.HasSuffix(want.Text, "\n") {
								want.Join = joinReused
							}
						}
						if n != want {
							t.Fatalf("undo %v: got %+v, want %+v", removed, n, want)
						}
						j++
					}
					if text, ok := strings.CutPrefix(current, "- "); ok {
						rev := got.Rev
						n, err := got.RememberFrom("duplicate", text)
						check(t, err)
						if n.ID != "" || got.Memory != body || got.Rev != rev {
							t.Fatalf("undo %v: duplicate changed %q", removed, got.Memory)
						}
					}
					if len(removed) == len(active) {
						paths++
						return
					}
					data, err := json.Marshal(got)
					check(t, err)
					for i, n := range active {
						if live(i) {
							var next Project
							check(t, json.Unmarshal(data, &next))
							check(t, next.Forget(n.ID))
							walk(next, append(removed, i))
						}
					}
				}
				walk(p, nil)
				if paths != 120 {
					t.Fatalf("walked %d complete orders", paths)
				}
			})
		}
	}
}

func TestMemoryEditedSuccessorRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := openStore(t, path)
	id, err := s.Create("P", t.TempDir())
	check(t, err)
	check(t, s.Update(id, 0, "P", "", "old", ""))
	check(t, s.Change(id, func(p *Project) error {
		if _, err := p.EditMemory("A", "old", "new\r\n"); err != nil {
			return err
		}
		if _, err := p.RememberFrom("B", "端口 8080"); err != nil {
			return err
		}
		_, err := p.EditMemory("C", "8080", "8081")
		return err
	}))
	notes := s.Snapshot().Projects[0].Notes
	for i, want := range []string{"old\n- 端口 8081", "old\n- 端口 8080"} {
		s = openStore(t, path)
		check(t, s.Change(id, func(p *Project) error { return p.Forget(notes[i].ID) }))
		got := openStore(t, path).Snapshot().Projects[0]
		if got.Memory != want || len(got.Notes) != 1-i || i == 0 && got.Notes[0].Thread != "C" {
			t.Fatalf("after restart %d: %q %+v", i, got.Memory, got.Notes)
		}
	}
}

func TestMemoryNativeAndExplicitBoundaries(t *testing.T) {
	// Identical text can be present without an append. Preserve exact edits.
	for _, pair := range [][2]string{{"old", "new\n"}, {"old\n", "new"}} {
		gap := ""
		if pair[1] == "new" {
			gap = "\n"
		}
		p := Project{Memory: pair[0] + gap + "- 端口 8080"}
		a, err := p.EditMemory("A", pair[0], pair[1])
		check(t, err)
		c, err := p.EditMemory("C", "8080", "8081")
		check(t, err)
		check(t, p.Forget(a.ID))
		if p.Memory != pair[0]+gap+"- 端口 8081" {
			t.Fatalf("changed native boundary: %q", p.Memory)
		}
		check(t, p.Forget(c.ID))
	}
	p := Project{Memory: "old\n"}
	a, err := p.EditMemory("A", "old\n", "new")
	check(t, err)
	_, err = p.RememberFrom("B", "port")
	check(t, err)
	c, err := p.EditMemory("C", "\n- port", "\nexplicit")
	check(t, err)
	check(t, p.Forget(a.ID))
	if p.Memory != "old\n\nexplicit" || len(p.Notes) != 1 || p.Notes[0].ID != c.ID {
		t.Fatalf("consumed explicit separator: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.Forget(c.ID))
	if p.Memory != "old\n- port" {
		t.Fatalf("restored a redundant separator: %q", p.Memory)
	}
}

func TestMemoryExplicitBoundaryWithIntactLine(t *testing.T) {
	p := Project{Memory: "old\n"}
	a, err := p.EditMemory("A", "old\n", "new")
	check(t, err)
	b, err := p.RememberFrom("B", "port")
	check(t, err)
	// The exact replacement now owns the first LF, despite the same bullet.
	c, err := p.EditMemory("C", "\n- port", "\n- port\nmore")
	check(t, err)
	check(t, p.Forget(a.ID))
	if p.Memory != "old\n\n- port\nmore" {
		t.Fatalf("stole an explicit separator: %q %+v", p.Memory, p.Notes)
	}
	check(t, p.Forget(c.ID))
	if p.Memory != "old\n- port" {
		t.Fatalf("did not restore original join: %q", p.Memory)
	}
	check(t, p.Forget(b.ID))
	if p.Memory != "old\n" {
		t.Fatalf("lost original LF: %q", p.Memory)
	}
}

func TestMemoryBoundaryRestoreAndRemoval(t *testing.T) {
	p := Project{Memory: "old\n"}
	a, err := p.EditMemory("A", "old\n", "new")
	check(t, err)
	_, err = p.RememberFrom("B", "port")
	check(t, err)
	c, err := p.EditMemory("C", "\n- port", " explicit")
	check(t, err)
	check(t, p.Forget(c.ID))
	check(t, p.Forget(a.ID))
	if p.Memory != "old\n- port" {
		t.Fatalf("forgot restored boundary: %q", p.Memory)
	}
	for _, text := range []string{"new", "new\n"} {
		p := Project{Memory: "old"}
		a, err := p.EditMemory("A", "old", text)
		check(t, err)
		b, err := p.RememberFrom("B", "gone")
		check(t, err)
		check(t, p.Forget(b.ID))
		if p.Memory != text || !slices.Equal(p.Notes, []Note{a}) {
			t.Fatalf("stale boundary: %q %+v", p.Memory, p.Notes)
		}
		_, err = p.RememberFrom("B2", "port")
		check(t, err)
		_, err = p.EditMemory("C", "port", "changed")
		check(t, err)
		check(t, p.Forget(a.ID))
		if p.Memory != "old\n- changed" {
			t.Fatalf("lost replacement successor: %q", p.Memory)
		}
	}
}

func TestMemoryLegacyBoundary(t *testing.T) {
	// Older states prove an append only while its attributed line is intact.
	for _, correct := range []bool{false, true} {
		p := Project{Memory: "new\n- 端口 8080", Notes: []Note{
			{ID: "a", Thread: "A", Old: "old", Text: "new\n"},
			{ID: "b", Thread: "B", Text: "端口 8080", KeepLF: true},
		}}
		if correct {
			_, err := p.EditMemory("C", "8080", "8081")
			check(t, err)
		}
		check(t, p.Forget("a"))
		if !strings.HasPrefix(p.Memory, "old\n- 端口 ") || len(p.Notes) != 1 {
			t.Fatalf("legacy: %q %+v", p.Memory, p.Notes)
		}
	}
}

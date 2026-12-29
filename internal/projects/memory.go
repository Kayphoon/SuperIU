package projects

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
)

func (p *Project) UpdateContext(rev int64, instructions, memory string) error {
	if p.Home || p.Archived {
		return errors.New("project context unavailable")
	}
	if p.Rev != rev {
		return ErrConflict
	}
	p.setContext(instructions, memory)
	return nil
}

func (p *Project) setContext(instructions, memory string) {
	if p.Memory != memory {
		// A form can rewrite arbitrary text. Keep only unambiguous, intact
		// lines. An edit's original offset cannot be trusted after a rewrite.
		p.Notes = slices.DeleteFunc(p.Notes, func(n Note) bool {
			return n.Old != "" || noteLine(memory, n.Text).matches != 1
		})
	}
	p.Instructions, p.Memory = instructions, memory
	p.Rev++
}

// Offsets include the whole line terminator. Duplicates prevent another
// append but cannot be safely attributed to a particular thread.
type bulletLine struct {
	start, end, matches int
}

func noteLine(memory, text string) (found bulletLine) {
	bullet := "- " + text
	offset := 0
	for raw := range strings.SplitAfterSeq(memory, "\n") {
		line, terminated := strings.CutSuffix(raw, "\n")
		if terminated {
			line = strings.TrimSuffix(line, "\r")
		}
		if line == bullet {
			found.matches++
			if found.matches > 1 {
				break
			}
			found.start, found.end = offset, offset+len(raw)
		}
		offset += len(raw)
	}
	return found
}

// Only an intact, unique append at this exact boundary can inherit it.
func appendAt(memory string, at int, notes []Note) *Note {
	if at >= len(memory) || at > 0 && memory[at-1] != '\n' {
		return nil
	}
	for i, n := range notes {
		if n.Old == "" && strings.HasPrefix(memory[at:], "- "+n.Text) {
			if line := noteLine(memory, n.Text); line.matches == 1 && line.start == at {
				return &notes[i]
			}
		}
	}
	return nil
}

// Record which bytes belong to the preceding body, including a literal CR
// that would otherwise look like part of a CRLF after appending.
func (n *Note) separator(body string) string {
	n.KeepLF = strings.HasSuffix(body, "\n")
	n.KeepCR = strings.HasSuffix(body, "\r")
	if body == "" || n.KeepLF {
		return ""
	}
	return "\n"
}

func (p *Project) recordNote(n Note) Note {
	n.ID, n.At = rand.Text(), time.Now().UnixMilli()
	p.Notes = append(p.Notes, n)
	if extra := len(p.Notes) - keptNotes; extra > 0 {
		p.Notes = slices.Delete(p.Notes, 0, extra)
	}
	p.Rev++
	return n
}

func (p *Project) RememberFrom(thread, text string) (Note, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len(text) > 2000 {
		return Note{}, errors.New("memory needs one line of up to 2000 bytes")
	}
	if noteLine(p.Memory, text).matches != 0 {
		return Note{Text: text}, nil
	}
	n := Note{Thread: thread, Text: text}
	p.Memory += n.separator(p.Memory) + "- " + text
	return p.recordNote(n), nil
}

// EditMemory compares against the current memory inside the write transaction.
// Index and LastIndex also catch overlapping matches such as aa in aaa.
func (p *Project) EditMemory(thread, old, replacement string) (Note, error) {
	if strings.TrimSpace(old) == "" || strings.TrimSpace(replacement) == "" || old == replacement {
		return Note{}, errors.New("请提供不同的非空原文和新内容")
	}
	at := strings.Index(p.Memory, old)
	if at < 0 || at != strings.LastIndex(p.Memory, old) {
		return Note{}, errors.New("记忆原文不存在或有多处匹配，请提供唯一的原文")
	}
	p.replaceMemory(at, at+len(old), replacement)
	return p.recordNote(Note{Thread: thread, Old: old, Text: replacement, Offset: at}), nil
}

// Preserve independent undo operations as other threads edit the memory.
func (p *Project) replaceMemory(start, end int, replacement string) {
	// An exact edit immediately before an existing separator can introduce
	// or remove a literal CR without touching the append's generated LF.
	if replacement != "" && end < len(p.Memory) && p.Memory[end] == '\n' {
		if next := appendAt(p.Memory, end+1, p.Notes); next != nil && !next.KeepLF {
			next.KeepCR = strings.HasSuffix(replacement, "\r")
		}
	}
	p.Memory = p.Memory[:start] + replacement + p.Memory[end:]
	kept := p.Notes[:0]
	for _, n := range p.Notes {
		switch {
		case n.Old == "":
			if noteLine(p.Memory, n.Text).matches != 1 {
				continue
			}
		case n.Offset >= end:
			n.Offset += len(replacement) - (end - start)
		case n.Offset+len(n.Text) > start:
			continue // Superseded by this edit.
		}
		kept = append(kept, n)
	}
	p.Notes = kept
}

func (p *Project) Forget(id string) error {
	i := slices.IndexFunc(p.Notes, func(n Note) bool { return n.ID == id && id != "" })
	if i < 0 {
		return errors.New("unknown note")
	}
	n := p.Notes[i]
	start, end := n.Offset, n.Offset+len(n.Text)
	if n.Old == "" {
		line := noteLine(p.Memory, n.Text)
		if line.matches != 1 {
			return ErrConflict
		}
		start, end = line.start, line.end
		if p.Memory[end-1] == '\n' {
			// Consume the following terminator, leaving our original boundary
			// to the next bullet, if any.
			if next := appendAt(p.Memory, end, p.Notes); next != nil {
				next.KeepLF, next.KeepCR = n.KeepLF, n.KeepCR
			}
		} else if start > 0 && !n.KeepLF {
			start--
			if start > 0 && p.Memory[start-1] == '\r' && !n.KeepCR {
				start--
			}
		}
	} else if start < 0 || start > len(p.Memory) || !strings.HasPrefix(p.Memory[start:], n.Text) {
		return ErrConflict
	} else {
		// A later append either reused the edit's final LF or inserted one.
		// Replace that boundary together with the edit, before replaceMemory
		// checks the remaining lines and adjusts independent edit offsets.
		reused := strings.HasSuffix(n.Text, "\n")
		at := end
		if !reused && at < len(p.Memory) && p.Memory[at] == '\n' {
			at++
		}
		if next := appendAt(p.Memory, at, p.Notes[i+1:]); next != nil && next.KeepLF == reused {
			end = at
			n.Old += next.separator(n.Old)
		}
	}
	p.Notes = slices.Delete(p.Notes, i, i+1)
	p.replaceMemory(start, end, n.Old)
	p.Rev++
	return nil
}

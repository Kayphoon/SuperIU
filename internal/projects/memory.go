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
			return n.Old != "" || noteLine(memory, n.Text) < 0
		})
	}
	p.Instructions, p.Memory = instructions, memory
	p.Rev++
}

// noteLine returns the byte position of a unique complete bullet line.
func noteLine(memory, text string) int {
	found, offset := -1, 0
	for line := range strings.SplitSeq(memory, "\n") {
		if line == "- "+text {
			if found >= 0 {
				return -1
			}
			found = offset
		}
		offset += len(line) + 1
	}
	return found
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
	for line := range strings.SplitSeq(p.Memory, "\n") {
		if line == "- "+text {
			return Note{Text: text}, nil
		}
	}
	keepLF := strings.HasSuffix(p.Memory, "\n")
	if p.Memory != "" && !keepLF {
		p.Memory += "\n"
	}
	p.Memory += "- " + text
	return p.recordNote(Note{Thread: thread, Text: text, KeepLF: keepLF}), nil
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
	p.Memory = p.Memory[:start] + replacement + p.Memory[end:]
	kept := p.Notes[:0]
	for _, n := range p.Notes {
		switch {
		case n.Old == "":
			if noteLine(p.Memory, n.Text) < 0 {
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
		start = noteLine(p.Memory, n.Text)
		if start < 0 {
			return ErrConflict
		}
		end = start + len("- ") + len(n.Text)
		if end < len(p.Memory) {
			end++
			// Removing a non-final bullet consumes the following separator.
			// The adjacent bullet now inherits the original line boundary.
			if n.KeepLF {
				next, _, _ := strings.Cut(p.Memory[end:], "\n")
				for j, other := range p.Notes {
					if other.Old == "" && next == "- "+other.Text {
						p.Notes[j].KeepLF = true
						break
					}
				}
			}
		} else if start > 0 && !n.KeepLF {
			start--
		}
	} else if start < 0 || start > len(p.Memory) || !strings.HasPrefix(p.Memory[start:], n.Text) {
		return ErrConflict
	}
	p.Notes = slices.Delete(p.Notes, i, i+1)
	p.replaceMemory(start, end, n.Old)
	p.Rev++
	return nil
}

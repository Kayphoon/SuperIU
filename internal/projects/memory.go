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
			if n.Digest {
				return !hasLine(p.Digest, "- "+n.Text)
			}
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
		if !n.Digest && n.Old == "" && strings.HasPrefix(memory[at:], "- "+n.Text) {
			if line := noteLine(memory, n.Text); line.matches == 1 && line.start == at {
				return &notes[i]
			}
		}
	}
	return nil
}

// Record which bytes belong to the preceding body, including a literal CR
// that would otherwise look like part of a CRLF after appending.
func appendSeparator(body string, next *Note) string {
	reuse := strings.HasSuffix(body, "\n")
	if next != nil {
		next.KeepLF = reuse
		next.KeepCR = strings.HasSuffix(body, "\r")
	}
	if body == "" || reuse {
		return ""
	}
	return "\n"
}

type memoryJoin string

const (
	joinNative memoryJoin = "native" // exact text, including explicit separator edits
	joinAdded  memoryJoin = "added"  // append inserted one LF after the edit
	joinReused memoryJoin = "reused" // append reused the edit's last LF
)

// The boundary moves with the edit's byte offset, even if a later edit
// supersedes the entire appended line. Return the successor's byte offset.
func (n Note) successor(memory string) int {
	end := n.Offset + len(n.Text)
	if n.Old == "" || n.Offset < 0 || end < n.Offset || end >= len(memory) {
		return -1
	}
	switch n.Join {
	case joinAdded:
		if memory[end] == '\n' && end+1 < len(memory) {
			return end + 1
		}
	case joinReused:
		if strings.HasSuffix(n.Text, "\n") {
			return end
		}
	}
	return -1
}

func (n *Note) linkAppend() {
	n.Join = joinAdded
	if strings.HasSuffix(n.Text, "\n") {
		n.Join = joinReused
	}
}

// Upgrade before a splice can remove the evidence. A later, intact append
// must confirm ownership. Bullet-shaped native text alone proves nothing.
func (p *Project) upgradeJoins() {
	for i, n := range p.Notes {
		if n.Digest || n.Old == "" || n.Join != "" {
			continue
		}
		p.Notes[i].Join = joinNative
		n.linkAppend()
		if at := n.successor(p.Memory); at >= 0 {
			next := appendAt(p.Memory, at, p.Notes[i+1:])
			if next != nil && next.KeepLF == (n.Join == joinReused) {
				p.Notes[i].Join = n.Join
			}
		}
	}
}

func (p *Project) markTailEdit(end int) {
	for i, n := range p.Notes {
		if !n.Digest && n.Old != "" && n.Offset+len(n.Text) == end {
			p.Notes[i].linkAppend()
		}
	}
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
	p.MarkTidyDue(time.Now().UnixMilli())
	if noteLine(p.Memory, text).matches != 0 {
		return Note{Text: text}, nil
	}
	n := Note{Thread: thread, Text: text}
	p.markTailEdit(len(p.Memory))
	p.Memory += appendSeparator(p.Memory, &n) + "- " + text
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
	p.upgradeJoins()
	p.MarkTidyDue(time.Now().UnixMilli())
	note := Note{Thread: thread, Old: old, Text: replacement, Offset: at, Join: joinNative}
	for _, n := range p.Notes {
		if n.Join == joinAdded && n.Offset+len(n.Text) == at && n.successor(p.Memory) >= 0 {
			note.ReplacesLF = true
		}
	}
	p.replaceMemory(at, at+len(old), replacement)
	return p.recordNote(note), nil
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
		if n.Digest {
			kept = append(kept, n)
			continue
		}
		switch {
		case n.Old == "":
			if noteLine(p.Memory, n.Text).matches != 1 {
				continue
			}
		case n.Offset >= end:
			n.Offset += len(replacement) - (end - start)
		case n.Offset+len(n.Text) > start:
			continue // Superseded by this edit.
		case n.Offset+len(n.Text) == start:
			// The last successor disappeared, or an edit consumed the LF.
			// Changing only the successor's text leaves its join intact.
			if start == len(p.Memory) || n.Join == joinAdded {
				n.Join = joinNative
			}
		}
		kept = append(kept, n)
	}
	p.Notes = kept
}

// repairOffsets re-locates exact-edit notes after a bulk line removal
// (for example a tidy absorbing appended notes) so their undo stays valid.
func (p *Project) repairOffsets() {
	kept := p.Notes[:0]
	for _, n := range p.Notes {
		if n.Digest || n.Old == "" {
			kept = append(kept, n)
			continue
		}
		if n.Offset >= 0 && n.Offset <= len(p.Memory) && strings.HasPrefix(p.Memory[n.Offset:], n.Text) {
			kept = append(kept, n)
			continue
		}
		at := strings.Index(p.Memory, n.Text)
		if at < 0 || at != strings.LastIndex(p.Memory, n.Text) {
			continue
		}
		n.Offset = at
		if n.Join == "" {
			n.Join = joinNative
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
	if n.Digest {
		if n.Old != "" {
			p.Digest = replaceLine(p.Digest, "- "+n.Text, "- "+n.Old)
			p.Dropped = slices.DeleteFunc(p.Dropped, func(s string) bool { return s == "- "+n.Old || s == n.Old })
		} else {
			p.Digest = removeLine(p.Digest, "- "+n.Text)
		}
		p.Notes = slices.Delete(p.Notes, i, i+1)
		p.Rev++
		return nil
	}
	// Edits written before byte offsets existed are undone by exact line.
	if n.Old != "" && n.Join == "" && (n.Offset < 0 || n.Offset > len(p.Memory) || !strings.HasPrefix(p.Memory[n.Offset:], n.Text)) {
		p.Memory = replaceLine(p.Memory, "- "+n.Text, "- "+n.Old)
		p.Notes = slices.Delete(p.Notes, i, i+1)
		p.Rev++
		return nil
	}
	start, end := n.Offset, n.Offset+len(n.Text)
	if n.Old == "" {
		line := noteLine(p.Memory, n.Text)
		if line.matches != 1 {
			return ErrConflict
		}
		p.upgradeJoins()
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
		p.upgradeJoins()
		if boundary := p.Notes[i].successor(p.Memory); boundary >= 0 {
			// Rebuild the join even if the successor no longer has an undo row.
			end = boundary
			next := appendAt(p.Memory, end, p.Notes[i+1:])
			n.Old += appendSeparator(n.Old, next)
		}
	}
	// Undoing an explicit separator edit reconnects the original append to
	// the current prefix, which might itself have been undone meanwhile.
	restoreAt := -1
	if n.ReplacesLF && strings.HasPrefix(n.Old, "\n") {
		sep := appendSeparator(p.Memory[:start], nil)
		n.Old = sep + n.Old[1:]
		restoreAt = start + len(sep)
	}
	p.Notes = slices.Delete(p.Notes, i, i+1)
	p.replaceMemory(start, end, n.Old)
	if restoreAt >= 0 {
		p.markTailEdit(start)
		appendSeparator(p.Memory[:start], appendAt(p.Memory, restoreAt, p.Notes))
	}
	p.Rev++
	return nil
}

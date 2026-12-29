package projects

import (
	"errors"
	"slices"
	"strings"
	"time"
)

func hasLine(text, line string) bool { return slices.Contains(strings.Split(text, "\n"), line) }

func replaceLine(text, oldLine, newLine string) string {
	lines := strings.Split(text, "\n")
	if j := slices.Index(lines, oldLine); j >= 0 {
		lines[j] = newLine
	}
	return strings.Join(lines, "\n")
}

func removeLine(text, line string) string {
	lines := strings.Split(text, "\n")
	if j := slices.Index(lines, line); j >= 0 {
		lines = slices.Delete(lines, j, j+1)
	}
	return strings.Join(lines, "\n")
}

func normalizeMemoryLine(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "- ")
	return strings.Join(strings.Fields(s), " ")
}

// MemoryRead splits the project's memory into user-handwritten lines,
// agent-recorded note lines, and digested lines, all without the "- " prefix.
func (p Project) MemoryRead() (handwritten []string, notes []string, digest []string) {
	noteSet := make(map[string]bool, len(p.Notes))
	for _, n := range p.Notes {
		if !n.Digest {
			noteSet[n.Text] = true
		}
	}
	for _, line := range strings.Split(p.Memory, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if text, ok := strings.CutPrefix(line, "- "); ok && noteSet[text] {
			notes = append(notes, text)
		} else {
			handwritten = append(handwritten, strings.TrimPrefix(line, "- "))
		}
	}
	for _, line := range strings.Split(p.Digest, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		digest = append(digest, strings.TrimPrefix(line, "- "))
	}
	return handwritten, notes, digest
}

// findLineSpan locates the content of the first exact line without its line
// terminator, so replacing it preserves CRLF and keeps other notes' offsets.
func findLineSpan(text, want string) (start, end int, ok bool) {
	offset := 0
	for raw := range strings.SplitAfterSeq(text, "\n") {
		line, _ := strings.CutSuffix(raw, "\n")
		if strings.TrimSuffix(line, "\r") == want {
			return offset, offset + len(line), true
		}
		offset += len(raw)
	}
	return 0, 0, false
}

// MemoryEdit replaces an existing agent-recorded or digested memory line.
// Handwritten lines in Memory are read-only and cannot be edited.
func (p *Project) MemoryEdit(oldText, newText string) (Note, error) {
	oldText = normalizeMemoryLine(oldText)
	newText = normalizeMemoryLine(newText)
	if oldText == "" || newText == "" || len(newText) > 2000 {
		return Note{}, errors.New("memory needs one line of up to 2000 bytes")
	}
	if oldText == newText {
		return Note{}, errors.New("new text must differ from old text")
	}
	now := time.Now().UnixMilli()
	isAgentNote := slices.ContainsFunc(p.Notes, func(n Note) bool {
		return !n.Digest && n.Text == oldText
	})
	switch {
	case isAgentNote && hasLine(p.Memory, "- "+oldText):
		p.MarkTidyDue(now)
		p.Notes = slices.DeleteFunc(p.Notes, func(n Note) bool {
			return !n.Digest && n.Text == oldText
		})
		start, end, ok := findLineSpan(p.Memory, "- "+oldText)
		if !ok {
			return Note{}, errors.New("line not found in modifiable memory")
		}
		p.replaceMemory(start, end, "- "+newText)
		return p.recordNote(Note{Text: newText, Old: oldText, Offset: start + 2, Join: joinNative}), nil
	case hasLine(p.Digest, "- "+oldText):
		p.MarkTidyDue(now)
		p.Digest = replaceLine(p.Digest, "- "+oldText, "- "+newText)
		droppedLine := "- " + oldText
		if !slices.Contains(p.Dropped, droppedLine) {
			p.Dropped = append(p.Dropped, droppedLine)
			if extra := len(p.Dropped) - keptDropped; extra > 0 {
				p.Dropped = slices.Delete(p.Dropped, 0, extra)
			}
		}
		p.Notes = slices.DeleteFunc(p.Notes, func(n Note) bool {
			return n.Digest && n.Text == oldText
		})
		return p.recordNote(Note{Text: newText, Old: oldText, Digest: true}), nil
	case hasLine(p.Memory, "- "+oldText) || strings.Contains(p.Memory, oldText):
		return Note{}, errors.New("handwritten memory lines are read-only and cannot be edited")
	default:
		return Note{}, errors.New("line not found in modifiable memory")
	}
}

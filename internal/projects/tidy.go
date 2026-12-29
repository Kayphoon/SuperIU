package projects

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
)

const (
	keptTidies  = 10
	keptDropped = 50
)

// Separate events in the same millisecond so a running tidy cannot clear
// a new request that arrived while the model was reading its input.
func (p *Project) MarkTidyDue(now int64) {
	if !p.Home {
		p.TidyDue = max(now, p.TidyDue+1)
	}
}

// TidyMemory splits off only exact lines written by the main chat. An
// edited line belongs to the user, even if an old note still refers to it.
func (p *Project) TidyMemory() (handwritten string, notes []Note) {
	var memNotes []Note
	for _, n := range p.Notes {
		if !n.Digest {
			memNotes = append(memNotes, n)
		}
	}
	return splitNotes(p.Memory, memNotes)
}

func splitNotes(memory string, notes []Note) (string, []Note) {
	lines := strings.Split(memory, "\n")
	var found []Note
	for _, n := range notes {
		// Remember appends. If the user also wrote the same line, keep
		// the other copy and its position in the handwritten text.
		for i, line := range slices.Backward(lines) {
			if line == "- "+n.Text {
				lines = slices.Delete(lines, i, i+1)
				found = append(found, n)
				break
			}
		}
	}
	return strings.Join(lines, "\n"), found
}

// ApplyTidy is called inside Change. The input snapshot can be several
// minutes old. Never replace a newer digest, nor fold a deleted note back in.
func (p *Project) ApplyTidy(start Project, run Tidy) bool {
	if p.Digest != start.Digest {
		return false
	}
	for _, n := range run.Absorbed {
		if !slices.Contains(p.Notes, n) || !slices.Contains(start.Notes, n) {
			return false
		}
	}
	remaining, found := splitNotes(p.Memory, run.Absorbed)
	if len(found) != len(run.Absorbed) {
		return false
	}

	excluded := make(map[string]bool)
	for _, line := range strings.Split(remaining, "\n") {
		line = strings.TrimSpace(line)
		excluded[line], excluded["- "+line] = true, true
	}
	for _, line := range p.Dropped {
		excluded[line] = true
	}
	var lines []string
	for _, line := range strings.Split(run.After, "\n") {
		if line != "" && !excluded[line] {
			lines = append(lines, line)
			excluded[line] = true
		}
	}
	p.TidyAt, p.TidySince, p.TidyTrouble = run.At, 0, ""
	if p.TidyDue == start.TidyDue {
		p.TidyDue = 0
	}
	// If every line was excluded there is no usable replacement.
	if len(lines) == 0 {
		return true
	}
	run.Before, run.After = p.Digest, strings.Join(lines, "\n")
	if run.After == run.Before && len(run.Absorbed) == 0 {
		return true
	}
	if len(run.Absorbed) > 0 {
		run.Absorbed = found
		p.Memory = remaining
		p.Notes = slices.DeleteFunc(p.Notes, func(n Note) bool { return slices.Contains(run.Absorbed, n) })
		p.repairOffsets()
		p.Rev++
	}
	if run.ID == "" {
		run.ID = rand.Text()
	}
	run.Added = lineDifference(run.After, run.Before)
	run.Removed = lineDifference(run.Before, run.After)
	p.Digest = run.After
	p.Tidies = append(p.Tidies, run)
	if extra := len(p.Tidies) - keptTidies; extra > 0 {
		p.Tidies = slices.Delete(p.Tidies, 0, extra)
	}
	return true
}

func lineDifference(a, b string) []string {
	var out []string
	for _, line := range strings.Split(a, "\n") {
		if line != "" && !hasLine(b, line) && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return out
}

func (p *Project) UndoTidy(id string) error {
	i := len(p.Tidies) - 1
	for i >= 0 && p.Tidies[i].Undone {
		i--
	}
	if i < 0 || id == "" || p.Tidies[i].ID != id {
		return errors.New("只能撤回最近一次尚未撤回的整理")
	}
	run := &p.Tidies[i]
	if p.Digest != run.After {
		return errors.New("整理后记忆已改过，不能撤回")
	}
	restored := false
	for _, n := range run.Absorbed {
		line := "- " + n.Text
		// A matching line entered since the run is the user's own.
		if hasLine(p.Memory, line) {
			continue
		}
		if p.Memory != "" && !strings.HasSuffix(p.Memory, "\n") {
			p.Memory += "\n"
		}
		p.Memory += line
		p.Notes = append(p.Notes, n)
		restored = true
	}
	if restored {
		p.Rev++
	}
	p.Digest, run.Undone, p.TidyDue = run.Before, true, 0
	return nil
}

func (p *Project) DropDigest(line string) error {
	lines := strings.Split(p.Digest, "\n")
	if line == "" || !slices.Contains(lines, line) {
		return errors.New("整理出的记忆里没有这一行")
	}
	p.Digest = strings.Join(slices.DeleteFunc(lines, func(s string) bool { return s == line }), "\n")
	p.Dropped = append(p.Dropped, line)
	if extra := len(p.Dropped) - keptDropped; extra > 0 {
		p.Dropped = slices.Delete(p.Dropped, 0, extra)
	}
	return nil
}

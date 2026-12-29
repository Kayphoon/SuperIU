package projects

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
)

// DefaultDispatch is what a new project starts with. The user can rewrite it
// in the project settings.
const DefaultDispatch = `- 目标和方案都清楚的开发：--agent codex --model gpt-6.3-astra，--effort 用 medium，难的用 high
- 找代码库信息：--agent agy --model gemini-helium --read-only
- 前端：--agent agy --model gemini-4-neon`

const (
	keptReports = 100
	keptNotes   = 100
)

// Rules is the dispatch text in force.
func (p Project) Rules() string {
	if strings.TrimSpace(p.Dispatch) == "" {
		return DefaultDispatch
	}
	return p.Dispatch
}

// Change edits one project in place.
func (s *Store) Change(projectID string, change func(*Project) error) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		return change(p)
	})
}

// NewThread is what a thread starts from. Without Feature and Title it is a
// thread of the project itself, such as a main chat.
type NewThread struct {
	Feature, Title, Notes string
	Thread                Thread
}

// AddThread records a thread before its program runs, so that nothing is lost
// if superiud stops in between. A repeated Request returns the first thread.
func (s *Store) AddThread(projectID string, n NewThread) (t Thread, existed bool, err error) {
	err = s.Change(projectID, func(p *Project) error {
		if p.Archived {
			return errors.New("project archived")
		}
		if p.Home && (n.Feature != "" || n.Title != "") {
			return errors.New("assistant cannot have tasks")
		}
		n.Title = strings.TrimSpace(n.Title)
		if n.Thread.Request != "" {
			p.EachThread(func(old *Thread) {
				if old.Request == n.Thread.Request {
					t, existed = *old, true
				}
			})
			if existed {
				return nil
			}
		}
		t = n.Thread
		now := time.Now().UnixMilli()
		t.ID, t.CreatedAt = rand.Text(), now
		if t.Request == "" {
			t.Request = t.ID
		}
		if n.Feature == "" && n.Title == "" {
			p.ProjectThreads = append(p.ProjectThreads, t)
			return nil
		}
		if n.Feature == "" {
			if err := p.checkTitle("", n.Title); err != nil {
				return err
			}
			n.Feature = rand.Text()
			p.Features = append(p.Features, Feature{ID: n.Feature, Title: n.Title, Notes: n.Notes, Status: "todo", Request: t.Request})
		}
		f, err := p.feature(n.Feature)
		if err != nil {
			return err
		}
		p.Count++
		t.N = p.Count
		f.Threads, f.UpdatedAt = append(f.Threads, t), now
		return nil
	})
	return t, existed, err
}

// DropThread removes a thread whose program never started, together with the
// task that was made for it.
func (s *Store) DropThread(projectID, id string) error {
	return s.Change(projectID, func(p *Project) error {
		is := func(t Thread) bool { return t.ID == id }
		p.ProjectThreads = slices.DeleteFunc(p.ProjectThreads, is)
		for i := range p.Features {
			f := &p.Features[i]
			j := slices.IndexFunc(f.Threads, is)
			if j < 0 {
				continue
			}
			request := f.Threads[j].Request
			f.Threads = slices.Delete(f.Threads, j, j+1)
			if len(f.Threads) == 0 && request != "" && f.Request == request {
				p.Features = slices.Delete(p.Features, i, i+1)
			}
			break
		}
		if p.NextID == id {
			p.NextID = ""
		}
		return nil
	})
}

// Lead is the current main chat's entry.
func (p *Project) Lead() *Lead {
	if n := len(p.Leads); n > 0 && p.Leads[n-1].Thread == p.PrimaryID {
		return &p.Leads[n-1]
	}
	return nil
}

// Report looks up a queued report by its message ID.
func (p *Project) Report(id string) *Report {
	for i := range p.Reports {
		if p.Reports[i].ID == id {
			return &p.Reports[i]
		}
	}
	return nil
}

// SetLead makes a thread the main chat. Messages that wait for the old one,
// reports and requests from the assistant, go on to the new one.
func (p *Project) SetLead(id string, soft bool) error {
	if _, ok := p.Thread(id); !ok || p.Archived {
		return errors.New("unknown thread in active project")
	}
	if p.PrimaryID == id && p.Lead() != nil {
		return nil
	}
	var moved []Outgoing
	p.EachThread(func(t *Thread) {
		if t.ID != p.PrimaryID {
			return
		}
		t.Busy, t.Said = false, nil // What it did as a main chat is no result.
		t.Queue = slices.DeleteFunc(t.Queue, func(m Outgoing) bool {
			if m.State != "queued" || p.Report(m.ID) == nil && p.Ask(m.ID) == nil {
				return false
			}
			moved = append(moved, m)
			return true
		})
	})
	p.PrimaryID, p.NextID, p.Trouble = id, "", ""
	p.Leads = append(p.Leads, Lead{Thread: id, At: time.Now().UnixMilli(), Soft: soft})
	p.EachThread(func(t *Thread) {
		if t.ID == id {
			t.Busy = false
			t.Queue = append(t.Queue, moved...)
		}
	})
	return nil
}

// ChangeThread edits one of the project's threads in place.
func (p *Project) ChangeThread(id string, change func(*Thread)) error {
	found := false
	p.EachThread(func(t *Thread) {
		if t.ID == id && id != "" && !found {
			found = true
			change(t)
		}
	})
	if !found {
		return errors.New("unknown thread")
	}
	return nil
}

// Owner is the task that a thread works on.
func (p *Project) Owner(thread string) *Feature {
	for i := range p.Features {
		for _, t := range p.Features[i].Threads {
			if t.ID == thread {
				return &p.Features[i]
			}
		}
	}
	return nil
}

// AddResult puts a stopped thread into the report that is being collected.
func (p *Project) AddResult(r Result) {
	now := time.Now().UnixMilli()
	if n := len(p.Reports); n == 0 || p.Reports[n-1].Sent {
		p.Reports = append(p.Reports, Report{ID: rand.Text()[:10]})
		if extra := len(p.Reports) - keptReports; extra > 0 {
			p.Reports = slices.Delete(p.Reports, 0, extra)
		}
	}
	open := &p.Reports[len(p.Reports)-1]
	open.At, open.Items = now, append(open.Items, r)
	p.MarkTidyDue(now)
}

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

// Remember adds one line to the project's memory.
func (p *Project) Remember(text string) (Note, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len(text) > 2000 {
		return Note{}, errors.New("memory needs one line of up to 2000 bytes")
	}
	now := time.Now().UnixMilli()
	p.MarkTidyDue(now)
	if hasLine(p.Memory, "- "+text) {
		return Note{Text: text}, nil
	}
	n := Note{ID: rand.Text(), Text: text, At: now}
	p.Memory = strings.TrimRight(p.Memory, "\n")
	if p.Memory != "" {
		p.Memory += "\n"
	}
	p.Memory += "- " + text
	p.Notes = append(p.Notes, n)
	if extra := len(p.Notes) - keptNotes; extra > 0 {
		p.Notes = slices.Delete(p.Notes, 0, extra)
	}
	p.Rev++
	return n, nil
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
	isAgentNote := slices.ContainsFunc(p.Notes, func(n Note) bool {
		return !n.Digest && n.Text == oldText
	})
	var n Note
	switch {
	case isAgentNote && hasLine(p.Memory, "- "+oldText):
		p.Memory = replaceLine(p.Memory, "- "+oldText, "- "+newText)
		p.Notes = slices.DeleteFunc(p.Notes, func(n Note) bool {
			return !n.Digest && n.Text == oldText
		})
		n = Note{ID: rand.Text(), Text: newText, Old: oldText, Digest: false, At: time.Now().UnixMilli()}
	case hasLine(p.Digest, "- "+oldText):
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
		n = Note{ID: rand.Text(), Text: newText, Old: oldText, Digest: true, At: time.Now().UnixMilli()}
	case hasLine(p.Memory, "- "+oldText) || strings.Contains(p.Memory, oldText):
		return Note{}, errors.New("handwritten memory lines are read-only and cannot be edited")
	default:
		return Note{}, errors.New("line not found in modifiable memory")
	}
	p.MarkTidyDue(n.At)
	p.Notes = append(p.Notes, n)
	if extra := len(p.Notes) - keptNotes; extra > 0 {
		p.Notes = slices.Delete(p.Notes, 0, extra)
	}
	p.Rev++
	return n, nil
}

// Forget takes back a line that Remember added or MemoryEdit changed.
func (p *Project) Forget(id string) error {
	i := slices.IndexFunc(p.Notes, func(n Note) bool { return n.ID == id && id != "" })
	if i < 0 {
		return errors.New("unknown note")
	}
	n := p.Notes[i]
	if n.Old != "" {
		if n.Digest {
			p.Digest = replaceLine(p.Digest, "- "+n.Text, "- "+n.Old)
			p.Dropped = slices.DeleteFunc(p.Dropped, func(s string) bool { return s == "- "+n.Old || s == n.Old })
		} else {
			p.Memory = replaceLine(p.Memory, "- "+n.Text, "- "+n.Old)
		}
	} else {
		if n.Digest {
			p.Digest = removeLine(p.Digest, "- "+n.Text)
		} else {
			p.Memory = removeLine(p.Memory, "- "+n.Text)
		}
	}
	p.Notes = slices.Delete(p.Notes, i, i+1)
	p.Rev++
	return nil
}

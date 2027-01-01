package projects

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (state *State) project(id string) (*Project, error) {
	for i := range state.Projects {
		if state.Projects[i].ID == id && id != "" {
			return &state.Projects[i], nil
		}
	}
	return nil, errors.New("unknown project")
}

const (
	keptRequests      = 256
	keptQueueReceipts = 256
)

// RequestDone reports whether a write with this request ID already changed
// the project. It is used together with MarkRequest inside the same store
// transaction as the change itself.
func (p *Project) RequestDone(id string) bool {
	return id != "" && slices.Contains(p.Requests, id)
}

// MarkRequest records a completed write request ID for retries after a
// superiud restart. Older IDs fall out once the bounded history is full.
func (p *Project) MarkRequest(id string) {
	if id == "" || slices.Contains(p.Requests, id) {
		return
	}
	p.Requests = append(p.Requests, id)
	if extra := len(p.Requests) - keptRequests; extra > 0 {
		p.Requests = slices.Delete(p.Requests, 0, extra)
	}
}

// QueueReceipt finds the terminal outcome recorded for an item ID.
func (t *Thread) QueueReceipt(id string) *QueueReceipt {
	if id == "" {
		return nil
	}
	for i := range t.Receipts {
		if t.Receipts[i].ID == id {
			r := t.Receipts[i]
			return &r
		}
	}
	return nil
}

// ReceiptsComplete reports whether every terminal outcome for this thread is
// still in the bounded history, so an unseen item ID can be called "never".
func (t *Thread) ReceiptsComplete() bool {
	return !t.ReceiptsOverflow
}

// AddQueueReceipt records a terminal outcome once and bounds the history.
// Older IDs fall out, so an ancient retry can no longer be proven terminal.
func (t *Thread) AddQueueReceipt(id, state string, at int64) {
	if id == "" {
		return
	}
	for i := range t.Receipts {
		if t.Receipts[i].ID == id {
			t.Receipts[i].State, t.Receipts[i].At = state, at
			return
		}
	}
	t.Receipts = append(t.Receipts, QueueReceipt{ID: id, State: state, At: at})
	if extra := len(t.Receipts) - keptQueueReceipts; extra > 0 {
		floor := int64(1)
		for _, r := range t.Receipts[:extra] {
			if r.At >= floor {
				floor = r.At
			}
		}
		if floor > t.ReceiptsFloorAt {
			t.ReceiptsFloorAt = floor
		}
		t.Receipts = slices.Delete(t.Receipts, 0, extra)
		t.ReceiptsOverflow = true
	}
}

func (p *Project) feature(id string) (*Feature, error) {
	for i := range p.Features {
		if p.Features[i].ID == id && id != "" {
			return &p.Features[i], nil
		}
	}
	return nil, errors.New("unknown feature in project")
}

func (state *State) checkName(id, name string) error {
	if name == "" {
		return errors.New("project name required")
	}
	for _, p := range state.Projects {
		if !p.Home && p.ID != id && strings.EqualFold(p.Name, name) {
			return errors.New("duplicate project name")
		}
	}
	return nil
}

func (s *Store) Create(name, root string) (string, error) {
	name = strings.TrimSpace(name)
	if !filepath.IsAbs(root) {
		return "", errors.New("absolute project directory required")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("project root must be a directory")
	}
	id := rand.Text()
	err = s.transaction(func(state *State) error {
		if err := state.checkName("", name); err != nil {
			return err
		}
		for _, p := range state.Projects {
			if p.Root == root {
				return errors.New("duplicate project directory")
			}
		}
		state.Projects = append(state.Projects, Project{ID: id, Name: name, Root: root})
		state.Active = id
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) Select(id string) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		if p.Home {
			return errors.New("cannot select assistant as active project")
		}
		if p.Archived {
			return errors.New("cannot select archived project")
		}
		state.Active = id
		return nil
	})
}

// ErrConflict means that someone else changed the same thing in between.
var ErrConflict = errors.New("revision conflict")

func (s *Store) Update(id string, rev int64, name, instructions, memory, dispatch string) error {
	name = strings.TrimSpace(name)
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		if p.Rev != rev {
			return ErrConflict
		}
		if p.Home {
			name = p.Name
		} else if err := state.checkName(id, name); err != nil {
			return err
		}
		if strings.TrimSpace(dispatch) == strings.TrimSpace(DefaultDispatch) {
			dispatch = ""
		}
		p.Name, p.Dispatch = name, dispatch
		p.setContext(instructions, memory)
		return nil
	})
}

func (s *Store) Archive(id string, archived bool) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		if p.Home {
			return errors.New("cannot archive assistant")
		}
		p.Archived = archived
		if !archived {
			state.Active = id
			return nil
		}
		p.Pinned = false
		if len(p.Asks) > 0 {
			for i := range p.Asks {
				p.Asks[i].Done = true
			}
			// A queued request must not start work when the project is restored.
			p.EachThread(func(t *Thread) {
				t.Queue = slices.DeleteFunc(t.Queue, func(m Outgoing) bool {
					return m.State == "queued" && p.Ask(m.ID) != nil
				})
			})
		}
		if state.Active == id {
			state.selectFirst()
		}
		return nil
	})
}

func (state *State) selectFirst() {
	state.Active = ""
	for _, p := range state.Projects {
		if !p.Archived && !p.Home {
			state.Active = p.ID
			return
		}
	}
}

// Pin changes only the sidebar preference, leaving open forms valid.
func (s *Store) Pin(id string, pinned bool) error {
	return s.Change(id, func(p *Project) error {
		if p.Home || p.Archived {
			return errors.New("cannot pin assistant or archived project")
		}
		p.Pinned = pinned
		return nil
	})
}

func (p *Project) checkTitle(id, title string) error {
	if title == "" {
		return errors.New("feature title required")
	}
	for _, f := range p.Features {
		if f.ID != id && strings.EqualFold(f.Title, title) {
			return errors.New("duplicate feature title")
		}
	}
	return nil
}

func (s *Store) AddFeature(projectID, title, notes, request string) (string, error) {
	title = strings.TrimSpace(title)
	id := rand.Text()
	err := s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		if p.Home {
			return errors.New("assistant cannot have tasks")
		}
		for _, f := range p.Features {
			if request != "" && f.Request == request {
				id = f.ID
				return nil
			}
		}
		if err := p.checkTitle("", title); err != nil {
			return err
		}
		p.Features = append(p.Features, Feature{ID: id, Title: title, Notes: notes, Status: "todo", UpdatedAt: time.Now().UnixMilli(), Request: request})
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) UpdateFeature(projectID, featureID string, rev int64, title, notes string) error {
	title = strings.TrimSpace(title)
	return s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		f, err := p.feature(featureID)
		if err != nil {
			return err
		}
		if f.Rev != rev {
			return ErrConflict
		}
		if err := p.checkTitle(featureID, title); err != nil {
			return err
		}
		f.Title, f.Notes = title, notes
		f.Rev++
		return nil
	})
}

// SetStatus moves a task between the stages. It is no edit of the task, so an
// open form still saves.
func (s *Store) SetStatus(projectID, featureID, status string) error {
	switch status {
	case "todo", "doing", "review", "done":
	default:
		return errors.New("invalid feature status")
	}
	return s.Change(projectID, func(p *Project) error {
		if p.Home {
			return errors.New("assistant cannot have tasks")
		}
		f, err := p.feature(featureID)
		if err == nil {
			f.Status, f.UpdatedAt = status, time.Now().UnixMilli()
		}
		return err
	})
}

// A primary can refer to a project thread or a feature thread without copying it.
func (p Project) Thread(id string) (Thread, bool) {
	if id != "" {
		for _, t := range p.ProjectThreads {
			if t.ID == id {
				return t, true
			}
		}
		for _, f := range p.Features {
			for _, t := range f.Threads {
				if t.ID == id {
					return t, true
				}
			}
		}
	}
	return Thread{}, false
}

// EachThread visits every thread of a project in place.
func (p *Project) EachThread(visit func(*Thread)) {
	for i := range p.ProjectThreads {
		visit(&p.ProjectThreads[i])
	}
	for i := range p.Features {
		for j := range p.Features[i].Threads {
			visit(&p.Features[i].Threads[j])
		}
	}
}

// ChangeThread edits one thread in place.
func (s *Store) ChangeThread(id string, change func(*Thread) error) error {
	return s.transaction(func(state *State) error {
		var found *Thread
		for i := range state.Projects {
			state.Projects[i].EachThread(func(t *Thread) {
				if t.ID == id && id != "" {
					found = t
				}
			})
		}
		if found == nil {
			return errors.New("unknown thread")
		}
		return change(found)
	})
}

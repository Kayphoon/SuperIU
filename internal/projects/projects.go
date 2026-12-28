package projects

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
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
		if p.ID != id && strings.EqualFold(p.Name, name) {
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
		if p.Archived {
			return errors.New("cannot select archived project")
		}
		state.Active = id
		return nil
	})
}

func (s *Store) Update(id, name, instructions, memory string) error {
	name = strings.TrimSpace(name)
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		if err := state.checkName(id, name); err != nil {
			return err
		}
		p.Name, p.Instructions, p.Memory = name, instructions, memory
		return nil
	})
}

func (s *Store) Archive(id string, archived bool) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		p.Archived = archived
		if !archived {
			state.Active = id
		}
		if archived && state.Active == id {
			state.Active = ""
			for _, other := range state.Projects {
				if !other.Archived {
					state.Active = other.ID
					break
				}
			}
		}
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

func (s *Store) AddFeature(projectID, title, notes string) (string, error) {
	title = strings.TrimSpace(title)
	id := rand.Text()
	err := s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		if err := p.checkTitle("", title); err != nil {
			return err
		}
		p.Features = append(p.Features, Feature{ID: id, Title: title, Notes: notes, Status: "todo"})
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) UpdateFeature(projectID, featureID, title, notes, status string) error {
	switch status {
	case "todo", "doing", "review", "done":
	default:
		return errors.New("invalid feature status")
	}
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
		if err := p.checkTitle(featureID, title); err != nil {
			return err
		}
		f.Title, f.Notes, f.Status = title, notes, status
		return nil
	})
}

func (s *Store) AddThread(projectID, featureID, agent, pane string) (string, error) {
	if featureID == "" {
		return "", errors.New("feature required")
	}
	return s.addThread(projectID, featureID, agent, pane)
}

func (s *Store) AddPrimary(projectID, agent, pane string) (string, error) {
	return s.addThread(projectID, "", agent, pane)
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

func (s *Store) SetPrimary(projectID, threadID string) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		if _, ok := p.Thread(threadID); !ok || p.Archived {
			return errors.New("unknown thread in active project")
		}
		p.PrimaryID = threadID
		return nil
	})
}

func (s *Store) addThread(projectID, featureID, agent, pane string) (string, error) {
	switch agent {
	case "claude", "agy", "codex", "pi":
	default:
		return "", errors.New("invalid agent")
	}
	pane = strings.TrimSpace(pane)
	if pane == "" {
		return "", errors.New("pane required")
	}
	id := rand.Text()
	err := s.transaction(func(state *State) error {
		p, err := state.project(projectID)
		if err != nil {
			return err
		}
		t := Thread{ID: id, Agent: agent, Pane: pane, CreatedAt: time.Now().UnixMilli()}
		if featureID == "" {
			if p.Archived {
				return errors.New("cannot start thread in archived project")
			}
			p.ProjectThreads = append(p.ProjectThreads, t)
			p.PrimaryID = id
			return nil
		}
		f, err := p.feature(featureID)
		if err != nil {
			return err
		}
		f.Threads = append(f.Threads, t)
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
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

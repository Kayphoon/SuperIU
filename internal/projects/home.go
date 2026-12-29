package projects

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

const (
	homeName = "SuperIU 助手"
	keptAsks = 100
)

// EnsureHome is called at daemon startup, even if the assistant's directory
// disappeared since the last run.
func (s *Store) EnsureHome() error {
	root := filepath.Join(filepath.Dir(s.path), "assistant")
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("assistant root must be a directory")
	}
	if info.Mode().Perm() != 0700 {
		if err := os.Chmod(root, 0700); err != nil {
			return err
		}
	}
	return s.transaction(func(state *State) error {
		for i := range state.Projects {
			p := &state.Projects[i]
			if p.Home {
				p.Name, p.Root = homeName, root
				if state.Active == p.ID {
					state.selectFirst()
				}
				return nil
			}
		}
		state.Projects = append(state.Projects, Project{ID: rand.Text(), Home: true, Name: homeName, Root: root})
		return nil
	})
}

// ChangeWithHome records the project's completion and its result for the
// assistant in the same write.
func (s *Store) ChangeWithHome(id string, change func(p, home *Project) error) error {
	return s.transaction(func(state *State) error {
		p, err := state.project(id)
		if err != nil {
			return err
		}
		if p.Home {
			return errors.New("assistant cannot report to itself")
		}
		for i := range state.Projects {
			if state.Projects[i].Home {
				return change(p, &state.Projects[i])
			}
		}
		return errors.New("missing assistant")
	})
}

func (p *Project) Ask(id string) *Ask {
	for i := range p.Asks {
		if p.Asks[i].ID == id {
			return &p.Asks[i]
		}
	}
	return nil
}

func (p *Project) AddAsk(a Ask) {
	p.Asks = append(p.Asks, a)
	if extra := len(p.Asks) - keptAsks; extra > 0 {
		p.Asks = slices.Delete(p.Asks, 0, extra)
	}
}

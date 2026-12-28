package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
)

type State struct {
	Active   string
	Projects []Project
}

type Project struct {
	ID, Name, Root, Instructions, Memory string
	Archived                             bool
	Features                             []Feature
	PrimaryID                            string   `json:",omitempty"`
	ProjectThreads                       []Thread `json:",omitempty"`
}

type Feature struct {
	ID, Title, Notes, Status string
	Threads                  []Thread
}

type Thread struct {
	ID, Agent, Pane string
}

type Store struct {
	mu    sync.Mutex
	path  string
	state State
}

func Open(path string) (*Store, error) {
	if !filepath.IsAbs(path) || strings.HasSuffix(path, string(os.PathSeparator)) {
		return nil, errors.New("expected an absolute state file path")
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	s := &Store{path: path}
	if err := s.transaction(nil); err != nil {
		return nil, err
	}
	return s, nil
}

// Snapshot returns a detached copy as of Open or this store's last successful write.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.state
	out.Projects = slices.Clone(out.Projects)
	for i := range out.Projects {
		p := &out.Projects[i]
		p.ProjectThreads = slices.Clone(p.ProjectThreads)
		p.Features = slices.Clone(p.Features)
		for j := range p.Features {
			f := &p.Features[j]
			f.Threads = slices.Clone(f.Threads)
		}
	}
	return out
}

// Lock a stable sibling inode because rename replaces the state file itself.
func (s *Store) transaction(change func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	var state State
	info, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if change != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("expected regular state file: %s", s.path)
	default:
		data, err := os.ReadFile(s.path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &state); err != nil {
			return err
		}
		if info.Mode().Perm() != 0600 {
			if err := os.Chmod(s.path, 0600); err != nil {
				return err
			}
		}
	}
	if change != nil {
		if err := change(&state); err != nil {
			return err
		}
	}
	if change != nil || info == nil {
		if err := save(s.path, state); err != nil {
			return err
		}
	}
	s.state = state
	return nil
}

func save(path string, state State) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".projects-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(state)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

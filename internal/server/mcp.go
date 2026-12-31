package server

import (
	"errors"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func (s *Server) identifyThread(state projects.State, token string) (projects.Project, projects.Thread, bool) {
	if token == "" {
		return projects.Project{}, projects.Thread{}, false
	}
	var p projects.Project
	var caller projects.Thread
	for i := range state.Projects {
		state.Projects[i].EachThread(func(t *projects.Thread) {
			if s.view(t.ID).State == "ended" {
				return
			}
			// Another run of hc gives out the same terminal IDs again.
			if (t.Pane != "" && s.run.Terminal != nil && s.run.Terminal(t.Pane) == token) || (t.ACPToken != "" && t.ACPToken == token) {
				p, caller = state.Projects[i], *t
			}
		})
	}
	return p, caller, caller.ID != ""
}

func (s *Server) identifyMCPCaller(q rpc.Request) (projects.Project, projects.Thread, error) {
	if q.Terminal == "" {
		return projects.Project{}, projects.Thread{}, errors.New("missing terminal token")
	}
	state := s.store.Snapshot()
	p, caller, ok := s.identifyThread(state, q.Terminal)
	if !ok {
		return projects.Project{}, projects.Thread{}, errors.New("unknown thread terminal")
	}
	if p.Archived {
		return projects.Project{}, projects.Thread{}, errors.New("project archived")
	}
	return p, caller, nil
}

func (s *Server) mcpInfo(q rpc.Request) rpc.Response {
	p, caller, err := s.identifyMCPCaller(q)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	return rpc.Response{CanWrite: caller.ID == p.PrimaryID}
}

func (s *Server) mcpRead(q rpc.Request) rpc.Response {
	p, caller, err := s.identifyMCPCaller(q)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	hw, notes, digest := p.MemoryRead()
	return rpc.Response{
		CanWrite:    caller.ID == p.PrimaryID,
		Handwritten: hw,
		MemoryNotes: notes,
		DigestLines: digest,
	}
}

func (s *Server) mcpAdd(q rpc.Request) rpc.Response {
	p, caller, err := s.identifyMCPCaller(q)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	if caller.ID != p.PrimaryID {
		return rpc.Response{Error: "worker threads can only read memory"}
	}
	err = s.store.Change(p.ID, func(current *projects.Project) error {
		if caller.ID != current.PrimaryID {
			return errors.New("worker threads can only read memory")
		}
		if current.RequestDone(q.RequestID) {
			return nil
		}
		_, err := current.Remember(q.Text)
		if err == nil {
			current.MarkRequest(q.RequestID)
		}
		return err
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{CanWrite: true}
}

func (s *Server) mcpEdit(q rpc.Request) rpc.Response {
	p, caller, err := s.identifyMCPCaller(q)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	if caller.ID != p.PrimaryID {
		return rpc.Response{Error: "worker threads can only read memory"}
	}
	err = s.store.Change(p.ID, func(current *projects.Project) error {
		if caller.ID != current.PrimaryID {
			return errors.New("worker threads can only read memory")
		}
		if current.RequestDone(q.RequestID) {
			return nil
		}
		_, err := current.MemoryEdit(q.Old, q.Text)
		if err == nil {
			current.MarkRequest(q.RequestID)
		}
		return err
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{CanWrite: true}
}

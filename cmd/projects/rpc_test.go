package main

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

type fakeRPC struct {
	mu      sync.Mutex
	t       *testing.T
	state   projects.State
	version int
	calls   []rpc.Request
	after   func(rpc.Request, *rpc.Response)
	before  func(rpc.Request) (rpc.Response, error, bool)
	live    map[string]rpc.Live
	push    chan struct{} // nil: a watch never returns
}

func (f *fakeRPC) open() *ui.Tester { return ui.NewTester(func() { render(f) }, 1280, 820) }
func (f *fakeRPC) history() []rpc.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}
func (f *fakeRPC) snapshot() rpc.Response {
	s := f.state
	s.Projects = slices.Clone(s.Projects)
	for i := range s.Projects {
		p := &s.Projects[i]
		p.ProjectThreads = slices.Clone(p.ProjectThreads)
		p.Features = slices.Clone(p.Features)
		for j := range p.Features {
			p.Features[j].Threads = slices.Clone(p.Features[j].Threads)
		}
	}
	return rpc.Response{State: &s, Revision: fmt.Sprintf("v%d", f.version), Protocol: rpc.Protocol, Cursor: "c", Live: f.live}
}

// show publishes a live view the way superiud answers an open watch.
func (f *fakeRPC) show(live map[string]rpc.Live) {
	f.mu.Lock()
	f.live = live
	f.mu.Unlock()
	f.push <- struct{}{}
}
func (f *fakeRPC) Call(q rpc.Request) (rpc.Response, error) {
	if q.Op == "watch" {
		<-f.push
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.snapshot(), nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, q)
	if f.before != nil {
		if res, err, handled := f.before(q); handled {
			return res, err
		}
	}
	var p *projects.Project
	for i := range f.state.Projects {
		if f.state.Projects[i].ID == q.Project {
			p = &f.state.Projects[i]
		}
	}
	switch q.Op {
	case "snapshot":
		return f.snapshot(), nil
	case "dirs":
		switch q.Root {
		case "", "/home/dev":
			return rpc.Response{Root: "/home/dev", Dirs: []string{"/home/dev/work"}}, nil
		case "/home/dev/work":
			return rpc.Response{Root: "/home/dev/work"}, nil
		}
	case "messages", "screen", "send", "key":
		if p != nil && q.Revision == "" {
			if _, ok := p.Thread(q.Thread); ok {
				return rpc.Response{Messages: []harness.Message{{Role: "assistant", Text: "记录 " + q.Thread}}, Text: "终端 " + q.Thread}, nil
			}
		}
	}
	if q.Revision != fmt.Sprintf("v%d", f.version) || (q.Op != "create" && p == nil) {
		f.t.Errorf("unexpected request %+v at version %d", q, f.version)
		return rpc.Response{Error: "bad request"}, nil
	}
	f.version++
	var id string
	switch q.Op {
	case "create":
		id = fmt.Sprintf("project%d", f.version)
		f.state.Projects = append(f.state.Projects, projects.Project{ID: id, Name: q.Name, Root: q.Root})
		if f.state.Active == "" {
			f.state.Active = id
		}
	case "update":
		p.Name, p.Instructions, p.Memory = q.Name, q.Instructions, q.Memory
	case "archive":
		p.Archived = q.Archived
	case "setPrimary":
		p.PrimaryID = q.Thread
	case "addFeature":
		id = fmt.Sprintf("feature%d", f.version)
		p.Features = append(p.Features, projects.Feature{ID: id, Title: q.Title, Notes: q.Notes, Status: "todo"})
	case "updateFeature":
		for i := range p.Features {
			item := &p.Features[i]
			if item.ID == q.Feature {
				item.Title, item.Notes, item.Status = q.Title, q.Notes, q.Status
			}
		}
	case "start":
		id = fmt.Sprintf("chat%02d", f.version)
		thread := projects.Thread{ID: id, Pane: id, Agent: q.Agent}
		if q.Feature == "" {
			p.ProjectThreads = append(p.ProjectThreads, thread)
			p.PrimaryID = id
		} else {
			for i := range p.Features {
				item := &p.Features[i]
				if item.ID == q.Feature {
					item.Threads = append(item.Threads, thread)
				}
			}
		}
	default:
		f.t.Errorf("unknown operation %+v", q)
	}
	res := f.snapshot()
	res.ID = id
	if f.after != nil {
		f.after(q, &res)
	}
	return res, nil
}

// Package server owns the dev-side project store and thread operations.
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Kayphoon/SuperIU/next/internal/harness"
	"github.com/Kayphoon/SuperIU/next/internal/projects"
	"github.com/Kayphoon/SuperIU/next/internal/rpc"
)

type Runner struct {
	Start    func(root, agent string) (string, error)
	Send     func(handle, text string) error
	Key      func(handle, key string) error
	Screen   func(handle string) (string, error)
	Messages func(root, agent, handle string) ([]harness.Message, error)
}

type Server struct {
	mu    sync.Mutex
	store *projects.Store
	run   Runner
}

func New(store *projects.Store, run Runner) *Server {
	return &Server{store: store, run: run}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != rpc.Endpoint {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if len(r.Header.Values("Origin")) != 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	var req *rpc.Request
	if dec.Decode(&req) != nil || req == nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// Once accepted, execution belongs to the daemon even if SSH disconnects.
	resp := s.call(*req)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(resp)
}

// Only edit detached snapshots. Execution always uses the private store values.
func snapshot(state projects.State) rpc.Response {
	mask := func(threads []projects.Thread) {
		for i := range threads {
			threads[i].Pane = threads[i].ID
		}
	}
	for _, p := range state.Projects {
		mask(p.ProjectThreads)
		for _, f := range p.Features {
			mask(f.Threads)
		}
	}
	data, _ := json.Marshal(state)
	sum := sha256.Sum256(data)
	return rpc.Response{State: &state, Revision: hex.EncodeToString(sum[:])}
}

func (s *Server) call(q rpc.Request) rpc.Response {
	switch q.Op {
	case "dirs":
		return directories(q.Root)
	case "snapshot":
		return snapshot(s.store.Snapshot())
	case "select", "screen", "messages":
		// Read the last committed state even while an agent is starting.
	case "send", "key":
		s.mu.Lock()
		defer s.mu.Unlock()
	case "create", "archive", "update", "addFeature", "updateFeature", "setPrimary", "start":
		// Serialize revision check through persistence and optional first send.
		s.mu.Lock()
		defer s.mu.Unlock()
		current := snapshot(s.store.Snapshot())
		if q.Revision != current.Revision {
			current.Error = "revision conflict"
			return current
		}
	default:
		return rpc.Response{Error: "unknown operation"}
	}
	state := s.store.Snapshot()
	var p projects.Project
	for _, candidate := range state.Projects {
		if candidate.ID == q.Project && q.Project != "" {
			p = candidate
			break
		}
	}
	var id string
	var err error
	switch {
	case q.Op == "create":
		id, err = s.store.Create(q.Name, q.Root)
	case p.ID == "":
		err = errors.New("unknown project")
	case p.Archived && q.Op != "screen" && q.Op != "messages" && !(q.Op == "archive" && !q.Archived):
		err = errors.New("project archived")
	case q.Op == "select":
		// The UI owns selection.
	case q.Op == "archive":
		err = s.store.Archive(p.ID, q.Archived)
	case q.Op == "update":
		err = s.store.Update(p.ID, q.Name, q.Instructions, q.Memory)
	case q.Op == "addFeature":
		id, err = s.store.AddFeature(p.ID, q.Title, q.Notes)
	case q.Op == "updateFeature":
		err = s.store.UpdateFeature(p.ID, q.Feature, q.Title, q.Notes, q.Status)
	case q.Op == "start":
		id, err = s.start(p, q)
	default:
		t, ok := p.Thread(q.Thread)
		if !ok || t.Pane == "" || (q.Feature != "" && !inFeature(p, q.Feature, t.ID)) {
			err = errors.New("unknown thread in project")
		} else if q.Op == "setPrimary" {
			err = s.store.SetPrimary(p.ID, t.ID)
		} else {
			return s.execute(p, t, q)
		}
	}
	out := snapshot(s.store.Snapshot())
	out.ID = id
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

func inFeature(p projects.Project, feature, thread string) bool {
	for _, f := range p.Features {
		if f.ID == feature {
			if thread == "" {
				return true
			}
			for _, t := range f.Threads {
				if t.ID == thread {
					return true
				}
			}
		}
	}
	return false
}

func (s *Server) start(p projects.Project, q rpc.Request) (string, error) {
	if q.Feature != "" && !inFeature(p, q.Feature, "") {
		return "", errors.New("unknown feature in project")
	}
	switch q.Agent {
	case "codex", "claude", "agy", "pi":
	default:
		return "", errors.New("invalid agent")
	}
	handle, err := s.run.Start(p.Root, q.Agent)
	if err != nil || strings.TrimSpace(handle) == "" {
		return "", errors.New("thread start failed")
	}
	var id string
	if q.Feature == "" {
		id, err = s.store.AddPrimary(p.ID, q.Agent, handle)
	} else {
		id, err = s.store.AddThread(p.ID, q.Feature, q.Agent, handle)
	}
	if err != nil {
		return "", err
	}
	if q.Text != "" && s.run.Send(handle, q.Text) != nil {
		return id, errors.New("thread saved, first message delivery uncertain")
	}
	return id, nil
}

func (s *Server) execute(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	var out rpc.Response
	var err error
	switch q.Op {
	case "send":
		err = s.run.Send(t.Pane, q.Text)
	case "key":
		err = s.run.Key(t.Pane, q.Key)
	case "screen":
		out.Text, err = s.run.Screen(t.Pane)
	case "messages":
		out.Messages, err = s.run.Messages(p.Root, t.Agent, t.Pane)
		if err != nil {
			return rpc.Response{Error: "no unambiguous current session record"}
		}
	}
	// Runner diagnostics and partial output can contain private handles.
	if err != nil {
		return rpc.Response{Error: q.Op + " failed"}
	}
	return out
}

func directories(root string) rpc.Response {
	var err error
	if root == "" {
		root, err = os.UserHomeDir()
	}
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	out := rpc.Response{Root: root, Dirs: []string{}}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out.Dirs = append(out.Dirs, filepath.Join(root, e.Name()))
		}
	}
	return out
}

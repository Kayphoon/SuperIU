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
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

type Runner struct {
	Start    func(harness.Spec) (string, error)
	Send     func(handle, text string) error
	Key      func(handle, key string) error
	Screen   func(handle string) (string, error)
	Messages func(root, agent, handle, after string) (harness.Page, error)
	// Observe looks at many threads at once. Session is the provider's ID.
	Observe func(handles []string) ([]harness.Observation, error)
	Session func(handle string) string
}

type Server struct {
	mu         sync.Mutex
	store      *projects.Store
	run        Runner
	live       liveState
	background sync.WaitGroup
}

func New(store *projects.Store, run Runner) *Server {
	return &Server{store: store, run: run, live: newLive()}
}

// Wait returns once every message being delivered has ended.
func (s *Server) Wait() { s.background.Wait() }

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
func (s *Server) snapshot() rpc.Response {
	// Take the cursor first. A change in between then shows up at the next watch.
	s.live.mu.Lock()
	cursor := s.live.cursor()
	view := make(map[string]rpc.Live, len(s.live.records))
	for id, r := range s.live.records {
		if r.view.Thread != "" {
			view[id] = r.view
		}
	}
	s.live.mu.Unlock()
	state := s.store.Snapshot()
	for i := range state.Projects {
		state.Projects[i].EachThread(func(t *projects.Thread) {
			if len(t.Queue) > 0 {
				// The queue on disk is newer than the last look.
				v := view[t.ID]
				if v.Thread == "" {
					v.Thread, v.State = t.ID, "starting"
				}
				v.Queue = t.Queue
				view[t.ID] = v
			} else if v, ok := view[t.ID]; ok {
				v.Queue = nil
				view[t.ID] = v
			}
			t.Pane, t.Queue, t.Seen = t.ID, nil, 0
		})
	}
	data, _ := json.Marshal(state)
	sum := sha256.Sum256(data)
	return rpc.Response{State: &state, Revision: hex.EncodeToString(sum[:]), Protocol: rpc.Protocol, Cursor: cursor, Live: view}
}

func (s *Server) call(q rpc.Request) rpc.Response {
	switch q.Op {
	case "dirs":
		return directories(q.Root)
	case "snapshot":
		return s.snapshot()
	case "watch":
		return s.watch(q)
	case "hook":
		return s.hook(q)
	case "select", "screen", "messages", "seen", "send", "key", "resend", "discard":
		// Read the last committed state even while an agent is starting. Input
		// takes its own thread's lock only.
	case "create", "archive", "update", "addFeature", "updateFeature", "setPrimary", "start":
		// Serialize revision check through persistence and optional first send.
		s.mu.Lock()
		defer s.mu.Unlock()
		current := s.snapshot()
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
	s.live.bump()
	out := s.snapshot()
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
	handle, err := s.run.Start(harness.Spec{Root: p.Root, Agent: q.Agent})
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
	// The CLI may still ask about signing in or trusting the folder, and would
	// take this text as the answer. It is typed once the input box is there.
	if q.Text != "" {
		if err := s.enqueue(id, q.Text); err != nil {
			return id, errors.New("thread saved, first message delivery uncertain")
		}
	}
	s.live.poke()
	return id, nil
}

func (s *Server) execute(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	var out rpc.Response
	var err error
	switch q.Op {
	case "send":
		return s.send(t, q.Text)
	case "seen":
		now := time.Now().UnixMilli()
		err = s.store.ChangeThread(t.ID, func(t *projects.Thread) error { t.Seen = now; return nil })
		s.live.poke()
	case "resend", "discard":
		err = s.queued(t, q)
	case "key":
		lock := s.live.thread(t.ID)
		lock.Lock()
		err = s.run.Key(t.Pane, q.Key)
		lock.Unlock()
		s.live.poke()
	case "screen":
		out.Text, err = s.run.Screen(t.Pane)
	case "messages":
		page, err := s.run.Messages(p.Root, t.Agent, t.Pane, q.After)
		if err != nil {
			return rpc.Response{Error: "no unambiguous current session record"}
		}
		return rpc.Response{Messages: page.Messages, Next: page.Next, Reset: page.Reset, More: page.More}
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

package server

import (
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// How long Quiesce waits for the sweep to look at the threads again.
var lookWithin = 10 * time.Second

// admit runs one request unless superiud is about to be replaced.
func (s *Server) admit(q rpc.Request) rpc.Response {
	if q.Reads() {
		return s.once(q)
	}
	s.gate.RLock()
	defer s.gate.RUnlock()
	if s.draining.Load() {
		return rpc.Response{Error: "superiud is restarting for an update, try again in a moment"}
	}
	return s.once(q)
}

// selfUpdate checks for a release at once.
func (s *Server) selfUpdate() rpc.Response {
	if s.Update == nil {
		return rpc.Response{Error: "this superiud does not update itself"}
	}
	text, err := s.Update()
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	return rpc.Response{Text: text}
}

// Quiesce holds new work off and reports whether nothing is running. When it
// is, work stays held off until release is called or the process ends.
func (s *Server) Quiesce() (release func(), ok bool) {
	if !s.draining.CompareAndSwap(false, true) {
		return nil, false
	}
	release = func() {
		s.draining.Store(false)
		s.live.poke()
	}
	// Writes that got in before have finished once the gate was free.
	s.gate.Lock()
	s.gate.Unlock()
	// The first look may have begun before the gate shut.
	if !s.lookAgain(2) || s.busy() {
		release()
		return nil, false
	}
	return release, true
}

func (s *Server) lookAgain(n uint64) bool {
	s.live.mu.Lock()
	want := s.live.looks + n
	s.live.mu.Unlock()
	for deadline := time.Now().Add(lookWithin); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		s.live.poke()
		s.live.mu.Lock()
		seen := s.live.looks
		s.live.mu.Unlock()
		if seen >= want {
			return true
		}
	}
	return false
}

// busy reports work that a restart would cut off or lose sight of. Terminals
// outlive superiud, but a turn that ends unwatched may never be reported, and
// an ACP session ends with the process.
func (s *Server) busy() bool {
	s.tidier.mu.Lock()
	tidying := s.tidier.project != ""
	s.tidier.mu.Unlock()
	if tidying {
		return true
	}
	state := s.store.Snapshot()
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if len(s.live.started) > 0 {
		return true
	}
	for _, t := range threads(state) {
		// A message half typed would come back as uncertain. Queued ones are
		// on disk and are delivered after the restart.
		for _, m := range t.Queue {
			if m.State == "sending" {
				return true
			}
		}
		if s.run.Observe == nil {
			continue
		}
		r := s.live.records[t.ID]
		if r == nil || r.delivering {
			return true
		}
		switch r.view.State {
		case "working", "starting":
			return true
		case "needs_you":
			// A terminal keeps its dialog. An ACP permission request is lost.
			if t.Agent == "agy-acp" {
				return true
			}
		}
	}
	return false
}

package server

import (
	"strings"
	"sync"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const keptCalls = 1000

type call struct {
	done chan struct{}
	resp rpc.Response
}

// calls remembers recent writes, so that a client whose connection broke can
// ask what became of one without doing it again.
type calls struct {
	mu    sync.Mutex
	known map[string]*call
	order []string
}

func (s *Server) once(q rpc.Request) rpc.Response {
	if q.RequestID == "" || q.Reads() {
		return s.call(q)
	}
	s.calls.mu.Lock()
	c := s.calls.known[q.RequestID]
	if c != nil {
		s.calls.mu.Unlock()
		<-c.done
		return c.resp
	}
	// A retry that is unknown here never arrived, unless superiud restarted
	// since. New threads and tasks are also known on disk.
	if q.Retry && !s.live.sameRun(q.Cursor) && !safeRetry(q) {
		s.calls.mu.Unlock()
		return rpc.Response{Error: "result unknown"}
	}
	c = &call{done: make(chan struct{})}
	s.calls.known[q.RequestID] = c
	s.calls.order = append(s.calls.order, q.RequestID)
	if len(s.calls.order) > keptCalls {
		delete(s.calls.known, s.calls.order[0])
		s.calls.order = s.calls.order[1:]
	}
	s.calls.mu.Unlock()
	defer close(c.done)
	c.resp = s.call(q)
	return c.resp
}

// safeRetry reports writes that may be repeated after a lost answer even if
// superiud restarted: reads, naturally idempotent overwrites, and writes whose
// request ID is stored with their effect on disk.
func safeRetry(q rpc.Request) bool {
	if q.Op == "lead" {
		switch q.Event {
		case "start", "status", "read", "projects", "tell",
			"remember", "edit_memory", "add_files":
			return true
		}
		return false
	}
	switch q.Op {
	case "start", "addFeature", "remember", "editMemory", "mcpAdd", "mcpEdit",
		"updateContext", "addFile", "pinFile", "removeFile", "writeFile",
		"enqueue", "steer", "editQueued", "discard", "resend", "resumeQueue":
		return true
	}
	return false
}

func (l *liveState) sameRun(cursor string) bool {
	epoch, _, _ := strings.Cut(cursor, ":")
	return epoch == l.epoch
}

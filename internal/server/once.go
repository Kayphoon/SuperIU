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
	if q.Retry && !s.live.sameRun(q.Cursor) {
		safeLead := q.Op == "lead" && (q.Event == "start" || q.Event == "status" || q.Event == "read" || q.Event == "projects" || q.Event == "tell")
		if q.Op != "start" && q.Op != "addFeature" && !safeLead {
			s.calls.mu.Unlock()
			return rpc.Response{Error: "result unknown"}
		}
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

func (l *liveState) sameRun(cursor string) bool {
	epoch, _, _ := strings.Cut(cursor, ":")
	return epoch == l.epoch
}

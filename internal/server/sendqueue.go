package server

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// appendQueued stores one durable outgoing message. The caller must hold the
// thread lock. An explicit id makes retries of the same message idempotent on
// disk, so a reconnect or a second tab cannot enqueue it twice.
func (s *Server) appendQueued(p projects.Project, t projects.Thread, id, text string, front bool) (string, bool, error) {
	if fresh := s.project(p.ID); fresh.ID != "" {
		p = fresh
		if cur, ok := p.Thread(t.ID); ok {
			t = cur
		}
	}
	if id == "" {
		id = rand.Text()
	}
	attached, brief := s.attach(p, t, text)
	existing := false
	err := s.store.Change(p.ID, func(p *projects.Project) error {
		if t.ID == p.PrimaryID {
			p.MarkTidyDue(time.Now().UnixMilli())
		}
		return p.ChangeThread(t.ID, func(t *projects.Thread) {
			for _, m := range t.Queue {
				if m.ID == id {
					existing = true
					return
				}
			}
			briefed(p, t.ID, brief)
			if len(t.Queue) == 0 {
				t.QueuePaused = false
			}
			item := projects.Outgoing{ID: id, Text: attached, State: "queued"}
			if front {
				t.Queue = append([]projects.Outgoing{item}, t.Queue...)
			} else {
				t.Queue = append(t.Queue, item)
			}
		})
	})
	return id, existing, err
}

// enqueueMessage adds text to the durable queue. It never types into the
// terminal itself; the normal sweep delivers items in order once the CLI can
// accept them, preserving every existing dedup and acknowledgement path.
func (s *Server) enqueueMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text := strings.TrimSpace(q.Text)
	if text == "" || strings.ContainsAny(text, "\x00\x1b") {
		return rpc.Response{Error: "invalid prompt"}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	state := s.view(t.ID).State
	switch {
	case state == "needs_you":
		return rpc.Response{Error: "thread waits for a choice"}
	case state == "ended" || t.Pane == "" && !s.live.isStarting(t.ID):
		return rpc.Response{Error: "thread ended"}
	}
	id, _, err := s.appendQueued(p, t, strings.TrimSpace(q.Item), text, false)
	if err != nil {
		s.live.bump()
		s.live.poke()
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "waiting", ID: id}
}

// steerMessage is the explicit "interrupt and say this next" action. It only
// touches the same thread: it stops the current turn (never answers a pending
// approval dialog), puts the message at the head of that thread's queue and
// lets the normal delivery path type it once the CLI is ready.
func (s *Server) steerMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text := strings.TrimSpace(q.Text)
	if text == "" || strings.ContainsAny(text, "\x00\x1b") {
		return rpc.Response{Error: "invalid prompt"}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	state := s.view(t.ID).State
	switch {
	case state == "needs_you":
		lock.Unlock()
		return rpc.Response{Error: "thread waits for a choice"}
	case state == "ended" || t.Pane == "" && !s.live.isStarting(t.ID):
		lock.Unlock()
		return rpc.Response{Error: "thread ended"}
	}
	if state != "working" && state != "starting" {
		lock.Unlock()
		return s.send(p, t, text)
	}
	stoppedAt := int64(0)
	if state == "working" {
		stoppedAt = time.Now().UnixMilli()
		if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
			if current.Busy && current.BusyAt == t.BusyAt && current.Pane == t.Pane {
				current.StoppedAt = stoppedAt
			}
			return nil
		}); err != nil {
			lock.Unlock()
			return rpc.Response{Error: "steer failed"}
		}
		if err := s.run.Interrupt(t.Pane); err != nil {
			// Never downgrade an explicit interject into a silent queue send.
			s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
				if current.StoppedAt == stoppedAt {
					current.StoppedAt = t.StoppedAt
				}
				return nil
			})
			lock.Unlock()
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "steer failed"}
		}
	}
	id, _, err := s.appendQueued(p, t, strings.TrimSpace(q.Item), text, true)
	if err == nil {
		s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
			current.QueuePaused = false
			return nil
		})
	}
	lock.Unlock()
	if err != nil {
		s.live.bump()
		s.live.poke()
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "waiting", ID: id}
}

// editQueuedMessage updates one pending item without delivering or retrying
// it. An uncertain item stays uncertain so a crash-time delivery is not
// silently repeated.
func (s *Server) editQueuedMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text := strings.TrimSpace(q.Text)
	if text == "" || strings.ContainsAny(text, "\x00\x1b") {
		return rpc.Response{Error: "invalid prompt"}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		for i := range current.Queue {
			if current.Queue[i].ID != q.Item {
				continue
			}
			if current.Queue[i].State == "sending" {
				return errors.New("message is being delivered")
			}
			current.Queue[i].Text = text
			return nil
		}
		return errors.New("unknown queued message")
	})
	if err != nil {
		s.live.bump()
		s.live.poke()
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "edited", ID: q.Item}
}

// resumeQueueMessage lets the user explicitly continue delivering messages
// that were paused by Stop.
func (s *Server) resumeQueueMessage(p projects.Project, t projects.Thread) rpc.Response {
	if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		current.QueuePaused = false
		return nil
	}); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "resumed"}
}

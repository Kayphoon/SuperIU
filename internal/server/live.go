package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	sweepEvery = time.Second
	watchFor   = 25 * time.Second
	settleMS   = 4000 // a turn must stay finished this long
	quietMS    = 1500 // a called tool may be waiting for approval after this
	retryMS    = 3000
)

// record is everything known about one thread between two looks. The view is
// derived from it and lost on a restart, except the queue and Seen.
type record struct {
	hook             string // the last hook word: start, prompt, stop, ask
	hookAt, hookSize int64
	size, sizeAt     int64
	ready            bool
	sent             bool // a message went in, so silence is no longer idle
	screen           string
	screenAt         int64
	stillSince       int64
	retryAt          int64
	delivering       bool
	view             rpc.Live
}

type liveState struct {
	mu      sync.Mutex
	records map[string]*record
	epoch   string
	version int64
	changed chan struct{}
	kick    chan struct{}
	closed  chan struct{}
	locks   map[string]*sync.Mutex
}

func newLive() liveState {
	return liveState{
		records: map[string]*record{}, epoch: rand.Text()[:8], version: 1, changed: make(chan struct{}),
		kick: make(chan struct{}, 1), closed: make(chan struct{}), locks: map[string]*sync.Mutex{},
	}
}

func (l *liveState) record(id string) *record {
	r := l.records[id]
	if r == nil {
		r = &record{hookSize: -1}
		l.records[id] = r
	}
	return r
}

// thread serializes everything typed into one terminal. Other threads go on.
func (l *liveState) thread(id string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locks[id] == nil {
		l.locks[id] = new(sync.Mutex)
	}
	return l.locks[id]
}

func (l *liveState) bump() {
	l.mu.Lock()
	l.bumpLocked()
	l.mu.Unlock()
}

func (l *liveState) bumpLocked() {
	l.version++
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *liveState) cursor() string { return fmt.Sprintf("%s:%d", l.epoch, l.version) }

func (l *liveState) poke() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// Run looks at the threads until ctx ends. Without it the server still
// answers, but every thread reads as unknown.
func (s *Server) Run(ctx context.Context) {
	s.recoverQueues()
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		s.sweep()
		select {
		case <-ctx.Done():
			close(s.live.closed)
			return
		case <-tick.C:
		case <-s.live.kick:
		}
	}
}

// A message that was being typed when superiud stopped may have arrived.
func (s *Server) recoverQueues() {
	for _, t := range threads(s.store.Snapshot()) {
		for _, m := range t.Queue {
			if m.State == "sending" {
				s.setQueued(t.ID, m.ID, "uncertain")
			}
		}
	}
}

func threads(state projects.State) []projects.Thread {
	var out []projects.Thread
	for i := range state.Projects {
		if !state.Projects[i].Archived {
			state.Projects[i].EachThread(func(t *projects.Thread) {
				if t.Pane != "" {
					out = append(out, *t)
				}
			})
		}
	}
	return out
}

// sweep looks once at every thread and publishes what changed.
func (s *Server) sweep() {
	if s.run.Observe == nil {
		return
	}
	all := threads(s.store.Snapshot())
	handles := make([]string, len(all))
	for i, t := range all {
		handles[i] = t.Pane
	}
	var seen []harness.Observation
	if len(all) > 0 {
		var err error
		if seen, err = s.run.Observe(handles); err != nil {
			return // Keep the last view. hc may be restarting.
		}
	}
	now := time.Now().UnixMilli()
	known := map[string]bool{}
	changed := false
	var deliver []projects.Thread
	for i, t := range all {
		known[t.ID] = true
		// Judge a copy, because reading a screen can take seconds. Only this
		// function writes the fields that it copies back.
		s.live.mu.Lock()
		r := *s.live.record(t.ID)
		s.live.mu.Unlock()
		view := r.judge(now, t, seen[i], func() string {
			text, err := s.run.Screen(t.Pane)
			if err != nil {
				return ""
			}
			return text
		})
		s.live.mu.Lock()
		kept := s.live.record(t.ID)
		if kept.hookAt == r.hookAt {
			kept.hookSize, kept.screenAt = r.hookSize, r.screenAt
		}
		kept.size, kept.sizeAt, kept.screen, kept.stillSince = r.size, r.sizeAt, r.screen, r.stillSince
		kept.ready = kept.ready || r.ready
		if !reflect.DeepEqual(view, kept.view) {
			kept.view, changed = view, true
		}
		switch view.State {
		case "idle", "done", "working", "error":
			if len(t.Queue) > 0 && t.Queue[0].State == "queued" && !kept.delivering && now >= kept.retryAt {
				kept.delivering = true
				deliver = append(deliver, t)
			}
		}
		s.live.mu.Unlock()
	}
	s.live.mu.Lock()
	for id := range s.live.records {
		if !known[id] {
			delete(s.live.records, id)
			changed = true
		}
	}
	if changed {
		s.live.bumpLocked()
	}
	s.live.mu.Unlock()
	for _, t := range deliver {
		s.background.Add(1)
		go func() {
			defer s.background.Done()
			s.deliver(t)
		}()
	}
}

// judge turns the evidence into one state. The order is the order of trust:
// hc says the program ended, the agent's own report, its session record, and
// last the screen, which only ever shows that something waits for the user.
func (r *record) judge(now int64, t projects.Thread, o harness.Observation, screen func() string) rpc.Live {
	v := rpc.Live{Thread: t.ID, Step: o.Turn.Step, Reply: o.Turn.Reply, Queue: t.Queue, Todos: o.Todos, Size: o.Size}
	if o.Size != r.size {
		r.size, r.sizeAt = o.Size, now
	}
	if r.hookSize < 0 {
		r.hookSize = o.Size
	}
	set := func(state string, since int64) rpc.Live {
		if since == 0 {
			since = r.view.Since
			if r.view.State != state || since == 0 {
				since = now
			}
		}
		v.State, v.Since = state, since
		if state != "working" {
			v.Step = ""
		}
		return v
	}
	if o.Ended {
		return set("ended", 0)
	}
	if o.Unclear {
		if now-t.CreatedAt < 15000 {
			return set("starting", t.CreatedAt)
		}
		return set("unknown", 0)
	}
	// look re-reads the screen at most every quietMS.
	look := func() (*harness.Ask, bool) {
		if now-r.screenAt >= quietMS {
			text := screen()
			if text != r.screen {
				r.stillSince = now
			}
			r.screen, r.screenAt = text, now
		}
		return harness.ReadScreen(r.screen)
	}
	waits := func() rpc.Live {
		v.Ask, v.Terminal = look()
		v.Terminal = v.Terminal || v.Ask == nil
		return set("needs_you", 0)
	}

	turn := o.Turn
	word, at := turn.State, turn.At
	if o.Program != "" {
		switch o.Program {
		case "blocked":
			return waits()
		case "working", "error":
			word, at = o.Program, o.ProgramAt
		case "done":
			word, at = "done", o.ProgramAt
		case "idle":
			r.ready = true
			// Idle is said both before the first turn and after the last.
			if word == "working" && turn.At <= o.ProgramAt {
				word, at = "done", o.ProgramAt
			}
		}
	}
	switch r.hook {
	case "ask":
		if r.hookSize == o.Size {
			return waits()
		}
	case "prompt":
		if r.hookAt > at {
			word, at = "working", r.hookAt
		}
	case "stop":
		if r.hookAt > at {
			word, at = "done", r.hookAt
		}
	}
	if turn.Asks {
		return waits()
	}
	switch word {
	case "working":
		r.ready = true
		if turn.Pending && now-r.sizeAt > quietMS {
			if ask, terminal := look(); ask != nil || terminal {
				return waits()
			}
		}
		return set("working", at)
	case "error":
		r.ready = true
		return set("error", at)
	case "done":
		r.ready = true
		if now-at < settleMS {
			return set("working", 0)
		}
		if at <= t.Seen {
			return set("idle", at)
		}
		return set("done", at)
	}
	// No turn so far. The CLI may still draw its first screen or ask about
	// trusting the folder.
	if r.ready && (!r.sent || o.Program == "idle") {
		return set("idle", 0)
	}
	ask, terminal := look()
	if ask != nil || terminal {
		return waits()
	}
	if r.sent {
		return set("unknown", 0)
	}
	if strings.TrimSpace(r.screen) != "" && now-r.stillSince >= quietMS {
		r.ready = true
		return set("idle", 0)
	}
	return set("starting", t.CreatedAt)
}

// hook takes one report from a Claude session that superiud started.
func (s *Server) hook(q rpc.Request) rpc.Response {
	word := map[string]string{"SessionStart": "start", "UserPromptSubmit": "prompt", "PermissionRequest": "ask", "Notification": "ask", "Stop": "stop"}[q.Event]
	if q.Session == "" || word == "" || s.run.Session == nil {
		return rpc.Response{}
	}
	for _, t := range threads(s.store.Snapshot()) {
		if t.Agent != "claude" || s.run.Session(t.Pane) != q.Session {
			continue
		}
		s.live.mu.Lock()
		r := s.live.record(t.ID)
		if word == "start" {
			r.ready = true
		} else {
			// The size is taken at the next look, which follows at once.
			r.hook, r.hookAt, r.hookSize = word, time.Now().UnixMilli(), -1
			r.screenAt = 0
		}
		s.live.mu.Unlock()
		s.live.poke()
		return rpc.Response{}
	}
	return rpc.Response{}
}

func (s *Server) setQueued(thread, item, state string) error {
	return s.store.ChangeThread(thread, func(t *projects.Thread) error {
		for i := range t.Queue {
			if t.Queue[i].ID == item {
				if state == "" {
					t.Queue = append(t.Queue[:i:i], t.Queue[i+1:]...)
				} else {
					t.Queue[i].State = state
				}
				return nil
			}
		}
		return errors.New("unknown queued message")
	})
}

func (s *Server) enqueue(thread, text string) error {
	return s.store.ChangeThread(thread, func(t *projects.Thread) error {
		t.Queue = append(t.Queue, projects.Outgoing{ID: rand.Text(), Text: text, State: "queued"})
		return nil
	})
}

// deliver types the first queued message once. Only a refusal before typing
// puts it back. Everything else that fails waits for the user.
func (s *Server) deliver(t projects.Thread) {
	m := t.Queue[0]
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	defer func() {
		s.live.mu.Lock()
		s.live.record(t.ID).delivering = false
		s.live.bumpLocked()
		s.live.mu.Unlock()
		s.live.poke()
	}()
	if s.setQueued(t.ID, m.ID, "sending") != nil {
		return
	}
	err := s.run.Send(t.Pane, m.Text)
	switch {
	case err == nil:
		s.markSent(t.ID)
		s.setQueued(t.ID, m.ID, "")
	case errors.Is(err, harness.ErrNotSent):
		s.live.mu.Lock()
		s.live.record(t.ID).retryAt = time.Now().UnixMilli() + retryMS
		s.live.mu.Unlock()
		s.setQueued(t.ID, m.ID, "queued")
	default:
		s.setQueued(t.ID, m.ID, "uncertain")
	}
}

func (s *Server) markSent(thread string) {
	s.live.mu.Lock()
	r := s.live.record(thread)
	r.sent, r.screenAt = true, 0
	s.live.mu.Unlock()
}

func (s *Server) view(thread string) rpc.Live {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if r := s.live.records[thread]; r != nil {
		return r.view
	}
	return rpc.Live{}
}

// send types into a thread now, or queues the text while its CLI starts. A
// thread that shows a choice takes no text, because it would answer that.
func (s *Server) send(t projects.Thread, text string) rpc.Response {
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	state := s.view(t.ID).State
	if state == "needs_you" {
		return rpc.Response{Error: "thread waits for a choice"}
	}
	if current := s.thread(t.ID); state == "starting" || len(current.Queue) > 0 {
		if err := s.enqueue(t.ID, text); err != nil {
			return rpc.Response{Error: err.Error()}
		}
		s.live.bump()
		s.live.poke()
		return rpc.Response{Delivery: "queued"}
	}
	err := s.run.Send(t.Pane, text)
	if errors.Is(err, harness.ErrNotSent) {
		return rpc.Response{Error: "message not sent"}
	}
	if err != nil {
		return rpc.Response{Error: "send failed", Delivery: "uncertain"}
	}
	s.markSent(t.ID)
	s.live.poke()
	if state == "working" {
		return rpc.Response{Delivery: "queued"}
	}
	return rpc.Response{Delivery: "sent"}
}

func (s *Server) thread(id string) projects.Thread {
	state := s.store.Snapshot()
	for _, p := range state.Projects {
		if t, ok := p.Thread(id); ok {
			return t
		}
	}
	return projects.Thread{}
}

// queued edits a message that could not be confirmed.
func (s *Server) queued(t projects.Thread, q rpc.Request) error {
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	state := "queued"
	if q.Op == "discard" {
		state = ""
	}
	err := s.setQueued(t.ID, q.Item, state)
	s.live.bump()
	s.live.poke()
	return err
}

// watch waits for a change after q.Cursor and returns the whole view. The
// state is small, so there is no separate path for a cursor that is too old.
func (s *Server) watch(q rpc.Request) rpc.Response {
	timeout := time.NewTimer(watchFor)
	defer timeout.Stop()
	for {
		s.live.mu.Lock()
		same, changed := q.Cursor == s.live.cursor(), s.live.changed
		s.live.mu.Unlock()
		if !same {
			break
		}
		select {
		case <-changed:
			continue
		case <-timeout.C:
		case <-s.live.closed:
		}
		break
	}
	return s.snapshot()
}

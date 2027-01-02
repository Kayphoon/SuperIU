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
	quietMS    = 1500 // a called tool may be waiting for approval after this
	retryMS    = 3000
)

// Tests shorten these two.
var (
	settleMS        = int64(4000) // a turn must stay finished this long
	mergeMS         = int64(8000) // threads that stop within this go into one report
	recoverSettleMS = int64(900)  // let an old terminal settle before a queued thread restarts
	reviveSettleMS  = int64(700)  // and before an explicit revive reuses the same thread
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
	recoverAt        int64
	recoverFails     int
	recoverStopped   bool
	recoverErr       string
	endedAt          int64
	delivering       bool
	recovering       bool
	sendingTurn      string // visible to commands that run before hc acknowledges Send
	queueTurn        string // turn the input in flight opens, if the previous one has already finished
	heldTurn         string // queueTurn of a send that hc refused, kept for the retry
	view             rpc.Live
	turnEnd          int64  // when the last turn is known to have ended
	settling         bool   // the turn just ended, but may go on
	answered         string // the last question answered, and when
	answeredAt       int64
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
	started map[string]bool // threads whose program is being started
}

func newLive() liveState {
	return liveState{
		records: map[string]*record{}, epoch: rand.Text()[:8], version: 1, changed: make(chan struct{}),
		kick: make(chan struct{}, 1), closed: make(chan struct{}), locks: map[string]*sync.Mutex{}, started: map[string]bool{},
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

func (l *liveState) endedAtOf(id string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.records[id]; r != nil {
		return r.endedAt
	}
	return 0
}

func (l *liveState) starting(id string, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if on {
		l.started[id] = true
	} else {
		delete(l.started, id)
	}
}

func (l *liveState) isStarting(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.started[id]
}

// forget drops what was seen of a program that another one replaced.
func (l *liveState) forget(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.records, id)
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
	defer s.tidier.cancel()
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
		if s.run.Tidy != nil {
			s.scanTidy(s.store.Snapshot())
		}
		return
	}
	state := s.store.Snapshot()
	all := threads(state)
	byThread := map[string]*projects.Project{}
	for i := range state.Projects {
		p := &state.Projects[i]
		p.EachThread(func(t *projects.Thread) { byThread[t.ID] = p })
	}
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
	var recover []projects.Thread
	news := make(map[string]news, len(all))
	for i, t := range all {
		known[t.ID] = true
		if len(t.Queue) > 0 {
			s.pruneDoneAskHeads(byThread[t.ID].ID, t.ID)
		}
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
		n := newsOf(kept.view.State, view, seen[i], r)
		// A delivery may have begun while the screen was read.
		n.sendingTurn, n.queueTurn = kept.sendingTurn, kept.queueTurn
		news[t.ID] = n
		if view.State == "ended" {
			if kept.endedAt == 0 {
				kept.endedAt = now
			}
		} else {
			kept.endedAt = 0
		}
		if !reflect.DeepEqual(view, kept.view) {
			kept.view, changed = view, true
		}
		switch view.State {
		case "idle", "done", "working", "error":
			if len(t.Queue) > 0 && t.Queue[0].State == "queued" && !kept.delivering && now >= kept.retryAt && canDeliver(byThread[t.ID], t, view.State) {
				kept.delivering = true
				deliver = append(deliver, t)
			}
		case "ended":
			if !kept.recovering && !kept.recoverStopped && kept.endedAt != 0 && now-kept.endedAt >= recoverSettleMS && now >= kept.recoverAt && s.canAutoRecoverEnded(byThread[t.ID], t, view.State) {
				kept.recovering = true
				kept.recoverAt = now + retryMS
				recover = append(recover, t)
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
	s.advance(state, news, now)
	s.scanTidy(state)
	for _, t := range deliver {
		s.background.Add(1)
		go func() {
			defer s.background.Done()
			s.deliver(byThread[t.ID].ID, t)
		}()
	}
	for _, t := range recover {
		s.background.Add(1)
		go func() {
			defer s.background.Done()
			s.autoRecoverEndedQueue(byThread[t.ID].ID, t)
		}()
	}
}

// canAutoRecoverEnded reports whether a known-ended thread may safely reopen
// itself for a queued user/steer item. Explicit pause/stop, pending choices,
// unknown identity, sending/uncertain items and terminal payloads never
// trigger this path.
func (s *Server) canAutoRecoverEnded(p *projects.Project, t projects.Thread, state string) bool {
	if p == nil || p.Archived || p.Held != "" || p.NextID != "" || state != "ended" {
		return false
	}
	if t.Pane == "" || t.QueuePaused || t.StoppedAt != 0 || t.Record == "" || len(t.Queue) == 0 {
		return false
	}
	head := t.Queue[0]
	return head.State == "queued" && (head.Mode == "user" || head.Mode == "steer")
}

// autoRecoverEndedQueue reopens one ended thread in place after a queued item
// was left behind by an unexpected exit. Thread lock serializes same-thread
// revival; no global queueIDs lock is held across Start/IO. Failures back off
// (5s, 20s) and stop after 3 tries with a visible recoverable QueueRecoverError.
func (s *Server) autoRecoverEndedQueue(projectID string, scheduled projects.Thread) {
	defer func() {
		s.live.mu.Lock()
		s.live.record(scheduled.ID).recovering = false
		s.live.bumpLocked()
		s.live.mu.Unlock()
		s.live.poke()
	}()
	lock := s.live.thread(scheduled.ID)
	lock.Lock()
	defer lock.Unlock()
	p := s.project(projectID)
	if p.ID == "" {
		return
	}
	t, ok := p.Thread(scheduled.ID)
	if !ok || t.Pane == "" || t.Pane != scheduled.Pane {
		return
	}
	if s.view(t.ID).State != "ended" || !s.canAutoRecoverEnded(&p, t, "ended") {
		return
	}
	if err := s.reviveForQueueLocked(p, t, rpc.Request{}); err != nil {
		now := time.Now().UnixMilli()
		s.live.mu.Lock()
		r := s.live.record(t.ID)
		r.recoverFails++
		r.recoverErr = err.Error() + "（原会话与队列已保留，可点击继续发送重试）"
		switch r.recoverFails {
		case 1:
			r.recoverAt = now + 5000
		case 2:
			r.recoverAt = now + 20000
		default:
			r.recoverStopped = true
			r.recoverAt = now
		}
		s.live.bumpLocked()
		s.live.mu.Unlock()
		return
	}
	s.live.mu.Lock()
	r := s.live.record(t.ID)
	r.recoverFails, r.recoverErr, r.recoverStopped = 0, "", false
	s.live.bumpLocked()
	s.live.mu.Unlock()
	s.live.bump()
	s.live.poke()
}

// judge turns the evidence into one state. The order is the order of trust:
// hc says the program ended, the agent's own report, its session record, and
// last the screen, which only ever shows that something waits for the user.
func (r *record) judge(now int64, t projects.Thread, o harness.Observation, screen func() string) rpc.Live {
	v := rpc.Live{Thread: t.ID, Step: o.Turn.Step, Reply: shorten(o.Turn.Reply, 600), Todos: o.Todos, Size: o.Size}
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
	r.turnEnd, r.settling = 0, false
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
		if o.Ask != nil {
			return o.Ask, false
		}
		if t.Agent == "agy-acp" {
			return nil, false
		}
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
		if v.Ask != nil {
			v.NeedsApproval = v.Ask.Approval
		} else if v.Terminal {
			// Pi's Allow/Deny selector has no structural Ask; detect it only
			// as a read-only permission signal. It stays terminal-only.
			v.NeedsApproval = harness.ScreenApprovalPending(r.screen)
		}
		return set("needs_you", 0)
	}

	turn := o.Turn
	// A generic stop hook or terminal "done" cannot turn an explicit
	// interruption into a result. A later prompt belongs to a new turn.
	if turn.State == "interrupted" && turn.At >= t.BusyAt &&
		!(r.hook == "prompt" && r.hookAt > turn.At) && !(o.Program == "working" && o.ProgramAt > turn.At) && o.Program != "blocked" {
		r.ready, r.turnEnd, v.Reply = true, turn.At, ""
		return set("idle", turn.At)
	}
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
			if t.StoppedAt == 0 && word == "working" && turn.At <= o.ProgramAt {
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
	// After a stop the record can still end with the old start event.
	// Only a return to idle or an empty prompt counts as a stopped CLI.
	if t.StoppedAt != 0 && (word == "" || at < t.BusyAt || word == "working" && at <= t.StoppedAt) && o.Program != "working" {
		if o.Program == "idle" {
			v.Reply = ""
			return set("idle", 0)
		}
		if ask, terminal := look(); ask != nil || terminal {
			return waits()
		}
		lines := strings.Split(strings.TrimSpace(r.screen), "\n")
		switch strings.TrimSpace(lines[len(lines)-1]) {
		case ">", "❯", "›":
			v.Reply = ""
			return set("idle", r.stillSince)
		}
		if word == "" {
			return set("unknown", 0)
		}
	}
	if o.Ask != nil || turn.Asks {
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
		r.ready, r.turnEnd = true, at
		return set("error", at)
	case "done":
		r.ready, r.turnEnd = true, at
		if now-at < settleMS {
			r.settling = true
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
	if t.Agent == "agy-acp" {
		r.ready = true
		if !r.sent {
			return set("idle", 0)
		}
		return set("unknown", 0)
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

func editQueue(t *projects.Thread, item, state string) error {
	for i := range t.Queue {
		if t.Queue[i].ID != item {
			continue
		}
		if state == "" {
			t.Queue = append(t.Queue[:i:i], t.Queue[i+1:]...)
		} else {
			t.Queue[i].State = state
		}
		return nil
	}
	return errors.New("unknown queued message")
}

func (s *Server) setQueued(thread, item, state string) error {
	return s.store.ChangeThread(thread, func(t *projects.Thread) error {
		return editQueue(t, item, state)
	})
}

func canDeliver(p *projects.Project, t projects.Thread, state string) bool {
	if p == nil || len(t.Queue) == 0 {
		return false
	}
	// Pause gates apply to EVERY kind of queued item (user, Ask, Report, task
	// continuation), not only to user prompts.
	if t.QueuePaused || p.Held == "user" {
		return false
	}
	m := t.Queue[0]
	if a := p.Ask(m.ID); a != nil {
		// A busy CLI may defer the relay until after its current reply.
		// Wait here so BusyAt belongs to the turn that answers the relay.
		// Completed/answered Asks are stale and never (re)delivered.
		return !a.Done && (resting(state) || state == "error") && p.Held == "" && p.NextID == "" && t.ID == p.PrimaryID
	}
	if p.Report(m.ID) != nil {
		return p.Held == "" && p.NextID == "" && t.ID == p.PrimaryID && resting(state)
	}
	allowed := p.Held != "user"
	switch m.Mode {
	case "user", "steer":
		// User-queued messages stay on disk (editable/withdrawable) until the
		// current turn is no longer working. An explicit steer placed at the
		// head delivers once the interrupted turn has settled.
		return allowed && (resting(state) || state == "error")
	default:
		return allowed
	}
}

// pruneDoneAskHeads drops leading completed Ask relays without sending them so
// a stale/resolved Ask can never block later valid user messages or be redone.
func (s *Server) pruneDoneAskHeads(pid, tid string) {
	t := s.thread(tid)
	if len(t.Queue) == 0 {
		return
	}
	proj := s.project(pid)
	a := proj.Ask(t.Queue[0].ID)
	if a == nil || !a.Done {
		return
	}
	now := time.Now().UnixMilli()
	s.store.Change(pid, func(p *projects.Project) error {
		return p.ChangeThread(tid, func(th *projects.Thread) {
			for len(th.Queue) > 0 {
				qa := p.Ask(th.Queue[0].ID)
				if qa == nil || !qa.Done {
					break
				}
				th.AddQueueReceipt(th.Queue[0].ID, "discarded", now)
				th.Queue = th.Queue[1:]
			}
			if len(th.Queue) == 0 && th.QueuePauseSource != "manual" {
				th.QueuePaused = false
				th.QueuePauseSource = ""
				th.QueuePauseGen++
			}
		})
	})
	s.live.bump()
}

// deliver types the first queued message once. Only a refusal before typing
// puts it back. Everything else that fails waits for the user.
func (s *Server) deliver(project string, t projects.Thread) {
	if len(t.Queue) == 0 {
		return
	}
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
	// The user can stop or replace the main chat between a sweep and
	// delivery. A transferred report needs the new chat's own hand-over.
	p := s.project(project)
	// A system brief is attached at delivery time and consumed ONLY when Send
	// confirms it was typed. Queue items always keep the user's raw text.
	wireText := m.Text
	briefID := ""
	if m.Mode == "user" || m.Mode == "steer" {
		freshT, _ := p.Thread(t.ID)
		wireText, briefID = s.attach(p, freshT, m.Text)
	} else if l := p.Lead(); l != nil && !l.Briefed && t.ID == p.PrimaryID {
		if report := p.Report(m.ID); report != nil {
			wireText, briefID = s.attach(p, t, reportText(*report))
		} else if a := p.Ask(m.ID); a != nil {
			wireText, briefID = s.attach(p, t, relayText(*a))
		}
	}
	state := s.view(t.ID).State
	if err := s.store.Change(project, func(p *projects.Project) error {
		current, ok := p.Thread(t.ID)
		if !ok || p.Archived || current.Pane != t.Pane || len(current.Queue) == 0 ||
			current.Queue[0] != t.Queue[0] || !canDeliver(p, current, state) {
			return errors.New("queue changed")
		}
		return p.ChangeThread(t.ID, func(t *projects.Thread) {
			// User-visible queue text stays pure user text while sending.
			t.Queue[0].State = "sending"
			if t.Queue[0].Mode != "user" && t.Queue[0].Mode != "steer" && wireText != t.Queue[0].Text {
				t.Queue[0].Text = wireText
			}
		})
	}); err != nil {
		return
	}
	began := time.Now().UnixMilli()
	s.live.startDelivery(t.ID, state, s.thread(t.ID).Turn)
	defer s.live.endDelivery(t.ID)
	err := s.run.Send(t.Pane, wireText)
	switch {
	case err == nil:
		s.markSent(t.ID)
		// The evidence for the next turn, brief consumption and the
		// acknowledgement must survive a restart together, after Send succeeded.
		s.store.Change(project, func(p *projects.Project) error {
			briefed(p, t.ID, briefID)
			return p.ChangeThread(t.ID, func(t *projects.Thread) {
				recordDelivery(t, began, s.live.ackTurn(t.ID, *t))
				_ = finishQueueItem(t, m.ID, "delivered", time.Now().UnixMilli())
			})
		})
	case errors.Is(err, harness.ErrNotSent):
		s.live.refused(t.ID, s.thread(t.ID).Turn)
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

// send delivers what the user wrote. A word to the main chat ends a pause for
// too many reports in a row, and a word to a thread goes into its next report.
func (s *Server) send(p projects.Project, t projects.Thread, text string) rpc.Response {
	out := s.deliverText(p, t, text)
	if out.Error != "" && out.Delivery == "" {
		return out
	}
	s.store.Change(p.ID, func(p *projects.Project) error {
		if t.ID == p.PrimaryID {
			if out.Delivery != "waiting" { // enqueue already scheduled queued messages
				p.MarkTidyDue(time.Now().UnixMilli())
			}
			p.Loops = 0
			if p.Held == "loop" {
				p.Held = ""
			}
			return nil
		}
		return p.ChangeThread(t.ID, func(t *projects.Thread) {
			if len(t.Said) < 20 {
				t.Said = append(t.Said, shorten(text, 1000))
			}
		})
	})
	return out
}

// deliverText types into a thread now, or queues the text while its CLI
// starts. A thread that shows a choice takes no text, because it would answer.
func (s *Server) deliverText(p projects.Project, t projects.Thread, text string) rpc.Response {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\x1b") {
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
	freshP := s.project(p.ID)
	if freshP.ID != "" {
		p = freshP
	}
	if current := s.thread(t.ID); current.QueuePaused {
		return rpc.Response{Error: "发送已暂停，请先点击「继续发送」恢复队列后再发消息"}
	} else if p.Held == "user" {
		return rpc.Response{Error: "项目已暂停，请先恢复项目后再发消息"}
	} else if state == "starting" || len(current.Queue) > 0 || t.Pane == "" {
		qid, _ := queueItemIDOf("")
		_, _, err := s.appendQueued(p, t, qid, text, "user", false)
		if err != nil {
			return rpc.Response{Error: err.Error()}
		}
		s.live.bump()
		s.live.poke()
		return rpc.Response{Delivery: "waiting"}
	}
	wireText, brief := s.attach(p, t, text)
	began := time.Now().UnixMilli()
	s.live.startDelivery(t.ID, state, s.thread(t.ID).Turn)
	defer s.live.endDelivery(t.ID)
	err := s.run.Send(t.Pane, wireText)
	if errors.Is(err, harness.ErrNotSent) {
		s.live.refused(t.ID, s.thread(t.ID).Turn)
		return rpc.Response{Error: "message not sent"}
	}
	if err == nil {
		s.store.Change(p.ID, func(p *projects.Project) error {
			briefed(p, t.ID, brief)
			return p.ChangeThread(t.ID, func(t *projects.Thread) { recordDelivery(t, began, s.live.ackTurn(t.ID, *t)) })
		})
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

// The terminal can issue note or lead start before hc confirms a send. Give
// those calls the same turn as the eventual acknowledgement without making
// them wait for the lock held by Send.
func (l *liveState) startDelivery(id, state, turn string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.record(id)
	if state == "working" {
		// While the CLI is working it may queue the input, and the current
		// worker can still report progress, even synchronously from inside
		// Send. Whether this input opens a turn of its own depends on
		// whether the previous one has finished, which may be seen only
		// later. Reserve the identifier now, and let commandTurn, the
		// observation and the acknowledgement agree on it.
		r.queueTurn = rand.Text()
		if r.heldTurn != "" && r.heldTurn == turn {
			// A refused send may already have been used by commands. Its
			// retry opens the same turn, so they stay together.
			r.queueTurn = r.heldTurn
		}
		r.heldTurn = ""
		return
	}
	r.heldTurn = ""
	r.sendingTurn = rand.Text()
}

func (l *liveState) endDelivery(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.record(id)
	r.sendingTurn, r.queueTurn = "", ""
}

// refused keeps the reserved turn when hc did not take the input, if the
// thread has moved onto it.
func (l *liveState) refused(id, current string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.record(id)
	if r.queueTurn != "" && r.queueTurn == current {
		r.heldTurn = r.queueTurn
	}
}

func (l *liveState) sending(id string) (turn, queue string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.record(id)
	return r.sendingTurn, r.queueTurn
}

// commandTurn is the turn a command or observation made while an input is in
// flight belongs to. Completion evidence (FollowUpEnd, saved before the input
// was acknowledged) makes it the reserved turn, and once any caller has used
// that turn it stays so. Without evidence a queued input continues the
// current turn.
func commandTurn(t projects.Thread, sending, queue string) string {
	if sending != "" || queue == "" {
		return sending
	}
	if t.Turn == queue || t.Busy && t.FollowUpEnd != 0 && !t.FollowUp {
		return queue
	}
	return ""
}

// adoptTurn moves a thread to the turn that an input in flight opens, ahead of
// the acknowledgement, and keeps the message boundary the same way
// beginTurn would.
func adoptTurn(t *projects.Thread, turn string) {
	if t.Turn == turn {
		return
	}
	if !t.FollowUp {
		nextMessage(t)
	}
	t.Turn, t.Progress = turn, nil
}

// ackTurn is the turn the acknowledgement of Send records. A queued input
// opens the reserved turn only when a command or observation already used it.
// Otherwise the next working observation starts the turn, as before.
func (l *liveState) ackTurn(id string, t projects.Thread) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.record(id)
	if r.sendingTurn == "" && (r.queueTurn == "" || t.Turn != r.queueTurn) {
		return ""
	}
	return commandTurn(t, r.sendingTurn, r.queueTurn)
}

// A command from the terminal can precede the next working observation.
// A queued input alone is not evidence that its predecessor finished.
func followUpReady(t projects.Thread) bool {
	return t.FollowUp && (!t.Busy || t.FollowUpEnd != 0)
}

func beginFollowUp(t *projects.Thread) {
	beginTurn(t, max(time.Now().UnixMilli(), t.FollowUpEnd+1), rand.Text())
}

// A queued delivery opens a slot for its transcript record, but doesn't
// advance the batch or discard progress. Keep that binding when the CLI
// eventually starts the queued turn, even if the page then lags or is gone.
func recordDelivery(t *projects.Thread, began int64, turn string) {
	if turn == "" {
		nextMessage(t)
		t.FollowUp = true
		return
	}
	t.FollowUp = false // a fresh delivery supersedes any pending binding
	beginTurn(t, began, turn)
}

func nextMessage(t *projects.Thread) {
	if t.TurnMessage != "" {
		t.PriorMessage, t.TurnMessage = t.TurnMessage, ""
	}
}

func beginTurn(t *projects.Thread, began int64, turn string) {
	if t.Turn != turn {
		if !t.FollowUp {
			nextMessage(t)
		}
		t.Turn, t.Progress = turn, nil
	}
	t.Busy, t.BusyAt, t.StoppedAt = true, began, 0
	t.FollowUp, t.FollowUpEnd = false, 0
}

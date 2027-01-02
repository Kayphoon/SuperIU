package server

import (
	"crypto/rand"
	"slices"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	maxLoops = 10   // reports in a row before the user is asked
	stopMS   = 8000 // allow a normal result to arrive after a stop
)

// news is what one look at a thread means for the project.
type news struct {
	prev, state, reply, session string
	sendingTurn, queueTurn      string
	// since is when this state began, turnEnd when the last turn is known to
	// have ended. A bare "idle" says nothing about a turn.
	since, turnEnd        int64
	settling, interrupted bool
}

func newsOf(prev string, v rpc.Live, o harness.Observation, r record) news {
	return news{prev: prev, state: v.State, reply: o.Turn.Reply, session: o.Session, since: v.Since, turnEnd: r.turnEnd,
		sendingTurn: r.sendingTurn, queueTurn: r.queueTurn, settling: r.settling, interrupted: o.Turn.State == "interrupted" && v.State == "idle"}
}

// over tells whether the turn that t is busy with has ended. Right after a
// message was typed, the thread still shows the end of the turn before.
func (n news) over(t *projects.Thread) bool {
	return n.state == "ended" || n.turnEnd >= t.BusyAt && n.turnEnd != 0
}

// A stop request alone says nothing about how the turn actually ended.
func (n news) stopped(t *projects.Thread, now int64) bool {
	if n.interrupted && n.over(t) {
		return true
	}
	return t.StoppedAt != 0 && t.StoppedAt >= t.BusyAt && n.state == "idle" && !n.over(t) && now-max(n.since, t.StoppedAt) >= stopMS
}

func active(state string) bool {
	return state == "working" || state == "starting" || state == "needs_you"
}

func resting(state string) bool { return state == "idle" || state == "done" }

// advance moves tasks between stages, collects the results of threads that
// stopped, and hands a finished collection to the main chat. Every step is
// one write to disk, so a stop of superiud loses and repeats nothing.
func (s *Server) advance(state projects.State, all map[string]news, now int64) {
	for i := range state.Projects {
		if state.Projects[i].Archived {
			continue
		}
		// Look at a copy first. Most of the time nothing has to be written.
		if !step(&state.Projects[i], all, now) {
			s.flush(state.Projects[i], all, now)
			s.reportHome(state.Projects[i], all)
			continue
		}
		s.store.Change(state.Projects[i].ID, func(p *projects.Project) error {
			step(p, all, now)
			return nil
		})
		s.live.bump()
		s.live.poke()
	}
}

// A bare idle prompt is not a reply. BusyAt also moves when a worker
// report is delivered, so the lead must finish its summary before we report.
func (s *Server) projectResult(p *projects.Project, all map[string]news) (projects.Result, bool) {
	var result projects.Result
	if p.Home || p.Archived || p.Held != "" || p.NextID != "" || len(p.Asks) == 0 {
		return result, false
	}
	var pending bool
	var latest int64
	for _, a := range p.Asks {
		if !a.Done {
			pending = true
			latest = max(latest, a.At)
		}
	}
	lead, ok := p.Thread(p.PrimaryID)
	if !pending || !ok {
		return result, false
	}
	n := all[lead.ID]
	result = projects.Result{Project: p.ID, Thread: lead.ID, Title: p.Name, State: n.state}
	// An exited lead cannot drain its queue or collect any more reports.
	if n.state == "ended" || n.state == "error" && len(lead.Queue) == 0 && n.over(&lead) && n.turnEnd >= latest {
		return result, true
	}
	if !resting(n.state) || n.interrupted || lead.StoppedAt != 0 || len(lead.Queue) != 0 ||
		!n.over(&lead) || n.turnEnd < latest {
		return result, false
	}
	for _, r := range p.Reports {
		if !r.Sent {
			return result, false
		}
	}
	// A launch interrupted by a daemon restart leaves an empty pane.
	// Only a launch still in progress can produce a new terminal.
	waiting := func(t projects.Thread, worker bool) bool {
		if t.ID == lead.ID {
			return false
		}
		if t.Pane == "" {
			return s.live.isStarting(t.ID)
		}
		// StoppedAt persists after an interruption. Wait for the
		// lead to finish a later turn before reporting the result.
		if worker && (t.Busy || t.StoppedAt >= n.turnEnd) {
			return true
		}
		return active(all[t.ID].state) || len(t.Queue) != 0
	}
	for _, f := range p.Features {
		if f.Archived {
			continue
		}
		for _, t := range f.Threads {
			if waiting(t, true) {
				return result, false
			}
		}
	}
	for _, t := range p.ProjectThreads {
		if waiting(t, false) {
			return result, false
		}
	}
	result.State, result.Text = "done", n.reply
	return result, true
}

func (s *Server) reportHome(p projects.Project, all map[string]news) {
	if _, ok := s.projectResult(&p, all); !ok {
		return
	}
	lead, _ := p.Thread(p.PrimaryID)
	err := s.store.ChangeWithHome(p.ID, func(current, home *projects.Project) error {
		// A send, switch or revival may have raced this observation.
		t, ok := current.Thread(current.PrimaryID)
		if !ok || t.ID != lead.ID || t.Pane != lead.Pane || t.BusyAt != lead.BusyAt || !slices.Equal(current.Asks, p.Asks) {
			return nil
		}
		result, ok := s.projectResult(current, all)
		if !ok {
			return nil
		}
		home.AddResult(result)
		for i := range current.Asks {
			current.Asks[i].Done = true
		}
		if result.State != "done" {
			return current.ChangeThread(t.ID, func(t *projects.Thread) {
				t.Queue = slices.DeleteFunc(t.Queue, func(m projects.Outgoing) bool { return m.State == "queued" && current.Ask(m.ID) != nil })
			})
		}
		return nil
	})
	if err == nil {
		s.live.bump()
		s.live.poke()
	}
}

// The provisional result and the queued input can arrive in either order.
// Remember the result without ending the turn. Work resuming without an
// intervening input invalidates it, so a later send cannot reuse it.
func observeTurn(t *projects.Thread, n news, now int64) bool {
	if n.state != "working" {
		return false
	}
	if n.settling {
		if t.Busy && n.turnEnd >= t.BusyAt && n.turnEnd > t.FollowUpEnd {
			t.FollowUpEnd = n.turnEnd
			return true
		}
		return false
	}
	if t.Busy {
		if t.FollowUpEnd == 0 {
			return false
		}
		if !t.FollowUp {
			// An input is in flight and the turn before it has finished,
			// so work seen now is the new turn, whatever Send returns.
			if turn := commandTurn(*t, n.sendingTurn, n.queueTurn); turn != "" && n.since >= t.FollowUpEnd {
				beginTurn(t, min(n.since, now), turn)
				return true
			}
			t.FollowUpEnd = 0
			return true
		}
		if n.since < t.FollowUpEnd {
			return false
		}
	}
	if t.StoppedAt != 0 && n.since <= t.StoppedAt {
		return false
	}
	turn := n.sendingTurn
	if turn == "" {
		turn = rand.Text() // queued input or a prompt typed directly into the terminal
	}
	beginTurn(t, min(n.since, now), turn)
	return true
}

func step(p *projects.Project, all map[string]news, now int64) bool {
	changed := false
	p.EachThread(func(t *projects.Thread) {
		n, ok := all[t.ID]
		if ok && t.Busy && n.stopped(t, now) {
			t.Busy, t.Said, t.StoppedAt, changed = false, nil, now, true
			if f := p.Owner(t.ID); f != nil && !f.Archived && t.ID != p.PrimaryID && t.ID != p.NextID && f.Status != "done" {
				f.Status, f.UpdatedAt = "doing", now
			}
		}
		if ok && t.ID == p.PrimaryID {
			if t.Busy && !n.settling && n.over(t) {
				t.Busy, changed = false, true
			} else if observeTurn(t, n, now) {
				changed = true
			}
		}
		if ok && n.session != "" && t.Record != n.session {
			t.Record, changed = n.session, true
		}
	})
	if n, ok := all[p.PrimaryID]; ok && n.prev == "working" && resting(n.state) {
		p.MarkTidyDue(now)
		changed = true
	}
	if n, ok := all[p.NextID]; ok {
		t, _ := p.Thread(p.NextID)
		switch {
		case resting(n.state):
			p.SetLead(t.ID, soft(t))
			changed = true
		case n.state == "ended":
			p.NextID, p.Trouble, changed = "", "新的主对话（"+engine(t)+"）没能启动，还在用原来的。", true
		}
	}
	for i := range p.Features {
		f := &p.Features[i]
		if f.Archived {
			continue
		}
		finished := false
		for j := range f.Threads {
			t := &f.Threads[j]
			n, ok := all[t.ID]
			if !ok || t.ID == p.PrimaryID || t.ID == p.NextID {
				continue
			}
			move := func(status string) {
				if f.Status != status {
					f.Status, f.UpdatedAt, changed = status, now, true
				}
			}
			switch n.state {
			case "working":
				if observeTurn(t, n, now) {
					f.UpdatedAt, changed = now, true
				}
				// After a restart of superiud, a task that the user closed
				// stays closed.
				if t.Busy && n.prev != "working" && (n.prev != "" || f.Status != "done") {
					move("doing")
				}
			case "needs_you":
				if f.Status == "todo" {
					move("doing")
				}
			case "done", "error", "ended", "idle":
				if !t.Busy || len(t.Queue) > 0 || !n.over(t) {
					continue
				}
				t.Busy, t.StoppedAt, f.UpdatedAt, changed = false, 0, now, true
				if n.state == "idle" {
					n.state = "done"
				}
				text := n.reply
				if n.state != "done" {
					text = "" // An earlier answer is no result of this turn.
				}
				p.AddResult(projects.Result{Thread: t.ID, N: t.N, Title: f.Title, State: n.state, Text: shorten(text, 8000), Said: t.Said})
				t.Said = nil
				finished = finished || n.state == "done"
			}
		}
		if finished && (f.Status == "doing" || f.Status == "todo") && !slices.ContainsFunc(f.Threads, func(t projects.Thread) bool {
			return t.Busy || t.StoppedAt != 0 || active(all[t.ID].state)
		}) {
			f.Status, f.UpdatedAt, changed = "review", now, true
		}
	}
	return changed
}

// flush types the collected report into the main chat once that is free.
func (s *Server) flush(p projects.Project, all map[string]news, now int64) {
	n := len(p.Reports)
	if n == 0 || p.Reports[n-1].Sent || now-p.Reports[n-1].At < mergeMS || p.Held != "" || p.NextID != "" {
		return
	}
	lead, ok := p.Thread(p.PrimaryID)
	if !ok || !resting(all[lead.ID].state) || len(lead.Queue) > 0 {
		return
	}
	id, count := p.Reports[n-1].ID, len(p.Reports[n-1].Items)
	text, brief := s.attach(p, lead, reportText(p.Reports[n-1]))
	s.store.Change(p.ID, func(p *projects.Project) error {
		n := len(p.Reports)
		if n == 0 || p.Reports[n-1].ID != id || len(p.Reports[n-1].Items) != count || p.Reports[n-1].Sent || p.PrimaryID != lead.ID || p.Held != "" || p.NextID != "" {
			return nil
		}
		if p.Loops >= maxLoops {
			p.Held = "loop"
			return nil
		}
		p.Loops++
		p.Reports[n-1].Sent = true
		briefed(p, lead.ID, brief)
		return p.ChangeThread(lead.ID, func(t *projects.Thread) {
			t.Queue = append(t.Queue, projects.Outgoing{ID: id, Text: text, State: "queued"})
		})
	})
	s.live.bump()
	s.live.poke()
}

func (s *Server) stop(t projects.Thread) error {
	return s.stopWithSource(t, "manual")
}

func (s *Server) stopWithSource(t projects.Thread, source string) error {
	when := time.Now().UnixMilli()
	if source == "" {
		source = "manual"
	}
	// Pause state is committed before Interrupt. The thread lock is NOT held
	// across Interrupt IO, so concurrent resumeQueue/other-thread queue ops do
	// not block on a slow Interrupt. Generation token protects the rollback.
	var gen int64
	var hadPaused bool
	var hadSource string
	var hadStopped int64
	if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		hadPaused, hadSource, hadStopped = current.QueuePaused, current.QueuePauseSource, current.StoppedAt
		if current.Busy && current.Pane == t.Pane {
			current.StoppedAt = when
		}
		// A manual stop pauses the queue even when it is currently empty, so
		// Ask/Report/user items arriving after the stop cannot slip through.
		if source == "manual" || len(current.Queue) > 0 {
			current.QueuePaused = true
			if current.QueuePauseSource != "manual" || source == "manual" {
				current.QueuePauseSource = source
			}
		}
		current.QueuePauseGen++
		gen = current.QueuePauseGen
		return nil
	}); err != nil {
		return err
	}
	s.live.bump()
	err := s.run.Interrupt(t.Pane)
	if err != nil {
		// Never overwrite a newer pause/resume (or another stop) that completed
		// while this Interrupt was in flight.
		s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
			if current.QueuePauseGen == gen {
				current.QueuePaused = hadPaused
				current.QueuePauseSource = hadSource
				if current.StoppedAt == when {
					current.StoppedAt = hadStopped
				}
				current.QueuePauseGen++
			}
			return nil
		})
		s.live.bump()
	}
	s.live.poke()
	return err
}

// hold stops every running thread, and keeps reports from starting new work.
func (s *Server) hold(p projects.Project, why string) error {
	if err := s.store.Change(p.ID, func(p *projects.Project) error { p.Held = why; return nil }); err != nil {
		return err
	}
	s.live.bump()
	failed := make(chan bool)
	count := 0
	p.EachThread(func(t *projects.Thread) {
		if s.view(t.ID).State != "working" {
			return
		}
		count++
		go func(t projects.Thread) { failed <- s.stopWithSource(t, "project") != nil }(*t)
	})
	bad := false
	for range count {
		bad = <-failed || bad
	}
	if bad {
		return errStop
	}
	return nil
}

func (s *Server) resume(p projects.Project) error {
	return s.store.Change(p.ID, func(p *projects.Project) error {
		p.Held, p.Loops = "", 0
		// Project resume clears only project-level pause (or legacy unlabeled
		// pause). A manual Stop on A stays paused on A until A itself resumes,
		// across project hold/resume, restart and concurrent B resumes.
		p.EachThread(func(t *projects.Thread) {
			if t.QueuePaused && t.QueuePauseSource == "manual" {
				return
			}
			t.QueuePaused = false
			t.QueuePauseSource = ""
			t.QueuePauseGen++
		})
		return nil
	})
}

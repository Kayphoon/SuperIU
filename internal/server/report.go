package server

import (
	"slices"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	maxLoops = 10   // reports in a row before the user is asked
	stopMS   = 8000 // a stopped thread may still look busy this long
	// An agent without a readable record that stays idle this long after a
	// message has nothing more to say.
	quietTurnMS = 30000
)

// news is what one look at a thread means for the project.
type news struct {
	prev, state, reply, session string
	// since is when this state began, turnEnd when the last turn is known to
	// have ended. A bare "idle" says nothing about a turn.
	since, turnEnd int64
	settling       bool
}

func newsOf(prev string, v rpc.Live, o harness.Observation, r record) news {
	return news{prev: prev, state: v.State, reply: o.Turn.Reply, session: o.Session, since: v.Since, turnEnd: r.turnEnd, settling: r.settling}
}

// over tells whether the turn that t is busy with has ended. Right after a
// message was typed, the thread still shows the end of the turn before.
func (n news) over(t *projects.Thread, now int64) bool {
	switch {
	case n.state == "ended" || n.turnEnd >= t.BusyAt && n.turnEnd != 0:
		return true
	case n.state == "idle" && n.turnEnd == 0:
		return n.prev == "working" || now-max(n.since, t.BusyAt) > quietTurnMS
	}
	return false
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

func step(p *projects.Project, all map[string]news, now int64) bool {
	changed := false
	p.EachThread(func(t *projects.Thread) {
		n, ok := all[t.ID]
		if ok && n.session != "" && t.Record != n.session {
			t.Record, changed = n.session, true
		}
	})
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
				if !t.Busy && !n.settling && now-t.StoppedAt > stopMS {
					t.Busy, t.BusyAt, f.UpdatedAt, changed = true, min(n.since, now), now, true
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
				if !t.Busy || len(t.Queue) > 0 || !n.over(t, now) {
					continue
				}
				t.Busy, f.UpdatedAt, changed = false, now, true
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
			return t.Busy || active(all[t.ID].state)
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
	id := p.Reports[n-1].ID
	text, brief := s.attach(p, lead, reportText(p.Reports[n-1]))
	s.store.Change(p.ID, func(p *projects.Project) error {
		n := len(p.Reports)
		if n == 0 || p.Reports[n-1].ID != id || p.Reports[n-1].Sent || p.PrimaryID != lead.ID || p.Held != "" {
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
	err := s.run.Interrupt(t.Pane)
	if err == nil {
		err = s.store.ChangeThread(t.ID, func(t *projects.Thread) error {
			t.Busy, t.StoppedAt = false, time.Now().UnixMilli()
			return nil
		})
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
		go func(t projects.Thread) { failed <- s.stop(t) != nil }(*t)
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
	return s.store.Change(p.ID, func(p *projects.Project) error { p.Held, p.Loops = "", 0; return nil })
}

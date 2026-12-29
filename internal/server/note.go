package server

import (
	"errors"
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// Like lead, note identifies the caller by its hc terminal. A task never
// supplies a project, thread number or other destination.
func (s *Server) note(q rpc.Request) rpc.Response {
	denied := rpc.Response{Error: "只能在自己的任务线程里更新进度"}
	if strings.TrimSpace(q.Terminal) == "" || q.Project != "" || q.Feature != "" || q.Thread != "" || q.Item != "" {
		return denied
	}
	if err := q.Note.Validate(); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	owner, caller := s.terminalOwner(s.store.Snapshot(), q.Terminal)
	if caller.N == 0 || caller.Led {
		return denied
	}
	sending, queue := s.live.sending(caller.ID)
	// Merge against the current list, not the snapshot used to find the pane.
	err := s.store.Change(owner.ID, func(p *projects.Project) error {
		f := p.Owner(caller.ID)
		t, ok := p.Thread(caller.ID)
		if !ok || p.Home || p.Archived || f == nil || f.Archived || t.ID == p.PrimaryID || t.ID == p.NextID ||
			t.Led || t.Pane != caller.Pane || t.ACPToken != caller.ACPToken || s.view(t.ID).State == "ended" {
			return errors.New(denied.Error)
		}
		turn := commandTurn(t, sending, queue)
		if t.Turn != caller.Turn && (turn == "" || t.Turn != turn) {
			return errors.New(denied.Error)
		}
		var progress projects.Progress
		followUp := turn == "" && followUpReady(t)
		if !followUp && t.Progress != nil && (turn == "" || turn == t.Turn) {
			progress = *t.Progress
		}
		if n := q.Note; n.Line != nil {
			progress.Line = strings.TrimSpace(*n.Line)
		}
		if q.Note.Steps != nil {
			progress.Steps = slices.Clone(q.Note.Steps)
			for i := range progress.Steps {
				progress.Steps[i] = strings.TrimSpace(progress.Steps[i])
			}
			progress.Done = 0
		}
		if done := q.Note.Done; done != nil {
			if len(progress.Steps) == 0 || *done > len(progress.Steps) {
				return errors.New("请先用 --step 设置清单，--done 不能超过步骤总数")
			}
			progress.Done = *done
		}
		return p.ChangeThread(t.ID, func(t *projects.Thread) {
			if followUp {
				beginFollowUp(t)
			} else if turn != "" {
				adoptTurn(t, turn)
			}
			t.Progress = &progress
		})
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	return rpc.Response{Text: "进度已更新"}
}

// Overlay only the fields the worker supplied. Keep the last line and actual
// completed count after exit, without inventing a success or a running step.
func withProgress(v rpc.Live, t projects.Thread) rpc.Live {
	p := t.Progress
	if p == nil {
		return v
	}
	if v.Thread == "" {
		v.Thread, v.State = t.ID, "unknown"
	}
	if p.Line != "" {
		v.Step = p.Line
	}
	if len(p.Steps) != 0 {
		v.Todos = make([]harness.Todo, len(p.Steps))
		for i, text := range p.Steps {
			state := "pending"
			switch {
			case i < p.Done:
				state = "done"
			case i == p.Done && (v.State == "working" || t.Busy && v.State != "error" && v.State != "ended" && v.State != "done"):
				state = "working"
			}
			v.Todos[i] = harness.Todo{Text: text, State: state}
		}
	}
	return v
}

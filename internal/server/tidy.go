package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
)

const (
	tidyQuiet    = int64(2 * time.Minute / time.Millisecond)
	tidyInterval = int64(30 * time.Minute / time.Millisecond)
)

var errTidyProject = errors.New("只能整理未归档的普通项目")

// One slot is shared by manual requests and the periodic scan. Neither the
// conversation read nor the model call holds this lock or a store transaction.
type tidyState struct {
	mu      sync.Mutex
	project string
	unsaved map[string]int64 // last attempt when even TidyAt could not be saved
	ctx     context.Context
	cancel  context.CancelFunc
}

func (s *Server) readyToTidy(p projects.Project, now int64) bool {
	if p.Home || p.Archived || p.TidyOff || p.Held == "user" || p.TidyDue == 0 ||
		now-p.TidyDue < tidyQuiet || p.TidyAt != 0 && now-p.TidyAt < tidyInterval {
		return false
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	busy := false
	p.EachThread(func(t *projects.Thread) {
		if s.live.started[t.ID] {
			busy = true
		}
		if r := s.live.records[t.ID]; r != nil && (r.view.State == "working" || r.view.State == "starting") {
			busy = true
		}
	})
	return !busy
}

func (s *Server) scanTidy(state projects.State) {
	if s.run.Tidy == nil {
		return
	}
	// Recheck the selected project under the single-run lock in startTidy.
	now := time.Now().UnixMilli()
	for _, p := range state.Projects {
		if s.readyToTidy(p, now) {
			s.tidier.mu.Lock()
			last := s.tidier.unsaved[p.ID]
			s.tidier.mu.Unlock()
			if last != 0 && now-last < tidyInterval {
				continue
			}
			s.startTidy(p.ID, false)
			return
		}
	}
}

func (s *Server) startTidy(id string, manual bool) error {
	if s.run.Tidy == nil {
		return errors.New("未配置后台记忆整理")
	}
	t := &s.tidier
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.project != "" {
		return errors.New("已有项目正在整理记忆，请稍后再试")
	}
	if t.ctx.Err() != nil {
		return errors.New("服务正在退出")
	}
	p := s.project(id)
	if p.ID == "" || p.Home || p.Archived {
		return errTidyProject
	}
	now := time.Now().UnixMilli()
	if !manual && !s.readyToTidy(p, now) {
		return nil
	}
	t.project = id
	s.live.bump()
	s.background.Add(1)
	go func() {
		defer s.background.Done()
		err := s.runTidy(t.ctx, p, now)
		t.mu.Lock()
		// A failed disk write must not trigger a paid request every sweep.
		if err != nil {
			if t.unsaved == nil {
				t.unsaved = make(map[string]int64)
			}
			t.unsaved[id] = now
		} else {
			delete(t.unsaved, id)
		}
		t.project = ""
		t.mu.Unlock()
		s.live.bump()
		s.live.poke()
	}()
	return nil
}

func (s *Server) runTidy(ctx context.Context, start projects.Project, at int64) error {
	// A failed attempt counts for throttling, but its input still needs to
	// be read. Keep the last successful cutoff even across daemon restarts.
	input := start
	if start.TidyTrouble != "" {
		input.TidyAt = start.TidySince
	}
	prompt, notes := s.tidyPrompt(input)
	if ctx.Err() != nil {
		return nil
	}
	out, err := s.run.Tidy(ctx, tidySystem, prompt)
	if ctx.Err() != nil {
		return nil
	}
	var digest, trouble string
	var unchanged bool
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		trouble = "整理记忆超时，稍后会重试。"
	case err != nil:
		trouble = "后台模型调用失败，请检查登录状态和模型设置。"
	default:
		digest, unchanged, err = parseDigest(out.Text)
		if err != nil {
			trouble = "模型返回的记忆格式不符合要求，已保留原内容。"
		}
	}
	run := projects.Tidy{
		At: at, Model: out.Model, After: digest, Absorbed: notes,
		InputTokens: out.InputTokens, OutputTokens: out.OutputTokens, CostUSD: out.CostUSD,
	}
	return s.store.Change(start.ID, func(p *projects.Project) error {
		if p.Archived || p.Home || ctx.Err() != nil {
			return nil
		}
		switch {
		case p.Digest != start.Digest:
			trouble = "整理期间摘要已修改，已丢弃本次结果。"
		case trouble != "":
			// Never store raw model output or process diagnostics.
		case unchanged:
			p.TidyAt, p.TidySince, p.TidyTrouble = at, 0, ""
			if p.TidyDue == start.TidyDue {
				p.TidyDue = 0
			}
			return nil
		case p.ApplyTidy(start, run):
			return nil
		default:
			trouble = "整理期间项目记忆已修改，已丢弃本次结果。"
		}
		p.TidyAt, p.TidySince, p.TidyTrouble = at, input.TidyAt, trouble
		if p.TidyDue == 0 && start.TidyDue == 0 {
			p.MarkTidyDue(at)
		}
		return nil
	})
}

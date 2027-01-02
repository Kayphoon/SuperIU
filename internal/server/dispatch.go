package server

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/worktree"
)

var errStart = errors.New("thread start failed")

// Tests pause between reading in-flight delivery state and updating the thread.
var beforeDispatchCommit func()

func specOf(p projects.Project, t projects.Thread, lead bool) harness.Spec {
	return harness.Spec{Root: folder(p, t), Agent: t.Agent, Model: t.Model, Effort: t.Effort, Lead: lead}
}

// start handles the client's start: a thread for a task, a new task with a
// thread, or the main chat when neither is named.
func (s *Server) start(p projects.Project, q rpc.Request) (string, error) {
	if p.Home && (q.Feature != "" || q.Title != "") {
		return "", errors.New("SuperIU 助手不能开任务，请用 lead tell 转交给项目")
	}
	// A queued first message carries its logical item ID into start, so a
	// retry after a lost response cannot start a second main chat. Check
	// ownership before any launch side effect.
	if q.Item != "" {
		id, err := queueItemIDOf(q.Item)
		if err != nil {
			return "", err
		}
		q.Item = id
		state := s.store.Snapshot()
		owner := findQueueOwner(state, id)
		if owner.found() {
			if owner.projectID != p.ID || owner.threadID != "" && owner.threadID != p.PrimaryID {
				return "", errors.New("消息属于其他项目或线程")
			}
			if owner.threadID != "" {
				return owner.threadID, nil
			}
		}
		var found, foreign string
		for i := range state.Projects {
			proj := &state.Projects[i]
			proj.EachThread(func(t *projects.Thread) {
				if t.Request != id {
					return
				}
				if proj.ID != p.ID {
					foreign = proj.ID
				} else if found == "" {
					found = t.ID
				}
			})
		}
		if foreign != "" {
			return "", errors.New("消息属于其他项目或线程")
		}
		if found != "" {
			return found, nil
		}
	}
	n := projects.NewThread{Feature: q.Feature, Title: q.Title, Notes: q.Notes, Thread: projects.Thread{
		Agent: q.Agent, Model: q.Model, Effort: q.Effort, ReadOnly: q.ReadOnly, Task: q.Text, Request: q.RequestID,
	}}
	if q.Feature != "" && q.Text == "" {
		for _, f := range p.Features {
			if f.ID == q.Feature {
				n.Thread.Task = strings.TrimSpace(f.Title + "\n\n" + f.Notes)
			}
		}
	}
	as := worker
	if q.Feature == "" && q.Title == "" {
		as = mainChat
	}
	t, err := s.launch(p, n, as)
	return t.ID, err
}

type role int

const (
	worker   role = iota
	mainChat      // leads at once
	nextChat      // leads once it is ready
)

// launch records the thread first, then gives it a folder and starts its
// program. Whatever fails before the program runs leaves nothing behind.
func (s *Server) launch(p projects.Project, n projects.NewThread, as role) (projects.Thread, error) {
	lead := as != worker
	if err := specOf(p, n.Thread, lead).Check(); err != nil {
		return projects.Thread{}, err
	}
	if n.Feature != "" && !inFeature(p, n.Feature, "") {
		return projects.Thread{}, errors.New("unknown feature in project")
	}
	n.Thread.Led = lead
	t, existed, err := s.store.AddThread(p.ID, n)
	if err != nil || existed {
		return t, err
	}
	s.live.starting(t.ID, true)
	defer s.live.starting(t.ID, false)
	s.live.bump()
	var tree worktree.Tree
	if !lead && !n.Thread.ReadOnly && s.Dir != "" {
		name := worktree.Slug(p.Name)
		if name == "" {
			name = "project"
		}
		tree, err = worktree.Add(p.Root, filepath.Join(s.Dir, "worktrees", name+"-"+strings.ToLower(p.ID[:min(6, len(p.ID))])), t.N, title(n, p))
		if err != nil {
			s.store.DropThread(p.ID, t.ID)
			if errors.Is(err, worktree.ErrNoRepository) {
				return projects.Thread{}, err
			}
			return projects.Thread{}, errors.New("worktree failed")
		}
		t.Dir, t.Branch, t.Base = tree.Dir, tree.Branch, tree.Base
	}
	handle, err := s.run.Start(specOf(p, t, lead))
	if err != nil || strings.TrimSpace(handle) == "" {
		tree.Undo(p.Root)
		s.store.DropThread(p.ID, t.ID)
		return projects.Thread{}, errStart
	}
	t.Pane = handle
	if s.run.Token != nil {
		t.ACPToken = s.run.Token(handle)
	}
	err = s.store.Change(p.ID, func(p *projects.Project) error {
		p.EachThread(func(kept *projects.Thread) {
			if kept.ID == t.ID {
				kept.Pane, kept.ACPToken, kept.Dir, kept.Branch, kept.Base = t.Pane, t.ACPToken, t.Dir, t.Branch, t.Base
			}
		})
		switch as {
		case mainChat:
			return p.SetLead(t.ID, soft(t))
		case nextChat:
			p.NextID, p.Trouble = t.ID, ""
		}
		return nil
	})
	if err != nil {
		return t, err
	}
	// The CLI may still ask about signing in or trusting the folder, and would
	// take this text as the answer. It is typed once the input box is there.
	if t.Task != "" {
		if err := s.enqueue(p.ID, t.ID, t.Task); err != nil {
			return t, errors.New("thread saved, first message delivery uncertain")
		}
	}
	return t, nil
}

// soft: nothing but the brief keeps this thread from doing the work itself.
func soft(t projects.Thread) bool { return !t.Led || !harness.Enforced(t.Agent) }

func title(n projects.NewThread, p projects.Project) string {
	if n.Feature != "" {
		for _, f := range p.Features {
			if f.ID == n.Feature {
				return f.Title
			}
		}
	}
	return n.Title
}

func inFeature(p projects.Project, feature, thread string) bool {
	for _, f := range p.Features {
		if f.ID != feature {
			continue
		}
		for _, t := range f.Threads {
			if t.ID == thread {
				return true
			}
		}
		return thread == ""
	}
	return false
}

// switchLead starts another session for the main chat. It takes over once its
// input box is there. Until then, and if it fails, the old one stays.
func (s *Server) switchLead(p projects.Project, q rpc.Request) (string, error) {
	if p.NextID != "" {
		return "", errors.New("switch already under way")
	}
	if old, ok := p.Thread(p.PrimaryID); ok {
		for _, m := range old.Queue {
			if m.State != "queued" || p.Report(m.ID) == nil {
				return "", errors.New("main chat is busy")
			}
		}
		if v := s.view(old.ID); v.State == "working" {
			return "", errors.New("main chat is busy")
		}
		// The same Claude session can go on with another model.
		if q.Thread == "" && !q.ReadOnly && q.Agent == "claude" && old.Agent == "claude" && p.Owner(old.ID) == nil && old.Record != "" && (q.Model != old.Model || q.Effort != old.Effort) {
			return old.ID, s.revive(p, old, q)
		}
	}
	// Don't let a queued report leave for the old terminal while Start
	// is still obtaining the new one and NextID is not on disk yet.
	if p.PrimaryID != "" {
		lock := s.live.thread(p.PrimaryID)
		if !lock.TryLock() {
			return "", errors.New("main chat is busy")
		}
		defer lock.Unlock()
	}
	if q.Thread != "" { // Back to a session that led before.
		t, ok := p.Thread(q.Thread)
		if !ok || t.ID == p.PrimaryID {
			return "", errors.New("unknown thread in project")
		}
		if state := s.view(t.ID).State; state == "ended" || state == "" {
			if err := s.revive(p, t, rpc.Request{Model: t.Model, Effort: t.Effort}); err != nil {
				return "", err
			}
		}
		return t.ID, s.store.Change(p.ID, func(p *projects.Project) error {
			p.NextID, p.Trouble = t.ID, ""
			return nil
		})
	}
	t, err := s.launch(p, projects.NewThread{Thread: projects.Thread{Agent: q.Agent, Model: q.Model, Effort: q.Effort, Request: q.RequestID}}, nextChat)
	return t.ID, err
}

func (s *Server) cancelSwitch(p projects.Project) error {
	t, ok := p.Thread(p.NextID)
	if !ok {
		return errors.New("no switch under way")
	}
	err := s.store.Change(p.ID, func(p *projects.Project) error { p.NextID = ""; return nil })
	led := false
	for _, l := range p.Leads {
		led = led || l.Thread == t.ID
	}
	if err == nil && !led && t.Pane != "" {
		s.run.End(t.Pane)
	}
	return err
}

// revive opens a thread's session again after its program ended, or with
// another model. Messages that were typed before are not typed again.
func (s *Server) revive(p projects.Project, t projects.Thread, q rpc.Request) error {
	lock := s.live.thread(t.ID)
	if !lock.TryLock() {
		return errors.New("thread busy")
	}
	defer lock.Unlock()
	return s.reviveLocked(p, t, q)
}

// reviveLocked is revive with the caller already holding the thread lock.
func (s *Server) reviveLocked(p projects.Project, t projects.Thread, q rpc.Request) error {
	return s.reviveSessionLocked(p, t, q, false)
}

// reviveForQueueLocked revives an ended thread for queued/user continuation.
// Unlike manual revive, it refuses to guess or open a fresh blank session when
// the original session record is unknown, unreadable, empty or mismatched.
func (s *Server) reviveForQueueLocked(p projects.Project, t projects.Thread, q rpc.Request) error {
	return s.reviveSessionLocked(p, t, q, true)
}

func (s *Server) reviveSessionLocked(p projects.Project, t projects.Thread, q rpc.Request, requireOriginal bool) error {
	if fresh := s.project(p.ID); fresh.ID != "" {
		p = fresh
	}
	if cur, ok := p.Thread(t.ID); ok {
		t = cur
	}
	if q.Model != "" || q.Effort != "" {
		t.Model, t.Effort = q.Model, q.Effort
	}
	spec := specOf(p, t, t.N == 0)
	if requireOriginal {
		if t.Record == "" {
			return errors.New("原会话身份尚未确认，已保留原会话上下文与待发队列")
		}
		if s.run.Messages == nil {
			return errors.New("原会话记录暂不可读，已保留原会话上下文与待发队列")
		}
		page, err := s.run.Messages(spec.Root, t.Agent, "", t.Record, "")
		if err != nil || len(page.Messages) == 0 {
			return errors.New("原会话记录暂时不可读或为空，已保留原会话上下文与待发队列")
		}
		for _, m := range page.Messages {
			if m.ID == "" || !strings.Contains(m.ID, ":") {
				continue
			}
			if !strings.HasPrefix(m.ID, t.Record+":") {
				return errors.New("原会话记录与线程身份不匹配，已保留原会话上下文与待发队列")
			}
			break
		}
		spec.Resume = t.Record
	} else if t.Record != "" && s.run.Messages != nil {
		// A session that never got a message was not saved by its CLI.
		if page, err := s.run.Messages(spec.Root, t.Agent, "", t.Record, ""); err == nil && len(page.Messages) > 0 {
			spec.Resume = t.Record
		}
	}
	if err := spec.Check(); err != nil {
		return err
	}
	if t.Pane != "" && s.view(t.ID).State == "ended" {
		if ended := s.live.endedAtOf(t.ID); ended > 0 {
			if wait := reviveSettleMS - (time.Now().UnixMilli() - ended); wait > 0 {
				time.Sleep(time.Duration(wait) * time.Millisecond)
			}
		}
	}
	if state := s.view(t.ID).State; t.Pane != "" && state != "ended" {
		if state == "working" {
			return errors.New("thread busy")
		}
		if err := s.run.End(t.Pane); err != nil {
			return errors.New("old session did not end")
		}
	}
	s.live.starting(t.ID, true)
	defer s.live.starting(t.ID, false)
	handle, err := s.run.Start(spec)
	if err != nil || strings.TrimSpace(handle) == "" {
		return errStart
	}
	var acpToken string
	if s.run.Token != nil {
		acpToken = s.run.Token(handle)
	}
	err = s.store.Change(p.ID, func(p *projects.Project) error {
		p.EachThread(func(kept *projects.Thread) {
			if kept.ID != t.ID {
				return
			}
			kept.Pane, kept.ACPToken, kept.Model, kept.Effort, kept.Busy, kept.Led = handle, acpToken, t.Model, t.Effort, false, spec.Lead
			kept.Turn, kept.TurnMessage, kept.PriorMessage, kept.Progress = "", "", "", nil
			kept.FollowUp, kept.FollowUpEnd = false, 0
			// A new program replaces the old one, so an old Stop marker no
			// longer describes its turn.
			kept.StoppedAt = 0
			if spec.Resume == "" && !requireOriginal {
				kept.Record, kept.Briefs = "", nil
			}
		})
		if l := p.Lead(); l != nil && l.Thread == t.ID {
			l.Soft = !spec.Lead || !harness.Enforced(t.Agent)
			l.Briefed = l.Briefed && spec.Resume != ""
		}
		return nil
	})
	s.live.forget(t.ID)
	return err
}

func (s *Server) archiveFeature(p projects.Project, feature string, archived bool) error {
	var open []projects.Thread
	for _, f := range p.Features {
		if f.ID == feature {
			for _, t := range f.Threads {
				if state := s.view(t.ID).State; t.Pane != "" && state != "ended" && t.ID != p.PrimaryID {
					if archived && (state == "working" || state == "starting") {
						return errors.New("task is still running")
					}
					open = append(open, t)
				}
			}
		}
	}
	err := s.store.Change(p.ID, func(p *projects.Project) error {
		for i := range p.Features {
			if p.Features[i].ID == feature {
				p.Features[i].Archived, p.Features[i].UpdatedAt = archived, time.Now().UnixMilli()
				return nil
			}
		}
		return errors.New("unknown feature in project")
	})
	if err == nil && archived {
		for _, t := range open {
			s.run.End(t.Pane) // The conversation and the worktree stay.
		}
	}
	return err
}

// Resolve the caller from its running terminal. Agents share a Unix user
// with superiud, so this prevents mistakes but is not OS isolation.
func (s *Server) lead(q rpc.Request) rpc.Response {
	fail := func(text string) rpc.Response { return rpc.Response{Error: text} }
	if q.Terminal == "" {
		return fail("只能在 SuperIU 会话的终端里用")
	}
	state := s.store.Snapshot()
	p, caller := s.terminalOwner(state, q.Terminal)
	switch {
	case caller.ID == "":
		return fail("SuperIU 不认识这个终端")
	case q.Project != "" && q.Project != p.ID || q.Thread != "" && q.Thread != caller.ID || q.Root != "":
		return fail("无法确认终端与项目、线程的归属")
	case p.Archived:
		return fail("项目已归档")
	case q.Event == "remember" || q.Event == "edit_memory" || q.Event == "add_files":
		return s.contextCommand(p, caller, q)
	case caller.ID != p.PrimaryID:
		return fail("这条会话不是项目现在的主对话，不能派工")
	}
	if p.Home {
		return s.homeCommand(state, p, q)
	}
	if q.Event == "tell" || q.Event == "projects" || q.Event == "status" && q.Item != "" {
		return fail("只有 SuperIU 助手能用这个命令")
	}
	done := func(text string) rpc.Response {
		s.live.bump()
		s.live.poke()
		return rpc.Response{Text: text}
	}
	switch q.Event {
	case "start":
		if p.Held != "" {
			return fail("用户按了全部停止，继续之前不能派工")
		}
		if strings.TrimSpace(q.Title) == "" || strings.TrimSpace(q.Text) == "" {
			return fail("要有标题和任务说明")
		}
		n := projects.NewThread{Title: q.Title, Notes: q.Text, Thread: projects.Thread{
			Agent: q.Agent, Model: q.Model, Effort: q.Effort, ReadOnly: q.ReadOnly, Task: q.Text, Parent: caller.ID, Request: q.RequestID,
			Batch: s.dispatchBatch(p, caller),
		}}
		t, err := s.launch(p, n, worker)
		if err != nil {
			return fail(explain(err, p, q.Title))
		}
		where := "项目目录，只读"
		if t.Branch != "" {
			where = "分支 " + t.Branch
		}
		return done(fmt.Sprintf("#%d 已开工：%s（%s，%s）。停下后会发回报给你，不用等。", t.N, strings.TrimSpace(q.Title), engine(t), where))
	case "send":
		f, t, ok := numbered(p, q.Item)
		if !ok {
			return fail("没有这个编号")
		}
		if p.Held != "" {
			return fail("用户按了全部停止，继续之前不能派工")
		}
		if f.Archived {
			return fail("这条任务已归档")
		}
		res := s.deliverText(p, t, q.Text)
		if res.Error != "" {
			return fail(explain(errors.New(res.Error), p, ""))
		}
		return done(fmt.Sprintf("已发给 #%d。", t.N))
	case "status":
		text := s.board(p, true)
		if text == "" {
			text = "还没有任务。"
		}
		return done(text)
	case "read":
		t, ok := projects.Thread{}, false
		if q.Item == "main" {
			for i := len(p.Leads) - 2; i >= 0 && !ok; i-- {
				if p.Leads[i].Thread != caller.ID {
					t, ok = p.Thread(p.Leads[i].Thread)
				}
			}
			if !ok {
				return fail("你接手之前没有别的主对话")
			}
		} else if _, t, ok = numbered(p, q.Item); !ok {
			return fail("没有这个编号")
		}
		return s.readChat(p, t, q.Limit)
	case "stop":
		_, t, ok := numbered(p, q.Item)
		if !ok || t.Pane == "" {
			return fail("没有这个编号")
		}
		if err := s.stop(t); err != nil {
			return fail("没能停下，请用户到终端里看")
		}
		return done(fmt.Sprintf("#%d 已停下这一轮。", t.N))
	}
	return fail("没有这个命令")
}

func numbered(p projects.Project, item string) (projects.Feature, projects.Thread, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(item, "#"))
	for _, f := range p.Features {
		for _, t := range f.Threads {
			if err == nil && t.N == n {
				return f, t, true
			}
		}
	}
	return projects.Feature{}, projects.Thread{}, false
}

func (s *Server) readChat(p projects.Project, t projects.Thread, limit int) rpc.Response {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	text := s.lastWords(p, t, limit, 6000)
	if text == "" {
		return rpc.Response{Error: "读不到这条会话的记录"}
	}
	return rpc.Response{Text: text}
}

func explain(err error, p projects.Project, title string) string {
	switch err.Error() {
	case "duplicate feature title":
		for _, f := range p.Features {
			if strings.EqualFold(f.Title, strings.TrimSpace(title)) && len(f.Threads) > 0 {
				return fmt.Sprintf("已有同名任务 #%d，用 lead send 接着说，或换个标题", f.Threads[len(f.Threads)-1].N)
			}
		}
		return "已有同名任务，换个标题"
	case "invalid agent":
		return "--agent 只能是 claude、codex、agy、agy-acp 或 pi"
	case "invalid model":
		return "--model 的写法不对"
	case "invalid effort":
		return "--effort 只能是 low、medium、high、xhigh 或 max"
	case "thread waits for a choice":
		return "这条线程正在等用户决定，由用户在任务页回答"
	case "thread ended":
		return "这条线程已退出，要用户在任务页点恢复"
	case worktree.ErrNoRepository.Error():
		return "没有可用的 Git 提交，无法创建独立的 worktree。只查不改时可以用 --read-only"
	case "worktree failed":
		return "没能建 worktree，请用户看看 dev 上的仓库"
	case errStart.Error():
		return "执行器没能启动，可能没装或没登录"
	case "message not sent":
		return "终端没有接收，消息没发出，可以再试"
	case "send failed":
		return "不确定有没有送到，先用 lead read 看，不要直接重发"
	}
	return err.Error()
}

// enqueue puts a message on disk. The next look at the thread types it.
func (s *Server) enqueue(project, thread, text string) error {
	p := s.project(project)
	t, ok := p.Thread(thread)
	if !ok {
		return errors.New("unknown thread")
	}
	// Composing can read a conversation, so it happens outside the store.
	text, brief := s.attach(p, t, text)
	return s.store.Change(project, func(p *projects.Project) error {
		briefed(p, thread, brief)
		if thread == p.PrimaryID {
			p.MarkTidyDue(time.Now().UnixMilli())
		}
		return p.ChangeThread(thread, func(t *projects.Thread) {
			t.Queue = append(t.Queue, projects.Outgoing{ID: rand.Text(), Text: text, State: "queued"})
		})
	})
}

func (s *Server) project(id string) projects.Project {
	for _, p := range s.store.Snapshot().Projects {
		if p.ID == id {
			return p
		}
	}
	return projects.Project{}
}

// A restarted Core can reuse terminal IDs. Ignore retired panes and fail
// closed while two handles still appear to have the same caller. ACP tokens
// identify ACP-driven sessions without a terminal handle.
func (s *Server) terminalOwner(state projects.State, terminal string) (projects.Project, projects.Thread) {
	var owner projects.Project
	var caller projects.Thread
	matches := 0
	for i := range state.Projects {
		p := &state.Projects[i]
		p.EachThread(func(t *projects.Thread) {
			if s.view(t.ID).State == "ended" {
				return
			}
			if (t.Pane != "" && s.run.Terminal != nil && s.run.Terminal(t.Pane) == terminal) || (t.ACPToken != "" && t.ACPToken == terminal) {
				owner, caller = *p, *t
				matches++
			}
		})
	}
	if matches != 1 {
		return projects.Project{}, projects.Thread{}
	}
	return owner, caller
}

// resolveBatch handles the state decided from in-flight delivery and the
// persisted thread inside a store transaction, without reading a page.
func (s *Server) resolveBatch(pane string, t *projects.Thread, keepBusy bool) (batch string, followUp, decided bool) {
	if t.Pane != pane {
		return "", false, true
	}
	// Re-read in-flight state inside the transaction so a Send
	// acknowledgement or start that raced in cannot leave an orphan turn.
	sending, q := s.live.sending(t.ID)
	if sending != "" {
		return sending, false, true
	}
	if q != "" {
		if turn := commandTurn(*t, "", q); turn != "" {
			// Later commands and the acknowledgement keep this turn.
			adoptTurn(t, turn)
			return turn, false, true
		}
		if t.Busy && t.FollowUpEnd == 0 {
			return t.Turn, false, true
		}
	}
	if followUpReady(*t) {
		beginFollowUp(t)
		return t.Turn, true, true
	}
	if keepBusy && t.Turn != "" && t.Busy && t.FollowUpEnd == 0 && !t.FollowUp {
		return t.Turn, false, true
	}
	return "", false, false
}

// Turn covers deliveries through SuperIU, including reports. The last user
// record also separates prompts typed directly into the terminal. Never group
// by elapsed time, a tool's timestamp or the worker's retry ID.
func (s *Server) dispatchBatch(p projects.Project, caller projects.Thread) string {
	current := caller
	if turn, queue := s.live.sending(caller.ID); turn != "" {
		return turn
	} else if queue != "" {
		if beforeDispatchCommit != nil {
			beforeDispatchCommit()
		}
		var (
			batch   string
			decided bool
		)
		err := s.store.ChangeThread(caller.ID, func(t *projects.Thread) error {
			batch, _, decided = s.resolveBatch(caller.Pane, t, true)
			if !decided {
				current = *t
			}
			return nil
		})
		if err != nil {
			return ""
		}
		if decided {
			return batch
		}
	} else if fresh := s.thread(caller.ID); fresh.ID != "" {
		if fresh.Pane != caller.Pane {
			return ""
		}
		current = fresh
	}
	var message harness.Message
	if s.run.Messages != nil {
		page, err := s.run.Messages(folder(p, caller), caller.Agent, caller.Pane, "", "")
		if err == nil {
			for i := len(page.Messages) - 1; i >= 0; i-- {
				if m := page.Messages[i]; m.Role == "user" {
					message = m
					break
				}
			}
		}
	}
	var batch string
	err := s.store.ChangeThread(caller.ID, func(t *projects.Thread) error {
		unchanged := t.Turn == current.Turn && t.TurnMessage == current.TurnMessage && t.PriorMessage == current.PriorMessage
		mark := ""
		if unchanged {
			// A late page can still point at the previous input. Don't consume the
			// new delivery's first binding with that ID. A timestamp can also rule
			// out a record we never saw if the previous turn didn't dispatch.
			mark = userMark(*t, message.ID)
			if t.TurnMessage == "" && message.At > 0 && message.At < t.BusyAt {
				mark = ""
			}
		}
		if got, followUp, decided := s.resolveBatch(caller.Pane, t, false); decided {
			if followUp && mark != "" {
				t.TurnMessage = mark
			}
			batch = got
			return nil
		}
		if !unchanged {
			// A newer delivery or another dispatch overtook the page read.
			batch = t.Turn
			return nil
		}
		if mark == "" {
			batch = t.Turn // no known boundary on legacy threads means no group
			return nil
		}
		if t.Turn == "" || !t.FollowUp && t.TurnMessage != "" {
			beginTurn(t, max(message.At, t.BusyAt), rand.Text())
		}
		// Claude exposes queued commands as user records before running
		// them. Save the latest position without splitting the active batch.
		t.TurnMessage = mark
		batch = t.Turn
		return nil
	})
	if err != nil {
		return ""
	}
	return batch
}

// readPage identifies records by session:offset:part. Within a session a
// late page can lag by several queued inputs. Keep the position sortable
// without storing the session ID. Opaque and older marks use equality.
func userMark(t projects.Thread, id string) string {
	if id == "" {
		return ""
	}
	digest := func(s string) string {
		sum := sha256.Sum256([]byte(t.ID + "\x00" + s))
		return fmt.Sprintf("%x", sum[:16])
	}
	mark := digest(id)
	if mark == t.TurnMessage || mark == t.PriorMessage {
		return ""
	}
	session, position, _ := strings.Cut(id, ":")
	offset, part, hasPart := strings.Cut(position, ":")
	row, rowErr := strconv.ParseUint(offset, 10, 64)
	index, partErr := strconv.ParseUint(part, 10, 64)
	if session == "" || rowErr != nil || hasPart && partErr != nil {
		return mark
	}
	prefix := digest(session) + ":"
	mark = fmt.Sprintf("%s%020d:%020d", prefix, row, index)
	for _, prev := range []string{t.TurnMessage, t.PriorMessage} {
		if strings.HasPrefix(prev, prefix) && mark <= prev {
			return ""
		}
	}
	return mark
}

package server

import (
	"context"
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

var queueItemID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

var errForeignQueueID = errors.New("消息属于其他项目或线程")

// threadCanProveNever is true only when this thread's receipt history is
// provably complete. Client IDs can carry arbitrary timestamps (fast/slow clock
// or custom IDs), so ID timestamps NEVER prove a message was never delivered.
// Overflowed/v5 threads return absent for unknown IDs while real enqueue and
// server queue/receipts still prove actual state idempotently.
func threadCanProveNever(t projects.Thread, _ string) bool {
	return t.ReceiptsComplete()
}

// claimQueueID serializes in-flight requests for one item ID across all targets.
// It touches only the in-memory queueClaims map under queueIDs (microseconds per
// critical section) and honors ctx cancellation while waiting, so a stuck Send
// or revive cannot create unbounded sleep-loop waiters.
func (s *Server) claimQueueID(ctx context.Context, id, target string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	created := false
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.queueIDs.Lock()
		if s.queueClaims == nil {
			s.queueClaims = map[string]string{}
		}
		_, busy := s.queueClaims[id]
		if !busy {
			s.queueClaims[id] = target
			created = true
			s.queueIDs.Unlock()
			break
		}
		s.queueIDs.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
	return func() {
		if !created {
			return
		}
		s.queueIDs.Lock()
		if s.queueClaims[id] == target {
			delete(s.queueClaims, id)
		}
		s.queueIDs.Unlock()
	}, nil
}

func (s *Server) setQueueRecoverError(threadID, msg string, stopAuto bool) {
	s.live.mu.Lock()
	r := s.live.record(threadID)
	r.recoverErr = msg
	if msg == "" {
		r.recoverFails = 0
		r.recoverStopped = false
	} else if stopAuto {
		r.recoverStopped = true
	}
	s.live.bumpLocked()
	s.live.mu.Unlock()
}

type queueOwner struct {
	projectID, threadID string
	item                *projects.Outgoing
	receipt             *projects.QueueReceipt
	text                string
}

func (o queueOwner) found() bool { return o.item != nil || o.receipt != nil }
func (o queueOwner) same(projectID, threadID string) bool {
	return o.projectID == projectID && o.threadID == threadID
}

// findQueueOwner scans durable queue entries and receipts. Item IDs are unique
// across all projects and threads so a retry cannot be applied to another
// target, even after the original item left the queue.
func findQueueOwner(state projects.State, id string) queueOwner {
	if id == "" {
		return queueOwner{}
	}
	var out queueOwner
	for i := range state.Projects {
		p := &state.Projects[i]
		p.EachThread(func(t *projects.Thread) {
			if out.found() {
				return
			}
			if r := t.QueueReceipt(id); r != nil {
				cp := *r
				out = queueOwner{projectID: p.ID, threadID: t.ID, receipt: &cp}
				return
			}
			for j := range t.Queue {
				if t.Queue[j].ID == id {
					cp := t.Queue[j]
					text := unbrief(*t, cp.Text)
					if rid, body := relayBody(p, text); rid != "" && rid == cp.ID {
						text = body
					}
					out = queueOwner{projectID: p.ID, threadID: t.ID, item: &cp, text: text}
					return
				}
			}
		})
	}
	return out
}

func queueItemIDOf(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		id = rand.Text()
	}
	if !queueItemID.MatchString(id) {
		return "", errors.New("消息 ID 无效")
	}
	return id, nil
}

func cleanQueueText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" || strings.ContainsAny(text, "\x00\x1b") {
		return "", errors.New("invalid prompt")
	}
	return text, nil
}

// queueOutcome describes an existing item without touching it. Pending items
// include their authoritative visible text so a client that lost a receipt can
// verify without guessing from a stale local copy.
func queueOutcome(id string, owner queueOwner) rpc.Response {
	if owner.receipt != nil {
		r := *owner.receipt
		return rpc.Response{ID: id, Delivery: r.State, Receipt: &r}
	}
	if owner.item != nil {
		delivery := owner.item.State
		if delivery == "queued" {
			delivery = "waiting"
		}
		return rpc.Response{ID: id, Delivery: delivery, Text: owner.text}
	}
	return rpc.Response{ID: id, Delivery: "unknown"}
}

// appendQueued stores one durable outgoing message on the target thread.
// Cross-target ID uniqueness and the insert are one atomic critical section
// under s.queueIDs (in-memory scan + store transaction, never terminal IO).
// Callers hold the target thread lock. Returns (id, alreadyPresent, err).
// appendQueued atomically checks global ownership and appends the item inside
// ONE store transaction (ChangeState) without holding queueIDs over disk IO or
// locks. User queue text is stored verbatim (never pre-attached system briefs).
// Returns (id, alreadyPresent, err). Callers hold the target thread lock.
func (s *Server) appendQueued(p projects.Project, t projects.Thread, id, text, mode string, front bool) (string, bool, error) {
	if id == "" {
		id = rand.Text()
	}
	alreadyPresent := false
	err := s.store.ChangeState(func(state *projects.State) error {
		owner := findQueueOwner(*state, id)
		if owner.found() {
			if !owner.same(p.ID, t.ID) {
				return errForeignQueueID
			}
			alreadyPresent = true
			return nil
		}
		var targetP *projects.Project
		for i := range state.Projects {
			if state.Projects[i].ID == p.ID {
				targetP = &state.Projects[i]
				break
			}
		}
		if targetP == nil {
			return errors.New("项目不存在")
		}
		if t.ID == targetP.PrimaryID {
			targetP.MarkTidyDue(time.Now().UnixMilli())
		}
		return targetP.ChangeThread(t.ID, func(cur *projects.Thread) {
			if cur.QueueReceipt(id) != nil {
				alreadyPresent = true
				return
			}
			for _, m := range cur.Queue {
				if m.ID == id {
					alreadyPresent = true
					return
				}
			}
			if mode != "steer" && len(cur.Queue) == 0 && cur.QueuePauseSource != "manual" {
				cur.QueuePaused = false
				cur.QueuePauseSource = ""
				cur.QueuePauseGen++
			}
			item := projects.Outgoing{ID: id, Text: text, State: "queued", Mode: mode}
			if front {
				cur.Queue = append([]projects.Outgoing{item}, cur.Queue...)
			} else {
				cur.Queue = append(cur.Queue, item)
			}
		})
	})
	if err != nil && errors.Is(err, errForeignQueueID) {
		return id, false, err
	}
	return id, alreadyPresent, err
}

// finishQueueItem removes a pending item and records its terminal outcome in
// the same store transaction. Receipts contain only ID/state/time, never text.
func finishQueueItem(t *projects.Thread, id, state string, at int64) error {
	for i := range t.Queue {
		if t.Queue[i].ID != id {
			continue
		}
		t.Queue = append(t.Queue[:i:i], t.Queue[i+1:]...)
		t.AddQueueReceipt(id, state, at)
		if len(t.Queue) == 0 && t.QueuePauseSource != "manual" {
			t.QueuePaused = false
			t.QueuePauseSource = ""
			t.QueuePauseGen++
		}
		return nil
	}
	return errors.New("待发消息不存在")
}

func (s *Server) existingQueueResponse(owner queueOwner, projectID, threadID, id string) (rpc.Response, bool) {
	if !owner.found() {
		return rpc.Response{}, false
	}
	if !owner.same(projectID, threadID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}, true
	}
	return queueOutcome(id, owner), true
}

// enqueueMessage adds text to the durable per-user queue. It never types into
// the terminal itself. User queue items wait until the current turn is resting
// (unless stopped/paused), keeping their order, text and withdrawal available.
func (s *Server) enqueueMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text, err := cleanQueueText(q.Text)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	claimCtx, cancelClaim := context.WithTimeout(context.Background(), 15*time.Second)
	release, claimErr := s.claimQueueID(claimCtx, id, t.ID)
	cancelClaim()
	if claimErr != nil {
		return rpc.Response{Error: "同一消息 ID 的处理超时，本次请求未重复入队；请先核实原消息状态"}
	}
	defer release()
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	owner := findQueueOwner(s.store.Snapshot(), id)
	if resp, done := s.existingQueueResponse(owner, p.ID, t.ID, id); done {
		return resp
	}
	current := s.thread(t.ID)
	state := s.view(t.ID).State
	switch {
	case state == "needs_you":
		return rpc.Response{Error: "thread waits for a choice"}
	case state == "unknown":
		return rpc.Response{Error: "线程状态未知，无法自动恢复"}
	case current.QueuePaused:
		return rpc.Response{Error: "待发队列已暂停，请先继续发送"}
	case state == "ended" || current.Pane == "" && !s.live.isStarting(t.ID):
		if err := s.reviveForQueueLocked(p, current, rpc.Request{}); err != nil {
			s.setQueueRecoverError(t.ID, err.Error(), false)
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error() + "（队列中原有消息已保留；本条消息尚未入队，文字已保留在输入框）"}
		}
	}
	_, existing, err := s.appendQueued(p, t, id, text, "user", false)
	if err != nil {
		s.live.bump()
		s.live.poke()
		return rpc.Response{Error: err.Error()}
	}
	if existing {
		owner = findQueueOwner(s.store.Snapshot(), id)
		if resp, done := s.existingQueueResponse(owner, p.ID, t.ID, id); done {
			return resp
		}
	}
	s.setQueueRecoverError(t.ID, "", false)
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "waiting", ID: id}
}

// steerMessage uses the engine's lossless same-thread input first. Only when
// the engine has no verified lossless steering and the user explicitly
// confirmed does it interrupt the current turn before sending, and then only
// to the same thread. Global queueIDs is never held across Interrupt/Send/Start.
func (s *Server) steerMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text, err := cleanQueueText(q.Text)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	claimCtx, cancelClaim := context.WithTimeout(context.Background(), 15*time.Second)
	release, claimErr := s.claimQueueID(claimCtx, id, t.ID)
	cancelClaim()
	if claimErr != nil {
		return rpc.Response{Error: "同一消息 ID 的处理超时，本次请求未重复入队；请先核实原消息状态"}
	}
	defer release()
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	owner := findQueueOwner(s.store.Snapshot(), id)
	if resp, done := s.existingQueueResponse(owner, p.ID, t.ID, id); done {
		return resp
	}
	current := s.thread(t.ID)
	state := s.view(t.ID).State
	if current.QueuePaused {
		return rpc.Response{Error: "待发队列已暂停，请先继续发送"}
	}
	switch {
	case state == "needs_you":
		return rpc.Response{Error: "thread waits for a choice"}
	case state == "unknown":
		return rpc.Response{Error: "线程状态未知，无法自动恢复"}
	case state == "ended" || current.Pane == "" && !s.live.isStarting(t.ID):
		if err := s.reviveForQueueLocked(p, current, rpc.Request{}); err != nil {
			s.setQueueRecoverError(t.ID, err.Error(), false)
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error() + "（队列中原有消息已保留；本条消息尚未入队，文字已保留在输入框）"}
		}
		current = s.thread(t.ID)
		state = s.view(t.ID).State
	}
	native := harness.NativeSteer(current.Agent)
	if state == "working" && !native && !q.ConfirmInterrupt {
		// No side effect: no interrupt, no queue write, no thread start.
		return rpc.Response{Error: "当前引擎需要确认中断后才能插话"}
	}
	if state == "working" && native {
		_, existing, err := s.appendQueued(p, current, id, text, "steer", true)
		if err != nil {
			return rpc.Response{Error: err.Error()}
		}
		if existing {
			owner = findQueueOwner(s.store.Snapshot(), id)
			if resp, done := s.existingQueueResponse(owner, p.ID, t.ID, id); done {
				return resp
			}
		}
		resp := s.deliverSteerLocked(p.ID, t.ID, id)
		s.live.bump()
		s.live.poke()
		return resp
	}
	// Idle/starting or explicitly confirmed interrupt fallback: place the item
	// at the head of this thread's durable queue. Older pending items stay in
	// their relative order and their pause state is not changed.
	if _, _, err := s.appendQueued(p, current, id, text, "steer", true); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	if state == "working" {
		stoppedAt := time.Now().UnixMilli()
		priorStoppedAt, priorPane := current.StoppedAt, current.Pane
		if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
			if current.Busy && current.Pane == priorPane {
				current.StoppedAt = stoppedAt
			}
			return nil
		}); err != nil {
			s.store.ChangeThread(t.ID, func(current *projects.Thread) error { return editQueue(current, id, "") })
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "插话失败，当前回复未被替换"}
		}
		if err := s.run.Interrupt(current.Pane); err != nil {
			s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
				if current.StoppedAt == stoppedAt {
					current.StoppedAt = priorStoppedAt
				}
				return editQueue(current, id, "")
			})
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "插话失败，当前回复未被替换"}
		}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "waiting", ID: id}
}

// deliverSteerLocked types an explicit native steer once. The caller holds the
// thread lock. A refusal removes the item; an ambiguous result leaves it
// uncertain on disk and never retries it automatically.
func (s *Server) deliverSteerLocked(project, threadID, id string) rpc.Response {
	t := s.thread(threadID)
	if len(t.Queue) == 0 || t.Queue[0].ID != id {
		return rpc.Response{Error: "待发消息不存在"}
	}
	m := t.Queue[0]
	pFresh := s.project(project)
	if pFresh.Held == "user" || t.QueuePaused {
		return rpc.Response{Delivery: "waiting", ID: id}
	}
	state := s.view(threadID).State
	wireText, briefID := s.attach(pFresh, t, m.Text)
	if err := s.store.Change(project, func(p *projects.Project) error {
		cur, ok := p.Thread(threadID)
		if !ok || p.Held == "user" || cur.QueuePaused || len(cur.Queue) == 0 || cur.Queue[0].ID != id || cur.Queue[0].State != "queued" {
			return errors.New("发送已暂停或队列已变化")
		}
		return p.ChangeThread(threadID, func(t *projects.Thread) {
			t.Queue[0].State = "sending"
		})
	}); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	began := time.Now().UnixMilli()
	s.live.startDelivery(threadID, state, s.thread(threadID).Turn)
	defer s.live.endDelivery(threadID)
	err := s.run.Send(t.Pane, wireText)
	switch {
	case err == nil:
		s.markSent(threadID)
		s.store.Change(project, func(p *projects.Project) error {
			briefed(p, threadID, briefID)
			return p.ChangeThread(threadID, func(t *projects.Thread) {
				recordDelivery(t, began, s.live.ackTurn(threadID, *t))
				_ = finishQueueItem(t, id, "delivered", time.Now().UnixMilli())
			})
		})
		return rpc.Response{Delivery: "sent", ID: id}
	case errors.Is(err, harness.ErrNotSent):
		s.live.refused(threadID, s.thread(threadID).Turn)
		s.store.ChangeThread(threadID, func(t *projects.Thread) error { return editQueue(t, id, "") })
		return rpc.Response{Error: "消息未发送，可安全重试"}
	default:
		s.store.ChangeThread(threadID, func(t *projects.Thread) error { return editQueue(t, id, "uncertain") })
		return rpc.Response{Delivery: "uncertain", ID: id}
	}
}

// editQueuedMessage updates one pending item without delivering or retrying
// it. Terminal items cannot be edited; an uncertain item stays uncertain.
func (s *Server) editQueuedMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text, err := cleanQueueText(q.Text)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	owner := findQueueOwner(s.store.Snapshot(), id)
	if !owner.found() {
		return rpc.Response{Error: "待发消息不存在"}
	}
	if !owner.same(p.ID, t.ID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}
	}
	if owner.receipt != nil {
		if owner.receipt.State == "delivered" {
			return rpc.Response{ID: id, Delivery: "delivered", Receipt: owner.receipt, Error: "消息已送达，无法修改"}
		}
		return rpc.Response{ID: id, Delivery: "discarded", Receipt: owner.receipt, Error: "消息已撤回，无法修改"}
	}
	err = s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		for i := range current.Queue {
			if current.Queue[i].ID != id {
				continue
			}
			if current.Queue[i].State == "sending" {
				return errors.New("消息正在投递中")
			}
			current.Queue[i].Text = text
			return nil
		}
		return errors.New("待发消息不存在")
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "edited", ID: id}
}

// discardQueuedMessage withdraws a pending item and records a tombstone in
// the same transaction. A delivered item stays delivered; a discarded item
// never resurrects on retry.
func (s *Server) discardQueuedMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	owner := findQueueOwner(s.store.Snapshot(), id)
	if !owner.found() {
		return rpc.Response{Error: "待发消息不存在"}
	}
	if !owner.same(p.ID, t.ID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}
	}
	if owner.receipt != nil {
		r := *owner.receipt
		return rpc.Response{ID: id, Delivery: r.State, Receipt: &r}
	}
	now := time.Now().UnixMilli()
	err = s.store.Change(p.ID, func(proj *projects.Project) error {
		if a := proj.Ask(id); a != nil {
			// Discarding an uncertain relay cancels the expected reply.
			a.Done = true
		}
		var innerErr error
		if err := proj.ChangeThread(t.ID, func(current *projects.Thread) {
			for i := range current.Queue {
				if current.Queue[i].ID != id {
					continue
				}
				if current.Queue[i].State == "sending" {
					innerErr = errors.New("消息正在投递中")
					return
				}
				current.Queue = append(current.Queue[:i:i], current.Queue[i+1:]...)
				current.AddQueueReceipt(id, "discarded", now)
				if len(current.Queue) == 0 && current.QueuePauseSource != "manual" {
					current.QueuePaused = false
					current.QueuePauseSource = ""
					current.QueuePauseGen++
				}
				return
			}
			if r := current.QueueReceipt(id); r != nil {
				return
			}
			innerErr = errors.New("待发消息不存在")
		}); err != nil {
			return err
		}
		return innerErr
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{ID: id, Delivery: "discarded", Receipt: &projects.QueueReceipt{ID: id, State: "discarded", At: now}}
}

// resendQueuedMessage explicitly retries the same logical item ID. Terminal
// outcomes return the original result; an already queued item is a no-op; an
// uncertain item returns to queued only after this explicit action.
func (s *Server) resendQueuedMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	editText := strings.TrimSpace(q.Text)
	if editText != "" && strings.ContainsAny(editText, "\x00\x1b") {
		return rpc.Response{Error: "invalid prompt"}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	owner := findQueueOwner(s.store.Snapshot(), id)
	if !owner.found() {
		return rpc.Response{Error: "待发消息不存在"}
	}
	if !owner.same(p.ID, t.ID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}
	}
	if owner.receipt != nil {
		r := *owner.receipt
		return rpc.Response{ID: id, Delivery: r.State, Receipt: &r}
	}
	state := s.view(t.ID).State
	if state == "needs_you" {
		return rpc.Response{Error: "thread waits for a choice"}
	}
	if state == "unknown" {
		return rpc.Response{Error: "线程状态未知，无法自动恢复"}
	}
	wasQueued := false
	err = s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		if current.QueuePaused {
			return errors.New("待发队列已暂停，请先继续发送")
		}
		for i := range current.Queue {
			if current.Queue[i].ID != id {
				continue
			}
			switch current.Queue[i].State {
			case "sending":
				return errors.New("消息正在投递中")
			case "queued":
				wasQueued = true
				return nil
			default:
				if editText != "" {
					current.Queue[i].Text = editText
				}
				current.Queue[i].State = "queued"
				current.StoppedAt = 0
				return nil
			}
		}
		return errors.New("待发消息不存在")
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	if wasQueued {
		return rpc.Response{ID: id, Delivery: "waiting"}
	}
	return rpc.Response{ID: id, Delivery: "waiting"}
}

// resumeQueueMessage lets the user explicitly continue delivery paused by Stop.
// An ended thread is revived only with its original session identity; if that
// cannot be verified the pause and prior context are restored with feedback.
func (s *Server) resumeQueueMessage(p projects.Project, t projects.Thread) rpc.Response {
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	p = s.project(p.ID)
	if p.Held != "" {
		return rpc.Response{Error: "项目仍处于暂停状态，请先恢复项目后再继续发送"}
	}
	before := s.thread(t.ID)
	hadPaused, hadSource, hadStopped := before.QueuePaused, before.QueuePauseSource, before.StoppedAt
	if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		current.QueuePaused = false
		current.QueuePauseSource = ""
		current.StoppedAt = 0
		current.QueuePauseGen++
		return nil
	}); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.pruneDoneAskHeads(p.ID, t.ID)
	current := s.thread(t.ID)
	state := s.view(t.ID).State
	if p.ID != "" && len(current.Queue) > 0 && !p.Archived && p.Held == "" &&
		(state == "ended" || current.Pane == "" && !s.live.isStarting(t.ID)) {
		if err := s.reviveForQueueLocked(p, current, rpc.Request{}); err != nil {
			s.store.ChangeThread(t.ID, func(restored *projects.Thread) error {
				restored.QueuePaused = hadPaused
				restored.QueuePauseSource = hadSource
				restored.StoppedAt = hadStopped
				restored.QueuePauseGen++
				return nil
			})
			s.setQueueRecoverError(t.ID, err.Error(), false)
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error() + "（原队列与暂停状态已保留）"}
		}
	}
	s.setQueueRecoverError(t.ID, "", false)
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "resumed"}
}

// queueStatus verifies an item ID against durable queue entries and receipts.
// Receipts/history completeness is scoped to the target thread. "never" is
// returned only when this thread's own history is complete (never from client
// ID timestamps); otherwise it returns "absent" so the caller can
// offer explicit local removal without ever auto-retrying or auto-deleting.
func (s *Server) queueStatus(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	id := strings.TrimSpace(q.Item)
	if id == "" {
		return rpc.Response{Error: "待发消息不存在"}
	}
	state := s.store.Snapshot()
	owner := findQueueOwner(state, id)
	if !owner.found() {
		delivery := "absent"
		if cur, ok := p.Thread(t.ID); ok && threadCanProveNever(cur, id) {
			delivery = "never"
		}
		return rpc.Response{ID: id, Delivery: delivery}
	}
	if !owner.same(p.ID, t.ID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}
	}
	return queueOutcome(id, owner)
}

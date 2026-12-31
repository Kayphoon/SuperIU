package server

import (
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

// receiptHistoryComplete reports whether every thread still retains its full
// terminal history, so absence from queue and receipts proves "never seen".
func receiptHistoryComplete(state projects.State) bool {
	complete := true
	for i := range state.Projects {
		state.Projects[i].EachThread(func(t *projects.Thread) {
			if !t.ReceiptsComplete() {
				complete = false
			}
		})
	}
	return complete
}

// appendQueued stores one durable outgoing message. The caller holds the
// target thread lock and queueIDs. An explicit id makes retries idempotent on
// disk. Steer/queue modes never store a second copy of the body.
func (s *Server) appendQueued(p projects.Project, t projects.Thread, id, text, mode string, front bool) (string, bool, error) {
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
			if t.QueueReceipt(id) != nil {
				existing = true
				return
			}
			for _, m := range t.Queue {
				if m.ID == id {
					existing = true
					return
				}
			}
			briefed(p, t.ID, brief)
			if mode != "steer" && len(t.Queue) == 0 {
				t.QueuePaused = false
			}
			item := projects.Outgoing{ID: id, Text: attached, State: "queued", Mode: mode}
			if front {
				t.Queue = append([]projects.Outgoing{item}, t.Queue...)
			} else {
				t.Queue = append(t.Queue, item)
			}
		})
	})
	return id, existing, err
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
		if len(t.Queue) == 0 {
			t.QueuePaused = false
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
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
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
		if err := s.reviveLocked(p, current, rpc.Request{}); err != nil {
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error()}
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
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "waiting", ID: id}
}

// steerMessage uses the engine's lossless same-thread input first. Only when
// the engine has no verified lossless steering and the user explicitly
// confirmed does it interrupt the current turn before sending, and then only
// to the same thread. Any failure leaves the pending queue untouched.
func (s *Server) steerMessage(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	text, err := cleanQueueText(q.Text)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	id, err := queueItemIDOf(q.Item)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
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
		if err := s.reviveLocked(p, current, rpc.Request{}); err != nil {
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error()}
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
		_, _, err := s.appendQueued(p, current, id, text, "steer", true)
		if err != nil {
			return rpc.Response{Error: err.Error()}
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
		if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
			if current.Busy && current.BusyAt == t.BusyAt && current.Pane == t.Pane {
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
					current.StoppedAt = t.StoppedAt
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
	state := s.view(threadID).State
	if err := s.store.Change(project, func(p *projects.Project) error {
		cur, ok := p.Thread(threadID)
		if !ok || len(cur.Queue) == 0 || cur.Queue[0].ID != id {
			return errors.New("待发消息不存在")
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
	err := s.run.Send(t.Pane, m.Text)
	switch {
	case err == nil:
		s.markSent(threadID)
		s.store.ChangeThread(threadID, func(t *projects.Thread) error {
			recordDelivery(t, began, s.live.ackTurn(threadID, *t))
			return finishQueueItem(t, id, "delivered", time.Now().UnixMilli())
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
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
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
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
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
				if len(current.Queue) == 0 {
					current.QueuePaused = false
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
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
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
// An ended thread with a known queued user/steer item is revived in place.
func (s *Server) resumeQueueMessage(p projects.Project, t projects.Thread) rpc.Response {
	s.queueIDs.Lock()
	defer s.queueIDs.Unlock()
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	if err := s.store.ChangeThread(t.ID, func(current *projects.Thread) error {
		current.QueuePaused = false
		current.StoppedAt = 0
		return nil
	}); err != nil {
		return rpc.Response{Error: err.Error()}
	}
	p = s.project(p.ID)
	current := s.thread(t.ID)
	state := s.view(t.ID).State
	if p.ID != "" && len(current.Queue) > 0 && current.Queue[0].State == "queued" &&
		(current.Queue[0].Mode == "user" || current.Queue[0].Mode == "steer") &&
		!p.Archived && p.Held == "" && p.NextID == "" &&
		(state == "ended" || current.Pane == "" && !s.live.isStarting(t.ID)) &&
		!current.QueuePaused && current.StoppedAt == 0 {
		if err := s.reviveLocked(p, current, rpc.Request{}); err != nil {
			s.live.bump()
			s.live.poke()
			return rpc.Response{Error: "无法恢复线程：" + err.Error()}
		}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Delivery: "resumed"}
}

// queueStatus verifies an item ID against durable queue entries and receipts.
// Missing records are "never" only when all receipt history is demonstrably
// complete; otherwise they are "absent" (no record, history may be truncated).
func (s *Server) queueStatus(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	id := strings.TrimSpace(q.Item)
	if id == "" {
		return rpc.Response{Error: "待发消息不存在"}
	}
	state := s.store.Snapshot()
	owner := findQueueOwner(state, id)
	if !owner.found() {
		delivery := "absent"
		if receiptHistoryComplete(state) {
			delivery = "never"
		}
		return rpc.Response{ID: id, Delivery: delivery}
	}
	if !owner.same(p.ID, t.ID) {
		return rpc.Response{Error: "消息属于其他项目或线程"}
	}
	return queueOutcome(id, owner)
}

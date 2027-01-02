package webui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// SendQueueBridge is the optional extension backing the Composer's durable
// send queue. It keeps the original ApiBridge.SendMessage contract untouched
// for Diff and direct callers.
type SendQueueBridge interface {
	EnqueueMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error)
	EditQueuedMessage(ctx context.Context, params QueueEditParams) (QueueOpResult, error)
	DiscardQueuedMessage(ctx context.Context, params QueueItemParams) (QueueOpResult, error)
	ResendQueuedMessage(ctx context.Context, params QueueEditParams) (QueueOpResult, error)
	SteerMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error)
	ResumeQueue(ctx context.Context, params QueueItemParams) (QueueOpResult, error)
	VerifyQueuedMessage(ctx context.Context, params QueueItemParams) (QueueOpResult, error)
}

type QueueMessageParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Text      string `json:"text"`
	ItemID    string `json:"itemId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
	// ConfirmInterrupt is sent only after an explicit user confirmation for
	// engines without lossless same-thread steering.
	ConfirmInterrupt bool `json:"confirmInterrupt,omitempty"`
}

type QueueEditParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	ItemID    string `json:"itemId"`
	Text      string `json:"text,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

type QueueItemParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	ItemID    string `json:"itemId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

type QueueOpResult struct {
	Ok       bool   `json:"ok"`
	ID       string `json:"id,omitempty"`
	Delivery string `json:"delivery,omitempty"`
	At       int64  `json:"at,omitempty"`
	Text     string `json:"text,omitempty"`
	Error    string `json:"error,omitempty"`
	// BusinessError marks an explicit superiud/param rejection. Uncertain marks
	// an ambiguous transport/receipt failure (EOF, truncated body, timeout,
	// SSH 255): the mutation may have taken effect, so the client must verify
	// read-only with the original item ID and never assume rejection or resend.
	BusinessError bool `json:"businessError,omitempty"`
	Uncertain     bool `json:"uncertain,omitempty"`
}

// explicitQueueRejection reports errors that provably did not reach or were
// explicitly refused by superiud before queue mutation (local param checks,
// unknown target, unknown op, 4xx HTTP refusal).
func explicitQueueRejection(err error) bool {
	var be rpcBusinessError
	if errors.As(err, &be) {
		return true
	}
	var he httpStatusError
	if errors.As(err, &he) {
		return he.code >= 400 && he.code < 500
	}
	msg := err.Error()
	if errors.Is(err, errQueueUnsupported) || isUnknownOpError(err) {
		return true
	}
	for _, prefix := range []string{"消息内容为空", "缺少待发消息 ID", "unknown project:", "unknown thread in project:", "thread not found", "消息 ID 无效", "invalid prompt"} {
		if strings.Contains(msg, prefix) {
			return true
		}
	}
	return false
}

func queueResult(out rpc.Response) QueueOpResult {
	res := QueueOpResult{Ok: true, ID: out.ID, Delivery: out.Delivery, Text: out.Text}
	if out.Receipt != nil {
		res.At = out.Receipt.At
	}
	return res
}

var errQueueUnsupported = errors.New("当前后端不支持排队发送，请停止当前回复后再发送")

func queueItemsFromLive(in []projects.Outgoing) []QueueItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]QueueItem, 0, len(in))
	for _, m := range in {
		out = append(out, QueueItem{ID: m.ID, Text: m.Text, State: m.State})
	}
	return out
}

func newRequestID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

func normalizeRequestID(id string) string {
	if strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id)
	}
	return newRequestID()
}

func isUnknownOpError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unknown operation")
}

func (s *HTTPServer) handleSendQueueAPI(w http.ResponseWriter, r *http.Request, method string) {
	qb, ok := s.Bridge.(SendQueueBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, errQueueUnsupported.Error())
		return
	}
	ctx := r.Context()
	var (
		result QueueOpResult
		err    error
	)
	switch method {
	case "enqueueMessage":
		var p QueueMessageParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = qb.EnqueueMessage(ctx, p)
		}
	case "steerMessage":
		var p QueueMessageParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = qb.SteerMessage(ctx, p)
		}
	case "editQueuedMessage":
		var p QueueEditParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = qb.EditQueuedMessage(ctx, p)
		}
	case "resendQueuedMessage":
		var p QueueEditParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = qb.ResendQueuedMessage(ctx, p)
		}
	case "discardQueuedMessage", "resumeQueue", "verifyQueuedMessage":
		var p QueueItemParams
		if err = decodeJSON(r, &p); err == nil {
			switch method {
			case "discardQueuedMessage":
				result, err = qb.DiscardQueuedMessage(ctx, p)
			case "resumeQueue":
				result, err = qb.ResumeQueue(ctx, p)
			default:
				result, err = qb.VerifyQueuedMessage(ctx, p)
			}
		}
	}
	if err != nil {
		var be rpcBusinessError
		if errors.As(err, &be) {
			res := queueResult(be.resp)
			res.Ok = false
			res.BusinessError = true
			res.Error = be.msg
			writeJSON(w, http.StatusOK, res)
			return
		}
		if explicitQueueRejection(err) {
			writeJSON(w, http.StatusOK, QueueOpResult{Ok: false, BusinessError: true, Error: err.Error()})
			return
		}
		// Transport / receipt-loss failure: never report as a clean refusal.
		writeJSON(w, http.StatusOK, QueueOpResult{Ok: false, Uncertain: true, Error: err.Error()})
		return
	}
	if result.Error != "" {
		if !result.Ok {
			result.BusinessError = true
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (b *RPCBridge) refreshQueue() {
	b.hub.Publish(PushEvent{Type: "snapshot"})
	b.hub.Publish(PushEvent{Type: "threads"})
	b.wakePoll()
}

func (b *RPCBridge) queueRPC(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	resp, err := b.call(ctx, q)
	defer b.refreshQueue()
	if err != nil {
		if isUnknownOpError(err) {
			return resp, errQueueUnsupported
		}
		return resp, err
	}
	return resp, nil
}

// resolveQueueTarget finds the project/thread for a queue operation. The main
// chat may not exist yet; callers handle that case with the legacy start flow.
func (b *RPCBridge) resolveQueueTarget(ctx context.Context, projectID, threadID string) (rpc.Response, *projects.Project, string, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return resp, nil, "", err
	}
	p := findProject(resp, projectID)
	if p == nil {
		return resp, nil, "", errors.New("unknown project: " + projectID)
	}
	if threadID == "" {
		threadID = resolveMainThread(p)
	}
	if threadID != "" {
		if _, ok := p.Thread(threadID); !ok {
			return resp, nil, "", errors.New("unknown thread in project: " + threadID)
		}
	}
	return resp, p, threadID, nil
}

func (b *RPCBridge) ensureMainThread(ctx context.Context, p *projects.Project, itemID, agent, model string) (string, error) {
	if strings.TrimSpace(agent) == "" {
		pref, _ := b.leadPref(p.ID)
		agent = strings.TrimSpace(pref.LeadAgent)
		if strings.TrimSpace(model) == "" {
			model = strings.TrimSpace(pref.LeadModel)
		}
	}
	if strings.TrimSpace(agent) == "" {
		agent = "claude"
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "start", Project: p.ID, Agent: agent, Model: model,
		Item: itemID, RequestID: itemID,
	})
	if err != nil {
		return "", err
	}
	if out.ID != "" {
		return out.ID, nil
	}
	resp, err := b.snapshot(ctx)
	if err != nil {
		return "", err
	}
	if np := findProject(resp, p.ID); np != nil {
		if id := resolveMainThread(np); id != "" {
			return id, nil
		}
	}
	return "", errors.New("superiud did not return a main chat thread id")
}

func (b *RPCBridge) EnqueueMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.Text) == "" {
		return QueueOpResult{}, errors.New("消息内容为空")
	}
	itemID := strings.TrimSpace(params.ItemID)
	if itemID == "" {
		itemID = normalizeRequestID("")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		// A project without a main chat starts one with dedup key itemID, then
		// enqueues the message with the same logical ID. A retry reuses both.
		threadID, err = b.ensureMainThread(ctx, p, itemID, params.Agent, params.Model)
		if err != nil {
			return QueueOpResult{}, err
		}
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "enqueue", Project: p.ID, Thread: threadID, Text: params.Text,
		Item: itemID, RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) SteerMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.Text) == "" {
		return QueueOpResult{}, errors.New("消息内容为空")
	}
	itemID := strings.TrimSpace(params.ItemID)
	if itemID == "" {
		itemID = normalizeRequestID("")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		threadID, err = b.ensureMainThread(ctx, p, itemID, params.Agent, params.Model)
		if err != nil {
			return QueueOpResult{}, err
		}
	}
	op := "steer"
	if _, ok := p.Thread(threadID); !ok {
		// The thread was just created; no working turn exists to steer.
		op = "enqueue"
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: op, Project: p.ID, Thread: threadID, Text: params.Text,
		Item: itemID, RequestID: normalizeRequestID(params.RequestID),
		ConfirmInterrupt: params.ConfirmInterrupt,
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) EditQueuedMessage(ctx context.Context, params QueueEditParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.Text) == "" {
		return QueueOpResult{}, errors.New("消息内容为空")
	}
	if strings.TrimSpace(params.ItemID) == "" {
		return QueueOpResult{}, errors.New("缺少待发消息 ID")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{}, errors.New("thread not found")
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "editQueued", Project: p.ID, Thread: threadID, Item: params.ItemID,
		Text: params.Text, RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) DiscardQueuedMessage(ctx context.Context, params QueueItemParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.ItemID) == "" {
		return QueueOpResult{}, errors.New("缺少待发消息 ID")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{}, errors.New("thread not found")
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "discard", Project: p.ID, Thread: threadID, Item: params.ItemID,
		RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) ResendQueuedMessage(ctx context.Context, params QueueEditParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.ItemID) == "" {
		return QueueOpResult{}, errors.New("缺少待发消息 ID")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{}, errors.New("thread not found")
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "resend", Project: p.ID, Thread: threadID, Item: params.ItemID,
		Text: strings.TrimSpace(params.Text), RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) VerifyQueuedMessage(ctx context.Context, params QueueItemParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.ItemID) == "" {
		return QueueOpResult{}, errors.New("缺少待发消息 ID")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{Ok: true, ID: params.ItemID, Delivery: "unknown"}, nil
	}
	out, err := b.call(ctx, rpc.Request{
		Op: "queueStatus", Project: p.ID, Thread: threadID, Item: params.ItemID,
	})
	if err != nil {
		if isUnknownOpError(err) {
			return QueueOpResult{}, errQueueUnsupported
		}
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

func (b *RPCBridge) ResumeQueue(ctx context.Context, params QueueItemParams) (QueueOpResult, error) {
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{}, errors.New("thread not found")
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "resumeQueue", Project: p.ID, Thread: threadID,
		RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return queueResult(out), nil
}

var (
	_ SendQueueBridge = (*RPCBridge)(nil)
	_ SendQueueBridge = (*MockBridge)(nil)
)

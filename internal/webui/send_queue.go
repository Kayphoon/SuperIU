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
}

type QueueMessageParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Text      string `json:"text"`
	ItemID    string `json:"itemId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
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
	Error    string `json:"error,omitempty"`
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
	case "discardQueuedMessage", "resumeQueue":
		var p QueueItemParams
		if err = decodeJSON(r, &p); err == nil {
			if method == "discardQueuedMessage" {
				result, err = qb.DiscardQueuedMessage(ctx, p)
			} else {
				result, err = qb.ResumeQueue(ctx, p)
			}
		}
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if result.Error != "" && !result.Ok {
		writeError(w, http.StatusBadGateway, result.Error)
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

func (b *RPCBridge) EnqueueMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.Text) == "" {
		return QueueOpResult{}, errors.New("消息内容为空")
	}
	resp, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		// A project without a main chat starts one on its first message,
		// preserving the existing behavior and agent/model choice.
		if _, err := b.SendMessage(ctx, SendMessageParams{
			ProjectID: p.ID, Text: params.Text, Agent: params.Agent, Model: params.Model,
		}); err != nil {
			return QueueOpResult{}, err
		}
		b.refreshQueue()
		return QueueOpResult{Ok: true, ID: params.ItemID, Delivery: "sent"}, nil
	}
	_ = resp
	q := rpc.Request{
		Op: "enqueue", Project: p.ID, Thread: threadID, Text: params.Text,
		Item: strings.TrimSpace(params.ItemID), RequestID: normalizeRequestID(params.RequestID),
	}
	out, err := b.queueRPC(ctx, q)
	if err != nil {
		return QueueOpResult{}, err
	}
	return QueueOpResult{Ok: true, ID: out.ID, Delivery: out.Delivery}, nil
}

func (b *RPCBridge) SteerMessage(ctx context.Context, params QueueMessageParams) (QueueOpResult, error) {
	if strings.TrimSpace(params.Text) == "" {
		return QueueOpResult{}, errors.New("消息内容为空")
	}
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		if _, err := b.SendMessage(ctx, SendMessageParams{
			ProjectID: p.ID, Text: params.Text, Agent: params.Agent, Model: params.Model,
		}); err != nil {
			return QueueOpResult{}, err
		}
		b.refreshQueue()
		return QueueOpResult{Ok: true, ID: params.ItemID, Delivery: "sent"}, nil
	}
	out, err := b.queueRPC(ctx, rpc.Request{
		Op: "steer", Project: p.ID, Thread: threadID, Text: params.Text,
		Item: strings.TrimSpace(params.ItemID), RequestID: normalizeRequestID(params.RequestID),
	})
	if err != nil {
		return QueueOpResult{}, err
	}
	return QueueOpResult{Ok: true, ID: out.ID, Delivery: out.Delivery}, nil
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
	return QueueOpResult{Ok: true, ID: out.ID, Delivery: out.Delivery}, nil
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
	if _, err := b.queueRPC(ctx, rpc.Request{
		Op: "discard", Project: p.ID, Thread: threadID, Item: params.ItemID,
		RequestID: normalizeRequestID(params.RequestID),
	}); err != nil {
		return QueueOpResult{}, err
	}
	return QueueOpResult{Ok: true, ID: params.ItemID, Delivery: "discarded"}, nil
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
	if _, err := b.queueRPC(ctx, rpc.Request{
		Op: "resend", Project: p.ID, Thread: threadID, Item: params.ItemID,
		Text: strings.TrimSpace(params.Text), RequestID: normalizeRequestID(params.RequestID),
	}); err != nil {
		return QueueOpResult{}, err
	}
	return QueueOpResult{Ok: true, ID: params.ItemID, Delivery: "waiting"}, nil
}

func (b *RPCBridge) ResumeQueue(ctx context.Context, params QueueItemParams) (QueueOpResult, error) {
	_, p, threadID, err := b.resolveQueueTarget(ctx, params.ProjectID, params.ThreadID)
	if err != nil {
		return QueueOpResult{}, err
	}
	if threadID == "" {
		return QueueOpResult{}, errors.New("thread not found")
	}
	if _, err := b.queueRPC(ctx, rpc.Request{
		Op: "resumeQueue", Project: p.ID, Thread: threadID,
		RequestID: normalizeRequestID(params.RequestID),
	}); err != nil {
		return QueueOpResult{}, err
	}
	return QueueOpResult{Ok: true, Delivery: "resumed"}, nil
}

var (
	_ SendQueueBridge = (*RPCBridge)(nil)
	_ SendQueueBridge = (*MockBridge)(nil)
)

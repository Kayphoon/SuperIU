package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// The types below mirror web/src/api/types.ts exactly. In particular,
// ContentPart is a flat union: {type:"tool", tool:{...}}, {type:"text",
// text:"..."}, {type:"progress_card", batchId:"...", ...}, and so on. Do not
// add a wrapper object around parts.

type Project struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Machine    string `json:"machine,omitempty"`
	Remote     bool   `json:"remote,omitempty"`
	Color      string `json:"color,omitempty"`
	Archived   bool   `json:"archived,omitempty"`
	LeadAgent  string `json:"leadAgent,omitempty"`
	LeadModel  string `json:"leadModel,omitempty"`
	LeadStatus string `json:"leadStatus,omitempty"`
	// LeadNeedsApproval is true when the main chat is waiting on a real
	// permission request (structured Ask or terminal-only dialog).
	LeadNeedsApproval bool        `json:"leadNeedsApproval,omitempty"`
	Queue             []QueueItem `json:"queue,omitempty"`
	QueuePaused       bool        `json:"queuePaused,omitempty"`
	QueueProjectHeld  bool        `json:"queueProjectHeld,omitempty"`
	QueueRecoverError string      `json:"queueRecoverError,omitempty"`
	NativeSteer       bool        `json:"nativeSteer"`
}

// QueueItem is one durable outgoing message waiting for a thread's CLI.
type QueueItem struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	State string `json:"state"` // queued, sending, uncertain
}

type StepItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type WorkerThread struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"projectId"`
	TaskID         string     `json:"taskId,omitempty"`
	Batch          string     `json:"batch,omitempty"`
	Title          string     `json:"title"`
	Agent          string     `json:"agent"`
	Model          string     `json:"model,omitempty"`
	Status         string     `json:"status"`
	Gtd            string     `json:"gtd,omitempty"`
	Summary        string     `json:"summary,omitempty"`
	Steps          []StepItem `json:"steps,omitempty"`
	StepDone       int        `json:"stepDone,omitempty"`
	StepTotal      int        `json:"stepTotal,omitempty"`
	LastNote       string     `json:"lastNote,omitempty"`
	Worktree       string     `json:"worktree,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	ContextPercent int        `json:"contextPercent,omitempty"`
	CostUsd        float64    `json:"costUsd,omitempty"`
	UpdatedAt      string     `json:"updatedAt"`
	Unread         bool       `json:"unread,omitempty"`
	// NeedsApproval is true when this worker waits on a real permission
	// request (structured Ask or terminal-only dialog).
	NeedsApproval     bool        `json:"needsApproval,omitempty"`
	Queue             []QueueItem `json:"queue,omitempty"`
	QueuePaused       bool        `json:"queuePaused,omitempty"`
	QueueProjectHeld  bool        `json:"queueProjectHeld,omitempty"`
	QueueRecoverError string      `json:"queueRecoverError,omitempty"`
	NativeSteer       bool        `json:"nativeSteer"`
}

type FeatureTask struct {
	ID          string   `json:"id"`
	ProjectID   string   `json:"projectId"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Description string   `json:"description,omitempty"`
	ThreadIDs   []string `json:"threadIds"`
	StepDone    int      `json:"stepDone,omitempty"`
	StepTotal   int      `json:"stepTotal,omitempty"`
	UpdatedAt   string   `json:"updatedAt"`
}

type ToolPart struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Summary     string `json:"summary,omitempty"`
	ArgsPreview string `json:"argsPreview,omitempty"`
	Input       any    `json:"input,omitempty"`
	Result      string `json:"result,omitempty"`
	Status      string `json:"status"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	FilePath    string `json:"filePath,omitempty"`
	Additions   int    `json:"additions,omitempty"`
	Deletions   int    `json:"deletions,omitempty"`
}

type ProgressCardItem struct {
	ThreadID    string `json:"threadId"`
	Title       string `json:"title"`
	Agent       string `json:"agent"`
	Status      string `json:"status"`
	StepDone    int    `json:"stepDone,omitempty"`
	StepTotal   int    `json:"stepTotal,omitempty"`
	CurrentLine string `json:"currentLine,omitempty"`
}

// ContentPart is the flat ContentPart union from types.ts. Only the fields
// belonging to Type are populated.
type ContentPart struct {
	Type string `json:"type"`

	// TextPart / ThinkingPart
	Text       string `json:"text,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`

	// ToolCallPart
	Tool *ToolPart `json:"tool,omitempty"`

	// ProgressCardPart
	BatchID    string             `json:"batchId,omitempty"`
	Summary    string             `json:"summary,omitempty"`
	DoneCount  int                `json:"doneCount,omitempty"`
	TotalCount int                `json:"totalCount,omitempty"`
	Items      []ProgressCardItem `json:"items,omitempty"`

	// ReportPart
	ThreadID    string `json:"threadId,omitempty"`
	ThreadTitle string `json:"threadTitle,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
	Status      string `json:"status,omitempty"`
}

type ChatMessage struct {
	ID             string        `json:"id"`
	Role           string        `json:"role"`
	AuthorLabel    string        `json:"authorLabel,omitempty"`
	Agent          string        `json:"agent,omitempty"`
	Model          string        `json:"model,omitempty"`
	CreatedAt      string        `json:"createdAt"`
	Parts          []ContentPart `json:"parts"`
	Streaming      bool          `json:"streaming,omitempty"`
	Usage          *MessageUsage `json:"usage,omitempty"`
	CostUsd        float64       `json:"costUsd,omitempty"`
	ContextPercent int           `json:"contextPercent,omitempty"`
}

type MessageUsage struct {
	Input      int `json:"input,omitempty"`
	Output     int `json:"output,omitempty"`
	CacheRead  int `json:"cacheRead,omitempty"`
	CacheWrite int `json:"cacheWrite,omitempty"`
}

type InboxItem struct {
	ID          string   `json:"id"`
	ProjectID   string   `json:"projectId"`
	ThreadID    string   `json:"threadId,omitempty"`
	ThreadTitle string   `json:"threadTitle,omitempty"`
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Detail      string   `json:"detail,omitempty"`
	Options     []string `json:"options,omitempty"`
	CreatedAt   string   `json:"createdAt"`
	// InboxSeq is a bridge-local monotonic first-seen sequence per item ID.
	// Clients use it (and the per-connection baseline) instead of cross-machine clocks.
	InboxSeq uint64 `json:"inboxSeq,omitempty"`
}

type MemoryNote struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Source    string `json:"source"`
	Pinned    bool   `json:"pinned,omitempty"`
	Rev       int    `json:"rev"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ContextFile struct {
	Path    string `json:"path"`
	Pinned  bool   `json:"pinned"`
	AddedBy string `json:"addedBy,omitempty"`
	Size    int    `json:"size,omitempty"`
	Preview string `json:"preview,omitempty"`
}

type ContextData struct {
	ProjectID    string        `json:"projectId"`
	Instructions string        `json:"instructions,omitempty"`
	Notes        []MemoryNote  `json:"notes"`
	Files        []ContextFile `json:"files"`
}

type DiffFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Diff      string `json:"diff"`
}

type GitStatus struct {
	Branch string     `json:"branch,omitempty"`
	Ahead  int        `json:"ahead,omitempty"`
	Behind int        `json:"behind,omitempty"`
	Files  []DiffFile `json:"files"`
}

type ModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Group string `json:"group"`
}

type Connection struct {
	Ok         bool   `json:"ok"`
	Label      string `json:"label"`
	ServerName string `json:"serverName,omitempty"`
}

type BootstrapData struct {
	Projects        []Project      `json:"projects"`
	ActiveProjectID string         `json:"activeProjectId,omitempty"`
	Threads         []WorkerThread `json:"threads"`
	Tasks           []FeatureTask  `json:"tasks"`
	Inbox           []InboxItem    `json:"inbox"`
	Models          []ModelOption  `json:"models"`
	Connection      Connection     `json:"connection"`
}

// Request parameter structs. JSON tags are camelCase to match types.ts; the
// frontend sends flat objects, never wrapped in {params: ...}.

type GetMessagesParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Before    string `json:"before,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type GetMessagesResult struct {
	Messages []ChatMessage `json:"messages"`
	HasMore  bool          `json:"hasMore"`
	Title    string        `json:"title,omitempty"`
	Session  string        `json:"session,omitempty"`
	// Streaming and Active mirror the aligned SSE `messages` push fields so HTTP
	// recovery and live pushes share one message source and turn activity state.
	Streaming bool  `json:"streaming,omitempty"`
	Active    *bool `json:"active,omitempty"`
}

type WorkerDetailParams struct {
	ThreadID string `json:"threadId"`
}

type TaskDetailParams struct {
	TaskID string `json:"taskId"`
}

type ProjectParams struct {
	ProjectID string `json:"projectId"`
}

type SendMessageParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Text      string `json:"text"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
}

type SendMessageResult struct {
	Ok      bool         `json:"ok"`
	Message *ChatMessage `json:"message,omitempty"`
}

type InterruptParams struct {
	ThreadID  string `json:"threadId,omitempty"`
	ProjectID string `json:"projectId"`
}

type AnswerInboxParams struct {
	InboxID     string `json:"inboxId"`
	OptionIndex *int   `json:"optionIndex,omitempty"`
	Text        string `json:"text,omitempty"`
}

type CreateTaskParams struct {
	ProjectID   string `json:"projectId"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type UpdateTaskStatusParams struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"`
}

type RememberParams struct {
	ProjectID string `json:"projectId"`
	Text      string `json:"text"`
}

type RememberResult struct {
	Ok   bool        `json:"ok"`
	Note *MemoryNote `json:"note,omitempty"`
}

type EditMemoryParams struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
	Text      string `json:"text"`
	Rev       int    `json:"rev"`
}

type EditMemoryResult struct {
	Ok    bool        `json:"ok"`
	Note  *MemoryNote `json:"note,omitempty"`
	Error string      `json:"error,omitempty"`
}

type SetPinnedFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	Pinned    bool   `json:"pinned"`
}

type AddContextFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
}

type RemoveContextFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
}

type CreateProjectParams struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Machine   string `json:"machine,omitempty"`
	LeadAgent string `json:"leadAgent,omitempty"`
	LeadModel string `json:"leadModel,omitempty"`
}

type SetLeadParams struct {
	ProjectID string `json:"projectId"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
}

type SetRightPanelParams struct {
	Width *int  `json:"width,omitempty"`
	Open  *bool `json:"open,omitempty"`
}

type OKResult struct {
	Ok bool `json:"ok"`
}

type WorkerDetail struct {
	Thread   WorkerThread  `json:"thread"`
	Messages []ChatMessage `json:"messages"`
	Git      *GitStatus    `json:"git,omitempty"`
	Todos    []StepItem    `json:"todos,omitempty"`
}

type TaskDetailResult struct {
	Task    FeatureTask    `json:"task"`
	Threads []WorkerThread `json:"threads"`
	Diff    []DiffFile     `json:"diff"`
}

// PushEvent mirrors the PushEvent union. MarshalJSON keeps the shape exact:
// snapshot/threads/tasks only have type; context has projectId; messages has
// messages; inbox has items (even when empty).
type PushEvent struct {
	Type          string        `json:"type"`
	ProjectID     string        `json:"projectId,omitempty"`
	ThreadID      string        `json:"threadId,omitempty"`
	Messages      []ChatMessage `json:"messages,omitempty"`
	Streaming     bool          `json:"streaming,omitempty"`
	Session       string        `json:"session,omitempty"`
	Active        *bool         `json:"active,omitempty"`
	Items         []InboxItem   `json:"items,omitempty"`
	InboxBaseline bool          `json:"inboxBaseline,omitempty"`
	InboxEpoch    string        `json:"inboxEpoch,omitempty"`
	InboxMaxSeq   uint64        `json:"inboxMaxSeq,omitempty"`
}

func (e PushEvent) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": e.Type}
	if e.ProjectID != "" {
		m["projectId"] = e.ProjectID
	}
	switch e.Type {
	case "messages":
		msgs := e.Messages
		if msgs == nil {
			msgs = []ChatMessage{}
		}
		m["messages"] = msgs
		if e.ThreadID != "" {
			m["threadId"] = e.ThreadID
		}
		m["streaming"] = e.Streaming
		if e.Session != "" {
			m["session"] = e.Session
		}
		if e.Active != nil {
			m["active"] = *e.Active
		}
	case "inbox":
		items := e.Items
		if items == nil {
			items = []InboxItem{}
		}
		m["items"] = items
		if e.InboxBaseline {
			m["inboxBaseline"] = true
		}
		if e.InboxEpoch != "" {
			m["inboxEpoch"] = e.InboxEpoch
		}
		if e.InboxMaxSeq != 0 {
			m["inboxMaxSeq"] = e.InboxMaxSeq
		}
	}
	return json.Marshal(m)
}

// Bridge is the Go counterpart of ApiBridge in types.ts. All 20 methods are
// present; onEvent is served over GET /api/events (SSE) instead of a POST
// route, while the Go method lets the HTTP server subscribe to push events.
type Bridge interface {
	GetBootstrap(ctx context.Context) (BootstrapData, error)
	GetMessages(ctx context.Context, params GetMessagesParams) (GetMessagesResult, error)
	GetWorkerDetail(ctx context.Context, params WorkerDetailParams) (WorkerDetail, error)
	GetTaskDetail(ctx context.Context, params TaskDetailParams) (TaskDetailResult, error)
	GetContext(ctx context.Context, params ProjectParams) (ContextData, error)
	GetProjectDiff(ctx context.Context, params ProjectParams) (GitStatus, error)
	SendMessage(ctx context.Context, params SendMessageParams) (SendMessageResult, error)
	Interrupt(ctx context.Context, params InterruptParams) (OKResult, error)
	AnswerInbox(ctx context.Context, params AnswerInboxParams) (OKResult, error)
	CreateTask(ctx context.Context, params CreateTaskParams) (FeatureTask, error)
	UpdateTaskStatus(ctx context.Context, params UpdateTaskStatusParams) (OKResult, error)
	Remember(ctx context.Context, params RememberParams) (RememberResult, error)
	EditMemory(ctx context.Context, params EditMemoryParams) (EditMemoryResult, error)
	SetPinnedFile(ctx context.Context, params SetPinnedFileParams) (OKResult, error)
	AddContextFile(ctx context.Context, params AddContextFileParams) (OKResult, error)
	RemoveContextFile(ctx context.Context, params RemoveContextFileParams) (OKResult, error)
	CreateProject(ctx context.Context, params CreateProjectParams) (Project, error)
	SetLead(ctx context.Context, params SetLeadParams) (OKResult, error)
	SetRightPanel(ctx context.Context, params SetRightPanelParams) (OKResult, error)
	OnEvent(handler func(PushEvent)) (unsubscribe func(), err error)
}

// EventHub is a small non-blocking fan-out used by both bridges. Slow
// subscribers drop events instead of blocking the backend.
type EventHub struct {
	mu   sync.Mutex
	next int
	subs map[int]chan PushEvent
}

func NewEventHub() *EventHub {
	return &EventHub{subs: map[int]chan PushEvent{}}
}

func (h *EventHub) Subscribe() (<-chan PushEvent, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := h.next
	h.next++
	ch := make(chan PushEvent, 32)
	h.subs[id] = ch
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			h.mu.Lock()
			if c, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(c)
			}
			h.mu.Unlock()
		})
	}
	return ch, unsub
}

func (h *EventHub) Publish(ev PushEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// subscribeHelper turns a hub subscription into Bridge.OnEvent's callback
// contract with a clean, idempotent unsubscribe.
func subscribeHelper(hub *EventHub, handler func(PushEvent)) (func(), error) {
	if handler == nil {
		return func() {}, nil
	}
	ch, unsub := hub.Subscribe()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return
				}
				handler(ev)
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			unsub()
		})
	}, nil
}

// HTTPServer serves the embedded frontend, /bridge.js, the camelCase RPC
// routes under /api/ and the SSE stream at /api/events.
type HTTPServer struct {
	Bridge   Bridge
	Static   fs.FS
	BridgeJS string
	// AllowedOrigin is an optional explicit cross-origin frontend URL
	// (for example --allow-origin http://127.0.0.1:5173). Empty means only
	// same-origin loopback requests are allowed.
	AllowedOrigin string
}

func NewHTTPServer(bridge Bridge) *HTTPServer {
	return NewHTTPServerWithAllowedOrigin(bridge, "")
}

func NewHTTPServerWithAllowedOrigin(bridge Bridge, allowedOrigin string) *HTTPServer {
	return &HTTPServer{
		Bridge:        bridge,
		Static:        DistFS(),
		BridgeJS:      BridgeScript(),
		AllowedOrigin: strings.TrimSpace(allowedOrigin),
	}
}

// isLoopbackHost reports whether host is one of the local loopback names.
func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(host), "[]")
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// originAllowed validates the Origin header. Requests without Origin (curl,
// same-origin navigation, non-browser clients) are allowed by ServeHTTP
// before calling this. A browser Origin is allowed only when it is a loopback
// origin matching the request Host, or matches the explicit AllowedOrigin.
func (s *HTTPServer) originAllowed(origin, requestHost string) bool {
	if s.AllowedOrigin != "" {
		if origin == s.AllowedOrigin {
			return true
		}
		if u, err := url.Parse(s.AllowedOrigin); err == nil && u.Scheme != "" && u.Host != "" {
			if origin == u.Scheme+"://"+u.Host {
				return true
			}
		}
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if !isLoopbackHost(u.Hostname()) {
		return false
	}
	return strings.EqualFold(u.Host, requestHost)
}

func (s *HTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origins := r.Header.Values("Origin")
	if len(origins) > 1 {
		writeError(w, http.StatusForbidden, "forbidden origin")
		return
	}
	origin := ""
	if len(origins) == 1 {
		origin = strings.TrimSpace(origins[0])
	}
	if origin != "" {
		if !s.originAllowed(origin, r.Host) {
			writeError(w, http.StatusForbidden, "forbidden origin")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch {
	case r.URL.Path == "/bridge.js":
		s.handleBridgeJS(w, r)
	case r.URL.Path == "/api/events":
		s.handleEvents(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		s.handleAPI(w, r)
	default:
		s.handleStatic(w, r)
	}
}

func (s *HTTPServer) handleBridgeJS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, s.BridgeJS)
}

func (s *HTTPServer) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fsys := s.Static
	if fsys == nil {
		fsys = DistFS()
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		// SPA fallback for extension-less paths.
		if !strings.Contains(path.Base(name), ".") {
			if fallback, ferr := fs.ReadFile(fsys, "index.html"); ferr == nil {
				data, err, name = fallback, nil, "index.html"
			}
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	if name == "index.html" {
		data = injectBridgeScript(data)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	} else if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", http.DetectContentType(data))
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

func injectBridgeScript(html []byte) []byte {
	if bytes.Contains(html, []byte(`src="/bridge.js"`)) {
		return html
	}
	tag := []byte(`<script src="/bridge.js"></script>`)
	lower := bytes.ToLower(html)
	if i := bytes.Index(lower, []byte("</head>")); i >= 0 {
		out := make([]byte, 0, len(html)+len(tag))
		out = append(out, html[:i]...)
		out = append(out, tag...)
		out = append(out, html[i:]...)
		return out
	}
	out := make([]byte, 0, len(tag)+len(html))
	out = append(out, tag...)
	out = append(out, html...)
	return out
}

func (s *HTTPServer) handleAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	ctx := r.Context()
	var (
		result any
		err    error
	)
	switch method {
	case "getBootstrap":
		result, err = s.Bridge.GetBootstrap(ctx)
	case "getMessages":
		var p GetMessagesParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.GetMessages(ctx, p)
		}
	case "getWorkerDetail":
		var p WorkerDetailParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.GetWorkerDetail(ctx, p)
		}
	case "getTaskDetail":
		var p TaskDetailParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.GetTaskDetail(ctx, p)
		}
	case "getContext":
		var p ProjectParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.GetContext(ctx, p)
		}
	case "getProjectDiff":
		var p ProjectParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.GetProjectDiff(ctx, p)
		}
	case "sendMessage":
		var p SendMessageParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.SendMessage(ctx, p)
		}
	case "interrupt":
		var p InterruptParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.Interrupt(ctx, p)
		}
	case "answerInbox":
		var p AnswerInboxParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.AnswerInbox(ctx, p)
		}
	case "createTask":
		var p CreateTaskParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.CreateTask(ctx, p)
		}
	case "updateTaskStatus":
		var p UpdateTaskStatusParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.UpdateTaskStatus(ctx, p)
		}
	case "remember":
		var p RememberParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.Remember(ctx, p)
		}
	case "editMemory":
		var p EditMemoryParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.EditMemory(ctx, p)
		}
	case "setPinnedFile":
		var p SetPinnedFileParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.SetPinnedFile(ctx, p)
		}
	case "addContextFile":
		var p AddContextFileParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.AddContextFile(ctx, p)
		}
	case "removeContextFile":
		var p RemoveContextFileParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.RemoveContextFile(ctx, p)
		}
	case "createProject":
		var p CreateProjectParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.CreateProject(ctx, p)
		}
	case "setLead":
		var p SetLeadParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.SetLead(ctx, p)
		}
	case "setRightPanel":
		var p SetRightPanelParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = s.Bridge.SetRightPanel(ctx, p)
		}
	case "getScreen", "sendInput", "sendKey":
		s.handleTerminalAPI(w, r, method)
		return
	case "readFile", "writeFile", "searchMessages", "listProjectFiles", "getFileDiff":
		s.handleExtraAPI(w, r, method)
		return
	case "getUsageStats":
		s.handleUsageAPI(w, r)
		return
	case "mergeTrainStatus", "mergeTrainAction":
		s.handleMergeTrainAPI(w, r, method)
		return
	case "getFeatureProgress":
		s.handleFeatureProgressAPI(w, r)
		return
	case "enqueueMessage", "editQueuedMessage", "discardQueuedMessage", "resendQueuedMessage", "steerMessage", "resumeQueue", "verifyQueuedMessage":
		s.handleSendQueueAPI(w, r, method)
		return
	default:
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown bridge method: %s", method))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *HTTPServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	// Capture the current structured Inbox baseline BEFORE subscribing so any
	// change push delivered after subscribe cannot already be part of baseline.
	// Written only to this SSE connection (never a client view RPC request).
	var baselineEv *PushEvent
	if provider, ok := s.Bridge.(interface{ InboxBaselineEvent() PushEvent }); ok {
		bev := provider.InboxBaselineEvent()
		bev.Type = "inbox"
		bev.InboxBaseline = true
		baselineEv = &bev
	}
	events := make(chan PushEvent, 32)
	unsub, err := s.Bridge.OnEvent(func(ev PushEvent) {
		select {
		case events <- ev:
		default:
		}
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "retry: 2000\n\n")
	if baselineEv != nil {
		if data, merr := json.Marshal(*baselineEv); merr == nil {
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
		}
	}
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			data, merr := json.Marshal(ev)
			if merr != nil {
				continue
			}
			if _, werr := fmt.Fprintf(w, "event: message\ndata: %s\n\n", data); werr != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func decodeJSON(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// BridgeScript returns the JS glue defining window.superiu with all 20
// methods. Each RPC method POSTs a flat JSON body to /api/<method> and
// onEvent subscribes to /api/events via EventSource.
func BridgeScript() string {
	methods := []string{
		"getBootstrap", "getMessages", "getWorkerDetail", "getTaskDetail",
		"getContext", "getProjectDiff", "sendMessage", "interrupt",
		"answerInbox", "createTask", "updateTaskStatus", "remember",
		"editMemory", "setPinnedFile", "addContextFile", "removeContextFile",
		"createProject", "setLead", "setRightPanel",
		"getScreen", "sendInput", "sendKey",
		"readFile", "writeFile", "searchMessages", "listProjectFiles", "getFileDiff",
		"getUsageStats",
		"mergeTrainStatus", "mergeTrainAction",
		"getFeatureProgress",
		"enqueueMessage", "editQueuedMessage", "discardQueuedMessage",
		"resendQueuedMessage", "steerMessage", "resumeQueue", "verifyQueuedMessage",
	}
	var b strings.Builder
	b.WriteString(`(function () {
  function apiBase() {
    return window.__SUPERIU_API_BASE__ || '';
  }
  function call(method, args) {
    return fetch(apiBase() + '/api/' + method, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(args === undefined ? {} : args)
    }).then(function (r) {
      return r.text().then(function (t) {
        var data = {};
        var parseFailed = false;
        if (t) {
          try { data = JSON.parse(t); } catch (e) { parseFailed = true; }
        } else {
          parseFailed = true;
        }
        var strictQueue = method.indexOf('Queue') >= 0 || method === 'enqueueMessage' || method === 'steerMessage';
        if (r.ok && parseFailed && (t || strictQueue)) {
          var perr = new Error('incomplete or invalid response body');
          perr.uncertain = true;
          throw perr;
        }
        if (!r.ok) {
          var err = new Error(data.error || ('HTTP ' + r.status));
          if (data && data.businessError) err.businessRejected = true;
          if (data && data.uncertain) err.uncertain = true;
          throw err;
        }
        return data;
      });
    });
  }
  var bridge = {};
  var methods = [
`)
	for _, m := range methods {
		fmt.Fprintf(&b, "    %q,\n", m)
	}
	b.WriteString(`  ];
  methods.forEach(function (method) {
    bridge[method] = function (args) { return call(method, args); };
  });
  var eventListeners = [];
  var sharedEvents = null;
  function ensureEvents() {
    if (sharedEvents) return;
    var es = new EventSource(apiBase() + '/api/events');
    es.addEventListener('message', function (ev) {
      var parsed;
      try { parsed = JSON.parse(ev.data); } catch (_) { return; }
      eventListeners.slice().forEach(function (handler) {
        try { handler(parsed); } catch (_) {}
      });
    });
    sharedEvents = es;
  }
  bridge.onEvent = function (handler) {
    eventListeners.push(handler);
    ensureEvents();
    var active = true;
    return function () {
      if (!active) return;
      active = false;
      var idx = eventListeners.indexOf(handler);
      if (idx >= 0) eventListeners.splice(idx, 1);
      if (eventListeners.length === 0 && sharedEvents) {
        sharedEvents.close();
        sharedEvents = null;
      }
    };
  };
  window.superiu = bridge;
})();
`)
	return b.String()
}

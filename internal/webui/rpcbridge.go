package webui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// rpcTransport abstracts the way requests reach superiud: the existing SSH
// bridge (internal/rpc.Client) or a direct unix-socket/TCP HTTP endpoint
// supplied with --addr.
type rpcTransport interface {
	Call(ctx context.Context, q rpc.Request) (rpc.Response, error)
	Close() error
}

type sshTransport struct {
	client *rpc.Client
}

func (s *sshTransport) Call(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	// rpc.Client.Call has no context parameter; RPCBridge.raw enforces the
	// 15 s bound with a select and lets this call finish in the background.
	return s.client.Call(q)
}

func (s *sshTransport) Close() error {
	s.client.Close()
	return nil
}

type httpTransport struct {
	client *http.Client
	url    string
}

func newHTTPTransport(addr string) (*httpTransport, error) {
	var baseURL string
	var dial func(ctx context.Context, network, address string) (net.Conn, error)
	switch {
	case strings.HasPrefix(addr, "unix://"):
		sock := strings.TrimPrefix(addr, "unix://")
		if sock == "" {
			return nil, errors.New("empty unix socket path")
		}
		baseURL = "http://localhost"
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}
	case strings.HasPrefix(addr, "/"):
		sock := addr
		baseURL = "http://localhost"
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}
	case strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://"):
		baseURL = strings.TrimRight(addr, "/")
	default:
		if !strings.Contains(addr, ":") {
			return nil, fmt.Errorf("invalid rpc addr %q (want host:port, unix socket path, or http://...)", addr)
		}
		baseURL = "http://" + addr
	}
	url := baseURL
	if !strings.HasSuffix(url, rpc.Endpoint) {
		url += rpc.Endpoint
	}
	tr := &http.Transport{MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second}
	if dial != nil {
		tr.DialContext = dial
	}
	return &httpTransport{client: &http.Client{Transport: tr, Timeout: 20 * time.Second}, url: url}, nil
}

func (h *httpTransport) Call(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return rpc.Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(body))
	if err != nil {
		return rpc.Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return rpc.Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rpc.Response{}, fmt.Errorf("superiud rejected request: %s", resp.Status)
	}
	const max = 96 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(data) > max {
		return rpc.Response{}, errors.New("incomplete or oversized superiud response")
	}
	var out *rpc.Response
	if err := json.Unmarshal(data, &out); err != nil || out == nil {
		return rpc.Response{}, errors.New("invalid superiud response")
	}
	return *out, nil
}

func (h *httpTransport) Close() error {
	h.client.CloseIdleConnections()
	return nil
}

// RPCBridge maps the WebUI ApiBridge onto real superiud RPC operations.
//
// Mapping notes (also see individual methods):
//   - getBootstrap/getMessages/getWorkerDetail/getTaskDetail/getContext read
//     snapshot/messages/task and convert superiud state + live views.
//   - sendMessage/interrupt/answerInbox/createTask/updateTaskStatus/remember/
//     setPinnedFile/addContextFile/removeContextFile/createProject/setLead use
//     real RPC ops (send, stop, answer, addFeature, setStatus, remember,
//     pinFile, addFile, removeFile, create, switchLead).
//   - getProjectDiff prefers the projectDiff RPC (remote git) and falls back
//     to local git in the project root when the op is unavailable.
//   - editMemory prefers the editMemory RPC and falls back to Op:"update" with
//     the current project Rev and rewritten Memory for older daemons.
//   - setRightPanel is client-only UI state kept in memory.
//   - context file previews are read locally when the project root exists on
//     this machine; remote roots simply omit preview/size.
//
// All RPC calls are wrapped in context.WithTimeout(≤15s); none of the methods
// panic on transport failures.
type RPCBridge struct {
	transport  rpcTransport
	hub        *EventHub
	label      string
	serverName string

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	sigMu   sync.Mutex
	lastSig string

	panelMu         sync.Mutex
	rightPanelWidth int
	rightPanelOpen  bool
}

func NewRPCBridge(addr string) (*RPCBridge, error) {
	addr = strings.TrimSpace(addr)
	var tr rpcTransport
	label := "superiud"
	serverName := "dev"
	if addr == "" {
		// Same transport as cmd/projects: internal/rpc.Client dials the dev
		// SSH host and runs `superiud bridge`.
		tr = &sshTransport{client: rpc.NewClient()}
		label = "superiud（SSH dev）"
	} else {
		ht, err := newHTTPTransport(addr)
		if err != nil {
			return nil, err
		}
		tr = ht
		serverName = addr
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &RPCBridge{
		transport:       tr,
		hub:             NewEventHub(),
		label:           label,
		serverName:      serverName,
		ctx:             ctx,
		cancel:          cancel,
		rightPanelWidth: 380,
		rightPanelOpen:  true,
	}
	b.wg.Add(1)
	go b.pollLoop()
	return b, nil
}

func (b *RPCBridge) Close() {
	b.cancel()
	b.wg.Wait()
	_ = b.transport.Close()
}

func (b *RPCBridge) OnEvent(handler func(PushEvent)) (func(), error) {
	return subscribeHelper(b.hub, handler)
}

// raw sends one RPC with a 15 second ceiling. The goroutine exists because
// internal/rpc.Client.Call does not accept a context; for the HTTP transport
// the context is also passed to net/http so the request is actually aborted.
func (b *RPCBridge) raw(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	type outcome struct {
		resp rpc.Response
		err  error
	}
	ch := make(chan outcome, 1)
	go func() {
		resp, err := b.transport.Call(ctx, q)
		ch <- outcome{resp: resp, err: err}
	}()
	select {
	case <-ctx.Done():
		return rpc.Response{}, fmt.Errorf("superiud RPC timeout: %w", ctx.Err())
	case out := <-ch:
		return out.resp, out.err
	}
}

func (b *RPCBridge) call(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	resp, err := b.raw(ctx, q)
	if err != nil {
		return resp, err
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

func (b *RPCBridge) pollLoop() {
	defer b.wg.Done()
	ticker := time.NewTicker(2500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
			resp, err := b.call(ctx, rpc.Request{Op: "snapshot"})
			cancel()
			if err != nil {
				continue
			}
			sig := snapshotSignature(resp)
			b.sigMu.Lock()
			changed := sig != b.lastSig
			b.lastSig = sig
			b.sigMu.Unlock()
			if changed {
				b.hub.Publish(PushEvent{Type: "snapshot"})
				b.hub.Publish(PushEvent{Type: "threads"})
			}
		}
	}
}

func snapshotSignature(resp rpc.Response) string {
	payload, _ := json.Marshal(struct {
		Revision string
		Live     map[string]rpc.Live
	}{resp.Revision, resp.Live})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (b *RPCBridge) machineLabel() string {
	if b.serverName == "dev" {
		return "dev"
	}
	if strings.Contains(b.serverName, "127.0.0.1") || strings.Contains(b.serverName, "localhost") || strings.HasPrefix(b.serverName, "/") {
		return "本机"
	}
	return b.serverName
}

func mapAgent(agent string) string {
	if agent == "agy-acp" {
		return "agy"
	}
	return agent
}

func mapLiveStatus(state string) string {
	switch state {
	case "starting", "working":
		return "working"
	case "needs_you":
		return "needs_input"
	case "done":
		return "done"
	case "error":
		return "error"
	case "idle", "ended", "":
		return "idle"
	default:
		return "idle"
	}
}

func mapLeadStatus(state string) string {
	switch mapLiveStatus(state) {
	case "working":
		return "working"
	case "needs_input":
		return "needs_input"
	case "error":
		return "error"
	default:
		return "idle"
	}
}

func mapTaskStatus(status string) string {
	switch status {
	case "doing", "running":
		return "running"
	case "review":
		return "review"
	case "done":
		return "done"
	default:
		return "todo"
	}
}

func msToISO(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func shortenText(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (b *RPCBridge) snapshot(ctx context.Context) (rpc.Response, error) {
	return b.call(ctx, rpc.Request{Op: "snapshot"})
}

func (b *RPCBridge) GetBootstrap(ctx context.Context) (BootstrapData, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return BootstrapData{}, err
	}
	return b.bootstrapFrom(resp), nil
}

func (b *RPCBridge) bootstrapFrom(resp rpc.Response) BootstrapData {
	out := BootstrapData{
		Projects: []Project{},
		Threads:  []WorkerThread{},
		Tasks:    []FeatureTask{},
		Inbox:    []InboxItem{},
		Models:   defaultModels(),
		Connection: Connection{
			Ok:         true,
			Label:      b.label,
			ServerName: b.serverName,
		},
	}
	if resp.State == nil {
		return out
	}
	out.ActiveProjectID = resp.State.Active
	machine := b.machineLabel()
	for i := range resp.State.Projects {
		p := &resp.State.Projects[i]
		proj := Project{
			ID:       p.ID,
			Name:     p.Name,
			Path:     p.Root,
			Machine:  machine,
			Remote:   machine != "本机",
			Archived: p.Archived,
		}
		if lt, ok := p.Thread(p.PrimaryID); ok {
			proj.LeadAgent = mapAgent(lt.Agent)
			proj.LeadModel = lt.Model
			proj.LeadStatus = mapLeadStatus(resp.Live[lt.ID].State)
		} else {
			proj.LeadStatus = "idle"
		}
		out.Projects = append(out.Projects, proj)

		for j := range p.ProjectThreads {
			t := &p.ProjectThreads[j]
			live := resp.Live[t.ID]
			wt := b.threadFrom(p, t, "", "", live)
			out.Threads = append(out.Threads, wt)
			if item, ok := inboxFromLive(p.ID, t, wt.Title, live); ok {
				out.Inbox = append(out.Inbox, item)
			}
		}
		for fi := range p.Features {
			f := &p.Features[fi]
			task := FeatureTask{
				ID:          f.ID,
				ProjectID:   p.ID,
				Title:       f.Title,
				Status:      mapTaskStatus(f.Status),
				Description: f.Notes,
				ThreadIDs:   []string{},
				UpdatedAt:   msToISO(f.UpdatedAt),
			}
			if task.UpdatedAt == "" {
				task.UpdatedAt = nowISO()
			}
			for ti := range f.Threads {
				t := &f.Threads[ti]
				task.ThreadIDs = append(task.ThreadIDs, t.ID)
				live := resp.Live[t.ID]
				wt := b.threadFrom(p, t, f.ID, f.Title, live)
				if wt.StepDone > task.StepDone {
					task.StepDone = wt.StepDone
				}
				if wt.StepTotal > task.StepTotal {
					task.StepTotal = wt.StepTotal
				}
				out.Threads = append(out.Threads, wt)
				if item, ok := inboxFromLive(p.ID, t, wt.Title, live); ok {
					out.Inbox = append(out.Inbox, item)
				}
			}
			out.Tasks = append(out.Tasks, task)
		}
	}
	return out
}

func inboxFromLive(projectID string, t *projects.Thread, title string, live rpc.Live) (InboxItem, bool) {
	if live.Ask == nil {
		return InboxItem{}, false
	}
	ask := live.Ask
	opts := make([]string, 0, len(ask.Options))
	for _, o := range ask.Options {
		opts = append(opts, o.Label)
	}
	kind := "question"
	if ask.Approval {
		kind = "approval"
	}
	detail := ask.Detail
	if detail == "" {
		detail = live.Reply
	}
	return InboxItem{
		// The composite ID lets answerInbox recover project/thread/ask
		// without keeping server-side session state.
		ID:          projectID + "|" + t.ID + "|" + ask.ID,
		ProjectID:   projectID,
		ThreadID:    t.ID,
		ThreadTitle: title,
		Kind:        kind,
		Title:       ask.Question,
		Detail:      detail,
		Options:     opts,
		CreatedAt:   nowISO(),
	}, true
}

func (b *RPCBridge) threadFrom(p *projects.Project, t *projects.Thread, taskID, featureTitle string, live rpc.Live) WorkerThread {
	status := mapLiveStatus(live.State)
	if live.State == "" && t.Pane == "" {
		status = "idle"
	}
	title := featureTitle
	if title == "" {
		switch {
		case t.ID == p.PrimaryID || t.Led:
			title = "主对话"
		case strings.TrimSpace(t.Task) != "":
			title = shortenText(strings.SplitN(t.Task, "\n", 2)[0], 60)
		case t.N > 0:
			title = fmt.Sprintf("#%d", t.N)
		default:
			title = t.ID
		}
	}
	steps := make([]StepItem, 0, len(live.Todos))
	for _, td := range live.Todos {
		steps = append(steps, StepItem{Text: td.Text, Done: td.State == "done"})
	}
	if len(steps) == 0 && t.Progress != nil {
		for i, s := range t.Progress.Steps {
			steps = append(steps, StepItem{Text: s, Done: i < t.Progress.Done})
		}
	}
	done := 0
	for _, s := range steps {
		if s.Done {
			done++
		}
	}
	lastNote := live.Step
	if lastNote == "" && live.Ask != nil {
		lastNote = live.Ask.Question
	}
	if lastNote == "" && live.Reply != "" {
		lastNote = shortenText(live.Reply, 140)
	}
	summary := shortenText(live.Reply, 200)
	if summary == "" {
		summary = shortenText(t.Task, 160)
	}
	updatedAt := msToISO(live.Since)
	if updatedAt == "" {
		updatedAt = msToISO(t.BusyAt)
	}
	if updatedAt == "" {
		updatedAt = msToISO(t.CreatedAt)
	}
	if updatedAt == "" {
		updatedAt = nowISO()
	}
	gtd := "in_progress"
	switch status {
	case "needs_input":
		gtd = "inbox"
	case "done":
		gtd = "done"
	}
	return WorkerThread{
		ID:        t.ID,
		ProjectID: p.ID,
		TaskID:    taskID,
		Batch:     t.Batch,
		Title:     title,
		Agent:     mapAgent(t.Agent),
		Model:     t.Model,
		Status:    status,
		Gtd:       gtd,
		Summary:   summary,
		Steps:     steps,
		StepDone:  done,
		StepTotal: len(steps),
		LastNote:  lastNote,
		Worktree:  t.Dir,
		Branch:    t.Branch,
		UpdatedAt: updatedAt,
		Unread:    live.State == "done" && t.Seen == 0,
		// contextPercent/costUsd are not exposed by superiud's live view.
	}
}

func findProject(resp rpc.Response, projectID string) *projects.Project {
	if resp.State == nil {
		return nil
	}
	for i := range resp.State.Projects {
		if resp.State.Projects[i].ID == projectID {
			return &resp.State.Projects[i]
		}
	}
	return nil
}

func findThread(resp rpc.Response, threadID string) (*projects.Project, *projects.Thread, string, rpc.Live, bool) {
	if resp.State == nil || threadID == "" {
		return nil, nil, "", rpc.Live{}, false
	}
	for i := range resp.State.Projects {
		p := &resp.State.Projects[i]
		for j := range p.ProjectThreads {
			if p.ProjectThreads[j].ID == threadID {
				t := &p.ProjectThreads[j]
				return p, t, "", resp.Live[t.ID], true
			}
		}
		for fi := range p.Features {
			f := &p.Features[fi]
			for ti := range f.Threads {
				if f.Threads[ti].ID == threadID {
					t := &f.Threads[ti]
					return p, t, f.ID, resp.Live[t.ID], true
				}
			}
		}
	}
	return nil, nil, "", rpc.Live{}, false
}

func resolveMainThread(p *projects.Project) string {
	if p == nil {
		return ""
	}
	if p.PrimaryID != "" {
		if _, ok := p.Thread(p.PrimaryID); ok {
			return p.PrimaryID
		}
	}
	if n := len(p.Leads); n > 0 {
		id := p.Leads[n-1].Thread
		if _, ok := p.Thread(id); ok {
			return id
		}
	}
	if len(p.ProjectThreads) > 0 {
		return p.ProjectThreads[0].ID
	}
	return ""
}

func (b *RPCBridge) GetMessages(ctx context.Context, params GetMessagesParams) (GetMessagesResult, error) {
	threadID := params.ThreadID
	title := ""
	model := ""
	snap, err := b.snapshot(ctx)
	if err != nil {
		return GetMessagesResult{}, err
	}
	p := findProject(snap, params.ProjectID)
	if p == nil {
		return GetMessagesResult{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	if threadID == "" {
		threadID = resolveMainThread(p)
		title = p.Name + " · 主对话"
	}
	var thread *projects.Thread
	if threadID != "" {
		if t, ok := p.Thread(threadID); ok {
			thread = &t
			model = t.Model
		}
	}
	if threadID == "" {
		return GetMessagesResult{Messages: []ChatMessage{}, HasMore: false, Title: title}, nil
	}

	// Prefer the local TUI session record when it can be located on this
	// machine: it carries structured thinking/tool/result data. Remote
	// superiud deployments fall back to the RPC messages stream below.
	if msgs, ok := b.transcriptMessages(snap, p, thread); ok {
		hasMore := false
		if params.Limit > 0 && len(msgs) > params.Limit {
			msgs = msgs[len(msgs)-params.Limit:]
			hasMore = true
		}
		return GetMessagesResult{Messages: msgs, HasMore: hasMore, Title: title}, nil
	}

	msgResp, err := b.call(ctx, rpc.Request{Op: "messages", Project: params.ProjectID, Thread: threadID})
	if err != nil {
		return GetMessagesResult{}, err
	}
	msgs := convertMessages(msgResp.Messages, model)
	msgs = b.insertBatchCard(msgs, snap, p, thread)
	if len(msgs) == 0 {
		msgs = []ChatMessage{}
	}
	hasMore := msgResp.More
	if params.Limit > 0 && len(msgs) > params.Limit {
		msgs = msgs[len(msgs)-params.Limit:]
		hasMore = true
	}
	return GetMessagesResult{Messages: msgs, HasMore: hasMore, Title: title}, nil
}

func convertMessages(in []harness.Message, model string) []ChatMessage {
	out := make([]ChatMessage, 0, len(in))
	for _, m := range in {
		cm := ChatMessage{ID: m.ID, CreatedAt: msToISO(m.At), Model: model}
		if cm.CreatedAt == "" {
			cm.CreatedAt = nowISO()
		}
		switch m.Role {
		case "user":
			cm.Role = "user"
			switch m.Kind {
			case "relay":
				cm.AuthorLabel = "SuperIU 助手"
			case "report":
				cm.AuthorLabel = "线程回报"
			case "brief":
				cm.AuthorLabel = "SuperIU 自动附上"
			default:
				cm.AuthorLabel = "你"
			}
			cm.Parts = []ContentPart{textPart(m.Text)}
		case "thinking":
			cm.Role = "assistant"
			cm.AuthorLabel = "Agent"
			cm.Parts = []ContentPart{thinkingPart(m.Text, 0)}
		case "tool":
			cm.Role = "assistant"
			cm.AuthorLabel = "Agent"
			status := "running"
			result := ""
			if m.Kind == "result" {
				status = "done"
				if m.Failed {
					status = "error"
				}
				result = m.Text
			}
			cm.Parts = []ContentPart{toolPart(ToolPart{
				ID: m.ID, Name: m.Title, Summary: m.Text, Result: result, Status: status,
			})}
		case "notice":
			cm.Role = "system"
			cm.Parts = []ContentPart{textPart(m.Text)}
		default:
			cm.Role = "assistant"
			cm.AuthorLabel = "Agent"
			cm.Parts = []ContentPart{textPart(m.Text)}
		}
		out = append(out, cm)
	}
	return out
}

func (b *RPCBridge) GetWorkerDetail(ctx context.Context, params WorkerDetailParams) (WorkerDetail, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return WorkerDetail{}, err
	}
	p, t, taskID, live, ok := findThread(resp, params.ThreadID)
	if !ok {
		return WorkerDetail{}, fmt.Errorf("unknown thread: %s", params.ThreadID)
	}
	featureTitle := ""
	if taskID != "" {
		for i := range p.Features {
			if p.Features[i].ID == taskID {
				featureTitle = p.Features[i].Title
				break
			}
		}
	}
	thread := b.threadFrom(p, t, taskID, featureTitle, live)
	msgResp, err := b.call(ctx, rpc.Request{Op: "messages", Project: p.ID, Thread: t.ID})
	msgs := []ChatMessage{}
	if err == nil {
		msgs = convertMessages(msgResp.Messages, t.Model)
	}
	git := gitStatusForProject(ctx, p.Root)
	detail := WorkerDetail{Thread: thread, Messages: msgs, Git: &git, Todos: thread.Steps}
	return detail, nil
}

func (b *RPCBridge) GetTaskDetail(ctx context.Context, params TaskDetailParams) (TaskDetailResult, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return TaskDetailResult{}, err
	}
	var (
		projectID string
		task      FeatureTask
		found     bool
	)
	if resp.State != nil {
		for pi := range resp.State.Projects {
			p := &resp.State.Projects[pi]
			for fi := range p.Features {
				f := &p.Features[fi]
				if f.ID != params.TaskID {
					continue
				}
				found = true
				projectID = p.ID
				task = FeatureTask{
					ID: f.ID, ProjectID: p.ID, Title: f.Title, Status: mapTaskStatus(f.Status),
					Description: f.Notes, ThreadIDs: []string{}, UpdatedAt: msToISO(f.UpdatedAt),
				}
				if task.UpdatedAt == "" {
					task.UpdatedAt = nowISO()
				}
				for ti := range f.Threads {
					t := &f.Threads[ti]
					task.ThreadIDs = append(task.ThreadIDs, t.ID)
					live := resp.Live[t.ID]
					wt := b.threadFrom(p, t, f.ID, f.Title, live)
					if wt.StepDone > task.StepDone {
						task.StepDone = wt.StepDone
					}
					if wt.StepTotal > task.StepTotal {
						task.StepTotal = wt.StepTotal
					}
				}
			}
		}
	}
	if !found {
		return TaskDetailResult{}, fmt.Errorf("unknown task: %s", params.TaskID)
	}
	threads := []WorkerThread{}
	for _, wt := range b.bootstrapFrom(resp).Threads {
		for _, id := range task.ThreadIDs {
			if wt.ID == id {
				threads = append(threads, wt)
				break
			}
		}
	}
	taskResp, err := b.call(ctx, rpc.Request{Op: "task", Project: projectID, Feature: params.TaskID})
	if err != nil {
		return TaskDetailResult{}, err
	}
	diff := []DiffFile{}
	if taskResp.Task != nil {
		for _, o := range taskResp.Task.Outputs {
			st := o.Status
			switch st {
			case "A", "M", "D", "R":
			default:
				st = "M"
			}
			diff = append(diff, DiffFile{
				Path: o.Path, Status: st, Additions: o.Added, Deletions: o.Removed, Diff: o.Preview,
			})
		}
	}
	return TaskDetailResult{Task: task, Threads: threads, Diff: diff}, nil
}

func (b *RPCBridge) GetContext(ctx context.Context, params ProjectParams) (ContextData, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return ContextData{}, err
	}
	p := findProject(resp, params.ProjectID)
	if p == nil {
		return ContextData{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	out := ContextData{
		ProjectID:    p.ID,
		Instructions: p.Instructions,
		Notes:        make([]MemoryNote, 0, len(p.Notes)),
		Files:        make([]ContextFile, 0, len(p.Files)),
	}
	for i, n := range p.Notes {
		source := "user"
		if n.Thread != "" {
			source = "thread:" + n.Thread
		}
		if n.Digest {
			source = "digest"
		}
		at := msToISO(n.At)
		out.Notes = append(out.Notes, MemoryNote{
			ID: n.ID, Text: n.Text, Source: source, Rev: i + 1,
			CreatedAt: at, UpdatedAt: at,
		})
	}
	for _, f := range p.Files {
		size, preview := readLocalPreview(p.Root, f.Path)
		out.Files = append(out.Files, ContextFile{
			Path: f.Path, Pinned: f.Pinned, AddedBy: "project", Size: size, Preview: preview,
		})
	}
	return out, nil
}

func readLocalPreview(root, rel string) (int, string) {
	if root == "" || rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return 0, ""
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return 0, ""
	}
	f, err := os.Open(full)
	if err != nil {
		return 0, ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2048))
	if err != nil {
		return int(st.Size()), ""
	}
	return int(st.Size()), string(data)
}

func (b *RPCBridge) GetProjectDiff(ctx context.Context, params ProjectParams) (GitStatus, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return GitStatus{}, err
	}
	p := findProject(resp, params.ProjectID)
	if p == nil {
		return GitStatus{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	// Prefer the remote projectDiff RPC: superiud runs git in the project or
	// thread worktree on its own machine, which is the only way to see diffs
	// for remote dev projects. Older daemons without the op fall back to local
	// git below.
	if diffResp, derr := b.raw(ctx, rpc.Request{Op: "projectDiff", Project: p.ID}); derr == nil && diffResp.Error == "" {
		return gitStatusFromRPC(diffResp.GitStatus), nil
	}
	return gitStatusForProject(ctx, p.Root), nil
}

func gitStatusFromRPC(in *rpc.GitStatus) GitStatus {
	out := GitStatus{Files: []DiffFile{}}
	if in == nil {
		return out
	}
	out.Branch = in.Branch
	out.Ahead = in.Ahead
	out.Behind = in.Behind
	for _, f := range in.Files {
		out.Files = append(out.Files, DiffFile{
			Path: f.Path, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions, Diff: f.Diff,
		})
	}
	return out
}

// gitStatusForProject is the local fallback for getProjectDiff because
// superiud has no git-status RPC. If the project root is on another machine
// (SSH dev) or is not a git repository, it returns an empty file list.
func gitStatusForProject(ctx context.Context, root string) GitStatus {
	out := GitStatus{Files: []DiffFile{}}
	if root == "" {
		return out
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if b, err := gitOutput(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		out.Branch = strings.TrimSpace(b)
	}
	if b, err := gitOutput(ctx, root, "rev-list", "--left-right", "--count", "@{upstream}...HEAD"); err == nil {
		fields := strings.Fields(b)
		if len(fields) == 2 {
			out.Behind, _ = strconv.Atoi(fields[0])
			out.Ahead, _ = strconv.Atoi(fields[1])
		}
	}
	numstat := map[string][2]int{}
	if b, err := gitOutput(ctx, root, "diff", "HEAD", "--numstat"); err == nil {
		for _, line := range strings.Split(b, "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) >= 3 {
				a, _ := strconv.Atoi(fields[0])
				d, _ := strconv.Atoi(fields[1])
				numstat[fields[2]] = [2]int{a, d}
			}
		}
	}
	statusOut, err := gitOutput(ctx, root, "status", "--porcelain=v1")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(statusOut, "\n") {
		if len(line) < 4 {
			continue
		}
		code := line[:2]
		p := strings.TrimSpace(line[3:])
		if i := strings.Index(p, " -> "); i >= 0 {
			p = p[i+4:]
		}
		status := "M"
		switch {
		case strings.Contains(code, "R"):
			status = "R"
		case strings.Contains(code, "D"):
			status = "D"
		case strings.Contains(code, "A") || code == "??":
			status = "A"
		}
		adds, dels := numstat[p][0], numstat[p][1]
		diff, _ := gitOutput(ctx, root, "diff", "HEAD", "--", p)
		if diff == "" && status == "A" {
			if data, rerr := os.ReadFile(filepath.Join(root, filepath.FromSlash(p))); rerr == nil {
				lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
				var sb strings.Builder
				fmt.Fprintf(&sb, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", p, len(lines))
				for _, l := range lines {
					sb.WriteString("+")
					sb.WriteString(l)
					sb.WriteString("\n")
				}
				diff = sb.String()
				if adds == 0 {
					adds = len(lines)
				}
			}
		}
		out.Files = append(out.Files, DiffFile{
			Path: p, Status: status, Additions: adds, Deletions: dels, Diff: diff,
		})
	}
	return out
}

func gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}

func (b *RPCBridge) SendMessage(ctx context.Context, params SendMessageParams) (SendMessageResult, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return SendMessageResult{}, err
	}
	p := findProject(resp, params.ProjectID)
	if p == nil {
		return SendMessageResult{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	threadID := params.ThreadID
	if threadID == "" {
		threadID = resolveMainThread(p)
	}
	if threadID == "" {
		return SendMessageResult{}, errors.New("project has no main chat thread")
	}
	if _, ok := p.Thread(threadID); !ok {
		return SendMessageResult{}, fmt.Errorf("unknown thread in project: %s", threadID)
	}
	if _, err := b.call(ctx, rpc.Request{
		Op: "send", Project: p.ID, Thread: threadID, Text: params.Text, Model: params.Model,
	}); err != nil {
		return SendMessageResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "snapshot"})
	b.hub.Publish(PushEvent{Type: "threads"})
	return SendMessageResult{Ok: true}, nil
}

func (b *RPCBridge) Interrupt(ctx context.Context, params InterruptParams) (OKResult, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return OKResult{}, err
	}
	p := findProject(resp, params.ProjectID)
	if p == nil {
		return OKResult{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	threadID := params.ThreadID
	if threadID == "" {
		threadID = resolveMainThread(p)
	}
	if threadID == "" {
		return OKResult{Ok: false}, nil
	}
	if _, err := b.call(ctx, rpc.Request{Op: "stop", Project: p.ID, Thread: threadID}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "threads"})
	return OKResult{Ok: true}, nil
}

func (b *RPCBridge) AnswerInbox(ctx context.Context, params AnswerInboxParams) (OKResult, error) {
	parts := strings.Split(params.InboxID, "|")
	var projectID, threadID, askID string
	if len(parts) == 3 {
		projectID, threadID, askID = parts[0], parts[1], parts[2]
	} else {
		resp, err := b.snapshot(ctx)
		if err != nil {
			return OKResult{}, err
		}
		boot := b.bootstrapFrom(resp)
		for _, it := range boot.Inbox {
			if it.ID == params.InboxID {
				p2 := strings.Split(it.ID, "|")
				if len(p2) == 3 {
					projectID, threadID, askID = p2[0], p2[1], p2[2]
				}
				break
			}
		}
	}
	if projectID == "" || threadID == "" || askID == "" {
		return OKResult{Ok: false}, nil
	}
	choice := "0"
	if params.OptionIndex != nil {
		choice = strconv.Itoa(*params.OptionIndex)
	}
	if _, err := b.call(ctx, rpc.Request{
		Op: "answer", Project: projectID, Thread: threadID, Item: askID,
		Choice: choice, Text: params.Text,
	}); err != nil {
		return OKResult{}, err
	}
	if resp, err := b.snapshot(ctx); err == nil {
		boot := b.bootstrapFrom(resp)
		b.hub.Publish(PushEvent{Type: "snapshot"})
		b.hub.Publish(PushEvent{Type: "threads"})
		b.hub.Publish(PushEvent{Type: "inbox", Items: boot.Inbox})
	} else {
		b.hub.Publish(PushEvent{Type: "snapshot"})
	}
	return OKResult{Ok: true}, nil
}

func (b *RPCBridge) CreateTask(ctx context.Context, params CreateTaskParams) (FeatureTask, error) {
	resp, err := b.call(ctx, rpc.Request{
		Op: "addFeature", Project: params.ProjectID, Title: params.Title, Notes: params.Description,
	})
	if err != nil {
		return FeatureTask{}, err
	}
	b.hub.Publish(PushEvent{Type: "tasks"})
	return FeatureTask{
		ID:          resp.ID,
		ProjectID:   params.ProjectID,
		Title:       params.Title,
		Status:      "todo",
		Description: params.Description,
		ThreadIDs:   []string{},
		UpdatedAt:   nowISO(),
	}, nil
}

func (b *RPCBridge) UpdateTaskStatus(ctx context.Context, params UpdateTaskStatusParams) (OKResult, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return OKResult{}, err
	}
	projectID := ""
	if resp.State != nil {
		for pi := range resp.State.Projects {
			p := &resp.State.Projects[pi]
			for fi := range p.Features {
				if p.Features[fi].ID == params.TaskID {
					projectID = p.ID
					break
				}
			}
			if projectID != "" {
				break
			}
		}
	}
	if projectID == "" {
		return OKResult{Ok: false}, nil
	}
	status := params.Status
	if status == "running" {
		// superiud stores the running feature status as "doing".
		status = "doing"
	}
	if _, err := b.call(ctx, rpc.Request{
		Op: "setStatus", Project: projectID, Feature: params.TaskID, Status: status,
	}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "tasks"})
	return OKResult{Ok: true}, nil
}

func (b *RPCBridge) Remember(ctx context.Context, params RememberParams) (RememberResult, error) {
	resp, err := b.call(ctx, rpc.Request{Op: "remember", Project: params.ProjectID, Text: params.Text})
	if err != nil {
		return RememberResult{}, err
	}
	note := MemoryNote{
		Text: params.Text, Source: "user", Rev: 1,
		CreatedAt: nowISO(), UpdatedAt: nowISO(),
	}
	if resp.State != nil {
		if p := findProject(resp, params.ProjectID); p != nil {
			for i := len(p.Notes) - 1; i >= 0; i-- {
				if p.Notes[i].Text == params.Text {
					note.ID = p.Notes[i].ID
					note.Rev = i + 1
					at := msToISO(p.Notes[i].At)
					note.CreatedAt, note.UpdatedAt = at, at
					break
				}
			}
		}
	}
	b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
	return RememberResult{Ok: true, Note: &note}, nil
}

// EditMemory prefers superiud's editMemory RPC, which edits one note atomically
// with exact byte offsets and preserves digest undo metadata. Older daemons
// without that op fall back to rewriting the matching bullet in the project's
// Memory and calling Op:"update" with the current project Rev.
func (b *RPCBridge) EditMemory(ctx context.Context, params EditMemoryParams) (EditMemoryResult, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return EditMemoryResult{}, err
	}
	p := findProject(resp, params.ProjectID)
	if p == nil {
		return EditMemoryResult{Ok: false, Error: "unknown project"}, nil
	}
	var oldText string
	for i := range p.Notes {
		if p.Notes[i].ID == params.ID {
			oldText = p.Notes[i].Text
			break
		}
	}
	if oldText == "" {
		return EditMemoryResult{Ok: false, Error: "unknown note"}, nil
	}

	extResp, extErr := b.raw(ctx, rpc.Request{
		Op: "editMemory", Project: p.ID, ID: params.ID,
		Old: oldText, New: params.Text, Rev: int64(params.Rev),
	})
	if extErr == nil && extResp.Error == "" {
		b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
		note := &MemoryNote{
			ID: params.ID, Text: params.Text, Source: "user", Rev: params.Rev + 1,
			UpdatedAt: nowISO(),
		}
		if extResp.State != nil {
			if np := findProject(extResp, params.ProjectID); np != nil {
				for i := range np.Notes {
					if np.Notes[i].ID == params.ID {
						note.Text = np.Notes[i].Text
						note.Rev = i + 1
						at := msToISO(np.Notes[i].At)
						note.CreatedAt, note.UpdatedAt = at, at
						break
					}
				}
			}
		}
		return EditMemoryResult{Ok: true, Note: note}, nil
	}

	newMemory := strings.Replace(p.Memory, "- "+oldText, "- "+params.Text, 1)
	if newMemory == p.Memory {
		newMemory = strings.Replace(p.Memory, oldText, params.Text, 1)
	}
	if newMemory == p.Memory {
		return EditMemoryResult{Ok: false, Error: "memory line not found"}, nil
	}
	updateResp, err := b.raw(ctx, rpc.Request{
		Op: "update", Project: p.ID, Rev: p.Rev, Name: p.Name,
		Instructions: p.Instructions, Memory: newMemory, Dispatch: p.Dispatch,
	})
	if err != nil {
		return EditMemoryResult{Ok: false, Error: err.Error()}, nil
	}
	if updateResp.Error != "" {
		return EditMemoryResult{Ok: false, Error: updateResp.Error}, nil
	}
	b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
	return EditMemoryResult{
		Ok: true,
		Note: &MemoryNote{
			ID: params.ID, Text: params.Text, Source: "user", Rev: params.Rev + 1,
			UpdatedAt: nowISO(),
		},
	}, nil
}

func (b *RPCBridge) SetPinnedFile(ctx context.Context, params SetPinnedFileParams) (OKResult, error) {
	if _, err := b.call(ctx, rpc.Request{
		Op: "pinFile", Project: params.ProjectID, Path: params.Path, Pinned: params.Pinned,
	}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
	return OKResult{Ok: true}, nil
}

func (b *RPCBridge) AddContextFile(ctx context.Context, params AddContextFileParams) (OKResult, error) {
	if _, err := b.call(ctx, rpc.Request{
		Op: "addFile", Project: params.ProjectID, Path: params.Path, Pinned: false,
	}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
	return OKResult{Ok: true}, nil
}

func (b *RPCBridge) RemoveContextFile(ctx context.Context, params RemoveContextFileParams) (OKResult, error) {
	if _, err := b.call(ctx, rpc.Request{
		Op: "removeFile", Project: params.ProjectID, Path: params.Path,
	}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
	return OKResult{Ok: true}, nil
}

// CreateProject maps to Op:"create" (name + root only). superiud does not
// accept leadAgent/leadModel on create; the returned Project echoes them, and
// the caller can follow with SetLead to start that lead session.
func (b *RPCBridge) CreateProject(ctx context.Context, params CreateProjectParams) (Project, error) {
	resp, err := b.call(ctx, rpc.Request{Op: "create", Name: params.Name, Root: params.Path})
	if err != nil {
		return Project{}, err
	}
	b.hub.Publish(PushEvent{Type: "snapshot"})
	machine := params.Machine
	if machine == "" {
		machine = b.machineLabel()
	}
	proj := Project{
		ID: resp.ID, Name: params.Name, Path: params.Path, Machine: machine,
		Remote: machine != "本机", LeadAgent: params.LeadAgent, LeadModel: params.LeadModel,
		LeadStatus: "idle",
	}
	if resp.State != nil {
		if p := findProject(resp, resp.ID); p != nil {
			proj.ID, proj.Name, proj.Path, proj.Archived = p.ID, p.Name, p.Root, p.Archived
		}
	}
	return proj, nil
}

func (b *RPCBridge) SetLead(ctx context.Context, params SetLeadParams) (OKResult, error) {
	if _, err := b.call(ctx, rpc.Request{
		Op: "switchLead", Project: params.ProjectID, Agent: params.Agent, Model: params.Model,
	}); err != nil {
		return OKResult{}, err
	}
	b.hub.Publish(PushEvent{Type: "snapshot"})
	return OKResult{Ok: true}, nil
}

// SetRightPanel has no superiud RPC; panel layout is a client preference and
// is kept in memory for this process.
func (b *RPCBridge) SetRightPanel(ctx context.Context, params SetRightPanelParams) (OKResult, error) {
	b.panelMu.Lock()
	if params.Width != nil {
		b.rightPanelWidth = *params.Width
	}
	if params.Open != nil {
		b.rightPanelOpen = *params.Open
	}
	b.panelMu.Unlock()
	return OKResult{Ok: true}, nil
}

var _ Bridge = (*RPCBridge)(nil)

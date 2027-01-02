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

// sshTransport runs `superiud rpc` over SSH for one request. Unlike
// internal/rpc.Client.Call (which takes no context and starts ssh with
// exec.Command), exec.CommandContext here kills the ssh child when the RPC
// context times out or the caller cancels.
type sshTransport struct{}

func (s *sshTransport) Call(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return rpc.Response{}, err
	}
	sshPath := "/usr/bin/ssh"
	if _, statErr := os.Stat(sshPath); statErr != nil {
		sshPath = "ssh"
	}
	cmd := exec.CommandContext(ctx, sshPath, "-T",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ConnectTimeout=6", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
		"dev", `exec "$HOME/.local/bin/superiud" rpc`)
	cmd.Stdin = bytes.NewReader(body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return rpc.Response{}, ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return rpc.Response{}, fmt.Errorf("ssh superiud rpc: %w: %s", err, shortenText(msg, 200))
		}
		return rpc.Response{}, fmt.Errorf("ssh superiud rpc: %w", err)
	}
	const max = 96 << 20
	if stdout.Len() > max {
		return rpc.Response{}, errors.New("oversized superiud response")
	}
	var out *rpc.Response
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out == nil {
		return rpc.Response{}, errors.New("invalid superiud response")
	}
	return *out, nil
}

func (s *sshTransport) Close() error { return nil }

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
	return &httpTransport{client: &http.Client{Transport: tr, Timeout: 15 * time.Second}, url: url}, nil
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
		return rpc.Response{}, httpStatusError{code: resp.StatusCode, msg: fmt.Sprintf("superiud rejected request: %s", resp.Status)}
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

	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	pollWake chan struct{}

	sigMu   sync.Mutex
	lastSig string

	msgMu      sync.Mutex
	lastMsgSig map[string]string

	panelMu         sync.Mutex
	rightPanelWidth int
	rightPanelOpen  bool

	// leadPrefs remembers the lead agent/model chosen in the create-project
	// form until the project's first message starts its main chat. superiud's
	// create RPC only stores name and root.
	leadMu    sync.Mutex
	leadPrefs map[string]CreateProjectParams

	mergeTrainMu     sync.Mutex
	mergeTrainQueue  map[string]bool
	mergeTrainPaused bool

	fpMu    sync.Mutex
	fpCache map[string]featureProgressCacheEntry

	// tpCache bounds repeated JSONL transcript parsing during 1s polling;
	// inboxTr tracks stable Inbox CreatedAt, first-seen sequence and ID-set sig;
	// lastSnap caches the latest snapshot for zero-RPC SSE inbox baselines.
	tpCache     *transcriptCache
	inboxTr     *inboxTracker
	lastSnapMu  sync.RWMutex
	lastSnap    rpc.Response
	hasLastSnap bool
}

func NewRPCBridge(addr string) (*RPCBridge, error) {
	addr = strings.TrimSpace(addr)
	var tr rpcTransport
	label := "superiud"
	serverName := "dev"
	if addr == "" {
		// Same SSH dev endpoint as cmd/projects; each request runs
		// `superiud rpc` through exec.CommandContext so timeouts kill it.
		tr = &sshTransport{}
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
		lastMsgSig:      map[string]string{},
		pollWake:        make(chan struct{}, 1),
		leadPrefs:       map[string]CreateProjectParams{},
		fpCache:         map[string]featureProgressCacheEntry{},
		rightPanelWidth: 380,
		rightPanelOpen:  true,
		tpCache:         newTranscriptCache(),
		inboxTr:         newInboxTracker(),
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

// raw sends one RPC with a 15 second ceiling. Both transports honor the
// context (net/http request context and exec.CommandContext), so a timeout
// cancels the request or kills the ssh child without leaking a goroutine.
func (b *RPCBridge) raw(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := b.transport.Call(ctx, q)
	if err != nil {
		if ctx.Err() != nil {
			return rpc.Response{}, fmt.Errorf("superiud RPC timeout: %w", ctx.Err())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return rpc.Response{}, fmt.Errorf("superiud RPC timeout: %w", err)
		}
		return rpc.Response{}, err
	}
	return resp, nil
}

func (b *RPCBridge) call(ctx context.Context, q rpc.Request) (rpc.Response, error) {
	resp, err := b.raw(ctx, q)
	if err != nil {
		return resp, err
	}
	if resp.Error != "" {
		return resp, rpcBusinessError{msg: resp.Error, resp: resp}
	}
	return resp, nil
}

// rpcBusinessError is an explicit rejection returned inside a superiud RPC
// response envelope. It is never an ambiguous transport failure.
type rpcBusinessError struct {
	msg  string
	resp rpc.Response
}

func (e rpcBusinessError) Error() string { return e.msg }

// httpStatusError records a non-200 HTTP status from superiud. 5xx statuses may
// hide an executed request (proxy/daemon crash mid-reply); 4xx are explicit.
type httpStatusError struct {
	code int
	msg  string
}

func (e httpStatusError) Error() string { return e.msg }

const (
	// pollIntervalWorking is used while any thread is working so streaming
	// transcript updates reach the WebUI about once a second.
	pollIntervalWorking = 1 * time.Second
	// pollIntervalIdle is the fallback cadence when everything is idle.
	pollIntervalIdle = 4 * time.Second
	// streamingRecencyWindow marks a trailing assistant message as streaming
	// only while it is fresh enough to still be receiving text.
	streamingRecencyWindow = 15 * time.Second
)

func (b *RPCBridge) pollLoop() {
	defer b.wg.Done()
	timer := time.NewTimer(pollIntervalIdle)
	defer timer.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-timer.C:
		case <-b.pollWake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		next := pollIntervalIdle
		ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
		resp, err := b.call(ctx, rpc.Request{Op: "snapshot"})
		cancel()
		if err == nil {
			b.rememberSnapshot(resp)
			if snapshotWorking(resp) {
				next = pollIntervalWorking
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
			// Publish structured Inbox items over SSE when the open item ID set
			// changes, so hidden pages get push payloads with 0 view requests.
			b.publishInboxIfChanged(resp, false)
			b.pollMessages(b.ctx, resp)
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(next)
	}
}

func (b *RPCBridge) wakePoll() {
	select {
	case b.pollWake <- struct{}{}:
	default:
	}
}

// snapshotWorking reports whether any live thread is currently generating.
func snapshotWorking(resp rpc.Response) bool {
	for _, live := range resp.Live {
		if mapLiveStatus(live.State) == "working" {
			return true
		}
	}
	return false
}

type messageConv struct {
	projectID     string
	eventThreadID string
	rpcThreadID   string
	model         string
	working       bool
	project       *projects.Project
	thread        *projects.Thread
}

// collectMessageConvs chooses conversations to poll for transcript changes.
// It always includes the active project's main chat and working threads. For
// small projects (<= 30 threads total) it also includes recently active
// non-idle threads; large projects only poll working threads to bound cost.
func collectMessageConvs(resp rpc.Response) []messageConv {
	if resp.State == nil {
		return nil
	}
	totalThreads := 0
	for i := range resp.State.Projects {
		p := &resp.State.Projects[i]
		totalThreads += len(p.ProjectThreads)
		for fi := range p.Features {
			totalThreads += len(p.Features[fi].Threads)
		}
	}
	pollAllActive := totalThreads <= 30
	seen := map[string]bool{}
	out := make([]messageConv, 0, 8)
	add := func(projectID, eventThreadID, rpcThreadID, model string, working bool, proj *projects.Project, th *projects.Thread) {
		if rpcThreadID == "" || len(out) >= 30 {
			return
		}
		key := msgEventKey(projectID, eventThreadID)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, messageConv{
			projectID: projectID, eventThreadID: eventThreadID,
			rpcThreadID: rpcThreadID, model: model, working: working,
			project: proj, thread: th,
		})
	}
	activeID := resp.State.Active
	for i := range resp.State.Projects {
		p := &resp.State.Projects[i]
		mainID := resolveMainThread(p)
		if p.ID == activeID && mainID != "" {
			model := ""
			var mainThread *projects.Thread
			if t, ok := p.Thread(mainID); ok {
				model = t.Model
				if ptr := findThreadPtrInProject(p, mainID); ptr != nil {
					mainThread = ptr
				}
			}
			add(p.ID, "", mainID, model, mapLiveStatus(resp.Live[mainID].State) == "working", p, mainThread)
		}
		consider := func(t *projects.Thread) {
			live := resp.Live[t.ID]
			status := mapLiveStatus(live.State)
			if status != "working" {
				if !pollAllActive {
					return
				}
				recent := live.Since > 0 && time.Since(time.UnixMilli(live.Since)) < 5*time.Minute
				if status == "idle" && !recent {
					return
				}
			}
			add(p.ID, normalizeEventThreadID(p, t.ID), t.ID, t.Model, status == "working", p, t)
		}
		for j := range p.ProjectThreads {
			consider(&p.ProjectThreads[j])
		}
		for fi := range p.Features {
			for ti := range p.Features[fi].Threads {
				consider(&p.Features[fi].Threads[ti])
			}
		}
	}
	return out
}

func (b *RPCBridge) pollMessages(parent context.Context, resp rpc.Response) {
	for _, conv := range collectMessageConvs(resp) {
		select {
		case <-b.ctx.Done():
			return
		default:
		}
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		all, session, active, working, _, err := b.unifiedConversationMessages(
			ctx, resp, conv.project, conv.thread, conv.projectID, conv.rpcThreadID, conv.model,
		)
		cancel()
		// Never publish an empty list on a transient transcript read failure.
		if err != nil {
			continue
		}
		msgs, _ := paginateMessages(all, "", 200)
		if b.messagesChanged(conv.projectID, conv.eventThreadID, msgs) {
			b.hub.Publish(PushEvent{
				Type: "messages", ProjectID: conv.projectID,
				ThreadID: conv.eventThreadID, Messages: msgs,
				Streaming: working, Session: session, Active: active,
			})
		}
	}
}

func msgEventKey(projectID, eventThreadID string) string {
	return projectID + "\x00" + eventThreadID
}

// normalizeEventThreadID uses "" for the project's main chat and the worker
// thread ID for worker chats, matching ChatView's normalization.
func normalizeEventThreadID(p *projects.Project, threadID string) string {
	if threadID == "" {
		return ""
	}
	if p != nil && threadID == resolveMainThread(p) {
		return ""
	}
	return threadID
}

func messageSignature(msgs []ChatMessage) string {
	if len(msgs) == 0 {
		return "0||0"
	}
	h := sha256.New()
	start := 0
	if len(msgs) > 120 {
		start = len(msgs) - 120
	}
	fmt.Fprintf(h, "%d:", len(msgs))
	for i := start; i < len(msgs); i++ {
		m := &msgs[i]
		fmt.Fprintf(h, "|%s:%s:%t:%s:", m.ID, m.Role, m.Streaming, m.CreatedAt)
		for _, part := range m.Parts {
			fmt.Fprintf(h, "%q:%q:%q:", part.Type, part.Text, part.Summary)
			if part.Tool != nil {
				fmt.Fprintf(h, "tool:%q:%q:%q:%q:%q:", part.Tool.Name, part.Tool.Status, part.Tool.FilePath, part.Tool.Summary, part.Tool.Result)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (b *RPCBridge) messagesChanged(projectID, eventThreadID string, msgs []ChatMessage) bool {
	sig := messageSignature(msgs)
	key := msgEventKey(projectID, eventThreadID)
	b.msgMu.Lock()
	defer b.msgMu.Unlock()
	if old, ok := b.lastMsgSig[key]; ok && old == sig {
		return false
	}
	b.lastMsgSig[key] = sig
	return true
}

func (b *RPCBridge) setMessageSig(projectID, eventThreadID string, msgs []ChatMessage) {
	key := msgEventKey(projectID, eventThreadID)
	b.msgMu.Lock()
	b.lastMsgSig[key] = messageSignature(msgs)
	b.msgMu.Unlock()
}

func (b *RPCBridge) fetchMessages(ctx context.Context, projectID, rpcThreadID, model string) ([]ChatMessage, error) {
	resp, err := b.call(ctx, rpc.Request{Op: "messages", Project: projectID, Thread: rpcThreadID})
	if err != nil {
		return []ChatMessage{}, err
	}
	msgs := convertMessages(resp.Messages, model)
	if msgs == nil {
		msgs = []ChatMessage{}
	}
	return msgs, nil
}

func hasStreamingMessage(msgs []ChatMessage) bool {
	for i := range msgs {
		if msgs[i].Streaming {
			return true
		}
	}
	return false
}

// applyStreamingFlags marks a fresh trailing assistant message as streaming
// while its conversation is working, and clears streaming flags once the
// conversation stops working. This is used both for getMessages snapshots and
// for incremental poll pushes so the frontend always converges on a final
// non-streaming message after stop/complete.
func applyStreamingFlags(msgs []ChatMessage, working bool, now time.Time) {
	if len(msgs) == 0 {
		return
	}
	if !working {
		for i := range msgs {
			msgs[i].Streaming = false
		}
		return
	}
	last := len(msgs) - 1
	if msgs[last].Role != "assistant" {
		return
	}
	recent := true
	if t, err := time.Parse(time.RFC3339, msgs[last].CreatedAt); err == nil {
		recent = now.Sub(t) < streamingRecencyWindow
	}
	if recent {
		msgs[last].Streaming = true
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
	if strings.Contains(b.serverName, "127.0.0.1") || strings.Contains(b.serverName, "localhost") || strings.HasPrefix(b.serverName, "/") || strings.HasPrefix(b.serverName, "unix://") {
		return "本机"
	}
	return b.serverName
}

func (b *RPCBridge) leadPref(projectID string) (CreateProjectParams, bool) {
	if b == nil || projectID == "" {
		return CreateProjectParams{}, false
	}
	b.leadMu.Lock()
	defer b.leadMu.Unlock()
	pref, ok := b.leadPrefs[projectID]
	return pref, ok
}

func isNoRecordError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no unambiguous current session record")
}

func mapOutputStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "a", "added", "new":
		return "A"
	case "d", "deleted":
		return "D"
	case "r", "renamed":
		return "R"
	case "m", "modified", "changed":
		return "M"
	default:
		return "M"
	}
}

func contextNotesFrom(p *projects.Project) []MemoryNote {
	if p == nil {
		return []MemoryNote{}
	}
	rev := int(p.Rev)
	out := make([]MemoryNote, 0, len(p.Notes))
	covered := map[string]bool{}
	for _, n := range p.Notes {
		source := "user"
		if n.Thread != "" {
			if n.Thread == p.PrimaryID {
				source = "lead"
			} else {
				source = "thread:" + n.Thread
			}
		}
		if n.Digest {
			source = "digest"
		}
		at := msToISO(n.At)
		out = append(out, MemoryNote{
			ID: n.ID, Text: n.Text, Source: source, Rev: rev,
			CreatedAt: at, UpdatedAt: at,
		})
		if !n.Digest {
			covered[n.Text] = true
		}
	}
	// Memory lines written through project settings (or migrated from older
	// states) have no Note row. Show unique bullet lines so the Context panel
	// reflects the real project memory, and let EditMemory edit them by text.
	lines := strings.Split(p.Memory, "\n")
	counts := map[string]int{}
	for _, line := range lines {
		text, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "- ")
		if ok && strings.TrimSpace(text) != "" {
			counts[strings.TrimSpace(text)]++
		}
	}
	index := 0
	for _, line := range lines {
		text, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "- ")
		text = strings.TrimSpace(text)
		if !ok || text == "" {
			continue
		}
		index++
		if covered[text] || counts[text] != 1 {
			continue
		}
		out = append(out, MemoryNote{
			ID: fmt.Sprintf("memory:%d", index), Text: text, Source: "user", Rev: rev,
		})
	}
	return out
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
	case "unknown":
		return "unknown"
	default:
		return "unknown"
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
	case "unknown":
		return "unknown"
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
	resp, err := b.call(ctx, rpc.Request{Op: "snapshot"})
	if err == nil {
		b.rememberSnapshot(resp)
	}
	return resp, err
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
		mainID := resolveMainThread(p)
		if lt, ok := p.Thread(mainID); ok {
			live := resp.Live[lt.ID]
			proj.LeadAgent = mapAgent(lt.Agent)
			proj.LeadModel = lt.Model
			proj.LeadStatus = mapLeadStatus(live.State)
			proj.LeadNeedsApproval = liveNeedsApproval(live)
			proj.Queue = queueItemsFromLive(live.Queue)
			proj.QueuePaused = live.QueuePaused
			proj.QueueProjectHeld = live.QueueProjectHeld
			proj.QueueRecoverError = live.QueueRecoverError
			proj.NativeSteer = harness.NativeSteer(lt.Agent)
		} else {
			proj.LeadStatus = "idle"
			if pref, ok := b.leadPref(p.ID); ok {
				proj.LeadAgent = mapAgent(pref.LeadAgent)
				proj.LeadModel = pref.LeadModel
				proj.NativeSteer = harness.NativeSteer(strings.ToLower(pref.LeadAgent))
			}
		}
		out.Projects = append(out.Projects, proj)

		for j := range p.ProjectThreads {
			t := &p.ProjectThreads[j]
			if t.ID == mainID {
				continue
			}
			live := resp.Live[t.ID]
			wt := b.threadFrom(p, t, "", "", live)
			out.Threads = append(out.Threads, wt)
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
				if t.ID == mainID {
					continue
				}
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
			}
			out.Tasks = append(out.Tasks, task)
		}
	}
	out.Inbox = b.inboxItemsFromSnapshot(resp)
	return out
}

func liveNeedsApproval(live rpc.Live) bool {
	if live.State != "needs_you" {
		return false
	}
	if live.NeedsApproval {
		return true
	}
	return live.Ask != nil && live.Ask.Approval
}

// inboxFromLive maps a structured Ask to an inbox item. eventThreadID is the
// canonical WebUI thread identity: "" for the project main chat, the worker ID
// otherwise. The item ID still carries the real RPC thread ID for answers.
func inboxFromLive(projectID string, t *projects.Thread, title string, live rpc.Live, eventThreadID string) (InboxItem, bool) {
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
		ThreadID:    eventThreadID,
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
		ID:                t.ID,
		ProjectID:         p.ID,
		TaskID:            taskID,
		Batch:             t.Batch,
		Title:             title,
		Agent:             mapAgent(t.Agent),
		Model:             t.Model,
		Status:            status,
		Gtd:               gtd,
		Summary:           summary,
		Steps:             steps,
		StepDone:          done,
		StepTotal:         len(steps),
		LastNote:          lastNote,
		Worktree:          t.Dir,
		Branch:            t.Branch,
		UpdatedAt:         updatedAt,
		Unread:            live.State == "done" && t.Seen == 0,
		NeedsApproval:     liveNeedsApproval(live),
		Queue:             queueItemsFromLive(live.Queue),
		QueuePaused:       live.QueuePaused,
		QueueProjectHeld:  live.QueueProjectHeld,
		QueueRecoverError: live.QueueRecoverError,
		NativeSteer:       harness.NativeSteer(t.Agent),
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
		// The snapshot does not list the project (e.g. a minimal RPC daemon
		// that only serves messages). Fall back to the plain messages RPC:
		// tool call/result pairing still applies, project-scoped extras are
		// skipped.
		if threadID == "" {
			return GetMessagesResult{}, fmt.Errorf("unknown project: %s", params.ProjectID)
		}
		msgResp, merr := b.call(ctx, rpc.Request{Op: "messages", Project: params.ProjectID, Thread: threadID})
		if merr != nil {
			if isNoRecordError(merr) {
				return GetMessagesResult{Messages: []ChatMessage{}, HasMore: false, Title: title}, nil
			}
			return GetMessagesResult{}, merr
		}
		msgs := convertMessages(msgResp.Messages, model)
		msgs, trimmed := paginateMessages(msgs, params.Before, params.Limit)
		return GetMessagesResult{Messages: msgs, HasMore: msgResp.More || trimmed, Title: title}, nil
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

	all, session, active, _, rpcMore, err := b.unifiedConversationMessages(ctx, snap, p, thread, p.ID, threadID, model)
	if err != nil {
		// A thread whose CLI session record is not readable yet has no
		// messages; superiud reports that as an RPC error. It is an empty
		// conversation for the WebUI, not a failed request.
		if isNoRecordError(err) {
			return GetMessagesResult{Messages: []ChatMessage{}, HasMore: false, Title: title}, nil
		}
		return GetMessagesResult{}, err
	}
	msgs, trimmed := paginateMessages(all, params.Before, params.Limit)
	streaming := false
	for i := range msgs {
		if msgs[i].Streaming {
			streaming = true
			break
		}
	}
	return GetMessagesResult{
		Messages: msgs, HasMore: rpcMore || trimmed, Title: title,
		Session: session, Streaming: streaming, Active: active,
	}, nil
}

func paginateMessages(msgs []ChatMessage, before string, limit int) ([]ChatMessage, bool) {
	trimmed := false
	if before != "" {
		if idx := indexMessageID(msgs, before); idx >= 0 {
			msgs = msgs[:idx]
		} else if n, err := strconv.Atoi(before); err == nil && n >= 0 && n <= len(msgs) {
			msgs = msgs[:n]
		}
	}
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
		trimmed = true
	}
	if msgs == nil {
		msgs = []ChatMessage{}
	}
	return msgs, trimmed
}

func convertMessages(in []harness.Message, model string) []ChatMessage {
	out := make([]ChatMessage, 0, len(in))
	// harness emits a tool call as Role:"tool", Kind:toolKind(name),
	// Title:stepText, Text:raw input; its outcome is a separate message with
	// Role:"tool", Kind:"result", Text:result, Failed:bool (see
	// internal/harness/conversation.go). Pair results with the oldest pending
	// tool call in order.
	type toolRef struct{ msg, part int }
	var pending []toolRef
	for _, m := range in {
		createdAt := msToISO(m.At)
		if createdAt == "" {
			createdAt = nowISO()
		}
		if m.Role == "tool" && m.Kind == "result" {
			status := "done"
			if m.Failed {
				status = "error"
			}
			// Match results to calls in order. A single assistant message can
			// contain several tool_use blocks, followed by several results.
			paired := false
			for i, ref := range pending {
				if ref.msg < 0 || ref.msg >= len(out) || ref.part < 0 || ref.part >= len(out[ref.msg].Parts) {
					continue
				}
				part := &out[ref.msg].Parts[ref.part]
				if part.Tool != nil && part.Tool.Status == "running" {
					part.Tool.Result = m.Text
					part.Tool.Status = status
					pending = append(pending[:i], pending[i+1:]...)
					paired = true
					break
				}
			}
			if paired {
				continue
			}
			// Orphan result (truncated history): keep a well-formed card with
			// a non-empty name instead of an empty tool part.
			out = append(out, ChatMessage{
				ID: m.ID, Role: "assistant", AuthorLabel: "Agent", Model: model, CreatedAt: createdAt,
				Parts: []ContentPart{toolPart(ToolPart{
					ID: m.ID, Name: "Result", Summary: "工具返回结果", Result: m.Text, Status: status,
				})},
			})
			continue
		}
		cm := ChatMessage{ID: m.ID, CreatedAt: createdAt, Model: model}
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
			name := strings.TrimSpace(m.Title)
			if name == "" {
				name = strings.TrimSpace(m.Kind)
			}
			if name == "" {
				name = "Tool"
			}
			cm.Parts = []ContentPart{toolPart(ToolPart{
				ID: m.ID, Name: name, Summary: m.Text, Status: "running",
			})}
			out = append(out, cm)
			pending = append(pending, toolRef{msg: len(out) - 1, part: 0})
			continue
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
	git := GitStatus{Files: []DiffFile{}}
	if diffResp, derr := b.raw(ctx, rpc.Request{Op: "projectDiff", Project: p.ID, Thread: t.ID}); derr == nil && diffResp.Error == "" {
		git = gitStatusFromRPC(diffResp.GitStatus)
	} else {
		dir := t.Dir
		if dir == "" {
			dir = p.Root
		}
		git = gitStatusForProject(ctx, dir)
	}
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
				mainID := resolveMainThread(p)
				for ti := range f.Threads {
					t := &f.Threads[ti]
					if t.ID == mainID {
						continue
					}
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
			diff = append(diff, DiffFile{
				Path: o.Path, Status: mapOutputStatus(o.Status),
				Additions: o.Added, Deletions: o.Removed, Diff: o.Preview,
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
		Notes:        contextNotesFrom(p),
		Files:        make([]ContextFile, 0, len(p.Files)),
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

// sendWithRevive sends text to a thread and transparently reopens a session
// that has ended so the user's message still reaches the agent.
func (b *RPCBridge) sendWithRevive(ctx context.Context, projectID, threadID, text, model string) error {
	_, err := b.call(ctx, rpc.Request{
		Op: "send", Project: projectID, Thread: threadID, Text: text, Model: model,
	})
	if err == nil {
		return nil
	}
	if !strings.Contains(strings.ToLower(err.Error()), "thread ended") {
		return err
	}
	if _, rerr := b.call(ctx, rpc.Request{
		Op: "revive", Project: projectID, Thread: threadID, Model: model,
	}); rerr != nil {
		return rerr
	}
	_, err = b.call(ctx, rpc.Request{
		Op: "send", Project: projectID, Thread: threadID, Text: text, Model: model,
	})
	return err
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
	startedMain := false
	model := params.Model
	if threadID == "" {
		threadID = resolveMainThread(p)
		if threadID == "" {
			// A project without a main chat starts one on its first message,
			// matching superiud's "start" RPC (the CLI starts before the text is
			// delivered). Agent/model come from the create form when known.
			pref, _ := b.leadPref(p.ID)
			// An explicit request agent/model wins over the remembered lead
			// preference; when neither is set keep the historical claude default
			// (the WebUI frontend sends its own default agent explicitly).
			agent := strings.TrimSpace(params.Agent)
			if agent == "" {
				agent = pref.LeadAgent
				if model == "" {
					model = pref.LeadModel
				}
			}
			if agent == "" {
				agent = "claude"
			}
			startResp, serr := b.call(ctx, rpc.Request{
				Op: "start", Project: p.ID, Agent: agent, Model: model, Text: params.Text,
			})
			if serr != nil {
				return SendMessageResult{}, serr
			}
			threadID = startResp.ID
			if threadID == "" {
				return SendMessageResult{}, errors.New("superiud did not return a main chat thread id")
			}
			startedMain = true
			if startResp.State != nil {
				if np := findProject(startResp, p.ID); np != nil {
					if nt, ok := np.Thread(threadID); ok && nt.Model != "" {
						model = nt.Model
					}
				}
			}
		}
	}
	if !startedMain {
		if _, ok := p.Thread(threadID); !ok {
			return SendMessageResult{}, fmt.Errorf("unknown thread in project: %s", threadID)
		}
		if err := b.sendWithRevive(ctx, p.ID, threadID, params.Text, params.Model); err != nil {
			return SendMessageResult{}, err
		}
		if t, ok := p.Thread(threadID); ok && t.Model != "" {
			model = t.Model
		}
	}
	eventThreadID := ""
	if !startedMain {
		eventThreadID = normalizeEventThreadID(p, threadID)
	}
	// Pull the latest transcript after send so the frontend can merge it with
	// its optimistic user message; if the transcript is not readable yet send
	// an empty list (the frontend merges by id) and let the poller catch up.
	mctx, mcancel := context.WithTimeout(ctx, 5*time.Second)
	freshSnap, fsErr := b.snapshot(mctx)
	if fsErr != nil {
		freshSnap = resp
	}
	fp := findProject(freshSnap, p.ID)
	if fp == nil {
		fp = p
	}
	var ft *projects.Thread
	if found, ok := fp.Thread(threadID); ok {
		ft = &found
	}
	all, session, active, working, _, merr := b.unifiedConversationMessages(mctx, freshSnap, fp, ft, p.ID, threadID, model)
	mcancel()
	msgs := all
	if merr != nil {
		msgs = []ChatMessage{}
	}
	msgs, _ = paginateMessages(msgs, "", 200)
	b.setMessageSig(p.ID, eventThreadID, msgs)
	b.hub.Publish(PushEvent{Type: "snapshot"})
	b.hub.Publish(PushEvent{Type: "threads"})
	b.hub.Publish(PushEvent{
		Type: "messages", ProjectID: p.ID, ThreadID: eventThreadID, Messages: msgs,
		Streaming: merr == nil && working, Session: session, Active: active,
	})
	b.wakePoll()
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
	eventThreadID := normalizeEventThreadID(p, threadID)
	model := ""
	if t, ok := p.Thread(threadID); ok {
		model = t.Model
	}
	mctx, mcancel := context.WithTimeout(ctx, 5*time.Second)
	freshSnap, fsErr := b.snapshot(mctx)
	if fsErr != nil {
		freshSnap = resp
	}
	fp := findProject(freshSnap, p.ID)
	if fp == nil {
		fp = p
	}
	var ft *projects.Thread
	if found, ok := fp.Thread(threadID); ok {
		ft = &found
	}
	all, session, _, _, _, merr := b.unifiedConversationMessages(mctx, freshSnap, fp, ft, p.ID, threadID, model)
	mcancel()
	if merr == nil {
		msgs := all
		for i := range msgs {
			msgs[i].Streaming = false
		}
		f := false
		b.setMessageSig(p.ID, eventThreadID, msgs)
		b.hub.Publish(PushEvent{
			Type: "messages", ProjectID: p.ID, ThreadID: eventThreadID, Messages: msgs,
			Streaming: false, Session: session, Active: &f,
		})
	}
	b.hub.Publish(PushEvent{Type: "threads"})
	b.wakePoll()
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
		// The ask may already be gone (or never was a terminal choice): a
		// free-text reply is still forwarded to the corresponding thread.
		if strings.TrimSpace(params.Text) == "" {
			return OKResult{}, err
		}
		if serr := b.sendWithRevive(ctx, projectID, threadID, params.Text, ""); serr != nil {
			return OKResult{}, err
		}
	}
	if resp, err := b.snapshot(ctx); err == nil {
		b.hub.Publish(PushEvent{Type: "snapshot"})
		b.hub.Publish(PushEvent{Type: "threads"})
		b.publishInboxIfChanged(resp, true)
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
			note.Rev = int(p.Rev)
			for i := len(p.Notes) - 1; i >= 0; i-- {
				if p.Notes[i].Text == params.Text {
					note.ID = p.Notes[i].ID
					note.Rev = int(p.Rev)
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
	realNote := false
	for i := range p.Notes {
		if p.Notes[i].ID == params.ID {
			oldText = p.Notes[i].Text
			realNote = true
			break
		}
	}
	if oldText == "" {
		// Notes synthesized from plain "- " lines in Project.Memory have
		// stable ids but no superiud Note row; edit them by exact old text.
		for _, n := range contextNotesFrom(p) {
			if n.ID == params.ID {
				oldText = n.Text
				break
			}
		}
	}
	if oldText == "" {
		return EditMemoryResult{Ok: false, Error: "unknown note"}, nil
	}

	req := rpc.Request{
		Op: "editMemory", Project: p.ID,
		Old: oldText, New: params.Text, Rev: int64(params.Rev),
	}
	if realNote {
		req.ID = params.ID
	}
	extResp, extErr := b.raw(ctx, req)
	if extErr == nil && extResp.Error == "" {
		b.hub.Publish(PushEvent{Type: "context", ProjectID: params.ProjectID})
		note := &MemoryNote{
			ID: params.ID, Text: params.Text, Source: "user", Rev: int(p.Rev) + 1,
			UpdatedAt: nowISO(),
		}
		if extResp.State != nil {
			if np := findProject(extResp, params.ProjectID); np != nil {
				note.Rev = int(np.Rev)
				for i := range np.Notes {
					if realNote && np.Notes[i].ID == params.ID || np.Notes[i].Text == params.Text {
						note.ID = np.Notes[i].ID
						note.Text = np.Notes[i].Text
						note.Rev = int(np.Rev)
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
	note := &MemoryNote{
		ID: params.ID, Text: params.Text, Source: "user", Rev: int(p.Rev) + 1,
		UpdatedAt: nowISO(),
	}
	if updateResp.State != nil {
		if np := findProject(updateResp, params.ProjectID); np != nil {
			note.Rev = int(np.Rev)
		}
	}
	return EditMemoryResult{Ok: true, Note: note}, nil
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
		Remote: machine != "本机", LeadAgent: mapAgent(params.LeadAgent), LeadModel: params.LeadModel,
		LeadStatus: "idle",
	}
	if resp.State != nil {
		if p := findProject(resp, resp.ID); p != nil {
			proj.ID, proj.Name, proj.Path, proj.Archived = p.ID, p.Name, p.Root, p.Archived
		}
	}
	if proj.ID != "" && (params.LeadAgent != "" || params.LeadModel != "") {
		b.leadMu.Lock()
		if b.leadPrefs == nil {
			b.leadPrefs = map[string]CreateProjectParams{}
		}
		b.leadPrefs[proj.ID] = params
		b.leadMu.Unlock()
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

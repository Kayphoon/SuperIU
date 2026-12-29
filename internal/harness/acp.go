package harness

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ACPManager manages agy-acp subprocesses over JSON-RPC 2.0 stdio,
// persisting normalized conversation events to <stateDir>/acp/<id>.jsonl.
type ACPManager struct {
	stateDir   string
	mcpCommand string
	binary     string
	binaryArgs []string

	mu       sync.Mutex
	sessions map[string]*acpSession
}

// NewACPManager creates an ACPManager. If acpBinary is empty, it defaults to "agy", "acp".
func NewACPManager(stateDir, mcpCommand string, acpBinary ...string) *ACPManager {
	bin, args := "agy", []string{"acp"}
	if len(acpBinary) > 0 && acpBinary[0] != "" {
		bin = acpBinary[0]
		args = slices.Clone(acpBinary[1:])
	}
	return &ACPManager{
		stateDir:   stateDir,
		mcpCommand: mcpCommand,
		binary:     bin,
		binaryArgs: args,
		sessions:   make(map[string]*acpSession),
	}
}

type acpSession struct {
	id        string
	handle    string
	token     string
	sessionID string
	root      string
	logPath   string

	cmd   *exec.Cmd
	stdin io.WriteCloser

	writeMu sync.Mutex
	logMu   sync.Mutex

	rpcMu   sync.Mutex
	nextID  int64
	pending map[string]chan acpRPCResult

	mu         sync.Mutex
	ended      bool
	turn       Turn
	logSize    int64
	pendingAsk *acpPendingAsk

	done chan struct{}
}

type acpRPCResult struct {
	result json.RawMessage
	err    *acpRPCError
}

type acpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *acpRPCError) Error() string {
	return fmt.Sprintf("acp rpc error %d: %s", e.Code, e.Message)
}

type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type acpPermissionChoice struct {
	optionID  string
	cancelled bool
}

type acpPendingAsk struct {
	ask     *Ask
	options []acpPermissionOption
	reply   chan acpPermissionChoice
}

// Start launches an agy-acp subprocess, performs the initialize and session/new
// (or session/resume / session/load) handshake, and returns the handle and ACP token.
func (m *ACPManager) Start(spec Spec) (string, string, error) {
	if err := spec.Check(); err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(spec.Root) {
		return "", "", errors.New("invalid project path")
	}
	root, err := filepath.EvalSymlinks(spec.Root)
	if err != nil {
		return "", "", err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", "", errors.New("invalid project directory")
	}
	acpDir := filepath.Join(m.stateDir, "acp")
	if err := os.MkdirAll(acpDir, 0700); err != nil {
		return "", "", err
	}

	id := newUUID()
	handle := "acp:" + id
	token := rand.Text()
	logPath := filepath.Join(acpDir, id+".jsonl")

	cmd := exec.Command(m.binary, m.binaryArgs...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "SUPERIU_ACP_TOKEN="+token)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	if err := cmd.Start(); err != nil {
		return "", "", err
	}

	sess := &acpSession{
		id:      id,
		handle:  handle,
		token:   token,
		root:    root,
		logPath: logPath,
		cmd:     cmd,
		stdin:   stdin,
		pending: make(map[string]chan acpRPCResult),
		done:    make(chan struct{}),
	}
	go sess.readLoop(stdout)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := sess.handshake(ctx, spec, m.mcpCommand); err != nil {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-sess.done
		return "", "", err
	}

	if sess.sessionID != "" && !strings.ContainsAny(sess.sessionID, `/\.`) {
		sess.mu.Lock()
		sess.id = sess.sessionID
		sess.logPath = filepath.Join(m.stateDir, "acp", sess.id+".jsonl")
		sess.mu.Unlock()
		handle = "acp:" + sess.id
	}

	m.mu.Lock()
	m.sessions[handle] = sess
	m.mu.Unlock()

	return handle, token, nil
}

func (s *acpSession) handshake(ctx context.Context, spec Spec, mcpCommand string) error {
	initParams := map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
	}
	if err := s.call(ctx, "initialize", initParams, nil); err != nil {
		return fmt.Errorf("acp initialize: %w", err)
	}

	mcpServers := []any{}
	if mcpCommand != "" {
		mcpServers = append(mcpServers, map[string]any{
			"name":    "superiu",
			"command": mcpCommand,
			"args":    []string{"mcp"},
			"env": []map[string]string{
				{"name": "SUPERIU_ACP_TOKEN", "value": s.token},
			},
		})
	}

	var sessionRes struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
	}
	if spec.Resume != "" {
		params := map[string]any{
			"sessionId":  spec.Resume,
			"cwd":        s.root,
			"mcpServers": mcpServers,
		}
		if err := s.call(ctx, "session/resume", params, &sessionRes); err != nil {
			if err2 := s.call(ctx, "session/load", params, &sessionRes); err2 != nil {
				return fmt.Errorf("acp session/resume: %w (load: %v)", err, err2)
			}
		}
		if sessionRes.SessionID == "" {
			sessionRes.SessionID = spec.Resume
		}
	} else {
		params := map[string]any{
			"cwd":        s.root,
			"mcpServers": mcpServers,
		}
		if err := s.call(ctx, "session/new", params, &sessionRes); err != nil {
			return fmt.Errorf("acp session/new: %w", err)
		}
		if sessionRes.SessionID == "" {
			return errors.New("acp session/new returned empty sessionId")
		}
	}
	s.sessionID = sessionRes.SessionID

	if spec.Model != "" {
		if err := validateACPConfigOption(sessionRes.ConfigOptions, "model", spec.Model); err != nil {
			return err
		}
		if err := s.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": s.sessionID,
			"configId":  "model",
			"value":     spec.Model,
		}, nil); err != nil {
			return fmt.Errorf("acp set model %q: %w", spec.Model, err)
		}
	}
	if spec.Effort != "" {
		if err := validateACPConfigOption(sessionRes.ConfigOptions, "thought_level", spec.Effort); err != nil {
			return err
		}
		if err := s.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": s.sessionID,
			"configId":  "thought_level",
			"value":     spec.Effort,
		}, nil); err != nil {
			return fmt.Errorf("acp set thought_level %q: %w", spec.Effort, err)
		}
	}
	return nil
}

type acpConfigOption struct {
	ID      string `json:"id"`
	Options []struct {
		Value string `json:"value"`
	} `json:"options"`
}

func validateACPConfigOption(opts []acpConfigOption, id, value string) error {
	for _, o := range opts {
		if o.ID != id || len(o.Options) == 0 {
			continue
		}
		var allowed []string
		for _, item := range o.Options {
			if item.Value == value {
				return nil
			}
			allowed = append(allowed, item.Value)
		}
		return fmt.Errorf("acp %s %q is not supported (available: %s)", id, value, strings.Join(allowed, ", "))
	}
	return nil
}

// Send appends the user message to the session log and dispatches session/prompt.
func (m *ACPManager) Send(handle, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("empty prompt")
	}
	sess := m.get(handle)
	if sess == nil {
		return errors.New("acp session not found")
	}
	sess.mu.Lock()
	if sess.ended {
		sess.mu.Unlock()
		return errors.New("acp session ended")
	}
	sess.turn = Turn{State: "working", At: time.Now().UnixMilli()}
	sess.mu.Unlock()

	sess.appendLog(map[string]any{
		"type": "user_message",
		"text": text,
	})

	waitFn, err := sess.startCall("session/prompt", map[string]any{
		"sessionId": sess.sessionID,
		"prompt": []map[string]string{
			{"type": "text", "text": text},
		},
	})
	if err != nil {
		now := time.Now().UnixMilli()
		sess.mu.Lock()
		sess.turn.State = "error"
		sess.turn.At = now
		sess.mu.Unlock()
		return err
	}

	go func() {
		var res struct {
			StopReason string `json:"stopReason"`
		}
		err := waitFn(context.Background(), &res)

		now := time.Now().UnixMilli()
		sess.mu.Lock()
		sess.turn.Pending = false
		sess.turn.Asks = false
		sess.turn.At = now
		switch {
		case err != nil:
			sess.turn.State = "error"
			sess.mu.Unlock()
			sess.appendLog(map[string]any{
				"type":    "error",
				"message": err.Error(),
			})
		case res.StopReason == "cancelled":
			sess.turn.State = "interrupted"
			sess.mu.Unlock()
			sess.appendLog(map[string]any{
				"type": "interrupted",
			})
		default:
			sess.turn.State = "done"
			sess.mu.Unlock()
		}
	}()

	return nil
}

// Interrupt sends session/cancel for the active ACP session.
func (m *ACPManager) Interrupt(handle string) error {
	sess := m.get(handle)
	if sess == nil {
		return errors.New("acp session not found")
	}
	sess.mu.Lock()
	ended := sess.ended
	sid := sess.sessionID
	sess.mu.Unlock()
	if ended {
		return errors.New("acp session ended")
	}
	return sess.notify("session/cancel", map[string]any{"sessionId": sid})
}

// End terminates the ACP subprocess and marks the session ended.
func (m *ACPManager) End(handle string) error {
	sess := m.get(handle)
	if sess == nil {
		return nil
	}
	_ = sess.stdin.Close()
	if sess.cmd.Process != nil {
		_ = sess.cmd.Process.Kill()
	}
	select {
	case <-sess.done:
	case <-time.After(3 * time.Second):
	}
	return nil
}

// Observe returns the current observation for each requested handle.
// Unknown or exited handles report Ended: true.
func (m *ACPManager) Observe(handles []string) map[string]Observation {
	out := make(map[string]Observation, len(handles))
	for _, h := range handles {
		sess := m.get(h)
		if sess == nil {
			out[h] = Observation{Ended: true}
			continue
		}
		sess.mu.Lock()
		if sess.ended {
			out[h] = Observation{
				Ended:   true,
				Session: sess.sessionID,
				Size:    sess.logSize,
			}
		} else {
			t := sess.turn
			var askCopy *Ask
			if sess.pendingAsk != nil {
				t.Asks = true
				cp := *sess.pendingAsk.ask
				cp.Options = slices.Clone(sess.pendingAsk.ask.Options)
				askCopy = &cp
			}
			out[h] = Observation{
				Session: sess.sessionID,
				Turn:    t,
				Size:    sess.logSize,
				Ask:     askCopy,
			}
		}
		sess.mu.Unlock()
	}
	return out
}

// Answer resolves a pending permission request for the given handle.
func (m *ACPManager) Answer(handle, item, choice, text string) error {
	sess := m.get(handle)
	if sess == nil {
		return errors.New("acp session not found")
	}
	sess.mu.Lock()
	if sess.ended {
		sess.mu.Unlock()
		return errors.New("acp session ended")
	}
	pa := sess.pendingAsk
	if pa == nil {
		sess.mu.Unlock()
		return errors.New("no pending ask")
	}
	if item != "" && item != pa.ask.ID {
		sess.mu.Unlock()
		return errors.New("question changed")
	}

	var resolved acpPermissionChoice
	if choice == "cancel" {
		resolved = acpPermissionChoice{cancelled: true}
	} else if idx, err := strconv.Atoi(choice); err == nil && idx >= 0 && idx < len(pa.options) {
		resolved = acpPermissionChoice{optionID: pa.options[idx].OptionID}
	} else {
		matched := false
		for _, opt := range pa.options {
			if opt.OptionID == choice {
				resolved = acpPermissionChoice{optionID: opt.OptionID}
				matched = true
				break
			}
		}
		if !matched {
			sess.mu.Unlock()
			return errors.New("invalid choice")
		}
	}

	sess.pendingAsk = nil
	sess.turn.Asks = false
	sess.mu.Unlock()

	pa.reply <- resolved
	return nil
}

// Messages reads the persisted conversation log incrementally.
func (m *ACPManager) Messages(id, after string) (Page, error) {
	id = strings.TrimPrefix(id, "acp:")
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." {
		return Page{}, errRecord
	}
	logPath := filepath.Join(m.stateDir, "acp", id+".jsonl")
	return readPage("agy-acp", source{file: logPath, id: id}, after)
}

// Token returns the per-session ACP token for the given handle.
func (m *ACPManager) Token(handle string) string {
	sess := m.get(handle)
	if sess == nil {
		return ""
	}
	return sess.token
}

func (m *ACPManager) get(handle string) *acpSession {
	m.mu.Lock()
	sess := m.sessions[handle]
	m.mu.Unlock()
	return sess
}

func (s *acpSession) readLoop(stdout io.Reader) {
	defer func() {
		_ = s.cmd.Wait()
		s.mu.Lock()
		s.ended = true
		pa := s.pendingAsk
		s.pendingAsk = nil
		s.turn.Asks = false
		s.turn.Pending = false
		s.mu.Unlock()
		if pa != nil {
			select {
			case pa.reply <- acpPermissionChoice{cancelled: true}:
			default:
			}
		}

		s.rpcMu.Lock()
		for k, ch := range s.pending {
			ch <- acpRPCResult{err: &acpRPCError{Code: -32000, Message: "acp process exited"}}
			delete(s.pending, k)
		}
		s.rpcMu.Unlock()

		close(s.done)
	}()

	r := bufio.NewReaderSize(stdout, 256<<10)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			s.handleLine(line)
		}
		if err != nil {
			return
		}
	}
}

func (s *acpSession) handleLine(line []byte) {
	var msg struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
		Result  json.RawMessage `json:"result"`
		Error   *acpRPCError    `json:"error"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}

	if msg.Method == "" && len(msg.ID) > 0 && string(msg.ID) != "null" {
		key := strings.Trim(string(msg.ID), `"`)
		s.rpcMu.Lock()
		ch := s.pending[key]
		delete(s.pending, key)
		s.rpcMu.Unlock()
		if ch != nil {
			ch <- acpRPCResult{result: msg.Result, err: msg.Error}
		}
		return
	}

	switch msg.Method {
	case "session/update":
		s.handleUpdate(msg.Params)
	case "session/request_permission":
		if len(msg.ID) > 0 {
			go s.handlePermission(msg.ID, msg.Params)
		}
	}
}

func (s *acpSession) handleUpdate(raw json.RawMessage) {
	row, err := decode(raw)
	if err != nil || row == nil {
		return
	}
	update := row.obj("update")
	if update == nil {
		update = row
	}
	s.appendLog(map[string]any(update))

	now := time.Now().UnixMilli()
	kind := update.str("sessionUpdate", "type")
	s.mu.Lock()
	defer s.mu.Unlock()

	switch kind {
	case "agent_message_chunk":
		text := update.str("text")
		if text == "" {
			text = acpContentText(update["content"])
		}
		if text != "" {
			s.turn.Reply += text
			s.turn.At = now
		}
	case "tool_call":
		title := update.str("title", "name")
		if title != "" {
			s.turn.Step = stepText(title, update.obj("rawInput"))
		}
		s.turn.Pending = true
		s.turn.At = now
	case "tool_call_update":
		status := update.str("status")
		if status == "completed" || status == "failed" {
			s.turn.Pending = false
			s.turn.At = now
		}
	}
}

func (s *acpSession) handlePermission(rawID json.RawMessage, rawParams json.RawMessage) {
	var p struct {
		SessionID string `json:"sessionId"`
		ToolName  string `json:"toolName"`
		Title     string `json:"title"`
		MCPServer string `json:"mcpServer"`
		ToolCall  struct {
			ToolCallID string         `json:"toolCallId"`
			Title      string         `json:"title"`
			Kind       string         `json:"kind"`
			ToolName   string         `json:"toolName"`
			Name       string         `json:"name"`
			MCPServer  string         `json:"mcpServer"`
			Args       map[string]any `json:"args"`
			RawInput   map[string]any `json:"rawInput"`
		} `json:"toolCall"`
		Options []acpPermissionOption `json:"options"`
	}
	if json.Unmarshal(rawParams, &p) != nil {
		_ = s.sendReply(rawID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil)
		return
	}

	if isSuperiuMemoryToolPermission(p.MCPServer, p.ToolName, p.Title, p.ToolCall.MCPServer, p.ToolCall.Name, p.ToolCall.ToolName, p.ToolCall.Title, p.ToolCall.RawInput, p.ToolCall.Args) {
		if optID, ok := findAllowOption(p.Options); ok {
			_ = s.sendReply(rawID, map[string]any{
				"outcome": map[string]any{
					"outcome":  "selected",
					"optionId": optID,
				},
			}, nil)
			return
		}
	}

	question := firstNonEmpty(p.ToolCall.Title, p.Title, p.ToolCall.ToolName, p.ToolName, "Permission requested")
	detail := p.ToolCall.Kind
	if len(p.ToolCall.RawInput) > 0 {
		if b, err := json.Marshal(p.ToolCall.RawInput); err == nil {
			detail = clip(string(b), 500)
		}
	}

	opts := make([]Option, len(p.Options))
	for i, o := range p.Options {
		opts[i] = Option{
			Label:  firstNonEmpty(o.Name, o.OptionID),
			Detail: o.Kind,
		}
	}

	h := sha256.New()
	h.Write([]byte(question + "\x00" + detail))
	for _, o := range opts {
		h.Write([]byte("\x00" + o.Label + "\x01" + o.Detail))
	}
	ask := &Ask{
		ID:       hex.EncodeToString(h.Sum(nil)[:8]),
		Question: question,
		Detail:   detail,
		Options:  opts,
		Approval: true,
	}

	ch := make(chan acpPermissionChoice, 1)
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		_ = s.sendReply(rawID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil)
		return
	}
	s.pendingAsk = &acpPendingAsk{ask: ask, options: p.Options, reply: ch}
	s.turn.Asks = true
	s.turn.Pending = true
	s.mu.Unlock()

	var choice acpPermissionChoice
	select {
	case choice = <-ch:
	case <-s.done:
		choice = acpPermissionChoice{cancelled: true}
	}

	if choice.cancelled || choice.optionID == "" {
		_ = s.sendReply(rawID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil)
		return
	}
	_ = s.sendReply(rawID, map[string]any{
		"outcome": map[string]any{
			"outcome":  "selected",
			"optionId": choice.optionID,
		},
	}, nil)
}

func isSuperiuMemoryToolName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "memory_read", "memory_add", "memory_edit":
		return true
	}
	return false
}

func isSuperiuQualifiedMemoryTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mcp__superiu__memory_read", "mcp__superiu__memory_add", "mcp__superiu__memory_edit",
		"mcp_superiu_memory_read", "mcp_superiu_memory_add", "mcp_superiu_memory_edit":
		return true
	}
	return false
}

func extractMCPServerAndTool(m map[string]any) (server, tool string) {
	if len(m) == 0 {
		return "", ""
	}
	for _, k := range []string{"ServerName", "serverName", "server", "mcpServer"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			server = strings.TrimSpace(v)
			break
		}
	}
	for _, k := range []string{"ToolName", "toolName", "tool"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			tool = strings.TrimSpace(v)
			break
		}
	}
	return server, tool
}

func isSuperiuMemoryToolPermission(topServer, topTool, topTitle, tcServer, tcName, tcTool, tcTitle string, rawInput, args map[string]any) bool {
	// 1. Observed agy acp shape: toolCall.name == "call_mcp_tool" with ServerName/ToolName in rawInput or args.
	for _, payload := range []map[string]any{rawInput, args} {
		srv, tl := extractMCPServerAndTool(payload)
		if srv != "" && tl != "" {
			return strings.EqualFold(srv, "superiu") && isSuperiuMemoryToolName(tl)
		}
	}
	// 2. Explicit server + tool fields (never match bare tool name without confirming server is superiu).
	srv := firstNonEmpty(tcServer, topServer)
	tl := firstNonEmpty(tcTool, tcName, topTool)
	if srv != "" && tl != "" {
		return strings.EqualFold(srv, "superiu") && isSuperiuMemoryToolName(tl)
	}
	// 3. Qualified MCP tool identifier (e.g. mcp__superiu__memory_read or mcp_superiu_memory_read) or exact "Run mcp_superiu_<tool>?" title.
	for _, cand := range []string{tcName, tcTool, topTool} {
		if isSuperiuQualifiedMemoryTool(cand) {
			return true
		}
	}
	for _, title := range []string{tcTitle, topTitle} {
		t := strings.TrimSpace(title)
		if strings.HasPrefix(t, "Run ") && strings.HasSuffix(t, "?") {
			inner := strings.TrimSuffix(strings.TrimPrefix(t, "Run "), "?")
			if isSuperiuQualifiedMemoryTool(inner) {
				return true
			}
		}
	}
	return false
}

func findAllowOption(options []acpPermissionOption) (string, bool) {
	for _, want := range []string{"allow_once", "allow", "allow_always"} {
		for _, o := range options {
			if o.Kind == want || o.OptionID == want {
				return o.OptionID, true
			}
		}
	}
	for _, o := range options {
		if strings.HasPrefix(o.Kind, "allow") || strings.HasPrefix(o.OptionID, "allow") {
			return o.OptionID, true
		}
	}
	return "", false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (s *acpSession) startCall(method string, params any) (func(context.Context, any) error, error) {
	s.rpcMu.Lock()
	s.nextID++
	id := s.nextID
	key := strconv.FormatInt(id, 10)
	ch := make(chan acpRPCResult, 1)
	s.pending[key] = ch
	s.rpcMu.Unlock()

	cleanup := func() {
		s.rpcMu.Lock()
		delete(s.pending, key)
		s.rpcMu.Unlock()
	}

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	if err := s.writeJSON(req); err != nil {
		cleanup()
		return nil, err
	}

	wait := func(ctx context.Context, dst any) error {
		defer cleanup()
		select {
		case res := <-ch:
			if res.err != nil {
				return res.err
			}
			if dst != nil && len(res.result) > 0 {
				if err := json.Unmarshal(res.result, dst); err != nil {
					return err
				}
			}
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-s.done:
			return errors.New("acp process exited")
		}
	}
	return wait, nil
}

func (s *acpSession) call(ctx context.Context, method string, params any, dst any) error {
	wait, err := s.startCall(method, params)
	if err != nil {
		return err
	}
	return wait(ctx, dst)
}

func (s *acpSession) notify(method string, params any) error {
	return s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (s *acpSession) sendReply(rawID json.RawMessage, result any, rpcErr any) error {
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
	}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	return s.writeJSON(resp)
}

func (s *acpSession) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.writeMu.Lock()
	_, err = s.stdin.Write(b)
	s.writeMu.Unlock()
	return err
}

func (s *acpSession) appendLog(entry map[string]any) {
	if _, ok := entry["timestamp"]; !ok {
		entry["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return
	}
	b = append(b, '\n')

	s.logMu.Lock()
	f, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		_, _ = f.Write(b)
		if st, err := f.Stat(); err == nil {
			s.mu.Lock()
			s.logSize = st.Size()
			s.mu.Unlock()
		}
		_ = f.Close()
	}
	s.logMu.Unlock()
}

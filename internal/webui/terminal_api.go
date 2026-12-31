package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// TerminalBridge is an optional extension for the raw terminal drawer. It is
// kept separate from Bridge so existing bridge implementations stay compatible.
type TerminalBridge interface {
	GetScreen(ctx context.Context, params GetScreenParams) (ScreenResult, error)
	SendInput(ctx context.Context, params SendInputParams) (TerminalOKResult, error)
	SendKey(ctx context.Context, params SendKeyParams) (TerminalOKResult, error)
}

type GetScreenParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
}

type ScreenResult struct {
	Text string `json:"text"`
}

type SendInputParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Text      string `json:"text"`
}

type SendKeyParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
	Key       string `json:"key"`
}

// TerminalOKResult mirrors {ok:true} and can carry an honest unsupported
// response without turning it into an HTTP transport failure.
type TerminalOKResult struct {
	Ok    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

const terminalRPCTimeout = 10 * time.Second

func validTerminalKey(key string) bool {
	switch key {
	case "enter", "escape", "ctrl+c", "ctrl+d", "up", "down", "tab", "backspace":
		return true
	}
	return false
}

func superiudSupportsKey(key string) bool {
	switch key {
	case "enter", "escape", "ctrl+c", "up", "down":
		return true
	}
	return false
}

// handleTerminalAPI is called from HTTPServer.handleAPI for getScreen,
// sendInput and sendKey. It uses an optional interface so bridges that only
// implement Bridge keep working and receive a clear JSON error.
func (s *HTTPServer) handleTerminalAPI(w http.ResponseWriter, r *http.Request, method string) {
	tb, ok := s.Bridge.(TerminalBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持终端接口")
		return
	}
	ctx := r.Context()
	var (
		result any
		err    error
	)
	switch method {
	case "getScreen":
		var p GetScreenParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = tb.GetScreen(ctx, p)
		}
	case "sendInput":
		var p SendInputParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = tb.SendInput(ctx, p)
		}
	case "sendKey":
		var p SendKeyParams
		if err = decodeJSON(r, &p); err == nil {
			if !validTerminalKey(p.Key) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported key: %q", p.Key))
				return
			}
			result, err = tb.SendKey(ctx, p)
		}
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// --- MockBridge terminal simulation ---

func mockTerminalKey(projectID, threadID string) string {
	if threadID != "" {
		return projectID + "/" + threadID
	}
	return projectID
}

func (m *MockBridge) GetScreen(ctx context.Context, p GetScreenParams) (ScreenResult, error) {
	m.mu.Lock()
	inputs := append([]string(nil), m.terminalInputs[mockTerminalKey(p.ProjectID, p.ThreadID)]...)
	m.mu.Unlock()
	var b strings.Builder
	b.WriteString("SuperIU terminal · dev · claude\n")
	b.WriteString("╭──────────────────────────────────────────────╮\n")
	b.WriteString("│ ❯ npm test                                   │\n")
	b.WriteString("│                                              │\n")
	b.WriteString("│ PASS  internal/webui                         │\n")
	b.WriteString("│   ✓ MockBridgeHTTPEndpoints (12 ms)          │\n")
	b.WriteString("│   ✓ SSEPushEvents (48 ms)                    │\n")
	b.WriteString("│                                              │\n")
	b.WriteString("│ Test Files  2 passed (2)                     │\n")
	b.WriteString("│      Tests  14 passed (14)                   │\n")
	b.WriteString("│   Duration  1.42s                            │\n")
	b.WriteString("╰──────────────────────────────────────────────╯\n")
	for _, in := range inputs {
		fmt.Fprintf(&b, "❯ %s\n", in)
	}
	b.WriteString("❯ ")
	return ScreenResult{Text: b.String()}, nil
}

func (m *MockBridge) SendInput(ctx context.Context, p SendInputParams) (TerminalOKResult, error) {
	key := mockTerminalKey(p.ProjectID, p.ThreadID)
	m.mu.Lock()
	if len(p.Text) > 0 {
		m.terminalInputs[key] = append(m.terminalInputs[key], p.Text)
		if extra := len(m.terminalInputs[key]) - 10; extra > 0 {
			m.terminalInputs[key] = m.terminalInputs[key][extra:]
		}
	}
	m.mu.Unlock()
	return TerminalOKResult{Ok: true}, nil
}

func (m *MockBridge) SendKey(ctx context.Context, p SendKeyParams) (TerminalOKResult, error) {
	if !validTerminalKey(p.Key) {
		return TerminalOKResult{}, fmt.Errorf("unsupported key: %q", p.Key)
	}
	return TerminalOKResult{Ok: true}, nil
}

// --- RPCBridge terminal mapping ---

func (b *RPCBridge) terminalTarget(ctx context.Context, projectID, threadID string) (string, string, error) {
	if strings.TrimSpace(projectID) == "" {
		return "", "", errors.New("projectId is required")
	}
	if threadID != "" {
		return projectID, threadID, nil
	}
	resp, err := b.snapshot(ctx)
	if err != nil {
		return "", "", err
	}
	p := findProject(resp, projectID)
	if p == nil {
		return "", "", fmt.Errorf("unknown project: %s", projectID)
	}
	threadID = resolveMainThread(p)
	if threadID == "" {
		return "", "", errors.New("project has no main chat thread")
	}
	return p.ID, threadID, nil
}

func (b *RPCBridge) GetScreen(ctx context.Context, p GetScreenParams) (ScreenResult, error) {
	project, thread, err := b.terminalTarget(ctx, p.ProjectID, p.ThreadID)
	if err != nil {
		return ScreenResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, terminalRPCTimeout)
	defer cancel()
	resp, err := b.call(callCtx, rpc.Request{Op: "screen", Project: project, Thread: thread})
	if err != nil {
		// A thread that has not started or has ended has no screen; superiud
		// reports that as "screen failed". Show an empty terminal instead of a
		// failed HTTP request.
		if strings.Contains(err.Error(), "screen failed") {
			return ScreenResult{Text: ""}, nil
		}
		return ScreenResult{}, fmt.Errorf("getScreen failed: %w", err)
	}
	return ScreenResult{Text: resp.Text}, nil
}

// SendInput maps to superiud's "send" RPC because superiud exposes no raw
// terminal write/input op. Note that send submits a prompt with Enter rather
// than typing into the current TUI buffer without submitting.
func (b *RPCBridge) SendInput(ctx context.Context, p SendInputParams) (TerminalOKResult, error) {
	project, thread, err := b.terminalTarget(ctx, p.ProjectID, p.ThreadID)
	if err != nil {
		return TerminalOKResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, terminalRPCTimeout)
	defer cancel()
	if _, err := b.call(callCtx, rpc.Request{Op: "send", Project: project, Thread: thread, Text: p.Text}); err != nil {
		return TerminalOKResult{}, fmt.Errorf("sendInput failed: %w", err)
	}
	b.hub.Publish(PushEvent{Type: "snapshot"})
	b.hub.Publish(PushEvent{Type: "threads"})
	return TerminalOKResult{Ok: true}, nil
}

func (b *RPCBridge) SendKey(ctx context.Context, p SendKeyParams) (TerminalOKResult, error) {
	if !validTerminalKey(p.Key) {
		return TerminalOKResult{}, fmt.Errorf("unsupported key: %q", p.Key)
	}
	if !superiudSupportsKey(p.Key) {
		return TerminalOKResult{Ok: false, Error: "superiud 暂不支持远程按键: " + p.Key}, nil
	}
	project, thread, err := b.terminalTarget(ctx, p.ProjectID, p.ThreadID)
	if err != nil {
		return TerminalOKResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, terminalRPCTimeout)
	defer cancel()
	if _, err := b.call(callCtx, rpc.Request{Op: "key", Project: project, Thread: thread, Key: p.Key}); err != nil {
		return TerminalOKResult{}, fmt.Errorf("sendKey failed: %w", err)
	}
	return TerminalOKResult{Ok: true}, nil
}

var (
	_ TerminalBridge = (*MockBridge)(nil)
	_ TerminalBridge = (*RPCBridge)(nil)
)

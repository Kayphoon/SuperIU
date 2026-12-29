package harness

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		runFakeACPHelper()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakeACPHelper() {
	type rpcMsg struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Method  string          `json:"method,omitempty"`
		Params  json.RawMessage `json:"params,omitempty"`
		Result  json.RawMessage `json:"result,omitempty"`
		Error   any             `json:"error,omitempty"`
	}

	var writeMu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		fmt.Println(string(b))
		writeMu.Unlock()
	}

	var (
		permMu    sync.Mutex
		permWait  = make(map[string]chan string)
		nextSrvID int
	)

	askPermission := func(sessionID, toolName, title string) string {
		permMu.Lock()
		nextSrvID++
		idStr := fmt.Sprintf("srv-%d", nextSrvID)
		ch := make(chan string, 1)
		permWait[idStr] = ch
		permMu.Unlock()

		idRaw, _ := json.Marshal(idStr)
		send(map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(idRaw),
			"method":  "session/request_permission",
			"params": map[string]any{
				"sessionId": sessionID,
				"toolCall": map[string]any{
					"toolCallId": "tc-" + idStr,
					"title":      title,
					"toolName":   toolName,
					"kind":       "other",
				},
				"options": []map[string]any{
					{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
					{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
				},
			},
		})
		return <-ch
	}

	var (
		cancelMu sync.Mutex
		cancelCh chan struct{}
	)

	sessionID := "acp-sess-0001"
	fallbackLoad := os.Getenv("FAKE_ACP_NO_RESUME") == "1"

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		var msg rpcMsg
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}

		if msg.Method == "" && len(msg.ID) > 0 {
			var idStr string
			_ = json.Unmarshal(msg.ID, &idStr)
			var res struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			_ = json.Unmarshal(msg.Result, &res)
			out := res.Outcome.Outcome
			if res.Outcome.OptionID != "" {
				out += ":" + res.Outcome.OptionID
			}
			permMu.Lock()
			ch := permWait[idStr]
			delete(permWait, idStr)
			permMu.Unlock()
			if ch != nil {
				ch <- out
			}
			continue
		}

		switch msg.Method {
		case "initialize":
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"protocolVersion": 1,
				},
			})

		case "session/new":
			var p struct {
				Cwd        string `json:"cwd"`
				MCPServers []struct {
					Name    string   `json:"name"`
					Command string   `json:"command"`
					Args    []string `json:"args"`
					Env     []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"env"`
				} `json:"mcpServers"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if len(p.MCPServers) != 1 || p.MCPServers[0].Name != "superiu" || !slices.Equal(p.MCPServers[0].Args, []string{"mcp"}) {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32602, "message": "missing superiu mcpServers"},
				})
				continue
			}
			if len(p.MCPServers[0].Env) == 0 || p.MCPServers[0].Env[0].Name != "SUPERIU_ACP_TOKEN" || p.MCPServers[0].Env[0].Value != os.Getenv("SUPERIU_ACP_TOKEN") {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32602, "message": "missing SUPERIU_ACP_TOKEN"},
				})
				continue
			}
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"sessionId": sessionID,
					"configOptions": []map[string]any{
						{"id": "model", "options": []map[string]string{{"value": "gemini-4-neon"}, {"value": "gemini-4-hydrogen"}}},
						{"id": "thought_level", "options": []map[string]string{{"value": "low"}, {"value": "medium"}, {"value": "high"}, {"value": "xhigh"}}},
					},
				},
			})

		case "session/resume":
			if fallbackLoad {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32601, "message": "method not found"},
				})
				continue
			}
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			sessionID = p.SessionID
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"sessionId": sessionID,
					"configOptions": []map[string]any{
						{"id": "model", "options": []map[string]string{{"value": "gemini-4-neon"}, {"value": "gemini-4-hydrogen"}}},
						{"id": "thought_level", "options": []map[string]string{{"value": "low"}, {"value": "medium"}, {"value": "high"}, {"value": "xhigh"}}},
					},
				},
			})

		case "session/load":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			sessionID = p.SessionID
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"sessionId": sessionID,
					"configOptions": []map[string]any{
						{"id": "model", "options": []map[string]string{{"value": "gemini-4-neon"}, {"value": "gemini-4-hydrogen"}}},
						{"id": "thought_level", "options": []map[string]string{{"value": "low"}, {"value": "medium"}, {"value": "high"}, {"value": "xhigh"}}},
					},
				},
			})

		case "session/set_config_option":
			if os.Getenv("FAKE_ACP_CONFIG_ERR") != "" {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32602, "message": "unsupported config option"},
				})
				continue
			}
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{},
			})

		case "session/cancel":
			cancelMu.Lock()
			if cancelCh != nil {
				close(cancelCh)
				cancelCh = nil
			}
			cancelMu.Unlock()

		case "session/prompt":
			var p struct {
				SessionID string `json:"sessionId"`
				Prompt    []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			text := ""
			if len(p.Prompt) > 0 {
				text = p.Prompt[0].Text
			}

			ch := make(chan struct{})
			cancelMu.Lock()
			cancelCh = ch
			cancelMu.Unlock()

			go func(id json.RawMessage, prompt string, cancelled <-chan struct{}) {
				switch {
				case strings.Contains(prompt, "auto-memory"):
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": sessionID,
							"update": map[string]any{
								"sessionUpdate": "agent_thought_chunk",
								"content":       map[string]any{"type": "text", "text": "checking memory"},
							},
						},
					})
					outcome := askPermission(sessionID, "mcp__superiu__memory_read", "mcp__superiu__memory_read")
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": sessionID,
							"update": map[string]any{
								"sessionUpdate": "tool_call",
								"toolCallId":    "tc-mem",
								"title":         "memory_read",
								"rawInput":      map[string]any{"query": "auth"},
							},
						},
					})
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": sessionID,
							"update": map[string]any{
								"sessionUpdate": "tool_call_update",
								"toolCallId":    "tc-mem",
								"status":        "completed",
								"content":       []map[string]any{{"type": "text", "text": outcome}},
							},
						},
					})
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": sessionID,
							"update": map[string]any{
								"sessionUpdate": "agent_message_chunk",
								"content":       map[string]any{"type": "text", "text": "done:" + outcome},
							},
						},
					})
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      id,
						"result":  map[string]any{"stopReason": "end_turn"},
					})

				case strings.Contains(prompt, "ask-bash"):
					outcome := askPermission(sessionID, "bash", "Run rm -rf /tmp/test")
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": sessionID,
							"update": map[string]any{
								"sessionUpdate": "agent_message_chunk",
								"content":       map[string]any{"type": "text", "text": "bash:" + outcome},
							},
						},
					})
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      id,
						"result":  map[string]any{"stopReason": "end_turn"},
					})

				case strings.Contains(prompt, "wait-cancel"):
					<-cancelled
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      id,
						"result":  map[string]any{"stopReason": "cancelled"},
					})
				}
			}(msg.ID, text, ch)
		}
	}
}

func TestACPManagerLifecycle(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	stateDir := t.TempDir()
	root := t.TempDir()
	mgr := NewACPManager(stateDir, "/usr/local/bin/superiud", exe)

	handle, token, err := mgr.Start(Spec{
		Root:   root,
		Agent:  "agy-acp",
		Model:  "gemini-2.5-pro",
		Effort: "high",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !strings.HasPrefix(handle, "acp:") || token == "" || mgr.Token(handle) != token {
		t.Fatalf("unexpected handle=%q token=%q", handle, token)
	}

	waitObs := func(cond func(Observation) bool) Observation {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			obs := mgr.Observe([]string{handle})[handle]
			if cond(obs) {
				return obs
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for observation; last=%+v", mgr.Observe([]string{handle})[handle])
		return Observation{}
	}

	// 1. Memory tool permission is auto-approved without surfacing Ask.
	if err := mgr.Send(handle, "auto-memory"); err != nil {
		t.Fatalf("Send auto-memory: %v", err)
	}
	obs := waitObs(func(o Observation) bool { return o.Turn.State == "done" })
	if obs.Ask != nil || obs.Session != "acp-sess-0001" || !strings.Contains(obs.Turn.Reply, "selected:allow_once") {
		t.Fatalf("unexpected observation after auto-memory: %+v", obs)
	}

	// Verify JSONL persistence and incremental Messages pagination.
	id := strings.TrimPrefix(handle, "acp:")
	if _, err := os.Stat(filepath.Join(stateDir, "acp", id+".jsonl")); err != nil {
		t.Fatalf("expected jsonl log: %v", err)
	}
	page1, err := mgr.Messages(id, "")
	if err != nil || len(page1.Messages) < 4 {
		t.Fatalf("Messages page1: err=%v len=%d", err, len(page1.Messages))
	}

	// 2. Non-memory tool permission surfaces Ask and blocks until Answer.
	if err := mgr.Send(handle, "ask-bash"); err != nil {
		t.Fatalf("Send ask-bash: %v", err)
	}
	obs = waitObs(func(o Observation) bool { return o.Turn.Asks && o.Ask != nil })
	if !obs.Ask.Approval || len(obs.Ask.Options) != 2 || obs.Ask.Question != "Run rm -rf /tmp/test" {
		t.Fatalf("unexpected Ask: %+v", obs.Ask)
	}
	if err := mgr.Answer(handle, obs.Ask.ID, "0", ""); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	obs = waitObs(func(o Observation) bool { return o.Turn.State == "done" })
	if !strings.Contains(obs.Turn.Reply, "bash:selected:allow_once") {
		t.Fatalf("expected approved bash reply, got %+v", obs.Turn)
	}

	page2, err := mgr.Messages(handle, page1.Next)
	if err != nil || page2.Reset || len(page2.Messages) == 0 {
		t.Fatalf("Messages incremental page2: err=%v reset=%v len=%d", err, page2.Reset, len(page2.Messages))
	}

	// 3. Interrupt sends session/cancel.
	if err := mgr.Send(handle, "wait-cancel"); err != nil {
		t.Fatalf("Send wait-cancel: %v", err)
	}
	waitObs(func(o Observation) bool { return o.Turn.State == "working" })
	if err := mgr.Interrupt(handle); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	obs = waitObs(func(o Observation) bool { return o.Turn.State == "interrupted" })
	if obs.Turn.State != "interrupted" {
		t.Fatalf("expected interrupted, got %+v", obs.Turn)
	}

	// 4. End marks Ended: true, and unknown handles also report Ended: true.
	if err := mgr.End(handle); err != nil {
		t.Fatalf("End: %v", err)
	}
	obsMap := mgr.Observe([]string{handle, "acp:unknown-after-restart"})
	if !obsMap[handle].Ended || !obsMap["acp:unknown-after-restart"].Ended {
		t.Fatalf("expected Ended: true for ended and unknown handles: %+v", obsMap)
	}

	// 5. Resume via session/resume and fallback to session/load.
	hRes, _, err := mgr.Start(Spec{Root: root, Agent: "agy-acp", Resume: "prev-sess-123"})
	if err != nil {
		t.Fatalf("Resume Start: %v", err)
	}
	if got := mgr.Observe([]string{hRes})[hRes].Session; got != "prev-sess-123" {
		t.Fatalf("expected resumed session prev-sess-123, got %q", got)
	}
	_ = mgr.End(hRes)

	t.Setenv("FAKE_ACP_NO_RESUME", "1")
	hLoad, _, err := mgr.Start(Spec{Root: root, Agent: "agy-acp", Resume: "prev-sess-456"})
	if err != nil {
		t.Fatalf("Resume fallback Start: %v", err)
	}
	if got := mgr.Observe([]string{hLoad})[hLoad].Session; got != "prev-sess-456" {
		t.Fatalf("expected loaded session prev-sess-456, got %q", got)
	}
	_ = mgr.End(hLoad)
}

func TestACPPermissionMatchingAndAllowOption(t *testing.T) {
	// Real agy acp shape: call_mcp_tool with ServerName + ToolName in rawInput.
	for _, tool := range []string{"memory_read", "memory_add", "memory_edit"} {
		if !isSuperiuMemoryToolPermission("", "", "", "", "call_mcp_tool", "", "MCP Tool "+tool,
			map[string]any{"ServerName": "superiu", "ToolName": tool}, nil) {
			t.Fatalf("expected observed agy acp %s to auto-approve", tool)
		}
	}
	// Other server with same-named tool must NOT auto-approve.
	if isSuperiuMemoryToolPermission("", "", "", "", "call_mcp_tool", "", "MCP Tool memory_read",
		map[string]any{"ServerName": "other_mcp", "ToolName": "memory_read"}, nil) {
		t.Fatal("other server's memory_read must not auto-approve")
	}
	// Shell command whose title merely mentions memory_read/add/edit must NOT auto-approve.
	if isSuperiuMemoryToolPermission("", "", "", "", "bash", "", "Run echo memory_read memory_add",
		map[string]any{"command": "echo memory_read"}, nil) {
		t.Fatal("shell command mentioning memory_read must not auto-approve")
	}
	// Bare tool name without server confirmation must NOT auto-approve.
	if isSuperiuMemoryToolPermission("", "memory_read", "memory_read", "", "", "", "", nil, nil) {
		t.Fatal("bare memory_read without server=superiu must not auto-approve")
	}

	// findAllowOption must match real agy optionId="allow" (kind="allow_once") and never invent "allow_once".
	if id, ok := findAllowOption([]acpPermissionOption{{OptionID: "allow", Kind: "allow_once"}}); !ok || id != "allow" {
		t.Fatalf("findAllowOption = (%q, %v), want (\"allow\", true)", id, ok)
	}
	if id, ok := findAllowOption([]acpPermissionOption{{OptionID: "deny", Kind: "reject_once"}}); ok || id != "" {
		t.Fatalf("findAllowOption without allow option = (%q, %v), want (\"\", false)", id, ok)
	}
}

func TestACPConfigOptionErrors(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewACPManager(t.TempDir(), "/usr/local/bin/superiud", exe)

	// Invalid model name (e.g. with effort suffix) fails Start clearly.
	if _, _, err := mgr.Start(Spec{Root: t.TempDir(), Agent: "agy-acp", Model: "gemini-4-neon:high"}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported model error, got %v", err)
	}

	// RPC error from session/set_config_option fails Start instead of being swallowed.
	t.Setenv("FAKE_ACP_CONFIG_ERR", "1")
	if _, _, err := mgr.Start(Spec{Root: t.TempDir(), Agent: "agy-acp", Model: "gemini-4-neon"}); err == nil || !strings.Contains(err.Error(), "unsupported config option") {
		t.Fatalf("expected set_config_option error, got %v", err)
	}
}

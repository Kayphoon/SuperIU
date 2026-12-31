package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestMockTerminalEndpoints(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	screen := mustOK(t, srv.URL, "getScreen", map[string]any{"projectId": "p1", "threadId": "t1"})
	text, _ := screen["text"].(string)
	if !strings.Contains(text, "❯ npm test") {
		t.Fatalf("mock screen text = %q", text)
	}

	sent := mustOK(t, srv.URL, "sendInput", map[string]any{
		"projectId": "p1", "threadId": "t1", "text": "echo hello",
	})
	if sent["ok"] != true {
		t.Fatalf("sendInput = %v", sent)
	}
	screen2 := mustOK(t, srv.URL, "getScreen", map[string]any{"projectId": "p1", "threadId": "t1"})
	text2, _ := screen2["text"].(string)
	if !strings.Contains(text2, "echo hello") {
		t.Fatalf("mock screen did not include recent input: %q", text2)
	}

	key := mustOK(t, srv.URL, "sendKey", map[string]any{
		"projectId": "p1", "threadId": "t1", "key": "enter",
	})
	if key["ok"] != true {
		t.Fatalf("sendKey = %v", key)
	}

	status, body := postJSON(t, srv.URL, "sendKey", map[string]any{
		"projectId": "p1", "threadId": "t1", "key": "rm -rf",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid key status = %d, body = %v", status, body)
	}
	if msg, _ := body["error"].(string); msg == "" {
		t.Fatalf("invalid key missing error: %v", body)
	}
}

func TestRPCBridgeTerminalScreenAndInput(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []rpc.Request
	)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != rpc.Endpoint || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q rpc.Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		var resp rpc.Response
		switch q.Op {
		case "screen":
			resp.Text = "fake screen\n❯ npm test\n"
		case "send":
			resp.Delivery = "sent"
		case "key":
			resp.Text = ""
		case "snapshot":
			resp.State = &projects.State{
				Active: "p1",
				Projects: []projects.Project{{
					ID: "p1", Name: "SuperIU", PrimaryID: "lead1",
					ProjectThreads: []projects.Thread{{ID: "lead1"}},
				}},
			}
		default:
			resp.Error = "unexpected op: " + q.Op
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()

	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatalf("NewRPCBridge: %v", err)
	}
	defer bridge.Close()
	srv := httptest.NewServer(NewHTTPServer(bridge))
	defer srv.Close()

	// Explicit thread.
	out := mustOK(t, srv.URL, "getScreen", map[string]any{"projectId": "p1", "threadId": "t1"})
	if out["text"] != "fake screen\n❯ npm test\n" {
		t.Fatalf("getScreen = %v", out)
	}
	// Empty thread resolves the project's main chat from snapshot.
	out = mustOK(t, srv.URL, "getScreen", map[string]any{"projectId": "p1"})
	if out["text"] != "fake screen\n❯ npm test\n" {
		t.Fatalf("getScreen main thread = %v", out)
	}

	// sendInput uses superiud send; sendKey enter uses key.
	if out = mustOK(t, srv.URL, "sendInput", map[string]any{
		"projectId": "p1", "threadId": "t1", "text": "hello terminal",
	}); out["ok"] != true {
		t.Fatalf("sendInput = %v", out)
	}
	if out = mustOK(t, srv.URL, "sendKey", map[string]any{
		"projectId": "p1", "threadId": "t1", "key": "enter",
	}); out["ok"] != true {
		t.Fatalf("sendKey enter = %v", out)
	}
	// Whitelisted keys that superiud's key RPC cannot press are honest.
	out = mustOK(t, srv.URL, "sendKey", map[string]any{
		"projectId": "p1", "threadId": "t1", "key": "tab",
	})
	if out["ok"] != false || !strings.Contains(out["error"].(string), "暂不支持") {
		t.Fatalf("sendKey tab = %v", out)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawScreen, sawMainScreen, sawSend, sawKey bool
	for _, q := range seen {
		switch q.Op {
		case "screen":
			if q.Project == "p1" && q.Thread == "t1" {
				sawScreen = true
			}
			if q.Project == "p1" && q.Thread == "lead1" {
				sawMainScreen = true
			}
		case "send":
			if q.Project == "p1" && q.Thread == "t1" && q.Text == "hello terminal" {
				sawSend = true
			}
		case "key":
			if q.Project == "p1" && q.Thread == "t1" && q.Key == "enter" {
				sawKey = true
			}
		}
	}
	if !sawScreen || !sawMainScreen || !sawSend || !sawKey {
		t.Fatalf("missing RPC mappings: screen=%v mainScreen=%v send=%v key=%v seen=%+v",
			sawScreen, sawMainScreen, sawSend, sawKey, seen)
	}
}

func TestTerminalBridgeUnsupportedError(t *testing.T) {
	// A bridge implementing only Bridge gets a clear JSON error for terminal routes.
	srv := httptest.NewServer(NewHTTPServer(bridgeOnly{}))
	defer srv.Close()
	status, body := postJSON(t, srv.URL, "getScreen", map[string]any{"projectId": "p1"})
	if status != http.StatusNotImplemented {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "不支持终端接口") {
		t.Fatalf("error = %v", body)
	}
}

// bridgeOnly embeds the Bridge interface as nil and only exists to verify the
// optional-interface type assertion without implementing all 20 methods.
type bridgeOnly struct {
	Bridge
}

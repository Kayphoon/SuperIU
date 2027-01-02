package webui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// F3 P1-2: transport/receipt-loss errors from bridge (EOF, truncated body, SSH
// 255 style) must be reported as unconfirmed (uncertain: true) so the browser
// preserves original ID/text and verifies read-only; only explicit superiud
// business rejections are reported as ok:false business results.
func TestF3QueueHTTPErrorClassification(t *testing.T) {
	var modeBox atomic.Value
	modeBox.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var q rpc.Request
		_ = json.Unmarshal(body, &q)
		w.Header().Set("Content-Type", "application/json")
		switch q.Op {
		case "snapshot":
			_, _ = io.WriteString(w, queueSnapshotJSON())
			return
		case "queueStatus":
			_, _ = io.WriteString(w, `{"ID":"`+q.Item+`","Delivery":"waiting","Text":"原始"}`)
			return
		case "enqueue", "editQueued", "discard":
			switch modeBox.Load().(string) {
			case "eof":
				if hj, ok := w.(http.Hijacker); ok {
					conn, _, err := hj.Hijack()
					if err == nil {
						_ = conn.Close()
						return
					}
				}
				http.Error(w, "hijack unsupported", http.StatusInternalServerError)
				return
			case "partial":
				w.Header().Set("Content-Length", "400")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"Delivery":"waiting"`))
				if hj, ok := w.(http.Hijacker); ok {
					conn, _, _ := hj.Hijack()
					if conn != nil {
						_ = conn.Close()
					}
				}
				return
			case "business":
				_, _ = io.WriteString(w, `{"Error":"待发队列已暂停，请先继续发送"}`)
				return
			}
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	hs := httptest.NewServer(NewHTTPServer(bridge))
	defer hs.Close()

	post := func(path string, payload any) (int, map[string]any) {
		b, _ := json.Marshal(payload)
		resp, err := http.Post(hs.URL+"/api/"+path, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		raw, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(raw, &m)
		return resp.StatusCode, m
	}

	for _, tc := range []struct {
		name, method string
		payload      map[string]any
	}{
		{"enqueue", "enqueueMessage", map[string]any{"projectId": "p1", "threadId": "w1", "itemId": "f3-http-1", "text": "hi"}},
		{"edit", "editQueuedMessage", map[string]any{"projectId": "p1", "threadId": "w1", "itemId": "q1", "text": "hi2"}},
		{"discard", "discardQueuedMessage", map[string]any{"projectId": "p1", "threadId": "w1", "itemId": "q1"}},
	} {
		for _, m := range []string{"eof", "partial"} {
			modeBox.Store(m)
			st, body := post(tc.method, tc.payload)
			if body["uncertain"] != true || (body["ok"] == true) {
				t.Errorf("%s %s: expected uncertain:true unconfirmed response, got status=%d body=%v", tc.name, m, st, body)
			}
		}
	}

	// Superiud business rejection: explicit rejection, not uncertain.
	modeBox.Store("business")
	st, body := post("enqueueMessage", map[string]any{"projectId": "p1", "threadId": "w1", "itemId": "f3-http-biz", "text": "hi"})
	isBiz := body["ok"] == false && body["businessError"] == true
	if st != http.StatusOK || !isBiz || body["uncertain"] == true {
		t.Errorf("business rejection contract wrong: status=%d body=%v", st, body)
	}

	// Also verify explicit rejection paths above.
}

package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func messageText(m ChatMessage) string {
	for _, p := range m.Parts {
		if p.Type == "text" {
			return p.Text
		}
	}
	return ""
}

func TestMockStreamingIncrementalEvents(t *testing.T) {
	oldChunks, oldInterval := mockStreamChunks, mockStreamInterval
	mockStreamChunks, mockStreamInterval = 6, 15*time.Millisecond
	t.Cleanup(func() {
		mockStreamChunks, mockStreamInterval = oldChunks, oldInterval
	})

	mock := NewMockBridge()
	events := make(chan PushEvent, 64)
	unsub, err := mock.OnEvent(func(ev PushEvent) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	res, err := mock.SendMessage(context.Background(), SendMessageParams{ProjectID: "p1", Text: "流式测试"})
	if err != nil || !res.Ok || res.Message == nil {
		t.Fatalf("SendMessage = %+v, %v", res, err)
	}
	if boot, _ := mock.GetBootstrap(context.Background()); boot.Projects[0].LeadStatus != "working" {
		t.Fatalf("lead status after send = %q, want working", boot.Projects[0].LeadStatus)
	}

	var assistantID, finalText string
	var lengths []int
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type != "messages" || ev.ProjectID != "p1" {
				continue
			}
			for _, m := range ev.Messages {
				if m.Role != "assistant" {
					continue
				}
				if assistantID == "" {
					assistantID = m.ID
				}
				if m.ID != assistantID {
					continue
				}
				text := messageText(m)
				lengths = append(lengths, len([]rune(text)))
				if !m.Streaming {
					finalText = text
					goto finished
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for final streaming update; lengths=%v", lengths)
		}
	}

finished:
	if assistantID == "" {
		t.Fatal("no assistant message id observed")
	}
	if len(lengths) < mockStreamChunks+1 {
		t.Fatalf("updates = %v, want initial + %d chunks", lengths, mockStreamChunks)
	}
	prev := -1
	distinct := map[int]bool{}
	for _, n := range lengths {
		if n < prev {
			t.Fatalf("streaming text shrank: lengths=%v", lengths)
		}
		prev = n
		distinct[n] = true
	}
	if len(distinct) < 4 {
		t.Fatalf("streaming text did not grow incrementally: lengths=%v", lengths)
	}
	if !strings.Contains(finalText, "Mock") {
		t.Fatalf("final text = %q", finalText)
	}
	got, err := mock.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	last := got.Messages[len(got.Messages)-1]
	if last.ID != assistantID || last.Streaming || messageText(last) != finalText {
		t.Fatalf("persisted assistant message = %+v", last)
	}
	if boot, _ := mock.GetBootstrap(context.Background()); boot.Projects[0].LeadStatus != "idle" {
		t.Fatalf("lead status after final chunk = %q, want idle", boot.Projects[0].LeadStatus)
	}
}

func TestMockInterruptStopsStreamingImmediately(t *testing.T) {
	oldChunks, oldInterval := mockStreamChunks, mockStreamInterval
	mockStreamChunks, mockStreamInterval = 8, 40*time.Millisecond
	t.Cleanup(func() {
		mockStreamChunks, mockStreamInterval = oldChunks, oldInterval
	})

	mock := NewMockBridge()
	events := make(chan PushEvent, 128)
	unsub, err := mock.OnEvent(func(ev PushEvent) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	if _, err := mock.SendMessage(context.Background(), SendMessageParams{ProjectID: "p1", Text: "停止测试"}); err != nil {
		t.Fatal(err)
	}

	assistantID := ""
	var partial string
	deadline := time.After(2 * time.Second)
	for partial == "" {
		select {
		case ev := <-events:
			if ev.Type != "messages" {
				continue
			}
			for _, m := range ev.Messages {
				if m.Role == "assistant" && m.Streaming && messageText(m) != "" {
					assistantID = m.ID
					partial = messageText(m)
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for first streaming chunk")
		}
	}

	out, err := mock.Interrupt(context.Background(), InterruptParams{ProjectID: "p1"})
	if err != nil || !out.Ok {
		t.Fatalf("Interrupt = %+v, %v", out, err)
	}
	if boot, _ := mock.GetBootstrap(context.Background()); boot.Projects[0].LeadStatus != "idle" {
		t.Fatalf("lead status after interrupt = %q, want idle", boot.Projects[0].LeadStatus)
	}

	var stoppedText string
	deadline = time.After(2 * time.Second)
	for stoppedText == "" {
		select {
		case ev := <-events:
			if ev.Type != "messages" {
				continue
			}
			for _, m := range ev.Messages {
				if m.ID == assistantID && !m.Streaming {
					stoppedText = messageText(m)
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for stopped message finalization")
		}
	}
	if len([]rune(stoppedText)) < len([]rune(partial)) {
		t.Fatalf("stopped text shrank: partial=%q stopped=%q", partial, stoppedText)
	}
	stoppedLen := len([]rune(stoppedText))

	// No further chunks may arrive after interrupt.
	quiet := time.After(3*mockStreamInterval + 60*time.Millisecond)
	for {
		select {
		case ev := <-events:
			for _, m := range ev.Messages {
				if m.ID == assistantID && len([]rune(messageText(m))) > stoppedLen {
					t.Fatalf("stream continued after interrupt: %q", messageText(m))
				}
			}
		case <-quiet:
			goto checked
		}
	}

checked:
	got, err := mock.GetMessages(context.Background(), GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	last := got.Messages[len(got.Messages)-1]
	if last.ID != assistantID || last.Streaming || len([]rune(messageText(last))) != stoppedLen {
		t.Fatalf("message after interrupt = %+v (stopped len %d)", last, stoppedLen)
	}
}

func TestRPCBridgeSendAndInterruptTargetWorkerThread(t *testing.T) {
	state := &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "SuperIU", Root: "/tmp/superiu-thread-target",
			PrimaryID: "lead1",
			ProjectThreads: []projects.Thread{
				{ID: "lead1", Agent: "claude"},
			},
			Features: []projects.Feature{{
				ID: "f1", Title: "feature",
				Threads: []projects.Thread{{ID: "w1", Agent: "pi", Batch: "b1"}},
			}},
		}},
	}
	srv, seen := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
		switch q.Op {
		case "snapshot":
			return rpc.Response{State: state}
		case "send":
			return rpc.Response{Delivery: "sent"}
		case "stop":
			return rpc.Response{}
		case "messages":
			return rpc.Response{Messages: []harness.Message{
				{ID: "u1", Role: "user", Text: "hello worker", At: time.Now().UnixMilli()},
			}}
		}
		return rpc.Response{Error: "unexpected op: " + q.Op}
	})
	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	events := make(chan PushEvent, 16)
	unsub, err := bridge.OnEvent(func(ev PushEvent) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	ctx := context.Background()
	if _, err := bridge.SendMessage(ctx, SendMessageParams{
		ProjectID: "p1", ThreadID: "w1", Text: "hello worker",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if _, err := bridge.Interrupt(ctx, InterruptParams{ProjectID: "p1", ThreadID: "w1"}); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	if _, err := bridge.SendMessage(ctx, SendMessageParams{
		ProjectID: "p1", ThreadID: "missing", Text: "nope",
	}); err == nil {
		t.Fatal("SendMessage to unknown thread unexpectedly succeeded")
	}

	var sawSend, sawStop bool
	for _, q := range seen() {
		switch q.Op {
		case "send":
			if q.Project == "p1" && q.Thread == "w1" && q.Text == "hello worker" {
				sawSend = true
			}
			if q.Thread == "lead1" && q.Text == "hello worker" {
				t.Fatalf("worker message was routed to main lead: %+v", q)
			}
		case "stop":
			if q.Project == "p1" && q.Thread == "w1" {
				sawStop = true
			}
		}
	}
	if !sawSend || !sawStop {
		t.Fatalf("worker target RPCs missing: send=%v stop=%v seen=%+v", sawSend, sawStop, seen())
	}

	// Events for the worker thread must carry the worker thread id so the
	// frontend only merges them into that conversation.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == "messages" && ev.ProjectID == "p1" && ev.ThreadID == "w1" {
				return
			}
		case <-deadline:
			t.Fatal("no messages event for worker thread w1")
		}
	}
}

func TestRPCBridgeStreamingFlagAndIncrementalPoll(t *testing.T) {
	var mu sync.Mutex
	liveState := "working"
	text := "hello"
	at := time.Now().UnixMilli()
	state := &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "SuperIU", Root: "/tmp/superiu-streaming",
			PrimaryID: "lead1",
			ProjectThreads: []projects.Thread{
				{ID: "lead1", Agent: "claude"},
			},
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q rpc.Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		ls, tx, ts := liveState, text, at
		mu.Unlock()
		resp := rpc.Response{State: state}
		switch q.Op {
		case "snapshot":
			resp.Live = map[string]rpc.Live{
				"lead1": {Thread: "lead1", State: ls, Since: ts},
			}
		case "messages":
			resp.Messages = []harness.Message{{ID: "a1", Role: "assistant", Text: tx, At: ts}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	bridge, err := NewRPCBridge(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	ctx := context.Background()

	got, err := bridge.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || !got.Messages[0].Streaming {
		t.Fatalf("working getMessages = %+v, want streaming true", got.Messages)
	}

	mu.Lock()
	liveState = "idle"
	mu.Unlock()
	got, err = bridge.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || got.Messages[0].Streaming {
		t.Fatalf("idle getMessages = %+v, want streaming false", got.Messages)
	}

	mu.Lock()
	liveState = "working"
	mu.Unlock()
	events := make(chan PushEvent, 16)
	unsub, err := bridge.OnEvent(func(ev PushEvent) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	snap := rpc.Response{
		State: state,
		Live:  map[string]rpc.Live{"lead1": {Thread: "lead1", State: "working", Since: at}},
	}
	bridge.pollMessages(ctx, snap)
	mu.Lock()
	text = "hello world"
	mu.Unlock()
	bridge.pollMessages(ctx, snap)

	var gotEvents []PushEvent
	deadline := time.After(2 * time.Second)
	for len(gotEvents) < 2 {
		select {
		case ev := <-events:
			if ev.Type == "messages" && ev.ProjectID == "p1" && ev.ThreadID == "" {
				gotEvents = append(gotEvents, ev)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for incremental messages events: %+v", gotEvents)
		}
	}
	if !gotEvents[0].Streaming || !gotEvents[1].Streaming {
		t.Fatalf("streaming events = %+v", gotEvents)
	}
	first, second := gotEvents[0].Messages[0], gotEvents[1].Messages[0]
	if first.ID != "a1" || second.ID != "a1" || !first.Streaming || !second.Streaming {
		t.Fatalf("incremental messages = %+v / %+v", first, second)
	}
	if len([]rune(second.Parts[0].Text)) <= len([]rune(first.Parts[0].Text)) {
		t.Fatalf("poll did not push grown text: %q -> %q", first.Parts[0].Text, second.Parts[0].Text)
	}
}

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

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestTranscriptProgressCardReportsAndStatusUpdates(t *testing.T) {
	home := isolateWebUIHome(t)
	cwd := "/tmp/superiu-lead-orch-proj"
	sessionID := "33333333-4444-5555-6666-777777777777"
	reportLine := `{"type":"user","uuid":"u3","timestamp":"2026-01-01T10:00:03Z","message":{"role":"user","content":"[SuperIU 回报 rep1]\n2 条线程停下了。这是 SuperIU 发的，不是用户说的话。"}}` + "\n"
	writeClaudeSession(t, home, cwd, sessionID, transcriptFixture+reportLine)

	p := projects.Project{
		ID: "p1", Name: "SuperIU", Root: cwd, PrimaryID: "lead1",
		ProjectThreads: []projects.Thread{
			{ID: "lead1", Agent: "claude", Record: sessionID, Batch: "b1", Dir: cwd, CreatedAt: 1767261600000},
			{ID: "w1", Agent: "codex", Batch: "b1", CreatedAt: 1767261601000},
			{ID: "w2", Agent: "claude", Batch: "b1", CreatedAt: 1767261602000},
		},
		Reports: []projects.Report{{
			ID: "rep1", At: 1767261605000, Sent: true,
			Items: []projects.Result{
				{Thread: "w1", N: 1, Title: "Worker One", State: "needs_you", Text: "need a decision"},
				{Thread: "w2", N: 2, Title: "Worker Two", State: "done", Text: "finished tests"},
			},
		}},
	}
	resp := rpc.Response{
		State: &projects.State{Projects: []projects.Project{p}},
		Live: map[string]rpc.Live{
			"w1": {Thread: "w1", State: "working", Step: "running tests"},
			"w2": {Thread: "w2", State: "done", Reply: "all green"},
		},
	}
	b := &RPCBridge{}
	thread, _ := p.Thread("lead1")
	msgs, ok := b.transcriptMessages(resp, &p, &thread)
	if !ok {
		t.Fatal("transcriptMessages did not use the local session file")
	}

	var card *ContentPart
	reportByThread := map[string]ContentPart{}
	sawRawReportBrief := false
	for i := range msgs {
		for j := range msgs[i].Parts {
			part := msgs[i].Parts[j]
			if part.Type == "progress_card" && part.BatchID == "b1" {
				card = &msgs[i].Parts[j]
			}
			if part.Type == "report" {
				reportByThread[part.ThreadID] = part
			}
			if part.Type == "text" && strings.HasPrefix(strings.TrimSpace(part.Text), "[SuperIU 回报 rep1]") {
				sawRawReportBrief = true
			}
		}
	}
	if card == nil {
		t.Fatalf("progress card b1 missing: %+v", msgs)
	}
	if len(card.Items) != 3 || card.TotalCount != 3 {
		t.Fatalf("progress card items = %+v", card.Items)
	}
	itemsByThread := map[string]ProgressCardItem{}
	for _, item := range card.Items {
		if item.ThreadID == "" {
			t.Fatalf("progress item missing threadId: %+v", item)
		}
		itemsByThread[item.ThreadID] = item
	}
	if itemsByThread["w1"].Status != "working" || itemsByThread["w2"].Status != "done" {
		t.Fatalf("progress statuses wrong: %+v", itemsByThread)
	}
	if card.DoneCount != 1 {
		t.Fatalf("doneCount = %d, want 1", card.DoneCount)
	}
	if sawRawReportBrief {
		t.Fatal("raw report brief should be replaced by structured report cards")
	}
	if got := reportByThread["w1"]; got.Status != "needs_you" || got.ThreadTitle != "Worker One" || got.Summary != "need a decision" {
		t.Fatalf("w1 report card = %+v", got)
	}
	if got := reportByThread["w2"]; got.Status != "done" || got.ThreadTitle != "Worker Two" || got.Summary != "finished tests" {
		t.Fatalf("w2 report card = %+v", got)
	}

	// Live thread state moves w1 from working to done: the next read reflects it.
	resp.Live["w1"] = rpc.Live{Thread: "w1", State: "done", Reply: "done too"}
	msgs, ok = b.transcriptMessages(resp, &p, &thread)
	if !ok {
		t.Fatal("transcriptMessages failed on second read")
	}
	card = nil
	for i := range msgs {
		for j := range msgs[i].Parts {
			if msgs[i].Parts[j].Type == "progress_card" && msgs[i].Parts[j].BatchID == "b1" {
				card = &msgs[i].Parts[j]
			}
		}
	}
	if card == nil {
		t.Fatal("progress card b1 missing after live update")
	}
	for _, item := range card.Items {
		if item.ThreadID == "w1" && item.Status != "done" {
			t.Fatalf("w1 status after update = %q, want done", item.Status)
		}
	}
	if card.DoneCount != 2 {
		t.Fatalf("doneCount after update = %d, want 2", card.DoneCount)
	}
}

func TestRPCBridgeSendMessageStartsLeadAndRevivesEndedThread(t *testing.T) {
	t.Run("starts main chat when absent", func(t *testing.T) {
		var (
			mu   sync.Mutex
			seen []rpc.Request
		)
		daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q rpc.Request
			_ = json.NewDecoder(r.Body).Decode(&q)
			mu.Lock()
			seen = append(seen, q)
			mu.Unlock()
			var resp rpc.Response
			switch q.Op {
			case "snapshot":
				resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{ID: "p1", Name: "SuperIU", Root: "/tmp/none"}}}
			case "start":
				resp.ID = "lead-new"
				resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{
					ID: "p1", Name: "SuperIU", Root: "/tmp/none", PrimaryID: "lead-new",
					ProjectThreads: []projects.Thread{{ID: "lead-new", Agent: "claude"}},
				}}}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		}))
		defer daemon.Close()
		bridge, err := NewRPCBridge(daemon.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()

		res, err := bridge.SendMessage(context.Background(), SendMessageParams{
			ProjectID: "p1", Text: "拆解并派工", Model: "claude-opus-4-6",
		})
		if err != nil || !res.Ok {
			t.Fatalf("SendMessage = %+v, err=%v", res, err)
		}
		mu.Lock()
		defer mu.Unlock()
		started := false
		for _, q := range seen {
			if q.Op == "start" && q.Project == "p1" && q.Text == "拆解并派工" && q.Model == "claude-opus-4-6" {
				started = true
			}
			if q.Op == "send" {
				t.Fatalf("unexpected separate send after start: %+v", q)
			}
		}
		if !started {
			t.Fatalf("start op not issued: %+v", seen)
		}
	})

	t.Run("revives ended main chat and retries send", func(t *testing.T) {
		var (
			mu      sync.Mutex
			seen    []rpc.Request
			sendCnt int
		)
		daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q rpc.Request
			_ = json.NewDecoder(r.Body).Decode(&q)
			mu.Lock()
			seen = append(seen, q)
			mu.Unlock()
			var resp rpc.Response
			switch q.Op {
			case "snapshot":
				resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{
					ID: "p1", Name: "SuperIU", Root: "/tmp/none", PrimaryID: "lead1",
					ProjectThreads: []projects.Thread{{ID: "lead1", Agent: "claude"}},
				}}}
			case "send":
				mu.Lock()
				sendCnt++
				n := sendCnt
				mu.Unlock()
				if n == 1 {
					resp.Error = "thread ended"
				}
			case "revive":
				// ok
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		}))
		defer daemon.Close()
		bridge, err := NewRPCBridge(daemon.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()

		res, err := bridge.SendMessage(context.Background(), SendMessageParams{
			ProjectID: "p1", Text: "继续主对话任务",
		})
		if err != nil || !res.Ok {
			t.Fatalf("SendMessage = %+v, err=%v", res, err)
		}
		mu.Lock()
		defer mu.Unlock()
		var ops []string
		for _, q := range seen {
			if q.Op == "send" || q.Op == "revive" {
				ops = append(ops, q.Op)
			}
		}
		if strings.Join(ops, ",") != "send,revive,send" {
			t.Fatalf("ops = %v, want send,revive,send", ops)
		}
	})
}

func TestRPCBridgeAnswerInboxForwardsFreeTextToThread(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []rpc.Request
	)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q rpc.Request
		_ = json.NewDecoder(r.Body).Decode(&q)
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		var resp rpc.Response
		switch q.Op {
		case "snapshot":
			resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{
				ID: "p1", Name: "SuperIU", Root: "/tmp/none", PrimaryID: "lead1",
				ProjectThreads: []projects.Thread{
					{ID: "lead1", Agent: "claude"},
					{ID: "w1", Agent: "claude", Task: "worker"},
				},
			}}}
		case "answer":
			resp.Error = "question changed"
		case "send":
			// ok
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer daemon.Close()
	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	res, err := bridge.AnswerInbox(context.Background(), AnswerInboxParams{
		InboxID: "p1|w1|ask1", Text: "按方案二继续",
	})
	if err != nil || !res.Ok {
		t.Fatalf("AnswerInbox = %+v, err=%v", res, err)
	}
	mu.Lock()
	defer mu.Unlock()
	sawAnswer, sawSend := false, false
	for _, q := range seen {
		if q.Op == "answer" && q.Thread == "w1" && q.Text == "按方案二继续" {
			sawAnswer = true
		}
		if q.Op == "send" && q.Thread == "w1" && q.Text == "按方案二继续" {
			sawSend = true
		}
	}
	if !sawAnswer || !sawSend {
		t.Fatalf("expected answer then forwarded send, saw=%+v", seen)
	}
}

func TestMockBridgeProgressCardTracksInboxAnswer(t *testing.T) {
	m := NewMockBridge()
	evCh := make(chan PushEvent, 16)
	off, err := m.OnEvent(func(ev PushEvent) {
		select {
		case evCh <- ev:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer off()

	findStatus := func(msgs []ChatMessage, batchID, threadID string) (string, int) {
		t.Helper()
		for _, msg := range msgs {
			for _, part := range msg.Parts {
				if part.Type != "progress_card" || part.BatchID != batchID {
					continue
				}
				for _, item := range part.Items {
					if item.ThreadID == threadID {
						return item.Status, part.DoneCount
					}
				}
			}
		}
		t.Fatalf("progress card %s item %s not found", batchID, threadID)
		return "", 0
	}

	ctx := context.Background()
	msgs, err := m.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := findStatus(msgs.Messages, "b2", "t5"); status != "needs_input" {
		t.Fatalf("t5 initial status = %q, want needs_input", status)
	}
	if res, err := m.AnswerInbox(ctx, AnswerInboxParams{InboxID: "inbox-1", Text: "指数退避"}); err != nil || !res.Ok {
		t.Fatalf("AnswerInbox = %+v, err=%v", res, err)
	}
	msgs, err = m.GetMessages(ctx, GetMessagesParams{ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := findStatus(msgs.Messages, "b2", "t5"); status != "working" {
		t.Fatalf("t5 status after answer = %q, want working", status)
	}
	sawThreads, sawInbox := false, false
	deadline := time.After(2 * time.Second)
	for !(sawThreads && sawInbox) {
		select {
		case ev := <-evCh:
			if ev.Type == "threads" {
				sawThreads = true
			}
			if ev.Type == "inbox" {
				sawInbox = true
			}
		case <-deadline:
			t.Fatalf("expected inbox and threads events, threads=%v inbox=%v", sawThreads, sawInbox)
		}
	}
}

func TestRPCBridgeSendMessagePassesExplicitAgentAndModelToStart(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent string
		model string
	}{
		{name: "pi default model", agent: "pi", model: ""},
		{name: "codex explicit model", agent: "codex", model: "gpt-5-codex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu   sync.Mutex
				seen []rpc.Request
			)
			daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q rpc.Request
				_ = json.NewDecoder(r.Body).Decode(&q)
				mu.Lock()
				seen = append(seen, q)
				mu.Unlock()
				var resp rpc.Response
				switch q.Op {
				case "snapshot":
					resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{ID: "p1", Name: "SuperIU", Root: "/tmp/none"}}}
				case "start":
					resp.ID = "lead-new"
					resp.State = &projects.State{Active: "p1", Projects: []projects.Project{{
						ID: "p1", Name: "SuperIU", Root: "/tmp/none", PrimaryID: "lead-new",
						ProjectThreads: []projects.Thread{{ID: "lead-new", Agent: tc.agent, Model: tc.model}},
					}}}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(resp)
			}))
			defer daemon.Close()
			bridge, err := NewRPCBridge(daemon.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer bridge.Close()

			res, err := bridge.SendMessage(context.Background(), SendMessageParams{
				ProjectID: "p1", Text: "hello", Agent: tc.agent, Model: tc.model,
			})
			if err != nil || !res.Ok {
				t.Fatalf("SendMessage = %+v, err=%v", res, err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, q := range seen {
				if q.Op == "start" {
					if q.Agent != tc.agent {
						t.Fatalf("start Agent = %q, want %q", q.Agent, tc.agent)
					}
					if q.Model != tc.model {
						t.Fatalf("start Model = %q, want %q", q.Model, tc.model)
					}
					return
				}
			}
			t.Fatalf("start op not issued: %+v", seen)
		})
	}
}

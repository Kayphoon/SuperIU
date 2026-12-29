package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestMCPPermissionsAndACPToken(t *testing.T) {
	root := t.TempDir()
	seq := 0
	s := setup(t, Runner{
		Start: func(spec harness.Spec) (string, error) {
			seq++
			return fmt.Sprintf("pane-%s-%d", spec.Agent, seq), nil
		},
		Terminal: func(handle string) string { return "term-" + handle },
	})

	resp := s.call(rpc.Request{Op: "create", Name: "proj", Root: root})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	projID := resp.ID

	// Seed handwritten memory and digest.
	if err := s.store.Change(projID, func(p *projects.Project) error {
		p.Memory = "- user rule"
		p.Digest = "- digested fact"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Start main chat (claude) and worker (codex).
	mainResp := s.call(rpc.Request{Op: "start", Project: projID, Agent: "claude"})
	if mainResp.Error != "" {
		t.Fatal(mainResp.Error)
	}
	workerResp := s.call(rpc.Request{Op: "start", Project: projID, Title: "task", Agent: "codex", Text: "do work"})
	if workerResp.Error != "" {
		t.Fatal(workerResp.Error)
	}

	// Set an ACPToken on the worker as well to verify ACPToken identification.
	if err := s.store.Change(projID, func(p *projects.Project) error {
		return p.ChangeThread(workerResp.ID, func(th *projects.Thread) {
			th.ACPToken = "acp-worker-token"
		})
	}); err != nil {
		t.Fatal(err)
	}

	// Snapshot must scrub ACPToken.
	snap := s.snapshot()
	for _, p := range snap.State.Projects {
		p.EachThread(func(th *projects.Thread) {
			if th.ACPToken != "" {
				t.Fatalf("snapshot leaked ACPToken: %q", th.ACPToken)
			}
		})
	}

	// Main chat can read and write.
	mainTerm := "term-pane-claude-1"
	info := s.call(rpc.Request{Op: "mcpInfo", Terminal: mainTerm})
	if info.Error != "" || !info.CanWrite {
		t.Fatalf("main mcpInfo = %+v", info)
	}
	if r := s.call(rpc.Request{Op: "mcpAdd", Terminal: mainTerm, Text: "remembered by main"}); r.Error != "" {
		t.Fatalf("main mcpAdd error: %s", r.Error)
	}
	if r := s.call(rpc.Request{Op: "mcpEdit", Terminal: mainTerm, Old: "remembered by main", Text: "remembered v2"}); r.Error != "" {
		t.Fatalf("main mcpEdit error: %s", r.Error)
	}
	if r := s.call(rpc.Request{Op: "mcpEdit", Terminal: mainTerm, Old: "user rule", Text: "hacked"}); r.Error == "" {
		t.Fatal("expected error editing handwritten line")
	}

	readMain := s.call(rpc.Request{Op: "mcpRead", Terminal: mainTerm})
	if readMain.Error != "" || !readMain.CanWrite {
		t.Fatalf("main mcpRead = %+v", readMain)
	}
	if !slices.Equal(readMain.Handwritten, []string{"user rule"}) ||
		!slices.Equal(readMain.MemoryNotes, []string{"remembered v2"}) ||
		!slices.Equal(readMain.DigestLines, []string{"digested fact"}) {
		t.Fatalf("unexpected memory read: %+v", readMain)
	}

	// Worker identified by ACPToken is read-only.
	infoW := s.call(rpc.Request{Op: "mcpInfo", Terminal: "acp-worker-token"})
	if infoW.Error != "" || infoW.CanWrite {
		t.Fatalf("worker mcpInfo = %+v", infoW)
	}
	readW := s.call(rpc.Request{Op: "mcpRead", Terminal: "acp-worker-token"})
	if readW.Error != "" || readW.CanWrite || !slices.Equal(readW.MemoryNotes, []string{"remembered v2"}) {
		t.Fatalf("worker mcpRead = %+v", readW)
	}
	if r := s.call(rpc.Request{Op: "mcpAdd", Terminal: "acp-worker-token", Text: "nope"}); r.Error == "" || !strings.Contains(r.Error, "only read") {
		t.Fatalf("expected worker write rejection, got %+v", r)
	}
	if r := s.call(rpc.Request{Op: "mcpEdit", Terminal: "acp-worker-token", Old: "remembered v2", Text: "nope"}); r.Error == "" || !strings.Contains(r.Error, "only read") {
		t.Fatalf("expected worker edit rejection, got %+v", r)
	}

	// Assistant (Home) uses its own home memory.
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	homeProj, ok := s.store.Snapshot().Home()
	if !ok {
		t.Fatal("missing home project")
	}
	// Use a distinct terminal token via ACPToken for the assistant main chat.
	homeStart := s.call(rpc.Request{Op: "start", Project: homeProj.ID, Agent: "claude"})
	if homeStart.Error != "" {
		t.Fatal(homeStart.Error)
	}
	if err := s.store.Change(homeProj.ID, func(p *projects.Project) error {
		return p.ChangeThread(homeStart.ID, func(th *projects.Thread) {
			th.ACPToken = "acp-home-token"
		})
	}); err != nil {
		t.Fatal(err)
	}
	if r := s.call(rpc.Request{Op: "mcpAdd", Terminal: "acp-home-token", Text: "assistant memory"}); r.Error != "" {
		t.Fatalf("assistant mcpAdd error: %s", r.Error)
	}
	readHome := s.call(rpc.Request{Op: "mcpRead", Terminal: "acp-home-token"})
	if readHome.Error != "" || !readHome.CanWrite || !slices.Equal(readHome.MemoryNotes, []string{"assistant memory"}) {
		t.Fatalf("assistant mcpRead = %+v", readHome)
	}
	// Project memory was not polluted by assistant memory.
	readProj := s.call(rpc.Request{Op: "mcpRead", Terminal: mainTerm})
	if slices.Contains(readProj.MemoryNotes, "assistant memory") {
		t.Fatal("assistant memory leaked into project memory")
	}
}

func TestMCPSetsTidyDueAndACPTriggersTidy(t *testing.T) {
	root := t.TempDir()
	var msgCalls int
	s := setup(t, Runner{
		Start: func(spec harness.Spec) (string, error) {
			return "acp:acp-sess-99", nil
		},
		Token: func(handle string) string {
			return "tok-acp-99"
		},
		Send: func(handle, text string) error { return nil },
		Messages: func(r, agent, handle, session, after string) (harness.Page, error) {
			msgCalls++
			return harness.Page{
				Messages: []harness.Message{
					{ID: "1", Role: "user", Text: "请记住用 Go 1.24"},
					{ID: "2", Role: "assistant", Text: "好的，已记住。"},
				},
			}, nil
		},
	})

	resp := s.call(rpc.Request{Op: "create", Name: "acp-proj", Root: root})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	projID := resp.ID

	start := s.call(rpc.Request{Op: "start", Project: projID, Agent: "agy-acp", Text: "hello"})
	if start.Error != "" {
		t.Fatal(start.Error)
	}
	// Reset TidyDue to test send, turn completion, mcpAdd, and mcpEdit individually.
	setDueZero := func() {
		if err := s.store.Change(projID, func(p *projects.Project) error {
			p.TidyDue = 0
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. User message to ACP main chat sets TidyDue.
	setDueZero()
	if r := s.call(rpc.Request{Op: "send", Project: projID, Thread: start.ID, Text: "follow up"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if p := s.project(projID); p.TidyDue == 0 {
		t.Fatal("user send to ACP main chat did not set TidyDue")
	}

	// 2. ACP main chat turn completion (working -> idle) sets TidyDue.
	setDueZero()
	all := map[string]news{
		start.ID: {prev: "working", state: "idle"},
	}
	s.advance(s.store.Snapshot(), all, 123456789)
	if p := s.project(projID); p.TidyDue == 0 {
		t.Fatal("ACP main chat result did not set TidyDue")
	}

	// 3. mcpAdd and mcpEdit set TidyDue.
	setDueZero()
	if r := s.call(rpc.Request{Op: "mcpAdd", Terminal: "tok-acp-99", Text: "acp note"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if p := s.project(projID); p.TidyDue == 0 {
		t.Fatal("mcpAdd did not set TidyDue")
	}
	setDueZero()
	if r := s.call(rpc.Request{Op: "mcpEdit", Terminal: "tok-acp-99", Old: "acp note", Text: "acp note v2"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if p := s.project(projID); p.TidyDue == 0 {
		t.Fatal("mcpEdit did not set TidyDue")
	}

	// 4. tidyPrompt reads ACP conversation log via Runner.Messages.
	prompt, _ := s.tidyPrompt(s.project(projID))
	if msgCalls == 0 || !strings.Contains(prompt, "请记住用 Go 1.24") || !strings.Contains(prompt, "好的，已记住。") {
		t.Fatalf("tidyPrompt did not include ACP conversation messages (calls=%d):\n%s", msgCalls, prompt)
	}
}

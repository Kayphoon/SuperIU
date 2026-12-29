package server

import (
	"context"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// superiud may only be replaced while nothing runs, and nothing may start
// between that answer and the restart.
func TestQuiesce(t *testing.T) {
	s, f, p := liveServer(t)
	id := s.startForTest(t, p, "codex", "")
	f.set("pane-codex", harness.Observation{Program: "working", ProgramAt: 1}, "")
	ctx, stop := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { s.Run(ctx); close(ran) }()
	defer func() { stop(); <-ran; s.Wait() }()

	if _, ok := s.Quiesce(); ok {
		t.Fatal("quiet while a thread works")
	}
	if out := s.admit(rpc.Request{Op: "remember", Project: p, Text: "a"}); out.Error != "" {
		t.Fatal("a refused update left writes shut:", out.Error)
	}

	// A terminal keeps its dialog across a restart.
	f.set("pane-codex", harness.Observation{Program: "blocked"}, choice)
	release, ok := s.Quiesce()
	if !ok {
		t.Fatal("not quiet while the user is asked")
	}
	if _, ok := s.Quiesce(); ok {
		t.Fatal("two updates at once")
	}
	if out := s.admit(rpc.Request{Op: "remember", Project: p, Text: "b"}); out.Error == "" {
		t.Fatal("a write got in during the replacement")
	}
	if out := s.admit(rpc.Request{Op: "snapshot"}); out.Error != "" || out.Live[id].State != "needs_you" {
		t.Fatal(out.Error, out.Live)
	}

	// What waits to be typed stays on disk for the new superiud.
	if err := s.enqueue(p, id, "later"); err != nil {
		t.Fatal(err)
	}
	f.set("pane-codex", harness.Observation{Program: "idle", ProgramAt: 2}, "› ")
	if !s.lookAgain(3) {
		t.Fatal("no sweep")
	}
	if f.history() != "" || len(s.thread(id).Queue) != 1 {
		t.Fatal("typed during the replacement:", f.history())
	}
	release()
	if !s.lookAgain(3) {
		t.Fatal("no sweep")
	}
	s.background.Wait()
	if f.history() != "pane-codex:later" {
		t.Fatal("not delivered after release:", f.history())
	}
}

// An ACP session ends with superiud, so a request it waits on would be lost.
func TestQuiesceKeepsACPRequest(t *testing.T) {
	s, f, p := liveServer(t)
	s.startForTest(t, p, "agy-acp", "")
	f.set("pane-agy-acp", harness.Observation{Ask: &harness.Ask{}}, "")
	ctx, stop := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { s.Run(ctx); close(ran) }()
	defer func() { stop(); <-ran; s.Wait() }()
	if _, ok := s.Quiesce(); ok {
		t.Fatal("quiet while ACP waits for the user")
	}
}

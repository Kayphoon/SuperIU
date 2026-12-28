package server

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func setup(t *testing.T, run Runner) *Server {
	t.Helper()
	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(store, run)
}

func TestOperations(t *testing.T) {
	root := t.TempDir()
	var calls []string
	s := setup(t, Runner{
		Start: func(spec harness.Spec) (string, error) {
			if spec.Root != root {
				t.Fatal(spec)
			}
			calls = append(calls, spec.Agent)
			return "secret-" + spec.Agent, nil
		},
		Send: func(h, text string) error {
			calls = append(calls, h+":"+text)
			if text == "first" {
				return errors.New(h)
			}
			return nil
		},
		Key:    func(h string, k ...string) error { calls = append(calls, h+":"+k[0]); return nil },
		Screen: func(h string) (string, error) { calls = append(calls, h); return "screen", nil },
		Messages: func(r, a, h, _, _ string) (harness.Page, error) {
			if a == "codex" { // read for the hand-over to the next main chat
				return harness.Page{}, errors.New(h)
			}
			if r != root || a != "pi" || h != "secret-pi" {
				t.Fatal(r, a, h)
			}
			calls = append(calls, h)
			return harness.Page{}, errors.New(h)
		},
	})
	call := func(q rpc.Request, fail bool) rpc.Response {
		t.Helper()
		out := s.call(q)
		data, _ := json.Marshal(out)
		if strings.Contains(string(data), "secret-") || (out.Error != "") != fail {
			t.Fatalf("%s: %s", q.Op, data)
		}
		return out
	}
	p := call(rpc.Request{Op: "create", Name: "A", Root: root}, false).ID
	other := call(rpc.Request{Op: "create", Name: "B", Root: t.TempDir()}, false).ID
	call(rpc.Request{Op: "update", Project: p, Name: "renamed", Instructions: "i", Memory: "m"}, false)
	f := call(rpc.Request{Op: "addFeature", Project: p, Title: "feature"}, false).ID
	call(rpc.Request{Op: "updateFeature", Project: p, Feature: f, Title: "F"}, false)
	call(rpc.Request{Op: "updateFeature", Project: p, Feature: f, Title: "late"}, true)
	call(rpc.Request{Op: "setStatus", Project: p, Feature: f, Status: "doing"}, false)
	call(rpc.Request{Op: "start", Project: other, Feature: f, Agent: "pi"}, true)
	call(rpc.Request{Op: "start", Project: p, Agent: "sh"}, true)
	primary := call(rpc.Request{Op: "start", Project: p, Agent: "codex"}, false).ID
	out := call(rpc.Request{Op: "start", Project: p, Feature: f, Agent: "pi", Text: "first"}, false)
	thread := out.ID
	proj := out.State.Projects[0]
	if out.Protocol == 0 || primary == "" || thread == "" || proj.ProjectThreads[0].Pane != primary || proj.Features[0].Threads[0].Pane != thread || proj.PrimaryID != primary || proj.Memory != "m" || proj.Features[0].Status != "doing" {
		t.Fatal(proj)
	}
	queue := out.Live[thread].Queue
	if len(queue) != 1 || queue[0].Text != "first" || queue[0].State != "queued" {
		t.Fatal("first message not waiting for the input box", out.Live)
	}
	call(rpc.Request{Op: "discard", Project: p, Thread: thread, Item: "other"}, true)
	call(rpc.Request{Op: "discard", Project: p, Thread: thread, Item: queue[0].ID}, false)
	call(rpc.Request{Op: "setPrimary", Project: p, Thread: thread}, false)
	call(rpc.Request{Op: "send", Project: p, Thread: thread, Text: "next"}, false)
	call(rpc.Request{Op: "key", Project: p, Thread: primary, Key: "enter"}, false)
	if call(rpc.Request{Op: "screen", Project: p, Thread: thread}, false).Text != "screen" {
		t.Fatal("screen")
	}
	if call(rpc.Request{Op: "messages", Project: p, Thread: thread}, true).Error != "no unambiguous current session record" {
		t.Fatal("messages")
	}
	for _, op := range []string{"screen", "messages", "send", "key", "setPrimary"} {
		call(rpc.Request{Op: op, Project: other, Thread: thread}, true)
		call(rpc.Request{Op: op, Project: p, Thread: "secret-pi"}, true)
		call(rpc.Request{Op: op, Project: p, Thread: primary, Feature: f}, true)
	}
	call(rpc.Request{Op: "archive", Project: p, Archived: true}, false)
	for _, op := range []string{"update", "start", "addFeature", "updateFeature", "setStatus", "setPrimary", "send", "key", "answer", "hold", "remember"} {
		call(rpc.Request{Op: op, Project: p, Thread: thread, Feature: f, Agent: "pi", Name: "C", Title: "x", Status: "done"}, true)
	}
	call(rpc.Request{Op: "screen", Project: p, Thread: primary}, false)
	call(rpc.Request{Op: "archive", Project: p}, false)
	for i, c := range calls {
		calls[i], _, _ = strings.Cut(c, "\n")
	}
	if strings.Join(calls, ",") != "codex,pi,secret-pi:next,secret-codex:enter,secret-pi,secret-pi,secret-codex" {
		t.Fatal(calls)
	}
}

// Starting one thread blocks nothing else, and the same request starts once.
func TestConcurrentStart(t *testing.T) {
	var starts atomic.Int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	s := setup(t, Runner{
		Start: func(harness.Spec) (string, error) {
			starts.Add(1)
			entered <- struct{}{}
			<-release
			return "private", nil
		},
	})
	p, err := s.store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := rpc.Request{Op: "start", Project: p, Agent: "pi", Text: "once", RequestID: "r"}
	results := make(chan rpc.Response, 2)
	for range 2 {
		go func() { results <- s.once(q) }()
	}
	<-entered
	read := make(chan rpc.Response, 1)
	go func() { read <- s.once(rpc.Request{Op: "addFeature", Project: p, Title: "meanwhile", RequestID: "f"}) }()
	select {
	case out := <-read:
		id := out.State.Projects[0].ProjectThreads[0].ID
		if out.Error != "" || out.Live[id].State != "starting" {
			t.Fatal(out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a start blocks other writes")
	}
	close(release)
	a, b := <-results, <-results
	if a.ID == "" || a.Error != "" || a.ID != b.ID || starts.Load() != 1 || len(a.Live[a.ID].Queue) != 1 {
		t.Fatal(a, b)
	}
	// After a restart the thread is known from disk. Other writes are not.
	again := New(s.store, s.run)
	q.Retry, q.Cursor = true, a.Cursor
	if out := again.once(q); out.ID != a.ID || starts.Load() != 1 {
		t.Fatal(out)
	}
	if out := again.once(rpc.Request{Op: "send", Project: p, Thread: a.ID, Text: "x", RequestID: "s", Retry: true, Cursor: a.Cursor}); out.Error != "result unknown" {
		t.Fatal(out)
	}
	if out := again.once(rpc.Request{Op: "setStatus", Project: p, Feature: "f", RequestID: "t", Retry: true, Cursor: again.snapshot().Cursor}); out.Error == "result unknown" {
		t.Fatal("a request that never arrived was not carried out")
	}
}

func TestHTTP(t *testing.T) {
	s := setup(t, Runner{})
	for _, tc := range []struct {
		method, media, body string
		origin              bool
		status              int
	}{
		{"GET", "application/json", "{}", false, 405},
		{"POST", "application/json", "{}", true, 403},
		{"POST", "text/plain", "{}", false, 415},
		{"POST", "application/json", "{}{}", false, 400},
		{"POST", "application/json", "null", false, 400},
		{"POST", "application/json; charset=utf-8", `{"Op":"exec"}`, false, 200},
	} {
		r := httptest.NewRequest(tc.method, rpc.Endpoint, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		if tc.origin {
			r.Header.Set("Origin", "")
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.status || (w.Code == 200 && !strings.Contains(w.Body.String(), "unknown operation")) {
			t.Fatal(tc, w.Code, w.Body)
		}
	}
}

func TestDirs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	for _, name := range []string{"visible/nested", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", alias} {
		out := directories(path)
		if out.Root != root || len(out.Dirs) != 1 || out.Dirs[0] != filepath.Join(root, "visible") {
			t.Fatal(out)
		}
	}
}

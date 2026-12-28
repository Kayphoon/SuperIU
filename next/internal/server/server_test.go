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

	"github.com/Kayphoon/SuperIU/next/internal/harness"
	"github.com/Kayphoon/SuperIU/next/internal/projects"
	"github.com/Kayphoon/SuperIU/next/internal/rpc"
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
		Start: func(r, agent string) (string, error) {
			if r != root {
				t.Fatal(r)
			}
			calls = append(calls, agent)
			return "secret-" + agent, nil
		},
		Send: func(h, text string) error {
			calls = append(calls, h+":"+text)
			if text == "first" {
				return errors.New(h)
			}
			return nil
		},
		Key:    func(h, k string) error { calls = append(calls, h+":"+k); return nil },
		Screen: func(h string) (string, error) { calls = append(calls, h); return "screen", nil },
		Messages: func(r, a, h string) ([]harness.Message, error) {
			if r != root || a != "pi" || h != "secret-pi" {
				t.Fatal(r, a, h)
			}
			calls = append(calls, h)
			return nil, errors.New(h)
		},
	})
	rev := s.call(rpc.Request{Op: "snapshot"}).Revision
	if rev == "" {
		t.Fatal("missing revision")
	}
	call := func(q rpc.Request, fail bool) rpc.Response {
		t.Helper()
		if q.Op != "send" && q.Op != "key" {
			q.Revision = rev
		}
		out := s.call(q)
		data, _ := json.Marshal(out)
		if strings.Contains(string(data), "secret-") || (out.Error != "") != fail {
			t.Fatalf("%s: %s", q.Op, data)
		}
		if out.State != nil {
			rev = out.Revision
		}
		return out
	}
	p := call(rpc.Request{Op: "create", Name: "A", Root: root}, false).ID
	other := call(rpc.Request{Op: "create", Name: "B", Root: t.TempDir()}, false).ID
	before := rev
	if out := call(rpc.Request{Op: "select", Project: p}, false); out.State.Active != other || rev != before {
		t.Fatal("global selection changed")
	}
	call(rpc.Request{Op: "update", Project: p, Name: "renamed", Instructions: "i", Memory: "m"}, false)
	f := call(rpc.Request{Op: "addFeature", Project: p, Title: "feature"}, false).ID
	call(rpc.Request{Op: "updateFeature", Project: p, Feature: f, Title: "F", Status: "doing"}, false)
	call(rpc.Request{Op: "start", Project: other, Feature: f, Agent: "pi"}, true)
	call(rpc.Request{Op: "start", Project: p, Agent: "sh"}, true)
	primary := call(rpc.Request{Op: "start", Project: p, Agent: "codex"}, false).ID
	out := call(rpc.Request{Op: "start", Project: p, Feature: f, Agent: "pi", Text: "first"}, true)
	thread := out.ID
	proj := out.State.Projects[0]
	if primary == "" || thread == "" || proj.ProjectThreads[0].Pane != primary || proj.Features[0].Threads[0].Pane != thread || proj.PrimaryID != primary || proj.Memory != "m" || proj.Features[0].Status != "doing" {
		t.Fatal(proj)
	}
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
	for _, op := range []string{"update", "start", "addFeature", "updateFeature", "setPrimary", "send", "key"} {
		call(rpc.Request{Op: op, Project: p, Thread: thread, Feature: f, Agent: "pi", Name: "C", Title: "x", Status: "done"}, true)
	}
	call(rpc.Request{Op: "screen", Project: p, Thread: primary}, false)
	call(rpc.Request{Op: "archive", Project: p}, false)
	if strings.Join(calls, ",") != "codex,pi,secret-pi:first,secret-pi:next,secret-codex:enter,secret-pi,secret-pi,secret-codex" {
		t.Fatal(calls)
	}
}

func TestConcurrentStart(t *testing.T) {
	var starts, sends atomic.Int32
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	s := setup(t, Runner{
		Start: func(_, _ string) (string, error) {
			starts.Add(1)
			entered <- struct{}{}
			<-release
			return "private", nil
		},
		Send: func(_, _ string) error { sends.Add(1); return nil },
	})
	p, err := s.store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := rpc.Request{Op: "start", Project: p, Agent: "pi", Text: "once"}
	conflict := s.call(q)
	if conflict.Error == "" || conflict.Revision == "" || conflict.State == nil {
		t.Fatal(conflict)
	}
	q.Revision = conflict.Revision
	results := make(chan rpc.Response, 2)
	for range 2 {
		go func() { results <- s.call(q) }()
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("start stalled")
	}
	read := make(chan rpc.Response, 1)
	go func() { read <- s.call(rpc.Request{Op: "snapshot"}) }()
	select {
	case out := <-read:
		if out.Revision != q.Revision {
			t.Error("uncommitted state visible")
		}
	case <-time.After(time.Second):
		t.Error("snapshot blocked by start")
	}
	close(release)
	a, b := <-results, <-results
	if a.Error != "" {
		a, b = b, a
	}
	if a.ID == "" || a.Error != "" || b.Error == "" || b.Revision != a.Revision || b.Revision == q.Revision || b.State.Projects[0].ProjectThreads[0].Pane != a.ID || starts.Load() != 1 || sends.Load() != 1 {
		t.Fatal(a, b)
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

func TestFirstMessagePrecedesConcurrentInput(t *testing.T) {
	first := make(chan struct{})
	release := make(chan struct{})
	s := setup(t, Runner{
		Start: func(string, string) (string, error) { return "private", nil },
		Send: func(_, text string) error {
			if text == "first" {
				close(first)
				<-release
			}
			return nil
		},
	})
	p, err := s.store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rev := s.call(rpc.Request{Op: "snapshot"}).Revision
	started := make(chan rpc.Response, 1)
	go func() {
		started <- s.call(rpc.Request{Op: "start", Project: p, Revision: rev, Agent: "pi", Text: "first"})
	}()
	select {
	case <-first:
	case <-time.After(2 * time.Second):
		t.Fatal("first send stalled")
	}
	snap := s.call(rpc.Request{Op: "snapshot"})
	id := snap.State.Projects[0].PrimaryID
	if id == "" {
		close(release)
		t.Fatal("thread not saved before delivery")
	}
	next := make(chan rpc.Response, 1)
	go func() {
		next <- s.call(rpc.Request{Op: "send", Project: p, Thread: id, Text: "next"})
	}()
	select {
	case <-next:
		close(release)
		t.Fatal("second input overtook first delivery")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if a, b := <-started, <-next; a.ID != id || a.Error != "" || b.Error != "" {
		t.Fatal(a, b)
	}
}

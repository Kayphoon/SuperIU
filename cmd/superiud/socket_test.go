package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func launch(t *testing.T, dir string, runner server.Runner) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, dir, runner); close(done) }()
	stop := func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("shutdown timeout")
		}
	}
	t.Cleanup(stop)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatal(err)
		default:
		}
		if conn, err := dial(dir); err == nil {
			conn.Close()
			return stop
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("daemon did not start")
	return nil
}

func local(t *testing.T, dir string, q rpc.Request) rpc.Response {
	t.Helper()
	data, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := request(dir, bytes.NewReader(data), &b); err != nil {
		t.Fatal(err)
	}
	var out rpc.Response
	if err := json.Unmarshal(b.Bytes(), &out); err != nil || out.Error != "" {
		t.Fatal(err, b.String())
	}
	return out
}

func activeProject(t *testing.T, state *projects.State) projects.Project {
	t.Helper()
	if state != nil {
		for _, p := range state.Projects {
			if p.ID == state.Active && !p.Home {
				return p
			}
		}
	}
	t.Fatalf("missing active project: %+v", state)
	return projects.Project{}
}

func TestSocketAndBridge(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("SUPERIU_HOME", "")
	if dir, err := home(); err != nil || dir != filepath.Join(base, ".local/share/superiu-next") {
		t.Fatal(dir, err)
	}
	dir := filepath.Join(base, "dev")
	t.Setenv("SUPERIU_HOME", dir)
	if got, err := home(); err != nil || got != dir {
		t.Fatal(got, err)
	}
	stop := launch(t, dir, server.Runner{})
	for path, mode := range map[string]os.FileMode{dir: 0700, socket(dir).Name: 0600, filepath.Join(dir, "projects.json"): 0600} {
		if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != mode {
			t.Fatal(path, info, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := serve(ctx, dir, server.Runner{}); err == nil {
		t.Fatal("second instance accepted")
	}
	snap := local(t, dir, rpc.Request{Op: "snapshot"})
	assistant, ok := snap.State.Home()
	if !ok || len(snap.State.Projects) != 1 || snap.State.Active != "" || assistant.Root != filepath.Join(dir, "assistant") {
		t.Fatalf("unexpected initial state: %+v", snap.State)
	}
	if err := privateDir(assistant.Root); err != nil {
		t.Fatal(err)
	}
	var input, output bytes.Buffer
	for range 2 {
		req, err := http.NewRequest("POST", "http://localhost/v1/rpc", strings.NewReader(`{"Op":"snapshot"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if err := req.Write(&input); err != nil {
			t.Fatal(err)
		}
	}
	if err := bridge(dir, &input, &output); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(&output)
	for range 2 {
		resp, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		var got rpc.Response
		if err != nil || resp.Proto != "HTTP/1.1" || resp.StatusCode != 200 || json.Unmarshal(data, &got) != nil || got.Revision != snap.Revision {
			t.Fatal(err, resp, string(data))
		}
	}
	stop()
	if _, err := os.Lstat(socket(dir).Name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("socket not cleaned", err)
	}
}

func TestStaleSocket(t *testing.T) {
	dir := t.TempDir()
	addr := socket(dir)
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	defer ln.Close()
	if _, err := listen(addr); err == nil {
		t.Fatal("replaced active listener")
	}
	ln.Close()
	fresh, err := listen(addr)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Close()
	if err := os.WriteFile(addr.Name, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := listen(addr); err == nil {
		t.Fatal("replaced regular file")
	}
	if data, err := os.ReadFile(addr.Name); err != nil || string(data) != "keep" {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(dir); err == nil {
		t.Fatal("accepted public directory")
	}
}

func TestDisconnect(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	started, release := make(chan struct{}), make(chan struct{})
	stop := launch(t, dir, server.Runner{
		Start: func(harness.Spec) (string, error) { close(started); <-release; return "private", nil },
	})
	snap := local(t, dir, rpc.Request{Op: "snapshot"})
	p := local(t, dir, rpc.Request{Op: "create", Name: "p", Root: t.TempDir(), Revision: snap.Revision})
	conn, err := dial(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	data, _ := json.Marshal(rpc.Request{Op: "start", Project: p.ID, Agent: "pi", Text: "once", Revision: p.Revision})
	req, err := http.NewRequest("POST", "http://localhost/v1/rpc", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("start timeout")
	}
	conn.Close()
	close(release)
	stop()
	launch(t, dir, server.Runner{})
	out := local(t, dir, rpc.Request{Op: "snapshot"})
	proj := activeProject(t, out.State)
	if proj.ID != p.ID {
		t.Fatalf("started project %s, got %s", p.ID, proj.ID)
	}
	queue := out.Live[proj.PrimaryID].Queue
	if len(queue) != 1 || queue[0].Text != "once" || queue[0].State != "queued" || len(proj.ProjectThreads) != 1 || proj.PrimaryID == "" || proj.ProjectThreads[0].Pane != proj.PrimaryID {
		t.Fatal(queue, proj)
	}
}

func TestHookReport(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	var last atomic.Value
	launch(t, dir, server.Runner{
		Start:   func(harness.Spec) (string, error) { return "private", nil },
		Session: func(string) string { return "session-1" },
		Screen:  func(string) (string, error) { return "Do it?\n\n❯ 1. Yes\n  2. No", nil },
		Observe: func(h []string) ([]harness.Observation, error) { return make([]harness.Observation, len(h)), nil },
	})
	snap := local(t, dir, rpc.Request{Op: "snapshot"})
	p := local(t, dir, rpc.Request{Op: "create", Name: "p", Root: t.TempDir(), Revision: snap.Revision})
	id := local(t, dir, rpc.Request{Op: "start", Project: p.ID, Agent: "claude", Revision: p.Revision}).ID
	state := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			got := local(t, dir, rpc.Request{Op: "snapshot"}).Live[id].State
			if last.Store(got); got == want {
				return
			}
		}
		t.Fatalf("want %s, last %v", want, last.Load())
	}
	hook(dir, strings.NewReader(`{"session_id":"session-1","hook_event_name":"UserPromptSubmit"}`))
	state("working")
	hook(dir, strings.NewReader(`{"session_id":"session-1","hook_event_name":"Notification","notification_type":"idle_prompt"}`))
	hook(dir, strings.NewReader(`not json`))
	state("working")
	hook(dir, strings.NewReader(`{"session_id":"session-1","hook_event_name":"Notification","notification_type":"permission_prompt"}`))
	state("needs_you")
	// The hook must stay silent and harmless without a server.
	hook(filepath.Join(t.TempDir(), "gone"), strings.NewReader(`{"session_id":"x","hook_event_name":"Stop"}`))
	command, err := hookCommand("/a b/c'd")
	if err != nil || !strings.HasPrefix(command, `SUPERIU_HOME='/a b/c'\''d' '`) || !strings.HasSuffix(command, "'") {
		t.Fatal(command, err)
	}
}

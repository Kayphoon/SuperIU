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

	"github.com/Kayphoon/SuperIU/next/internal/rpc"
	"github.com/Kayphoon/SuperIU/next/internal/server"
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
	var count atomic.Int32
	stop := launch(t, dir, server.Runner{
		Start: func(root, agent string) (string, error) { close(started); <-release; return "private", nil },
		Send: func(h, text string) error {
			if h != "private" || text != "once" {
				t.Error("wrong first message")
			}
			count.Add(1)
			return nil
		},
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
	proj := out.State.Projects[0]
	if count.Load() != 1 || len(proj.ProjectThreads) != 1 || proj.PrimaryID == "" || proj.ProjectThreads[0].Pane != proj.PrimaryID {
		t.Fatal(count.Load(), proj)
	}
}

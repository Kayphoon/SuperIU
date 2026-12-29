package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// The terminal outlives superiud. Its input goes into a separate append-only
// file so that even a write made just before SIGKILL counts.
func reportServer(t *testing.T, dir string, stopAt func(string)) *Server {
	t.Helper()
	store, err := projects.Open(filepath.Join(dir, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRun{seen: map[string]harness.Observation{
		"pane-claude": idle,
		"pane-codex":  {Turn: harness.Turn{State: "done", At: 6, Reply: "找到了入口"}},
	}}
	run := f.runner()
	run.Send = func(handle, text string) error {
		stopAt("before-send")
		file, err := os.OpenFile(filepath.Join(dir, "terminal"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = file.WriteString(handle + ":" + text + "\n")
		if err = errors.Join(err, file.Close()); err != nil {
			return err
		}
		stopAt("after-send")
		return nil
	}
	return New(store, run)
}

func TestReportCrash(t *testing.T) {
	old := mergeMS
	mergeMS = 0
	defer func() { mergeMS = old }()
	if stage := os.Getenv("SUPERIU_TEST_REPORT_CRASH"); stage != "" {
		dir := os.Getenv("SUPERIU_TEST_REPORT_DIR")
		stopAt := func(point string) {
			if point == stage {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		}
		s := reportServer(t, dir, stopAt)
		id, err := s.store.Create("p", dir)
		if err != nil {
			t.Fatal(err)
		}
		s.startForTest(t, id, "claude", "")
		worker, _, err := s.store.AddThread(id, projects.NewThread{Title: "查入口", Thread: projects.Thread{
			Agent: "codex", Pane: "pane-codex", Busy: true, BusyAt: 5,
		}})
		if err != nil {
			t.Fatal(err)
		}
		if stage == "before-save" {
			// Kill inside the transaction, after collecting the result but
			// before the store gets to save the changed project.
			err = s.store.Change(id, func(p *projects.Project) error {
				step(p, map[string]news{worker.ID: {state: "done", turnEnd: 6, reply: "找到了入口"}}, 7)
				if len(p.Reports) != 1 {
					t.Fatal(p.Reports)
				}
				stopAt("before-save")
				return nil
			})
			t.Fatal("survived before-save", err)
		}
		s.sweep()
		stopAt("after-save")
		s.sweep()
		stopAt("queued")
		s.sweep()
		s.Wait()
		stopAt("acknowledged")
		t.Fatal("missed crash point", stage)
	}

	for _, stage := range []string{"before-save", "after-save", "queued", "before-send", "after-send", "acknowledged"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestReportCrash$")
			cmd.Env = append(os.Environ(), "SUPERIU_TEST_REPORT_CRASH="+stage, "SUPERIU_TEST_REPORT_DIR="+dir)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("expected SIGKILL, got %v\n%s", err, out)
			}

			s := reportServer(t, dir, func(string) {})
			p := s.store.Snapshot().Projects[0]
			q := s.thread(p.PrimaryID).Queue
			switch stage {
			case "before-save":
				if len(p.Reports) != 0 || !p.Features[0].Threads[0].Busy {
					t.Fatal(p)
				}
			case "after-save":
				if len(p.Reports) != 1 || p.Reports[0].Sent || len(q) != 0 {
					t.Fatal(p)
				}
			case "queued":
				if len(q) != 1 || q[0].State != "queued" {
					t.Fatal(q)
				}
			case "before-send", "after-send":
				if len(q) != 1 || q[0].State != "sending" {
					t.Fatal(q)
				}
			case "acknowledged":
				if len(p.Reports) != 1 || !p.Reports[0].Sent || len(q) != 0 {
					t.Fatal(p)
				}
			}
			read := func() string {
				b, err := os.ReadFile(filepath.Join(dir, "terminal"))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return string(b)
			}
			before := read()
			if (before != "") != (stage == "after-send" || stage == "acknowledged") {
				t.Fatal("unexpected terminal input at crash", before)
			}
			restart := func() {
				s.recoverQueues()
				for range 5 {
					s.sweep()
					s.Wait()
				}
			}
			restart()
			if stage == "before-send" || stage == "after-send" {
				waiting := s.snapshot().Live[p.PrimaryID].Queue
				if len(waiting) != 1 || waiting[0].State != "uncertain" || waiting[0].ID != q[0].ID || !strings.Contains(waiting[0].Text, "找到了入口") || read() != before {
					t.Fatal("did not wait for the user", waiting, read())
				}
				op := "resend"
				if stage == "after-send" {
					op = "discard"
				}
				if res := s.once(rpc.Request{Op: op, Project: p.ID, Thread: p.PrimaryID, Item: q[0].ID}); res.Error != "" {
					t.Fatal(res.Error)
				}
				s.sweep()
				s.Wait()
			}

			// Another restart must not bring back a decision or a delivery.
			s = reportServer(t, dir, func(string) {})
			restart()
			got := s.project(p.ID)
			if len(got.Reports) != 1 || !got.Reports[0].Sent || len(got.Reports[0].Items) != 1 || got.Loops != 1 || got.Features[0].Status != "review" || len(s.thread(p.PrimaryID).Queue) != 0 {
				t.Fatal(got)
			}
			if text := read(); !strings.HasPrefix(text, "pane-claude:"+reportHead+got.Reports[0].ID+"]") || strings.Count(text, reportHead) != 1 || strings.Count(text, "找到了入口") != 1 {
				t.Fatal("expected exactly one copy in the main chat", text)
			}
		})
	}
}

// A crash after hc accepted the relay but before the acknowledgement
// reached disk must neither lose the Ask nor type the relay a second time.
func TestTellCrash(t *testing.T) {
	q := rpc.Request{Op: "lead", Terminal: "t-pane-codex", Event: "tell", Item: "p", RequestID: "relay-request", Text: "请查入口"}
	if dir := os.Getenv("SUPERIU_TEST_TELL_DIR"); dir != "" {
		s := reportServer(t, dir, func(stage string) {
			if stage == "after-send" {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		})
		id, err := s.store.Create("p", dir)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.store.EnsureHome(); err != nil {
			t.Fatal(err)
		}
		home, _ := s.store.Snapshot().Home()
		s.startForTest(t, home.ID, "codex", "")
		s.startForTest(t, id, "claude", "")
		s.sweep()
		if out := s.once(q); out.Error != "" {
			t.Fatal(out.Error)
		}
		s.sweep()
		s.Wait()
		t.Fatal("relay was never sent")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestTellCrash$")
	cmd.Env = append(os.Environ(), "SUPERIU_TEST_TELL_DIR="+dir)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("expected SIGKILL, got %v\n%s", err, out)
	}
	s := reportServer(t, dir, func(string) {})
	s.recoverQueues()
	q.Retry = true
	if got := s.once(q); got.Error != "" {
		t.Fatal(got.Error)
	}
	for range 3 {
		s.sweep()
		s.Wait()
	}
	p := s.store.Snapshot().Projects[0]
	queue := s.thread(p.PrimaryID).Queue
	if len(p.Asks) != 1 || p.Asks[0].ID != q.RequestID || p.Asks[0].Done || len(queue) != 1 || queue[0].ID != q.RequestID || queue[0].State != "uncertain" {
		t.Fatal(p, queue)
	}
	b, err := os.ReadFile(filepath.Join(dir, "terminal"))
	if err != nil || strings.Count(string(b), relayText(p.Asks[0])) != 1 || strings.Count(string(b), "pane-claude:") != 1 {
		t.Fatal(err, string(b))
	}
}

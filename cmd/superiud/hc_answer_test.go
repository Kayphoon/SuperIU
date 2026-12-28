package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// Keep every key, including ones that moved a cursor without submitting.
// The third dialog changes independently. The fourth changes during a move.
const dialogs = `#!/usr/bin/python3
import os, tty
tty.setraw(0)
events = open('events', 'w', buffering=1)
q, cursor, text = 1, 0, b''

def draw():
    lines = ['Pick %d?' % q, '']
    for i, label in enumerate(['First', 'Second', 'Type something.']):
        lines.append(('%s %d. %s' % ('>' if cursor == i else ' ', i+1, label)))
    print('\033[2J\033[H' + '\r\n'.join(lines) + '\033]7501;state=blocked\033\\', end='', flush=True)

draw()
while True:
    c = os.read(0, 1)
    if not c:
        break
    if c == b'\033':
        seq = os.read(0, 1) + os.read(0, 1)
        if seq == b'[2':
            assert os.read(0, 3) in (b'00~', b'01~')
            continue
        assert seq in (b'[A', b'[B', b'OA', b'OB'), seq
        down = seq.endswith(b'B')
        print(q, 'down' if down else 'up', file=events)
        cursor += 1 if down else -1
        if q not in (3, 4):
            draw()
            continue
    elif c in (b'\r', b'\n'):
        print(q, 'submit', cursor+1, text.decode() or '-', file=events)
    else:
        text += c
        continue
    q, cursor, text = q+1, 0, b''
    draw()
`

func TestHCAnswer(t *testing.T) {
	h := newHCTest(t)
	if err := os.WriteFile(filepath.Join(h.bin, "claude"), []byte(dialogs), 0700); err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(h.root, "events")
	defer func() {
		if t.Failed() {
			log, err := os.ReadFile(events)
			t.Logf("terminal keys: %s (%v)", log, err)
		}
	}()
	project := h.call(rpc.Request{Op: "create", Name: "p", Root: h.root}).ID
	start := h.call(rpc.Request{Op: "start", Project: project, Agent: "claude"})
	if start.Error != "" {
		t.Fatal(start.Error)
	}
	question := func(want string) rpc.Request {
		t.Helper()
		q := rpc.Request{Op: "answer", Project: project, Thread: start.ID}
		h.wait(want, func(_ projects.Project, live map[string]rpc.Live) bool {
			v := live[start.ID]
			if v.State != "needs_you" || v.Ask == nil || v.Ask.Question != want {
				return false
			}
			if len(v.Ask.Options) != 3 || v.Ask.Options[1].Label != "Second" || !v.Ask.Options[2].Write {
				t.Fatalf("%+v", v.Ask)
			}
			q.Item = v.Ask.ID
			return true
		})
		return q
	}

	// Two clicks have different request IDs. Only one may submit.
	q := question("Pick 1?")
	q.Choice = "1"
	type result struct {
		out rpc.Response
		err error
	}
	results := make(chan result, 2)
	for _, id := range []string{"one", "two"} {
		go func(q rpc.Request) {
			q.RequestID = id
			var r result
			r.err = post(h.dir, q, &r.out, 30*time.Second)
			results <- r
		}(q)
	}
	sent := 0
	for range 2 {
		r := <-results
		switch {
		case r.err != nil:
			t.Fatal(r.err)
		case r.out.Error == "" && r.out.Delivery == "sent":
			sent++
		case r.out.Error != "question already answered" && r.out.Error != "question changed":
			t.Fatalf("double click: %+v", r.out)
		}
	}
	if sent != 1 {
		t.Fatalf("%d submissions", sent)
	}

	q = question("Pick 2?")
	q.Text = "我自己写"
	if out := h.call(q); out.Error != "" || out.Delivery != "sent" {
		t.Fatalf("write-in: %+v", out)
	}

	stale := question("Pick 3?")
	stale.Choice = "1"
	if out := h.call(rpc.Request{Op: "key", Project: project, Thread: start.ID, Key: "up"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	q = question("Pick 4?")
	if out := h.call(stale); out.Error != "question changed" {
		t.Fatalf("stale question: %+v", out)
	}
	q.Text = "不要发给下一题"
	if out := h.call(q); out.Error != "question changed" {
		t.Fatalf("changed during move: %+v", out)
	}
	question("Pick 5?")
	got, err := os.ReadFile(events)
	if err != nil {
		t.Fatal(err)
	}
	const want = "1 down\n1 submit 2 -\n2 down\n2 down\n2 submit 3 我自己写\n3 up\n4 down\n"
	if string(got) != want {
		t.Fatalf("terminal received %q, want %q", got, want)
	}
}

package server

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

var errStop = errors.New("some threads did not stop")

// answerWait is how long a dialog gets to follow a key.
var answerWait = 3 * time.Second

// answer picks an option of the choice on screen. The screen is read again
// before each key, so an answer never goes to another question.
func (s *Server) answer(t projects.Thread, q rpc.Request) rpc.Response {
	fail := func(text string) rpc.Response {
		s.live.poke()
		return rpc.Response{Error: text}
	}
	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	s.live.mu.Lock()
	r := s.live.record(t.ID)
	repeated := r.answered == q.Item && time.Now().UnixMilli()-r.answeredAt < 5000
	s.live.mu.Unlock()
	if repeated {
		return fail("question already answered")
	}
	if t.Agent == "agy-acp" && s.run.Answer != nil {
		if err := s.run.Answer(t.Pane, q.Item, q.Choice, q.Text); err != nil {
			return fail(err.Error())
		}
		s.live.mu.Lock()
		r = s.live.record(t.ID)
		r.answered, r.answeredAt = q.Item, time.Now().UnixMilli()
		r.sent, r.screenAt = true, 0
		s.live.mu.Unlock()
		s.live.poke()
		return rpc.Response{Delivery: "sent"}
	}
	read := func() *harness.Ask {
		text, err := s.run.Screen(t.Pane)
		if err != nil {
			return nil
		}
		ask, _ := harness.ReadScreen(text)
		if ask == nil || ask.ID != q.Item || q.Item == "" {
			return nil
		}
		return ask
	}
	ask := read()
	if ask == nil {
		return fail("question changed")
	}
	want, err := strconv.Atoi(q.Choice)
	own := strings.TrimSpace(q.Text)
	if own != "" {
		want, err = -1, nil
		for i, o := range ask.Options {
			if o.Write {
				want = i
			}
		}
	}
	if err != nil || want < 0 || want >= len(ask.Options) || ask.Options[want].Write && own == "" {
		return fail("invalid choice")
	}
	for ask.Cursor != want {
		key, next := "down", ask.Cursor+1
		if want < ask.Cursor {
			key, next = "up", ask.Cursor-1
		}
		if s.run.Key(t.Pane, key) != nil {
			return fail("answer failed")
		}
		deadline := time.Now().Add(answerWait)
		for {
			if ask = read(); ask == nil {
				return fail("question changed")
			}
			if ask.Cursor == next {
				break
			}
			if time.Now().After(deadline) {
				return fail("answer failed")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	s.live.mu.Lock()
	r = s.live.record(t.ID)
	r.answered, r.answeredAt = q.Item, time.Now().UnixMilli()
	s.live.mu.Unlock()
	if own != "" {
		err = s.run.Write(t.Pane, own)
	} else {
		err = s.run.Key(t.Pane, "enter")
	}
	if err != nil {
		return fail("answer unconfirmed")
	}
	// Give the dialog time to close, so that the next look does not show it.
	for deadline := time.Now().Add(answerWait); read() != nil && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	s.live.mu.Lock()
	r = s.live.record(t.ID)
	r.sent, r.screenAt = true, 0
	if r.hook == "ask" {
		r.hook = ""
	}
	s.live.mu.Unlock()
	s.live.poke()
	return rpc.Response{Delivery: "sent"}
}

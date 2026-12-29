package server

import (
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
)

func TestQueuedRelayPreview(t *testing.T) {
	s, _, project := liveServer(t)
	main := s.startForTest(t, project, "claude", "")
	a := projects.Ask{ID: "a", Text: "目标\n\n保留第二段"}
	b := projects.Ask{ID: "b", Text: "另一件事"}
	first := relayText(a) + "\n\n" + briefHead + "intro]\n项目说明"
	if err := s.store.Change(project, func(p *projects.Project) error {
		p.AddAsk(a)
		p.AddAsk(b)
		return p.ChangeThread(main, func(th *projects.Thread) {
			th.Briefs = []string{"intro"}
			th.Queue = []projects.Outgoing{
				{ID: a.ID, Text: first, State: "queued"},
				{ID: b.ID, Text: relayText(b), State: "uncertain"},
				{ID: "user", Text: relayText(a), State: "queued"},
			}
		})
	}); err != nil {
		t.Fatal(err)
	}
	out := s.snapshot()
	q := out.Live[main].Queue
	if len(q) != 3 || q[0].Text != a.Text || q[1].Text != b.Text || q[1].State != "uncertain" || q[2].Text != relayText(a) {
		t.Fatal(q)
	}
	if out.State.Projects[0].Asks[0].Text != "目标" || s.thread(main).Queue[0].Text != first {
		t.Fatal("preview changed the stored message or the Ask summary")
	}
}

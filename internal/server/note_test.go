package server

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func noteRequest(n rpc.Note) rpc.Request {
	return rpc.Request{Op: "note", Terminal: "t-pane-pi", Note: &n}
}

func noteDesk(t *testing.T) (*desk, string) {
	t.Helper()
	d := newDesk(t)
	if r := d.lead("pane-claude", rpc.Request{Event: "start", Title: "测试", Text: "检查", Agent: "pi", ReadOnly: true}); r.Error != "" {
		t.Fatal(r.Error)
	}
	d.show("pane-pi", idle)
	o := working
	o.Turn.Step = "parsed"
	o.Todos = []harness.Todo{{Text: "native", State: "working"}}
	d.show("pane-pi", o)
	return d, d.state().Features[0].Threads[0].ID
}

func TestNoteProgress(t *testing.T) {
	d, id := noteDesk(t)
	set := func(n rpc.Note) rpc.Live {
		t.Helper()
		before := d.s.snapshot().Cursor
		if out := d.s.once(noteRequest(n)); out.Error != "" {
			t.Fatal(out.Error)
		}
		after := d.s.snapshot()
		if before == after.Cursor {
			t.Fatal("watch not notified")
		}
		return after.Live[id]
	}
	v := set(rpc.Note{Steps: []string{" 一 ", "二", "三"}, Done: new(1)})
	want := []harness.Todo{{Text: "一", State: "done"}, {Text: "二", State: "working"}, {Text: "三", State: "pending"}}
	if v.Step != "parsed" || !reflect.DeepEqual(v.Todos, want) {
		t.Fatal(v)
	}
	v = set(rpc.Note{Line: new(" 验证 ")})
	if v.Step != "验证" || !reflect.DeepEqual(v.Todos, want) {
		t.Fatal(v)
	}
	v.Todos[0].Text = "changed"
	copy := d.s.thread(id)
	copy.Progress.Steps[0], copy.Progress.Line = "changed", "changed"
	if got := d.s.snapshot().Live[id]; got.Step != "验证" || got.Todos[0].Text != "一" {
		t.Fatal(got)
	}
	v = set(rpc.Note{Done: new(0)})
	if v.Step != "验证" || v.Todos[0].State != "working" {
		t.Fatal(v)
	}
	v = set(rpc.Note{Done: new(3)})
	if v.Todos[2].State != "done" {
		t.Fatal(v)
	}
	v = set(rpc.Note{Steps: []string{"新清单"}})
	if len(v.Todos) != 1 || v.Todos[0].State != "working" || v.Step != "验证" {
		t.Fatal(v)
	}
	for _, n := range []rpc.Note{{}, {Steps: []string{}}, {Steps: []string{"\t"}}, {Line: new("改"), Done: new(2)}, {Done: new(-1)}} {
		if r := d.s.once(noteRequest(n)); r.Error == "" {
			t.Fatalf("accepted %+v", n)
		}
	}
	if got := d.s.snapshot().Live[id]; !reflect.DeepEqual(got, v) {
		t.Fatal(got)
	}
	d.show("pane-pi", finished("结束"))
	if got := d.s.snapshot().Live[id]; got.Step != "验证" || got.Todos[0].State != "pending" {
		t.Fatal(got)
	}
	if err := d.s.enqueue(d.project, id, "下一轮"); err != nil {
		t.Fatal(err)
	}
	if d.s.thread(id).Progress == nil {
		t.Fatal("enqueue cleared progress")
	}
	d.s.settle()
	if d.s.thread(id).Progress != nil {
		t.Fatal("progress leaked into new turn")
	}
	d.show("pane-pi", harness.Observation{Turn: harness.Turn{State: "working", At: 5}, Todos: []harness.Todo{{Text: "native"}}})
	v = set(rpc.Note{Line: new("新一轮")})
	if v.Step != "新一轮" || len(v.Todos) != 1 || v.Todos[0].Text != "native" {
		t.Fatal(v)
	}
	v.Todos[0].Text = "changed"
	if d.s.snapshot().Live[id].Todos[0].Text != "native" {
		t.Fatal("parsed list shared")
	}
}

func TestNoteAuthorization(t *testing.T) {
	d, id := noteDesk(t)
	q := noteRequest(rpc.Note{Line: new("进度")})
	for _, terminal := range []string{"", "unknown", "t-pane-claude"} {
		bad := q
		bad.Terminal = terminal
		if d.s.once(bad).Error == "" {
			t.Fatal(terminal)
		}
	}
	bad := q
	bad.Thread = id
	if d.s.once(bad).Error == "" || d.s.once(noteRequest(rpc.Note{Done: new(0)})).Error == "" {
		t.Fatal("target or missing list accepted")
	}
	if d.s.thread(id).Progress != nil {
		t.Fatal("unauthorized write")
	}
	d.show("pane-pi", harness.Observation{Ended: true})
	if d.s.once(q).Error == "" {
		t.Fatal("ended terminal accepted")
	}
}

func TestNoteConcurrentPatch(t *testing.T) {
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	results := make(chan rpc.Response, 2)
	for _, n := range []rpc.Note{{Line: new("完成")}, {Done: new(2)}} {
		go func() { results <- d.s.once(noteRequest(n)) }()
	}
	for range 2 {
		if r := <-results; r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	v := d.s.snapshot().Live[id]
	if v.Step != "完成" || len(v.Todos) != 2 || v.Todos[1].State != "done" {
		t.Fatal(v)
	}
}

func TestDispatchBatchRestart(t *testing.T) {
	_, fake, _ := liveServer(t)
	d := &desk{T: t, f: fake, root: t.TempDir()}
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() {
		store, err := projects.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		d.s = New(store, d.f.runner())
	}
	open()
	var err error
	d.project, err = d.s.store.Create("batch", d.root)
	if err != nil {
		t.Fatal(err)
	}
	d.call(rpc.Request{Op: "start", Agent: "claude", Text: "派工"})
	d.show("pane-claude", idle)
	p := d.state()
	lead, _ := p.Thread(p.PrimaryID)
	if lead.Turn == "" {
		t.Fatal("no turn", lead)
	}
	start := func(request, agent string) {
		t.Helper()
		r := d.lead(lead.Pane, rpc.Request{Event: "start", RequestID: request, Agent: agent, ReadOnly: true, Title: request, Text: "检查"})
		if r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	start("one", "pi")
	d.show("pane-pi", idle)
	if r := d.s.once(noteRequest(rpc.Note{Line: new("进度"), Steps: []string{"检查"}, Done: new(1)})); r.Error != "" {
		t.Fatal(r.Error)
	}
	first := d.state().Features[0].Threads[0]
	open()
	start("one", "pi")
	start("two", "codex")
	p = d.state()
	if len(p.Features) != 2 || first.Batch == "" || first.Batch != p.Features[1].Threads[0].Batch {
		t.Fatal(p.Features)
	}
	snap := d.s.snapshot()
	v := snap.Live[first.ID]
	if v.Step != "进度" || len(v.Todos) != 1 || v.Todos[0].State != "done" {
		t.Fatal(v)
	}
	for _, project := range snap.State.Projects {
		project.EachThread(func(th *projects.Thread) {
			if th.Progress != nil || th.Turn != "" || th.ID == first.ID && th.Batch != first.Batch {
				t.Fatal(th)
			}
		})
	}
	d.call(rpc.Request{Op: "send", Thread: lead.ID, Text: "派工"})
	d.show(lead.Pane, idle)
	start("three", "agy")
	third := d.state().Features[2].Threads[0]
	if third.Batch == "" || third.Batch == first.Batch {
		t.Fatal(third.Batch)
	}
	// A prompt typed directly in a terminal also starts a separate batch.
	lead = d.s.thread(lead.ID)
	d.f.pages[lead.Pane] = []harness.Message{{Role: "user", ID: "session:10"}}
	batch := d.s.dispatchBatch(p, lead)
	if batch != third.Batch {
		t.Fatal("late record split a managed turn")
	}
	lead = d.s.thread(lead.ID)
	d.f.pages[lead.Pane] = append(d.f.pages[lead.Pane], harness.Message{Role: "assistant", ID: "session:11"})
	if batch != d.s.dispatchBatch(p, lead) || strings.Contains(batch, "session") {
		t.Fatal(batch)
	}
	d.f.pages[lead.Pane] = append(d.f.pages[lead.Pane], harness.Message{Role: "user", ID: "session:12"})
	newBatch := d.s.dispatchBatch(p, lead)
	if newBatch == "" || batch == newBatch {
		t.Fatal("terminal prompts grouped")
	}
	delete(d.f.pages, lead.Pane)
	open()
	if got := d.s.dispatchBatch(p, d.s.thread(lead.ID)); got != newBatch {
		t.Fatal("missing record after restart split a turn", got)
	}
	if got := d.s.dispatchBatch(p, projects.Thread{ID: "old"}); got != "" {
		t.Fatal("missing boundary must not group", got)
	}
}

func TestNoteBeforeSendReturns(t *testing.T) {
	d := newDesk(t)
	d.s.run.Send = func(pane, _ string) error {
		// Hold the acknowledgement until a worker update and a sweep have
		// both run, as a real terminal can do while reading its first prompt.
		r := d.s.once(noteRequest(rpc.Note{Line: new("开工"), Steps: []string{"验证"}}))
		if r.Error != "" {
			t.Error(r.Error)
		}
		d.f.set(pane, working, ">")
		d.s.sweep()
		return nil
	}
	id := d.call(rpc.Request{Op: "start", Agent: "pi", Title: "检查", Text: "开始", ReadOnly: true}).ID
	d.show("pane-pi", idle)
	if v := d.s.snapshot().Live[id]; v.Step != "开工" || len(v.Todos) != 1 || v.Todos[0].State != "working" {
		t.Fatal(v)
	}
}

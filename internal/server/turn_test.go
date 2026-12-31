package server

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func startBatchWorker(d *desk, title string) string {
	d.Helper()
	r := d.lead("pane-claude", rpc.Request{Event: "start", Title: title, Agent: "pi", ReadOnly: true, Text: "检查"})
	if r.Error != "" {
		d.Fatal(r.Error)
	}
	features := d.state().Features
	batch := features[len(features)-1].Threads[0].Batch
	if batch == "" {
		d.Fatal("missing batch")
	}
	return batch
}

func TestTurnStalePage(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	pages := d.f.pages
	pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:1", Text: "加上登录限流"}}
	first := startBatchWorker(d, "第一轮")
	d.show("pane-claude", finished("已派工"))
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "加上登录限流"}); r.Delivery != "sent" {
		t.Fatal(r.Delivery)
	}
	a := startBatchWorker(d, "第二轮甲")
	pages["pane-claude"] = append(pages["pane-claude"], harness.Message{Role: "user", ID: "session:2", Text: "加上登录限流"})
	b := startBatchWorker(d, "第二轮乙")
	if a == first || a != b {
		t.Fatalf("second turn split or reused old batch: first=%q a=%q b=%q", first, a, b)
	}
	pages["pane-claude"] = pages["pane-claude"][:1]
	if got := startBatchWorker(d, "旧页重现"); got != b {
		t.Fatal("older user record moved the boundary backwards")
	}
	pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:3", Text: "加上登录限流"}}
	if got := startBatchWorker(d, "终端同文新输入"); got == b {
		t.Fatal("direct terminal input did not start a new batch")
	}
}

func TestTurnQueuedWorker(t *testing.T) {
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Line: new("检查中"), Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	before := d.s.thread(id)
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	d.show("pane-pi", working)
	if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error != "" {
		t.Fatal(r.Error)
	}
	after := d.s.thread(id)
	if after.Turn != before.Turn || after.Progress == nil || after.Progress.Done != 1 || after.Progress.Line != "检查中" {
		t.Fatal("queued input replaced active progress", after)
	}
	d.show("pane-pi", finished("第一轮"))
	d.show("pane-pi", working)
	if next := d.s.thread(id); next.Turn == before.Turn || next.Progress != nil {
		t.Fatal("new turn inherited old checklist", next)
	}
	if r := d.s.once(noteRequest(rpc.Note{Done: new(2)})); r.Error == "" {
		t.Fatal("old steps still accepted")
	}
}

func TestTurnQueuedLead(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	d.show("pane-claude", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:1", Text: "派工"}}
	a := startBatchWorker(d, "甲")
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	d.f.pages["pane-claude"] = append(d.f.pages["pane-claude"], harness.Message{Role: "user", ID: "session:2", Text: "追加"})
	d.show("pane-claude", working)
	if b := startBatchWorker(d, "乙"); a != b {
		t.Fatalf("queued input split batch: %q != %q", a, b)
	}
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "再追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	page := append(d.f.pages["pane-claude"], harness.Message{Role: "user", ID: "session:3", Text: "再追加"})
	d.f.pages["pane-claude"] = page
	d.s = New(d.s.store, d.f.runner())
	if got := startBatchWorker(d, "丙"); got != a {
		t.Fatal("restart or multiple queued records split an active batch")
	}
	d.show("pane-claude", finished("第一轮"))
	delete(d.f.pages, "pane-claude")
	d.s = New(d.s.store, d.f.runner())
	d.show("pane-claude", working)
	next := startBatchWorker(d, "下一轮")
	if next == a {
		t.Fatal("a completed turn was reused after restart without a transcript")
	}
	for _, step := range []struct {
		size  int
		title string
	}{{1, "旧页"}, {2, "首条追加"}, {3, "第二条追加"}, {2, "追加页回退"}} {
		d.f.pages["pane-claude"] = page[:step.size]
		if got := startBatchWorker(d, step.title); got != next {
			t.Fatalf("%s split the new batch", step.title)
		}
	}
	d.f.pages["pane-claude"] = append(page, harness.Message{Role: "user", ID: "session:4", Text: "再追加"})
	if got := startBatchWorker(d, "直接输入"); got == next {
		t.Fatal("queued input masked a later terminal prompt")
	}
}

func TestTurnQueuedLeadBeforeAck(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	d.show("pane-claude", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:9:0"}}
	a := startBatchWorker(d, "甲")
	d.s.run.Send = func(_, _ string) error {
		d.f.pages["pane-claude"] = append(d.f.pages["pane-claude"], harness.Message{Role: "user", ID: "session:10:0"})
		if got := startBatchWorker(d, "乙"); got != a {
			t.Error("queued input visible before Send returned split the active batch")
		}
		return nil
	}
	d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"})
	if got := startBatchWorker(d, "丙"); got != a {
		t.Fatal("acknowledgement changed the active batch")
	}
}

func TestTurnQueuedBeforeAck(t *testing.T) {
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	before := d.s.thread(id)
	d.s.run.Messages = func(_, _, _, _, _ string) (harness.Page, error) {
		t.Error("sending must not synchronously read the page")
		return harness.Page{}, nil
	}
	d.s.run.Send = func(_, _ string) error {
		if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error != "" {
			t.Error(r.Error)
		}
		return nil
	}
	if err := d.s.enqueue(d.project, id, "追加"); err != nil {
		t.Fatal(err)
	}
	d.s.settle()
	d.s = New(d.s.store, d.f.runner())
	d.show("pane-pi", working)
	if got := d.s.thread(id); len(got.Queue) != 0 || got.Turn != before.Turn || got.Progress == nil || got.Progress.Done != 1 {
		t.Fatal("queue delivery lost the in-flight update", got)
	}
}

func TestTurnQueuedQuickRestart(t *testing.T) {
	for _, order := range []string{"queued first", "settling first"} {
		t.Run(order, func(t *testing.T) {
			testQueuedQuickRestart(t, order == "queued first")
		})
	}
}

func testQueuedQuickRestart(t *testing.T, queuedFirst bool) {
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	before := d.s.thread(id)
	queue := func() {
		if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Delivery != "queued" {
			t.Fatal(r.Delivery)
		}
	}
	if queuedFirst {
		queue()
	}
	// The next prompt starts before the UI's settling interval expires.
	end := finished("第一轮结束")
	d.f.set("pane-pi", end, ">")
	d.s.sweep()
	if !queuedFirst {
		queue()
	}
	if got := d.s.thread(id); got.Turn != before.Turn || got.Progress == nil {
		t.Fatal("cleared progress before next turn")
	}
	if queuedFirst {
		d.s = New(d.s.store, d.f.runner())
	}
	next := working
	next.Turn.At = end.Turn.At + 1
	d.show("pane-pi", next)
	if got := d.s.thread(id); got.Turn == before.Turn || got.Progress != nil || !got.Busy {
		t.Fatal("sweep did not start a fresh turn")
	}
	if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error == "" {
		t.Error("new turn advanced previous steps")
	}
	if r := d.s.once(noteRequest(rpc.Note{Line: new("第二轮")})); r.Error != "" {
		t.Fatal(r.Error)
	}
	if got := d.s.thread(id); got.Turn == before.Turn || got.Progress == nil || got.Progress.Line != "第二轮" || len(got.Progress.Steps) != 0 || got.Progress.Done != 0 {
		t.Fatal("queued input started with stale checklist")
	}
	d.show("pane-pi", finished("第二轮结果"))
	if reports := d.state().Reports; len(reports) != 1 || len(reports[0].Items) != 1 {
		t.Fatalf("missing or repeated result: %+v", reports)
	}
	d.later()
	if got := d.last(); !strings.HasPrefix(got, reportHead) || !strings.Contains(got, "第二轮结果") || !strings.Contains(got, "追加") {
		t.Fatal(got)
	}
}

func TestTurnResumedWithoutInput(t *testing.T) {
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"未完成"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	turn := d.s.thread(id).Turn
	end := finished("中间输出")
	d.f.set("pane-pi", end, ">")
	d.s.sweep()
	d.show("pane-pi", working) // same working timestamp, no new input
	d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"})
	if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error != "" || d.s.thread(id).Turn != turn {
		t.Fatal("provisional result outlived the resumed work", r.Error)
	}
}

func TestTurnQueuedCommandsBeforeSweep(t *testing.T) {
	d, id := noteDesk(t)
	lead := d.state().PrimaryID
	d.show("pane-claude", working)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	oldLead, oldWorker := d.s.thread(lead).Turn, d.s.thread(id).Turn
	for _, target := range []string{lead, id} {
		if r := d.call(rpc.Request{Op: "send", Thread: target, Text: "下一轮"}); r.Delivery != "queued" {
			t.Fatal(r.Delivery)
		}
	}
	d.show("pane-pi", finished("本轮完成"))
	d.show("pane-claude", finished("收到"))
	d.s = New(d.s.store, d.f.runner())
	if r := d.s.once(noteRequest(rpc.Note{Line: new("下一轮开工")})); r.Error != "" {
		t.Fatal(r.Error)
	}
	got := d.s.thread(id)
	if got.Turn == oldWorker || got.Progress == nil || len(got.Progress.Steps) != 0 {
		t.Error("early note inherited a previous turn")
	}
	a := startBatchWorker(d, "抢先派工")
	if a == oldLead {
		t.Error("early dispatch reused the completed batch")
	}
	d.f.set("pane-pi", working, ">")
	d.show("pane-claude", working)
	if next := d.s.thread(id); next.Progress == nil || next.Progress.Line != "下一轮开工" || next.Turn != got.Turn {
		t.Error("sweep lost the early note")
	}
	if a != startBatchWorker(d, "随后派工") {
		t.Error("sweep split the early batch")
	}
}

// settled is a thread whose first turn was seen to finish and saved as a
// provisional result, while its CLI still shows "working" for the settle window.
type settled struct {
	d           *desk
	role        string
	id, pane    string
	first, late string
	end         harness.Observation
	command     func() // what the task does before Send returns
	second      string // the turn that command used
	commands    int
}

func newSettled(t *testing.T, role string, finish bool) *settled {
	t.Helper()
	x := &settled{role: role}
	if role == "worker" {
		x.d, x.id = noteDesk(t)
		x.pane = "pane-pi"
		if r := x.d.s.once(noteRequest(rpc.Note{Steps: []string{"旧步骤"}})); r.Error != "" {
			t.Fatal(r.Error)
		}
		x.first = x.d.s.thread(x.id).Turn
	} else {
		x.d = newDesk(t)
		x.id, x.pane = x.d.state().PrimaryID, "pane-claude"
		x.d.show(x.pane, working)
		x.d.f.pages[x.pane] = []harness.Message{{Role: "user", ID: "session:1:0"}}
		x.first = startBatchWorker(x.d, "第一轮")
	}
	x.command = func() {
		x.commands++
		if role == "lead" {
			x.second = startBatchWorker(x.d, fmt.Sprintf("第二轮甲%d", x.commands))
			return
		}
		if r := x.d.s.once(noteRequest(rpc.Note{Line: new("第二轮"), Steps: []string{"新步骤"}})); r.Error != "" {
			t.Fatal(r.Error)
		}
		x.second = x.d.s.thread(x.id).Turn
	}
	x.end = finished("第一轮结束")
	if finish {
		x.finish(t)
	}
	return x
}

func (x *settled) finish(t *testing.T) {
	t.Helper()
	x.d.f.set(x.pane, x.end, ">")
	x.d.s.sweep()
	if x.d.s.thread(x.id).FollowUpEnd != x.end.Turn.At || x.d.s.view(x.id).State != "working" {
		t.Fatal("missing provisional completion")
	}
}

func (x *settled) newWork() harness.Observation {
	next := working
	next.Turn.At = x.end.Turn.At + 1
	return next
}

// done returns a completion observation for the follow-up turn that cannot
// predate the working observation of that turn. finished() reads the wall
// clock, while newWork() is one millisecond after the previous end, so when
// the follow-up starts in the same millisecond the wall clock can still be
// behind the fake working observation.
func (x *settled) done(reply string) harness.Observation {
	o := finished(reply)
	if at := x.newWork().Turn.At; o.Turn.At < at {
		o.Turn.At = at
	}
	return o
}

// check runs after the input was acknowledged and the next work was seen.
func (x *settled) check(t *testing.T) {
	t.Helper()
	d := x.d
	if x.second == "" || x.second == x.first {
		t.Fatalf("command did not open a turn: first=%q second=%q", x.first, x.second)
	}
	if x.role == "lead" {
		if got := startBatchWorker(d, "第二轮乙"); got != x.second {
			t.Fatalf("split batch: first=%q second=%q later=%q", x.first, x.second, got)
		}
		// A page that lags behind, or already shows the new input, is no boundary.
		page := []harness.Message{{Role: "user", ID: "session:1:0"}}
		d.f.pages[x.pane] = page
		if got := startBatchWorker(d, "迟到旧页"); got != x.second {
			t.Fatalf("late page split the batch: %q != %q", got, x.second)
		}
		d.f.pages[x.pane] = append(page, harness.Message{Role: "user", ID: "session:2:0"})
		if got := startBatchWorker(d, "新页"); got != x.second {
			t.Fatalf("new input record split the batch: %q != %q", got, x.second)
		}
		return
	}
	r := d.s.once(noteRequest(rpc.Note{Done: new(1)}))
	got := d.s.thread(x.id)
	p := got.Progress
	if r.Error != "" || got.Turn != x.second || p == nil || p.Line != "第二轮" || len(p.Steps) != 1 || p.Steps[0] != "新步骤" || p.Done != 1 {
		t.Fatalf("lost note: turn=%q want %q progress=%+v done error=%q", got.Turn, x.second, p, r.Error)
	}
	// The result of the second turn is reported once, and only once.
	d.show(x.pane, x.done("第二轮结果"))
	if reports := d.state().Reports; len(reports) != 1 || len(reports[0].Items) != 1 {
		t.Fatalf("missing or repeated result: %+v", reports)
	}
	d.later()
	d.later()
	d.f.Lock()
	n := 0
	for _, w := range d.f.whole {
		if strings.HasPrefix(w, reportHead) && strings.Contains(w, "第二轮结果") {
			n++
		}
	}
	d.f.Unlock()
	if n != 1 {
		t.Fatalf("report typed %d times", n)
	}
}

// The task may report before hc acknowledges Send, and the next turn may be
// seen before or after the acknowledgement.
func TestTurnSettlingSend(t *testing.T) {
	for _, role := range []string{"worker", "lead"} {
		for _, order := range []string{"command-ack-work", "ack-command-work", "command-work-ack", "work-command-ack"} {
			t.Run(role+"/"+order, func(t *testing.T) {
				x := newSettled(t, role, true)
				d := x.d
				send := d.s.run.Send
				d.s.run.Send = func(handle, text string) error {
					if handle == x.pane {
						switch order {
						case "command-ack-work":
							x.command()
						case "command-work-ack":
							x.command()
							d.show(x.pane, x.newWork())
						case "work-command-ack":
							d.show(x.pane, x.newWork())
							x.command()
						}
					}
					return send(handle, text)
				}
				if r := d.call(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Delivery != "queued" {
					t.Fatal(r.Delivery)
				}
				if order == "ack-command-work" {
					x.command()
				}
				d.show(x.pane, x.newWork())
				x.check(t)
			})
		}
	}
}

// Completion that appears while Send is running decides the turn of what the
// task does afterwards, but not of what it did before.
func TestTurnFinishedDuringSend(t *testing.T) {
	for _, role := range []string{"worker", "lead"} {
		t.Run(role, func(t *testing.T) {
			x := newSettled(t, role, false)
			d := x.d
			send := d.s.run.Send
			d.s.run.Send = func(handle, text string) error {
				if handle == x.pane {
					x.finish(t)
					x.command()
				}
				return send(handle, text)
			}
			if r := d.call(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Delivery != "queued" {
				t.Fatal(r.Delivery)
			}
			d.show(x.pane, x.newWork())
			x.check(t)
		})
	}
}

func TestTurnFinishedAfterCommandDuringSend(t *testing.T) {
	x := newSettled(t, "worker", false)
	d := x.d
	send := d.s.run.Send
	d.s.run.Send = func(handle, text string) error {
		if handle == x.pane {
			if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error != "" {
				t.Error(r.Error)
			}
			x.finish(t)
		}
		return send(handle, text)
	}
	if r := d.call(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	if got := d.s.thread(x.id); got.Turn != x.first || got.Progress == nil || got.Progress.Done != 1 {
		t.Fatal("a command before the completion left its turn", got)
	}
	d.show(x.pane, x.newWork())
	if got := d.s.thread(x.id); got.Turn == x.first || got.Progress != nil {
		t.Fatal("next turn inherited the checklist", got)
	}
}

func TestTurnSettlingSendNotSent(t *testing.T) {
	for _, role := range []string{"worker", "lead"} {
		t.Run(role, func(t *testing.T) {
			x := newSettled(t, role, true)
			d := x.d
			send := d.s.run.Send
			fail := true
			d.s.run.Send = func(handle, text string) error {
				if handle == x.pane {
					x.command()
					if fail {
						return harness.ErrNotSent
					}
				}
				return send(handle, text)
			}
			if r := d.try(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Error == "" {
				t.Fatal("refused send reported as sent")
			}
			got := d.s.thread(x.id)
			if got.FollowUp || !got.Busy {
				t.Fatal("refused send recorded a delivery", got)
			}
			refused := x.second
			if role == "worker" {
				// The task keeps reporting, on whatever turn it was left.
				if r := d.s.once(noteRequest(rpc.Note{Done: new(1)})); r.Error != "" {
					t.Fatal(r.Error)
				}
			}
			// The retry succeeds and opens the turn that its own command used.
			fail = false
			d.s.run.Send = func(handle, text string) error {
				if handle == x.pane {
					x.command()
				}
				return send(handle, text)
			}
			if r := d.call(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Delivery != "queued" {
				t.Fatal(r.Delivery)
			}
			d.show(x.pane, x.newWork())
			if x.second != refused {
				t.Fatalf("retry opened another turn: %q != %q", x.second, refused)
			}
			x.check(t)
		})
	}
}

func batchOf(d *desk, title string) string {
	d.Helper()
	for _, f := range d.state().Features {
		if f.Title == title && len(f.Threads) > 0 {
			return f.Threads[0].Batch
		}
	}
	d.Fatalf("missing feature %q", title)
	return ""
}

func TestTurnDispatchBatchAckRace(t *testing.T) {
	x := newSettled(t, "lead", true)
	d := x.d
	var once sync.Once
	inBranch := make(chan struct{})
	afterAck := make(chan struct{})
	respA := make(chan rpc.Response, 1)
	beforeDispatchCommit = func() {
		once.Do(func() {
			close(inBranch)
			<-afterAck
		})
	}
	t.Cleanup(func() { beforeDispatchCommit = nil })
	send := d.s.run.Send
	d.s.run.Send = func(handle, text string) error {
		if handle == x.pane {
			go func() {
				respA <- d.lead(x.pane, rpc.Request{Event: "start", Title: "第二轮甲", Agent: "pi", ReadOnly: true, Text: "检查"})
			}()
			<-inBranch
		}
		return send(handle, text)
	}
	if r := d.call(rpc.Request{Op: "send", Thread: x.id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	close(afterAck)
	if r := <-respA; r.Error != "" {
		t.Fatal(r.Error)
	}
	beforeDispatchCommit = nil
	a := batchOf(d, "第二轮甲")
	b := startBatchWorker(d, "第二轮乙")
	if a == "" || a == x.first || a != b {
		t.Fatalf("ack race split or reused batch: first=%q a=%q b=%q turn=%q", x.first, a, b, d.s.thread(x.id).Turn)
	}
}

func TestTurnStaleCallerSnapshot(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	d.show("pane-claude", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:1:0"}}
	first := startBatchWorker(d, "第一轮")
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	end := finished("第一轮结束")
	var once sync.Once
	d.s.run.Messages = func(_, _, _, _, _ string) (harness.Page, error) {
		once.Do(func() {
			d.f.set("pane-claude", end, ">")
			d.s.sweep()
			if got := d.s.thread(id); got.FollowUpEnd != end.Turn.At {
				t.Errorf("sweep did not record FollowUpEnd: %+v", got)
			}
		})
		return harness.Page{}, nil
	}
	second := startBatchWorker(d, "第二轮甲")
	if second == first {
		t.Fatalf("stale caller snapshot reused old batch: %q", second)
	}
	if got := startBatchWorker(d, "第二轮乙"); got != second {
		t.Fatalf("second turn split: %q != %q", second, got)
	}
}

func TestTurnStaleCallerSweepAndAckDuringMessages(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	d.show("pane-claude", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:1:0"}}
	first := startBatchWorker(d, "第一轮")
	end := finished("第一轮结束")
	var once sync.Once
	d.s.run.Messages = func(_, _, _, _, _ string) (harness.Page, error) {
		once.Do(func() {
			d.f.set("pane-claude", end, ">")
			d.s.sweep()
			if got := d.s.thread(id); got.FollowUpEnd != end.Turn.At {
				t.Errorf("sweep did not record FollowUpEnd: %+v", got)
			}
			if r := d.try(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Error != "" || r.Delivery != "queued" {
				t.Errorf("queued send failed: %+v", r)
			}
		})
		return harness.Page{Messages: []harness.Message{{Role: "user", ID: "session:1:0"}}}, nil
	}
	second := startBatchWorker(d, "第二轮甲")
	third := startBatchWorker(d, "第二轮乙")
	if second == first || second != third {
		t.Fatalf("sweep+ack during Messages split or reused batch: first=%q second=%q third=%q turn=%q", first, second, third, d.s.thread(id).Turn)
	}
}

func TestTurnSendStartsDuringMessagesReadIdle(t *testing.T) {
	d := newDesk(t)
	id := d.state().PrimaryID
	d.show("pane-claude", working)
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", ID: "session:1:0"}}
	first := startBatchWorker(d, "第一轮")
	d.show("pane-claude", finished("第一轮完成"))
	inSend := make(chan struct{})
	allowSendAck := make(chan struct{})
	sendDone := make(chan rpc.Response, 1)
	var sendOnce sync.Once
	send := d.s.run.Send
	d.s.run.Send = func(handle, text string) error {
		if handle == "pane-claude" {
			sendOnce.Do(func() {
				close(inSend)
				<-allowSendAck
			})
		}
		return send(handle, text)
	}
	var msgOnce sync.Once
	d.s.run.Messages = func(_, _, _, _, _ string) (harness.Page, error) {
		msgOnce.Do(func() {
			go func() {
				sendDone <- d.try(rpc.Request{Op: "send", Thread: id, Text: "新需求"})
			}()
			<-inSend
		})
		return harness.Page{Messages: []harness.Message{{Role: "user", ID: "session:2:0"}}}, nil
	}
	a := startBatchWorker(d, "第二轮甲")
	close(allowSendAck)
	if r := <-sendDone; r.Error != "" || r.Delivery != "sent" {
		t.Fatalf("concurrent send failed: %+v", r)
	}
	b := startBatchWorker(d, "第二轮乙")
	cur := d.s.thread(id).Turn
	if a == first || a != b || a != cur {
		t.Fatalf("send during Messages created orphan batch: first=%q a=%q b=%q turn=%q", first, a, b, cur)
	}
}

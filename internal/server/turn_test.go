package server

import (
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
	a := startBatchWorker(d, "甲")
	if r := d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"}); r.Delivery != "queued" {
		t.Fatal(r.Delivery)
	}
	d.show("pane-claude", working)
	if b := startBatchWorker(d, "乙"); a != b {
		t.Fatalf("queued input split batch: %q != %q", a, b)
	}
	d.show("pane-claude", finished("第一轮"))
	d.s = New(d.s.store, d.f.runner())
	d.show("pane-claude", working)
	if got := startBatchWorker(d, "下一轮"); got == a {
		t.Fatal("a completed turn was reused after restart without a transcript")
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
	d, id := noteDesk(t)
	if r := d.s.once(noteRequest(rpc.Note{Steps: []string{"一", "二"}})); r.Error != "" {
		t.Fatal(r.Error)
	}
	before := d.s.thread(id)
	d.call(rpc.Request{Op: "send", Thread: id, Text: "追加"})
	// The next prompt starts before the UI's settling interval expires.
	end := finished("第一轮结束")
	d.f.set("pane-pi", end, ">")
	d.s.sweep()
	if got := d.s.thread(id); got.Turn != before.Turn || got.Progress == nil {
		t.Fatal("cleared progress before next turn")
	}
	next := working
	next.Turn.At = end.Turn.At + 1
	d.show("pane-pi", next)
	if got := d.s.thread(id); got.Turn == before.Turn || got.Progress != nil {
		t.Fatal("queued input started with stale checklist")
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

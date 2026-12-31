package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// restartServer shares the durable store and fake runner but has a new live
// epoch, just like a restarted superiud whose in-memory request table is gone.
func restartServer(s *Server) *Server { return New(s.store, s.run) }

func TestSafeRetryMemoryAndFiles(t *testing.T) {
	t.Run("lead remember", func(t *testing.T) {
		d := newDesk(t)
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "remember", Text: "记住端口 8080", RequestID: "req-lead-remember"}
		first := d.s.once(q)
		if first.Error != "" || !strings.Contains(first.Text, "记住了：记住端口 8080") {
			t.Fatal(first)
		}
		before := d.state()
		if !strings.Contains(before.Memory, "- 记住端口 8080") || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || !strings.Contains(second.Text, "记住了：") {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != 1 || after.Rev != before.Rev || after.TidyDue != before.TidyDue {
			t.Fatalf("remember replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("lead edit_memory", func(t *testing.T) {
		d := newDesk(t)
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "edit_memory", Old: "5 秒", New: "8 秒", RequestID: "req-lead-edit"}
		first := d.s.once(q)
		if first.Error != "" || first.Text != "已更新项目记忆。" {
			t.Fatal(first)
		}
		before := d.state()
		if before.Memory != "- 接口超时 8 秒" || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || second.Text != "已更新项目记忆。" {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != len(before.Notes) || after.Rev != before.Rev {
			t.Fatalf("edit_memory replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("lead add_files", func(t *testing.T) {
		d := newDesk(t)
		for _, name := range []string{"a.md", "b.md"} {
			if err := os.WriteFile(filepath.Join(d.root, name), []byte("ref"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		paths := []string{"a.md", "b.md"}
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "add_files", Paths: &paths, RequestID: "req-lead-files"}
		first := d.s.once(q)
		if first.Error != "" || first.Text != "已添加 2 个项目文件。" {
			t.Fatal(first)
		}
		before := d.state()
		if len(before.Files) != 2 {
			t.Fatal(before.Files)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || second.Text != "已添加 2 个项目文件。" {
			t.Fatal(second)
		}
		after := d.state()
		if len(after.Files) != 2 || after.Rev != before.Rev {
			t.Fatalf("add_files replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("remember", func(t *testing.T) {
		d := newDesk(t)
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "remember", Project: d.project, Text: "网页记忆", RequestID: "req-remember"}
		first := d.s.once(q)
		if first.Error != "" || first.State == nil {
			t.Fatal(first)
		}
		before := d.state()
		if !strings.Contains(before.Memory, "- 网页记忆") || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || second.State == nil {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != 1 || after.Rev != before.Rev || after.TidyDue != before.TidyDue {
			t.Fatalf("remember replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("editMemory", func(t *testing.T) {
		d := newDesk(t)
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "editMemory", Project: d.project, Old: "5 秒", New: "6 秒", Rev: d.state().Rev, RequestID: "req-edit-memory"}
		first := d.s.once(q)
		if first.Error != "" || first.State == nil {
			t.Fatal(first)
		}
		before := d.state()
		if before.Memory != "- 接口超时 6 秒" || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor // Rev is now stale; the request ID still wins.
		second := restartServer(d.s).once(q)
		if second.Error != "" || second.State == nil {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != len(before.Notes) || after.Rev != before.Rev {
			t.Fatalf("editMemory replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("mcpAdd", func(t *testing.T) {
		d := newDesk(t)
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "mcpAdd", Terminal: "t-pane-claude", Text: "MCP 记忆", RequestID: "req-mcp-add"}
		first := d.s.once(q)
		if first.Error != "" || !first.CanWrite {
			t.Fatal(first)
		}
		before := d.state()
		if !strings.Contains(before.Memory, "- MCP 记忆") || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || !second.CanWrite {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != 1 || after.Rev != before.Rev || after.TidyDue != before.TidyDue {
			t.Fatalf("mcpAdd replayed: before=%+v after=%+v", before, after)
		}
	})

	t.Run("mcpEdit", func(t *testing.T) {
		d := newDesk(t)
		setup := d.s.once(rpc.Request{Op: "mcpAdd", Terminal: "t-pane-claude", Text: "MCP 记忆", RequestID: "req-mcp-setup"})
		if setup.Error != "" {
			t.Fatal(setup)
		}
		oldCursor := d.s.snapshot().Cursor
		q := rpc.Request{Op: "mcpEdit", Terminal: "t-pane-claude", Old: "MCP 记忆", Text: "MCP 记忆改", RequestID: "req-mcp-edit"}
		first := d.s.once(q)
		if first.Error != "" || !first.CanWrite {
			t.Fatal(first)
		}
		before := d.state()
		if before.Memory != "- 接口超时 5 秒\n- MCP 记忆改" || len(before.Notes) != 1 {
			t.Fatal(before)
		}
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" || !second.CanWrite {
			t.Fatal(second)
		}
		after := d.state()
		if after.Memory != before.Memory || len(after.Notes) != len(before.Notes) || after.Rev != before.Rev || after.TidyDue != before.TidyDue {
			t.Fatalf("mcpEdit replayed: before=%+v after=%+v", before, after)
		}
	})
}

func TestSafeRetryContextAndWriteFile(t *testing.T) {
	d := newDesk(t)
	file := filepath.Join(d.root, "c.md")
	if err := os.WriteFile(file, []byte("ref"), 0600); err != nil {
		t.Fatal(err)
	}
	retry := func(q rpc.Request) {
		t.Helper()
		oldCursor := d.s.snapshot().Cursor
		first := d.s.once(q)
		if first.Error != "" {
			t.Fatalf("first %s: %s", q.Op, first.Error)
		}
		before := d.state()
		q.Retry, q.Cursor = true, oldCursor
		second := restartServer(d.s).once(q)
		if second.Error != "" {
			t.Fatalf("retry %s: %s", q.Op, second.Error)
		}
		after := d.state()
		if after.Rev != before.Rev || len(after.Files) != len(before.Files) || after.Memory != before.Memory || after.Instructions != before.Instructions {
			t.Fatalf("%s replayed: before=%+v after=%+v", q.Op, before, after)
		}
	}

	retry(rpc.Request{Op: "addFile", Project: d.project, Path: "c.md", RequestID: "req-add-file"})
	if len(d.state().Files) != 1 {
		t.Fatal(d.state().Files)
	}
	retry(rpc.Request{Op: "pinFile", Project: d.project, Path: "c.md", Pinned: true, RequestID: "req-pin-file"})
	if !d.state().Files[0].Pinned {
		t.Fatal(d.state().Files)
	}
	retry(rpc.Request{Op: "removeFile", Project: d.project, Path: "c.md", RequestID: "req-remove-file"})
	if len(d.state().Files) != 0 {
		t.Fatal(d.state().Files)
	}
	retry(rpc.Request{Op: "updateContext", Project: d.project, Rev: d.state().Rev, Instructions: "新指令", Memory: "新记忆", RequestID: "req-update-context"})
	if p := d.state(); p.Instructions != "新指令" || p.Memory != "新记忆" {
		t.Fatal(p)
	}

	wf := filepath.Join(d.root, "w.txt")
	if err := os.WriteFile(wf, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	oldCursor := d.s.snapshot().Cursor
	q := rpc.Request{Op: "writeFile", Project: d.project, Path: "w.txt", Content: "new", RequestID: "req-write-file"}
	if out := d.s.once(q); out.Error != "" || out.WriteFileResult == nil || !out.WriteFileResult.Saved {
		t.Fatal(out)
	}
	q.Retry, q.Cursor = true, oldCursor
	if out := restartServer(d.s).once(q); out.Error != "" || out.WriteFileResult == nil || !out.WriteFileResult.Saved {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(wf); err != nil || string(data) != "new" {
		t.Fatal(err, string(data))
	}
}

func TestSafeRetryExistingDurableWrites(t *testing.T) {
	d := newDesk(t)
	// Top-level start.
	oldCursor := d.s.snapshot().Cursor
	q := rpc.Request{Op: "start", Project: d.project, Title: "新任务", Text: "做", Agent: "codex", ReadOnly: true, RequestID: "req-start"}
	first := d.s.once(q)
	if first.Error != "" || first.ID == "" {
		t.Fatal(first)
	}
	specs := len(d.f.specs)
	before := d.state()
	if len(before.Features) != 1 || len(before.Features[0].Threads) != 1 {
		t.Fatal(before.Features)
	}
	q.Retry, q.Cursor = true, oldCursor
	second := restartServer(d.s).once(q)
	if second.Error != "" || second.ID != first.ID || len(d.f.specs) != specs {
		t.Fatalf("start replayed: first=%+v second=%+v specs=%d", first, second, len(d.f.specs))
	}
	after := d.state()
	if len(after.Features) != 1 || len(after.Features[0].Threads) != 1 {
		t.Fatal(after.Features)
	}

	// Top-level addFeature.
	oldCursor = d.s.snapshot().Cursor
	q = rpc.Request{Op: "addFeature", Project: d.project, Title: "手动任务", Notes: "x", RequestID: "req-add-feature"}
	first = d.s.once(q)
	if first.Error != "" || first.ID == "" {
		t.Fatal(first)
	}
	before = d.state()
	q.Retry, q.Cursor = true, oldCursor
	second = restartServer(d.s).once(q)
	if second.Error != "" || second.ID != first.ID {
		t.Fatal(first, second)
	}
	if after = d.state(); len(after.Features) != len(before.Features) {
		t.Fatal(after.Features)
	}

	// lead start: replay returns the same thread without launching another.
	oldCursor = d.s.snapshot().Cursor
	q = rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "start", Agent: "codex", Title: "派工", Text: "做", RequestID: "req-lead-start"}
	first = d.s.once(q)
	if first.Error != "" || !strings.Contains(first.Text, "已开工") {
		t.Fatal(first)
	}
	specs = len(d.f.specs)
	before = d.state()
	q.Retry, q.Cursor = true, oldCursor
	second = restartServer(d.s).once(q)
	if second.Error != "" || second.Text != first.Text || len(d.f.specs) != specs {
		t.Fatalf("lead start replayed: first=%+v second=%+v specs=%d", first, second, len(d.f.specs))
	}
	after = d.state()
	if len(after.Features) != len(before.Features) || len(after.Features[0].Threads) != len(before.Features[0].Threads) {
		t.Fatal(after.Features)
	}
}

func TestSafeRetryReadOnlyLeadEvents(t *testing.T) {
	d := newDesk(t)
	oldCursor := d.s.snapshot().Cursor
	status := rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "status", RequestID: "req-status"}
	first := d.s.once(status)
	if first.Error != "" || first.Text == "" {
		t.Fatal(first)
	}
	status.Retry, status.Cursor = true, oldCursor
	if second := restartServer(d.s).once(status); second.Error != "" || second.Text == "" {
		t.Fatal(second)
	}

	// read an existing worker thread's record.
	worker := d.call(rpc.Request{Op: "start", Project: d.project, Title: "读", Agent: "codex", ReadOnly: true}).ID
	d.f.Lock()
	d.f.pages["pane-codex"] = []harness.Message{{ID: "1", Role: "assistant", Text: "你好"}}
	d.f.Unlock()
	oldCursor = d.s.snapshot().Cursor
	read := rpc.Request{Op: "lead", Terminal: "t-pane-claude", Event: "read", Item: "#1", Limit: 5, RequestID: "req-read"}
	first = d.s.once(read)
	if first.Error != "" || !strings.Contains(first.Text, "你好") {
		t.Fatal(first, worker)
	}
	read.Retry, read.Cursor = true, oldCursor
	if second := restartServer(d.s).once(read); second.Error != "" || second.Text != first.Text {
		t.Fatal(second)
	}

	// projects and tell belong to the assistant.
	d2, _ := assistantDesk(t)
	oldCursor = d2.s.snapshot().Cursor
	projects := rpc.Request{Op: "lead", Terminal: "t-pane-pi", Event: "projects", RequestID: "req-projects"}
	first = d2.s.once(projects)
	if first.Error != "" || first.Text == "" {
		t.Fatal(first)
	}
	projects.Retry, projects.Cursor = true, oldCursor
	if second := restartServer(d2.s).once(projects); second.Error != "" || second.Text != first.Text {
		t.Fatal(second)
	}
	d2.s.startForTest(t, d2.project, "claude", "")
	d2.show("pane-claude", idle)
	oldCursor = d2.s.snapshot().Cursor
	tell := rpc.Request{Op: "lead", Terminal: "t-pane-pi", Event: "tell", Item: "p", Text: "目标", RequestID: "req-tell"}
	first = d2.s.once(tell)
	if first.Error != "" {
		t.Fatal(first)
	}
	tell.Retry, tell.Cursor = true, oldCursor
	if second := restartServer(d2.s).once(tell); second.Error != "" || second.Text != first.Text {
		t.Fatal(second)
	}
	p := d2.s.project(d2.project)
	if len(p.Asks) != 1 || p.Asks[0].ID != tell.RequestID || len(d2.s.thread(p.PrimaryID).Queue) != 1 {
		t.Fatal(p.Asks, d2.s.thread(p.PrimaryID).Queue)
	}
}

func TestDestructiveOpsStillRejectedAfterRestart(t *testing.T) {
	d := newDesk(t)
	main := d.state().PrimaryID
	oldCursor := d.s.snapshot().Cursor
	before := d.state()
	projects := len(d.s.store.Snapshot().Projects)
	history := d.f.history()
	again := restartServer(d.s)
	ops := []rpc.Request{
		{Op: "send", Project: d.project, Thread: main, Text: "重复", RequestID: "d-send"},
		{Op: "stop", Project: d.project, Thread: main, RequestID: "d-stop"},
		{Op: "key", Project: d.project, Thread: main, Key: "enter", RequestID: "d-key"},
		{Op: "answer", Project: d.project, Thread: main, Choice: "0", RequestID: "d-answer"},
		{Op: "switchLead", Project: d.project, Agent: "codex", RequestID: "d-switch"},
		{Op: "revive", Project: d.project, Thread: main, RequestID: "d-revive"},
		{Op: "update", Project: d.project, Rev: before.Rev, Name: "改名", RequestID: "d-update"},
		{Op: "archive", Project: d.project, Archived: true, RequestID: "d-archive"},
		{Op: "create", Name: "新项目", Root: d.root, RequestID: "d-create"},
		{Op: "lead", Terminal: "t-pane-claude", Event: "send", Item: "#1", Text: "重复", RequestID: "d-lead-send"},
		{Op: "lead", Terminal: "t-pane-claude", Event: "stop", Item: "#1", RequestID: "d-lead-stop"},
	}
	for _, q := range ops {
		q.Retry, q.Cursor = true, oldCursor
		if out := again.once(q); out.Error != "result unknown" {
			t.Fatalf("%s/%s was not rejected: %+v", q.Op, q.Event, out)
		}
	}
	after := d.state()
	if after.Name != before.Name || after.Archived || after.Rev != before.Rev || len(after.Features) != len(before.Features) || len(d.s.store.Snapshot().Projects) != projects || d.f.history() != history {
		t.Fatalf("destructive retry changed state: before=%+v after=%+v history=%q", before, after, d.f.history())
	}
}

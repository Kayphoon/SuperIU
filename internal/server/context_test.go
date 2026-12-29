package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestContextRPC(t *testing.T) {
	d := newDesk(t)
	p := d.state()
	path := filepath.Join(p.Root, "说明.md")
	if err := os.WriteFile(path, []byte("only a reference"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := d.try(rpc.Request{Op: "addFile", Root: t.TempDir(), Path: path}); out.Error == "" {
		t.Fatal("accepted root override")
	}
	d.call(rpc.Request{Op: "addFile", Path: path})
	d.call(rpc.Request{Op: "pinFile", Path: "说明.md", Pinned: true})
	q := rpc.Request{Op: "updateContext", Rev: p.Rev, Instructions: "新指令", Memory: "新记忆"}
	d.call(q)
	got := d.state()
	if got.Name != p.Name || got.Dispatch != p.Dispatch || got.Root != p.Root || got.Instructions != q.Instructions || got.Memory != q.Memory || got.Rev != p.Rev+1 || !slices.Equal(got.Files, []projects.ContextFile{{Path: "说明.md", Pinned: true}}) {
		t.Fatal(got)
	}
	q.Rev = got.Rev
	if out := d.lead("pane-claude", rpc.Request{Event: "remember", Text: "追加"}); out.Error != "" {
		t.Fatal(out)
	}
	out := d.try(q)
	if out.Error != projects.ErrConflict.Error() || out.State == nil || d.state().Memory != "新记忆\n- 追加" {
		t.Fatal(out)
	}
	i := slices.IndexFunc(out.State.Projects, func(p projects.Project) bool { return p.ID == d.project })
	if i < 0 || out.State.Projects[i].Memory != d.state().Memory || out.State.Projects[i].Rev != q.Rev+1 {
		t.Fatal("conflict response missing newest project")
	}
	d.call(rpc.Request{Op: "pinFile", Path: path})
	if d.state().Files[0].Pinned {
		t.Fatal("unpin failed")
	}
	d.call(rpc.Request{Op: "removeFile", Path: path})
	if data, err := os.ReadFile(path); err != nil || string(data) != "only a reference" || len(d.state().Files) != 0 {
		t.Fatal(err, d.state().Files)
	}
}

func TestContextToolsAndBriefs(t *testing.T) {
	d := newDesk(t)
	d.s.Command = "/opt/my tools/superiud"
	for _, name := range []string{"a.md", "b.md", "c.md", "d.md"} {
		if err := os.WriteFile(filepath.Join(d.root, name), []byte("do not inline"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d.call(rpc.Request{Op: "addFile", Path: "a.md", Pinned: true})
	for _, q := range []rpc.Request{
		{Event: "add_files", Paths: &[]string{"b.md"}},
		{Event: "edit_memory", Old: "5 秒", New: "10 秒"},
		{Event: "remember", Text: "保持兼容"},
		{Event: "start", Agent: "codex", Title: "开发", Text: "实现"},
	} {
		if out := d.lead("pane-claude", q); out.Error != "" {
			t.Fatal(q, out)
		}
	}
	d.show("pane-codex", idle)
	p := d.state()
	_, lead := d.s.leadBrief(p)
	for _, brief := range []string{d.last(), lead} {
		for _, want := range []string{"用 pnpm", "接口超时 10 秒", "- 保持兼容", p.Root, "置顶文件", "必须先读", "a.md", "b.md", "'/opt/my tools/superiud' lead remember", "lead edit_memory", "lead add_files"} {
			if !strings.Contains(brief, want) {
				t.Fatalf("missing %q in %s", want, brief)
			}
		}
		if strings.Index(brief, "a.md") >= strings.Index(brief, "b.md") || strings.Contains(brief, "do not inline") {
			t.Fatal(brief)
		}
	}
	worker := p.Features[0].Threads[0]
	if out := d.lead("pane-codex", rpc.Request{Event: "add_files", Paths: &[]string{"c.md", "missing"}}); out.Error == "" || len(d.state().Files) != 2 {
		t.Fatal("batch partially accepted", out)
	}
	for _, q := range []rpc.Request{
		{Event: "add_files", Paths: &[]string{"c.md", "d.md"}},
		{Event: "remember", Text: "已确认", RequestID: "worker-note"},
		{Event: "edit_memory", Old: "10 秒", New: "20 秒", RequestID: "worker-edit"},
	} {
		if out := d.lead("pane-codex", q); out.Error != "" || out.State != nil {
			t.Fatal(q, out)
		}
	}
	got := d.state()
	if len(got.Files) != 4 || got.Files[2].Pinned || got.Rev != p.Rev+2 || got.Memory != "- 接口超时 20 秒\n- 保持兼容\n- 已确认" || len(got.Notes) != 3 || got.Notes[0].Thread != p.PrimaryID || got.Notes[1].Thread != worker.ID || got.Notes[2].Thread != worker.ID {
		t.Fatal(got)
	}
	d.call(rpc.Request{Op: "forget", Item: got.Notes[2].ID})
	d.call(rpc.Request{Op: "forget", Item: got.Notes[1].ID})
	if d.state().Memory != p.Memory {
		t.Fatal(d.state().Memory)
	}
	if err := os.Rename(filepath.Join(d.root, "a.md"), filepath.Join(d.root, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b.md", filepath.Join(d.root, "a.md")); err != nil {
		t.Fatal(err)
	}
	_, brief := d.s.workerBrief(d.state(), nil, worker)
	if strings.Contains(brief, "a.md") || !strings.Contains(brief, "失效") {
		t.Fatal(brief)
	}
}

func TestContextForgetWorkerBeforeLead(t *testing.T) {
	s, f, id := liveServer(t)
	d := &desk{T: t, s: s, f: f, project: id}
	d.call(rpc.Request{Op: "updateContext", Memory: "前文"})
	worker := d.call(rpc.Request{Op: "start", Agent: "codex", Title: "任务", ReadOnly: true}).ID
	appendNote := func() string {
		t.Helper()
		if out := d.lead("pane-codex", rpc.Request{Event: "remember", Text: "附注"}); out.Error != "" {
			t.Fatal(out.Error)
		}
		p := d.state()
		if len(p.Notes) == 0 || p.Notes[len(p.Notes)-1].Thread != worker || p.Memory != "前文\n- 附注" && p.Memory != "前文修订\n- 附注" {
			t.Fatal(p)
		}
		return p.Notes[len(p.Notes)-1].ID
	}
	first := appendNote()
	d.call(rpc.Request{Op: "forget", Item: first})
	if p := d.state(); p.PrimaryID != "" || p.Memory != "前文" || len(p.Notes) != 0 {
		t.Fatal(p)
	}

	d.call(rpc.Request{Op: "start", Agent: "claude"})
	if out := d.lead("pane-claude", rpc.Request{Event: "edit_memory", Old: "前文", New: "前文修订\n"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	before := d.state()
	second := appendNote()
	d.call(rpc.Request{Op: "forget", Item: second})
	if p := d.state(); p.Memory != "前文修订\n" || !slices.Equal(p.Notes, before.Notes) || p.Rev != before.Rev+2 {
		t.Fatalf("after worker undo got %q, notes %+v, rev %d", p.Memory, p.Notes, p.Rev)
	}
	d.call(rpc.Request{Op: "forget", Item: before.Notes[0].ID})
	if p := d.state(); p.Memory != "前文" || len(p.Notes) != 0 {
		t.Fatal(p)
	}
}

func TestContextForgetEditBeforeWorkerAppend(t *testing.T) {
	d := newDesk(t)
	worker := d.call(rpc.Request{Op: "start", Agent: "codex", Title: "任务", ReadOnly: true}).ID
	for _, tc := range [][3]string{{"old", "new\n", "old\n- 补充"}, {"old", "new\r\n", "old\n- 补充"}, {"old\n", "new", "old\n- 补充"}} {
		d.call(rpc.Request{Op: "updateContext", Rev: d.state().Rev, Memory: tc[0]})
		if out := d.lead("pane-claude", rpc.Request{Event: "edit_memory", Old: tc[0], New: tc[1]}); out.Error != "" {
			t.Fatal(out.Error)
		}
		if out := d.lead("pane-codex", rpc.Request{Event: "remember", Text: "补充"}); out.Error != "" {
			t.Fatal(out.Error)
		}
		p := d.state()
		if len(p.Notes) != 2 || p.Notes[0].Thread != p.PrimaryID || p.Notes[1].Thread != worker {
			t.Fatal(p.Notes)
		}
		d.call(rpc.Request{Op: "forget", Item: p.Notes[0].ID})
		if got := d.state(); got.Memory != tc[2] || len(got.Notes) != 1 || got.Notes[0].ID != p.Notes[1].ID || got.Notes[0].Thread != worker {
			t.Fatalf("undo edit %q: got %q %+v", tc, got.Memory, got.Notes)
		}
		d.call(rpc.Request{Op: "forget", Item: p.Notes[1].ID})
		if got := d.state(); got.Memory != tc[0] || len(got.Notes) != 0 || got.Rev != p.Rev+2 {
			t.Fatalf("undo append %q: got %q %+v", tc, got.Memory, got.Notes)
		}
	}
}

func TestContextUndoBeforeEditedAppend(t *testing.T) {
	d := newDesk(t)
	d.call(rpc.Request{Op: "start", Agent: "codex", Title: "追加", ReadOnly: true})
	editor := d.call(rpc.Request{Op: "start", Agent: "pi", Title: "更正", ReadOnly: true}).ID
	for _, tc := range [][3]string{{"old", "new\n", "old\n"}, {"old", "new\r\n", "old\n"}, {"old\r\n", "new", "old\r\n"}} {
		d.call(rpc.Request{Op: "updateContext", Rev: d.state().Rev, Memory: tc[0]})
		tool := func(pane string, q rpc.Request) {
			t.Helper()
			if out := d.lead(pane, q); out.Error != "" {
				t.Fatal(out.Error)
			}
		}
		tool("pane-claude", rpc.Request{Event: "edit_memory", Old: tc[0], New: tc[1]})
		tool("pane-codex", rpc.Request{Event: "remember", Text: "端口 8080"})
		tool("pane-pi", rpc.Request{Event: "edit_memory", Old: "8080", New: "8081"})
		p := d.state()
		if len(p.Notes) != 2 || p.Notes[1].Thread != editor {
			t.Fatal(p.Notes)
		}
		for i, port := range []string{"8081", "8080"} {
			d.call(rpc.Request{Op: "forget", Item: p.Notes[i].ID})
			tool("pane-codex", rpc.Request{Event: "remember", Text: "端口 " + port})
			got := d.state()
			if got.Memory != tc[2]+"- 端口 "+port || got.Rev != p.Rev+int64(i+1) || len(got.Notes) != 1-i {
				t.Fatalf("undo %d %q: %q rev %d notes %+v", i, tc, got.Memory, got.Rev, got.Notes)
			}
			if i == 0 && (got.Notes[0].ID != p.Notes[1].ID || got.Notes[0].Thread != editor) {
				t.Fatal(got.Notes)
			}
		}
	}
}

func TestContextPermissions(t *testing.T) {
	d, home := assistantDesk(t)
	for _, op := range []string{"updateContext", "addFile", "pinFile", "removeFile"} {
		if out := d.s.call(rpc.Request{Op: op, Project: home.ID, Memory: "bad"}); out.Error == "" {
			t.Fatal(op)
		}
	}
	d.s.startForTest(t, d.project, "claude", "")
	d.show("pane-claude", idle)
	d.call(rpc.Request{Op: "start", Title: "测试", Agent: "codex", ReadOnly: true})
	d.show("pane-codex", idle)
	other, err := d.s.store.Create("other", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pane string
		q    rpc.Request
	}{
		{"unknown", rpc.Request{Event: "remember", Text: "bad"}},
		{"pane-pi", rpc.Request{Event: "edit_memory", Old: "a", New: "b"}},
		{"pane-pi", rpc.Request{Event: "add_files", Paths: &[]string{"x"}}},
		{"pane-pi", rpc.Request{Event: "remember", Project: d.project, Text: "bad"}},
		{"pane-claude", rpc.Request{Event: "remember", Project: other, Text: "bad"}},
		{"pane-codex", rpc.Request{Event: "remember", Thread: d.state().PrimaryID, Text: "bad"}},
		{"pane-codex", rpc.Request{Event: "start", Agent: "pi", Title: "bad", Text: "bad"}},
		{"pane-codex", rpc.Request{Event: "status"}},
		{"pane-codex", rpc.Request{Event: "remember", Root: home.Root, Text: "bad"}},
	} {
		if out := d.lead(tc.pane, tc.q); out.Error == "" || out.State != nil {
			t.Fatal(tc, out)
		}
	}
	if out := d.s.call(rpc.Request{Op: "remember", Terminal: "t-pane-codex", Project: other, Text: "bad"}); out.Error == "" {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "archiveFeature", Feature: d.state().Features[0].ID, Archived: true})
	if out := d.lead("pane-codex", rpc.Request{Event: "remember", Text: "bad"}); out.Error == "" {
		t.Fatal("archived worker accepted")
	}
	d.call(rpc.Request{Op: "archive", Archived: true})
	if out := d.lead("pane-claude", rpc.Request{Event: "remember", Text: "bad"}); out.Error == "" {
		t.Fatal("archived lead accepted")
	}
	for _, p := range d.s.store.Snapshot().Projects {
		if p.Memory != "" || len(p.Files) != 0 {
			t.Fatal("unexpected write", p)
		}
	}
}

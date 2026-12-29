package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestMergedBriefsKeepContextProgressAndMCP(t *testing.T) {
	d := newDesk(t)
	if err := os.WriteFile(filepath.Join(d.root, "说明.md"), []byte("ref"), 0600); err != nil {
		t.Fatal(err)
	}
	d.call(rpc.Request{Op: "addFile", Path: "说明.md", Pinned: true})
	if err := d.s.store.Change(d.project, func(p *projects.Project) error {
		p.Digest = "- 整理出的结论"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "start", Agent: "pi", Title: "检查", Text: "看看", ReadOnly: true}); out.Error != "" {
		t.Fatal(out)
	}
	d.show("pane-pi", idle)
	worker := d.last()
	for _, want := range []string{
		"同步进度", "note --line", "项目指令", "用 pnpm", "项目记忆", "接口超时 5 秒",
		"整理出的记忆", "整理出的结论", "置顶文件", "必须先读", "说明.md",
		"lead remember", "lead edit_memory", "lead add_files", "memory_read",
	} {
		if !strings.Contains(worker, want) {
			t.Fatalf("worker brief missing %q:\n%s", want, worker)
		}
	}
	_, lead := d.s.leadBrief(d.state())
	for _, want := range []string{
		"项目指令", "用 pnpm", "项目记忆", "整理出的记忆", "整理出的结论",
		"置顶文件", "说明.md", "lead remember", "记忆 MCP 工具", "memory_read", "memory_add", "memory_edit",
	} {
		if !strings.Contains(lead, want) {
			t.Fatalf("lead brief missing %q:\n%s", want, lead)
		}
	}
	if out := d.lead("pane-claude", rpc.Request{Event: "start", Agent: "agy", Title: "只查", Text: "查一下", ReadOnly: true}); out.Error != "" {
		t.Fatal(out)
	}
	d.show("pane-agy", idle)
	agy := d.last()
	if !strings.Contains(agy, "同步进度") || strings.Contains(agy, "memory_read") {
		t.Fatalf("agy brief should keep progress and omit MCP hint:\n%s", agy)
	}
}

func TestTerminalGuardAndACPNote(t *testing.T) {
	root := t.TempDir()
	seq := 0
	tokens := map[string]string{}
	s := setup(t, Runner{
		Start: func(spec harness.Spec) (string, error) {
			seq++
			handle := fmt.Sprintf("acp-%d", seq)
			tokens[handle] = "tok-" + handle
			return handle, nil
		},
		Token: func(handle string) string { return tokens[handle] },
		Send:  func(handle, text string) error { return nil },
		Observe: func(handles []string) ([]harness.Observation, error) {
			out := make([]harness.Observation, len(handles))
			for i := range out {
				out[i].Program = "idle"
			}
			return out, nil
		},
		Screen: func(string) (string, error) { return ">", nil },
	})
	created := s.call(rpc.Request{Op: "create", Name: "p", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	if out := s.call(rpc.Request{Op: "start", Project: created.ID, Agent: "claude"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	worker := s.call(rpc.Request{Op: "start", Project: created.ID, Title: "任务", Text: "做", Agent: "pi", ReadOnly: true})
	if worker.Error != "" {
		t.Fatal(worker.Error)
	}
	th := s.thread(worker.ID)
	if th.ACPToken == "" {
		t.Fatal("missing ACP token")
	}
	if out := s.call(rpc.Request{Op: "snapshot", Terminal: th.ACPToken}); out.Error == "" {
		t.Fatal("terminal snapshot accepted")
	}
	if out := s.call(rpc.Request{Op: "remember", Terminal: th.ACPToken, Text: "bad"}); out.Error == "" {
		t.Fatal("terminal remember accepted")
	}
	line := "检查进度"
	if out := s.call(rpc.Request{Op: "note", Terminal: th.ACPToken, Note: &rpc.Note{Line: &line}}); out.Error != "" {
		t.Fatal(out.Error)
	}
	if v := s.snapshot().Live[worker.ID]; v.Step != line {
		t.Fatal(v)
	}
}

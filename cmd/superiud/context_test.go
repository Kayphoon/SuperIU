package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func TestContextCommandParsing(t *testing.T) {
	for _, args := range [][]string{
		{"edit_memory"}, {"edit_memory", "old"}, {"edit_memory", "old", ""}, {"edit_memory", " ", "new"},
		{"edit_memory", "a", "b", "c"}, {"add_files"}, {"add_files", "ok", " "}, {"add_files", "--pin", "a"},
	} {
		if _, err := parseLead(args, strings.NewReader("")); err == nil {
			t.Fatal(args)
		}
	}
	q, err := parseLead([]string{"edit_memory", "--", "--原文  ", "  替换\n内容"}, strings.NewReader(""))
	if err != nil || q.Old != "--原文  " || q.New != "  替换\n内容" {
		t.Fatal(q, err)
	}
	for _, cmd := range []string{`lead remember "约定"`, `lead edit_memory "原文" "新文"`, `lead add_files "说明 文件" b`} {
		if checkCommand("superiud "+cmd) != dispatching {
			t.Fatal(cmd)
		}
	}
}

// Use a private daemon socket with fake terminals. No agent processes run.
func TestContextCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	launch(t, dir, server.Runner{
		Start:    func(spec harness.Spec) (string, error) { return spec.Agent, nil },
		Terminal: func(handle string) string { return "term-" + handle },
	})
	root := t.TempDir()
	for _, name := range []string{"文件 一", "--b"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	id := local(t, dir, rpc.Request{Op: "create", Name: "P", Root: root}).ID
	main := local(t, dir, rpc.Request{Op: "start", Project: id, Agent: "claude"}).ID
	worker := local(t, dir, rpc.Request{Op: "start", Project: id, Title: "task", Agent: "pi", ReadOnly: true}).ID
	for _, tc := range []struct {
		terminal string
		args     []string
		wantErr  bool
	}{
		{"", []string{"remember", "xx"}, true},
		{"unknown", []string{"remember", "xx"}, true},
		{"term-claude", []string{"remember", "第一条"}, false},
		{"term-pi", []string{"edit_memory", "第一条", "更正"}, false},
		{"term-pi", []string{"edit_memory", "第一条", "旧内容"}, true},
		{"term-pi", []string{"add_files", "--", "文件 一", "--b"}, false},
		{"term-pi", []string{"remember", "第二条"}, false},
		{"term-pi", []string{"status"}, true},
	} {
		t.Setenv("HC_TERMINAL_ID", tc.terminal)
		var out bytes.Buffer
		err := lead(dir, tc.args, strings.NewReader(""), &out)
		if (err != nil) != tc.wantErr || (out.Len() == 0) != tc.wantErr {
			t.Fatal(tc, err, out.String())
		}
	}
	p := activeProject(t, local(t, dir, rpc.Request{Op: "snapshot"}).State)
	if p.PrimaryID != main || p.Memory != "- 更正\n- 第二条" || len(p.Files) != 2 || p.Files[0].Path != "文件 一" || p.Files[1].Path != "--b" || len(p.Notes) != 2 || p.Notes[0].Thread != worker || p.Notes[0].Old != "第一条" || p.Rev != 3 {
		t.Fatal(p)
	}
}

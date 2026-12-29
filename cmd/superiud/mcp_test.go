package main

import (
	"bufio"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func TestMCPCmd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	var seq int
	handles := map[string]string{}
	launch(t, dir, server.Runner{
		Start: func(spec harness.Spec) (string, error) {
			seq++
			h := spec.Agent + "-" + string(rune('0'+seq))
			handles[spec.Agent] = h
			return h, nil
		},
		Terminal: func(handle string) string { return handle },
	})
	root := t.TempDir()
	p := local(t, dir, rpc.Request{Op: "create", Name: "proj", Root: root})
	mainRes := local(t, dir, rpc.Request{Op: "start", Project: p.ID, Agent: "claude"})
	if mainRes.Error != "" {
		t.Fatal(mainRes.Error)
	}
	workerRes := local(t, dir, rpc.Request{Op: "start", Project: p.ID, Title: "t1", Agent: "codex", Text: "work", ReadOnly: true})
	if workerRes.Error != "" {
		t.Fatal(workerRes.Error)
	}
	// Set handwritten memory and digest via update.
	snap := local(t, dir, rpc.Request{Op: "snapshot"})
	var proj projects.Project
	for _, cand := range snap.State.Projects {
		if cand.ID == p.ID {
			proj = cand
		}
	}
	local(t, dir, rpc.Request{Op: "update", Project: p.ID, Rev: proj.Rev, Name: proj.Name, Memory: "- user handwritten"})

	runSession := func(token string, requests []string) []jsonRPCResp {
		t.Helper()
		t.Setenv("HC_TERMINAL_ID", "")
		t.Setenv("SUPERIU_ACP_TOKEN", token)

		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- mcpCmd(dir, inR, outW)
			outW.Close()
		}()

		go func() {
			for _, req := range requests {
				_, _ = io.WriteString(inW, req+"\n")
			}
			inW.Close()
		}()

		var resps []jsonRPCResp
		scanner := bufio.NewScanner(outR)
		for scanner.Scan() {
			var r jsonRPCResp
			if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
				t.Fatalf("bad response %q: %v", scanner.Text(), err)
			}
			resps = append(resps, r)
		}
		if err := <-done; err != nil {
			t.Fatalf("mcpCmd error: %v", err)
		}
		return resps
	}

	// Main chat: initialize, notification, tools/list (3 tools), memory_add, memory_edit, memory_read.
	resps := runSession(handles["claude"], []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory_add","arguments":{"text":"agent note"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"memory_edit","arguments":{"old":"agent note","new":"agent note edited"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory_read","arguments":{}}}`,
	})
	if len(resps) != 5 {
		t.Fatalf("expected 5 responses (notification produces none), got %d", len(resps))
	}
	if resps[0].Error != nil {
		t.Fatalf("initialize error: %+v", resps[0].Error)
	}
	toolsBytes, _ := json.Marshal(resps[1].Result)
	var listRes struct {
		Tools []mcpTool `json:"tools"`
	}
	if err := json.Unmarshal(toolsBytes, &listRes); err != nil || len(listRes.Tools) != 3 {
		t.Fatalf("expected 3 tools for main chat, got %s (%v)", toolsBytes, err)
	}
	readBytes, _ := json.Marshal(resps[4].Result)
	readText := string(readBytes)
	for _, want := range []string{"用户手写（只读）", "user handwritten", "agent 记的行（可改）", "agent note edited", "整理出的行（可改）"} {
		if !strings.Contains(readText, want) {
			t.Fatalf("memory_read missing %q in %s", want, readText)
		}
	}

	// Worker chat: tools/list only returns memory_read.
	wResps := runSession(handles["codex"], []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
	})
	if len(wResps) != 1 || wResps[0].Error != nil {
		t.Fatalf("worker tools/list failed: %+v", wResps)
	}
	wToolsBytes, _ := json.Marshal(wResps[0].Result)
	var wListRes struct {
		Tools []mcpTool `json:"tools"`
	}
	if err := json.Unmarshal(wToolsBytes, &wListRes); err != nil || len(wListRes.Tools) != 1 || wListRes.Tools[0].Name != "memory_read" {
		t.Fatalf("expected only memory_read for worker, got %s", wToolsBytes)
	}
}

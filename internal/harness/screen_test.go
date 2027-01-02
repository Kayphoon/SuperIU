package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadScreen(t *testing.T) {
	const box = "\n────────────────────────────────────────────────────────────\n❯ \n────────────────────────────────────────────────────────────\n  ? for shortcuts"
	for _, tc := range []struct {
		name, file, text string
		question, labels string
		cursor           int
		approval, other  bool
	}{
		{name: "agy trust", file: "agy-trust-folder", question: "Do you trust the contents of this project?", labels: "Yes, I trust this folder|No, exit", approval: true},
		{name: "agy question", file: "agy-question", question: "Do you prefer red or blue?", labels: "Red|Blue|Write-in..."},
		{name: "agy wrapped", file: "agy-question-wrapped", question: "Which database would you like to use?", labels: "PostgreSQL - A powerful, open-source object-relational database system known for|SQLite - A lightweight, serverless, self-contained SQL database engine ideal for local storage,|MySQL - A widely used open-source relational database management system optimized for high-read|DuckDB - An in-process analytical SQL database management system designed for fast OLAP queries|Write-in..."},
		{name: "agy several", file: "agy-multi-question", other: true},
		{name: "agy approval", file: "agy-approval", question: "Run this command?", labels: "Yes, run command|Yes, and always allow in this conversation for commands that start with 'date +%s > stamp.txt'|Yes, and always allow for commands that start with 'date +%s > stamp.txt' (Persist to settings.json)|No, cancel", approval: true},
		{name: "agy file", file: "agy-file-permission", question: "Allow creation of this file?", labels: "Yes, allow creation|Yes, and always allow non-workspace access|No, deny creation", approval: true},
		{name: "reply list is no choice", file: "agy-idle-list"},
		{name: "codex heredoc", file: "codex-approve-heredoc", question: "Would you like to run the following command?", labels: "Yes, proceed (y)|No, and tell Codex what to do differently (esc)", approval: true},
		{name: "codex narrow", file: "codex-approve-narrow", labels: "Yes, proceed (y)|Yes, and don't ask again for commands that start|No, and tell Codex what to do differently (esc)", approval: true, question: "Would you like to run the following command?"},
		{name: "claude rm", file: "permission-rm-note-100x40", question: "Do you want to proceed?", labels: "Yes|No", approval: true},
		{name: "claude narrow", file: "permission-cjk-narrow-56x30", question: "Do you want to proceed?", labels: "Yes|Yes, and don’t ask again for: printf *|Yes, and switch to auto mode · auto mode handles|No", approval: true},
		{name: "claude question", text: "● 我先确认一下\n\n────────────────────\n ☐ 旧入口\n\n旧入口要保留吗？\n\n  1. 保留 (Recommended)\n     跳到新页面\n❯ 2. 去掉\n     同时改 2 个页面\n  3. Type something.\n────────────────────\n  4. Chat about this\n\nEnter to select · ↑/↓ to navigate · Esc to cancel", question: "旧入口要保留吗？", labels: "保留|去掉|Type something.|Chat about this", cursor: 1},
		{name: "claude trust", text: " Security guide\n\n   No, exit\n ❯ Yes, I trust this folder\n\n Enter to confirm · Esc to cancel", question: "Security guide", labels: "No, exit|Yes, I trust this folder", cursor: 1, approval: true},
		{name: "answered choice above the input box", text: "❯ 1. Yes\n  2. No\n" + box},
		{name: "quoted list", text: "⏺ 两种做法：\n\n  1. 保留\n  2. 去掉\n" + box},
		{name: "login", text: "Select login method:\n\n ❯ 1. Claude account with subscription\n   2. Console account", question: "Select login method:", labels: "Claude account with subscription|Console account"},
		{name: "login code", text: "Browser didn't open? Use the url below\n\nhttps://example.com\n\nPaste code here if prompted >", other: true},
		{name: "press enter", text: "Login successful. Press Enter to continue…", other: true},
		{name: "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := tc.text
			if tc.file != "" {
				b, err := os.ReadFile(filepath.Join("testdata/screens", tc.file+".txt"))
				if err != nil {
					t.Fatal(err)
				}
				text = string(b)
			}
			ask, other := ReadScreen(text)
			if other != tc.other || (ask == nil) != (tc.labels == "") {
				t.Fatalf("ask %+v, other %v", ask, other)
			}
			if ask == nil {
				return
			}
			var labels []string
			for _, o := range ask.Options {
				labels = append(labels, o.Label)
			}
			if ask.Question != tc.question || strings.Join(labels, "|") != tc.labels || ask.Cursor != tc.cursor || ask.Approval != tc.approval || ask.ID == "" {
				t.Fatalf("%+v", ask)
			}
		})
	}
	ask, _ := ReadScreen("旧入口要保留吗？\n\n❯ 1. 保留 (Recommended)\n     跳到新页面\n  2. Type something.")
	moved, _ := ReadScreen("旧入口要保留吗？\n\n  1. 保留 (Recommended)\n     跳到新页面\n❯ 2. Type something else")
	other, _ := ReadScreen("旧入口要删除吗？\n\n❯ 1. 保留 (Recommended)\n     跳到新页面\n  2. Type something.")
	if !ask.Options[0].Recommended || ask.Options[0].Detail != "跳到新页面" || !ask.Options[1].Write || ask.ID != moved.ID || ask.ID == other.ID {
		t.Fatalf("%+v %+v %+v", ask, moved, other)
	}
}

func TestScreenApprovalPending(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("testdata/screens", "pi-approval.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		screen string
		want   bool
	}{
		{"pi allow dialog", string(fixture), true},
		{"pi allow dialog with cursor on deny", " Allow bash?\n\n   echo hi\n\n   Allow\n → Deny\n\n ↑↓ navigate  enter select  escape/ctrl+c cancel", true},
		{"plain output mentions Allow and Deny", "The prompt says:\n\n  Allow bash?\n\n  Allow\n  Deny\n\nThe answer is recorded.", false},
		{"fake options without key hints", " Allow bash?\n\n   echo hi\n\n → Allow\n   Allow all for this session\n   Deny", false},
		{"cursor and hints without permission question", " Pick a color:\n\n → Allow\n   Deny\n\n ↑↓ navigate  enter select  escape/ctrl+c cancel", false},
		{"numbered question is not pi approval", "旧入口要保留吗？\n\n❯ 1. 保留\n  2. 去掉\n\nEnter to select · Esc to cancel", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScreenApprovalPending(tc.screen); got != tc.want {
				t.Fatalf("ScreenApprovalPending = %v, want %v", got, tc.want)
			}
		})
	}
	// The read-only detector must not turn Pi's terminal dialog into a
	// structured, clickable Ask.
	if ask, other := ReadScreen(string(fixture)); ask != nil || other {
		t.Fatalf("ReadScreen on pi allow dialog = %+v, %v; want nil,false", ask, other)
	}
}

func TestArguments(t *testing.T) {
	SetHookCommand("superiud")
	defer SetHookCommand("")
	const id = "018cc251-f400-7000-8000-000000000001"
	join := func(s Spec) (string, string) {
		args, record := s.arguments("/missing")
		for i, a := range args {
			if a == "--settings" {
				args = append(args[:i:i], args[i+2:]...)
				break
			}
		}
		return strings.Join(args, " "), record
	}
	for _, tc := range []struct {
		spec Spec
		want string
	}{
		{Spec{Agent: "codex", Model: "m", Effort: "high"}, "--no-daemon -m m -c model_reasoning_effort=high"},
		{Spec{Agent: "codex", Resume: id}, "--no-daemon resume " + id},
		{Spec{Agent: "agy", Model: "m", Effort: "low", Resume: id}, "--model m --effort low --conversation " + id},
		{Spec{Agent: "pi", Model: "m", Effort: "low", Lead: true}, "--model m --thinking low --tools read,bash,grep,find,ls"},
		{Spec{Agent: "claude", Resume: id, Model: "m", Lead: true}, "--resume " + id + " --model m --allowedTools TaskCreate,TaskGet,TaskList,TaskUpdate --disallowedTools Edit,Write,NotebookEdit,Agent,Task"},
	} {
		if got, _ := join(tc.spec); got != tc.want {
			t.Errorf("%+v: %s", tc.spec, got)
		}
	}
	if args, record := join(Spec{Agent: "claude"}); !sessionID.MatchString(record) || !strings.HasPrefix(args, "--session-id "+record) || strings.Contains(args, "disallowed") {
		t.Error(args, record)
	}
	for lead, want := range map[bool]bool{true: true, false: false} {
		if got := strings.Contains(HookSettings("superiud", lead), `"matcher":"Bash","hooks":[{"type":"command","command":"superiud guard"`); got != want {
			t.Error(lead, HookSettings("superiud", lead))
		}
	}
	for _, s := range []Spec{{Agent: "sh"}, {Agent: "pi", Model: "--x"}, {Agent: "pi", Model: "a b"}, {Agent: "pi", Effort: "most"}, {Agent: "pi", Resume: "../x"}} {
		if s.Check() == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func TestParseLead(t *testing.T) {
	parse := func(stdin string, args ...string) (rpc.Request, error) {
		return parseLead(args, strings.NewReader(stdin))
	}
	q, err := parse("写清\n目标\n", "start", "--agent", "codex", "--model=gpt-6.3-astra", "--effort", "high", "登录 限流", "--file", "-")
	if err != nil || q != (rpc.Request{Op: "lead", Event: "start", Agent: "codex", Model: "gpt-6.3-astra", Effort: "high", Title: "登录 限流", Text: "写清\n目标"}) {
		t.Fatalf("%+v %v", q, err)
	}
	q, err = parse("", "start", "--read-only", "--agent", "agy", "查", "找到入口")
	if err != nil || !q.ReadOnly || q.Title != "查" || q.Text != "找到入口" {
		t.Fatalf("%+v %v", q, err)
	}
	q, err = parse("", "send", "3", "--", "--再快点")
	if err != nil || q.Item != "3" || q.Text != "--再快点" {
		t.Fatalf("%+v %v", q, err)
	}
	q, err = parse("", "read", "main", "--limit", "5")
	if err != nil || q.Item != "main" || q.Limit != 5 {
		t.Fatalf("%+v %v", q, err)
	}
	for _, args := range [][]string{
		{}, {"done", "3"}, {"answer", "3", "1"}, {"start", "--agent", "codex", "标题"}, {"start", "标题", "说明"}, {"start", "--agent"},
		{"start", "--agent", "codex", "--yolo", "标题", "说明"}, {"start", "--agent", "codex", "没加 引号", "的", "标题"},
		{"status", "x", "y"}, {"read", "3", "--limit", "0"}, {"send", "3", "--file", "/etc/passwd"}, {"remember"},
		{"projects", "x"}, {"projects", "--limit", "3"}, {"status", ""}, {"status", "--file", "-"},
		{"tell"}, {"tell", "p"}, {"tell", "p", "a", "b"}, {"tell", "", "a"}, {"tell", "p", " "},
		{"tell", "p", "--file", "path"}, {"tell", "p", "--file", "-"}, {"tell", "p", "a", "--file", "-"},
		{"tell", "p", "a", "--read-only"}, {"tell", "p", "a", "--agent="}, {"tell", "p", "a", "--model"},
		{"read", "p#3", "--limit", "x"}, {"stop", "p", "3"}, {"remember", "a", "b"},
	} {
		if q, err := parse("", args...); err == nil {
			t.Errorf("%q accepted as %+v", args, q)
		}
	}
}

func TestLeadWaitRefusedLocally(t *testing.T) {
	// No daemon is listening, and --file must never cause a read from stdin.
	dir := t.TempDir()
	for _, terminal := range []string{"", "main"} {
		t.Setenv("HC_TERMINAL_ID", terminal)
		for _, args := range [][]string{{"wait"}, {"wait", "3"}, {"wait", "--file", "-"}} {
			var out bytes.Buffer
			err := lead(dir, args, nil, &out)
			if err == nil || err.Error() != leadWaitReason || out.Len() != 0 {
				t.Fatalf("%q: %v %q", args, err, out.String())
			}
		}
	}
}

// The caller's terminal determines whether a named status is allowed.
func TestLeadProjectCommands(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	launch(t, dir, server.Runner{
		Start:    func(spec harness.Spec) (string, error) { return spec.Root, nil },
		Terminal: func(handle string) string { return handle },
	})
	root := t.TempDir()
	p := local(t, dir, rpc.Request{Op: "create", Name: "x", Root: root})
	local(t, dir, rpc.Request{Op: "start", Project: p.ID, Agent: "claude"})
	t.Setenv("HC_TERMINAL_ID", root)
	for _, args := range [][]string{{"status", "x"}, {"projects"}, {"tell", "x", "任务"}} {
		var out bytes.Buffer
		err := lead(dir, args, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), "只有 SuperIU 助手") || out.Len() != 0 {
			t.Fatalf("%q in project: %v %q", args, err, out.String())
		}
	}
	assistant, ok := p.State.Home()
	if !ok {
		t.Fatal("assistant missing")
	}
	local(t, dir, rpc.Request{Op: "start", Project: assistant.ID, Agent: "claude"})
	t.Setenv("HC_TERMINAL_ID", assistant.Root)
	var out bytes.Buffer
	if err := lead(dir, []string{"status", "x"}, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), "还没有任务") {
		t.Fatal(err, out.String())
	}
}

func TestParseAssistantCommands(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want rpc.Request
	}{
		{[]string{"projects"}, rpc.Request{Event: "projects"}},
		{[]string{"status"}, rpc.Request{Event: "status"}},
		{[]string{"status", "x"}, rpc.Request{Event: "status", Item: "x"}},
		{[]string{"tell", "项目 A", "做完"}, rpc.Request{Event: "tell", Item: "项目 A", Text: "做完"}},
		{[]string{"tell", "--agent", "codex", "项目 A", "--model=M", "--effort", "high", "--file", "-"},
			rpc.Request{Event: "tell", Item: "项目 A", Agent: "codex", Model: "M", Effort: "high", Text: "目标\n  细节\n"}},
		{[]string{"read", "项目 A", "--limit", "20"}, rpc.Request{Event: "read", Item: "项目 A", Limit: 20}},
		{[]string{"read", "A#B#3"}, rpc.Request{Event: "read", Item: "A#B#3"}},
		{[]string{"stop", "项目 A"}, rpc.Request{Event: "stop", Item: "项目 A"}},
		{[]string{"remember", "记住"}, rpc.Request{Event: "remember", Text: "记住"}},
	} {
		tc.want.Op = "lead"
		got, err := parseLead(tc.args, strings.NewReader("目标\n  细节\n\n"))
		if err != nil || got != tc.want {
			t.Errorf("%q: %+v %v, want %+v", tc.args, got, err, tc.want)
		}
	}
}

func TestGuard(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for command, want := range map[string]verdict{
		`superiud lead wait`:                 refused,
		`superiud lead 'wa'"it" 3`:           refused,
		`'` + exe + `' lead wait --all`:      refused,
		`sleep 2`:                            refused,
		`hc wait thread`:                     refused,
		`wait`:                               refused,
		`pwd && /bin/sleep 3`:                refused,
		`cat log | hc wait 3`:                refused,
		`ls || env X=1 timeout 30 hc wait 2`: refused,
		`command sleep 10`:                   refused,
		`bash -lc 'superiud lead wait 3'`:    refused,
		`sh -c 'while true; do superiud lead status; sleep 1; done'`: refused,
		`while true; do superiud lead status; done`:                  refused,
		`until hc status; do sleep 1; done`:                          refused,
		`for i in 1 2 3; do superiud lead read 3; done`:              refused,
		`watch -n1 'superiud lead status'`:                           refused,
		`tail -f log`:                                                refused,
		`superiud lead status; sleep 1; superiud lead status`:        refused,
		"superiud lead read 3\nhc wait 3":                            refused,
		`superiud lead send 3 "$(sleep 1)"`:                          refused,
		"superiud lead send 3 --file - <<'EOF'\n目标\nEOF\nsleep 1":    refused,

		`superiud lead status wait`:                              dispatching,
		`superiud lead read 3 --limit 10`:                        dispatching,
		`superiud lead start --agent pi wait 'sleep 1; hc wait'`: dispatching,
		`superiud lead send 3 "不要用 superiud lead wait"`:          dispatching,
		"superiud lead tell p --file - <<'EOF'\nwhile true; do sleep 2; hc wait; done\nsuperiud lead wait\nEOF": dispatching,
		`rg 'sleep|hc wait|superiud lead wait' cmd | head`:                                                      reading,
		`git grep "while true; do sleep 2; done"`:                                                               reading,
		`cat sleep wait`: reading,

		"superiud lead tell \"项目 A\" --file - <<'EOF'\n做完再回报\nEOF": dispatching,
		"superiud lead tell p --file=- <<\"EOF\"\n多行\n目标\nEOF":     dispatching,
		"superiud lead tell p --file - <<EOF\n目标\nEOF":             refused,
		"superiud lead tell p 目标 <<'EOF'\n目标\nEOF":                 refused,
		`superiud lead status`:                  dispatching,
		`superiud lead send 3 "再快点；不要停 && 'x'"`: dispatching,
		`'` + exe + `' lead stop 3`:             dispatching,
		"superiud lead start --agent codex \"标题\" --file - <<'EOF'\n跑 `go test` > out; $(x)\nEOF": dispatching,
		"superiud lead start --agent codex \"标题\" --file - <<EOF\n$(rm -rf x)\nEOF":               refused,
		"superiud lead status <<'EOF'\na\nEOF\nrm -rf x":                                          refused,
		"superiud lead send 3 --file=- << \"EOF\"\na && $(id)\nEOF":                               dispatching,
		"superiud lead send 3 --file - <<'EOF'\ra\nEOF\ra\nrm x\nEOF":                             refused,
		"superiud lead send 3 --file - <<'EOF'\r\na\nEOF\r\nrm x\nEOF":                            refused,
		"superiud lead send 3 --file - <<'EOF'\na\nEOF\nrm x\nEOF":                                refused,
		"superiud lead send 3 --file - 2<<'EOF'\na\nEOF":                                          refused,
		"superiud lead status <<'EOF'\na\nEOF":                                                    refused,
		"superiud lead status\nrm -rf x":                                                          refused,
		`superiud lead status; rm -rf x`:                                                          refused,
		`superiud lead status | sh`:                                                               refused,
		`superiud lead send 3 "$(cat secret)"`:                                                    refused,
		`superiud lead send 3 "ok"$(id)`:                                                          refused,
		"superiud lead send 3 \"ok `id`\"":                                                        refused,
		`superiud lead send 3 '$(id) > out'`:                                                      dispatching,
		"superiud lead send 3 `id`":                                                               refused,
		`superiud bridge`:                                                                         refused,
		`/tmp/superiud lead status`:                                                               refused,
		`X=1 superiud lead status`:                                                                refused,
		`cat README.md`:                                                                           reading,
		`rg -n "func main" src | head -20`:                                                        reading,
		`git -C app log --oneline -5 && git status`:                                               reading,
		`git diff HEAD~1 -- 'a b.go'`:                                                             reading,
		`find . -name '*.go'`:                                                                     reading,
		`ls -la; pwd`:                                                                             reading,
		`cat a > b`:                                                                               refused,
		`cat a 2>/dev/null`:                                                                       refused,
		`cat a 2>&1`:                                                                              refused,
		`cat a &>>log`:                                                                            refused,
		`cat a > >(tee out)`:                                                                      refused,
		`cat <<<"$(id)"`:                                                                          refused,
		`cat a | head -1 >>b`:                                                                     refused,
		`cat <(id)`:                                                                               refused,
		`cat a &`:                                                                                 refused,
		`cat a |& tee b`:                                                                          refused,
		`cat $HOME/.ssh/id`:                                                                       refused,
		`echo hi | tee b`:                                                                         refused,
		`find . -delete`:                                                                          refused,
		`find . -exec rm {} +`:                                                                    refused,
		`find . -f'print' out`:                                                                    refused,
		`find . -fprintf out '%f'`:                                                                refused,
		`find . -fls out`:                                                                         refused,
		`find . -execdir sh -c 'touch out' ';'`:                                                   refused,
		`find . -?elete`:                                                                          refused,
		`rg --pre sh x`:                                                                           refused,
		`rg --pre=sh x`:                                                                           refused,
		`rg --hostname-bin=sh x`:                                                                  refused,
		`tree -aoout`:                                                                             refused,
		`tree -o out`:                                                                             refused,
		`tree -? out`:                                                                             refused,
		`tree -a ./src/*`:                                                                         reading,
		`file -bC -m magic`:                                                                       refused,
		`file --comp -m magic`:                                                                    refused,
		`git diff --output=x`:                                                                     refused,
		`git diff --outp=x`:                                                                       refused,
		`git diff --out''put=x`:                                                                   refused,
		"git diff \"--out\\\nput=x\"":                                                             refused,
		`git log --output out`:                                                                    refused,
		`git show --ext-diff`:                                                                     refused,
		`git grep --open-files=sh x`:                                                              refused,
		`git grep -nOsh x`:                                                                        refused,
		`git -C c* status`:                                                                        refused,
		`git log -Scontext --oneline`:                                                             reading,
		`git -c core.pager=sh log`:                                                                refused,
		`git commit -am x`:                                                                        refused,
		`git push`:                                                                                refused,
		`git grep -Osh x`:                                                                         refused,
		`go test ./...`:                                                                           refused,
		`c\at a`:                                                                                  refused,
		`cat "a`:                                                                                  refused,
		`| cat`:                                                                                   refused,
		``:                                                                                        refused,
	} {
		if got := checkCommand(command); got != want {
			t.Errorf("%q: %v, want %v", command, got, want)
		}
		in, _ := json.Marshal(map[string]any{"tool_input": map[string]string{"command": command}})
		var out bytes.Buffer
		if err := guard(bytes.NewReader(in), &out); err != nil {
			t.Fatal(err)
		}
		text := map[verdict]string{refused: `"permissionDecision":"deny"`, dispatching: `"permissionDecision":"allow"`}[want]
		if text == "" && out.Len() != 0 || !strings.Contains(out.String(), text) {
			t.Errorf("%q: %s", command, out.String())
		}
		switch command {
		case "superiud lead wait", "sleep 2", "hc wait thread", "while true; do superiud lead status; done":
			for _, hint := range []string{"结束当前轮", "继续打字", "自动回报", "唤醒"} {
				if !strings.Contains(out.String(), hint) {
					t.Errorf("%q: missing %q in %s", command, hint, out.String())
				}
			}
		}
	}
	var out bytes.Buffer
	if guard(strings.NewReader("not JSON"), &out) != nil || !strings.Contains(out.String(), "deny") {
		t.Fatal("unreadable event allowed", out.String())
	}
}

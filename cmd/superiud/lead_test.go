package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/rpc"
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
		{"status", "x"}, {"read", "3", "--limit", "0"}, {"send", "3", "--file", "/etc/passwd"}, {"remember"},
	} {
		if q, err := parse("", args...); err == nil {
			t.Errorf("%q accepted as %+v", args, q)
		}
	}
}

func TestGuard(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for command, want := range map[string]verdict{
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
	}
	var out bytes.Buffer
	if guard(strings.NewReader("not JSON"), &out) != nil || !strings.Contains(out.String(), "deny") {
		t.Fatal("unreadable event allowed", out.String())
	}
}

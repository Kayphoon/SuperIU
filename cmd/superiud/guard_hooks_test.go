package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
)

func TestBlocksWait(t *testing.T) {
	for _, command := range []string{
		`sleep 1`, `hc wait 2`, `superiud lead 'wa'"it" 2`, `'/a b/superiud' lead wait`,
		`/bin/sleep 2 && echo ok`, `pwd || /usr/bin/env FOO=1 command hc --json wait 2`,
		`cat x | timeout -k 1 10 hc --on dev wait 2`, `bash -lc 'hc wait 2'`,
		`sh -c 'while true; do superiud lead status; done'`, `while :; do date; done`,
		`tail --follow=name log`, `until false; do :; done`, `tail -f somefile`,
		`tail -fn 20 log`, `tail -fn20 log`, `tail -F log`, `tail -qfn20 log`, `tail -vF log`,
		`tail -qFvn 20 -- log`, `tail -n 20 -f log`, `tail -20f log`, `tail --follow log`,
		`tail --follow=descriptor log`, `tail --fol=name log`, `sh -c 'tail -f log | grep ok'`,
		`until superiud lead read 3 | grep done; do :; done`, `watch -n 2 hc status`,
		`for i in 1 2; do superiud lead status; done`, `echo "$(sleep 2)"`, "echo `hc wait x`",
		"pwd\n# more\n(sleep 1)", "superiud lead send 3 --file - <<'END'\nok\nEND\nhc wait 3",
	} {
		if !blocksWait(command) {
			t.Errorf("missed %q", command)
		}
	}
	for _, command := range []string{
		`echo sleep 1`, `command -v sleep`, `rg 'sleep|hc wait|superiud lead wait' .`,
		`echo '$(sleep 2)'`, `echo "a; hc wait"`, `pwd # sleep 3`, `sleepy`, `hc status`,
		`superiud lead read 3 --limit 5`, `superiud lead status wait`, `git diff && go test ./...`,
		`for f in *.go; do cat "$f"; done`, `while read -r line; do echo "$line"; done`,
		`tail -n 10 log`, `tail -- -f`, `until true; do echo hello; done`,
		`tail -n 20 log`, `tail -qn20 ./file-f`, `tail --lines=20 'log -fn 20'`, `tail ./-F`,
		`tail -n 20 -- -fn -F --follow=name`, `echo 'tail -fn 20 log'`, `tail --file-name`,
		`superiud lead send 3 'tail -fn 20 log'`, "superiud lead tell p --file - <<'EOF'\ntail -F log\nEOF",
		`superiud lead send 3 'while true; do sleep 1; done'`, `sh -c 'echo sleep 2'`,
		"'/a b/superiud' lead tell p --file - <<'EOF'\nsleep 2\nhc wait 3\n$(sleep 4)\nEOF",
	} {
		if blocksWait(command) {
			t.Errorf("false positive %q", command)
		}
	}
}

// A disposable hc hands its actual argv to a CLI stand-in. Parse the native
// config and run the installed hook, without invoking an agent or a model.
func TestGuardedStart(t *testing.T) {
	node, _ := exec.LookPath("node")
	if err := exec.Command("/usr/bin/python3", "-c", "import tomllib").Run(); err != nil {
		t.Skip("CLI stand-ins require Python 3.11 or newer")
	}
	home := filepath.Join(t.TempDir(), "test user's home")
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "super iu")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("NODE", node)
	t.Setenv("SUPERIU_HC_SESSION", "guard-test")
	const hc = `#!/bin/sh
while [ "$#" -gt 0 ] && [ "$1" != -- ]; do shift; done
shift
exec "$@" 2>"$HOME/errors"
`
	if err := os.WriteFile(filepath.Join(bin, "hc"), []byte(hc), 0700); err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	start := guardedStart(home, "SUPERIU_HOME="+quote(home)+" "+quote(exe))
	for _, agent := range []string{"pi", "codex", "agy"} {
		if agent == "pi" && node == "" {
			t.Run("pi", func(t *testing.T) { t.Skip("Pi extension requires Node") })
			continue
		}
		if err := os.WriteFile(filepath.Join(bin, agent), []byte(guardHost), 0700); err != nil {
			t.Fatal(err)
		}
		for _, resume := range []string{"", "018cc251-f400-7000-8000-000000000001"} {
			marker := filepath.Join(home, agent+resume+".passed")
			t.Setenv("GUARD_MARKER", marker)
			_, err := start(harness.Spec{Root: home, Lead: true, Agent: agent, Resume: resume})
			if _, statErr := os.Stat(marker); statErr != nil || !errors.Is(err, harness.ErrNotSent) {
				log, _ := os.ReadFile(filepath.Join(home, "errors"))
				t.Fatalf("%s resume=%q: %v %s", agent, resume, err, log)
			}
		}
	}
	if opts, err := guardOptions(home, "superiud", "claude"); err != nil || len(opts) != 0 {
		t.Fatal("extra Claude options", opts, err)
	}
}

const guardHost = `#!/usr/bin/python3
import json, os, subprocess, sys, tomllib
from pathlib import Path
agent = Path(sys.argv[0]).name
args = sys.argv[1:]
if args == ['--help']:
    print('--session-id')
    sys.exit(0)
assert not any('bypass' in a or 'trust' in a for a in args)
cases = {'sleep 1': True, 'hc wait 3': True, 'superiud lead wait': True,
         'while true; do hc status; done': True, 'bash -lc "sleep 5"': True,
         'tail -fn 20 log': True, 'tail -F log': True, 'tail -qfn20 log': True, 'tail --follow=name log': True,
         'tail -n 20 log': False, 'tail ./-fn': False, 'tail -- -F': False, 'superiud lead send 3 "tail -fn 20 log"': False,
         'superiud lead read 2': False, 'superiud lead status': False,
         'go test ./...': False, 'superiud lead send 3 "hc wait; sleep 2"': False,
         "superiud lead start --agent pi title --file - <<'EOF'\nsleep 5\nEOF": False}
if agent == 'pi':
    source = Path(args[args.index('--extension')+1]).read_text()
    script = '''
    import assert from 'node:assert/strict';
    const ext = await import('data:text/javascript;base64,' + Buffer.from(process.argv[1]).toString('base64'));
    let check;
    ext.default({on(event, fn){assert.equal(event, 'tool_call'); check = fn}});
    assert.equal(await check({toolName:'read', input:{command:'sleep 1'}}), undefined);
    for (const [command, deny] of Object.entries(JSON.parse(process.argv[2]))) {
      const result = await check({toolName:'bash', input:{command}});
      if (deny) assert.ok(result.block && result.terminate && result.reason.includes('自动回报'));
      else assert.equal(result, undefined);
    }
    '''
    subprocess.run([os.environ['NODE'], '--input-type=module', '-e', script, source, json.dumps(cases)], check=True)
else:
    if agent == 'codex':
        config = tomllib.loads(args[args.index('-c')+1])['hooks']
        matcher = '^Bash$'
    else:
        assert agent == 'agy' and '--no-server' in args
        root = Path(args[args.index('--add-dir')+1])
        assert root.parent == Path.home() and list(root.iterdir()) == [root/'.agents']
        config = json.loads((root/'.agents/hooks.json').read_text())['superiu-wait']
        assert config['enabled']
        matcher = '^run_command$'
    group, = config['PreToolUse']
    assert group['matcher'] == matcher
    hook, = group['hooks']
    for command, deny in cases.items():
        event = {'tool_input':{'command':command}} if agent == 'codex' else {'toolCall':{'name':'run_command','args':{'CommandLine':command}}}
        reply = json.loads(subprocess.check_output(['/bin/sh','-c',hook['command']], input=json.dumps(event).encode(), timeout=5))
        if not deny:
            assert reply == {}, reply
        elif agent == 'codex':
            out = reply['hookSpecificOutput']
            assert out['hookEventName'] == 'PreToolUse' and out['permissionDecision'] == 'deny' and '自动回报' in out['permissionDecisionReason']
        else:
            assert reply['decision'] == 'deny' and '自动回报' in reply['reason']
Path(os.environ['GUARD_MARKER']).touch(exist_ok=False)
sys.exit(2) # End the fake run before HC asks for a live terminal.
`

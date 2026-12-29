package main

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// An isolated Core starts four stand-ins via the production adapters. Each
// runs only the two note examples from its actual brief, without a PATH.
func TestHCNote(t *testing.T) {
	if os.Getenv("SUPERIU_HC_INTEGRATION") != "1" {
		t.Skip("set SUPERIU_HC_INTEGRATION=1 on a machine for tests")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, ".local/bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".local/bin/hc"), filepath.Join(bin, "hc")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "superiud"), ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	agents := []string{"claude", "codex", "pi", "agy"}
	for _, agent := range agents {
		if err := os.WriteFile(filepath.Join(bin, agent), []byte(`#!/usr/bin/python3
import os, sys, subprocess
print('\033]7501;state=idle\033\\', flush=True)
for line in sys.stdin:
    if line.startswith('SUPERIU_HOME=') and ' note --' in line:
        os.environ.pop('SUPERIU_HOME', None)
        os.environ['PATH'] = '/nonexistent'
        result = subprocess.run(['/bin/sh', '-c', line], capture_output=True)
        if result.returncode:
            with open('note.error', 'wb') as log:
                log.write(result.stderr)
`), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "XDG_DATA_HOME"} {
		t.Setenv(k, tmp)
	}
	h := &hcTest{t: t, tmp: tmp, root: tmp, bin: bin, dir: filepath.Join(tmp, "data")}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("SUPERIU_HC_SESSION", "superiu-test-"+strings.ToLower(rand.Text()[:10]))
	t.Setenv("SUPERIU_HOME", h.dir)
	t.Setenv("SUPERIU_KEY_FILE", "")
	if err := os.Unsetenv("SUPERIU_KEY_FILE"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.down(); h.core("stop") })
	h.up()
	project := h.call(rpc.Request{Op: "create", Name: "notes", Root: h.root}).ID
	for _, agent := range agents {
		r := h.call(rpc.Request{Op: "start", Project: project, Title: agent, Agent: agent, ReadOnly: true, Text: "检查"})
		if r.Error != "" {
			t.Fatal(agent, r.Error)
		}
		h.wait(agent+" note", func(_ projects.Project, live map[string]rpc.Live) bool {
			v := live[r.ID]
			if data, err := os.ReadFile(filepath.Join(h.root, "note.error")); err == nil {
				t.Fatal(agent, string(data))
			}
			return v.Step == "正在验证" && len(v.Todos) == 2 && v.Todos[1].State == "done"
		})
		t.Log(agent, "note and done delivered")
	}
}

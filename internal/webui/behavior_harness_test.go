package webui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type behaviorResultItem struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail any    `json:"detail"`
}

type behaviorReport struct {
	Total   int                  `json:"total"`
	Failed  int                  `json:"failed"`
	Results []behaviorResultItem `json:"results"`
}

// runBundledBehavior bundles a real TS/TSX test entry with the worktree's own
// esbuild and executes it under Node. It exercises actual state functions,
// stores, React components and lifecycle modules rather than source strings.
func runBundledBehavior(t *testing.T, testdataName, outFileName string, minCases int) behaviorReport {
	t.Helper()
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node binary not available for executable JS behavior test")
	}
	webDir, err := filepath.Abs("../../web")
	if err != nil {
		t.Fatalf("resolve web dir: %v", err)
	}
	if st, err := os.Stat(filepath.Join(webDir, "node_modules", "esbuild")); err != nil || !st.IsDir() {
		t.Skip("web/node_modules/esbuild not installed; skipping bundled JS behavior test")
	}
	tmp := t.TempDir()
	driverPath := filepath.Join(tmp, "driver.mjs")
	bundlePath := filepath.Join(tmp, "bundle.cjs")

	driver := `
import path from 'node:path';
import { createRequire } from 'node:module';
const [webDir, entry, outfile] = process.argv.slice(2);
const require = createRequire(path.join(webDir, 'package.json'));
const esbuild = require('esbuild');
esbuild.buildSync({
  entryPoints: [entry],
  bundle: true,
  platform: 'node',
  format: 'cjs',
  target: 'node20',
  jsx: 'automatic',
  outfile,
  nodePaths: [path.join(webDir, 'node_modules')],
  logLevel: 'warning',
});
`
	if err := os.WriteFile(driverPath, []byte(driver), 0o600); err != nil {
		t.Fatalf("write esbuild driver: %v", err)
	}

	entrySrc, err := os.ReadFile(filepath.Join("testdata", testdataName))
	if err != nil {
		t.Fatalf("read embedded behavior entry %s: %v", testdataName, err)
	}
	// Place entry inside t.TempDir(); replace @WEB@ placeholder with absolute web/src paths
	// so module resolution is independent of cwd.
	src := strings.ReplaceAll(string(entrySrc), "@WEB@", filepath.ToSlash(filepath.Join(webDir, "src")))
	entryPath := filepath.Join(tmp, "entry.tsx")
	if err := os.WriteFile(entryPath, []byte(src), 0o600); err != nil {
		t.Fatalf("write behavior entry: %v", err)
	}

	buildCmd := exec.Command(nodeBin, driverPath, webDir, entryPath, bundlePath)
	buildCmd.Dir = webDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("esbuild behavior bundle failed: %v\n%s", err, out)
	}

	runCmd := exec.Command(nodeBin, bundlePath)
	runCmd.Dir = webDir
	doneCh := make(chan struct {
		out []byte
		err error
	}, 1)
	go func() {
		out, err := runCmd.CombinedOutput()
		doneCh <- struct {
			out []byte
			err error
		}{out, err}
	}()
	var runOut []byte
	select {
	case res := <-doneCh:
		runOut = res.out
		if res.err != nil {
			t.Fatalf("behavior script exited with error: %v\n%s", res.err, runOut)
		}
	case <-time.After(90 * time.Second):
		if runCmd.Process != nil {
			_ = runCmd.Process.Kill()
		}
		t.Fatalf("behavior script timed out after 90s")
	}

	if outFileName != "" {
		_ = os.WriteFile(outFileName, runOut, 0o600)
	}

	lines := strings.Split(strings.TrimSpace(string(runOut)), "\n")
	var rep behaviorReport
	found := false
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") {
			if err := json.Unmarshal([]byte(line), &rep); err == nil {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatalf("no JSON report in behavior output:\n%s", runOut)
	}
	if rep.Total < minCases {
		t.Fatalf("behavior report had only %d cases (want >= %d): %+v", rep.Total, minCases, rep)
	}
	if rep.Failed != 0 {
		var failedLines []string
		for _, r := range rep.Results {
			if !r.Pass {
				b, _ := json.Marshal(r.Detail)
				failedLines = append(failedLines, r.Name+": "+string(b))
			}
		}
		t.Fatalf("%d/%d executable behavior checks failed:\n%s", rep.Failed, rep.Total, strings.Join(failedLines, "\n"))
	}
	return rep
}

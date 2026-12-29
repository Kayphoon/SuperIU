package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTidyCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", home)
	t.Setenv("PATH", filepath.Join(home, "bin")+":"+os.Getenv("PATH"))
	// Check every argument, including the empty tool list. The data is
	// read from stdin and must never appear on the command line.
	const fake = `#!/bin/sh
set -eu
test "$#" = 13
test "$1" = -p && test "$2" = --model && test "$3" = "$EXPECT_MODEL" || exit 1
test "$4" = --output-format && test "$5" = json && test "$6" = --tools && test -z "$7" || exit 1
test "$8" = --strict-mcp-config && test "$9" = --no-session-persistence || exit 1
shift 9
test "$1" = --disable-slash-commands && test "$2" = --safe-mode || exit 1
test "$3" = --system-prompt && test "$4" = "只整理" || exit 1
test -z "$(ls -A)"
pwd > "$HOME/dir"
test "$(cat)" = "资料
第二行"
echo '{"result":"- 已验证","modelUsage":{"resolved":{"outputTokens":6},"other":{"outputTokens":1}},"usage":{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":30,"output_tokens":7},"total_cost_usd":0.012}'
`
	write := func(dir, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	local, bin := filepath.Join(home, ".local/bin"), filepath.Join(home, "bin")
	write(local, fake)
	write(bin, "#!/bin/sh\nexit 1\n")
	for _, model := range []string{"", "other-model"} {
		t.Setenv("SUPERIU_TIDY_MODEL", model)
		if model == "" {
			t.Setenv("EXPECT_MODEL", "haiku")
		} else {
			if err := os.Remove(filepath.Join(local, "claude")); err != nil {
				t.Fatal(err)
			}
			write(bin, fake)
			t.Setenv("EXPECT_MODEL", model)
		}
		got, err := Tidy(t.Context(), "只整理", "资料\n第二行")
		if err != nil || got != (TidyResult{Text: "- 已验证", Model: "resolved", InputTokens: 60, OutputTokens: 7, CostUSD: 0.012}) {
			t.Fatal(got, err)
		}
		b, err := os.ReadFile(filepath.Join(home, "dir"))
		if err != nil {
			t.Fatal(err)
		}
		dir := strings.TrimSpace(string(b))
		if _, err = os.Stat(dir); !strings.HasPrefix(filepath.Base(dir), "superiu-tidy-") || !errors.Is(err, os.ErrNotExist) {
			t.Fatal(dir, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Tidy(ctx, "s", "p"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTidyResponse(t *testing.T) {
	for _, bad := range []string{`not json`, `{}`, `{"result":" "}`, `{"result":"- 无效","is_error":true}`} {
		if _, err := tidyResult([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	got, err := tidyResult([]byte(`{"result":"无变化","model":"resolved","usage":{"input_tokens":42,"output_tokens":4}}`))
	if err != nil || got != (TidyResult{Text: "无变化", Model: "resolved", InputTokens: 42, OutputTokens: 4}) {
		t.Fatal(got, err)
	}
}

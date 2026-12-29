package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type TidyResult struct {
	Text, Model               string
	InputTokens, OutputTokens int
	CostUSD                   float64
}

// Tidy runs one tool-free request outside the project. Safe mode skips user
// hooks and CLAUDE.md without losing the user's sign-in as --bare would.
// Organization-managed hooks can still apply.
func Tidy(ctx context.Context, system, prompt string) (TidyResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	binary := "claude"
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		if path, err := exec.LookPath(filepath.Join(home, ".local/bin/claude")); err == nil {
			binary = path
		}
	}
	model := strings.TrimSpace(os.Getenv("SUPERIU_TIDY_MODEL"))
	if model == "" {
		model = "haiku"
	}
	dir, err := os.MkdirTemp("", "superiu-tidy-")
	if err != nil {
		return TidyResult{}, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, binary, "-p", "--model", model, "--output-format", "json",
		"--tools", "", "--strict-mcp-config", "--no-session-persistence", "--disable-slash-commands",
		"--safe-mode", "--system-prompt", system)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(prompt)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return TidyResult{}, ctx.Err()
	}
	if err != nil {
		return TidyResult{}, err
	}
	return tidyResult(out)
}

func tidyResult(out []byte) (TidyResult, error) {
	var response struct {
		Result  string
		Model   string
		IsError bool    `json:"is_error"`
		Cost    float64 `json:"total_cost_usd"`
		Usage   struct {
			Input      int `json:"input_tokens"`
			CacheRead  int `json:"cache_read_input_tokens"`
			CacheWrite int `json:"cache_creation_input_tokens"`
			Output     int `json:"output_tokens"`
		}
		ModelUsage map[string]struct {
			Output int `json:"outputTokens"`
		}
	}
	if json.Unmarshal(out, &response) != nil || response.IsError || strings.TrimSpace(response.Result) == "" {
		return TidyResult{}, errors.New("claude returned no valid result")
	}
	// The CLI normally reports resolved model IDs as keys, not the alias
	// passed to --model. Prefer the one that generated the most output.
	model := response.Model
	if model == "" {
		most := -1
		for id, usage := range response.ModelUsage {
			if usage.Output > most || usage.Output == most && id < model {
				model, most = id, usage.Output
			}
		}
	}
	u := response.Usage
	return TidyResult{
		Text: response.Result, Model: model,
		InputTokens: u.Input + u.CacheRead + u.CacheWrite, OutputTokens: u.Output,
		CostUSD: response.Cost,
	}, nil
}

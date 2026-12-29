package harness

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Capture the actual hc run vector without starting a Core or a real CLI.
func TestHCGuardArguments(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("SUPERIU_HC_SESSION", "guard-test")
	write := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("hc", `printf '%s\0' "$@" > "$HOME/argv"; exit 2`)
	const id = "018cc251-f400-7000-8000-000000000001"
	for _, agent := range []string{"pi", "codex", "agy"} {
		write(agent, `printf '%s' --session-id`)
		for _, resume := range []string{"", id} {
			for _, lead := range []bool{false, true} {
				spec := Spec{Root: home, Agent: agent, Lead: lead, Resume: resume, Model: "test", Effort: "high"}
				called := false
				_, err := HCStartWithGuard(spec, func(name string) ([]string, error) {
					called = true
					return []string{"--test-guard", name + " with spaces"}, nil
				})
				if !errors.Is(err, ErrNotSent) || called != lead {
					t.Fatalf("%+v: guard called=%t, %v", spec, called, err)
				}
				b, err := os.ReadFile(filepath.Join(home, "argv"))
				if err != nil {
					t.Fatal(err)
				}
				args := strings.Split(string(b), "\x00")
				i := slices.Index(args, "--")
				if i < 0 || args[i+1] != filepath.Join(bin, agent) || slices.Contains(args, "--test-guard") != lead ||
					lead && (args[i+2] != "--test-guard" || args[i+3] != agent+" with spaces") ||
					!slices.Contains(args, "test") || slices.Contains(args, id) != (resume != "") {
					t.Fatalf("%+v: %q", spec, args)
				}
			}
		}
	}
}

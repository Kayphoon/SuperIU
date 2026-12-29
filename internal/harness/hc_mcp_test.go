package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSpecCheckAgyACP(t *testing.T) {
	s := Spec{Root: "/tmp", Agent: "agy-acp", Model: "gemini-2.5-pro", Effort: "high"}
	if err := s.Check(); err != nil {
		t.Fatalf("Spec.Check rejected agy-acp: %v", err)
	}
	if Enforced("agy-acp") {
		t.Fatal("Enforced(agy-acp) should be false")
	}
}

func TestArgumentsMCPInjection(t *testing.T) {
	stateDir := t.TempDir()
	SetMCPCommand(`/usr/local/bin/superiud`, stateDir)
	defer SetMCPCommand("", "")

	t.Run("claude lead", func(t *testing.T) {
		args, _ := (Spec{Agent: "claude", Lead: true}).arguments("/missing")
		cfgIdx := slices.Index(args, "--mcp-config")
		if cfgIdx < 0 || cfgIdx+1 >= len(args) {
			t.Fatalf("missing --mcp-config in %v", args)
		}
		var parsed struct {
			MCPServers map[string]struct {
				Command string            `json:"command"`
				Args    []string          `json:"args"`
				Env     map[string]string `json:"env"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(args[cfgIdx+1]), &parsed); err != nil {
			t.Fatalf("invalid --mcp-config json: %v", err)
		}
		srv, ok := parsed.MCPServers["superiu"]
		if !ok || srv.Command != "/usr/local/bin/superiud" || !slices.Equal(srv.Args, []string{"mcp"}) || srv.Env["HC_TERMINAL_ID"] != "${HC_TERMINAL_ID}" {
			t.Fatalf("unexpected mcpServers.superiu: %+v", srv)
		}
		allowIdx := slices.Index(args, "--allowedTools")
		if allowIdx < 0 || allowIdx+1 >= len(args) {
			t.Fatalf("missing --allowedTools in %v", args)
		}
		allowed := strings.Split(args[allowIdx+1], ",")
		for _, tool := range []string{"mcp__superiu__memory_read", "mcp__superiu__memory_add", "mcp__superiu__memory_edit"} {
			if !slices.Contains(allowed, tool) {
				t.Errorf("lead claude missing %s in %v", tool, allowed)
			}
		}
	})

	t.Run("claude non-lead", func(t *testing.T) {
		args, _ := (Spec{Agent: "claude", Lead: false}).arguments("/missing")
		allowIdx := slices.Index(args, "--allowedTools")
		if allowIdx < 0 || allowIdx+1 >= len(args) {
			t.Fatalf("missing --allowedTools in %v", args)
		}
		allowed := strings.Split(args[allowIdx+1], ",")
		if !slices.Contains(allowed, "mcp__superiu__memory_read") {
			t.Errorf("non-lead claude missing memory_read in %v", allowed)
		}
		if slices.Contains(allowed, "mcp__superiu__memory_add") || slices.Contains(allowed, "mcp__superiu__memory_edit") {
			t.Errorf("non-lead claude should not have write memory tools: %v", allowed)
		}
	})

	t.Run("codex", func(t *testing.T) {
		args, _ := (Spec{Agent: "codex"}).arguments("/missing")
		want := `mcp_servers.superiu={command="/usr/local/bin/superiud",args=["mcp"],env_vars=["HC_TERMINAL_ID"],default_tools_approval_mode="approve"}`
		found := false
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-c" && args[i+1] == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing codex MCP -c flag in %v", args)
		}
	})

	t.Run("pi", func(t *testing.T) {
		args, _ := (Spec{Agent: "pi", Lead: true}).arguments("/missing")
		toolsIdx := slices.Index(args, "--tools")
		if toolsIdx < 0 || toolsIdx+1 >= len(args) || !strings.Contains(args[toolsIdx+1], "mcp__superiu__*") {
			t.Fatalf("expected --tools to include mcp__superiu__* in %v", args)
		}
		extIdx := slices.Index(args, "-e")
		wantPath := filepath.Join(stateDir, "pi-mcp-ext.mjs")
		if extIdx < 0 || extIdx+1 >= len(args) || args[extIdx+1] != wantPath {
			t.Fatalf("expected -e %s in %v", wantPath, args)
		}
		b, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("read pi extension: %v", err)
		}
		content := string(b)
		for _, sub := range []string{
			`typeof pi.registerMcpServer === "function"`,
			`pi.registerMcpServer("superiu"`,
			`command: "/usr/local/bin/superiud"`,
			`args: ["mcp"]`,
			`exposure: "direct"`,
		} {
			if !strings.Contains(content, sub) {
				t.Errorf("pi extension missing %q:\n%s", sub, content)
			}
		}
	})

	t.Run("agy no injection", func(t *testing.T) {
		args, _ := (Spec{Agent: "agy", Model: "m"}).arguments("/missing")
		if !slices.Equal(args, []string{"--model", "m"}) {
			t.Fatalf("agy should not receive MCP flags, got %v", args)
		}
	})
}

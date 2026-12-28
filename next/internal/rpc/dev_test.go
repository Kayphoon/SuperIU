package rpc

import (
	"os"
	"slices"
	"testing"
)

// Opt in from the actual desktop. This never creates a project or starts an agent.
func TestDevConnection(t *testing.T) {
	root := os.Getenv("SUPERIU_TEST_DEV_DIR")
	if root == "" {
		t.Skip("requires a configured SSH host dev and an existing project")
	}
	c := NewClient()
	defer c.Close()
	for i := 0; i < 2; i++ {
		r, err := c.Call(Request{Op: "snapshot"})
		if err != nil || r.Error != "" || r.State == nil || r.Revision == "" {
			t.Fatalf("snapshot failed: %v %s", err, r.Error)
		}
		found := false
		for _, p := range r.State.Projects {
			if p.Root == root && !p.Archived {
				found = true
			}
		}
		dirs, err := c.Call(Request{Op: "dirs", Root: root + "/.."})
		if !found || err != nil || !slices.Contains(dirs.Dirs, root) {
			t.Fatal("dev directory or project unavailable", err)
		}
		c.Close()
	}
}

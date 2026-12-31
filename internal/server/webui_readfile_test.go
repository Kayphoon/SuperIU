package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestReadFileRPC(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "demo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	id := created.ID
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	webUIWrite(t, filepath.Join(root, "sub", "hello.txt"), "line1\nline2\n")

	// Relative path.
	out := s.call(rpc.Request{Op: "readFile", Project: id, Path: "sub/hello.txt"})
	if out.Error != "" || out.ReadFileResult == nil {
		t.Fatalf("readFile: %+v", out)
	}
	r := out.ReadFileResult
	if r.FilePath != "sub/hello.txt" || r.Content != "line1\nline2\n" || r.Truncated || r.Binary || r.TotalLines != 2 {
		t.Fatalf("relative read = %+v", r)
	}
	// Top-level camelCase JSON shape.
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"filePath":"sub/hello.txt"`, `"content":"line1\nline2\n"`, `"truncated":false`, `"binary":false`, `"totalLines":2`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("response JSON missing %s: %s", want, data)
		}
	}

	// Absolute path inside the project root.
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: filepath.Join(root, "sub", "hello.txt")})
	if out.Error != "" || out.ReadFileResult == nil || out.ReadFileResult.FilePath != "sub/hello.txt" || out.ReadFileResult.Content != "line1\nline2\n" {
		t.Fatalf("absolute read = %+v", out)
	}

	// Traversal outside the project root.
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "../../../etc/passwd"})
	if out.Error == "" || out.ReadFileResult != nil {
		t.Fatalf("traversal accepted: %+v", out)
	}

	// Symlink pointing outside the project root.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	webUIWrite(t, outside, "outside secret\n")
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "escape.txt"})
	if out.Error == "" || out.ReadFileResult != nil {
		t.Fatalf("symlink escape accepted: %+v", out)
	}

	// Binary files are flagged without content.
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01, 0x02}, 0600); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "bin.dat"})
	if out.Error != "" || out.ReadFileResult == nil || !out.ReadFileResult.Binary || out.ReadFileResult.Content != "" || out.ReadFileResult.TotalLines != 0 {
		t.Fatalf("binary read = %+v", out)
	}

	// Large text files are truncated to 256 KiB instead of failing.
	big := strings.Repeat("0123456789\n", 30000) // 330000 bytes
	webUIWrite(t, filepath.Join(root, "big.txt"), big)
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "big.txt"})
	if out.Error != "" || out.ReadFileResult == nil || !out.ReadFileResult.Truncated || len(out.ReadFileResult.Content) != 256<<10 || out.ReadFileResult.Binary {
		t.Fatalf("large read = %+v (len=%d)", out, len(out.ReadFileResult.Content))
	}
	if out.ReadFileResult.TotalLines == 0 {
		t.Fatal("large read lost totalLines")
	}

	// Missing file.
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "missing.txt"})
	if out.Error == "" || out.ReadFileResult != nil {
		t.Fatalf("missing file accepted: %+v", out)
	}
	// Directory is not a regular file.
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "."})
	if out.Error == "" || out.ReadFileResult != nil {
		t.Fatalf("directory accepted: %+v", out)
	}

	// Terminal tokens are rejected before dispatch, like projectDiff.
	out = s.call(rpc.Request{Op: "readFile", Project: id, Path: "sub/hello.txt", Terminal: "term-x"})
	if out.Error == "" || out.ReadFileResult != nil {
		t.Fatalf("terminal readFile = %+v", out)
	}

	// Thread selects its worktree directory for relative paths.
	threadDir := t.TempDir()
	webUIWrite(t, filepath.Join(threadDir, "thread.txt"), "thread\n")
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "thread-1", Dir: threadDir})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "readFile", Project: id, Thread: "thread-1", Path: "thread.txt"})
	if out.Error != "" || out.ReadFileResult == nil || out.ReadFileResult.FilePath != "thread.txt" || out.ReadFileResult.Content != "thread\n" {
		t.Fatalf("thread read = %+v", out)
	}
	if out = s.call(rpc.Request{Op: "readFile", Project: id, Thread: "missing", Path: "thread.txt"}); out.Error == "" {
		t.Fatal("unknown thread accepted")
	}
	// Project name resolution.
	out = s.call(rpc.Request{Op: "readFile", Project: "demo", Path: "sub/hello.txt"})
	if out.Error != "" || out.ReadFileResult == nil || out.ReadFileResult.FilePath != "sub/hello.txt" {
		t.Fatalf("read by project name = %+v", out)
	}
}

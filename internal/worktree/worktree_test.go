package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWorktree(t *testing.T) {
	repo, parent := t.TempDir(), filepath.Join(t.TempDir(), "trees")
	if _, err := Add(repo, parent, 1, "x"); !errors.Is(err, ErrNoRepository) {
		t.Fatal(err)
	}
	run(t, repo, "init", "-q", "-b", "main")
	if _, err := Add(repo, parent, 1, "x"); !errors.Is(err, ErrNoRepository) {
		t.Fatal("no commit yet", err)
	}
	app := filepath.Join(repo, "app")
	write(t, filepath.Join(app, "a.txt"), "one\ntwo\n")
	write(t, filepath.Join(app, "gone.txt"), "x\n")
	write(t, filepath.Join(repo, "outside.txt"), "secret\n")
	write(t, filepath.Join(repo, ".gitignore"), "ignored\n")
	// A hook of the repository must not run.
	write(t, filepath.Join(repo, ".git/hooks/post-checkout"), "#!/bin/sh\ntouch '"+repo+"/hooked'\n")
	os.Chmod(filepath.Join(repo, ".git/hooks/post-checkout"), 0700)
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "one")
	write(t, filepath.Join(app, "a.txt"), "uncommitted\n")

	tree, err := Add(app, parent, 3, "登录页 限流!! Fix the login page and much more text")
	if err != nil {
		t.Fatal(err)
	}
	if tree.Branch != "superiu/3-登录页-限流-fix-the-login-page-and-mu" || tree.Dir != filepath.Join(parent, "3/app") {
		t.Fatalf("%+v", tree)
	}
	if b, _ := os.ReadFile(filepath.Join(tree.Dir, "a.txt")); string(b) != "one\ntwo\n" {
		t.Fatalf("%q", b)
	}
	if _, err := os.Stat(filepath.Join(repo, "hooked")); err == nil {
		t.Fatal("hook ran")
	}
	other, err := Add(app, parent, 3, "登录页 限流!! Fix the login page and much more text")
	if err != nil || other.Branch == tree.Branch || other.Dir == tree.Dir {
		t.Fatal(other, err)
	}
	other.Undo(app)
	if _, err := os.Stat(other.Dir); err == nil {
		t.Fatal("unused worktree stayed")
	}

	if got, err := Changes(tree.Dir, tree.Base); err != nil || len(got) != 0 || Dirty(tree.Dir) {
		t.Fatal(got, err)
	}
	write(t, filepath.Join(tree.Dir, "a.txt"), "one\n2\n3\n")
	write(t, filepath.Join(tree.Dir, "docs/带 空格.md"), "# 说明\n")
	write(t, filepath.Join(tree.Dir, "ignored"), "x")
	run(t, tree.Dir, "add", "docs")
	run(t, tree.Dir, "commit", "-qm", "docs")
	os.Remove(filepath.Join(tree.Dir, "gone.txt"))
	write(t, filepath.Join(tree.Dir, "new.bin"), "\x00\x01")
	got, err := Changes(tree.Dir, tree.Base)
	want := []File{{"a.txt", "changed", 2, 1, false}, {"docs/带 空格.md", "added", 1, 0, false}, {"gone.txt", "deleted", 0, 1, false}, {"new.bin", "new", 0, 0, false}}
	if err != nil || len(got) != len(want) {
		t.Fatal(got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%+v, want %+v", got[i], want[i])
		}
	}
	if !Dirty(tree.Dir) {
		t.Error("uncommitted work not noticed")
	}
	if diff, err := Diff(tree.Dir, tree.Base, "a.txt"); err != nil || !strings.Contains(diff, "+2") || !strings.Contains(diff, "-two") {
		t.Fatal(diff, err)
	}
	tree.Undo(app)
	if _, err := os.Stat(filepath.Join(tree.Dir, "new.bin")); err != nil {
		t.Fatal("removed a worktree with work in it")
	}

	os.Symlink(filepath.Join(repo, "outside.txt"), filepath.Join(tree.Dir, "link"))
	for _, path := range []string{"link", "../outside.txt", "/etc/passwd", "docs", "missing"} {
		if b, err := Read(tree.Dir, path); err == nil {
			t.Errorf("read %s: %q", path, b)
		}
	}
	if b, err := Read(tree.Dir, "docs/带 空格.md"); err != nil || string(b) != "# 说明\n" {
		t.Fatal(err)
	}
}

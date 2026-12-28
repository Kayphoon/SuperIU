// Package worktree gives each coding thread its own checkout and reads what
// changed there. It never commits, merges, or removes work.
package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrNoRepository means that a folder has no commit to start a worktree from.
var ErrNoRepository = errors.New("no git repository with a commit")

const maxFile = 2 << 20

// git runs without hooks, prompts, or helpers that a repository could name.
func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)...)
	cmd.WaitDelay = time.Second
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C.UTF-8")
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err := cmd.Run(); err != nil {
		line, _, _ := strings.Cut(strings.TrimSpace(diag.String()), "\n")
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, line)
	}
	return out.String(), nil
}

func line(dir string, args ...string) (string, error) {
	out, err := git(dir, args...)
	return strings.TrimRight(out, "\n"), err
}

// Slug shortens a title for a branch name. Letters of any script stay.
func Slug(title string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			n++
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
			n++
		}
		if n >= 32 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

type Tree struct {
	Dir, Branch, Base string
	top               string
}

// Add checks out a new branch in parent/<number>, starting from what root has
// committed. Uncommitted changes and ignored files stay behind.
func Add(root, parent string, number int, title string) (Tree, error) {
	base, err := line(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Tree{}, ErrNoRepository
	}
	prefix, err := line(root, "rev-parse", "--show-prefix")
	if err != nil {
		return Tree{}, ErrNoRepository
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return Tree{}, err
	}
	name := fmt.Sprintf("superiu/%d", number)
	if slug := Slug(title); slug != "" {
		name += "-" + slug
	}
	for try := 1; try <= 20; try++ {
		dir, branch := filepath.Join(parent, strconv.Itoa(number)), name
		if try > 1 {
			dir, branch = fmt.Sprintf("%s-%d", dir, try), fmt.Sprintf("%s-%d", name, try)
		}
		if _, err := os.Lstat(dir); err == nil {
			continue
		}
		if _, err := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
			continue
		}
		if _, err := git(root, "worktree", "add", "--quiet", "-b", branch, dir, base); err != nil {
			return Tree{}, err
		}
		return Tree{Dir: filepath.Join(dir, prefix), Branch: branch, Base: base, top: dir}, nil
	}
	return Tree{}, errors.New("no free worktree name")
}

// Undo removes a checkout that Add just made. Git refuses if anything is in it.
func (t Tree) Undo(root string) {
	if t.top != "" {
		if _, err := git(root, "worktree", "remove", t.top); err == nil {
			git(root, "branch", "-d", t.Branch)
		}
	}
}

// File is one changed file, relative to the thread's folder.
type File struct {
	Path           string
	Status         string // added, changed, deleted, new (not in git yet)
	Added, Removed int
	Binary         bool
}

// Changes lists what differs from base, committed or not.
func Changes(dir, base string) ([]File, error) {
	if base == "" {
		base = "HEAD"
	}
	diff := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--relative", "-z"}
	names, err := git(dir, append(diff, "--name-status", base, "--")...)
	if err != nil {
		return nil, err
	}
	counts, err := git(dir, append(diff, "--numstat", base, "--")...)
	if err != nil {
		return nil, err
	}
	var out []File
	index := map[string]int{}
	fields := strings.Split(strings.TrimSuffix(names, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status := map[string]string{"A": "added", "D": "deleted"}[fields[i]]
		if status == "" {
			status = "changed"
		}
		index[fields[i+1]] = len(out)
		out = append(out, File{Path: fields[i+1], Status: status})
	}
	for _, row := range strings.Split(counts, "\x00") {
		part := strings.SplitN(row, "\t", 3)
		if len(part) != 3 {
			continue
		}
		if i, ok := index[part[2]]; ok {
			out[i].Binary = part[0] == "-"
			out[i].Added, _ = strconv.Atoi(part[0])
			out[i].Removed, _ = strconv.Atoi(part[1])
		}
	}
	fresh, err := git(dir, "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(fresh, "\x00") {
		if name != "" {
			out = append(out, File{Path: name, Status: "new"})
		}
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// Dirty tells whether a checkout has changes that are in no commit.
func Dirty(dir string) bool {
	out, err := git(dir, "status", "--porcelain", "--", ".")
	return err == nil && out != ""
}

// Diff shows one file against base.
func Diff(dir, base, path string) (string, error) {
	if base == "" {
		base = "HEAD"
	}
	out, err := git(dir, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--relative", base, "--", ":(literal)"+path)
	if len(out) > maxFile {
		out = strings.ToValidUTF8(out[:maxFile], "") + "\n…（后面太长，未显示）"
	}
	return out, err
}

// Read returns a regular file inside dir. A link that leads out is refused.
func Read(dir, path string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if st.Size() > 4*maxFile {
		return nil, errors.New("file too large")
	}
	return io.ReadAll(io.LimitReader(f, 4*maxFile))
}

// Text reports whether b can be shown as text.
func Text(b []byte) bool { return utf8.Valid(b) && !bytes.ContainsRune(b, 0) }

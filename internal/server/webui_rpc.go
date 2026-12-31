package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/worktree"
)

const (
	diffTimeout  = 9 * time.Second
	maxDiffBytes = 2 << 20
)

// findProject accepts the ID that RPC operations use, or a project name for
// the WebUI convenience RPCs.
func findProject(state projects.State, ref string) (projects.Project, bool) {
	if ref == "" {
		return projects.Project{}, false
	}
	for _, p := range state.Projects {
		if p.ID == ref {
			return p, true
		}
	}
	for _, p := range state.Projects {
		if p.Name == ref || strings.EqualFold(p.Name, ref) {
			return p, true
		}
	}
	return projects.Project{}, false
}

// editMemory is the WebUI counterpart of the terminal lead edit_memory tool.
// It edits through Project.EditMemory so exact byte offsets and undo stay
// intact; digest notes go through Project.MemoryEdit to preserve Dropped.
func (s *Server) editMemory(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
	}
	if q.Thread != "" || q.Root != "" || q.Feature != "" {
		return s.changed("", errors.New("项目上下文参数无效"))
	}
	if strings.TrimSpace(q.New) == "" {
		return s.changed("", errors.New("记忆内容不能为空"))
	}
	state := s.store.Snapshot()
	p, ok := findProject(state, q.Project)
	if !ok {
		return s.changed("", errors.New("unknown project"))
	}
	if p.Home || p.Archived {
		return s.changed("", errors.New("project context unavailable"))
	}
	err := s.store.Change(p.ID, func(current *projects.Project) error {
		if current.Home || current.Archived || current.Root != p.Root {
			return errors.New("project context unavailable")
		}
		if current.RequestDone(q.RequestID) {
			return nil
		}
		apply := func() error {
			if q.Rev != 0 && current.Rev != q.Rev {
				return projects.ErrConflict
			}
			if q.ID != "" {
				i := slices.IndexFunc(current.Notes, func(n projects.Note) bool { return n.ID == q.ID })
				if i < 0 {
					return fmt.Errorf("unknown note: %w", projects.ErrConflict)
				}
				n := current.Notes[i]
				if q.Old != "" && q.Old != n.Text {
					return fmt.Errorf("记忆原文不匹配: %w", projects.ErrConflict)
				}
				if n.Digest {
					_, err := current.MemoryEdit(n.Text, q.New)
					return err
				}
				if at := strings.Index(current.Memory, n.Text); at < 0 || at != strings.LastIndex(current.Memory, n.Text) {
					return fmt.Errorf("记忆原文不存在或有多处匹配: %w", projects.ErrConflict)
				}
				_, err := current.EditMemory("", n.Text, q.New)
				return err
			}
			if strings.TrimSpace(q.Old) == "" {
				return errors.New("请提供要修改的原文或记忆 ID")
			}
			if at := strings.Index(current.Memory, q.Old); at < 0 || at != strings.LastIndex(current.Memory, q.Old) {
				return fmt.Errorf("记忆原文不存在或有多处匹配: %w", projects.ErrConflict)
			}
			_, err := current.EditMemory("", q.Old, q.New)
			return err
		}
		if err := apply(); err != nil {
			return err
		}
		current.MarkRequest(q.RequestID)
		return nil
	})
	return s.changed("", err)
}

// projectDiff returns a read-only git summary for the project root or one
// thread's worktree directory.
func (s *Server) projectDiff(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
	}
	state := s.store.Snapshot()
	p, ok := findProject(state, q.Project)
	if !ok {
		return rpc.Response{Error: "unknown project"}
	}
	dir := p.Root
	if q.Thread != "" {
		t, ok := p.Thread(q.Thread)
		if !ok {
			return rpc.Response{Error: "unknown thread in project"}
		}
		dir = folder(p, t)
	}
	out := gitStatus(dir)
	return rpc.Response{GitStatus: &out}
}

func gitRead(ctx context.Context, dir string, args ...string) (string, error) {
	all := append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	cmd.WaitDelay = 500 * time.Millisecond
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C.UTF-8")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

func gitStatus(dir string) rpc.GitStatus {
	out := rpc.GitStatus{Files: []rpc.DiffFile{}}
	ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
	defer cancel()
	branch, err := gitRead(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return out
	}
	out.Branch = strings.TrimSpace(branch)
	if counts, err := gitRead(ctx, dir, "rev-list", "--left-right", "--count", "@{upstream}...HEAD"); err == nil {
		if fields := strings.Fields(counts); len(fields) == 2 {
			out.Behind, _ = strconv.Atoi(fields[0])
			out.Ahead, _ = strconv.Atoi(fields[1])
		}
	}
	prefix, _ := gitRead(ctx, dir, "rev-parse", "--show-prefix")
	prefix = strings.TrimSpace(prefix)
	status, err := gitRead(ctx, dir, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return out
	}
	fields := strings.Split(status, "\x00")
	for i := 0; i < len(fields); i++ {
		rec := fields[i]
		if len(rec) < 3 {
			continue
		}
		xy, name := rec[:2], rec[3:]
		if xy == "!!" {
			continue
		}
		if xy[0] == 'R' || xy[1] == 'R' || xy[0] == 'C' || xy[1] == 'C' {
			// In -z output a rename/copy record is followed by its old path.
			if i+1 < len(fields) {
				i++
			}
		}
		if prefix != "" {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			name = strings.TrimPrefix(name, prefix)
		}
		f := rpc.DiffFile{Path: name, Status: diffStatus(xy)}
		if xy == "??" {
			f.Diff, f.Additions = untrackedDiff(dir, name)
		} else if ctx.Err() == nil {
			diff, err := gitRead(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "HEAD", "--", name)
			if err == nil {
				if len(diff) > maxDiffBytes {
					diff = strings.ToValidUTF8(diff[:maxDiffBytes], "") + "\n…（diff 过长，已截断）\n"
				}
				f.Diff = diff
				f.Additions, f.Deletions = diffCounts(diff)
			}
		}
		out.Files = append(out.Files, f)
	}
	return out
}

func diffStatus(xy string) string {
	if xy == "??" {
		return "A"
	}
	switch {
	case strings.ContainsRune(xy, 'D'):
		return "D"
	case strings.ContainsAny(xy, "RC"):
		return "R"
	case strings.ContainsRune(xy, 'A'):
		return "A"
	default:
		return "M"
	}
}

func diffCounts(diff string) (additions, deletions int) {
	inHunk := false
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "@@") {
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			additions++
		case strings.HasPrefix(line, "-"):
			deletions++
		}
	}
	return additions, deletions
}

func untrackedDiff(dir, name string) (string, int) {
	b, err := worktree.Read(dir, name)
	if err != nil || !worktree.Text(b) {
		return "", 0
	}
	text := string(b)
	var lines []string
	if text != "" {
		lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	n := len(lines)
	var bld strings.Builder
	fmt.Fprintf(&bld, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", name, name, name)
	if n > 0 {
		fmt.Fprintf(&bld, "@@ -0,0 +1,%d @@\n", n)
		for _, line := range lines {
			bld.WriteString("+")
			bld.WriteString(line)
			bld.WriteString("\n")
		}
	}
	return bld.String(), n
}

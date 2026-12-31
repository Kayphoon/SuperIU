package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func newWebUIServer(t *testing.T) *Server {
	t.Helper()
	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(store, Runner{})
}

func webUIProject(t *testing.T, s *Server, id string) projects.Project {
	t.Helper()
	for _, p := range s.store.Snapshot().Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("project %q not found", id)
	return projects.Project{}
}

func webUIGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func webUIWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestEditMemoryRPC(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "demo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	id := created.ID
	if out := s.call(rpc.Request{Op: "update", Project: id, Rev: 0, Name: "demo", Memory: "- 接口超时 5 秒\n- 手写规则"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	if out := s.call(rpc.Request{Op: "remember", Project: id, Text: "第一条"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	p := webUIProject(t, s, id)
	note := p.Notes[len(p.Notes)-1]
	rev := p.Rev

	// Edit by note ID.
	out := s.call(rpc.Request{Op: "editMemory", Project: id, ID: note.ID, New: "第一条（改）", Rev: rev})
	if out.Error != "" || out.State == nil {
		t.Fatalf("edit by id: %+v", out)
	}
	p = webUIProject(t, s, id)
	if p.Memory != "- 接口超时 5 秒\n- 手写规则\n- 第一条（改）" || p.Rev != rev+1 {
		t.Fatalf("after edit by id: memory=%q rev=%d", p.Memory, p.Rev)
	}
	edited := p.Notes[len(p.Notes)-1]
	if edited.Old != "第一条" || edited.Text != "第一条（改）" || edited.Thread != "" {
		t.Fatalf("new note = %+v", edited)
	}
	var snapProject *projects.Project
	for i := range out.State.Projects {
		if out.State.Projects[i].ID == id {
			snapProject = &out.State.Projects[i]
		}
	}
	if snapProject == nil || snapProject.Memory != p.Memory {
		t.Fatal("response snapshot missing updated project")
	}

	// Old text mismatch when editing by ID.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, ID: edited.ID, Old: "不是这条", New: "x"})
	if out.Error == "" || !strings.Contains(out.Error, "conflict") {
		t.Fatalf("old mismatch by id = %+v", out)
	}
	if got := webUIProject(t, s, id); got.Memory != p.Memory {
		t.Fatal("mismatch changed memory")
	}

	// Old text mismatch without an ID.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, Old: "不存在的原文", New: "x"})
	if out.Error == "" || !strings.Contains(out.Error, "conflict") {
		t.Fatalf("old mismatch = %+v", out)
	}
	// Rev mismatch.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, Old: "手写规则", New: "新规则", Rev: p.Rev + 7})
	if out.Error != projects.ErrConflict.Error() {
		t.Fatalf("rev mismatch = %+v", out)
	}
	// Empty new text.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, Old: "手写规则", New: "   "})
	if out.Error == "" {
		t.Fatal("accepted empty new text")
	}
	// Missing ID and Old.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, New: "x"})
	if out.Error == "" {
		t.Fatal("accepted edit without id or old")
	}
	// Terminal tokens are rejected before dispatch.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, Terminal: "term-x", Old: "手写规则", New: "bad"})
	if out.Error == "" {
		t.Fatal("terminal editMemory accepted")
	}
	if got := webUIProject(t, s, id); got.Memory != p.Memory {
		t.Fatal("rejected calls changed memory")
	}

	// Edit by exact old text, then undo through the recorded note.
	out = s.call(rpc.Request{Op: "editMemory", Project: id, Old: "手写规则", New: "新规则", Rev: p.Rev})
	if out.Error != "" || out.State == nil {
		t.Fatalf("edit by old: %+v", out)
	}
	p = webUIProject(t, s, id)
	if p.Memory != "- 接口超时 5 秒\n- 新规则\n- 第一条（改）" {
		t.Fatalf("after edit by old: %q", p.Memory)
	}
	i := slices.IndexFunc(p.Notes, func(n projects.Note) bool { return n.Old == "手写规则" && n.Text == "新规则" })
	if i < 0 {
		t.Fatalf("missing undo note: %+v", p.Notes)
	}
	if out = s.call(rpc.Request{Op: "forget", Project: id, Item: p.Notes[i].ID}); out.Error != "" {
		t.Fatalf("undo edit: %+v", out)
	}
	if got := webUIProject(t, s, id); got.Memory != "- 接口超时 5 秒\n- 手写规则\n- 第一条（改）" {
		t.Fatalf("after undo: %q", got.Memory)
	}

	// Project name is accepted as well as its ID.
	out = s.call(rpc.Request{Op: "editMemory", Project: "demo", Old: "接口超时 5 秒", New: "接口超时 8 秒"})
	if out.Error != "" {
		t.Fatalf("edit by project name: %+v", out)
	}
	if got := webUIProject(t, s, id); !strings.Contains(got.Memory, "- 接口超时 8 秒") {
		t.Fatalf("after name edit: %q", got.Memory)
	}
}

func TestProjectDiffRPC(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	webUIGit(t, root, "init", "-q", "-b", "main")
	webUIGit(t, root, "config", "user.name", "t")
	webUIGit(t, root, "config", "user.email", "t@example.invalid")
	webUIWrite(t, filepath.Join(root, "keep.txt"), "a\nb\n")
	webUIWrite(t, filepath.Join(root, "old.txt"), "gone\n")
	webUIWrite(t, filepath.Join(root, "from.txt"), "ren\n")
	webUIGit(t, root, "add", "keep.txt", "old.txt", "from.txt")
	webUIGit(t, root, "commit", "-q", "-m", "init")
	webUIGit(t, root, "branch", "upstreambase")
	webUIGit(t, root, "branch", "--set-upstream-to=upstreambase", "main")
	webUIGit(t, root, "commit", "-q", "--allow-empty", "-m", "ahead")

	webUIWrite(t, filepath.Join(root, "keep.txt"), "a\nb\nc\n")
	if err := os.Remove(filepath.Join(root, "old.txt")); err != nil {
		t.Fatal(err)
	}
	webUIWrite(t, filepath.Join(root, "added.txt"), "new1\nnew2\n")
	webUIGit(t, root, "add", "added.txt")
	webUIGit(t, root, "mv", "from.txt", "to.txt")
	webUIWrite(t, filepath.Join(root, "untracked.txt"), "u1\nu2\n")

	created := s.call(rpc.Request{Op: "create", Name: "repo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	id := created.ID
	out := s.call(rpc.Request{Op: "projectDiff", Project: id})
	if out.Error != "" || out.GitStatus == nil {
		t.Fatalf("projectDiff: %+v", out)
	}
	g := out.GitStatus
	if g.Branch != "main" || g.Ahead != 1 || g.Behind != 0 {
		t.Fatalf("branch/ahead/behind = %q %d %d", g.Branch, g.Ahead, g.Behind)
	}
	byPath := map[string]rpc.DiffFile{}
	for _, f := range g.Files {
		byPath[f.Path] = f
	}
	if len(g.Files) != 5 {
		t.Fatalf("files = %+v", g.Files)
	}
	keep := byPath["keep.txt"]
	if keep.Status != "M" || keep.Additions != 1 || keep.Deletions != 0 || !strings.Contains(keep.Diff, "+c") {
		t.Fatalf("keep.txt = %+v", keep)
	}
	old := byPath["old.txt"]
	if old.Status != "D" || old.Additions != 0 || old.Deletions != 1 || !strings.Contains(old.Diff, "-gone") {
		t.Fatalf("old.txt = %+v", old)
	}
	added := byPath["added.txt"]
	if added.Status != "A" || added.Additions != 2 || added.Deletions != 0 || !strings.Contains(added.Diff, "+new1") {
		t.Fatalf("added.txt = %+v", added)
	}
	if to := byPath["to.txt"]; to.Status != "R" {
		t.Fatalf("to.txt = %+v", to)
	}
	untracked := byPath["untracked.txt"]
	if untracked.Status != "A" || untracked.Additions != 2 || !strings.Contains(untracked.Diff, "+u1") || !strings.Contains(untracked.Diff, "+u2") {
		t.Fatalf("untracked.txt = %+v", untracked)
	}

	// The wire JSON uses the camelCase GitStatus shape from web/src/api/types.ts.
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"branch":"main"`, `"ahead":1`, `"behind":0`, `"files":[`, `"path":"keep.txt"`, `"status":"M"`, `"additions":1`, `"deletions":0`, `"diff":`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("response JSON missing %s: %s", want, data)
		}
	}

	// A thread selects its own worktree directory.
	threadRepo := t.TempDir()
	webUIGit(t, threadRepo, "init", "-q", "-b", "feature")
	webUIGit(t, threadRepo, "config", "user.name", "t")
	webUIGit(t, threadRepo, "config", "user.email", "t@example.invalid")
	webUIWrite(t, filepath.Join(threadRepo, "thread.txt"), "one\n")
	webUIGit(t, threadRepo, "add", "thread.txt")
	webUIGit(t, threadRepo, "commit", "-q", "-m", "init")
	webUIWrite(t, filepath.Join(threadRepo, "thread.txt"), "one\ntwo\n")
	if err := s.store.Change(id, func(p *projects.Project) error {
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "thread-1", Dir: threadRepo})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "projectDiff", Project: id, Thread: "thread-1"})
	if out.Error != "" || out.GitStatus == nil || out.GitStatus.Branch != "feature" || len(out.GitStatus.Files) != 1 || out.GitStatus.Files[0].Path != "thread.txt" || out.GitStatus.Files[0].Additions != 1 {
		t.Fatalf("thread diff = %+v", out)
	}
	if out = s.call(rpc.Request{Op: "projectDiff", Project: id, Thread: "missing"}); out.Error == "" {
		t.Fatal("unknown thread accepted")
	}
	// Terminal tokens are rejected before dispatch.
	if out = s.call(rpc.Request{Op: "projectDiff", Project: id, Terminal: "term-x"}); out.Error == "" || out.GitStatus != nil {
		t.Fatalf("terminal projectDiff = %+v", out)
	}
	// Project name resolution.
	if out = s.call(rpc.Request{Op: "projectDiff", Project: "repo"}); out.Error != "" || out.GitStatus == nil || out.GitStatus.Branch != "main" {
		t.Fatalf("diff by name = %+v", out)
	}

	// Non-git directories return an empty status without an error.
	plainRoot := t.TempDir()
	plain := s.call(rpc.Request{Op: "create", Name: "plain", Root: plainRoot})
	if plain.Error != "" {
		t.Fatal(plain.Error)
	}
	out = s.call(rpc.Request{Op: "projectDiff", Project: plain.ID})
	if out.Error != "" || out.GitStatus == nil || out.GitStatus.Branch != "" || out.GitStatus.Ahead != 0 || out.GitStatus.Behind != 0 || out.GitStatus.Files == nil || len(out.GitStatus.Files) != 0 {
		t.Fatalf("non-git diff = %+v", out)
	}
	data, err = json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"branch":""`) || !strings.Contains(string(data), `"files":[]`) {
		t.Fatalf("non-git JSON = %s", data)
	}
}

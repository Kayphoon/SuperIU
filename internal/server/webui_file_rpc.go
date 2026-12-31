package server

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	maxWriteFileSize = 1 << 20
)

// writeFile overwrites one existing text file inside a project root or thread
// worktree. It never creates files, never follows a symlink at the target, and
// refuses anything inside .git.
func (s *Server) writeFile(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
	}
	if strings.TrimSpace(q.Path) == "" {
		return rpc.Response{Error: "文件路径不能为空"}
	}
	if len(q.Content) > maxWriteFileSize {
		return rpc.Response{Error: "文件内容超过 1MB 限制"}
	}
	if bytes.IndexByte([]byte(q.Content), 0) >= 0 {
		return rpc.Response{Error: "不能写入二进制内容"}
	}
	state := s.store.Snapshot()
	p, ok := findProject(state, q.Project)
	if !ok {
		return rpc.Response{Error: "unknown project"}
	}
	base := p.Root
	if q.Thread != "" {
		t, ok := p.Thread(q.Thread)
		if !ok {
			return rpc.Response{Error: "unknown thread in project"}
		}
		base = folder(p, t)
	}
	res, err := writeProjectFile(base, q.Path, q.Content)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	return rpc.Response{WriteFileResult: &res}
}

func gitPathComponent(rel string) bool {
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "." || rel == "" {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

func writeProjectFile(base, requested, content string) (rpc.WriteFileResult, error) {
	var out rpc.WriteFileResult
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return out, err
	}
	baseReal, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return out, errors.New("项目目录不可用")
	}
	var candidate string
	if filepath.IsAbs(requested) {
		candidate, err = filepath.Abs(requested)
	} else {
		candidate, err = filepath.Abs(filepath.Join(baseAbs, requested))
	}
	if err != nil {
		return out, err
	}
	if filepath.IsAbs(requested) {
		if !withinPath(baseAbs, candidate) && !withinPath(baseReal, candidate) {
			return out, errors.New("文件路径超出项目目录")
		}
	} else if !withinPath(baseAbs, candidate) {
		return out, errors.New("文件路径超出项目目录")
	}
	// Reject .git before resolving symlinks so the error is explicit even when
	// the target does not exist.
	for _, root := range []string{baseAbs, baseReal} {
		if rel, err := filepath.Rel(root, candidate); err == nil && gitPathComponent(rel) {
			return out, errors.New("不能写入 .git 目录")
		}
	}

	target, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, errors.New("文件不存在，拒绝创建新文件")
		}
		return out, err
	}
	if !withinPath(baseReal, target) {
		return out, errors.New("文件路径超出项目目录")
	}
	if rel, err := filepath.Rel(baseReal, target); err == nil && gitPathComponent(rel) {
		return out, errors.New("不能写入 .git 目录")
	}
	// Refuse to write through a symlink at the target itself.
	linfo, err := os.Lstat(candidate)
	if err != nil {
		return out, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return out, errors.New("不能写入符号链接")
	}
	info, err := os.Stat(target)
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() {
		return out, errors.New("只能覆盖普通文件")
	}
	// Existing file must be text, not binary.
	f, err := os.Open(target)
	if err != nil {
		return out, err
	}
	buf := make([]byte, binarySniffSize)
	n, rerr := io.ReadFull(f, buf)
	_ = f.Close()
	if rerr != nil && !errors.Is(rerr, io.EOF) && !errors.Is(rerr, io.ErrUnexpectedEOF) {
		return out, rerr
	}
	if bytes.IndexByte(buf[:n], 0) >= 0 {
		return out, errors.New("不能覆盖二进制文件")
	}

	rel, err := filepath.Rel(baseReal, target)
	if err != nil {
		return out, err
	}
	out.FilePath = filepath.ToSlash(rel)

	mode := info.Mode().Perm()
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".superiu-write-*")
	if err != nil {
		return out, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return out, err
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return out, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return out, err
	}
	if err := tmp.Close(); err != nil {
		return out, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return out, err
	}
	cleanup = false
	out.BytesWritten = len(content)
	out.Saved = true
	return out, nil
}

const (
	maxSearchQueryRunes   = 200
	defaultSearchLimit    = 50
	maxSearchLimit        = 200
	searchScanSessions    = 100
	searchRecentMessages  = 200
	searchSnippetContext  = 60
	searchMessagesTimeout = 15 * time.Second
)

// searchMessages finds recent messages containing query across projects and
// threads, reusing the same runner message source as the messages RPC.
func (s *Server) searchMessages(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
	}
	query := strings.TrimSpace(q.Query)
	if query == "" {
		return rpc.Response{Error: "搜索关键词不能为空"}
	}
	if utf8.RuneCountInString(query) > maxSearchQueryRunes {
		return rpc.Response{Error: "搜索关键词过长（最多 200 字符）"}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	state := s.store.Snapshot()
	var candidates []projects.Project
	if strings.TrimSpace(q.Project) != "" {
		p, ok := findProject(state, q.Project)
		if !ok {
			return rpc.Response{Error: "unknown project"}
		}
		if q.Thread != "" {
			if _, ok := p.Thread(q.Thread); !ok {
				return rpc.Response{Error: "unknown thread in project"}
			}
		}
		candidates = []projects.Project{p}
	} else {
		candidates = state.Projects
		if q.Thread != "" {
			found := false
			for _, p := range candidates {
				if _, ok := p.Thread(q.Thread); ok {
					found = true
					break
				}
			}
			if !found {
				return rpc.Response{Error: "unknown thread in project"}
			}
		}
	}

	results := make([]rpc.SearchResult, 0)
	deadline := time.Now().Add(searchMessagesTimeout)
	sessions := 0
	if s.run.Messages == nil {
		return rpc.Response{SearchMessagesResult: &rpc.SearchMessagesResult{Results: results}}
	}

	for _, p := range candidates {
		if len(results) >= limit || sessions >= searchScanSessions || time.Now().After(deadline) {
			break
		}
		var threads []projects.Thread
		p.EachThread(func(t *projects.Thread) {
			if q.Thread != "" && t.ID != q.Thread {
				return
			}
			threads = append(threads, *t)
		})
		// A project's main chat can be PrimaryID without a ProjectThreads entry
		// in hand-built states; include it if the lookup finds it.
		if q.Thread == "" || q.Thread == p.PrimaryID {
			if _, exists := p.Thread(p.PrimaryID); exists {
				inList := false
				for _, t := range threads {
					if t.ID == p.PrimaryID {
						inList = true
						break
					}
				}
				if !inList {
					if t, ok := p.Thread(p.PrimaryID); ok {
						threads = append([]projects.Thread{t}, threads...)
					}
				}
			}
		}
		for _, t := range threads {
			if len(results) >= limit || sessions >= searchScanSessions || time.Now().After(deadline) {
				break
			}
			sessions++
			page, err := s.run.Messages(folder(p, t), t.Agent, t.Pane, t.Record, "")
			if err != nil {
				continue
			}
			msgs := page.Messages
			if len(msgs) > searchRecentMessages {
				msgs = msgs[len(msgs)-searchRecentMessages:]
			}
			title := threadTitle(p, t)
			for _, m := range msgs {
				if len(results) >= limit || time.Now().After(deadline) {
					break
				}
				text := m.Text
				if m.Title != "" {
					if text != "" {
						text = m.Title + "\n" + text
					} else {
						text = m.Title
					}
				}
				snippet, ok := searchSnippet(text, query, searchSnippetContext)
				if !ok {
					continue
				}
				role := "assistant"
				if m.Role == "user" {
					role = "user"
				}
				createdAt := ""
				if m.At > 0 {
					createdAt = time.UnixMilli(m.At).UTC().Format(time.RFC3339)
				}
				results = append(results, rpc.SearchResult{
					ProjectID:   p.ID,
					ThreadID:    t.ID,
					ThreadTitle: title,
					MessageID:   m.ID,
					Snippet:     snippet,
					Role:        role,
					CreatedAt:   createdAt,
				})
			}
		}
	}
	return rpc.Response{SearchMessagesResult: &rpc.SearchMessagesResult{Results: results}}
}

// searchSnippet returns up to context runes before and after the first
// case-insensitive match of query in text.
func searchSnippet(text, query string, context int) (string, bool) {
	if text == "" || query == "" {
		return "", false
	}
	lowerText := strings.ToLower(text)
	lowerQuery := strings.ToLower(query)
	if !strings.Contains(lowerText, lowerQuery) {
		return "", false
	}
	tr := []rune(text)
	lr := []rune(lowerText)
	qr := []rune(lowerQuery)
	at := runeIndex(lr, qr)
	if at < 0 || at >= len(tr) {
		return "", false
	}
	start := at - context
	if start < 0 {
		start = 0
	}
	end := at + len(qr) + context
	if end > len(tr) {
		end = len(tr)
	}
	return string(tr[start:end]), true
}

func runeIndex(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func threadTitle(p projects.Project, t projects.Thread) string {
	for _, f := range p.Features {
		for _, ft := range f.Threads {
			if ft.ID == t.ID {
				return f.Title
			}
		}
	}
	if t.ID == p.PrimaryID {
		return p.Name
	}
	if task := strings.TrimSpace(t.Task); task != "" {
		if i := strings.IndexByte(task, '\n'); i >= 0 {
			task = task[:i]
		}
		if r := []rune(task); len(r) > 80 {
			task = string(r[:80])
		}
		return task
	}
	return p.Name
}

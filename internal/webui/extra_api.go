package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// ExtraBridge is the optional extension that backs the file viewer, global
// message search, task output diff review and the future file tree. It is
// separate from Bridge so bridge implementations that only satisfy the 19
// ApiBridge methods keep compiling.
type ExtraBridge interface {
	ReadFile(ctx context.Context, params ReadFileParams) (ReadFileResponse, error)
	WriteFile(ctx context.Context, params WriteFileParams) (WriteFileResponse, error)
	SearchMessages(ctx context.Context, params SearchMessagesParams) (SearchMessagesResponse, error)
	ListProjectFiles(ctx context.Context, params ListProjectFilesParams) (ListProjectFilesResponse, error)
	GetFileDiff(ctx context.Context, params FileDiffParams) (FileDiffResponse, error)
}

type ReadFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	ThreadID  string `json:"threadId,omitempty"`
}

type ReadFileResponse struct {
	FilePath   string `json:"filePath"`
	Content    string `json:"content"`
	Truncated  bool   `json:"truncated"`
	Binary     bool   `json:"binary"`
	TotalLines int    `json:"totalLines"`
}

type WriteFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	ThreadID  string `json:"threadId,omitempty"`
}

type WriteFileResponse struct {
	FilePath     string `json:"filePath"`
	BytesWritten int    `json:"bytesWritten"`
	Saved        bool   `json:"saved"`
	Ok           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
}

type SearchMessagesParams struct {
	Query     string `json:"query"`
	ProjectID string `json:"projectId,omitempty"`
	ThreadID  string `json:"threadId,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// SearchResultItem matches the flat shape SearchView expects: the endpoint
// returns a bare JSON array of these.
type SearchResultItem struct {
	ProjectID   string `json:"projectId"`
	ThreadID    string `json:"threadId,omitempty"`
	ThreadTitle string `json:"threadTitle,omitempty"`
	MessageID   string `json:"messageId"`
	Snippet     string `json:"snippet"`
	Role        string `json:"role,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	// Timestamp is the field SearchView's server-result adapter reads.
	Timestamp string `json:"timestamp,omitempty"`
}

type SearchMessagesResponse []SearchResultItem

type ListProjectFilesParams struct {
	ProjectID  string `json:"projectId"`
	Path       string `json:"path,omitempty"`
	ThreadID   string `json:"threadId,omitempty"`
	MaxEntries int    `json:"maxEntries,omitempty"`
}

type ListProjectFilesResponse struct {
	Files     []rpc.ProjectFileEntry `json:"files"`
	Truncated bool                   `json:"truncated"`
}

type FileDiffParams struct {
	ProjectID string `json:"projectId"`
	TaskID    string `json:"taskId,omitempty"`
	Path      string `json:"path"`
}

type FileDiffResponse struct {
	Diff string `json:"diff"`
}

const extraAPITimeout = 12 * time.Second

// handleExtraAPI is called from HTTPServer.handleAPI for readFile, writeFile,
// searchMessages, listProjectFiles and getFileDiff.
func (s *HTTPServer) handleExtraAPI(w http.ResponseWriter, r *http.Request, method string) {
	eb, ok := s.Bridge.(ExtraBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持该接口")
		return
	}
	ctx := r.Context()
	var (
		result any
		err    error
	)
	switch method {
	case "readFile":
		var p ReadFileParams
		if err = decodeJSON(r, &p); err == nil {
			if strings.TrimSpace(p.Path) == "" {
				writeError(w, http.StatusBadRequest, "path is required")
				return
			}
			result, err = eb.ReadFile(ctx, p)
		}
	case "writeFile":
		var p WriteFileParams
		if err = decodeJSON(r, &p); err == nil {
			if strings.TrimSpace(p.Path) == "" {
				writeError(w, http.StatusBadRequest, "path is required")
				return
			}
			result, err = eb.WriteFile(ctx, p)
		}
	case "searchMessages":
		var p SearchMessagesParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = eb.SearchMessages(ctx, p)
		}
	case "listProjectFiles":
		var p ListProjectFilesParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = eb.ListProjectFiles(ctx, p)
		}
	case "getFileDiff":
		var p FileDiffParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = eb.GetFileDiff(ctx, p)
		}
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

/* ------------------------------- mock side ------------------------------- */

func mockFileKey(projectID, path string) string {
	return projectID + ":" + path
}

// mockSeedFile derives a plausible file body from the seeded context previews
// and diffs so the file viewer always has something meaningful to show.
func (m *MockBridge) mockSeedFile(projectID, path string) string {
	if ctxData, ok := m.contexts[projectID]; ok {
		for _, f := range ctxData.Files {
			if f.Path == path {
				if f.Preview != "" {
					return f.Preview
				}
				return "// " + f.Path + "\n"
			}
		}
	}
	if gs, ok := m.diffs[projectID]; ok {
		for _, f := range gs.Files {
			if f.Path == path {
				if f.Diff != "" {
					return f.Diff
				}
				return "// " + f.Path + "\n"
			}
		}
	}
	return fmt.Sprintf("// %s\n// Mock 演示文件：%s\n", path, projectID)
}

func (m *MockBridge) ReadFile(ctx context.Context, p ReadFileParams) (ReadFileResponse, error) {
	path := strings.TrimSpace(p.Path)
	if path == "" {
		return ReadFileResponse{}, errors.New("path is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := mockFileKey(p.ProjectID, path)
	content, ok := m.files[key]
	if !ok {
		content = m.mockSeedFile(p.ProjectID, path)
		m.files[key] = content
	}
	lines := strings.Count(content, "\n") + 1
	return ReadFileResponse{
		FilePath:   path,
		Content:    content,
		TotalLines: lines,
	}, nil
}

func (m *MockBridge) WriteFile(ctx context.Context, p WriteFileParams) (WriteFileResponse, error) {
	path := strings.TrimSpace(p.Path)
	if path == "" {
		return WriteFileResponse{}, errors.New("path is required")
	}
	m.mu.Lock()
	m.files[mockFileKey(p.ProjectID, path)] = p.Content
	m.mu.Unlock()
	return WriteFileResponse{
		FilePath:     path,
		BytesWritten: len(p.Content),
		Saved:        true,
		Ok:           true,
	}, nil
}

func mockPlainText(msg ChatMessage) string {
	var b strings.Builder
	for _, part := range msg.Parts {
		switch part.Type {
		case "text", "thinking":
			b.WriteString(part.Text)
			b.WriteString(" ")
		case "tool":
			if part.Tool != nil {
				b.WriteString(part.Tool.Name)
				b.WriteString(" ")
				b.WriteString(part.Tool.Summary)
				b.WriteString(" ")
			}
		case "report":
			b.WriteString(part.Summary)
			b.WriteString(" ")
		}
	}
	return strings.TrimSpace(b.String())
}

func mockSnippet(text, query string, width int) string {
	runes := []rune(text)
	lowerText := strings.ToLower(text)
	lowerQuery := strings.ToLower(query)
	idx := strings.Index(lowerText, lowerQuery)
	if idx < 0 {
		if len(runes) > width {
			return string(runes[:width]) + "…"
		}
		return text
	}
	// Convert byte index to rune index.
	runeIdx := len([]rune(text[:idx]))
	start := runeIdx - width/3
	if start < 0 {
		start = 0
	}
	end := start + width
	if end > len(runes) {
		end = len(runes)
	}
	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet = snippet + "…"
	}
	return snippet
}

func (m *MockBridge) SearchMessages(ctx context.Context, p SearchMessagesParams) (SearchMessagesResponse, error) {
	query := strings.TrimSpace(p.Query)
	out := SearchMessagesResponse{}
	if query == "" {
		return out, nil
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	needle := strings.ToLower(query)
	m.mu.Lock()
	defer m.mu.Unlock()
	threadTitles := map[string]string{}
	for _, t := range m.threads {
		threadTitles[t.ID] = t.Title
	}
	for key, msgs := range m.messages {
		projectID, threadID := key, ""
		if i := strings.Index(key, "/"); i >= 0 {
			projectID, threadID = key[:i], key[i+1:]
		}
		if p.ProjectID != "" && projectID != p.ProjectID {
			continue
		}
		if p.ThreadID != "" && threadID != p.ThreadID {
			continue
		}
		for _, msg := range msgs {
			text := mockPlainText(msg)
			if text == "" || !strings.Contains(strings.ToLower(text), needle) {
				continue
			}
			out = append(out, SearchResultItem{
				ProjectID:   projectID,
				ThreadID:    threadID,
				ThreadTitle: threadTitles[threadID],
				MessageID:   msg.ID,
				Snippet:     mockSnippet(text, query, 120),
				Role:        msg.Role,
				CreatedAt:   msg.CreatedAt,
				Timestamp:   msg.CreatedAt,
			})
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

func mockProjectTree(projectID string) []rpc.ProjectFileEntry {
	common := []rpc.ProjectFileEntry{
		{Path: "AGENTS.md", Name: "AGENTS.md", Type: "file", Size: 981},
		{Path: "README.md", Name: "README.md", Type: "file", Size: 2140},
		{Path: "internal", Name: "internal", Type: "dir"},
		{Path: "web", Name: "web", Type: "dir"},
	}
	if projectID == "p1" {
		return append([]rpc.ProjectFileEntry{
			{Path: "CHANGELOG.md", Name: "CHANGELOG.md", Type: "file", Size: 12800},
		}, common...)
	}
	return common
}

func (m *MockBridge) ListProjectFiles(ctx context.Context, p ListProjectFilesParams) (ListProjectFilesResponse, error) {
	sub := strings.Trim(strings.TrimSpace(p.Path), "/")
	m.mu.Lock()
	defer m.mu.Unlock()
	if sub == "" {
		files := mockProjectTree(p.ProjectID)
		return ListProjectFilesResponse{Files: files, Truncated: false}, nil
	}
	// Synthesize one level below the known top-level directories.
	children := map[string][]rpc.ProjectFileEntry{
		"internal/webui": {
			{Path: "internal/webui/bridge.go", Name: "bridge.go", Type: "file", Size: 12480},
			{Path: "internal/webui/mock.go", Name: "mock.go", Type: "file", Size: 9600},
		},
		"web/src": {
			{Path: "web/src/App.tsx", Name: "App.tsx", Type: "file", Size: 4200},
			{Path: "web/src/api/types.ts", Name: "types.ts", Type: "file", Size: 6280},
		},
		"internal": {
			{Path: "internal/webui", Name: "webui", Type: "dir"},
			{Path: "internal/server", Name: "server", Type: "dir"},
		},
		"web": {
			{Path: "web/src", Name: "src", Type: "dir"},
			{Path: "web/package.json", Name: "package.json", Type: "file", Size: 720},
		},
	}
	if entries, ok := children[sub]; ok {
		return ListProjectFilesResponse{Files: entries, Truncated: false}, nil
	}
	return ListProjectFilesResponse{Files: []rpc.ProjectFileEntry{}, Truncated: false}, nil
}

func (m *MockBridge) GetFileDiff(ctx context.Context, p FileDiffParams) (FileDiffResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gs, ok := m.diffs[p.ProjectID]; ok {
		for _, f := range gs.Files {
			if f.Path == p.Path {
				return FileDiffResponse{Diff: f.Diff}, nil
			}
		}
	}
	if p.Path != "" {
		return FileDiffResponse{
			Diff: fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -1,1 +1,1 @@\n-%s\n+%s (mock)\n", p.Path, p.Path, p.Path, p.Path),
		}, nil
	}
	return FileDiffResponse{}, errors.New("no diff available for path")
}

/* ----------------------------- RPCBridge side ---------------------------- */

func (b *RPCBridge) projectRoot(ctx context.Context, projectID, threadID string) (string, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return "", err
	}
	p := findProject(resp, projectID)
	if p == nil {
		return "", fmt.Errorf("unknown project: %s", projectID)
	}
	if threadID != "" {
		if t, ok := p.Thread(threadID); ok && t.Dir != "" {
			return t.Dir, nil
		}
	}
	return p.Root, nil
}

func (b *RPCBridge) ReadFile(ctx context.Context, p ReadFileParams) (ReadFileResponse, error) {
	if strings.TrimSpace(p.ProjectID) == "" {
		return ReadFileResponse{}, errors.New("projectId is required")
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPITimeout)
	defer cancel()
	resp, err := b.call(callCtx, rpc.Request{Op: "readFile", Project: p.ProjectID, Path: p.Path, Thread: p.ThreadID})
	if err != nil {
		return ReadFileResponse{}, err
	}
	if resp.ReadFileResult != nil {
		r := resp.ReadFileResult
		return ReadFileResponse{
			FilePath:   r.FilePath,
			Content:    r.Content,
			Truncated:  r.Truncated,
			Binary:     r.Binary,
			TotalLines: r.TotalLines,
		}, nil
	}
	// Older daemons without readFile: read the local file when the project
	// root is on this machine.
	root, err := b.projectRoot(ctx, p.ProjectID, p.ThreadID)
	if err != nil {
		return ReadFileResponse{}, err
	}
	size, preview := readLocalPreview(root, p.Path)
	if size == 0 && preview == "" {
		return ReadFileResponse{}, fmt.Errorf("readFile unavailable for %s", p.Path)
	}
	return ReadFileResponse{
		FilePath:   p.Path,
		Content:    preview,
		Truncated:  size > len(preview),
		TotalLines: strings.Count(preview, "\n") + 1,
	}, nil
}

func (b *RPCBridge) WriteFile(ctx context.Context, p WriteFileParams) (WriteFileResponse, error) {
	if strings.TrimSpace(p.ProjectID) == "" {
		return WriteFileResponse{}, errors.New("projectId is required")
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPITimeout)
	defer cancel()
	resp, err := b.call(callCtx, rpc.Request{Op: "writeFile", Project: p.ProjectID, Path: p.Path, Content: p.Content, Thread: p.ThreadID})
	if err != nil {
		return WriteFileResponse{}, err
	}
	out := WriteFileResponse{FilePath: p.Path, BytesWritten: len(p.Content), Saved: true, Ok: true}
	if resp.WriteFileResult != nil {
		out.FilePath = resp.WriteFileResult.FilePath
		out.BytesWritten = resp.WriteFileResult.BytesWritten
		out.Saved = resp.WriteFileResult.Saved
		out.Ok = resp.WriteFileResult.Saved
	}
	return out, nil
}

func (b *RPCBridge) SearchMessages(ctx context.Context, p SearchMessagesParams) (SearchMessagesResponse, error) {
	query := strings.TrimSpace(p.Query)
	out := SearchMessagesResponse{}
	if query == "" {
		return out, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPITimeout)
	defer cancel()
	resp, err := b.call(callCtx, rpc.Request{
		Op: "searchMessages", Query: query, Project: p.ProjectID, Thread: p.ThreadID, Limit: p.Limit,
	})
	if err != nil {
		return nil, err
	}
	if resp.SearchMessagesResult == nil {
		return out, nil
	}
	for _, r := range resp.SearchMessagesResult.Results {
		out = append(out, SearchResultItem{
			ProjectID:   r.ProjectID,
			ThreadID:    r.ThreadID,
			ThreadTitle: r.ThreadTitle,
			MessageID:   r.MessageID,
			Snippet:     r.Snippet,
			Role:        r.Role,
			CreatedAt:   r.CreatedAt,
			Timestamp:   r.CreatedAt,
		})
	}
	return out, nil
}

func (b *RPCBridge) ListProjectFiles(ctx context.Context, p ListProjectFilesParams) (ListProjectFilesResponse, error) {
	if strings.TrimSpace(p.ProjectID) == "" {
		return ListProjectFilesResponse{}, errors.New("projectId is required")
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPITimeout)
	defer cancel()
	resp, err := b.call(callCtx, rpc.Request{
		Op: "listProjectFiles", Project: p.ProjectID, Path: p.Path, Thread: p.ThreadID, MaxEntries: p.MaxEntries,
	})
	if err != nil {
		return ListProjectFilesResponse{}, err
	}
	if resp.ListProjectFilesResult == nil {
		return ListProjectFilesResponse{Files: []rpc.ProjectFileEntry{}}, nil
	}
	files := resp.ListProjectFilesResult.Files
	if files == nil {
		files = []rpc.ProjectFileEntry{}
	}
	return ListProjectFilesResponse{Files: files, Truncated: resp.ListProjectFilesResult.Truncated}, nil
}

func (b *RPCBridge) GetFileDiff(ctx context.Context, p FileDiffParams) (FileDiffResponse, error) {
	resp, err := b.snapshot(ctx)
	if err != nil {
		return FileDiffResponse{}, err
	}
	pj := findProject(resp, p.ProjectID)
	if pj == nil {
		return FileDiffResponse{}, fmt.Errorf("unknown project: %s", p.ProjectID)
	}
	threadID := ""
	if p.TaskID != "" {
		for fi := range pj.Features {
			f := &pj.Features[fi]
			if f.ID != p.TaskID {
				continue
			}
			for ti := range f.Threads {
				threadID = f.Threads[ti].ID
				break
			}
			break
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPITimeout)
	defer cancel()
	diffResp, derr := b.raw(callCtx, rpc.Request{Op: "projectDiff", Project: p.ProjectID, Thread: threadID})
	if derr == nil && diffResp.Error == "" && diffResp.GitStatus != nil {
		for _, f := range diffResp.GitStatus.Files {
			if f.Path == p.Path {
				return FileDiffResponse{Diff: f.Diff}, nil
			}
		}
	}
	// Fall back to the task output preview.
	if p.TaskID != "" {
		taskResp, terr := b.call(callCtx, rpc.Request{Op: "task", Project: p.ProjectID, Feature: p.TaskID})
		if terr == nil && taskResp.Task != nil {
			for _, o := range taskResp.Task.Outputs {
				if o.Path == p.Path && o.Preview != "" {
					return FileDiffResponse{Diff: o.Preview}, nil
				}
			}
		}
	}
	// Last resort: local git in the project root.
	gs := gitStatusForProject(callCtx, pj.Root)
	for _, f := range gs.Files {
		if f.Path == p.Path {
			return FileDiffResponse{Diff: f.Diff}, nil
		}
	}
	return FileDiffResponse{}, fmt.Errorf("no diff found for %s", p.Path)
}

var (
	_ ExtraBridge = (*MockBridge)(nil)
	_ ExtraBridge = (*RPCBridge)(nil)
)

package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// ExtraAPIBridge is an optional extension for the file/output/search views.
// It is kept separate from Bridge so the original 20-method contract stays
// untouched; bridges that do not implement it receive 501 from the HTTP layer.
type ExtraAPIBridge interface {
	ReadFile(ctx context.Context, params ReadFileParams) (ReadFileResult, error)
	WriteFile(ctx context.Context, params WriteFileParams) (WriteFileResult, error)
	SearchMessages(ctx context.Context, params SearchMessagesParams) (SearchMessagesResult, error)
	ListProjectFiles(ctx context.Context, params ListProjectFilesParams) (ListProjectFilesResult, error)
	GetFileDiff(ctx context.Context, params GetFileDiffParams) (GetFileDiffResult, error)
}

type ReadFileParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
}

type ReadFileResult struct {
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
}

type WriteFileResult struct {
	Ok           bool   `json:"ok"`
	Saved        bool   `json:"saved"`
	FilePath     string `json:"filePath"`
	BytesWritten int    `json:"bytesWritten"`
	Error        string `json:"error,omitempty"`
}

type SearchMessagesParams struct {
	Query     string `json:"query"`
	ProjectID string `json:"projectId,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type MessageSearchResult struct {
	ProjectID   string `json:"projectId"`
	ThreadID    string `json:"threadId"`
	ThreadTitle string `json:"threadTitle"`
	MessageID   string `json:"messageId"`
	Snippet     string `json:"snippet"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
}

type SearchMessagesResult struct {
	Results []MessageSearchResult `json:"results"`
}

type ListProjectFilesParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path,omitempty"`
	SubPath   string `json:"subPath,omitempty"`
}

type ProjectFileEntry struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

type ListProjectFilesResult struct {
	Files     []ProjectFileEntry `json:"files"`
	Truncated bool               `json:"truncated"`
}

type GetFileDiffParams struct {
	ProjectID string `json:"projectId"`
	TaskID    string `json:"taskId"`
	Path      string `json:"path"`
}

type GetFileDiffResult struct {
	Ok    bool   `json:"ok"`
	Diff  string `json:"diff,omitempty"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

const extraAPIRPCTimeout = 15 * time.Second

// handleExtraAPI is called from HTTPServer.handleAPI for the five extra
// routes. It uses an optional interface so bridges that only implement Bridge
// keep working and receive a clear JSON error instead of a 404.
func (s *HTTPServer) handleExtraAPI(w http.ResponseWriter, r *http.Request, method string) {
	eb, ok := s.Bridge.(ExtraAPIBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持扩展文件接口")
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
			result, err = eb.ReadFile(ctx, p)
		}
	case "writeFile":
		var p WriteFileParams
		if err = decodeJSON(r, &p); err == nil {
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
		var p GetFileDiffParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = eb.GetFileDiff(ctx, p)
		}
	default:
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown extra bridge method: %s", method))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

/* -------------------------------------------------------------------------- */
/* MockBridge                                                                 */
/* -------------------------------------------------------------------------- */

const mockReadFileContent = `package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// ReadFile returns a text preview for one project file.
// The WebUI uses it for the file viewer modal.
func (s *HTTPServer) handleReadFile(w http.ResponseWriter, r *http.Request) {
	var p ReadFileParams
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if p.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	result, err := s.readFile(r.Context(), p.ProjectID, p.Path)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// readFile is replaced by the real project reader in production.
`

func mockCountLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func (m *MockBridge) ReadFile(ctx context.Context, p ReadFileParams) (ReadFileResult, error) {
	filePath := strings.TrimSpace(p.Path)
	if filePath == "" {
		filePath = "internal/webui/extra_api.go"
	}
	lower := strings.ToLower(filePath)
	if strings.Contains(lower, ".png") || strings.Contains(lower, ".ico") {
		return ReadFileResult{
			FilePath:   filePath,
			Content:    "",
			Truncated:  false,
			Binary:     true,
			TotalLines: 0,
		}, nil
	}
	return ReadFileResult{
		FilePath:   filePath,
		Content:    mockReadFileContent,
		Truncated:  false,
		Binary:     false,
		TotalLines: mockCountLines(mockReadFileContent),
	}, nil
}

func (m *MockBridge) WriteFile(ctx context.Context, p WriteFileParams) (WriteFileResult, error) {
	return WriteFileResult{
		Ok:           true,
		Saved:        true,
		FilePath:     p.Path,
		BytesWritten: len([]byte(p.Content)),
	}, nil
}

func mockMessageText(msg ChatMessage) string {
	var parts []string
	for _, part := range msg.Parts {
		if part.Text != "" {
			parts = append(parts, part.Text)
		}
		if part.Summary != "" {
			parts = append(parts, part.Summary)
		}
		if part.Tool != nil {
			if part.Tool.Summary != "" {
				parts = append(parts, part.Tool.Summary)
			}
			if part.Tool.Result != "" {
				parts = append(parts, part.Tool.Result)
			}
			if part.Tool.ArgsPreview != "" {
				parts = append(parts, part.Tool.ArgsPreview)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func runeSubIndex(haystack, needle []rune) int {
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

// mockSearchSnippet returns up to context runes before and after the first
// case-insensitive match, matching the superiud searchMessages behavior.
func mockSearchSnippet(text, query string, contextRunes int) (string, bool) {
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
	at := runeSubIndex(lr, qr)
	if at < 0 || at >= len(tr) {
		return "", false
	}
	start := at - contextRunes
	if start < 0 {
		start = 0
	}
	end := at + len(qr) + contextRunes
	if end > len(tr) {
		end = len(tr)
	}
	return string(tr[start:end]), true
}

func (m *MockBridge) SearchMessages(ctx context.Context, p SearchMessagesParams) (SearchMessagesResult, error) {
	results := []MessageSearchResult{}
	query := strings.TrimSpace(p.Query)
	if query == "" {
		return SearchMessagesResult{Results: results}, nil
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	type conversation struct {
		projectID   string
		threadID    string
		threadTitle string
		messages    []ChatMessage
	}
	var conversations []conversation

	m.mu.Lock()
	for _, proj := range m.projects {
		if p.ProjectID != "" && proj.ID != p.ProjectID {
			continue
		}
		if msgs := m.messages[proj.ID]; len(msgs) > 0 {
			conversations = append(conversations, conversation{
				projectID:   proj.ID,
				threadTitle: proj.Name + " · 主对话",
				messages:    msgs,
			})
		}
		for _, thread := range m.threads {
			if thread.ProjectID != proj.ID {
				continue
			}
			key := proj.ID + "/" + thread.ID
			if msgs := m.messages[key]; len(msgs) > 0 {
				conversations = append(conversations, conversation{
					projectID:   proj.ID,
					threadID:    thread.ID,
					threadTitle: thread.Title,
					messages:    msgs,
				})
			}
		}
	}
	for _, conv := range conversations {
		if len(results) >= limit {
			break
		}
		for _, msg := range conv.messages {
			if len(results) >= limit {
				break
			}
			snippet, ok := mockSearchSnippet(mockMessageText(msg), query, 40)
			if !ok {
				continue
			}
			role := msg.Role
			if role == "" {
				role = "assistant"
			}
			results = append(results, MessageSearchResult{
				ProjectID:   conv.projectID,
				ThreadID:    conv.threadID,
				ThreadTitle: conv.threadTitle,
				MessageID:   msg.ID,
				Snippet:     snippet,
				Role:        role,
				CreatedAt:   msg.CreatedAt,
			})
		}
	}
	m.mu.Unlock()
	return SearchMessagesResult{Results: results}, nil
}

var mockProjectFiles = []string{
	"AGENTS.md",
	"README.md",
	"go.mod",
	"go.sum",
	"cmd/webui/main.go",
	"internal/rpc/client.go",
	"internal/rpc/protocol.go",
	"internal/projects/project.go",
	"internal/projects/store.go",
	"internal/server/brief.go",
	"internal/server/server.go",
	"internal/server/task.go",
	"internal/webui/bridge.go",
	"internal/webui/embed.go",
	"internal/webui/extra_api.go",
	"internal/webui/mock.go",
	"internal/webui/rpcbridge.go",
	"internal/webui/window.go",
	"internal/webui/dist/app.css",
	"internal/webui/dist/app.js",
	"internal/webui/dist/index.html",
	"web/build.mjs",
	"web/index.html",
	"web/package.json",
	"web/preview-chat.html",
	"web/preview-outputs.html",
	"web/tsconfig.json",
	"web/src/App.tsx",
	"web/src/SkeletonApp.tsx",
	"web/src/main.tsx",
	"web/src/api/types.ts",
	"web/src/components/chat/ChatView.tsx",
	"web/src/components/chat/Composer.tsx",
	"web/src/components/chat/MessageList.tsx",
	"web/src/components/fileviewer/FileViewerModal.tsx",
	"web/src/components/outputs/DiffBlock.tsx",
	"web/src/components/outputs/TaskOutputs.tsx",
	"web/src/components/outputs/index.ts",
	"web/src/components/outputs/outputs.css",
	"web/src/components/search/SearchView.tsx",
	"web/src/components/shell/BoardView.tsx",
	"web/src/components/shell/Sidebar.tsx",
	"web/src/styles/alma-theme.css",
	"web/src/styles/tokens.css",
}

func mockFileSize(filePath string) int64 {
	return int64(128 + (len(filePath)*37)%4096)
}

func normalizeMockDir(raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	raw = strings.Trim(raw, "/")
	if raw == "" || raw == "." {
		return ""
	}
	clean := path.Clean(raw)
	if clean == "." {
		return ""
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "\x00invalid"
	}
	return clean
}

func (m *MockBridge) ListProjectFiles(ctx context.Context, p ListProjectFilesParams) (ListProjectFilesResult, error) {
	dir := strings.TrimSpace(p.SubPath)
	if dir == "" {
		dir = strings.TrimSpace(p.Path)
	}
	dir = normalizeMockDir(dir)

	entries := make(map[string]ProjectFileEntry)
	for _, file := range mockProjectFiles {
		parent := path.Dir(file)
		for parent != "." && parent != "/" && parent != "" {
			if _, exists := entries[parent]; !exists {
				entries[parent] = ProjectFileEntry{
					Path: parent,
					Name: path.Base(parent),
					Type: "dir",
					Size: 0,
				}
			}
			parent = path.Dir(parent)
		}
		entries[file] = ProjectFileEntry{
			Path: file,
			Name: path.Base(file),
			Type: "file",
			Size: mockFileSize(file),
		}
	}

	files := make([]ProjectFileEntry, 0)
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	for full, entry := range entries {
		if dir == "" {
			if strings.Contains(full, "/") {
				continue
			}
		} else {
			if !strings.HasPrefix(full, prefix) {
				continue
			}
			if strings.Contains(strings.TrimPrefix(full, prefix), "/") {
				continue
			}
		}
		files = append(files, entry)
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Type != files[j].Type {
			return files[i].Type == "dir"
		}
		return files[i].Name < files[j].Name
	})
	return ListProjectFilesResult{Files: files, Truncated: false}, nil
}

const mockFileDiff = `diff --git a/cmd/webui/main.go b/cmd/webui/main.go
index 3f9a1c2..8b2d4e1 100644
--- a/cmd/webui/main.go
+++ b/cmd/webui/main.go
@@ -1,4 +1,5 @@
 package main
 
 func main() {
-	fmt.Println("hello")
+	fmt.Println("hello, SuperIU")
+	fmt.Println("extra outputs api ready")
`

func (m *MockBridge) GetFileDiff(ctx context.Context, p GetFileDiffParams) (GetFileDiffResult, error) {
	return GetFileDiffResult{Ok: true, Diff: mockFileDiff, Text: mockFileDiff}, nil
}

/* -------------------------------------------------------------------------- */
/* RPCBridge                                                                  */
/* -------------------------------------------------------------------------- */

// extraRPCRequest mirrors the PascalCase JSON wire shape of rpc.Request while
// carrying the newer WebUI file/search fields. Keeping it local to this file
// avoids changing the shared rpc package on branches that predate those ops.
type extraRPCRequest struct {
	Op      string `json:"Op"`
	Project string `json:"Project,omitempty"`
	Thread  string `json:"Thread,omitempty"`
	Path    string `json:"Path,omitempty"`
	SubPath string `json:"SubPath,omitempty"`
	Query   string `json:"Query,omitempty"`
	Content string `json:"Content,omitempty"`
	Limit   int    `json:"Limit,omitempty"`
}

const extraRPCMaxResponse = 96 << 20

// rawRPCTransport is implemented below for the HTTP and SSH transports. It
// lets the extra routes send fields that the local rpc.Request predates and
// decode mixed PascalCase/camelCase responses without touching protocol.go.
type rawRPCTransport interface {
	CallRaw(ctx context.Context, payload any) ([]byte, error)
}

func (h *httpTransport) CallRaw(ctx context.Context, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("superiud rejected request: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, extraRPCMaxResponse+1))
	if err != nil || len(data) > extraRPCMaxResponse {
		return nil, errors.New("incomplete or oversized superiud response")
	}
	return data, nil
}

func (s *sshTransport) CallRaw(ctx context.Context, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sshPath := "/usr/bin/ssh"
	if _, statErr := os.Stat(sshPath); statErr != nil {
		sshPath = "ssh"
	}
	cmd := exec.CommandContext(ctx, sshPath, "-T",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ConnectTimeout=6", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
		"dev", `exec "$HOME/.local/bin/superiud" rpc`)
	cmd.Stdin = bytes.NewReader(body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("ssh superiud rpc: %w: %s", err, shortenText(msg, 200))
		}
		return nil, fmt.Errorf("ssh superiud rpc: %w", err)
	}
	if stdout.Len() > extraRPCMaxResponse {
		return nil, errors.New("oversized superiud response")
	}
	return stdout.Bytes(), nil
}

func (b *RPCBridge) callExtraObject(ctx context.Context, req extraRPCRequest) (map[string]json.RawMessage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if b == nil || b.transport == nil {
		return nil, errors.New("RPC bridge transport unavailable")
	}
	tr, ok := b.transport.(rawRPCTransport)
	if !ok {
		return nil, errors.New("RPC transport does not support extended calls")
	}
	callCtx, cancel := context.WithTimeout(ctx, extraAPIRPCTimeout)
	defer cancel()
	data, err := tr.CallRaw(callCtx, req)
	if err != nil {
		if callCtx.Err() != nil {
			return nil, fmt.Errorf("superiud RPC timeout: %w", callCtx.Err())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("superiud RPC timeout: %w", err)
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("empty superiud response")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, errors.New("invalid superiud response")
	}
	return obj, nil
}

/* -------------------------------------------------------------------------- */
/* Flexible JSON helpers (camelCase + PascalCase)                             */
/* -------------------------------------------------------------------------- */

// jsonLookup checks the expected camelCase/PascalCase key names first, then
// falls back to a case-insensitive match for Go field names such as ProjectID
// vs ProjectId. This keeps real superiud responses readable even when some
// rpc.Response fields are serialized as exported Go names.
func jsonLookup(obj map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	if obj == nil {
		return nil, false
	}
	for _, key := range keys {
		if raw, ok := obj[key]; ok {
			return raw, true
		}
	}
	for _, key := range keys {
		for candidate, raw := range obj {
			if strings.EqualFold(candidate, key) {
				return raw, true
			}
		}
	}
	return nil, false
}

func jsonStringField(obj map[string]json.RawMessage, keys ...string) string {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	return ""
}

func jsonBoolField(obj map[string]json.RawMessage, keys ...string) bool {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.EqualFold(text, "true")
	}
	return false
}

func jsonIntField(obj map[string]json.RawMessage, keys ...string) int {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return 0
	}
	var value int
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	var floatValue float64
	if err := json.Unmarshal(raw, &floatValue); err == nil {
		return int(floatValue)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if parsed, err := strconv.Atoi(text); err == nil {
			return parsed
		}
	}
	return 0
}

func jsonInt64Field(obj map[string]json.RawMessage, keys ...string) int64 {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return 0
	}
	var value int64
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	var floatValue float64
	if err := json.Unmarshal(raw, &floatValue); err == nil {
		return int64(floatValue)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
			return parsed
		}
	}
	return 0
}

func jsonRawArray(obj map[string]json.RawMessage, keys ...string) []json.RawMessage {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return nil
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func extraObjectError(obj map[string]json.RawMessage) string {
	return jsonStringField(obj, "error", "Error")
}

// unwrapExtraResult merges a nested result object (for example ReadFileResult)
// underneath top-level fields so both flattened and nested RPC shapes work.
func unwrapExtraResult(obj map[string]json.RawMessage, keys ...string) map[string]json.RawMessage {
	raw, ok := jsonLookup(obj, keys...)
	if !ok {
		return obj
	}
	var inner map[string]json.RawMessage
	if err := json.Unmarshal(raw, &inner); err != nil || inner == nil {
		return obj
	}
	merged := make(map[string]json.RawMessage, len(inner)+len(obj))
	for key, value := range inner {
		merged[key] = value
	}
	for key, value := range obj {
		merged[key] = value
	}
	return merged
}

func decodeRawObject(raw json.RawMessage) map[string]json.RawMessage {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	return obj
}

/* -------------------------------------------------------------------------- */
/* RPCBridge methods                                                          */
/* -------------------------------------------------------------------------- */

func (b *RPCBridge) ReadFile(ctx context.Context, p ReadFileParams) (ReadFileResult, error) {
	obj, err := b.callExtraObject(ctx, extraRPCRequest{
		Op:      "readFile",
		Project: p.ProjectID,
		Path:    p.Path,
	})
	if err != nil {
		return ReadFileResult{}, fmt.Errorf("readFile failed: %w", err)
	}
	if errMsg := extraObjectError(obj); errMsg != "" {
		return ReadFileResult{}, errors.New(errMsg)
	}
	res := unwrapExtraResult(obj, "readFileResult", "ReadFileResult")
	out := ReadFileResult{
		FilePath:   jsonStringField(res, "filePath", "FilePath"),
		Content:    jsonStringField(res, "content", "Content"),
		Truncated:  jsonBoolField(res, "truncated", "Truncated"),
		Binary:     jsonBoolField(res, "binary", "Binary"),
		TotalLines: jsonIntField(res, "totalLines", "TotalLines"),
	}
	if out.FilePath == "" {
		out.FilePath = p.Path
	}
	return out, nil
}

func (b *RPCBridge) WriteFile(ctx context.Context, p WriteFileParams) (WriteFileResult, error) {
	obj, err := b.callExtraObject(ctx, extraRPCRequest{
		Op:      "writeFile",
		Project: p.ProjectID,
		Path:    p.Path,
		Content: p.Content,
	})
	if err != nil {
		return WriteFileResult{Ok: false, Error: err.Error()}, nil
	}
	if errMsg := extraObjectError(obj); errMsg != "" {
		return WriteFileResult{Ok: false, Error: errMsg}, nil
	}
	res := unwrapExtraResult(obj, "writeFileResult", "WriteFileResult")
	_, hasSaved := jsonLookup(res, "saved", "Saved")
	_, hasOK := jsonLookup(res, "ok", "Ok")
	saved := hasSaved && jsonBoolField(res, "saved", "Saved")
	ok := saved
	if hasOK {
		ok = jsonBoolField(res, "ok", "Ok")
	}
	if !hasSaved && hasOK {
		saved = ok
	}
	filePath := jsonStringField(res, "filePath", "FilePath")
	if filePath == "" {
		filePath = p.Path
	}
	return WriteFileResult{
		Ok:           ok,
		Saved:        saved,
		FilePath:     filePath,
		BytesWritten: jsonIntField(res, "bytesWritten", "BytesWritten"),
	}, nil
}

func (b *RPCBridge) SearchMessages(ctx context.Context, p SearchMessagesParams) (SearchMessagesResult, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	obj, err := b.callExtraObject(ctx, extraRPCRequest{
		Op:      "searchMessages",
		Query:   p.Query,
		Project: p.ProjectID,
		Limit:   limit,
	})
	if err != nil {
		return SearchMessagesResult{Results: []MessageSearchResult{}}, fmt.Errorf("searchMessages failed: %w", err)
	}
	if errMsg := extraObjectError(obj); errMsg != "" {
		return SearchMessagesResult{Results: []MessageSearchResult{}}, errors.New(errMsg)
	}
	res := unwrapExtraResult(obj, "searchMessagesResult", "SearchMessagesResult")
	results := make([]MessageSearchResult, 0)
	for _, raw := range jsonRawArray(res, "results", "Results") {
		item := decodeRawObject(raw)
		if item == nil {
			continue
		}
		results = append(results, MessageSearchResult{
			ProjectID:   jsonStringField(item, "projectId", "ProjectID", "ProjectId"),
			ThreadID:    jsonStringField(item, "threadId", "ThreadID", "ThreadId"),
			ThreadTitle: jsonStringField(item, "threadTitle", "ThreadTitle"),
			MessageID:   jsonStringField(item, "messageId", "MessageID", "MessageId"),
			Snippet:     jsonStringField(item, "snippet", "Snippet"),
			Role:        jsonStringField(item, "role", "Role"),
			CreatedAt:   jsonStringField(item, "createdAt", "CreatedAt"),
		})
	}
	return SearchMessagesResult{Results: results}, nil
}

func (b *RPCBridge) ListProjectFiles(ctx context.Context, p ListProjectFilesParams) (ListProjectFilesResult, error) {
	obj, err := b.callExtraObject(ctx, extraRPCRequest{
		Op:      "listProjectFiles",
		Project: p.ProjectID,
		Path:    p.Path,
		SubPath: p.SubPath,
	})
	if err != nil {
		return ListProjectFilesResult{Files: []ProjectFileEntry{}}, fmt.Errorf("listProjectFiles failed: %w", err)
	}
	if errMsg := extraObjectError(obj); errMsg != "" {
		return ListProjectFilesResult{Files: []ProjectFileEntry{}}, errors.New(errMsg)
	}
	res := unwrapExtraResult(obj, "listProjectFilesResult", "ListProjectFilesResult")
	files := make([]ProjectFileEntry, 0)
	for _, raw := range jsonRawArray(res, "files", "Files") {
		item := decodeRawObject(raw)
		if item == nil {
			continue
		}
		entry := ProjectFileEntry{
			Path: jsonStringField(item, "path", "Path"),
			Name: jsonStringField(item, "name", "Name"),
			Type: jsonStringField(item, "type", "Type"),
			Size: jsonInt64Field(item, "size", "Size"),
		}
		if entry.Name == "" && entry.Path != "" {
			entry.Name = path.Base(entry.Path)
		}
		files = append(files, entry)
	}
	return ListProjectFilesResult{
		Files:     files,
		Truncated: jsonBoolField(res, "truncated", "Truncated"),
	}, nil
}

func appendUniqueID(list []string, id string) []string {
	if id == "" {
		return list
	}
	for _, existing := range list {
		if existing == id {
			return list
		}
	}
	return append(list, id)
}

func (b *RPCBridge) GetFileDiff(ctx context.Context, p GetFileDiffParams) (GetFileDiffResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	projectRef := p.ProjectID
	var projectRoot string
	var candidates []string

	snap, snapErr := b.snapshot(ctx)
	if snapErr == nil {
		if proj := findProject(snap, p.ProjectID); proj != nil {
			projectRef = proj.ID
			projectRoot = proj.Root
			if p.TaskID != "" {
				for i := range proj.Features {
					if proj.Features[i].ID == p.TaskID {
						for _, thread := range proj.Features[i].Threads {
							candidates = appendUniqueID(candidates, thread.ID)
						}
						break
					}
				}
			}
			candidates = appendUniqueID(candidates, resolveMainThread(proj))
			if len(candidates) == 0 {
				for _, thread := range proj.ProjectThreads {
					candidates = appendUniqueID(candidates, thread.ID)
				}
			}
		}
	}
	// If taskId itself is a thread id, or snapshot was unavailable, still try it.
	candidates = appendUniqueID(candidates, p.TaskID)

	var fallbackText string
	var lastErr string
	for _, threadID := range candidates {
		resp, err := b.call(ctx, rpc.Request{
			Op:      "output",
			Project: projectRef,
			Thread:  threadID,
			Path:    p.Path,
		})
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if resp.Error != "" {
			lastErr = resp.Error
			continue
		}
		if resp.Text != "" {
			if resp.Kind == "diff" || strings.Contains(resp.Text, "\n@@") || strings.HasPrefix(resp.Text, "diff --git ") {
				return GetFileDiffResult{Ok: true, Diff: resp.Text, Text: resp.Text}, nil
			}
			if fallbackText == "" {
				fallbackText = resp.Text
			}
			continue
		}
		if resp.Kind == "image" || len(resp.Data) > 0 {
			lastErr = "output is binary or image"
		} else {
			lastErr = "output RPC returned empty text"
		}
	}
	if fallbackText != "" {
		return GetFileDiffResult{Ok: true, Diff: fallbackText, Text: fallbackText}, nil
	}

	// Local git fallback when the project root is reachable on this machine.
	if projectRoot != "" && p.Path != "" {
		if st, statErr := os.Stat(projectRoot); statErr == nil && st.IsDir() {
			gitCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			diff, gitErr := gitOutput(gitCtx, projectRoot, "diff", "HEAD", "--", p.Path)
			cancel()
			if gitErr == nil && strings.TrimSpace(diff) != "" {
				return GetFileDiffResult{Ok: true, Diff: diff, Text: diff}, nil
			}
			if gitErr != nil {
				lastErr = gitErr.Error()
			} else if lastErr == "" {
				lastErr = "git diff returned empty output"
			}
		} else if lastErr == "" {
			lastErr = "项目目录在本机不可达"
		}
	} else if lastErr == "" {
		if snapErr != nil {
			lastErr = snapErr.Error()
		} else {
			lastErr = "项目目录不可达"
		}
	}
	if lastErr == "" {
		lastErr = "无法获取文件 Diff"
	}
	return GetFileDiffResult{Ok: false, Error: lastErr}, nil
}

var (
	_ ExtraAPIBridge = (*MockBridge)(nil)
	_ ExtraAPIBridge = (*RPCBridge)(nil)
)

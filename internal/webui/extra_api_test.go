package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postExtraJSON(t *testing.T, srv *HTTPServer, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestExtraAPIReadWriteFile(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())

	rec := postExtraJSON(t, srv, "/api/readFile", map[string]string{
		"projectId": "p1", "path": "web/src/api/types.ts",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("readFile status = %d body=%s", rec.Code, rec.Body.String())
	}
	var read ReadFileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatalf("decode readFile: %v", err)
	}
	if read.FilePath != "web/src/api/types.ts" || !strings.Contains(read.Content, "ApiBridge") {
		t.Fatalf("readFile = %+v", read)
	}
	if read.TotalLines <= 1 {
		t.Fatalf("totalLines = %d, want > 1", read.TotalLines)
	}

	rec = postExtraJSON(t, srv, "/api/writeFile", map[string]string{
		"projectId": "p1", "path": "web/src/api/types.ts", "content": "// edited\nline2\n",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("writeFile status = %d body=%s", rec.Code, rec.Body.String())
	}
	var written WriteFileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &written); err != nil {
		t.Fatalf("decode writeFile: %v", err)
	}
	if !written.Saved || !written.Ok || written.BytesWritten != len("// edited\nline2\n") {
		t.Fatalf("writeFile = %+v", written)
	}

	rec = postExtraJSON(t, srv, "/api/readFile", map[string]string{
		"projectId": "p1", "path": "web/src/api/types.ts",
	})
	var reread ReadFileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &reread); err != nil {
		t.Fatalf("decode reread: %v", err)
	}
	if reread.Content != "// edited\nline2\n" {
		t.Fatalf("reread content = %q", reread.Content)
	}
}

func TestExtraAPIReadFileRequiresPath(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	rec := postExtraJSON(t, srv, "/api/readFile", map[string]string{"projectId": "p1"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestExtraAPISearchMessages(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	rec := postExtraJSON(t, srv, "/api/searchMessages", map[string]any{
		"query": "WebUI", "limit": 50,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("searchMessages status = %d body=%s", rec.Code, rec.Body.String())
	}
	// SearchView expects a bare JSON array of flat results.
	var results []SearchResultItem
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatalf("decode searchMessages: %v body=%s", err, rec.Body.String())
	}
	if len(results) == 0 {
		t.Fatal("searchMessages returned no results for WebUI")
	}
	for _, r := range results {
		if r.ProjectID == "" || r.MessageID == "" || r.Snippet == "" {
			t.Fatalf("incomplete result: %+v", r)
		}
	}
}

func TestExtraAPIListProjectFiles(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	rec := postExtraJSON(t, srv, "/api/listProjectFiles", map[string]any{"projectId": "p1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("listProjectFiles status = %d body=%s", rec.Code, rec.Body.String())
	}
	var listing ListProjectFilesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode listProjectFiles: %v", err)
	}
	if len(listing.Files) == 0 {
		t.Fatal("listProjectFiles returned no files")
	}
}

func TestExtraAPIGetFileDiff(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	rec := postExtraJSON(t, srv, "/api/getFileDiff", map[string]string{
		"projectId": "p1", "taskId": "task1", "path": "internal/webui/bridge.go",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("getFileDiff status = %d body=%s", rec.Code, rec.Body.String())
	}
	var out FileDiffResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode getFileDiff: %v", err)
	}
	if !strings.Contains(out.Diff, "bridge.go") {
		t.Fatalf("getFileDiff diff = %q", out.Diff)
	}
}

func TestExtraAPIRejectsForeignOrigin(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	body := []byte(`{"projectId":"p1","path":"web/src/api/types.ts"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/readFile", bytes.NewReader(body))
	req.Host = "127.0.0.1:4189"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for foreign Origin", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

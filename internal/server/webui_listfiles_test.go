package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func postListProjectFiles(t *testing.T, s *Server, body string) (int, rpc.Response, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, rpc.Endpoint, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	raw := w.Body.String()
	var resp rpc.Response
	if w.Code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			t.Fatalf("decode response: %v: %s", err, raw)
		}
	}
	return w.Code, resp, raw
}

func TestListProjectFilesRPC(t *testing.T) {
	s := newWebUIServer(t)
	root := t.TempDir()
	created := s.call(rpc.Request{Op: "create", Name: "demo", Root: root})
	if created.Error != "" {
		t.Fatal(created.Error)
	}
	id := created.ID
	for _, dir := range []string{"alpha", "zeta", ".git", "node_modules/pkg", ".github/workflows"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, text := range map[string]string{
		"a.txt":                     "aaa",
		"b.txt":                     "bb",
		"c.txt":                     "c",
		"alpha/a1.txt":              "one",
		"alpha/a2.txt":              "two",
		"zeta/z.txt":                "z",
		".git/HEAD":                 "ref: refs/heads/main\n",
		"node_modules/pkg/index.js": "module.exports = {}\n",
		".DS_Store":                 "junk",
		".github/workflows/ci.yml":  "name: ci\n",
	} {
		webUIWrite(t, filepath.Join(root, filepath.FromSlash(path)), text)
	}

	// Root listing is single-level, dirs first, alphabetical, hidden/ignored out.
	out := s.call(rpc.Request{Op: "listProjectFiles", Project: id})
	if out.Error != "" || out.ListProjectFilesResult == nil {
		t.Fatalf("list root: %+v", out)
	}
	r := out.ListProjectFilesResult
	if r.Truncated {
		t.Fatal("root listing unexpectedly truncated")
	}
	wantNames := []string{"alpha", "zeta", "a.txt", "b.txt", "c.txt"}
	if len(r.Files) != len(wantNames) {
		t.Fatalf("root files = %+v, want names %v", r.Files, wantNames)
	}
	for i, name := range wantNames {
		if r.Files[i].Name != name {
			t.Fatalf("entry %d = %+v, want %q", i, r.Files[i], name)
		}
	}
	if r.Files[0].Type != "dir" || r.Files[0].Path != "alpha" || r.Files[1].Type != "dir" || r.Files[1].Path != "zeta" {
		t.Fatalf("dir entries = %+v", r.Files[:2])
	}
	if r.Files[2].Type != "file" || r.Files[2].Path != "a.txt" || r.Files[2].Size != 3 {
		t.Fatalf("file entry = %+v", r.Files[2])
	}
	for _, f := range r.Files {
		if f.Name == ".git" || f.Name == "node_modules" || f.Name == ".DS_Store" || f.Name == ".github" || f.Name == "a1.txt" {
			t.Fatalf("unexpected root entry: %+v", f)
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"files":[`) || !strings.Contains(string(data), `"truncated":false`) {
		t.Fatalf("response JSON missing top-level camelCase fields: %s", data)
	}

	// Path and SubPath are both accepted by the real HTTP decoder (DisallowUnknownFields).
	for _, body := range []string{
		fmt.Sprintf(`{"Op":"listProjectFiles","Project":%q,"Path":"alpha"}`, id),
		fmt.Sprintf(`{"Op":"listProjectFiles","Project":%q,"SubPath":"alpha"}`, id),
		fmt.Sprintf(`{"Op":"listProjectFiles","Project":%q,"path":"alpha"}`, id),
		fmt.Sprintf(`{"Op":"listProjectFiles","Project":%q,"subPath":"alpha"}`, id),
	} {
		status, resp, raw := postListProjectFiles(t, s, body)
		if status != http.StatusOK || resp.Error != "" || resp.ListProjectFilesResult == nil {
			t.Fatalf("POST %s: status=%d body=%s", body, status, raw)
		}
		files := resp.ListProjectFilesResult.Files
		if len(files) != 2 || files[0].Path != "alpha/a1.txt" || files[1].Path != "alpha/a2.txt" || files[0].Name != "a1.txt" || files[0].Type != "file" {
			t.Fatalf("subdir listing for %s = %+v", body, files)
		}
	}

	// A requested dot-directory can still be opened (but .git stays hidden).
	out = s.call(rpc.Request{Op: "listProjectFiles", Project: id, SubPath: ".github"})
	if out.Error != "" || out.ListProjectFilesResult == nil || len(out.ListProjectFilesResult.Files) != 1 {
		t.Fatalf("dot directory listing = %+v", out)
	}
	if f := out.ListProjectFilesResult.Files[0]; f.Name != "workflows" || f.Path != ".github/workflows" || f.Type != "dir" {
		t.Fatalf("dot directory entry = %+v", f)
	}

	// Traversal outside the project root is rejected.
	if out = s.call(rpc.Request{Op: "listProjectFiles", Project: id, Path: "../../etc"}); out.Error == "" || out.ListProjectFilesResult != nil {
		t.Fatalf("traversal accepted: %+v", out)
	}

	// Symlinks to outside the project are skipped (and cannot be requested).
	outside := t.TempDir()
	webUIWrite(t, filepath.Join(outside, "secret.txt"), "secret")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape_dir")); err != nil {
		t.Fatal(err)
	}
	out = s.call(rpc.Request{Op: "listProjectFiles", Project: id})
	if out.Error != "" || out.ListProjectFilesResult == nil {
		t.Fatalf("listing with escaping symlinks: %+v", out)
	}
	for _, f := range out.ListProjectFilesResult.Files {
		if f.Name == "escape.txt" || f.Name == "escape_dir" {
			t.Fatalf("escaping symlink listed: %+v", f)
		}
	}
	if out = s.call(rpc.Request{Op: "listProjectFiles", Project: id, Path: "escape_dir"}); out.Error == "" || out.ListProjectFilesResult != nil {
		t.Fatalf("escaping symlink directory accepted: %+v", out)
	}

	// MaxEntries truncates after sorting and marks truncated.
	out = s.call(rpc.Request{Op: "listProjectFiles", Project: id, MaxEntries: 2})
	if out.Error != "" || out.ListProjectFilesResult == nil || !out.ListProjectFilesResult.Truncated || len(out.ListProjectFilesResult.Files) != 2 {
		t.Fatalf("truncated listing = %+v", out)
	}
	if out.ListProjectFilesResult.Files[0].Name != "alpha" || out.ListProjectFilesResult.Files[1].Name != "zeta" {
		t.Fatalf("truncated entries = %+v", out.ListProjectFilesResult.Files)
	}

	// Terminal tokens are rejected, like readFile/projectDiff.
	out = s.call(rpc.Request{Op: "listProjectFiles", Project: id, Terminal: "term-x"})
	if out.Error == "" || out.ListProjectFilesResult != nil {
		t.Fatalf("terminal listProjectFiles = %+v", out)
	}
}

package rpc

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
)

func TestResponseWebUIResultsRoundTrip(t *testing.T) {
	base := Response{
		State:    &projects.State{Active: "p1"},
		Revision: "rev1",
		ID:       "id1",
		Text:     "screen text",
		Protocol: Protocol,
		Cursor:   "c1",
		Live:     map[string]Live{"t1": {Thread: "t1", State: "working"}},
	}
	cases := []struct {
		name  string
		set   func(*Response)
		check func(*testing.T, *Response)
		keys  []string
	}{
		{
			name: "gitStatus",
			set: func(r *Response) {
				r.GitStatus = &GitStatus{Branch: "main", Ahead: 1, Behind: 2, Files: []DiffFile{{Path: "a.go", Status: "M", Additions: 2, Deletions: 1, Diff: "@@"}}}
			},
			check: func(t *testing.T, r *Response) {
				if r.GitStatus == nil || r.GitStatus.Branch != "main" || r.GitStatus.Ahead != 1 || len(r.GitStatus.Files) != 1 || r.GitStatus.Files[0].Path != "a.go" {
					t.Fatalf("git status = %+v", r.GitStatus)
				}
			},
			keys: []string{"branch", "ahead", "behind", "files"},
		},
		{
			name: "readFile",
			set: func(r *Response) {
				r.ReadFileResult = &ReadFileResult{FilePath: "src/a.ts", Content: "hello\n", Truncated: true, Binary: false, TotalLines: 1}
			},
			check: func(t *testing.T, r *Response) {
				if r.ReadFileResult == nil || r.ReadFileResult.FilePath != "src/a.ts" || r.ReadFileResult.Content != "hello\n" || !r.ReadFileResult.Truncated || r.ReadFileResult.TotalLines != 1 {
					t.Fatalf("read file = %+v", r.ReadFileResult)
				}
			},
			keys: []string{"filePath", "content", "truncated", "binary", "totalLines"},
		},
		{
			name: "writeFile",
			set: func(r *Response) {
				r.WriteFileResult = &WriteFileResult{FilePath: "src/a.ts", BytesWritten: 5, Saved: true}
			},
			check: func(t *testing.T, r *Response) {
				if r.WriteFileResult == nil || r.WriteFileResult.FilePath != "src/a.ts" || r.WriteFileResult.BytesWritten != 5 || !r.WriteFileResult.Saved {
					t.Fatalf("write file = %+v", r.WriteFileResult)
				}
			},
			keys: []string{"filePath", "bytesWritten", "saved"},
		},
		{
			name: "listProjectFiles",
			set: func(r *Response) {
				r.ListProjectFilesResult = &ListProjectFilesResult{Files: []ProjectFileEntry{{Path: "src", Name: "src", Type: "dir"}, {Path: "a.txt", Name: "a.txt", Type: "file", Size: 3}}, Truncated: true}
			},
			check: func(t *testing.T, r *Response) {
				if r.ListProjectFilesResult == nil || len(r.ListProjectFilesResult.Files) != 2 || r.ListProjectFilesResult.Files[1].Path != "a.txt" || !r.ListProjectFilesResult.Truncated {
					t.Fatalf("list files = %+v", r.ListProjectFilesResult)
				}
			},
			keys: []string{"files", "truncated"},
		},
		{
			name: "searchMessages",
			set: func(r *Response) {
				r.SearchMessagesResult = &SearchMessagesResult{Results: []SearchResult{{ProjectID: "p1", ThreadID: "t1", MessageID: "m1", Snippet: "hello", Role: "assistant"}}}
			},
			check: func(t *testing.T, r *Response) {
				if r.SearchMessagesResult == nil || len(r.SearchMessagesResult.Results) != 1 || r.SearchMessagesResult.Results[0].MessageID != "m1" || r.SearchMessagesResult.Results[0].Snippet != "hello" {
					t.Fatalf("search = %+v", r.SearchMessagesResult)
				}
			},
			keys: []string{"results"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := base
			tc.set(&out)
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range append([]string{"State", "Revision", "Text", "Protocol", "Cursor"}, tc.keys...) {
				if _, ok := fields[key]; !ok {
					t.Fatalf("marshaled JSON missing %q: %s", key, raw)
				}
			}
			var got Response
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if got.State == nil || got.State.Active != "p1" || got.Revision != "rev1" || got.ID != "id1" || got.Text != "screen text" || got.Protocol != Protocol || got.Cursor != "c1" || !reflect.DeepEqual(got.Live, base.Live) {
				t.Fatalf("base fields changed: %+v", got)
			}
			tc.check(t, &got)
		})
	}
}

func TestResponseBaseSnapshotRememberJSONUnaffected(t *testing.T) {
	r := Response{
		State:    &projects.State{Active: "p1", Projects: []projects.Project{{ID: "p1", Name: "P", Root: "/tmp/p"}}},
		Revision: "rev1",
		ID:       "id1",
		Text:     "ok",
		Error:    "some error",
		Protocol: Protocol,
		Cursor:   "c1",
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"State", "Revision", "ID", "Text", "Error", "Protocol", "Cursor"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("base response missing %q: %s", key, raw)
		}
	}
	for _, key := range []string{"branch", "filePath", "files", "results", "content", "truncated"} {
		if _, ok := fields[key]; ok {
			t.Fatalf("base response leaked extension field %q: %s", key, raw)
		}
	}
	var got Response
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.State == nil || got.State.Active != "p1" || len(got.State.Projects) != 1 || got.State.Projects[0].ID != "p1" || got.Revision != "rev1" || got.ID != "id1" || got.Text != "ok" || got.Error != "some error" || got.Protocol != Protocol || got.Cursor != "c1" {
		t.Fatalf("base round-trip changed: %+v", got)
	}
	if got.GitStatus != nil || got.ReadFileResult != nil || got.ListProjectFilesResult != nil || got.WriteFileResult != nil || got.SearchMessagesResult != nil {
		t.Fatalf("unexpected extension results: %+v", got)
	}
}

package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func newExtTestDaemon(t *testing.T, handle func(q rpc.Request) rpc.Response) (*httptest.Server, func() []rpc.Request) {
	t.Helper()
	var mu sync.Mutex
	var seen []rpc.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q rpc.Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(handle(q))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []rpc.Request {
		mu.Lock()
		defer mu.Unlock()
		out := make([]rpc.Request, len(seen))
		copy(out, seen)
		return out
	}
}

func extTestState() *projects.State {
	return &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "SuperIU", Root: "/tmp/superiu-ext-missing",
			Rev:    2,
			Memory: "- old note\n- second\n",
			Notes: []projects.Note{
				{ID: "n1", Text: "old note", At: 1700000000000},
				{ID: "n2", Text: "second", At: 1700000001000},
			},
		}},
	}
}

func TestRPCBridgeEditMemoryPrefersRPCThenFallsBack(t *testing.T) {
	ctx := context.Background()

	t.Run("editMemory rpc", func(t *testing.T) {
		srv, seen := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
			switch q.Op {
			case "snapshot":
				return rpc.Response{State: extTestState()}
			case "editMemory":
				state := extTestState()
				state.Projects[0].Notes[0].Text = q.New
				state.Projects[0].Rev++
				return rpc.Response{State: state}
			case "update":
				t.Fatalf("update fallback should not be called when editMemory succeeds")
			}
			return rpc.Response{}
		})
		bridge, err := NewRPCBridge(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()
		res, err := bridge.EditMemory(ctx, EditMemoryParams{ProjectID: "p1", ID: "n1", Text: "new note", Rev: 2})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Ok || res.Note == nil || res.Note.Text != "new note" {
			t.Fatalf("EditMemory result = %+v", res)
		}
		var sawEdit bool
		for _, q := range seen() {
			if q.Op == "editMemory" {
				sawEdit = true
				if q.Project != "p1" || q.ID != "n1" || q.Old != "old note" || q.New != "new note" || q.Rev != 2 {
					t.Fatalf("editMemory request = %+v", q)
				}
			}
		}
		if !sawEdit {
			t.Fatal("editMemory RPC was not called")
		}
	})

	t.Run("update fallback", func(t *testing.T) {
		srv, seen := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
			switch q.Op {
			case "snapshot":
				return rpc.Response{State: extTestState()}
			case "editMemory":
				return rpc.Response{Error: "unknown operation"}
			case "update":
				state := extTestState()
				state.Projects[0].Memory = q.Memory
				state.Projects[0].Rev++
				return rpc.Response{State: state}
			}
			return rpc.Response{}
		})
		bridge, err := NewRPCBridge(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()
		res, err := bridge.EditMemory(ctx, EditMemoryParams{ProjectID: "p1", ID: "n1", Text: "new note", Rev: 2})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Ok || res.Note == nil || res.Note.Text != "new note" {
			t.Fatalf("fallback EditMemory result = %+v", res)
		}
		var sawUpdate bool
		for _, q := range seen() {
			if q.Op == "update" {
				sawUpdate = true
				if q.Rev != 2 || q.Memory != "- new note\n- second\n" {
					t.Fatalf("update request = %+v", q)
				}
			}
		}
		if !sawUpdate {
			t.Fatal("update fallback was not called")
		}
	})
}

func TestRPCBridgeGetProjectDiffPrefersRPCThenFallsBack(t *testing.T) {
	ctx := context.Background()

	t.Run("projectDiff rpc", func(t *testing.T) {
		srv, seen := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
			switch q.Op {
			case "snapshot":
				return rpc.Response{State: extTestState()}
			case "projectDiff":
				return rpc.Response{GitStatus: &rpc.GitStatus{
					Branch: "feat/remote", Ahead: 1, Behind: 2,
					Files: []rpc.DiffFile{{Path: "a.go", Status: "M", Additions: 3, Deletions: 1, Diff: "@@"}},
				}}
			}
			return rpc.Response{}
		})
		bridge, err := NewRPCBridge(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()
		diff, err := bridge.GetProjectDiff(ctx, ProjectParams{ProjectID: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		if diff.Branch != "feat/remote" || diff.Ahead != 1 || diff.Behind != 2 ||
			len(diff.Files) != 1 || diff.Files[0].Path != "a.go" || diff.Files[0].Additions != 3 {
			t.Fatalf("diff = %+v", diff)
		}
		var sawDiff bool
		for _, q := range seen() {
			if q.Op == "projectDiff" {
				sawDiff = true
				if q.Project != "p1" {
					t.Fatalf("projectDiff request = %+v", q)
				}
			}
		}
		if !sawDiff {
			t.Fatal("projectDiff RPC was not called")
		}
	})

	t.Run("local git fallback", func(t *testing.T) {
		srv, _ := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
			switch q.Op {
			case "snapshot":
				return rpc.Response{State: extTestState()}
			case "projectDiff":
				return rpc.Response{Error: "unknown operation"}
			}
			return rpc.Response{}
		})
		bridge, err := NewRPCBridge(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()
		diff, err := bridge.GetProjectDiff(ctx, ProjectParams{ProjectID: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		if diff.Files == nil || len(diff.Files) != 0 {
			t.Fatalf("fallback diff = %+v", diff)
		}
	})
}

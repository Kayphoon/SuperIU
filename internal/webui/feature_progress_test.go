package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runTestGit(t, dir, "init", "-b", "master")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "user.name", "Test")
	runTestGit(t, dir, "commit", "--allow-empty", "-m", "base")
	return dir
}

func TestMockFeatureProgressHTTP(t *testing.T) {
	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	status, out := postJSON(t, srv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("getFeatureProgress status = %d, body=%v", status, out)
	}
	raw, _ := json.Marshal(out)
	for _, key := range []string{"ok", "updatedAt", "masterSha", "counts", "features"} {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("response missing %q: %s", key, raw)
		}
	}
	var progress FeatureProgress
	if err := json.Unmarshal(raw, &progress); err != nil {
		t.Fatalf("decode feature progress: %v", err)
	}
	if !progress.Ok || progress.UpdatedAt == "" || progress.MasterSha == "" {
		t.Fatalf("incomplete header: %+v", progress)
	}
	if progress.Counts.Total != 22 || progress.Counts.Working != 4 ||
		progress.Counts.DoneUnmerged != 5 || progress.Counts.Merged != 13 {
		t.Fatalf("counts = %+v, want total 22 / working 4 / doneUnmerged 5 / merged 13", progress.Counts)
	}
	if progress.Counts.Total != progress.Counts.Working+progress.Counts.DoneUnmerged+progress.Counts.Merged {
		t.Fatalf("counts do not add up: %+v", progress.Counts)
	}
	if len(progress.Features) != progress.Counts.Total {
		t.Fatalf("features = %d, want %d", len(progress.Features), progress.Counts.Total)
	}
	for _, f := range progress.Features {
		if f.ID == "" || f.Title == "" || f.Branch == "" || f.SHA == "" {
			t.Fatalf("incomplete feature: %+v", f)
		}
		switch f.Status {
		case "working", "doneUnmerged":
			if f.MergedSha != "" {
				t.Fatalf("non-merged feature has mergedSha: %+v", f)
			}
		case "merged":
			if f.MergedSha != progress.MasterSha {
				t.Fatalf("merged feature sha = %q, want %q", f.MergedSha, progress.MasterSha)
			}
		default:
			t.Fatalf("unknown status %q", f.Status)
		}
	}

	// Simulated merge transitions one doneUnmerged feature into merged.
	next := mock.AdvanceFeatureProgress()
	if next.Counts.Merged != 14 || next.Counts.DoneUnmerged != 4 || next.Counts.Working != 4 ||
		next.Counts.Total != 22 {
		t.Fatalf("after transition counts = %+v", next.Counts)
	}
	status, out = postJSON(t, srv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("second getFeatureProgress status = %d", status)
	}
	raw, _ = json.Marshal(out)
	var after FeatureProgress
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if after.Counts.Merged != 14 || after.Counts.DoneUnmerged != 4 {
		t.Fatalf("HTTP after transition counts = %+v", after.Counts)
	}
}

func TestFeatureProgressForeignOriginRejected(t *testing.T) {
	srv := NewHTTPServer(NewMockBridge())
	body := []byte(`{"projectId":"p1"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/getFeatureProgress", bytes.NewReader(body))
	req.Host = "127.0.0.1:4189"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestFeatureProgressUnsupportedBridge(t *testing.T) {
	srv := NewHTTPServer(bridgeWithoutUsage{Bridge: NewMockBridge()})
	rec := postExtraJSON(t, srv, "/api/getFeatureProgress", map[string]any{"projectId": "p1"})
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestFeatureProgressGitAncestryAndCache(t *testing.T) {
	oldTTL := featureProgressCacheTTL
	featureProgressCacheTTL = 0
	t.Cleanup(func() { featureProgressCacheTTL = oldTTL })

	root := newTestGitRepo(t)

	// feat/pending has a commit that is not merged yet.
	runTestGit(t, root, "checkout", "-b", "feat/pending")
	if err := exec.Command("git", "-C", root, "commit", "--allow-empty", "-m", "pending work").Run(); err != nil {
		t.Fatal(err)
	}
	pendingSHA := runTestGit(t, root, "rev-parse", "HEAD")

	// feat/working branches from master and keeps working.
	runTestGit(t, root, "checkout", "master")
	runTestGit(t, root, "checkout", "-b", "feat/working")
	if err := exec.Command("git", "-C", root, "commit", "--allow-empty", "-m", "work in progress").Run(); err != nil {
		t.Fatal(err)
	}

	state := &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "SuperIU", Root: root, PrimaryID: "main",
			ProjectThreads: []projects.Thread{{ID: "main", Agent: "claude"}},
			Features: []projects.Feature{
				{
					ID: "f1", Title: "已完成待合并", Status: "done",
					Threads: []projects.Thread{{ID: "w1", Branch: "feat/pending"}},
				},
				{
					ID: "f2", Title: "开发中功能", Status: "doing",
					Threads: []projects.Thread{{ID: "w2", Branch: "feat/working"}},
				},
			},
		}},
	}
	live := map[string]rpc.Live{
		"w1": {Thread: "w1", State: "done"},
		"w2": {Thread: "w2", State: "working"},
	}
	daemon, _ := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
		if q.Op == "snapshot" {
			return rpc.Response{State: state, Live: live}
		}
		return rpc.Response{}
	})
	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	srv := httptest.NewServer(NewHTTPServer(bridge))
	defer srv.Close()

	// Keep the 8-second cache active for the first two calls so the merge
	// below is not observed until the cache is bypassed.
	featureProgressCacheTTL = 8 * time.Second

	status, out := postJSON(t, srv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("status = %d body=%v", status, out)
	}
	raw, _ := json.Marshal(out)
	var first FeatureProgress
	if err := json.Unmarshal(raw, &first); err != nil {
		t.Fatal(err)
	}
	if first.Counts.Total != 2 || first.Counts.DoneUnmerged != 1 || first.Counts.Working != 1 || first.Counts.Merged != 0 {
		t.Fatalf("before merge counts = %+v", first.Counts)
	}
	if first.MasterSha == "" {
		t.Fatal("masterSha is empty")
	}
	if first.Features[0].Status != "doneUnmerged" || first.Features[0].SHA != pendingSHA {
		t.Fatalf("f1 before merge = %+v, want doneUnmerged sha %s", first.Features[0], pendingSHA)
	}
	if first.Features[1].Status != "working" {
		t.Fatalf("f2 before merge = %+v, want working", first.Features[1])
	}

	// Merge feat/pending into master. The cached response still shows old counts.
	runTestGit(t, root, "checkout", "master")
	runTestGit(t, root, "merge", "--no-ff", "feat/pending", "-m", "merge pending")
	mergedMasterSHA := runTestGit(t, root, "rev-parse", "master")

	status, out = postJSON(t, srv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("cached status = %d", status)
	}
	raw, _ = json.Marshal(out)
	var cached FeatureProgress
	if err := json.Unmarshal(raw, &cached); err != nil {
		t.Fatal(err)
	}
	if cached.Counts.Merged != 0 || cached.MasterSha != first.MasterSha {
		t.Fatalf("expected cached response before merge, got %+v", cached)
	}

	// Bypass the cache and verify merge-base --is-ancestor marks it merged.
	featureProgressCacheTTL = 0
	status, out = postJSON(t, srv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("after merge status = %d body=%v", status, out)
	}
	raw, _ = json.Marshal(out)
	var after FeatureProgress
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if after.Counts.Merged != 1 || after.Counts.DoneUnmerged != 0 || after.Counts.Working != 1 ||
		after.Counts.Total != 2 {
		t.Fatalf("after merge counts = %+v", after.Counts)
	}
	if after.MasterSha != mergedMasterSHA {
		t.Fatalf("masterSha = %q, want %q", after.MasterSha, mergedMasterSHA)
	}
	if after.Features[0].Status != "merged" || after.Features[0].MergedSha != mergedMasterSHA {
		t.Fatalf("f1 after merge = %+v", after.Features[0])
	}
	if after.Features[1].Status != "working" {
		t.Fatalf("f2 after merge = %+v", after.Features[1])
	}

	// When the snapshot has no features, non-main worker threads are used.
	workerState := &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "SuperIU", Root: root, PrimaryID: "main",
			ProjectThreads: []projects.Thread{
				{ID: "main", Agent: "claude"},
				{ID: "w1", Agent: "codex", Task: "worker fallback", Branch: "feat/pending"},
			},
		}},
	}
	workerDaemon, _ := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
		if q.Op == "snapshot" {
			return rpc.Response{State: workerState, Live: map[string]rpc.Live{"w1": {Thread: "w1", State: "done"}}}
		}
		return rpc.Response{}
	})
	workerBridge, err := NewRPCBridge(workerDaemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer workerBridge.Close()
	workerSrv := httptest.NewServer(NewHTTPServer(workerBridge))
	defer workerSrv.Close()
	status, out = postJSON(t, workerSrv.URL, "getFeatureProgress", map[string]any{"projectId": "p1"})
	if status != http.StatusOK {
		t.Fatalf("worker fallback status = %d body=%v", status, out)
	}
	raw, _ = json.Marshal(out)
	var fallback FeatureProgress
	if err := json.Unmarshal(raw, &fallback); err != nil {
		t.Fatal(err)
	}
	if fallback.Counts.Total != 1 || fallback.Counts.Merged != 1 || len(fallback.Features) != 1 {
		t.Fatalf("worker fallback = %+v", fallback)
	}
	if fallback.Features[0].ID != "w1" || fallback.Features[0].Status != "merged" {
		t.Fatalf("worker fallback feature = %+v", fallback.Features[0])
	}
}

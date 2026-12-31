package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func mergeTrainStatusFromBody(t *testing.T, body map[string]any) MergeTrainStatusResult {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal status body: %v", err)
	}
	var out MergeTrainStatusResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal status body: %v", err)
	}
	return out
}

func TestMockMergeTrainEndpoints(t *testing.T) {
	oldDuration := mockMergeTrainDuration
	mockMergeTrainDuration = 120 * time.Millisecond
	defer func() { mockMergeTrainDuration = oldDuration }()

	mock := NewMockBridge()
	srv := httptest.NewServer(NewHTTPServer(mock))
	defer srv.Close()

	status := mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if !status.Ok {
		t.Fatalf("mock status ok = false: %+v", status)
	}
	if len(status.Queue) != 3 {
		t.Fatalf("mock initial queue = %d, want 3", len(status.Queue))
	}
	if status.Running == nil || status.Running.Stage != "testing" {
		t.Fatalf("mock initial running = %+v, want testing", status.Running)
	}
	if len(status.History) != 5 {
		t.Fatalf("mock initial history = %d, want 5", len(status.History))
	}
	if status.Stats.QueuedCount != 3 || status.Stats.RunningCount != 1 || status.Stats.MergedCount != 5 {
		t.Fatalf("mock initial stats = %+v", status.Stats)
	}

	// Pause / resume the seeded run.
	paused := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "pause"})
	if paused["ok"] != true {
		t.Fatalf("mock pause = %v", paused)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if !status.Paused || status.Running == nil {
		t.Fatalf("mock paused status = %+v", status)
	}
	resumed := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "resume"})
	if resumed["ok"] != true {
		t.Fatalf("mock resume = %v", resumed)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if status.Paused {
		t.Fatalf("mock status still paused after resume: %+v", status)
	}

	// Trigger one selected branch: old run moves to history, new run starts.
	trigger := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{
		"action": "trigger", "branchNames": []string{"feat/webui-shell"},
	})
	if trigger["ok"] != true || trigger["started"] != true {
		t.Fatalf("mock trigger = %v", trigger)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if status.Running == nil || len(status.Running.BranchNames) != 1 || status.Running.BranchNames[0] != "feat/webui-shell" {
		t.Fatalf("mock running after trigger = %+v", status.Running)
	}
	if len(status.Queue) != 2 {
		t.Fatalf("mock queue after trigger = %d, want 2", len(status.Queue))
	}
	if len(status.History) != 7 {
		t.Fatalf("mock history after trigger = %d, want 7 (5 + old running 2)", len(status.History))
	}
	if status.Running.Stage != "merging" {
		t.Fatalf("mock running stage after trigger = %q, want merging", status.Running.Stage)
	}

	// After the simulated duration the run moves into history.
	time.Sleep(180 * time.Millisecond)
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if status.Running != nil {
		t.Fatalf("mock running should be nil after completion: %+v", status.Running)
	}
	if len(status.Queue) != 2 {
		t.Fatalf("mock queue after completion = %d, want 2", len(status.Queue))
	}
	if len(status.History) != 8 {
		t.Fatalf("mock history after completion = %d, want 8", len(status.History))
	}
	if status.History[0].Branch != "feat/webui-shell" || status.History[0].Status != "merged" {
		t.Fatalf("mock newest history = %+v", status.History[0])
	}
	if status.Stats.QueuedCount != 2 || status.Stats.RunningCount != 0 || status.Stats.MergedCount != 8 {
		t.Fatalf("mock stats after completion = %+v", status.Stats)
	}

	// Pause without a running train is rejected.
	pauseIdle := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "pause"})
	if pauseIdle["ok"] != false || pauseIdle["error"] == nil {
		t.Fatalf("mock pause idle = %v", pauseIdle)
	}

	// Trigger with no branchNames takes the remaining queue.
	triggerAll := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "trigger"})
	if triggerAll["ok"] != true {
		t.Fatalf("mock trigger all = %v", triggerAll)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if status.Running == nil || len(status.Running.BranchNames) != 2 || len(status.Queue) != 0 {
		t.Fatalf("mock trigger all status = running %+v queue %d", status.Running, len(status.Queue))
	}
	time.Sleep(180 * time.Millisecond)
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{}))
	if status.Running != nil || len(status.History) != 10 {
		t.Fatalf("mock after trigger all completion = running %+v history %d", status.Running, len(status.History))
	}

	// Empty queue trigger is rejected.
	emptyTrigger := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "trigger"})
	if emptyTrigger["ok"] != false || emptyTrigger["error"] == nil {
		t.Fatalf("mock empty trigger = %v", emptyTrigger)
	}

	// Unknown action is a bad request.
	code, body := postJSON(t, srv.URL, "mergeTrainAction", map[string]any{"action": "merge-everything"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid action status = %d body = %v", code, body)
	}
}

func runMergeTrainGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func setupMergeTrainRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runMergeTrainGit(t, dir, "init")
	runMergeTrainGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/master")
	runMergeTrainGit(t, dir, "config", "user.name", "Test")
	runMergeTrainGit(t, dir, "config", "user.email", "test@example.com")

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("base.txt", "base\n")
	runMergeTrainGit(t, dir, "add", "base.txt")
	runMergeTrainGit(t, dir, "commit", "-m", "chore: base commit")

	commitOnBranch := func(branch, file, content, message string) {
		runMergeTrainGit(t, dir, "checkout", "-b", branch, "master")
		write(file, content)
		runMergeTrainGit(t, dir, "add", file)
		runMergeTrainGit(t, dir, "commit", "-m", message)
	}

	commitOnBranch("feat/unmerged-one", "feat1.txt", "one\n", "feat: unmerged one")
	commitOnBranch("fix/unmerged-two", "fix2.txt", "two\n", "fix: unmerged two")
	commitOnBranch("train/queued-branch", "train3.txt", "three\n", "train: queued branch")
	commitOnBranch("chore/skip-me", "chore.txt", "skip\n", "chore: should be filtered out")
	commitOnBranch("feat/worker-done", "worker.txt", "worker\n", "feat: completed worker branch")
	commitOnBranch("feat/worker-working", "working.txt", "working\n", "feat: still working worker branch")
	commitOnBranch("feat/merged-branch", "merged.txt", "merged\n", "feat: already merged branch")

	runMergeTrainGit(t, dir, "checkout", "master")
	runMergeTrainGit(t, dir, "merge", "--no-ff", "feat/merged-branch", "-m", "Merge branch 'feat/merged-branch'")
	return dir
}

func TestRPCBridgeMergeTrainStatusQueueAndOrigin(t *testing.T) {
	dir := setupMergeTrainRepo(t)

	state := &projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "MergeTrainTest", Root: dir,
			Features: []projects.Feature{{
				ID: "f1", Title: "workers",
				Threads: []projects.Thread{
					{ID: "t-done", Agent: "claude", Branch: "feat/worker-done", Dir: dir},
					{ID: "t-working", Agent: "codex", Branch: "feat/worker-working", Dir: dir},
				},
			}},
		}},
	}
	live := map[string]rpc.Live{
		"t-done":    {Thread: "t-done", State: "done"},
		"t-working": {Thread: "t-working", State: "working"},
	}
	daemon, _ := newExtTestDaemon(t, func(q rpc.Request) rpc.Response {
		if q.Op != "snapshot" {
			t.Fatalf("unexpected RPC op %q", q.Op)
		}
		return rpc.Response{State: state, Live: live}
	})
	bridge, err := NewRPCBridge(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	srv := httptest.NewServer(NewHTTPServer(bridge))
	defer srv.Close()

	status := mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{"projectId": "p1"}))
	if !status.Ok {
		t.Fatalf("real status ok = false: %+v", status)
	}
	if status.Running != nil {
		t.Fatalf("real status running = %+v, want nil", status.Running)
	}

	byBranch := map[string]MergeTrainQueueItem{}
	for _, item := range status.Queue {
		byBranch[item.Branch] = item
	}
	for _, want := range []string{"feat/unmerged-one", "fix/unmerged-two", "train/queued-branch", "feat/worker-done", "feat/worker-working"} {
		if _, ok := byBranch[want]; !ok {
			t.Fatalf("queue missing %q: %+v", want, status.Queue)
		}
	}
	for _, unwanted := range []string{"chore/skip-me", "feat/merged-branch"} {
		if _, ok := byBranch[unwanted]; ok {
			t.Fatalf("queue should not contain %q: %+v", unwanted, status.Queue)
		}
	}
	if byBranch["feat/worker-done"].Source != "worker" {
		t.Fatalf("feat/worker-done source = %q, want worker", byBranch["feat/worker-done"].Source)
	}
	if byBranch["feat/worker-working"].Source != "branch" {
		t.Fatalf("feat/worker-working source = %q, want branch", byBranch["feat/worker-working"].Source)
	}
	unmerged := byBranch["feat/unmerged-one"]
	if unmerged.HeadSha == "" || len(unmerged.HeadSha) > 7 {
		t.Fatalf("feat/unmerged-one headSha = %q", unmerged.HeadSha)
	}
	if unmerged.Subject != "feat: unmerged one" {
		t.Fatalf("feat/unmerged-one subject = %q", unmerged.Subject)
	}
	if unmerged.AheadCount != 1 {
		t.Fatalf("feat/unmerged-one aheadCount = %d, want 1", unmerged.AheadCount)
	}
	if unmerged.Status != "ready" || unmerged.Source != "branch" {
		t.Fatalf("feat/unmerged-one status/source = %q/%q", unmerged.Status, unmerged.Source)
	}
	if len(status.History) != 1 {
		t.Fatalf("history = %+v, want 1 merge commit", status.History)
	}
	if status.History[0].Branch != "feat/merged-branch" || !strings.Contains(status.History[0].Subject, "Merge branch 'feat/merged-branch'") {
		t.Fatalf("history entry = %+v", status.History[0])
	}
	if status.History[0].SHA == "" || status.History[0].MergedAt == "" || status.History[0].Status != "merged" {
		t.Fatalf("history metadata = %+v", status.History[0])
	}
	if status.Stats.QueuedCount != len(status.Queue) || status.Stats.RunningCount != 0 || status.Stats.MergedCount != len(status.History) {
		t.Fatalf("stats = %+v", status.Stats)
	}

	// Trigger without any configured script updates the queue only and says so.
	action := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{
		"action": "trigger", "branchNames": []string{"feat/unmerged-one"}, "projectId": "p1",
	})
	if action["ok"] != false {
		t.Fatalf("trigger without script = %v", action)
	}
	if msg, _ := action["error"].(string); !strings.Contains(msg, "未配置合并班车执行脚本，已仅更新队列") {
		t.Fatalf("trigger without script error = %q", msg)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{"projectId": "p1"}))
	marked := false
	for _, item := range status.Queue {
		if item.Branch == "feat/unmerged-one" {
			marked = item.Status == "queued"
		}
	}
	if !marked {
		t.Fatalf("feat/unmerged-one was not marked queued: %+v", status.Queue)
	}

	// Pause/resume update bridge state; invalid actions are rejected.
	if res := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "pause"}); res["ok"] != true {
		t.Fatalf("pause = %v", res)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{"projectId": "p1"}))
	if !status.Paused {
		t.Fatalf("status paused = false after pause")
	}
	if res := mustOK(t, srv.URL, "mergeTrainAction", map[string]any{"action": "resume"}); res["ok"] != true {
		t.Fatalf("resume = %v", res)
	}
	code, body := postJSON(t, srv.URL, "mergeTrainAction", map[string]any{"action": "bogus"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid action status = %d body = %v", code, body)
	}

	// CORS: a non-loopback Origin must be rejected with 403.
	code, _, _ = requestWithOrigin(t, http.MethodPost, srv.URL+"/api/mergeTrainStatus", "https://evil.example.com", map[string]any{"projectId": "p1"})
	if code != http.StatusForbidden {
		t.Fatalf("evil origin status = %d, want 403", code)
	}
	code, _, _ = requestWithOrigin(t, http.MethodPost, srv.URL+"/api/mergeTrainAction", "https://evil.example.com", map[string]any{"action": "trigger"})
	if code != http.StatusForbidden {
		t.Fatalf("evil origin action status = %d, want 403", code)
	}

	// Prefer .superiu/merge-train-log.json when present.
	if err := os.MkdirAll(filepath.Join(dir, ".superiu"), 0o755); err != nil {
		t.Fatal(err)
	}
	logJSON := `{"history":[{"sha":"abc1234","subject":"custom merge","branch":"train/custom","mergedAt":"2025-01-02T03:04:05Z","status":"merged"}]}`
	if err := os.WriteFile(filepath.Join(dir, ".superiu", "merge-train-log.json"), []byte(logJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	status = mergeTrainStatusFromBody(t, mustOK(t, srv.URL, "mergeTrainStatus", map[string]any{"projectId": "p1"}))
	if len(status.History) != 1 || status.History[0].SHA != "abc1234" || status.History[0].Branch != "train/custom" {
		t.Fatalf("log-file history = %+v", status.History)
	}
}

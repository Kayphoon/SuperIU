package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// MergeTrainBridge is an optional extension for the merge queue / merge train
// view. It stays separate from Bridge so the original 20-method contract does
// not change and older bridges keep compiling.
type MergeTrainBridge interface {
	GetMergeTrainStatus(ctx context.Context, params MergeTrainStatusParams) (MergeTrainStatusResult, error)
	MergeTrainAction(ctx context.Context, params MergeTrainActionParams) (MergeTrainActionResponse, error)
}

type MergeTrainStatusParams struct {
	ProjectID string `json:"projectId,omitempty"`
}

type MergeTrainRunning struct {
	ID          string   `json:"id"`
	BranchNames []string `json:"branchNames"`
	Stage       string   `json:"stage"` // testing | merging | pushing
	StartedAt   string   `json:"startedAt"`
	Detail      string   `json:"detail,omitempty"`
}

type MergeTrainQueueItem struct {
	Branch     string `json:"branch"`
	HeadSha    string `json:"headSha"`
	Subject    string `json:"subject"`
	Author     string `json:"author,omitempty"`
	AheadCount int    `json:"aheadCount,omitempty"`
	Status     string `json:"status"` // ready | testing | conflict | queued
	Source     string `json:"source,omitempty"`
}

type MergeTrainHistoryItem struct {
	SHA      string `json:"sha"`
	Subject  string `json:"subject"`
	Branch   string `json:"branch,omitempty"`
	MergedAt string `json:"mergedAt"`
	Status   string `json:"status"` // merged
}

type MergeTrainStats struct {
	QueuedCount  int `json:"queuedCount"`
	RunningCount int `json:"runningCount"`
	MergedCount  int `json:"mergedCount"`
}

type MergeTrainStatusResult struct {
	Ok      bool                    `json:"ok"`
	Running *MergeTrainRunning      `json:"running"`
	Queue   []MergeTrainQueueItem   `json:"queue"`
	History []MergeTrainHistoryItem `json:"history"`
	Stats   MergeTrainStats         `json:"stats"`
	Paused  bool                    `json:"paused,omitempty"`
	Error   string                  `json:"error,omitempty"`
}

type MergeTrainActionParams struct {
	Action      string   `json:"action"`
	BranchNames []string `json:"branchNames,omitempty"`
	ProjectID   string   `json:"projectId,omitempty"`
}

type MergeTrainActionResponse struct {
	Ok          bool                    `json:"ok"`
	Action      string                  `json:"action,omitempty"`
	BranchNames []string                `json:"branchNames,omitempty"`
	Started     bool                    `json:"started,omitempty"`
	Pid         int                     `json:"pid,omitempty"`
	Detail      string                  `json:"detail,omitempty"`
	Error       string                  `json:"error,omitempty"`
	Status      *MergeTrainStatusResult `json:"status,omitempty"`
}

const (
	mergeTrainTotalTimeout = 8 * time.Second
	mergeTrainGitTimeout   = 2 * time.Second
)

// handleMergeTrainAPI is called from HTTPServer.handleAPI for mergeTrainStatus
// and mergeTrainAction. CORS origin validation already runs in ServeHTTP
// before handleAPI, so every request here has passed the same origin check as
// the rest of the bridge.
func (s *HTTPServer) handleMergeTrainAPI(w http.ResponseWriter, r *http.Request, method string) {
	mb, ok := s.Bridge.(MergeTrainBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持合并班车接口")
		return
	}
	ctx := r.Context()
	var (
		result any
		err    error
	)
	switch method {
	case "mergeTrainStatus":
		var p MergeTrainStatusParams
		if err = decodeJSON(r, &p); err == nil {
			result, err = mb.GetMergeTrainStatus(ctx, p)
		}
	case "mergeTrainAction":
		var p MergeTrainActionParams
		if err = decodeJSON(r, &p); err == nil {
			switch strings.ToLower(strings.TrimSpace(p.Action)) {
			case "trigger", "pause", "resume":
			default:
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported action: %q", p.Action))
				return
			}
			result, err = mb.MergeTrainAction(ctx, p)
		}
	default:
		writeError(w, http.StatusNotFound, "unknown merge train method: "+method)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// --- MockBridge merge train simulation ---

type mockMergeTrainState struct {
	running      *MergeTrainRunning
	runningItems []MergeTrainQueueItem
	queue        []MergeTrainQueueItem
	history      []MergeTrainHistoryItem
	paused       bool
	pausedStage  string
	remaining    time.Duration
	runStartedAt time.Time
	completesAt  time.Time
	seq          int
}

// mockMergeTrainDuration is a variable so tests can shorten the simulated run.
var mockMergeTrainDuration = 2500 * time.Millisecond

func mockAgo(now time.Time, d time.Duration) string {
	return now.Add(-d).UTC().Format(time.RFC3339)
}

func newMockMergeTrainState() *mockMergeTrainState {
	now := time.Now().UTC()
	return &mockMergeTrainState{
		running: &MergeTrainRunning{
			ID:          "train-20250308-01",
			BranchNames: []string{"feat/mock-data", "fix/inbox-badge"},
			Stage:       "testing",
			StartedAt:   mockAgo(now, 42*time.Second),
			Detail:      "正在跑 go test ./...（2/4 包通过）",
		},
		runningItems: []MergeTrainQueueItem{
			{
				Branch: "feat/mock-data", HeadSha: "b7e4c21",
				Subject: "feat(webui): 补齐 MockBridge 数据与交互",
				Author:  "pi", AheadCount: 3, Status: "testing", Source: "worker",
			},
			{
				Branch: "fix/inbox-badge", HeadSha: "5f8a0d9",
				Subject: "fix(webui): 收件箱角标未读数同步",
				Author:  "claude", AheadCount: 1, Status: "testing", Source: "branch",
			},
		},
		queue: []MergeTrainQueueItem{
			{
				Branch: "feat/webui-shell", HeadSha: "a1b2c3d",
				Subject: "feat(webui): 三栏壳层与项目分组侧边栏",
				Author:  "xkf", AheadCount: 4, Status: "ready", Source: "branch",
			},
			{
				Branch: "fix/sse-reconnect", HeadSha: "7d9e2f1",
				Subject: "fix(webui): SSE 断线后指数退避重连",
				Author:  "dev", AheadCount: 2, Status: "queued", Source: "worker",
			},
			{
				Branch: "train/tabs-filetree", HeadSha: "3c4f5a6",
				Subject: "merge: origin/master (train merges for tabs/filetree/notify)",
				Author:  "train", AheadCount: 6, Status: "conflict", Source: "branch",
			},
		},
		history: []MergeTrainHistoryItem{
			{
				SHA: "9f2c1ab", Subject: "merge: origin/master (train merges for chat/search)",
				Branch: "train/chat-search", MergedAt: mockAgo(now, 18*time.Minute), Status: "merged",
			},
			{
				SHA: "4b8d0e2", Subject: "merge: origin/master (train merges for outputs/fileviewer)",
				Branch: "train/outputs-fileviewer", MergedAt: mockAgo(now, 70*time.Minute), Status: "merged",
			},
			{
				SHA: "c7a91f4", Subject: "merge: origin/master (train merges for notify/settings)",
				Branch: "train/notify-settings", MergedAt: mockAgo(now, 3*time.Hour), Status: "merged",
			},
			{
				SHA: "e3f5b67", Subject: "merge: origin/master (train merges for command/shell)",
				Branch: "train/command-shell", MergedAt: mockAgo(now, 22*time.Hour), Status: "merged",
			},
			{
				SHA: "1a6c9d3", Subject: "merge: origin/master (train merges for rpc-bridge/terminal)",
				Branch: "train/rpc-terminal", MergedAt: mockAgo(now, 46*time.Hour), Status: "merged",
			},
		},
	}
}

func (m *MockBridge) ensureMockMergeTrainLocked() *mockMergeTrainState {
	if m.mergeTrain == nil {
		m.mergeTrain = newMockMergeTrainState()
	}
	return m.mergeTrain
}

func (m *MockBridge) finishMockRunLocked(now time.Time) {
	st := m.mergeTrain
	if st == nil || st.running == nil {
		return
	}
	entries := make([]MergeTrainHistoryItem, 0, len(st.running.BranchNames))
	if len(st.runningItems) > 0 {
		for _, item := range st.runningItems {
			sha := item.HeadSha
			if len(sha) > 7 {
				sha = sha[:7]
			}
			if sha == "" {
				sha = "0000000"
			}
			entries = append(entries, MergeTrainHistoryItem{
				SHA:      sha,
				Subject:  "merge: " + item.Branch + " → master",
				Branch:   item.Branch,
				MergedAt: now.UTC().Format(time.RFC3339),
				Status:   "merged",
			})
		}
	} else {
		for _, name := range st.running.BranchNames {
			entries = append(entries, MergeTrainHistoryItem{
				SHA:      "0000000",
				Subject:  "merge: " + name + " → master",
				Branch:   name,
				MergedAt: now.UTC().Format(time.RFC3339),
				Status:   "merged",
			})
		}
	}
	st.history = append(entries, st.history...)
	if len(st.history) > 12 {
		st.history = st.history[:12]
	}
	st.running = nil
	st.runningItems = nil
	st.paused = false
	st.pausedStage = ""
	st.remaining = 0
	st.runStartedAt = time.Time{}
	st.completesAt = time.Time{}
}

func (m *MockBridge) advanceMockMergeTrainLocked(now time.Time) {
	st := m.mergeTrain
	if st == nil || st.running == nil || st.paused {
		return
	}
	// The seeded initial run stays visible until a trigger starts a new one.
	if st.completesAt.IsZero() {
		return
	}
	elapsed := now.Sub(st.runStartedAt)
	if elapsed >= mockMergeTrainDuration {
		m.finishMockRunLocked(now)
		return
	}
	ratio := float64(elapsed) / float64(mockMergeTrainDuration)
	switch {
	case ratio < 1.0/3:
		st.running.Stage = "merging"
	case ratio < 2.0/3:
		st.running.Stage = "testing"
	default:
		st.running.Stage = "pushing"
	}
}

func (m *MockBridge) mockMergeTrainStatusLocked() MergeTrainStatusResult {
	st := m.ensureMockMergeTrainLocked()
	out := MergeTrainStatusResult{
		Ok:      true,
		Queue:   append([]MergeTrainQueueItem{}, st.queue...),
		History: append([]MergeTrainHistoryItem{}, st.history...),
		Paused:  st.paused,
	}
	if st.running != nil {
		r := *st.running
		r.BranchNames = append([]string{}, st.running.BranchNames...)
		out.Running = &r
	}
	out.Stats = MergeTrainStats{
		QueuedCount:  len(out.Queue),
		RunningCount: 0,
		MergedCount:  len(out.History),
	}
	if out.Running != nil {
		out.Stats.RunningCount = 1
	}
	return out
}

func (m *MockBridge) mockMergeTrainStatusPtrLocked() *MergeTrainStatusResult {
	s := m.mockMergeTrainStatusLocked()
	return &s
}

func (m *MockBridge) GetMergeTrainStatus(ctx context.Context, params MergeTrainStatusParams) (MergeTrainStatusResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advanceMockMergeTrainLocked(time.Now())
	return m.mockMergeTrainStatusLocked(), nil
}

func cleanMergeTrainBranchNames(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, name := range in {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (m *MockBridge) MergeTrainAction(ctx context.Context, params MergeTrainActionParams) (MergeTrainActionResponse, error) {
	action := strings.ToLower(strings.TrimSpace(params.Action))
	switch action {
	case "trigger", "pause", "resume":
	default:
		return MergeTrainActionResponse{}, fmt.Errorf("unsupported action: %q", params.Action)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.advanceMockMergeTrainLocked(now)
	st := m.ensureMockMergeTrainLocked()

	switch action {
	case "pause":
		if st.running == nil {
			return MergeTrainActionResponse{Ok: false, Action: action, Error: "当前没有正在运行的班次"}, nil
		}
		if !st.paused {
			st.paused = true
			st.pausedStage = st.running.Stage
			if !st.completesAt.IsZero() {
				st.remaining = st.completesAt.Sub(now)
				if st.remaining < 0 {
					st.remaining = 0
				}
			}
			st.running.Detail = "已暂停 · 等待恢复调度"
		}
		return MergeTrainActionResponse{
			Ok: true, Action: action, Detail: "已暂停合并班车",
			Status: m.mockMergeTrainStatusPtrLocked(),
		}, nil

	case "resume":
		if st.running == nil {
			return MergeTrainActionResponse{Ok: false, Action: action, Error: "当前没有正在运行的班次"}, nil
		}
		if st.paused {
			st.paused = false
			if !st.completesAt.IsZero() {
				st.runStartedAt = now.Add(st.remaining - mockMergeTrainDuration)
				st.completesAt = now.Add(st.remaining)
			}
			if st.pausedStage != "" {
				st.running.Stage = st.pausedStage
			}
			st.pausedStage = ""
			st.running.Detail = "已恢复：正在继续合并班车（模拟）"
		}
		return MergeTrainActionResponse{
			Ok: true, Action: action, Detail: "已恢复合并班车",
			Status: m.mockMergeTrainStatusPtrLocked(),
		}, nil
	}

	// trigger
	selectedNames := cleanMergeTrainBranchNames(params.BranchNames)
	var selected []MergeTrainQueueItem
	if len(selectedNames) > 0 {
		wanted := map[string]bool{}
		for _, name := range selectedNames {
			wanted[name] = true
		}
		for _, item := range st.queue {
			if wanted[item.Branch] {
				selected = append(selected, item)
				delete(wanted, item.Branch)
			}
		}
		if len(selected) == 0 {
			return MergeTrainActionResponse{
				Ok: false, Action: action, BranchNames: selectedNames,
				Error: "所选分支不在待合队列中",
			}, nil
		}
	} else {
		selected = append(selected, st.queue...)
	}
	if len(selected) == 0 {
		return MergeTrainActionResponse{Ok: false, Action: action, Error: "待合队列为空，没有可发车的分支"}, nil
	}

	// Simulate fast-forwarding the previous run into history so the trigger is
	// immediately visible in the demo UI.
	if st.running != nil {
		m.finishMockRunLocked(now)
	}

	selectedSet := map[string]bool{}
	for _, item := range selected {
		selectedSet[item.Branch] = true
	}
	remainingQueue := make([]MergeTrainQueueItem, 0, len(st.queue))
	for _, item := range st.queue {
		if !selectedSet[item.Branch] {
			remainingQueue = append(remainingQueue, item)
		}
	}
	st.queue = remainingQueue

	names := make([]string, 0, len(selected))
	for _, item := range selected {
		names = append(names, item.Branch)
	}
	st.seq++
	st.running = &MergeTrainRunning{
		ID:          fmt.Sprintf("train-%s-%02d", now.UTC().Format("20060102-150405"), st.seq),
		BranchNames: names,
		Stage:       "merging",
		StartedAt:   now.UTC().Format(time.RFC3339),
		Detail:      "正在解冲突并准备全量测试（模拟）",
	}
	st.runningItems = append([]MergeTrainQueueItem{}, selected...)
	st.paused = false
	st.pausedStage = ""
	st.remaining = 0
	st.runStartedAt = now
	st.completesAt = now.Add(mockMergeTrainDuration)

	return MergeTrainActionResponse{
		Ok:          true,
		Action:      action,
		BranchNames: names,
		Started:     true,
		Detail:      fmt.Sprintf("已启动合并班车（模拟）：%d 个分支", len(names)),
		Status:      m.mockMergeTrainStatusPtrLocked(),
	}, nil
}

// --- RPCBridge merge train aggregation (read-only git + snapshot) ---

type mergeTrainBranch struct {
	Name     string
	ShortSHA string
	FullSHA  string
	Subject  string
	Author   string
}

func isMergeTrainBranchName(name string) bool {
	for _, prefix := range []string{"feat/", "fix/", "train/"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// mergeTrainGit runs one git command with a per-command timeout so a slow or
// stuck repository can never hang the HTTP handler.
func mergeTrainGit(ctx context.Context, root string, args ...string) (string, int, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, mergeTrainGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return string(out), ee.ExitCode(), err
		}
		return string(out), -1, err
	}
	return string(out), 0, nil
}

func mergeTrainProject(resp rpc.Response, projectID string) *projects.Project {
	id := strings.TrimSpace(projectID)
	if id == "" && resp.State != nil {
		id = strings.TrimSpace(resp.State.Active)
	}
	if id == "" {
		if resp.State != nil && len(resp.State.Projects) > 0 {
			return &resp.State.Projects[0]
		}
		return nil
	}
	return findProject(resp, id)
}

func mergeTrainWorkerBranches(resp rpc.Response, p *projects.Project) map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	visit := func(t *projects.Thread) {
		if t == nil {
			return
		}
		branch := strings.TrimSpace(t.Branch)
		if branch == "" {
			return
		}
		live, ok := resp.Live[t.ID]
		if !ok {
			return
		}
		switch strings.ToLower(strings.TrimSpace(live.State)) {
		case "done", "ended":
			out[branch] = t.ID
		}
	}
	for i := range p.ProjectThreads {
		visit(&p.ProjectThreads[i])
	}
	for fi := range p.Features {
		for ti := range p.Features[fi].Threads {
			visit(&p.Features[fi].Threads[ti])
		}
	}
	return out
}

func listMergeTrainBranches(ctx context.Context, root string) []mergeTrainBranch {
	out, _, err := mergeTrainGit(ctx, root,
		"for-each-ref",
		"--format=%(refname:short)%00%(objectname:short)%00%(objectname)%00%(subject)%00%(authorname)",
		"refs/heads",
	)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil
	}
	branches := make([]mergeTrainBranch, 0, 8)
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\x00")
		if len(fields) < 5 {
			continue
		}
		br := mergeTrainBranch{
			Name:     strings.TrimSpace(fields[0]),
			ShortSHA: strings.TrimSpace(fields[1]),
			FullSHA:  strings.TrimSpace(fields[2]),
			Subject:  strings.TrimSpace(fields[3]),
			Author:   strings.TrimSpace(fields[4]),
		}
		if br.Name == "" || br.FullSHA == "" || !isMergeTrainBranchName(br.Name) {
			continue
		}
		branches = append(branches, br)
	}
	return branches
}

func mergeTrainBranchUnmerged(ctx context.Context, root string, br mergeTrainBranch) bool {
	_, code, err := mergeTrainGit(ctx, root, "merge-base", "--is-ancestor", br.FullSHA, "master")
	if err == nil || code == 0 {
		return false // already an ancestor of master (merged)
	}
	return code == 1 // 1 means "not an ancestor", other errors are unverified
}

func mergeTrainAheadCount(ctx context.Context, root, fullSHA string) int {
	out, code, err := mergeTrainGit(ctx, root, "rev-list", "--count", "master.."+fullSHA)
	if err != nil || code != 0 {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n
}

func extractMergedBranch(subject string) string {
	for _, marker := range []string{"Merge branch '", "merge branch '"} {
		if i := strings.Index(subject, marker); i >= 0 {
			rest := subject[i+len(marker):]
			if j := strings.Index(rest, "'"); j > 0 {
				return rest[:j]
			}
		}
	}
	if i := strings.Index(subject, " from "); i >= 0 {
		rest := strings.TrimSpace(subject[i+len(" from "):])
		if fields := strings.Fields(rest); len(fields) > 0 {
			return strings.TrimSuffix(fields[0], ",")
		}
	}
	return ""
}

func readMergeTrainLog(root string) ([]MergeTrainHistoryItem, bool) {
	if strings.TrimSpace(root) == "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(root, ".superiu", "merge-train-log.json"))
	if err != nil {
		return nil, false
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, false
	}
	var items []MergeTrainHistoryItem
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, false
		}
	} else {
		var wrapper struct {
			History []MergeTrainHistoryItem `json:"history"`
			Entries []MergeTrainHistoryItem `json:"entries"`
			Items   []MergeTrainHistoryItem `json:"items"`
		}
		if err := json.Unmarshal(trimmed, &wrapper); err != nil {
			return nil, false
		}
		items = wrapper.History
		if len(items) == 0 {
			items = wrapper.Entries
		}
		if len(items) == 0 {
			items = wrapper.Items
		}
	}
	out := make([]MergeTrainHistoryItem, 0, 8)
	for _, item := range items {
		if strings.TrimSpace(item.SHA) == "" && strings.TrimSpace(item.Subject) == "" {
			continue
		}
		if item.Status == "" {
			item.Status = "merged"
		}
		out = append(out, item)
		if len(out) >= 8 {
			break
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func gitMergeTrainHistory(ctx context.Context, root string) []MergeTrainHistoryItem {
	out, _, err := mergeTrainGit(ctx, root,
		"log", "--merges", "--format=%h%x00%s%x00%cI", "-n", "8", "master",
	)
	if err != nil && strings.TrimSpace(out) == "" {
		return []MergeTrainHistoryItem{}
	}
	items := make([]MergeTrainHistoryItem, 0, 8)
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\x00")
		if len(fields) < 3 {
			continue
		}
		sha := strings.TrimSpace(fields[0])
		subject := strings.TrimSpace(fields[1])
		mergedAt := strings.TrimSpace(fields[2])
		if sha == "" {
			continue
		}
		items = append(items, MergeTrainHistoryItem{
			SHA:      sha,
			Subject:  subject,
			Branch:   extractMergedBranch(subject),
			MergedAt: mergedAt,
			Status:   "merged",
		})
	}
	return items
}

func (b *RPCBridge) mergeTrainProjectRoot(ctx context.Context, projectID string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, mergeTrainTotalTimeout)
	defer cancel()
	resp, err := b.snapshot(callCtx)
	if err != nil {
		return "", fmt.Errorf("mergeTrain snapshot failed: %w", err)
	}
	p := mergeTrainProject(resp, projectID)
	if p == nil {
		if strings.TrimSpace(projectID) != "" {
			return "", fmt.Errorf("unknown project: %s", projectID)
		}
		return "", errors.New("no project available")
	}
	return p.Root, nil
}

func (b *RPCBridge) GetMergeTrainStatus(ctx context.Context, params MergeTrainStatusParams) (MergeTrainStatusResult, error) {
	totalCtx, cancel := context.WithTimeout(ctx, mergeTrainTotalTimeout)
	defer cancel()

	resp, err := b.snapshot(totalCtx)
	if err != nil {
		return MergeTrainStatusResult{}, fmt.Errorf("mergeTrainStatus snapshot failed: %w", err)
	}
	p := mergeTrainProject(resp, params.ProjectID)
	if p == nil {
		if strings.TrimSpace(params.ProjectID) != "" {
			return MergeTrainStatusResult{}, fmt.Errorf("unknown project: %s", params.ProjectID)
		}
		return MergeTrainStatusResult{
			Ok:      true,
			Queue:   []MergeTrainQueueItem{},
			History: []MergeTrainHistoryItem{},
		}, nil
	}

	b.mergeTrainMu.Lock()
	queued := make(map[string]bool, len(b.mergeTrainQueue))
	for name := range b.mergeTrainQueue {
		queued[name] = true
	}
	paused := b.mergeTrainPaused
	b.mergeTrainMu.Unlock()

	result := MergeTrainStatusResult{
		Ok:      true,
		Running: nil,
		Queue:   []MergeTrainQueueItem{},
		History: []MergeTrainHistoryItem{},
		Paused:  paused,
	}

	root := strings.TrimSpace(p.Root)
	if root != "" {
		if st, serr := os.Stat(root); serr == nil && st.IsDir() {
			workers := mergeTrainWorkerBranches(resp, p)
			branches := listMergeTrainBranches(totalCtx, root)
			for _, br := range branches {
				if totalCtx.Err() != nil {
					break
				}
				if !mergeTrainBranchUnmerged(totalCtx, root, br) {
					continue
				}
				item := MergeTrainQueueItem{
					Branch:  br.Name,
					HeadSha: br.ShortSHA,
					Subject: br.Subject,
					Author:  br.Author,
					Status:  "ready",
					Source:  "branch",
				}
				if tid, ok := workers[br.Name]; ok && tid != "" {
					item.Source = "worker"
				}
				if queued[br.Name] {
					item.Status = "queued"
				}
				if totalCtx.Err() == nil {
					item.AheadCount = mergeTrainAheadCount(totalCtx, root, br.FullSHA)
				}
				result.Queue = append(result.Queue, item)
			}

			if items, ok := readMergeTrainLog(root); ok {
				result.History = items
			} else {
				result.History = gitMergeTrainHistory(totalCtx, root)
			}
		}
	}

	result.Stats = MergeTrainStats{
		QueuedCount:  len(result.Queue),
		RunningCount: 0,
		MergedCount:  len(result.History),
	}
	if result.Running != nil {
		result.Stats.RunningCount = 1
	}
	return result, nil
}

func (b *RPCBridge) MergeTrainAction(ctx context.Context, params MergeTrainActionParams) (MergeTrainActionResponse, error) {
	action := strings.ToLower(strings.TrimSpace(params.Action))
	switch action {
	case "trigger", "pause", "resume":
	default:
		return MergeTrainActionResponse{}, fmt.Errorf("unsupported action: %q", params.Action)
	}

	if action == "pause" || action == "resume" {
		b.mergeTrainMu.Lock()
		b.mergeTrainPaused = action == "pause"
		b.mergeTrainMu.Unlock()
		detail := "已暂停合并班车调度"
		if action == "resume" {
			detail = "已恢复合并班车调度"
		}
		return MergeTrainActionResponse{Ok: true, Action: action, Detail: detail}, nil
	}

	names := cleanMergeTrainBranchNames(params.BranchNames)
	b.mergeTrainMu.Lock()
	if b.mergeTrainQueue == nil {
		b.mergeTrainQueue = map[string]bool{}
	}
	for _, name := range names {
		b.mergeTrainQueue[name] = true
	}
	b.mergeTrainMu.Unlock()

	root, err := b.mergeTrainProjectRoot(ctx, params.ProjectID)
	if err != nil {
		return MergeTrainActionResponse{}, err
	}

	// Safety default: this first version only starts an explicitly configured
	// dispatch script; it never merges master on its own.
	command := strings.TrimSpace(os.Getenv("SUPERIU_MERGE_TRAIN_CMD"))
	scriptPath := ""
	if command == "" && root != "" {
		candidate := filepath.Join(root, "scripts", "merge-train.sh")
		if st, serr := os.Stat(candidate); serr == nil && !st.IsDir() {
			scriptPath = candidate
		}
	}
	if command == "" && scriptPath == "" {
		return MergeTrainActionResponse{
			Ok:          false,
			Action:      action,
			BranchNames: names,
			Started:     false,
			Error:       "未配置合并班车执行脚本，已仅更新队列",
			Detail:      "已标记分支到队列：" + strings.Join(names, ", "),
		}, nil
	}

	var cmd *exec.Cmd
	if command != "" {
		cmd = exec.Command("sh", "-c", command)
	} else {
		cmd = exec.Command("sh", scriptPath)
	}
	if root != "" {
		cmd.Dir = root
	}
	cmd.Env = append(os.Environ(),
		"MERGE_TRAIN_ACTION=trigger",
		"MERGE_TRAIN_BRANCHES="+strings.Join(names, ","),
		"MERGE_TRAIN_PROJECT="+root,
	)
	if err := cmd.Start(); err != nil {
		return MergeTrainActionResponse{
			Ok:          false,
			Action:      action,
			BranchNames: names,
			Started:     false,
			Error:       fmt.Sprintf("启动合并班车脚本失败: %v", err),
		}, nil
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()
	scriptLabel := scriptPath
	if scriptLabel == "" {
		scriptLabel = command
	}
	return MergeTrainActionResponse{
		Ok:          true,
		Action:      action,
		BranchNames: names,
		Started:     true,
		Pid:         pid,
		Detail:      "已启动合并班车脚本：" + scriptLabel,
	}, nil
}

var (
	_ MergeTrainBridge = (*MockBridge)(nil)
	_ MergeTrainBridge = (*RPCBridge)(nil)
)

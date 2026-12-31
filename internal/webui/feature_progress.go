package webui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// FeatureProgressBridge is the optional extension that reports how many
// features are done, merged into master or still being developed. It stays
// separate from Bridge so the original ApiBridge method signatures keep
// working.
type FeatureProgressBridge interface {
	GetFeatureProgress(ctx context.Context, params FeatureProgressParams) (FeatureProgress, error)
}

type FeatureProgressParams struct {
	ProjectID string `json:"projectId,omitempty"`
}

type FeatureProgressCounts struct {
	Total        int `json:"total"`
	Working      int `json:"working"`
	DoneUnmerged int `json:"doneUnmerged"`
	Merged       int `json:"merged"`
}

type FeatureProgressItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Branch    string `json:"branch"`
	SHA       string `json:"sha"`
	MergedSha string `json:"mergedSha"`
}

type FeatureProgress struct {
	Ok        bool                  `json:"ok"`
	UpdatedAt string                `json:"updatedAt"`
	MasterSha string                `json:"masterSha"`
	Counts    FeatureProgressCounts `json:"counts"`
	Features  []FeatureProgressItem `json:"features"`
}

const (
	featureProgressRequestTimeout = 10 * time.Second
	// featureGitCommandTimeout bounds one git invocation so a stuck git never
	// blocks the HTTP response.
	featureGitCommandTimeout = 1500 * time.Millisecond
	// featureGitTotalBudget bounds all git work for one progress response.
	featureGitTotalBudget = 3 * time.Second
)

// featureProgressCacheTTL is a package variable so tests can disable it.
var featureProgressCacheTTL = 8 * time.Second

// handleFeatureProgressAPI serves POST /api/getFeatureProgress through the
// optional FeatureProgressBridge interface. Origin validation already ran in
// ServeHTTP.
func (s *HTTPServer) handleFeatureProgressAPI(w http.ResponseWriter, r *http.Request) {
	fb, ok := s.Bridge.(FeatureProgressBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持功能进度接口")
		return
	}
	var p FeatureProgressParams
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), featureProgressRequestTimeout)
	defer cancel()
	result, err := fb.GetFeatureProgress(ctx, p)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

/* ------------------------------ RPC side ------------------------------- */

type featureProgressCandidate struct {
	id     string
	title  string
	branch string
	done   bool
}

type featureProgressCacheEntry struct {
	at     time.Time
	result FeatureProgress
}

func cloneFeatureProgress(in FeatureProgress) FeatureProgress {
	out := in
	out.Features = append([]FeatureProgressItem(nil), in.Features...)
	if out.Features == nil {
		out.Features = []FeatureProgressItem{}
	}
	return out
}

// GetFeatureProgress derives feature progress from the superiud snapshot and
// checks each feature branch against origin/master (or local master) with git.
// The result is cached for 8 seconds so the WebUI's 5-second poll does not
// spawn git processes on every request.
func (b *RPCBridge) GetFeatureProgress(ctx context.Context, params FeatureProgressParams) (FeatureProgress, error) {
	key := strings.TrimSpace(params.ProjectID)
	if featureProgressCacheTTL > 0 {
		b.fpMu.Lock()
		if entry, ok := b.fpCache[key]; ok && time.Since(entry.at) < featureProgressCacheTTL {
			res := cloneFeatureProgress(entry.result)
			b.fpMu.Unlock()
			return res, nil
		}
		b.fpMu.Unlock()
	}

	ctx, cancel := context.WithTimeout(ctx, featureProgressRequestTimeout)
	defer cancel()
	resp, err := b.snapshot(ctx)
	if err != nil {
		return FeatureProgress{}, err
	}
	if resp.State == nil {
		return FeatureProgress{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	var proj *projects.Project
	for i := range resp.State.Projects {
		if resp.State.Projects[i].ID == params.ProjectID {
			proj = &resp.State.Projects[i]
			break
		}
	}
	if proj == nil {
		return FeatureProgress{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}

	result := computeFeatureProgress(ctx, proj.Root, proj, resp.Live)
	b.fpMu.Lock()
	if b.fpCache == nil {
		b.fpCache = map[string]featureProgressCacheEntry{}
	}
	b.fpCache[key] = featureProgressCacheEntry{at: time.Now(), result: result}
	b.fpMu.Unlock()
	return cloneFeatureProgress(result), nil
}

func computeFeatureProgress(ctx context.Context, root string, p *projects.Project, live map[string]rpc.Live) FeatureProgress {
	out := FeatureProgress{
		Ok:        true,
		UpdatedAt: nowISO(),
		Features:  []FeatureProgressItem{},
	}
	if p == nil {
		return out
	}
	candidates := featureProgressCandidates(p, live)

	budget, cancel := context.WithTimeout(ctx, featureGitTotalBudget)
	defer cancel()
	masterRef, masterSha := resolveFeatureMaster(budget, root)
	out.MasterSha = masterSha

	branchSHAs := map[string]string{}
	mergedByRef := map[string]bool{}
	for _, c := range candidates {
		item := FeatureProgressItem{
			ID:     c.id,
			Title:  c.title,
			Branch: c.branch,
		}
		sha := ""
		if c.branch != "" {
			if cached, ok := branchSHAs[c.branch]; ok {
				sha = cached
			} else {
				if resolved, err := runFeatureGit(budget, root, "rev-parse", "--verify", "--quiet", c.branch+"^{commit}"); err == nil {
					sha = resolved
				}
				branchSHAs[c.branch] = sha
			}
		}
		item.SHA = sha

		merged := false
		if masterRef != "" && masterSha != "" {
			target := sha
			if target == "" {
				target = c.branch
			}
			if target != "" {
				if cached, ok := mergedByRef[target]; ok {
					merged = cached
				} else {
					if sha != "" && sha == masterSha {
						merged = true
					} else if _, err := runFeatureGit(budget, root, "merge-base", "--is-ancestor", target, masterRef); err == nil {
						merged = true
					}
					mergedByRef[target] = merged
				}
			}
		}

		switch {
		case merged:
			item.Status = "merged"
			item.MergedSha = masterSha
		case c.done:
			item.Status = "doneUnmerged"
		default:
			item.Status = "working"
		}
		out.Features = append(out.Features, item)
		out.Counts.Total++
		switch item.Status {
		case "merged":
			out.Counts.Merged++
		case "doneUnmerged":
			out.Counts.DoneUnmerged++
		default:
			out.Counts.Working++
		}
	}
	return out
}

func featureProgressCandidates(p *projects.Project, live map[string]rpc.Live) []featureProgressCandidate {
	mainID := resolveMainThread(p)
	if len(p.Features) > 0 {
		out := make([]featureProgressCandidate, 0, len(p.Features))
		for i := range p.Features {
			f := &p.Features[i]
			branch := ""
			workerCount := 0
			allDone := true
			workingNow := false
			for j := range f.Threads {
				t := &f.Threads[j]
				if t.ID == mainID {
					continue
				}
				if branch == "" && strings.TrimSpace(t.Branch) != "" {
					branch = strings.TrimSpace(t.Branch)
				}
				workerCount++
				lv := live[t.ID]
				st := mapLiveStatus(lv.State)
				if t.Busy || st == "working" {
					workingNow = true
				}
				if st != "done" {
					allDone = false
				}
			}
			done := false
			if !workingNow {
				switch f.Status {
				case "done", "review":
					done = true
				default:
					done = workerCount > 0 && allDone
				}
			}
			out = append(out, featureProgressCandidate{
				id:     f.ID,
				title:  f.Title,
				branch: branch,
				done:   done,
			})
		}
		return out
	}

	// No features in the snapshot: fall back to non-main worker threads.
	out := make([]featureProgressCandidate, 0, len(p.ProjectThreads))
	for i := range p.ProjectThreads {
		t := &p.ProjectThreads[i]
		if t.ID == "" || t.ID == mainID || t.ReadOnly {
			continue
		}
		title := ""
		if strings.TrimSpace(t.Task) != "" {
			title = shortenText(strings.SplitN(t.Task, "\n", 2)[0], 60)
		} else if t.N > 0 {
			title = fmt.Sprintf("#%d", t.N)
		} else {
			title = t.ID
		}
		lv := live[t.ID]
		done := !t.Busy && mapLiveStatus(lv.State) == "done"
		out = append(out, featureProgressCandidate{
			id:     t.ID,
			title:  title,
			branch: strings.TrimSpace(t.Branch),
			done:   done,
		})
	}
	return out
}

func resolveFeatureMaster(budget context.Context, root string) (ref, sha string) {
	if root == "" {
		return "", ""
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", ""
	}
	for _, candidate := range []string{"origin/master", "master"} {
		if out, err := runFeatureGit(budget, root, "rev-parse", "--verify", "--quiet", candidate+"^{commit}"); err == nil && out != "" {
			return candidate, out
		}
	}
	return "", ""
}

func runFeatureGit(budget context.Context, root string, args ...string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("no project root")
	}
	if budget.Err() != nil {
		return "", budget.Err()
	}
	cmdCtx, cancel := context.WithTimeout(budget, featureGitCommandTimeout)
	defer cancel()
	out, err := gitOutput(cmdCtx, root, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

/* ------------------------------- mock side ------------------------------- */

func mockFeatureProgressItems() ([]FeatureProgressItem, string) {
	const masterSha = "9f3c2a7b1d4e5f60718293a4b5c6d7e8f9012345"
	titles := []string{
		"WebUI 骨架与数据桥",
		"Mygo 窗口集成",
		"RPC 桥接",
		"Mock 数据与交互",
		"SSE 事件中心",
		"全局搜索",
		"文件树浏览",
		"任务产出审查",
		"终端画面",
		"设置面板",
		"命令面板",
		"快捷键系统",
		"桌面通知",
		"Token 用量徽标",
		"进度卡片跳转",
		"收件箱快捷回复",
		"主对话流式渲染",
		"消息合并与去重",
		"上下文文件 Pin",
		"记忆编辑撤销",
		"多项目切换",
		"需求看板",
	}
	items := make([]FeatureProgressItem, 0, len(titles))
	for i, title := range titles {
		status := "working"
		switch {
		case i < 13:
			status = "merged"
		case i < 18:
			status = "doneUnmerged"
		}
		sha := fmt.Sprintf("%040x", 0x1000+i)
		mergedSha := ""
		if status == "merged" {
			mergedSha = masterSha
		}
		items = append(items, FeatureProgressItem{
			ID:        fmt.Sprintf("fp-%02d", i+1),
			Title:     title,
			Status:    status,
			Branch:    fmt.Sprintf("feat/feature-%02d", i+1),
			SHA:       sha,
			MergedSha: mergedSha,
		})
	}
	return items, masterSha
}

func (m *MockBridge) ensureFeatureProgressLocked() {
	if len(m.featureProgress) > 0 {
		return
	}
	m.featureProgress, m.featureProgressMasterSha = mockFeatureProgressItems()
}

func featureProgressFromItems(items []FeatureProgressItem, masterSha string) FeatureProgress {
	out := FeatureProgress{
		Ok:        true,
		UpdatedAt: nowISO(),
		MasterSha: masterSha,
		Features:  append([]FeatureProgressItem(nil), items...),
	}
	if out.Features == nil {
		out.Features = []FeatureProgressItem{}
	}
	for _, it := range out.Features {
		out.Counts.Total++
		switch it.Status {
		case "merged":
			out.Counts.Merged++
		case "doneUnmerged":
			out.Counts.DoneUnmerged++
		default:
			out.Counts.Working++
		}
	}
	return out
}

func (m *MockBridge) GetFeatureProgress(ctx context.Context, params FeatureProgressParams) (FeatureProgress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureFeatureProgressLocked()
	return featureProgressFromItems(m.featureProgress, m.featureProgressMasterSha), nil
}

// AdvanceFeatureProgress simulates merging the next done-but-unmerged mock
// feature into master. It lets demos and tests exercise state transitions
// without a real git repository.
func (m *MockBridge) AdvanceFeatureProgress() FeatureProgress {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureFeatureProgressLocked()
	for i := range m.featureProgress {
		if m.featureProgress[i].Status == "doneUnmerged" {
			m.featureProgress[i].Status = "merged"
			m.featureProgress[i].MergedSha = m.featureProgressMasterSha
			break
		}
	}
	return featureProgressFromItems(m.featureProgress, m.featureProgressMasterSha)
}

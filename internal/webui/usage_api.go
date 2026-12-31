package webui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/transcriptbridge"
)

// UsageBridge is the optional extension that reports real session token
// usage and cost. It stays separate from Bridge so the original 20 ApiBridge
// methods keep their signatures.
type UsageBridge interface {
	GetUsageStats(ctx context.Context, params GetUsageStatsParams) (UsageStats, error)
}

type GetUsageStatsParams struct {
	ProjectID string `json:"projectId"`
	ThreadID  string `json:"threadId,omitempty"`
}

type UsageSessionStats struct {
	ThreadID          string  `json:"threadId"`
	Title             string  `json:"title"`
	Agent             string  `json:"agent"`
	Model             string  `json:"model"`
	TotalTokens       int64   `json:"totalTokens"`
	InputTokens       int64   `json:"inputTokens"`
	OutputTokens      int64   `json:"outputTokens"`
	CacheReadTokens   int64   `json:"cacheReadTokens"`
	CacheWriteTokens  int64   `json:"cacheWriteTokens"`
	CostUSD           float64 `json:"costUSD"`
	ContextWindow     int64   `json:"contextWindow"`
	LastContextTokens int64   `json:"lastContextTokens"`
}

type UsageStats struct {
	Ok                bool                `json:"ok"`
	TotalTokens       int64               `json:"totalTokens"`
	InputTokens       int64               `json:"inputTokens"`
	OutputTokens      int64               `json:"outputTokens"`
	CacheReadTokens   int64               `json:"cacheReadTokens"`
	CacheWriteTokens  int64               `json:"cacheWriteTokens"`
	CostUSD           float64             `json:"costUSD"`
	ContextWindow     int64               `json:"contextWindow"`
	LastContextTokens int64               `json:"lastContextTokens"`
	Sessions          []UsageSessionStats `json:"sessions"`
	UpdatedAt         string              `json:"updatedAt"`
}

const (
	usageRequestTimeout = 5 * time.Second
	// maxUsageScanBytes bounds per-file work for huge session logs: we only
	// read the tail of a file bigger than this. Reading is line-streamed.
	maxUsageScanBytes = 32 << 20
	maxUsageLineBytes = 8 << 20
)

// handleUsageAPI serves POST /api/getUsageStats through the optional
// UsageBridge interface. Origin validation already ran in ServeHTTP.
func (s *HTTPServer) handleUsageAPI(w http.ResponseWriter, r *http.Request) {
	ub, ok := s.Bridge.(UsageBridge)
	if !ok {
		writeError(w, http.StatusNotImplemented, "当前 bridge 不支持用量统计接口")
		return
	}
	var p GetUsageStatsParams
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), usageRequestTimeout)
	defer cancel()
	result, err := ub.GetUsageStats(ctx, p)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

/* ------------------------------ RPC side ------------------------------- */

type usageTotals struct {
	Input         int64
	Output        int64
	CacheRead     int64
	CacheWrite    int64
	Total         int64
	Cost          float64
	LastContext   int64
	ContextWindow int64
	Model         string
}

// GetUsageStats aggregates real token usage from each thread's local agent
// session jsonl file (read-only, streamed line by line).
func (b *RPCBridge) GetUsageStats(ctx context.Context, params GetUsageStatsParams) (UsageStats, error) {
	ctx, cancel := context.WithTimeout(ctx, usageRequestTimeout)
	defer cancel()

	resp, err := b.snapshot(ctx)
	if err != nil {
		return UsageStats{}, err
	}
	if resp.State == nil {
		return UsageStats{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}
	var proj *projects.Project
	for i := range resp.State.Projects {
		if resp.State.Projects[i].ID == params.ProjectID {
			proj = &resp.State.Projects[i]
			break
		}
	}
	if proj == nil {
		return UsageStats{}, fmt.Errorf("unknown project: %s", params.ProjectID)
	}

	type target struct {
		thread       *projects.Thread
		featureTitle string
	}
	var targets []target
	if params.ThreadID != "" {
		t, ok := proj.Thread(params.ThreadID)
		if !ok {
			return UsageStats{}, fmt.Errorf("unknown thread: %s", params.ThreadID)
		}
		featureTitle := ""
		for i := range proj.Features {
			for j := range proj.Features[i].Threads {
				if proj.Features[i].Threads[j].ID == params.ThreadID {
					featureTitle = proj.Features[i].Title
				}
			}
		}
		tt := t
		targets = append(targets, target{thread: &tt, featureTitle: featureTitle})
	} else {
		seen := map[string]bool{}
		add := func(t *projects.Thread, featureTitle string) {
			if t == nil || t.ID == "" || seen[t.ID] {
				return
			}
			seen[t.ID] = true
			targets = append(targets, target{thread: t, featureTitle: featureTitle})
		}
		for i := range proj.ProjectThreads {
			add(&proj.ProjectThreads[i], "")
		}
		for i := range proj.Features {
			for j := range proj.Features[i].Threads {
				add(&proj.Features[i].Threads[j], proj.Features[i].Title)
			}
		}
	}

	out := UsageStats{
		Ok:        true,
		Sessions:  []UsageSessionStats{},
		UpdatedAt: nowISO(),
	}
	now := time.Now()
	for _, tg := range targets {
		if ctx.Err() != nil {
			break
		}
		t := tg.thread
		cwd := t.Dir
		if cwd == "" {
			cwd = proj.Root
		}
		file, err := transcriptbridge.LocateFile(t.Agent, cwd, t.Record, now)
		if err != nil || file == "" {
			continue
		}
		tot, err := scanUsageFile(ctx, t.Agent, file)
		if err != nil {
			continue
		}
		if tot.Total == 0 && tot.Input == 0 && tot.Output == 0 && tot.CacheRead == 0 && tot.CacheWrite == 0 {
			continue
		}
		model := tot.Model
		if model == "" {
			model = t.Model
		}
		cw := tot.ContextWindow
		if cw <= 0 {
			cw = modelContextWindow(model, t.Agent)
		}
		out.Sessions = append(out.Sessions, UsageSessionStats{
			ThreadID:          t.ID,
			Title:             usageThreadTitle(proj, t, tg.featureTitle),
			Agent:             mapAgent(t.Agent),
			Model:             model,
			TotalTokens:       tot.Total,
			InputTokens:       tot.Input,
			OutputTokens:      tot.Output,
			CacheReadTokens:   tot.CacheRead,
			CacheWriteTokens:  tot.CacheWrite,
			CostUSD:           roundCost(tot.Cost),
			ContextWindow:     cw,
			LastContextTokens: tot.LastContext,
		})
	}

	var aggCW, aggLast int64
	for _, s := range out.Sessions {
		out.TotalTokens += s.TotalTokens
		out.InputTokens += s.InputTokens
		out.OutputTokens += s.OutputTokens
		out.CacheReadTokens += s.CacheReadTokens
		out.CacheWriteTokens += s.CacheWriteTokens
		out.CostUSD += s.CostUSD
		if s.LastContextTokens > aggLast {
			aggLast = s.LastContextTokens
			aggCW = s.ContextWindow
		}
	}
	out.CostUSD = roundCost(out.CostUSD)
	out.LastContextTokens = aggLast
	if aggCW <= 0 {
		aggCW = 200000
	}
	out.ContextWindow = aggCW
	return out, nil
}

func usageThreadTitle(p *projects.Project, t *projects.Thread, featureTitle string) string {
	title := featureTitle
	if title == "" {
		switch {
		case t.ID == p.PrimaryID || t.Led:
			title = "主对话"
		case strings.TrimSpace(t.Task) != "":
			title = shortenText(strings.SplitN(t.Task, "\n", 2)[0], 60)
		case t.N > 0:
			title = fmt.Sprintf("#%d", t.N)
		default:
			title = t.ID
		}
	}
	return title
}

func roundCost(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

func modelContextWindow(model, kind string) int64 {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(m, "gemini"):
		return 1000000
	case strings.Contains(m, "1m"):
		return 1000000
	case strings.Contains(m, "gpt-5"), strings.Contains(m, "codex"):
		return 400000
	case strings.Contains(m, "claude"):
		return 200000
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "codex":
		return 400000
	case "agy", "antigravity", "gemini":
		return 1000000
	}
	return 200000
}

// scanUsageFile streams a session jsonl file and sums assistant usage. It
// understands Pi, Claude Code, Codex and generic nested/case-variant usage
// objects.
func scanUsageFile(ctx context.Context, kind, path string) (usageTotals, error) {
	var tot usageTotals
	f, err := os.Open(path)
	if err != nil {
		return tot, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return tot, err
	}
	start := int64(0)
	if st.Size() > maxUsageScanBytes {
		start = st.Size() - maxUsageScanBytes
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return tot, err
		}
	}
	reader := bufio.NewReaderSize(f, 64<<10)
	if start > 0 {
		// Discard the partial first line after seeking into the middle.
		if _, err := reader.ReadBytes('\n'); err != nil {
			return tot, nil
		}
	}
	seenKeys := map[string]bool{}
	currentModel := ""
	lines := 0
	for {
		line, rerr := reader.ReadBytes('\n')
		if len(line) > 0 {
			lines++
			if lines%512 == 0 && ctx != nil && ctx.Err() != nil {
				return tot, ctx.Err()
			}
			if len(line) <= maxUsageLineBytes {
				lower := bytes.ToLower(line)
				if bytes.Contains(lower, []byte("usage")) ||
					bytes.Contains(lower, []byte("token_count")) ||
					bytes.Contains(lower, []byte("model")) {
					var root map[string]any
					if json.Unmarshal(bytes.TrimSpace(line), &root) == nil {
						scanUsageLine(root, kind, &tot, &currentModel, seenKeys)
					}
				}
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return tot, rerr
		}
	}
	return tot, nil
}

func scanUsageLine(root map[string]any, kind string, tot *usageTotals, currentModel *string, seen map[string]bool) {
	if root == nil {
		return
	}
	typ := strAtFold(root, "type")
	payload, _ := mapAtFold(root, "payload")
	msg, _ := mapAtFold(root, "message")

	model := *currentModel
	if m := strAtFold(root, "model"); m != "" {
		model = m
	}
	if payload != nil {
		if m := strAtFold(payload, "model"); m != "" {
			model = m
		}
	}
	if msg != nil {
		if m := strAtFold(msg, "model"); m != "" {
			model = m
		}
	}
	if typ == "model_change" {
		if m := firstStrAtFold(root, "modelId", "model"); m != "" {
			*currentModel = m
		}
		return
	}
	if typ == "session_meta" || typ == "turn_context" {
		if model != "" {
			*currentModel = model
		}
	}
	if model != "" {
		*currentModel = model
	}

	var u map[string]any
	isCodex := false
	var explicitTotal int64
	if payload != nil && strAtFold(payload, "type") == "token_count" {
		info, _ := mapAtFold(payload, "info")
		if lu, ok := mapAtFold(info, "last_token_usage"); ok && lu != nil {
			u = lu
			isCodex = true
			if win := int64AtFold(info, "model_context_window"); win > 0 {
				tot.ContextWindow = win
			}
			explicitTotal = int64AtFold(lu, "total_tokens")
		}
	}
	if u == nil {
		u = findUsageObject(root, msg)
	}
	if u == nil {
		return
	}

	input := int64AtFold(u, "input", "input_tokens", "inputTokens", "prompt_tokens", "promptTokens")
	output := int64AtFold(u, "output", "output_tokens", "outputTokens", "completion_tokens", "completionTokens")
	cacheRead := int64AtFold(u, "cacheRead", "cache_read", "cache_read_input_tokens", "cacheReadInputTokens", "cached_input_tokens", "cachedInputTokens", "cache_read_tokens", "cacheReadTokens")
	cacheWrite := int64AtFold(u, "cacheWrite", "cache_write", "cache_creation_input_tokens", "cacheCreationInputTokens", "cache_write_tokens", "cacheWriteTokens")
	if explicitTotal == 0 {
		explicitTotal = int64AtFold(u, "totalTokens", "total_tokens", "total")
	}
	if input == 0 && output == 0 && cacheRead == 0 && cacheWrite == 0 && explicitTotal == 0 {
		return
	}

	// Deduplicate repeated lines that describe the same API message (Claude
	// Code can emit multiple blocks with the same message.id/requestId).
	if key := usageDedupeKey(root, msg, isCodex); key != "" {
		if seen[key] {
			return
		}
		seen[key] = true
	}

	entryTotal := explicitTotal
	if entryTotal == 0 {
		if isCodex {
			entryTotal = input + output
		} else {
			entryTotal = input + output + cacheRead + cacheWrite
		}
	}
	cost, hasCost := usageCostUSD(u)

	tot.Input += input
	tot.Output += output
	tot.CacheRead += cacheRead
	tot.CacheWrite += cacheWrite
	tot.Total += entryTotal
	if hasCost {
		tot.Cost += cost
	} else {
		tot.Cost += estimateCostUSD(model, input, output, cacheRead, cacheWrite)
	}

	contextUsed := int64(0)
	if isCodex {
		contextUsed = explicitTotal
		if contextUsed == 0 {
			contextUsed = input + output
		}
	} else {
		contextUsed = input + cacheRead + cacheWrite
	}
	if contextUsed > 0 {
		tot.LastContext = contextUsed
	}
	if model != "" {
		tot.Model = model
	}
	_ = kind
}

func findUsageObject(root, msg map[string]any) map[string]any {
	candidates := []map[string]any{}
	if msg != nil {
		if u, ok := mapAtFold(msg, "usage"); ok {
			candidates = append(candidates, u)
		}
	}
	if u, ok := mapAtFold(root, "usage"); ok {
		candidates = append(candidates, u)
	}
	if payload, ok := mapAtFold(root, "payload"); ok && payload != nil {
		if u, ok := mapAtFold(payload, "usage"); ok {
			candidates = append(candidates, u)
		}
	}
	if resp, ok := mapAtFold(root, "response"); ok && resp != nil {
		if u, ok := mapAtFold(resp, "usage"); ok {
			candidates = append(candidates, u)
		}
	}
	for _, c := range candidates {
		if hasUsageFields(c) {
			return c
		}
	}
	return nil
}

func hasUsageFields(m map[string]any) bool {
	if m == nil {
		return false
	}
	for k := range m {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "input") || strings.Contains(lk, "output") ||
			strings.Contains(lk, "cache") || strings.Contains(lk, "token") ||
			lk == "total" {
			return true
		}
	}
	return false
}

func usageDedupeKey(root, msg map[string]any, isCodex bool) string {
	if isCodex {
		return ""
	}
	if msg != nil {
		if id := strAtFold(msg, "id"); id != "" {
			return "m:" + id
		}
	}
	if id := firstStrAtFold(root, "requestId", "request_id"); id != "" {
		return "r:" + id
	}
	if msg != nil {
		if id := firstStrAtFold(msg, "responseId", "response_id"); id != "" {
			return "p:" + id
		}
	}
	return ""
}

func usageCostUSD(u map[string]any) (float64, bool) {
	v := firstValueAtFold(u, "cost_usd", "costUSD", "costUsd", "cost")
	if v == nil {
		return 0, false
	}
	if f, ok := numValue(v); ok {
		return f, true
	}
	if m, ok := v.(map[string]any); ok {
		if f, ok := numValue(firstValueAtFold(m, "total", "totalUSD", "totalUsd")); ok {
			return f, true
		}
		var sum float64
		for _, k := range []string{"input", "output", "cacheRead", "cacheWrite", "cache_read", "cache_write"} {
			if f, ok := numValue(firstValueAtFold(m, k)); ok {
				sum += f
			}
		}
		return sum, true
	}
	return 0, false
}

func estimateCostUSD(model string, input, output, cacheRead, cacheWrite int64) float64 {
	m := strings.ToLower(model)
	var inRate, outRate, crRate, cwRate float64
	switch {
	case strings.Contains(m, "opus"):
		inRate, outRate, crRate, cwRate = 15, 75, 1.5, 18.75
	case strings.Contains(m, "sonnet"):
		inRate, outRate, crRate, cwRate = 3, 15, 0.3, 3.75
	case strings.Contains(m, "haiku"):
		inRate, outRate, crRate, cwRate = 1, 5, 0.1, 1.25
	case strings.Contains(m, "gpt-5"), strings.Contains(m, "codex"):
		inRate, outRate, crRate, cwRate = 1.25, 10, 0.125, 0
	case strings.Contains(m, "gemini"):
		inRate, outRate, crRate, cwRate = 1.25, 10, 0.31, 0
	case strings.Contains(m, "deepseek"), strings.HasPrefix(m, "pi"):
		inRate, outRate, crRate, cwRate = 0.28, 0.42, 0.028, 0
	default:
		inRate, outRate, crRate, cwRate = 1, 5, 0.1, 0
	}
	return (float64(input)*inRate + float64(output)*outRate +
		float64(cacheRead)*crRate + float64(cacheWrite)*cwRate) / 1e6
}

func mapAtFold(m map[string]any, key string) (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	if v, ok := m[key]; ok {
		mm, ok := v.(map[string]any)
		return mm, ok
	}
	lk := strings.ToLower(key)
	for k, v := range m {
		if strings.ToLower(k) == lk {
			mm, ok := v.(map[string]any)
			return mm, ok
		}
	}
	return nil, false
}

func firstValueAtFold(m map[string]any, keys ...string) any {
	if m == nil {
		return nil
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	for k, v := range m {
		lk := strings.ToLower(k)
		for _, want := range keys {
			if lk == strings.ToLower(want) {
				return v
			}
		}
	}
	return nil
}

func strAtFold(m map[string]any, key string) string {
	v := firstValueAtFold(m, key)
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func firstStrAtFold(m map[string]any, keys ...string) string {
	v := firstValueAtFold(m, keys...)
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func int64AtFold(m map[string]any, keys ...string) int64 {
	v := firstValueAtFold(m, keys...)
	if f, ok := numValue(v); ok {
		return int64(f)
	}
	return 0
}

func numValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		var f float64
		if _, err := fmt.Sscanf(strings.TrimSpace(x), "%g", &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

/* ------------------------------- mock side ------------------------------- */

type mockUsageTemplate struct {
	input, output, cacheRead int64
	total, cost              float64
	lastContext, contextWin  int64
}

var mockUsageTemplates = []mockUsageTemplate{
	{input: 120000, output: 18000, cacheRead: 420000, total: 558000, cost: 4.21, lastContext: 78000, contextWin: 200000},
	{input: 80000, output: 12000, cacheRead: 160000, total: 252000, cost: 1.44, lastContext: 62000, contextWin: 400000},
	{input: 45000, output: 9000, cacheRead: 210000, total: 264000, cost: 1.05, lastContext: 52000, contextWin: 1000000},
	{input: 30000, output: 7000, cacheRead: 90000, total: 127000, cost: 0.32, lastContext: 31000, contextWin: 200000},
}

func (m *MockBridge) GetUsageStats(ctx context.Context, params GetUsageStatsParams) (UsageStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var candidates []WorkerThread
	for _, t := range m.threads {
		if t.ProjectID != params.ProjectID {
			continue
		}
		if params.ThreadID != "" && t.ID != params.ThreadID {
			continue
		}
		candidates = append(candidates, t)
	}
	if params.ThreadID != "" && len(candidates) == 0 {
		return UsageStats{}, fmt.Errorf("unknown thread: %s", params.ThreadID)
	}
	if params.ThreadID == "" && len(candidates) > 3 {
		candidates = candidates[:3]
	}
	out := UsageStats{
		Ok:            true,
		Sessions:      []UsageSessionStats{},
		ContextWindow: 200000,
		UpdatedAt:     nowISO(),
	}
	for i, t := range candidates {
		tpl := mockUsageTemplates[i%len(mockUsageTemplates)]
		if params.ThreadID != "" {
			// Keep the flagship 78k/200k numbers for single-thread queries
			// unless the selected thread is a non-200k model.
			if modelContextWindow(t.Model, t.Agent) == 200000 {
				tpl = mockUsageTemplates[0]
			} else {
				tpl = mockUsageTemplates[1]
				if strings.Contains(strings.ToLower(t.Model), "gemini") {
					tpl = mockUsageTemplates[2]
				}
			}
		}
		s := UsageSessionStats{
			ThreadID:          t.ID,
			Title:             t.Title,
			Agent:             t.Agent,
			Model:             t.Model,
			TotalTokens:       int64(tpl.total),
			InputTokens:       tpl.input,
			OutputTokens:      tpl.output,
			CacheReadTokens:   tpl.cacheRead,
			CacheWriteTokens:  0,
			CostUSD:           tpl.cost,
			ContextWindow:     tpl.contextWin,
			LastContextTokens: tpl.lastContext,
		}
		out.Sessions = append(out.Sessions, s)
		out.TotalTokens += s.TotalTokens
		out.InputTokens += s.InputTokens
		out.OutputTokens += s.OutputTokens
		out.CacheReadTokens += s.CacheReadTokens
		out.CacheWriteTokens += s.CacheWriteTokens
		out.CostUSD += s.CostUSD
		if s.LastContextTokens > out.LastContextTokens {
			out.LastContextTokens = s.LastContextTokens
			out.ContextWindow = s.ContextWindow
		}
	}
	out.CostUSD = roundCost(out.CostUSD)
	return out, nil
}

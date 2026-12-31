// Package chatmerge merges raw chat messages parsed from the TUI transcript
// with batch progress and report records produced by superiud into the JSON
// shape consumed by the frontend (web/src/api/types.ts).
//
// The package is pure and side-effect free: it performs no I/O, reads no
// environment, keeps no global state, and does not import internal/transcript
// or any other internal package. Callers adapt their own inputs into the
// input structs defined here.
package chatmerge

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RawTool describes one tool invocation embedded in a raw transcript message.
type RawTool struct {
	ID          string
	Name        string
	Summary     string
	ArgsPreview string
	Result      string
	Status      string
	FilePath    string
	Additions   int
	Deletions   int
}

// RawMessage is one raw chat message as parsed from the TUI transcript.
type RawMessage struct {
	ID             string
	Role           string
	Author         string
	Agent          string
	Model          string
	CreatedAt      string
	Texts          []string
	Thinkings      []string
	Tools          []RawTool
	Streaming      bool
	ContextPercent float64
	InputTokens    int64
	OutputTokens   int64
}

// BatchWorker is one worker thread belonging to a dispatch batch.
type BatchWorker struct {
	ThreadID    string
	Title       string
	Agent       string
	Status      string
	StepDone    *int
	StepTotal   *int
	CurrentLine string
}

// BatchGroup is a dispatch batch recorded by superiud.
type BatchGroup struct {
	BatchID   string
	StartedAt string
	Workers   []BatchWorker
}

// ReportEntry is a worker report recorded by superiud.
type ReportEntry struct {
	ID          string
	ThreadID    string
	ThreadTitle string
	TaskID      string
	Summary     string
	Status      string
	CreatedAt   string
}

// Input is the full set of data to merge into a single chat timeline.
type Input struct {
	Raw     []RawMessage
	Batches []BatchGroup
	Reports []ReportEntry
}

// Usage mirrors ChatMessage.usage in types.ts.
type Usage struct {
	Input      int64 `json:"input,omitempty"`
	Output     int64 `json:"output,omitempty"`
	CacheRead  int64 `json:"cacheRead,omitempty"`
	CacheWrite int64 `json:"cacheWrite,omitempty"`
}

// ToolPart mirrors ToolPart in types.ts.
type ToolPart struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Summary     string `json:"summary,omitempty"`
	ArgsPreview string `json:"argsPreview,omitempty"`
	Result      string `json:"result,omitempty"`
	Status      string `json:"status"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	FilePath    string `json:"filePath,omitempty"`
	Additions   int    `json:"additions,omitempty"`
	Deletions   int    `json:"deletions,omitempty"`
}

// ProgressCardItem mirrors ProgressCardItem in types.ts.
type ProgressCardItem struct {
	ThreadID    string `json:"threadId"`
	Title       string `json:"title"`
	Agent       string `json:"agent"`
	Status      string `json:"status"`
	StepDone    *int   `json:"stepDone,omitempty"`
	StepTotal   *int   `json:"stepTotal,omitempty"`
	CurrentLine string `json:"currentLine,omitempty"`
}

// ContentPart is a flat union mirroring ContentPart in types.ts.
//
// Exactly one logical variant is populated, selected by Type:
//   - "text":          Text
//   - "thinking":      Text, DurationMs
//   - "tool":          Tool
//   - "progress_card": BatchID, Summary, DoneCount, TotalCount, Items
//   - "report":        ThreadID, ThreadTitle, TaskID, Summary, Status
//
// MarshalJSON emits only the fields belonging to the selected variant so the
// serialized JSON matches the flat union in types.ts without null/zero noise.
type ContentPart struct {
	Type string `json:"type"`

	// text / thinking
	Text       string `json:"text,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`

	// tool
	Tool *ToolPart `json:"tool,omitempty"`

	// progress_card
	BatchID    string             `json:"batchId,omitempty"`
	Summary    string             `json:"summary,omitempty"`
	DoneCount  int                `json:"doneCount,omitempty"`
	TotalCount int                `json:"totalCount,omitempty"`
	Items      []ProgressCardItem `json:"items,omitempty"`

	// report
	ThreadID    string `json:"threadId,omitempty"`
	ThreadTitle string `json:"threadTitle,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
	Status      string `json:"status,omitempty"`
}

// MarshalJSON serializes the flat union variant selected by Type.
func (p ContentPart) MarshalJSON() ([]byte, error) {
	switch p.Type {
	case "text":
		return json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{Type: p.Type, Text: p.Text})
	case "thinking":
		return json.Marshal(struct {
			Type       string `json:"type"`
			Text       string `json:"text"`
			DurationMs int64  `json:"durationMs,omitempty"`
		}{Type: p.Type, Text: p.Text, DurationMs: p.DurationMs})
	case "tool":
		return json.Marshal(struct {
			Type string    `json:"type"`
			Tool *ToolPart `json:"tool"`
		}{Type: p.Type, Tool: p.Tool})
	case "progress_card":
		items := p.Items
		if items == nil {
			items = []ProgressCardItem{}
		}
		return json.Marshal(struct {
			Type       string             `json:"type"`
			BatchID    string             `json:"batchId"`
			Summary    string             `json:"summary"`
			DoneCount  int                `json:"doneCount"`
			TotalCount int                `json:"totalCount"`
			Items      []ProgressCardItem `json:"items"`
		}{
			Type:       p.Type,
			BatchID:    p.BatchID,
			Summary:    p.Summary,
			DoneCount:  p.DoneCount,
			TotalCount: p.TotalCount,
			Items:      items,
		})
	case "report":
		return json.Marshal(struct {
			Type        string `json:"type"`
			ThreadID    string `json:"threadId"`
			ThreadTitle string `json:"threadTitle"`
			TaskID      string `json:"taskId,omitempty"`
			Summary     string `json:"summary"`
			Status      string `json:"status"`
		}{
			Type:        p.Type,
			ThreadID:    p.ThreadID,
			ThreadTitle: p.ThreadTitle,
			TaskID:      p.TaskID,
			Summary:     p.Summary,
			Status:      p.Status,
		})
	default:
		return json.Marshal(struct {
			Type string `json:"type"`
		}{Type: p.Type})
	}
}

// ChatMessage mirrors ChatMessage in types.ts.
type ChatMessage struct {
	ID             string        `json:"id"`
	Role           string        `json:"role"`
	AuthorLabel    string        `json:"authorLabel,omitempty"`
	Agent          string        `json:"agent,omitempty"`
	Model          string        `json:"model,omitempty"`
	CreatedAt      string        `json:"createdAt"`
	Parts          []ContentPart `json:"parts"`
	Streaming      bool          `json:"streaming,omitempty"`
	Usage          *Usage        `json:"usage,omitempty"`
	CostUSD        float64       `json:"costUsd,omitempty"`
	ContextPercent float64       `json:"contextPercent,omitempty"`
}

// Merge converts raw transcript messages, batch progress groups, and reports
// into one chat timeline sorted by CreatedAt (stable: equal timestamps keep
// their relative input order). It always returns a non-nil slice.
//
// Raw messages become chat messages with parts in the order thinkings, texts,
// tools. Blank texts/thinkings and messages with no remaining parts are
// dropped. Each BatchGroup becomes an assistant "progress_card" message with
// deterministic ID "batch-"+BatchID unless the raw input already contains a
// message with that ID (or with the bare BatchID). Each ReportEntry becomes an
// assistant "report" message with deterministic ID "report-"+ID unless the raw
// input already contains a message with that ID.
func Merge(in Input) []ChatMessage {
	out := make([]ChatMessage, 0, len(in.Raw)+len(in.Batches)+len(in.Reports))

	rawIDs := make(map[string]struct{}, len(in.Raw))
	for _, r := range in.Raw {
		if r.ID != "" {
			rawIDs[r.ID] = struct{}{}
		}
	}

	// Raw transcript messages.
	for i, r := range in.Raw {
		msg, ok := rawToMessage(r, i)
		if !ok {
			continue
		}
		out = append(out, msg)
	}

	// Batch progress cards.
	for i, b := range in.Batches {
		id := "batch-" + b.BatchID
		if _, exists := rawIDs[id]; exists {
			continue
		}
		if b.BatchID != "" {
			if _, exists := rawIDs[b.BatchID]; exists {
				continue
			}
		}
		if id == "batch-" {
			id = "batch-" + strconv.Itoa(i)
		}
		out = append(out, batchToMessage(id, b))
	}

	// Report cards.
	for i, rep := range in.Reports {
		id := "report-" + rep.ID
		if rep.ID == "" {
			id = "report-" + strconv.Itoa(i)
		}
		if _, exists := rawIDs[id]; exists {
			continue
		}
		out = append(out, reportToMessage(id, rep))
	}

	sortMessages(out)
	return out
}

func rawToMessage(r RawMessage, index int) (ChatMessage, bool) {
	parts := make([]ContentPart, 0, len(r.Thinkings)+len(r.Texts)+len(r.Tools))

	for _, t := range r.Thinkings {
		if strings.TrimSpace(t) == "" {
			continue
		}
		parts = append(parts, ContentPart{Type: "thinking", Text: t})
	}
	for _, t := range r.Texts {
		if strings.TrimSpace(t) == "" {
			continue
		}
		parts = append(parts, ContentPart{Type: "text", Text: t})
	}
	for _, tool := range r.Tools {
		tp := rawToolToPart(tool)
		parts = append(parts, ContentPart{Type: "tool", Tool: &tp})
	}

	if len(parts) == 0 {
		return ChatMessage{}, false
	}

	id := r.ID
	if id == "" {
		id = "raw-" + strconv.Itoa(index)
	}

	role := strings.TrimSpace(r.Role)
	switch role {
	case "user", "assistant", "system":
	default:
		role = "assistant"
	}

	msg := ChatMessage{
		ID:             id,
		Role:           role,
		AuthorLabel:    r.Author,
		Agent:          r.Agent,
		Model:          r.Model,
		CreatedAt:      r.CreatedAt,
		Parts:          parts,
		Streaming:      r.Streaming,
		ContextPercent: r.ContextPercent,
	}
	if r.InputTokens != 0 || r.OutputTokens != 0 {
		msg.Usage = &Usage{Input: r.InputTokens, Output: r.OutputTokens}
	}
	return msg, true
}

func rawToolToPart(t RawTool) ToolPart {
	status := strings.TrimSpace(t.Status)
	switch status {
	case "running", "done", "error", "pending_approval":
	default:
		status = "done"
	}
	return ToolPart{
		ID:          t.ID,
		Name:        t.Name,
		Summary:     t.Summary,
		ArgsPreview: t.ArgsPreview,
		Result:      t.Result,
		Status:      status,
		FilePath:    t.FilePath,
		Additions:   t.Additions,
		Deletions:   t.Deletions,
	}
}

func batchToMessage(id string, b BatchGroup) ChatMessage {
	items := make([]ProgressCardItem, 0, len(b.Workers))
	doneCount := 0
	for _, w := range b.Workers {
		status := strings.TrimSpace(w.Status)
		if status == "" {
			status = "idle"
		}
		if status == "done" {
			doneCount++
		}
		title := w.Title
		if title == "" {
			title = w.ThreadID
		}
		item := ProgressCardItem{
			ThreadID:    w.ThreadID,
			Title:       title,
			Agent:       w.Agent,
			Status:      status,
			CurrentLine: w.CurrentLine,
		}
		if w.StepDone != nil {
			v := *w.StepDone
			item.StepDone = &v
		}
		if w.StepTotal != nil {
			v := *w.StepTotal
			item.StepTotal = &v
		}
		items = append(items, item)
	}

	summary := fmt.Sprintf("%d threads", len(b.Workers))
	if len(b.Workers) == 1 {
		summary = "1 thread"
	}

	return ChatMessage{
		ID:          id,
		Role:        "assistant",
		AuthorLabel: "SuperIU",
		CreatedAt:   b.StartedAt,
		Parts: []ContentPart{{
			Type:       "progress_card",
			BatchID:    b.BatchID,
			Summary:    summary,
			DoneCount:  doneCount,
			TotalCount: len(b.Workers),
			Items:      items,
		}},
	}
}

func reportToMessage(id string, rep ReportEntry) ChatMessage {
	title := rep.ThreadTitle
	if title == "" {
		title = rep.ThreadID
	}
	return ChatMessage{
		ID:          id,
		Role:        "assistant",
		AuthorLabel: "SuperIU",
		CreatedAt:   rep.CreatedAt,
		Parts: []ContentPart{{
			Type:        "report",
			ThreadID:    rep.ThreadID,
			ThreadTitle: title,
			TaskID:      rep.TaskID,
			Summary:     rep.Summary,
			Status:      normalizeReportStatus(rep.Status),
		}},
	}
}

// normalizeReportStatus maps report statuses to the three values allowed by
// ReportPart.status in types.ts: "done", "needs_you", or "failed".
func normalizeReportStatus(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	switch s {
	case "done", "complete", "completed", "ok", "success", "succeeded", "finished":
		return "done"
	case "needs_you", "needsyou", "needs_input", "needs_attention", "needs_review",
		"waiting", "blocked", "input_required", "review":
		return "needs_you"
	case "failed", "fail", "failure", "error", "errored", "cancelled", "canceled",
		"aborted", "timeout", "timed_out":
		return "failed"
	default:
		return "done"
	}
}

// sortMessages stably orders messages by CreatedAt. Valid RFC3339 timestamps
// sort chronologically; messages with unparsable timestamps sort after valid
// ones (lexicographically among themselves). Equal keys keep input order.
func sortMessages(msgs []ChatMessage) {
	type keyed struct {
		msg ChatMessage
		ts  time.Time
		ok  bool
		raw string
	}
	items := make([]keyed, len(msgs))
	for i, m := range msgs {
		ts, err := time.Parse(time.RFC3339Nano, m.CreatedAt)
		items[i] = keyed{msg: m, ts: ts, ok: err == nil, raw: m.CreatedAt}
	}
	sort.SliceStable(items, func(a, b int) bool {
		ka, kb := items[a], items[b]
		switch {
		case ka.ok && kb.ok:
			if !ka.ts.Equal(kb.ts) {
				return ka.ts.Before(kb.ts)
			}
			return false
		case ka.ok:
			return true
		case kb.ok:
			return false
		default:
			return ka.raw < kb.raw
		}
	})
	for i, it := range items {
		msgs[i] = it.msg
	}
}

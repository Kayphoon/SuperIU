// Package transcript parses coding-agent TUI session records (Claude Code,
// Codex, Pi and agy/Antigravity) into a structured chat message stream for the
// WebUI. The field extraction and tool-summary conventions follow Alma's
// herdrtranscript package (MIT, see LICENSE.alma), reimplemented here with the
// standard library only.
package transcript

import (
	"encoding/json"
)

// Message is one chat row: a user turn, an assistant turn (which may carry
// text, thinking and tool parts) or a system notice.
type Message struct {
	ID             string           `json:"id"`
	Role           string           `json:"role"`
	AuthorLabel    string           `json:"authorLabel,omitempty"`
	Agent          string           `json:"agent,omitempty"`
	Model          string           `json:"model,omitempty"`
	CreatedAt      string           `json:"createdAt,omitempty"`
	Parts          []Part           `json:"parts"`
	Streaming      bool             `json:"streaming,omitempty"`
	Usage          map[string]int64 `json:"usage,omitempty"`
	CostUSD        float64          `json:"costUsd,omitempty"`
	ContextPercent float64          `json:"contextPercent,omitempty"`
}

// Part is a typed piece of a message: "text", "thinking", "tool" or
// "progress_card".
type Part struct {
	Type       string     `json:"type"`
	Text       string     `json:"text,omitempty"`
	DurationMs int64      `json:"durationMs,omitempty"`
	Tool       *ToolInfo  `json:"tool,omitempty"`
	Batch      *BatchPart `json:"-"`
}

// ToolInfo is a normalized tool call and its merged result.
type ToolInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Summary     string `json:"summary,omitempty"`
	ArgsPreview string `json:"argsPreview,omitempty"`
	Input       any    `json:"input,omitempty"`
	Result      string `json:"result,omitempty"`
	Status      string `json:"status"`
	FilePath    string `json:"filePath,omitempty"`
	Additions   int    `json:"additions,omitempty"`
	Deletions   int    `json:"deletions,omitempty"`
	DurationMs  int64  `json:"durationMs,omitempty"`
}

// Tool statuses.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusError   = "error"
)

// BatchItem is one row of a progress card, matching ProgressCardItem in
// web/src/api/types.ts.
type BatchItem struct {
	ThreadID    string `json:"threadId"`
	Title       string `json:"title"`
	Agent       string `json:"agent"`
	Status      string `json:"status"`
	StepDone    int    `json:"stepDone,omitempty"`
	StepTotal   int    `json:"stepTotal,omitempty"`
	CurrentLine string `json:"currentLine,omitempty"`
}

// BatchPart carries a progress card's data, matching ProgressCardPart in
// web/src/api/types.ts. A Part with Type "progress_card" marshals these
// fields flat (not nested under "batch") so the JSON matches the frontend
// contract.
type BatchPart struct {
	BatchID    string      `json:"batchId"`
	Summary    string      `json:"summary"`
	DoneCount  int         `json:"doneCount"`
	TotalCount int         `json:"totalCount"`
	Items      []BatchItem `json:"items"`
}

// progressCardJSON is the flat wire shape of ProgressCardPart.
type progressCardJSON struct {
	Type       string      `json:"type"`
	BatchID    string      `json:"batchId"`
	Summary    string      `json:"summary"`
	DoneCount  int         `json:"doneCount"`
	TotalCount int         `json:"totalCount"`
	Items      []BatchItem `json:"items"`
}

type plainPartJSON struct {
	Type       string    `json:"type"`
	Text       string    `json:"text,omitempty"`
	DurationMs int64     `json:"durationMs,omitempty"`
	Tool       *ToolInfo `json:"tool,omitempty"`
}

// MarshalJSON writes a progress_card part flat (ProgressCardPart) and every
// other part as {type,text,durationMs,tool}.
func (p Part) MarshalJSON() ([]byte, error) {
	if p.Batch != nil && (p.Type == "progress_card" || p.Type == "") {
		items := p.Batch.Items
		if items == nil {
			items = []BatchItem{}
		}
		return json.Marshal(progressCardJSON{
			Type:       "progress_card",
			BatchID:    p.Batch.BatchID,
			Summary:    p.Batch.Summary,
			DoneCount:  p.Batch.DoneCount,
			TotalCount: p.Batch.TotalCount,
			Items:      items,
		})
	}
	return json.Marshal(plainPartJSON{
		Type:       p.Type,
		Text:       p.Text,
		DurationMs: p.DurationMs,
		Tool:       p.Tool,
	})
}

// UnmarshalJSON accepts both the flat ProgressCardPart shape and the plain
// part shapes.
func (p *Part) UnmarshalJSON(data []byte) error {
	var head struct {
		Type    string `json:"type"`
		BatchID string `json:"batchId"`
		Batch   *struct {
			BatchID string `json:"batchId"`
		} `json:"batch"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	if head.Type == "progress_card" {
		var card progressCardJSON
		if err := json.Unmarshal(data, &card); err != nil {
			return err
		}
		if card.Items == nil {
			card.Items = []BatchItem{}
		}
		*p = Part{Type: "progress_card", Batch: &BatchPart{
			BatchID:    card.BatchID,
			Summary:    card.Summary,
			DoneCount:  card.DoneCount,
			TotalCount: card.TotalCount,
			Items:      card.Items,
		}}
		return nil
	}
	var plain plainPartJSON
	if err := json.Unmarshal(data, &plain); err != nil {
		return err
	}
	*p = Part{Type: plain.Type, Text: plain.Text, DurationMs: plain.DurationMs, Tool: plain.Tool}
	return nil
}

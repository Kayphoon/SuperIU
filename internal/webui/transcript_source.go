package webui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/chatmerge"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/transcript"
	"github.com/Kayphoon/SuperIU/internal/transcriptbridge"
)

// transcriptMessages tries to read the conversation from the agent's local
// TUI session record on disk. It returns ok=false when the record cannot be
// located or parsed (for example when superiud runs on a remote dev machine
// while the WebUI is local), so GetMessages can fall back to the RPC
// messages/screen stream.
func (b *RPCBridge) transcriptMessages(resp rpc.Response, p *projects.Project, t *projects.Thread) ([]ChatMessage, bool) {
	if p == nil || t == nil {
		return nil, false
	}
	cwd := t.Dir
	if cwd == "" {
		cwd = p.Root
	}
	file, err := transcriptbridge.LocateFile(t.Agent, cwd, t.Record, time.Now())
	if err != nil || file == "" {
		return nil, false
	}
	var parsed []transcript.Message
	cacheKey := ""
	if st, statErr := os.Stat(file); statErr == nil {
		cacheKey = t.Agent + "|" + file + "|" + strconv.FormatInt(st.Size(), 10) + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
		if cached, ok := b.tpCache.get(cacheKey); ok {
			parsed = cached
		}
	}
	if len(parsed) == 0 {
		var err error
		parsed, err = transcript.ParseFile(t.Agent, file)
		if err != nil || len(parsed) == 0 {
			return nil, false
		}
		if cacheKey != "" {
			b.tpCache.put(cacheKey, parsed)
		}
	}
	input := chatmerge.Input{Raw: stripReportBriefs(rawFromTranscript(parsed), p)}
	if group, ok := b.batchGroup(resp, p, t); ok {
		input.Batches = []chatmerge.BatchGroup{group}
	}
	if reports := b.reportEntriesFor(p, t); len(reports) > 0 {
		input.Reports = reports
	}
	merged := chatmerge.Merge(input)
	out := chatMergeToWebUI(merged)
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func rawFromTranscript(msgs []transcript.Message) []chatmerge.RawMessage {
	out := make([]chatmerge.RawMessage, 0, len(msgs))
	for _, m := range msgs {
		rm := chatmerge.RawMessage{
			ID:             m.ID,
			Role:           m.Role,
			Author:         m.AuthorLabel,
			Agent:          m.Agent,
			Model:          m.Model,
			CreatedAt:      m.CreatedAt,
			Streaming:      m.Streaming,
			ContextPercent: m.ContextPercent,
		}
		if m.Usage != nil {
			rm.InputTokens = m.Usage["input"]
			rm.OutputTokens = m.Usage["output"]
		}
		for _, part := range m.Parts {
			switch part.Type {
			case "text":
				if part.Text != "" {
					rm.Texts = append(rm.Texts, part.Text)
				}
			case "thinking":
				if part.Text != "" {
					rm.Thinkings = append(rm.Thinkings, part.Text)
				}
			case "tool":
				if part.Tool == nil {
					continue
				}
				rm.Tools = append(rm.Tools, chatmerge.RawTool{
					ID:          part.Tool.ID,
					Name:        part.Tool.Name,
					Summary:     part.Tool.Summary,
					ArgsPreview: part.Tool.ArgsPreview,
					Result:      part.Tool.Result,
					Status:      part.Tool.Status,
					FilePath:    part.Tool.FilePath,
					Additions:   part.Tool.Additions,
					Deletions:   part.Tool.Deletions,
				})
			}
		}
		out = append(out, rm)
	}
	return out
}

// batchGroup collects the workers of the batch that t belongs to. Thread.Batch
// records the parent turn that dispatched the worker, so all threads sharing
// it form one progress card.
func (b *RPCBridge) batchGroup(resp rpc.Response, p *projects.Project, t *projects.Thread) (chatmerge.BatchGroup, bool) {
	if p == nil || t == nil || t.Batch == "" {
		return chatmerge.BatchGroup{}, false
	}
	group := chatmerge.BatchGroup{BatchID: t.Batch}
	var earliest int64
	p.EachThread(func(tt *projects.Thread) {
		if tt.Batch != t.Batch {
			return
		}
		live := resp.Live[tt.ID]
		wt := b.threadFrom(p, tt, "", "", live)
		worker := chatmerge.BatchWorker{
			ThreadID:    tt.ID,
			Title:       wt.Title,
			Agent:       wt.Agent,
			Status:      wt.Status,
			CurrentLine: wt.LastNote,
		}
		if wt.StepTotal > 0 || wt.StepDone > 0 {
			done, total := wt.StepDone, wt.StepTotal
			worker.StepDone = &done
			worker.StepTotal = &total
		}
		group.Workers = append(group.Workers, worker)
		if tt.CreatedAt > 0 && (earliest == 0 || tt.CreatedAt < earliest) {
			earliest = tt.CreatedAt
		}
	})
	if len(group.Workers) == 0 {
		return chatmerge.BatchGroup{}, false
	}
	group.StartedAt = msToISO(earliest)
	if group.StartedAt == "" {
		group.StartedAt = nowISO()
	}
	return group, true
}

func batchCardPart(group chatmerge.BatchGroup) ContentPart {
	items := make([]ProgressCardItem, 0, len(group.Workers))
	doneCount := 0
	for _, w := range group.Workers {
		if w.Status == "done" {
			doneCount++
		}
		item := ProgressCardItem{
			ThreadID:    w.ThreadID,
			Title:       w.Title,
			Agent:       w.Agent,
			Status:      w.Status,
			CurrentLine: w.CurrentLine,
		}
		if w.StepDone != nil {
			item.StepDone = *w.StepDone
		}
		if w.StepTotal != nil {
			item.StepTotal = *w.StepTotal
		}
		items = append(items, item)
	}
	summary := fmt.Sprintf("%d threads", len(group.Workers))
	if len(group.Workers) == 1 {
		summary = "1 thread"
	}
	return ContentPart{
		Type:       "progress_card",
		BatchID:    group.BatchID,
		Summary:    summary,
		DoneCount:  doneCount,
		TotalCount: len(group.Workers),
		Items:      items,
	}
}

// isMainThread reports whether t is the project's Lead / main chat thread.
func isMainThread(p *projects.Project, t *projects.Thread) bool {
	if p == nil || t == nil {
		return false
	}
	if t.ID == p.PrimaryID || t.Led {
		return true
	}
	return t.ID != "" && t.ID == resolveMainThread(p)
}

// reportEntriesFor maps superiud's recorded worker results into chatmerge
// report cards. The main chat sees every item; a worker chat only sees the
// items that belong to that worker.
func (b *RPCBridge) reportEntriesFor(p *projects.Project, t *projects.Thread) []chatmerge.ReportEntry {
	if p == nil || len(p.Reports) == 0 {
		return nil
	}
	main := t == nil || isMainThread(p, t)
	var out []chatmerge.ReportEntry
	for ri := range p.Reports {
		rep := &p.Reports[ri]
		for i, item := range rep.Items {
			// A project-level result belongs to the assistant (home) chat,
			// not to this project's timeline.
			if item.Project != "" {
				continue
			}
			if !main && item.Thread != t.ID {
				continue
			}
			summary := strings.TrimSpace(item.Text)
			if summary == "" && len(item.Said) > 0 {
				summary = strings.Join(item.Said, "\n")
			}
			if summary == "" {
				summary = "线程已停止"
			}
			base := rep.ID
			if base == "" {
				base = strconv.Itoa(ri)
			}
			title := item.Title
			if title == "" {
				title = item.Thread
			}
			out = append(out, chatmerge.ReportEntry{
				ID:          base + "-" + strconv.Itoa(i),
				ThreadID:    item.Thread,
				ThreadTitle: title,
				Summary:     shortenText(summary, 600),
				Status:      item.State,
				CreatedAt:   msToISO(rep.At),
			})
		}
	}
	return out
}

// stripReportBriefs drops the raw report messages that superiud typed into a
// session once their report cards are injected, mirroring server-side fold().
func stripReportBriefs(raw []chatmerge.RawMessage, p *projects.Project) []chatmerge.RawMessage {
	if p == nil || len(p.Reports) == 0 {
		return raw
	}
	known := map[string]bool{}
	for i := range p.Reports {
		if p.Reports[i].ID != "" && p.Reports[i].Sent {
			known[p.Reports[i].ID] = true
		}
	}
	if len(known) == 0 {
		return raw
	}
	out := make([]chatmerge.RawMessage, 0, len(raw))
	for _, m := range raw {
		if m.Role == "user" && len(m.Tools) == 0 && len(m.Thinkings) == 0 {
			text := strings.TrimSpace(strings.Join(m.Texts, "\n"))
			if rest, ok := strings.CutPrefix(text, "[SuperIU 回报 "); ok {
				if id, _, found := strings.Cut(rest, "]"); found && known[id] {
					continue
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// reportMessages converts report entries into WebUI chat messages via the
// shared chatmerge timeline so transcript and RPC fallback paths agree.
func reportMessages(entries []chatmerge.ReportEntry) []ChatMessage {
	if len(entries) == 0 {
		return nil
	}
	return chatMergeToWebUI(chatmerge.Merge(chatmerge.Input{Reports: entries}))
}

// sortChatMessagesByCreatedAt keeps injected progress/report cards in the
// same chronological order the frontend expects.
func sortChatMessagesByCreatedAt(msgs []ChatMessage) {
	sort.SliceStable(msgs, func(i, j int) bool {
		ti, erri := time.Parse(time.RFC3339Nano, msgs[i].CreatedAt)
		tj, errj := time.Parse(time.RFC3339Nano, msgs[j].CreatedAt)
		switch {
		case erri == nil && errj == nil:
			return ti.Before(tj)
		case erri == nil:
			return true
		case errj == nil:
			return false
		default:
			return msgs[i].CreatedAt < msgs[j].CreatedAt
		}
	})
}

// insertReportCards replaces superiud's folded report messages (when present)
// with structured report cards for the fallback RPC message path.
func (b *RPCBridge) insertReportCards(msgs []ChatMessage, resp rpc.Response, p *projects.Project, t *projects.Thread) []ChatMessage {
	entries := b.reportEntriesFor(p, t)
	if len(entries) == 0 {
		return msgs
	}
	hasReport := false
	filtered := msgs[:0]
	for _, m := range msgs {
		if m.Role == "user" && m.AuthorLabel == "线程回报" {
			hasReport = true
			continue
		}
		filtered = append(filtered, m)
	}
	if !hasReport {
		filtered = msgs
	}
	cards := reportMessages(entries)
	if len(cards) == 0 {
		return filtered
	}
	out := append(filtered, cards...)
	sortChatMessagesByCreatedAt(out)
	return out
}

// insertBatchCard appends the current batch progress card to RPC-derived
// messages when it is not already present.
func (b *RPCBridge) insertBatchCard(msgs []ChatMessage, resp rpc.Response, p *projects.Project, t *projects.Thread) []ChatMessage {
	group, ok := b.batchGroup(resp, p, t)
	if !ok {
		return msgs
	}
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type == "progress_card" && part.BatchID == group.BatchID {
				return msgs
			}
		}
	}
	card := ChatMessage{
		ID:          "batch-" + group.BatchID,
		Role:        "assistant",
		AuthorLabel: "SuperIU",
		CreatedAt:   group.StartedAt,
		Parts:       []ContentPart{batchCardPart(group)},
	}
	if card.CreatedAt == "" {
		card.CreatedAt = nowISO()
	}
	return append(msgs, card)
}

// chatMergeWire mirrors chatmerge.ChatMessage but keeps ContextPercent as a
// float so fractional percentages survive the JSON round-trip.
type chatMergeWire struct {
	ID             string        `json:"id"`
	Role           string        `json:"role"`
	AuthorLabel    string        `json:"authorLabel,omitempty"`
	Agent          string        `json:"agent,omitempty"`
	Model          string        `json:"model,omitempty"`
	CreatedAt      string        `json:"createdAt"`
	Parts          []ContentPart `json:"parts"`
	Streaming      bool          `json:"streaming,omitempty"`
	Usage          *MessageUsage `json:"usage,omitempty"`
	CostUsd        float64       `json:"costUsd,omitempty"`
	ContextPercent float64       `json:"contextPercent,omitempty"`
}

func chatMergeToWebUI(merged []chatmerge.ChatMessage) []ChatMessage {
	if len(merged) == 0 {
		return []ChatMessage{}
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return []ChatMessage{}
	}
	var wire []chatMergeWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return []ChatMessage{}
	}
	out := make([]ChatMessage, 0, len(wire))
	for _, w := range wire {
		parts := w.Parts
		if parts == nil {
			parts = []ContentPart{}
		}
		out = append(out, ChatMessage{
			ID:             w.ID,
			Role:           w.Role,
			AuthorLabel:    w.AuthorLabel,
			Agent:          w.Agent,
			Model:          w.Model,
			CreatedAt:      w.CreatedAt,
			Parts:          parts,
			Streaming:      w.Streaming,
			Usage:          w.Usage,
			CostUsd:        w.CostUsd,
			ContextPercent: int(math.Round(w.ContextPercent)),
		})
	}
	return out
}

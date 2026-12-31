package transcriptbridge

import "github.com/Kayphoon/SuperIU/internal/transcript"

// BatchItem is one row of a batch progress card (same shape as
// ProgressCardItem in web/src/api/types.ts and transcript.BatchItem).
type BatchItem = transcript.BatchItem

// BatchPart is the progress card payload carried by a "progress_card" Part.
type BatchPart = transcript.BatchPart

// BatchInfo is the batch data the upper layer hands in to build a progress
// card part.
type BatchInfo struct {
	BatchID    string      `json:"batchId"`
	Summary    string      `json:"summary"`
	DoneCount  int         `json:"doneCount"`
	TotalCount int         `json:"totalCount"`
	Items      []BatchItem `json:"items"`
}

// ProgressCardPart maps a batch to a transcript Part with type
// "progress_card". Its JSON marshals flat, matching ProgressCardPart in
// web/src/api/types.ts.
func ProgressCardPart(info BatchInfo) transcript.Part {
	items := make([]transcript.BatchItem, len(info.Items))
	copy(items, info.Items)
	return transcript.Part{
		Type: "progress_card",
		Batch: &transcript.BatchPart{
			BatchID:    info.BatchID,
			Summary:    info.Summary,
			DoneCount:  info.DoneCount,
			TotalCount: info.TotalCount,
			Items:      items,
		},
	}
}

// ProgressCardMessage wraps a batch's progress card in a ChatMessage-shaped
// transcript message, ready to be merged into a stream by message ID.
func ProgressCardMessage(info BatchInfo, createdAt string) transcript.Message {
	id := "progress:" + info.BatchID
	return transcript.Message{
		ID:          id,
		Role:        "assistant",
		AuthorLabel: "SuperIU",
		Agent:       "superiu",
		CreatedAt:   createdAt,
		Parts:       []transcript.Part{ProgressCardPart(info)},
	}
}

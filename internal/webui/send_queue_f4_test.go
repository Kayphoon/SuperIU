package webui

import (
	"context"
	"fmt"
	"strconv"
	"testing"
)

// MockBridge must follow the exact same conservative rules as real superiud:
// never only when this thread's receipt history is complete; absent otherwise,
// never using client ID timestamp vs server floor.
func TestF4MockNeverConsistentUnderClockSkewAndOverflow(t *testing.T) {
	m := NewMockBridge()
	ctx := context.Background()
	m.mu.Lock()
	pid := m.projects[0].ID
	m.threads = append(m.threads,
		WorkerThread{ID: "thA", ProjectID: pid, Status: "idle"},
		WorkerThread{ID: "thB", ProjectID: pid, Status: "idle"},
	)
	m.mu.Unlock()

	fastID := "wq-" + strconv.FormatInt(4600000000000, 36) + "-client-fast-clock"
	// Real Mock enqueue+discard > 256 times on thA to prune receipts.
	for i := 0; i < 257; i++ {
		id := fmt.Sprintf("m-f4-seed-%03d", i)
		if _, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: pid, ThreadID: "thA", ItemID: id, Text: "mock seed"}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.DiscardQueuedMessage(ctx, QueueItemParams{ProjectID: pid, ThreadID: "thA", ItemID: id}); err != nil {
			t.Fatal(err)
		}
	}

	stA, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: pid, ThreadID: "thA", ItemID: fastID})
	if err != nil || stA.Delivery != "absent" {
		t.Errorf("mock overflowed thread fast ID delivery=%q err=%v, want absent", stA.Delivery, err)
	}
	stB, err := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: pid, ThreadID: "thB", ItemID: fastID})
	if err != nil || stB.Delivery != "never" {
		t.Errorf("mock clean thread B delivery=%q err=%v, want never", stB.Delivery, err)
	}
	// Real enqueue on overflowed thA remains usable and returns waiting via server queue record.
	r, err := m.EnqueueMessage(ctx, QueueMessageParams{ProjectID: pid, ThreadID: "thA", ItemID: fastID, Text: "Mock新项仍可用"})
	if err != nil || !r.Ok {
		t.Fatalf("mock overflowed thread new enqueue failed: %+v err=%v", r, err)
	}
	stAfter, _ := m.VerifyQueuedMessage(ctx, QueueItemParams{ProjectID: pid, ThreadID: "thA", ItemID: fastID})
	if stAfter.Delivery != "waiting" {
		t.Errorf("mock after enqueue delivery=%q, want waiting", stAfter.Delivery)
	}
}

package projects

import (
	"fmt"
	"testing"
)

func TestF2ReceiptHistoryCompletenessAndUpgrade(t *testing.T) {
	// Pre-receipt states cannot prove an unseen ID was never delivered.
	old := State{Version: 5, Projects: []Project{{ID: "p", ProjectThreads: []Thread{{ID: "t"}}}}}
	old.upgrade()
	if th := &old.Projects[0].ProjectThreads[0]; th.ReceiptsComplete() {
		t.Fatalf("v5 history marked complete: %+v", th)
	}
	// A v6 state that never reached the receipt bound retained its full history.
	recent := State{Version: 6, Projects: []Project{{ID: "p", ProjectThreads: []Thread{{ID: "t", Receipts: []QueueReceipt{{ID: "r1", State: "delivered", At: 1}}}}}}}
	recent.Version = 6
	recent.upgrade()
	if th := &recent.Projects[0].ProjectThreads[0]; !th.ReceiptsComplete() {
		t.Fatalf("small v6 history marked incomplete: %+v", th)
	}
	// Reaching the bound and pruning marks the history incomplete forever.
	full := &Thread{ID: "t"}
	for i := 0; i < keptQueueReceipts; i++ {
		full.AddQueueReceipt(fmt.Sprintf("r-%03d", i), "delivered", int64(i+1))
	}
	if !full.ReceiptsComplete() {
		t.Fatal("history marked incomplete before any receipt was pruned")
	}
	full.AddQueueReceipt("r-extra", "delivered", 9999)
	if len(full.Receipts) != keptQueueReceipts || full.ReceiptsComplete() {
		t.Fatalf("pruned history = len %d complete=%v", len(full.Receipts), full.ReceiptsComplete())
	}
}

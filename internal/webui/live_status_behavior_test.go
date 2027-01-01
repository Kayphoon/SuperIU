package webui

import "testing"

// TestLiveStatusExecutableBehavior runs the real LiveStatusStore,
// computeLiveStatus and WorkingStrip React component in Node (bundled by the
// repo's esbuild) across both arrival orders, stale-snapshot races, late-turn
// streams, cross-project threadIds, approval priority, P2-1 finished-tool
// labels, Inbox baseline partitioning and Chinese unknown labels.
func TestLiveStatusExecutableBehavior(t *testing.T) {
	rep := runBundledBehavior(t, "f4_live_status_behavior.tsx", "", 20)
	t.Logf("live status executable behavior: %d/%d passed", rep.Total-rep.Failed, rep.Total)
}

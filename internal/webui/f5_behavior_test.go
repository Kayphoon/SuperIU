package webui

import "testing"

func TestF5ViewRecoveryExecutableBehavior(t *testing.T) {
	rep := runBundledBehavior(t, "f5_view_recovery_behavior.ts", "", 13)
	t.Logf("F5 view recovery behavior: %d/%d passed", rep.Total-rep.Failed, rep.Total)
}

func TestF5TurnOrderExecutableBehavior(t *testing.T) {
	rep := runBundledBehavior(t, "f5_turn_order_behavior.ts", "", 7)
	t.Logf("F5 turn order behavior: %d/%d passed", rep.Total-rep.Failed, rep.Total)
}

func TestF5InboxProtocolExecutableBehavior(t *testing.T) {
	rep := runBundledBehavior(t, "f5_inbox_protocol_behavior.ts", "", 9)
	t.Logf("F5 inbox protocol behavior: %d/%d passed", rep.Total-rep.Failed, rep.Total)
}

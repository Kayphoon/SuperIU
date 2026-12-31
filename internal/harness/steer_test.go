package harness

import "testing"

func TestNativeSteerByAgent(t *testing.T) {
	for _, agent := range []string{"pi", "claude", "codex"} {
		if !NativeSteer(agent) {
			t.Fatalf("%s should use native steering", agent)
		}
	}
	for _, agent := range []string{"agy", "agy-acp", ""} {
		if NativeSteer(agent) {
			t.Fatalf("%s must require explicit interrupt confirmation", agent)
		}
	}
}

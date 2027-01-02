package harness

// NativeSteer reports whether typing a prompt into an already working CLI is
// handled by that CLI as same-thread input without interrupting the turn.
//
// pi: its interactive editor submits while streaming with
// streamingBehavior "steer" (verified in the installed pi-coding-agent build).
// claude: prompts typed while working are recorded as queued_command
// (handled by conversation/transcript parsers), without an interrupt.
// codex: its CLI exposes queued user input/steer support; this project only
// sends the prompt through the same terminal input path.
//
// agy and agy-acp have no verified lossless steering path here, so callers
// must require explicit confirmation before interrupting and sending.
func NativeSteer(agent string) bool {
	switch agent {
	case "pi", "claude", "codex":
		return true
	default:
		return false
	}
}

package webui

import (
	"os"
	"strings"
	"testing"
)

// TestWorkingStripUsesSharedLiveStatus pins B1: the composer working strip must
// derive worker status from the same LiveStatusStore signals and
// computeLiveStatus classifier as the left sidebar and right feature tree,
// rather than rendering raw WorkerThread.lastNote snapshots that lag SSE tools.
func TestWorkingStripUsesSharedLiveStatus(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/components/chat/WorkingStrip.tsx")
	if err != nil {
		t.Fatalf("read WorkingStrip.tsx: %v", err)
	}
	src := string(raw)
	for _, want := range []string{
		"useLiveStatus(bridge)",
		"computeLiveStatus({",
		"signals: liveStore?.getSignals(",
		"liveStatusText(live)",
		"inbox,",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("WorkingStrip must share live status computation; missing %q", want)
		}
	}
	if strings.Contains(src, "w.lastNote") || strings.Contains(src, "w.summary") {
		t.Fatal("WorkingStrip must not render raw lastNote/summary instead of shared live status")
	}

	chatRaw, err := os.ReadFile("../../web/src/components/chat/ChatView.tsx")
	if err != nil {
		t.Fatalf("read ChatView.tsx: %v", err)
	}
	chat := string(chatRaw)
	idx := strings.Index(chat, "<WorkingStrip")
	if idx < 0 {
		t.Fatal("ChatView does not render WorkingStrip")
	}
	block := chat[idx:]
	if end := strings.Index(block, "/>"); end >= 0 {
		block = block[:end]
	}
	for _, want := range []string{"bridge={bridge}", "inbox={bootstrap?.inbox}", "project={project}"} {
		if !strings.Contains(block, want) {
			t.Fatalf("ChatView must pass %s to WorkingStrip so project/inbox status matches rails", want)
		}
	}
}

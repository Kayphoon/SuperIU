package webui

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

func compactCSS(s string) string {
	return strings.Join(strings.Fields(s), "")
}

// TestHiddenLifecycleRootMarkerAndAnimationCoverage pins the built CSS/JS
// contract for background-tab pausing:
//   - root data-siu-hidden selector pauses all CSS animations on elements and
//     pseudo-elements and disables transitions while hidden;
//   - the rule never hides the page via display/visibility;
//   - prefers-reduced-motion rules remain intact;
//   - lib/visibility.ts owns the marker independently of React subscriptions,
//     and LiveStatusStore no longer mutates dataset.siuHidden.
func TestHiddenLifecycleRootMarkerAndAnimationCoverage(t *testing.T) {
	rawCSS, err := fs.ReadFile(distFS, "dist/app.css")
	if err != nil {
		t.Fatalf("read embedded app.css: %v", err)
	}
	css := compactCSS(string(rawCSS))
	if !strings.Contains(css, "@media(prefers-reduced-motion:reduce)") && !strings.Contains(css, "@media (prefers-reduced-motion:reduce)") {
		t.Fatalf("embedded CSS lost prefers-reduced-motion rules")
	}
	blocks := strings.Split(css, "}")
	foundGlobalPause := false
	foundPseudoBefore := false
	foundPseudoAfter := false
	for _, b := range blocks {
		if !strings.Contains(b, "html[data-siu-hidden=true]") {
			continue
		}
		sel, body, ok := strings.Cut(b, "{")
		if !ok {
			continue
		}
		if strings.Contains(body, "display:none") || strings.Contains(body, "visibility:hidden") {
			t.Fatalf("hidden marker rule must not hide page visibility/layout: %q", sel)
		}
		for _, s := range strings.Split(sel, ",") {
			s = strings.TrimSpace(s)
			if s == "html[data-siu-hidden=true]*" {
				if strings.Contains(body, "animation-play-state:paused!important") && strings.Contains(body, "transition-property:none!important") {
					foundGlobalPause = true
				}
			}
			if s == "html[data-siu-hidden=true]*:before" || s == "html[data-siu-hidden=true]*::before" {
				if strings.Contains(body, "animation-play-state:paused") {
					foundPseudoBefore = true
				}
			}
			if s == "html[data-siu-hidden=true]*:after" || s == "html[data-siu-hidden=true]*::after" {
				if strings.Contains(body, "animation-play-state:paused") {
					foundPseudoAfter = true
				}
			}
		}
	}
	if !foundGlobalPause {
		t.Fatal("missing universal hidden CSS animation pause / transition cancel rule in embedded app.css")
	}
	if !foundPseudoBefore || !foundPseudoAfter {
		t.Fatalf("missing pseudo-element pause coverage: before=%v after=%v", foundPseudoBefore, foundPseudoAfter)
	}

	srcVisibility, err := os.ReadFile("../../web/src/lib/visibility.ts")
	if err != nil {
		t.Fatalf("read web/src/lib/visibility.ts: %v", err)
	}
	visSrc := string(srcVisibility)
	if !strings.Contains(visSrc, "attach();") || !strings.Contains(visSrc, "syncHiddenMarker") {
		t.Fatal("visibility.ts must attach and sync root marker at module scope")
	}
	subIdx := strings.Index(visSrc, "export function subscribePageLifecycle")
	if subIdx < 0 {
		t.Fatal("missing subscribePageLifecycle")
	}
	subFn := visSrc[subIdx:]
	if end := strings.Index(subFn, "\n}\n"); end >= 0 {
		subFn = subFn[:end]
	}
	if strings.Contains(subFn, "delete document") || strings.Contains(subFn, "detach()") || strings.Contains(subFn, "removeEventListener") {
		t.Fatalf("unsubscribe must never remove root hidden marker or global DOM listeners:\n%s", subFn)
	}

	liveSrcRaw, err := os.ReadFile("../../web/src/components/shell/live-status.ts")
	if err != nil {
		t.Fatalf("read live-status.ts: %v", err)
	}
	if strings.Contains(string(liveSrcRaw), "dataset.siuHidden") {
		t.Fatal("LiveStatusStore must not own or delete dataset.siuHidden")
	}
}

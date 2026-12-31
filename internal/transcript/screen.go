package transcript

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reScreenPrompt = regexp.MustCompile(`^\s*[>❯›]\s?(.*)$`)
	reScreenLabel  = regexp.MustCompile(`(?i)^\s*(user|you|用户)\s*[:：]\s*(.*)$`)
)

// ParseScreenText is the fallback when no session file can be located: it
// turns a captured terminal screen into chat messages. Lines introduced by a
// user prompt ("> ", "❯ ", "› " or "You:") start user turns; the rest is an
// assistant reply.
func ParseScreenText(agent string, screen string) []Message {
	a := normalizeKind(agent)
	if a == "" {
		a = "screen"
	}
	text := stripANSI(screen)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	if trim(text) == "" {
		return nil
	}
	type segment struct {
		role  string
		lines []string
	}
	var segs []segment
	cur := segment{role: "assistant"}
	started := false
	flush := func() {
		if started {
			segs = append(segs, cur)
			cur = segment{role: "assistant"}
			started = false
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if m := reScreenPrompt.FindStringSubmatch(line); m != nil {
			flush()
			segs = append(segs, segment{role: "user", lines: []string{strings.TrimSpace(m[1])}})
			continue
		}
		if m := reScreenLabel.FindStringSubmatch(line); m != nil {
			flush()
			segs = append(segs, segment{role: "user", lines: []string{strings.TrimSpace(m[2])}})
			continue
		}
		cur.lines = append(cur.lines, strings.TrimRight(line, " \t"))
		if strings.TrimSpace(line) != "" {
			started = true
		}
	}
	flush()

	var msgs []Message
	for i, seg := range segs {
		body := trim(strings.Join(seg.lines, "\n"))
		if body == "" {
			continue
		}
		role := seg.role
		msgs = append(msgs, Message{
			ID:          hashID("screen:"+a, []byte(fmt.Sprintf("%d:%s", i, body))),
			Role:        role,
			AuthorLabel: authorFor(a, role),
			Agent:       a,
			Parts:       []Part{{Type: "text", Text: body}},
		})
	}
	return msgs
}

package transcript

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrUnsupportedKind is returned for an unknown agent/session kind.
var ErrUnsupportedKind = errors.New("transcript: unsupported kind")

// ParseFile reads and parses a session file of the given kind ("claude",
// "codex", "pi" or "agy"; common aliases are accepted).
func ParseFile(kind string, path string) ([]Message, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseBytes(kind, data)
}

// ParseBytes parses session data of the given kind. Empty input yields an
// empty slice; malformed lines are skipped rather than failing the parse.
func ParseBytes(kind string, data []byte) ([]Message, error) {
	k := normalizeKind(kind)
	switch k {
	case "claude":
		return parseClaude(data), nil
	case "codex":
		return parseCodex(data), nil
	case "pi":
		return parsePi(data), nil
	case "agy":
		return parseAgy(data), nil
	}
	if k == "" {
		return nil, fmt.Errorf("%w: empty kind", ErrUnsupportedKind)
	}
	return nil, fmt.Errorf("%w: %s", ErrUnsupportedKind, kind)
}

// toolRef tracks a tool call's pointer and the time it started, so a later
// result can fill in DurationMs.
type toolRef struct {
	tool      *ToolInfo
	startedAt string
}

// parseState is shared by the four parsers: messages in order and tool
// calls indexed by their call ID for result merging (parallel calls too).
type parseState struct {
	agent string
	msgs  []Message
	tools map[string]*toolRef
}

func newParseState(agent string) *parseState {
	return &parseState{agent: agent, tools: map[string]*toolRef{}}
}

func (s *parseState) add(m Message) {
	if m.Agent == "" {
		m.Agent = s.agent
	}
	if m.AuthorLabel == "" {
		m.AuthorLabel = authorFor(s.agent, m.Role)
	}
	s.msgs = append(s.msgs, m)
}

func (s *parseState) registerTool(callID string, tool *ToolInfo, startedAt string) {
	if callID == "" {
		callID = tool.ID
	}
	if callID != "" {
		s.tools[callID] = &toolRef{tool: tool, startedAt: startedAt}
	}
}

// finishTool merges a tool result into its call. It returns false when the
// call ID is unknown (an orphan result is dropped, never emitted alone).
func (s *parseState) finishTool(callID, text string, isError bool, endTime string) bool {
	ref := s.tools[callID]
	if ref == nil || ref.tool == nil {
		return false
	}
	setToolResult(ref.tool, text, isError, ref.startedAt, endTime)
	return true
}

// markStreaming flags messages whose tool is still running and the trailing
// assistant message when the record did not end with a newline.
func markStreaming(msgs []Message, complete bool) {
	if len(msgs) == 0 {
		return
	}
	for i := range msgs {
		if msgs[i].Role != "assistant" {
			continue
		}
		for _, p := range msgs[i].Parts {
			if p.Type == "tool" && p.Tool != nil && p.Tool.Status == StatusRunning {
				msgs[i].Streaming = true
				break
			}
		}
	}
	if complete {
		return
	}
	last := &msgs[len(msgs)-1]
	if last.Role == "assistant" {
		last.Streaming = true
	}
}

func endsWithNewline(data []byte) bool {
	return len(data) == 0 || data[len(data)-1] == '\n'
}

// hashID derives a stable short ID from a raw line or text.
func hashID(prefix string, data []byte) string {
	const hexDigits = "0123456789abcdef"
	var h uint64 = 14695981039346656037
	for _, b := range data {
		h ^= uint64(b)
		h *= 1099511628211
	}
	out := make([]byte, 0, len(prefix)+1+16)
	out = append(out, prefix...)
	out = append(out, ':')
	for i := 15; i >= 0; i-- {
		out = append(out, hexDigits[(h>>(uint(i)*4))&0xf])
	}
	return string(out)
}

func usageMap(input, output, cacheRead, cacheWrite int64) map[string]int64 {
	u := map[string]int64{}
	if input != 0 {
		u["input"] = input
	}
	if output != 0 {
		u["output"] = output
	}
	if cacheRead != 0 {
		u["cacheRead"] = cacheRead
	}
	if cacheWrite != 0 {
		u["cacheWrite"] = cacheWrite
	}
	if len(u) == 0 {
		return nil
	}
	return u
}

func addUsage(dst, src map[string]int64) map[string]int64 {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]int64{}
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// compactMessage builds a system notice message.
func systemMessage(agent, id, at, text string) Message {
	return Message{
		ID:          id,
		Role:        "system",
		AuthorLabel: authorFor(agent, "system"),
		Agent:       agent,
		CreatedAt:   at,
		Parts:       []Part{{Type: "text", Text: text}},
	}
}

// userMessage builds a user message after stripping reminders and handling
// machine-generated wrappers, matching Alma's userItems conventions.
func userMessage(agent, id, at, raw string) (Message, bool) {
	text := trim(stripReminders(raw))
	if text == "" {
		return Message{}, false
	}
	if m := reTaskSummary.FindStringSubmatch(text); m != nil {
		return Message{
			ID:          id,
			Role:        "system",
			AuthorLabel: authorFor(agent, "system"),
			Agent:       agent,
			CreatedAt:   at,
			Parts:       []Part{{Type: "text", Text: trim(unescapeXML(m[1]))}},
		}, true
	}
	if m := reCommandName.FindStringSubmatch(text); m != nil {
		cmd := trim(m[1])
		if cmd != "" && cmd[0] != '/' {
			cmd = "/" + cmd
		}
		if a := reCommandArgs.FindStringSubmatch(text); a != nil && trim(a[1]) != "" {
			cmd += " " + trim(a[1])
		}
		return Message{
			ID:          id,
			Role:        "user",
			AuthorLabel: authorFor(agent, "user"),
			Agent:       agent,
			CreatedAt:   at,
			Parts:       []Part{{Type: "text", Text: cmd}},
		}, true
	}
	if m := reAnyTag.FindStringSubmatch(text); m != nil && strings.Contains(text, "</"+m[1]+">") {
		return Message{}, false
	}
	if len(text) >= 21 && text[:21] == "[Request interrupted" {
		return systemMessage(agent, id, at, "Interrupted"), true
	}
	return Message{
		ID:          id,
		Role:        "user",
		AuthorLabel: authorFor(agent, "user"),
		Agent:       agent,
		CreatedAt:   at,
		Parts:       []Part{{Type: "text", Text: text}},
	}, true
}

func stringsHasCloseTag(text, tag string) bool {
	return len(tag) > 0 && strings.Contains(text, "</"+tag+">")
}

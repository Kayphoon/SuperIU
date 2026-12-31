package transcript

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

var reRecapHint = regexp.MustCompile(`\s*\(disable recaps in /config\)\s*$`)

// parseClaude reads a Claude Code session file (.jsonl): one JSON object per
// line, user and assistant turns with content blocks, tool_use calls merged
// with their tool_result blocks.
func parseClaude(data []byte) []Message {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	st := newParseState("claude")
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		e, ok := decodeJSON(line)
		if !ok {
			continue
		}
		typ := str(get(e, "type"))
		uuid := getStr(e, "uuid")
		at := getStr(e, "timestamp")
		lineID := uuid
		if lineID == "" {
			lineID = hashID("claude", line)
		}
		if truthy(get(e, "isSidechain")) {
			continue
		}
		meta := truthy(get(e, "isMeta"))

		if typ == "attachment" {
			a := get(e, "attachment")
			if str(get(a, "type")) == "queued_command" {
				prompt := contentText(get(a, "prompt"))
				if m, ok := userMessage("claude", lineID, at, prompt); ok {
					st.add(m)
				}
			}
			continue
		}
		if typ == "system" {
			subtype := getStr(e, "subtype")
			content := getStr(e, "content")
			switch subtype {
			case "local_command":
				if !meta && content != "" {
					if m, ok := userMessage("claude", lineID, at, content); ok {
						st.add(m)
					}
				}
			case "away_summary":
				if !meta {
					if text := trim(reRecapHint.ReplaceAllString(content, "")); text != "" {
						st.add(systemMessage("claude", lineID, at, truncate(text, 4000)))
					}
				}
			case "informational":
				lvl := getStr(e, "level")
				if !meta && (lvl == "warning" || lvl == "error") && content != "" {
					st.add(systemMessage("claude", lineID, at, truncate(trim(stripANSI(content)), 2000)))
				}
			}
			continue
		}
		if typ != "user" && typ != "assistant" {
			continue
		}
		if meta || truthy(get(e, "isVisibleInTranscriptOnly")) {
			continue
		}
		if truthy(get(e, "isCompactSummary")) {
			st.add(systemMessage("claude", lineID, at, "Context compacted"))
			continue
		}
		msg := get(e, "message")
		blocks := blocksOf(get(msg, "content"))
		if len(blocks) == 0 {
			continue
		}
		if typ == "assistant" {
			m := Message{
				ID:          lineID,
				Role:        "assistant",
				AuthorLabel: agentDisplay("claude"),
				Agent:       "claude",
				CreatedAt:   at,
			}
			m.Model = getStr(msg, "model")
			if u := get(msg, "usage"); u != nil {
				m.Usage = usageMap(
					int64Of(get(u, "input_tokens")),
					int64Of(get(u, "output_tokens")),
					int64Of(get(u, "cache_read_input_tokens")),
					int64Of(get(u, "cache_creation_input_tokens")),
				)
				if cost, ok := num(get(u, "cost_usd")); ok {
					m.CostUSD = cost
				}
			}
			for i, b := range blocks {
				if asMap(b) == nil {
					continue
				}
				switch str(get(b, "type")) {
				case "text":
					if text := trim(str(get(b, "text"))); text != "" {
						m.Parts = append(m.Parts, Part{Type: "text", Text: text})
					}
				case "thinking":
					if text := trim(str(get(b, "thinking"))); text != "" {
						m.Parts = append(m.Parts, Part{Type: "thinking", Text: truncate(text, 8000)})
					}
				case "tool_use":
					name := getStr(b, "name")
					input := get(b, "input")
					callID := getStr(b, "id")
					if callID == "" {
						callID = fmt.Sprintf("%s:tool:%d", lineID, i)
					}
					tool := newTool(callID, name, input, at)
					st.registerTool(callID, tool, at)
					m.Parts = append(m.Parts, Part{Type: "tool", Tool: tool})
				}
			}
			if len(m.Parts) > 0 {
				st.add(m)
			}
			continue
		}

		// user line: tool results merge into earlier calls, text is a user turn.
		var texts []string
		for _, b := range blocks {
			if asMap(b) == nil {
				continue
			}
			switch str(get(b, "type")) {
			case "text":
				texts = append(texts, str(get(b, "text")))
			case "tool_result":
				callID := getStr(b, "tool_use_id")
				text := contentText(get(b, "content"))
				if text == "" {
					if s := str(get(b, "content")); s != "" {
						text = s
					}
				}
				st.finishTool(callID, text, truthy(get(b, "is_error")), at)
			}
		}
		if rawText := strings.Join(texts, "\n"); trim(rawText) != "" {
			if m, ok := userMessage("claude", lineID, at, rawText); ok {
				st.add(m)
			}
		}
	}
	markStreaming(st.msgs, endsWithNewline(data))
	return st.msgs
}

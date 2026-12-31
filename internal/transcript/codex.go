package transcript

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var (
	reExitCode    = regexp.MustCompile(`(?m)^Exit code: (\d+)`)
	reCodexCtx    = regexp.MustCompile(`^\s*<([a-z][a-z0-9_]*)>`)
	reGuardianFen = regexp.MustCompile("(?s)^```(?:json)?\\s*\\n(.*?)\\n?```$")
)

// parseCodex reads a Codex rollout file (.jsonl): response_item payloads
// (messages, reasoning, tool calls and their outputs) plus turn_context and
// event_msg metadata.
func parseCodex(data []byte) []Message {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	st := newParseState("codex")
	model := ""
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		e, ok := decodeJSON(line)
		if !ok {
			continue
		}
		at := getStr(e, "timestamp")
		pl := get(e, "payload")
		switch getStr(e, "type") {
		case "session_meta":
			if model == "" {
				model = getStr(pl, "model")
			}
		case "turn_context":
			if m := getStr(pl, "model"); m != "" {
				model = m
			}
		case "compacted":
			st.add(systemMessage("codex", hashID("codex", line), at, "Context compacted"))
		case "event_msg":
			codexEvent(st, pl, line, at, model)
		case "response_item":
			codexItem(st, pl, line, at, model)
		}
	}
	markStreaming(st.msgs, endsWithNewline(data))
	return st.msgs
}

func codexEvent(st *parseState, pl any, line []byte, at, model string) {
	switch getStr(pl, "type") {
	case "turn_aborted":
		st.add(systemMessage("codex", hashID("codex", line), at, "Interrupted"))
	case "item_completed":
		if item := get(pl, "item"); str(get(item, "type")) == "CommandExecution" {
			codexCommandRan(st, item, at)
		}
	case "token_count":
		info := get(pl, "info")
		lu := get(info, "last_token_usage")
		if lu == nil {
			return
		}
		u := usageMap(
			int64Of(get(lu, "input_tokens")),
			int64Of(get(lu, "output_tokens")),
			int64Of(get(lu, "cached_input_tokens")),
			0,
		)
		var pct float64
		if win := int64Of(get(info, "model_context_window")); win > 0 {
			total := int64Of(get(lu, "total_tokens"))
			if total == 0 {
				total = int64Of(get(lu, "input_tokens")) + int64Of(get(lu, "output_tokens"))
			}
			pct = float64(total) / float64(win) * 100
		}
		for i := len(st.msgs) - 1; i >= 0; i-- {
			if st.msgs[i].Role == "assistant" {
				st.msgs[i].Usage = addUsage(st.msgs[i].Usage, u)
				if pct > 0 {
					st.msgs[i].ContextPercent = pct
				}
				break
			}
		}
	}
}

func codexItem(st *parseState, pl any, line []byte, at, model string) {
	if asMap(pl) == nil {
		return
	}
	id := getStr(pl, "id")
	if id == "" {
		id = hashID("codex", line)
	}
	ptype := getStr(pl, "type")
	switch ptype {
	case "message":
		role := getStr(pl, "role")
		blocks := asSlice(get(pl, "content"))
		text := codexText(blocks)
		switch role {
		case "user":
			if strings.HasPrefix(strings.TrimLeft(text, " \t\r\n"), "# AGENTS.md instructions") || isCodexContext(text) {
				return
			}
			if m, ok := userMessage("codex", id, at, text); ok {
				st.add(m)
			}
		case "assistant":
			cleaned := trim(stripCodexCitations(text))
			if cleaned == "" || isGuardianAssessment(cleaned) {
				return
			}
			st.add(Message{
				ID:          id,
				Role:        "assistant",
				AuthorLabel: agentDisplay("codex"),
				Agent:       "codex",
				Model:       model,
				CreatedAt:   at,
				Parts:       []Part{{Type: "text", Text: cleaned}},
			})
		}
	case "reasoning":
		var parts []string
		for _, b := range asSlice(get(pl, "summary")) {
			if t := str(get(b, "text")); t != "" {
				parts = append(parts, t)
			}
		}
		if text := trim(strings.Join(parts, "\n\n")); text != "" {
			st.add(Message{
				ID:          id,
				Role:        "assistant",
				AuthorLabel: agentDisplay("codex"),
				Agent:       "codex",
				Model:       model,
				CreatedAt:   at,
				Parts:       []Part{{Type: "thinking", Text: truncate(text, 8000)}},
			})
		}
	case "function_call", "custom_tool_call", "local_shell_call":
		name, input := codexTool(pl)
		callID := getStr(pl, "call_id")
		if callID == "" {
			callID = id
		}
		tool := newTool(callID, name, input, at)
		st.registerTool(callID, tool, at)
		msg := Message{
			ID:          id,
			Role:        "assistant",
			AuthorLabel: agentDisplay("codex"),
			Agent:       "codex",
			Model:       model,
			CreatedAt:   at,
			Parts:       []Part{{Type: "tool", Tool: tool}},
		}
		st.add(msg)
	case "function_call_output", "custom_tool_call_output":
		callID := getStr(pl, "call_id")
		if callID == "" {
			return
		}
		text, failed := codexOutput(get(pl, "output"))
		st.finishTool(callID, text, failed, at)
	}
}

// codexText is the input_text and output_text blocks joined by newline.
func codexText(blocks []any) string {
	var parts []string
	for _, b := range blocks {
		if asMap(b) == nil {
			continue
		}
		switch str(get(b, "type")) {
		case "input_text", "output_text", "text":
			parts = append(parts, str(get(b, "text")))
		}
	}
	return strings.Join(parts, "\n")
}

// codexOutput extracts a tool result's text and whether it failed.
func codexOutput(raw any) (string, bool) {
	if blocks := asSlice(raw); blocks != nil {
		return codexText(blocks), false
	}
	s, ok := raw.(string)
	if !ok {
		if raw == nil {
			return "", false
		}
		b, _ := json.Marshal(raw)
		return string(b), false
	}
	if strings.HasPrefix(strings.TrimSpace(s), "{") {
		if v, ok := decodeJSONString(s); ok {
			if out, ok := get(v, "output").(string); ok {
				code := get(get(v, "metadata"), "exit_code")
				failed := code != nil && int64Of(code) != 0
				return out, failed
			}
		}
	}
	return s, exitCodeFailed(s)
}

func exitCodeFailed(raw string) bool {
	for _, m := range reExitCode.FindAllStringSubmatch(raw, -1) {
		if m[1] != "0" {
			return true
		}
	}
	return false
}

func isCodexContext(text string) bool {
	t := trim(text)
	if strings.HasPrefix(t, "# AGENTS.md instructions") ||
		strings.HasPrefix(t, "The following is the Codex agent history") ||
		strings.Contains(t, ">>> RETAINED USER INSTRUCTIONS START") {
		return true
	}
	if m := reCodexCtx.FindStringSubmatch(t); m != nil && strings.Contains(t, "</"+m[1]+">") {
		return true
	}
	return false
}

func isGuardianAssessment(text string) bool {
	t := trim(text)
	if m := reGuardianFen.FindStringSubmatch(t); m != nil {
		t = trim(m[1])
	}
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") || !strings.Contains(t, `"risk_level"`) {
		return false
	}
	v, ok := decodeJSONString(t)
	if !ok {
		return false
	}
	m := asMap(v)
	if m == nil {
		return false
	}
	_, hasOutcome := m["outcome"]
	_, hasAuth := m["user_authorization"]
	_, hasRationale := m["rationale"]
	return hasOutcome || hasAuth || hasRationale
}

// codexTool normalizes a Codex call to the Claude Code tool it matches.
func codexTool(p any) (string, any) {
	typ := getStr(p, "type")
	if typ == "local_shell_call" {
		action := get(p, "action")
		return "Bash", map[string]any{
			"command": commandOf(get(action, "command")),
			"cwd":     getStr(action, "workdir"),
		}
	}
	if typ == "custom_tool_call" {
		name := getStr(p, "name")
		if name == "" {
			name = "tool"
		}
		in := get(p, "input")
		if name == "apply_patch" {
			return name, map[string]any{"patch": str(in)}
		}
		return name, map[string]any{"input": in}
	}
	args := any(map[string]any{})
	rawArgs := get(p, "arguments")
	switch x := rawArgs.(type) {
	case string:
		if v, ok := decodeJSONString(x); ok {
			if m := asMap(v); m != nil {
				args = m
			}
		} else {
			args = map[string]any{"arguments": x}
		}
	case map[string]any:
		args = x
	}
	name := getStr(p, "name")
	if name == "" {
		name = "tool"
	}
	switch name {
	case "shell", "container.exec":
		return "Bash", map[string]any{
			"command": commandOf(get(args, "command")),
			"cwd":     getStr(args, "workdir"),
		}
	case "exec_command":
		return "Bash", map[string]any{
			"command": commandOf(coalesce(get(args, "cmd"), get(args, "command"))),
			"cwd":     getStr(args, "workdir"),
		}
	}
	return name, args
}

// commandOf turns a Codex argv array (or plain command string) into a shell
// command line, dropping a leading shell and its -c/-lc flag.
func commandOf(v any) string {
	var argv []string
	switch x := v.(type) {
	case []any:
		for _, a := range x {
			argv = append(argv, str(a))
		}
	case string:
		argv = []string{x}
	}
	if len(argv) == 0 {
		return ""
	}
	if len(argv) >= 3 && reShell.MatchString(argv[0]) && strings.HasPrefix(argv[1], "-") {
		return strings.Join(argv[2:], " ")
	}
	return strings.Join(argv, " ")
}

// codexCommandRan updates the Bash call a code-mode cell started when its
// CommandExecution event arrives.
func codexCommandRan(st *parseState, x any, at string) {
	command := commandOf(get(x, "command"))
	if command == "" {
		return
	}
	var match *toolRef
	var firstOpen *toolRef
	for _, ref := range st.tools {
		if ref == nil || ref.tool == nil || ref.tool.Name != "Bash" || ref.tool.Status != StatusRunning {
			continue
		}
		if getStr(ref.tool.Input, "command") == command {
			match = ref
			break
		}
		if firstOpen == nil {
			firstOpen = ref
		}
	}
	if match == nil {
		match = firstOpen
	}
	if match == nil {
		return
	}
	if cwd := getStr(x, "cwd"); cwd != "" {
		if in, ok := match.tool.Input.(map[string]any); ok {
			in["cwd"] = cwd
			match.tool.Input = in
			finalizeTool(match.tool)
		}
	}
	output, _ := get(x, "aggregated_output").(string)
	exit := get(x, "exit_code")
	declined := getStr(x, "status") == "declined"
	failed := getStr(x, "status") == "failed" || declined || (exit != nil && int64Of(exit) != 0)
	if output == "" && failed && exit != nil {
		output = "Exited (status " + strconv.FormatInt(int64Of(exit), 10) + ")"
	}
	setToolResult(match.tool, output, failed, match.startedAt, at)
}

package transcript

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	reAgyRequest    = regexp.MustCompile(`(?s)<USER_REQUEST>\r?\n?(.*?)\r?\n?</USER_REQUEST>`)
	reAgyRequestTop = regexp.MustCompile(`^\s*<USER_REQUEST>\r?\n?`)
	reAgyMeta       = regexp.MustCompile(`<ADDITIONAL_METADATA>(?s:.*?)(?:</ADDITIONAL_METADATA>|$)|<USER_SETTINGS_CHANGE>(?s:.*?)(?:</USER_SETTINGS_CHANGE>|$)`)
	reAgyResultHead = regexp.MustCompile(`^(?:(?:Created|Completed) At: [^\n]*\n)+\n?`)
	reAgyMCP        = regexp.MustCompile(`(?s)^mcp_([^_]+)_(.+)$`)
)

// parseAgy reads Antigravity (agy) steps: a transcript.jsonl / history jsonl
// (one step per line), a JSON array of steps, or a JSON object holding
// "steps"/"messages"/"history". Lines a later line rewound past are dropped.
func parseAgy(data []byte) []Message {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	var rows []any
	switch trimmed[0] {
	case '[':
		if v, ok := decodeJSON(trimmed); ok {
			rows = asSlice(v)
		}
	case '{':
		if v, ok := decodeJSON(trimmed); ok {
			if m := asMap(v); m != nil {
				switch {
				case asSlice(m["steps"]) != nil:
					rows = asSlice(m["steps"])
				case asSlice(m["messages"]) != nil:
					rows = asSlice(m["messages"])
				case asSlice(m["history"]) != nil:
					rows = asSlice(m["history"])
				case m["step_index"] != nil:
					rows = []any{m}
				}
			}
		}
	}
	if rows == nil {
		rows = decodeJSONL(data)
	}
	if len(rows) == 0 {
		return nil
	}

	// Rewind: a later line restarting from an earlier step drops the earlier
	// lines at or after that step.
	keep := make([]bool, len(rows))
	floor := math.Inf(1)
	for i := len(rows) - 1; i >= 0; i-- {
		m := asMap(rows[i])
		if m == nil {
			continue
		}
		if si, ok := num(get(m, "step_index")); ok {
			if si < floor {
				keep[i] = true
				floor = si
			}
		} else {
			keep[i] = true
		}
	}

	st := newParseState("agy")
	var waiting []*toolRef
	for i, row := range rows {
		if !keep[i] {
			continue
		}
		m := asMap(row)
		if m == nil {
			continue
		}
		typ := getStr(m, "type")
		at := getStr(m, "created_at", "timestamp")
		id := fmt.Sprintf("agy:line:%d", i)
		if si, ok := num(get(m, "step_index")); ok {
			id = "agy:" + formatStep(si)
		}
		if typ == "" {
			if role := getStr(m, "role"); role != "" {
				parseAgyRoleRow(st, m, id, at)
			}
			continue
		}
		switch typ {
		case "USER_INPUT":
			text := agyUserText(getStr(m, "content"))
			if text != "" {
				st.add(Message{
					ID:          id,
					Role:        "user",
					AuthorLabel: authorFor("agy", "user"),
					Agent:       "agy",
					CreatedAt:   at,
					Parts:       []Part{{Type: "text", Text: text}},
				})
			}
		case "PLANNER_RESPONSE":
			msg := Message{
				ID:          id,
				Role:        "assistant",
				AuthorLabel: agentDisplay("agy"),
				Agent:       "agy",
				Model:       getStr(m, "model"),
				CreatedAt:   at,
			}
			if thinking := trim(getStr(m, "thinking")); thinking != "" {
				msg.Parts = append(msg.Parts, Part{Type: "thinking", Text: truncate(thinking, 8000)})
			}
			if text := trim(getStr(m, "content")); text != "" {
				msg.Parts = append(msg.Parts, Part{Type: "text", Text: text})
			}
			waiting = nil
			for j, c := range asSlice(get(m, "tool_calls")) {
				if asMap(c) == nil {
					continue
				}
				rawArgs := coalesce(get(c, "args"), get(c, "arguments"))
				name, input := agyTool(getStr(c, "name"), rawArgs)
				callID := fmt.Sprintf("%s:%d", id, j)
				tool := newTool(callID, name, input, at)
				if summary := agySummary(rawArgs); summary != "" {
					tool.Summary = tool.Name + " · " + truncate(trim(summary), 160)
				}
				ref := &toolRef{tool: tool, startedAt: at}
				st.registerTool(callID, tool, at)
				waiting = append(waiting, ref)
				msg.Parts = append(msg.Parts, Part{Type: "tool", Tool: tool})
			}
			if len(msg.Parts) > 0 {
				st.add(msg)
			}
		case "GENERIC":
			if len(waiting) == 0 {
				continue
			}
			ref := waiting[0]
			waiting = waiting[1:]
			text := agyResult(getStr(m, "content"))
			setToolResult(ref.tool, text, getStr(m, "status") == "ERROR", ref.startedAt, at)
		case "ERROR_MESSAGE":
			if msg := getStr(m, "error", "content"); msg != "" {
				st.add(systemMessage("agy", id, at, truncate(msg, 2000)))
			}
		case "CHECKPOINT":
			st.add(systemMessage("agy", id, at, "Context compacted"))
		case "SYSTEM_MESSAGE":
			// not shown as talk
		}
	}
	markStreaming(st.msgs, endsWithNewline(data))
	return st.msgs
}

func formatStep(si float64) string {
	if si == math.Trunc(si) {
		return strconv.FormatInt(int64(si), 10)
	}
	return strconv.FormatFloat(si, 'f', -1, 64)
}

// parseAgyRoleRow handles an OpenAI-ish history row ({role, content}) as a
// fallback for agy history exports that carry no step types.
func parseAgyRoleRow(st *parseState, m any, id, at string) {
	role := getStr(m, "role")
	switch role {
	case "user":
		text := contentText(get(m, "content"))
		if text == "" {
			text = getStr(m, "content")
		}
		if msg, ok := userMessage("agy", id, at, text); ok {
			st.add(msg)
		}
	case "assistant":
		msg := Message{ID: id, Role: "assistant", AuthorLabel: agentDisplay("agy"), Agent: "agy", Model: getStr(m, "model"), CreatedAt: at}
		if text := trim(contentText(get(m, "content"))); text != "" {
			msg.Parts = append(msg.Parts, Part{Type: "text", Text: text})
		}
		if reasoning := trim(getStr(m, "reasoning", "thinking")); reasoning != "" {
			msg.Parts = append(msg.Parts, Part{Type: "thinking", Text: truncate(reasoning, 8000)})
		}
		for j, c := range asSlice(get(m, "tool_calls")) {
			fn := get(c, "function")
			name := getStr(c, "name")
			if name == "" {
				name = getStr(fn, "name")
			}
			rawArgs := coalesce(get(c, "args"), get(c, "arguments"), get(fn, "arguments"))
			if s, ok := rawArgs.(string); ok {
				if v, ok := decodeJSONString(s); ok {
					rawArgs = v
				}
			}
			normName, input := agyTool(name, rawArgs)
			callID := getStr(c, "id")
			if callID == "" {
				callID = fmt.Sprintf("%s:%d", id, j)
			}
			tool := newTool(callID, normName, input, at)
			st.registerTool(callID, tool, at)
			msg.Parts = append(msg.Parts, Part{Type: "tool", Tool: tool})
		}
		if len(msg.Parts) > 0 {
			st.add(msg)
		}
	case "tool":
		callID := getStr(m, "tool_call_id", "toolCallId")
		text := contentText(get(m, "content"))
		if text == "" {
			text = getStr(m, "content")
		}
		st.finishTool(callID, text, truthy(get(m, "is_error")), at)
	case "system":
		if text := trim(contentText(get(m, "content"))); text != "" {
			st.add(systemMessage("agy", id, at, truncate(text, 2000)))
		}
	}
}

// agyUserText extracts what the user typed from agy's <USER_REQUEST> wrapper.
func agyUserText(raw string) string {
	if m := reAgyRequest.FindStringSubmatch(raw); m != nil {
		return trim(m[1])
	}
	t := reAgyRequestTop.ReplaceAllString(raw, "")
	t = reAgyMeta.ReplaceAllString(t, "")
	t = strings.ReplaceAll(t, "</USER_REQUEST>", "")
	return trim(t)
}

// agyResult strips the "Created At / Completed At" header agy puts first.
func agyResult(raw string) string {
	if loc := reAgyResultHead.FindStringIndex(raw); loc != nil {
		raw = raw[loc[1]:]
	}
	return trim(raw)
}

// agyArg decodes one agy argument value (agy writes each as JSON text).
func agyArg(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	if parsed, ok := decodeJSONString(s); ok {
		return parsed
	}
	if strings.HasPrefix(s, `"`) {
		return strings.TrimSuffix(s[1:], `"`)
	}
	return s
}

// agySummary is the one line agy says the call is for (`toolAction`).
func agySummary(args any) string {
	m := asMap(args)
	if m == nil {
		return ""
	}
	if a, ok := agyArg(m["toolAction"]).(string); ok {
		return truncate(trim(a), 160)
	}
	return ""
}

// agyTool normalizes an agy tool call to the Claude Code tool it matches.
func agyTool(name string, rawArgs any) (string, map[string]any) {
	a := map[string]any{}
	summary := ""
	if m := asMap(rawArgs); m != nil {
		for k, v := range m {
			if k == "toolAction" || k == "toolSummary" {
				if k == "toolSummary" {
					summary, _ = agyArg(v).(string)
				}
				continue
			}
			a[k] = agyArg(v)
		}
	}
	av := func(k string) any { return a[k] }
	switch name {
	case "run_command":
		cmd := coalesce(av("CommandLine"), av("command"))
		return "Bash", map[string]any{
			"command":     commandOf(cmd),
			"description": summary,
			"cwd":         av("Cwd"),
		}
	case "view_file", "read_file":
		var limit any
		start, ok1 := num(av("StartLine"))
		end, ok2 := num(av("EndLine"))
		if ok1 && ok2 {
			limit = end - start + 1
		}
		return "Read", map[string]any{
			"file_path": coalesce(av("Path"), av("AbsolutePath"), av("TargetFile"), av("path")),
			"offset":    av("StartLine"),
			"limit":     limit,
		}
	case "write_to_file", "write_file":
		return "Write", map[string]any{
			"file_path": coalesce(av("Path"), av("TargetFile")),
			"content":   coalesce(av("Content"), av("CodeContent")),
		}
	case "replace_file_content", "edit_file":
		file := coalesce(av("Path"), av("TargetFile"))
		if list := asSlice(av("Edits")); list != nil {
			edits := make([]any, len(list))
			for i, c := range list {
				edits[i] = map[string]any{
					"old_string": coalesce(get(c, "Target"), ""),
					"new_string": coalesce(get(c, "Replacement"), ""),
				}
			}
			return "MultiEdit", map[string]any{"file_path": file, "edits": edits}
		}
		return "Edit", map[string]any{
			"file_path":  file,
			"old_string": coalesce(av("Target"), av("TargetContent"), ""),
			"new_string": coalesce(av("Replacement"), av("ReplacementContent"), ""),
		}
	case "multi_replace_file_content":
		chunks := asSlice(av("ReplacementChunks"))
		edits := make([]any, len(chunks))
		for i, c := range chunks {
			edits[i] = map[string]any{
				"old_string": coalesce(get(c, "TargetContent"), ""),
				"new_string": coalesce(get(c, "ReplacementContent"), ""),
			}
		}
		return "MultiEdit", map[string]any{"file_path": av("TargetFile"), "edits": edits}
	case "manage_task":
		switch av("Action") {
		case "kill", "kill_all":
			return "TaskStop", map[string]any{"task_id": av("TaskId")}
		case "status":
			return "TaskOutput", map[string]any{"task_id": av("TaskId")}
		}
		return "manage_task", map[string]any{"action": av("Action"), "task_id": av("TaskId")}
	case "send_message":
		return "SendMessage", map[string]any{"to": av("Recipient"), "message": av("Message")}
	case "call_mcp_tool":
		args := asMap(av("Arguments"))
		if args == nil {
			args = map[string]any{}
		}
		server, _ := av("ServerName").(string)
		tool, _ := av("ToolName").(string)
		if server != "" && tool != "" {
			return "mcp__" + server + "__" + tool, args
		}
		return name, a
	case "search_web":
		return "WebSearch", map[string]any{"query": coalesce(av("query"), av("Query"))}
	case "read_url_content":
		return "WebFetch", map[string]any{"url": coalesce(av("Url"), av("url"))}
	case "grep_search":
		return "Grep", map[string]any{"pattern": coalesce(av("Query"), av("query")), "path": coalesce(av("SearchPath"), av("SearchDirectory"))}
	case "find_by_name":
		return "Glob", map[string]any{"pattern": av("Pattern"), "path": av("SearchDirectory")}
	case "ask_question":
		questions := []any{}
		for _, q := range asSlice(av("questions")) {
			text, ok := get(q, "question").(string)
			if !ok || asMap(q) == nil {
				continue
			}
			opts := asSlice(get(q, "options"))
			options := make([]any, len(opts))
			for i, o := range opts {
				label, isStr := o.(string)
				if !isStr {
					label = str(coalesce(get(o, "label"), ""))
				}
				options[i] = map[string]any{"label": label}
			}
			questions = append(questions, map[string]any{
				"question":    text,
				"options":     options,
				"multiSelect": truthy(get(q, "is_multi_select")),
			})
		}
		return "ask_user_question", map[string]any{"questions": questions}
	}
	if m := reAgyMCP.FindStringSubmatch(name); m != nil && !strings.HasPrefix(name, "mcp__") {
		return "mcp__" + m[1] + "__" + m[2], a
	}
	if name == "" {
		name = "tool"
	}
	return name, a
}

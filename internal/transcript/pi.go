package transcript

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reHashlineHead = regexp.MustCompile(`^\[([^\]\n]+?)#[0-9A-Za-z]+\]`)
	reOmpPatchOpen = regexp.MustCompile(`(?:^|\n)@@:open[ \t]+([^\r\n]+)`)
	reOmpDiffLine  = regexp.MustCompile(`^([ +-])\s*(\d+)\|(.*)$`)
)

// parsePi reads a Pi (or omp) session file (.jsonl): a message line per
// user, assistant and tool-result message, tool calls inside the assistant's
// content.
func parsePi(data []byte) []Message {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	st := newParseState("pi")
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
		id := getStr(e, "id")
		if id == "" {
			id = hashID("pi", line)
		}
		at := getStr(e, "timestamp")
		switch getStr(e, "type") {
		case "model_change":
			if m := getStr(e, "modelId", "model"); m != "" {
				model = m
			}
			continue
		case "compaction":
			st.add(systemMessage("pi", id, at, "Context compacted"))
			continue
		case "custom_message":
			if truthy(get(e, "display")) {
				if m, ok := userMessage("pi", id, at, contentText(get(e, "content"))); ok {
					st.add(m)
				}
			}
			continue
		case "message":
		default:
			continue
		}
		m := get(e, "message")
		if asMap(m) == nil {
			continue
		}
		if at == "" {
			if ts, ok := num(get(m, "timestamp")); ok && ts > 0 {
				at = time.UnixMilli(int64(ts)).UTC().Format(time.RFC3339Nano)
			}
		}
		switch getStr(m, "role") {
		case "user":
			if msg, ok := userMessage("pi", id, at, contentText(get(m, "content"))); ok {
				st.add(msg)
			}
		case "assistant":
			parsePiAssistant(st, e, m, id, at, &model)
		case "toolResult":
			parsePiToolResult(st, m, at)
		case "bashExecution":
			parsePiBashExecution(st, m, id, at)
		case "compactionSummary":
			st.add(systemMessage("pi", id, at, "Context compacted"))
		}
	}
	markStreaming(st.msgs, endsWithNewline(data))
	return st.msgs
}

func parsePiAssistant(st *parseState, e, m any, id, at string, model *string) {
	base := piMessageID(id, m)
	if mm := getStr(m, "model"); mm != "" {
		*model = mm
	}
	msg := Message{
		ID:          base,
		Role:        "assistant",
		AuthorLabel: agentDisplay("pi"),
		Agent:       "pi",
		Model:       *model,
		CreatedAt:   at,
	}
	if u := get(m, "usage"); u != nil {
		msg.Usage = usageMap(
			int64Of(get(u, "input")),
			int64Of(get(u, "output")),
			int64Of(get(u, "cacheRead")),
			int64Of(get(u, "cacheWrite")),
		)
		if cost := get(u, "cost"); cost != nil {
			switch c := cost.(type) {
			case float64:
				msg.CostUSD = c
			default:
				if f, ok := num(get(cost, "total")); ok {
					msg.CostUSD = f
				} else {
					in, _ := num(get(cost, "input"))
					out, _ := num(get(cost, "output"))
					cr, _ := num(get(cost, "cacheRead"))
					cw, _ := num(get(cost, "cacheWrite"))
					msg.CostUSD = in + out + cr + cw
				}
			}
		}
	}
	for i, b := range asSlice(get(m, "content")) {
		if asMap(b) == nil {
			continue
		}
		switch str(get(b, "type")) {
		case "text":
			if text := trim(str(get(b, "text"))); text != "" {
				msg.Parts = append(msg.Parts, Part{Type: "text", Text: text})
			}
		case "thinking":
			if truthy(get(b, "redacted")) {
				continue
			}
			if text := trim(str(get(b, "thinking"))); text != "" {
				msg.Parts = append(msg.Parts, Part{Type: "thinking", Text: truncate(text, 8000)})
			}
		case "toolCall":
			name, input := piTool(getStr(b, "name"), get(b, "arguments"))
			callID := getStr(b, "id")
			if callID == "" {
				callID = fmt.Sprintf("%s:tool:%d", base, i)
			}
			tool := newTool(callID, name, input, at)
			st.registerTool(callID, tool, at)
			msg.Parts = append(msg.Parts, Part{Type: "tool", Tool: tool})
		}
	}
	if len(msg.Parts) > 0 {
		st.add(msg)
	}
	switch getStr(m, "stopReason") {
	case "error":
		if errMsg := getStr(m, "errorMessage"); errMsg != "" {
			st.add(systemMessage("pi", base+":error", at, truncate(errMsg, 2000)))
		}
	case "aborted":
		st.add(systemMessage("pi", base+":aborted", at, "Interrupted"))
	}
}

func parsePiToolResult(st *parseState, m any, at string) {
	callID := getStr(m, "toolCallId")
	text := contentText(get(m, "content"))
	details := get(m, "details")
	isErr := truthy(get(m, "isError"))
	if ref := st.tools[callID]; ref != nil && ref.tool != nil {
		if next := piResultInput(ref.tool.Name, ref.tool.Input, details); next != nil {
			if nm := asMap(next); nm != nil {
				if _, hasEdits := nm["edits"]; hasEdits && ref.tool.Name == "Edit" {
					ref.tool.Name = "MultiEdit"
				}
			}
			ref.tool.Input = trimInput(next)
			finalizeTool(ref.tool)
		}
		if ref.tool.Name == "Read" && truthy(get(details, "rowPrefixes")) {
			if shown := getStr(get(details, "displayContent"), "text"); shown != "" {
				text = shown
			}
		}
	}
	st.finishTool(callID, text, isErr, at)
}

func parsePiBashExecution(st *parseState, m any, id, at string) {
	command := getStr(m, "command")
	output := getStr(m, "output")
	isErr := false
	if ec := get(m, "exitCode"); ec != nil && int64Of(ec) != 0 {
		isErr = true
	} else if truthy(get(m, "cancelled")) {
		isErr = true
	}
	tool := newTool(id, "Bash", map[string]any{"command": command}, at)
	setToolResult(tool, output, isErr, at, at)
	st.add(Message{
		ID:          id,
		Role:        "assistant",
		AuthorLabel: agentDisplay("pi"),
		Agent:       "pi",
		CreatedAt:   at,
		Parts:       []Part{{Type: "tool", Tool: tool}},
	})
}

// piMessageID names an assistant message by its start time when it has one,
// so a live update replaces the finished message under the same ID.
func piMessageID(lineID string, m any) string {
	if ts, ok := num(get(m, "timestamp")); ok && ts > 0 && ts == math.Trunc(ts) && ts <= 1<<53-1 {
		return "pi:" + strconv.FormatInt(int64(ts), 10)
	}
	return lineID
}

// piTool normalizes a Pi tool call to the Claude Code tool it matches.
func piTool(name string, args any) (string, any) {
	a := asMap(args)
	if a == nil {
		a = map[string]any{}
	}
	g := func(k string) any { return a[k] }
	editEntry := func(e any) map[string]any {
		return map[string]any{
			"old_string": coalesce(get(e, "oldText"), get(e, "old_string"), ""),
			"new_string": coalesce(get(e, "newText"), get(e, "new_string"), ""),
		}
	}
	switch name {
	case "bash":
		out := map[string]any{"command": g("command"), "timeout": g("timeout")}
		if intent := getStr(a, "i"); intent != "" {
			out["description"] = intent
		}
		return "Bash", out
	case "read":
		if p := getStr(a, "path"); p != "" && reHTTPURL.MatchString(p) {
			return "WebFetch", map[string]any{"url": p}
		}
		return "Read", map[string]any{"file_path": g("path"), "offset": g("offset"), "limit": g("limit")}
	case "write":
		return "Write", map[string]any{"file_path": g("path"), "content": g("content")}
	case "edit":
		if script, ok := a["input"].(string); ok && !truthy(a["path"]) && !truthy(a["edits"]) {
			file := ""
			if mm := reHashlineHead.FindStringSubmatch(script); mm != nil {
				file = mm[1]
			} else if mm := reOmpPatchOpen.FindStringSubmatch(script); mm != nil {
				file = trim(mm[1])
			}
			return "Edit", map[string]any{"file_path": file, "old_string": "", "new_string": ""}
		}
		var edits []any
		if list := asSlice(a["edits"]); list != nil {
			for _, e := range list {
				edits = append(edits, editEntry(e))
			}
		} else {
			edits = []any{editEntry(a)}
		}
		if len(edits) == 1 {
			e := edits[0].(map[string]any)
			return "Edit", map[string]any{"file_path": g("path"), "old_string": e["old_string"], "new_string": e["new_string"]}
		}
		return "MultiEdit", map[string]any{"file_path": g("path"), "edits": edits}
	case "grep":
		return "Grep", map[string]any{"pattern": g("pattern"), "path": g("path"), "glob": g("glob")}
	case "find":
		return "Glob", map[string]any{"pattern": coalesce(g("pattern"), g("query")), "path": g("path")}
	case "glob":
		var path any
		if truthy(a["pattern"]) {
			path = g("path")
		}
		return "Glob", map[string]any{"pattern": coalesce(g("pattern"), g("path")), "path": path}
	case "todo":
		todos := []any{}
		for _, x := range asSlice(a["items"]) {
			if c, ok := x.(string); ok {
				todos = append(todos, map[string]any{"content": c, "status": "pending"})
			}
		}
		for _, ph := range asSlice(a["list"]) {
			for _, x := range asSlice(get(ph, "items")) {
				if c, ok := x.(string); ok {
					todos = append(todos, map[string]any{"content": c, "status": "pending"})
				}
			}
		}
		return "TodoWrite", map[string]any{"todos": todos}
	case "web_search":
		return "WebSearch", map[string]any{"query": g("query")}
	case "ask":
		if s, ok := args.(string); ok {
			return "ask_user_question", map[string]any{"questions": []any{map[string]any{"question": s, "options": []any{}}}}
		}
		if qs := asSlice(a["questions"]); qs != nil {
			return "ask_user_question", map[string]any{"questions": qs}
		}
		return "ask_user_question", map[string]any{"questions": []any{}}
	}
	if name == "" {
		name = "tool"
	}
	return name, a
}

// piResultInput completes a tool's input from its result details (omp's
// hashline/patch edits, todo list, ask answers).
func piResultInput(name string, input any, details any) any {
	d := asMap(details)
	if d == nil {
		return nil
	}
	in := asMap(input)
	rest := func(out map[string]any) map[string]any {
		if in != nil {
			for k, v := range in {
				if _, ok := out[k]; !ok {
					out[k] = v
				}
			}
		}
		return out
	}
	if name == "Edit" && !truthy(get(in, "old_string")) && !truthy(get(in, "new_string")) {
		if oldText, ok1 := d["oldText"].(string); ok1 {
			if newText, ok2 := d["newText"].(string); ok2 {
				file := getStr(d, "path")
				if file == "" && in != nil {
					file = getStr(in, "file_path")
				}
				var fp any
				if file != "" {
					fp = file
				}
				return rest(map[string]any{"file_path": fp, "old_string": oldText, "new_string": newText})
			}
		}
		if perFile := asSlice(d["perFileResults"]); len(perFile) > 0 {
			type entry struct{ fp, old, new string }
			var entries []entry
			fallback := getStr(in, "file_path")
			for _, pf := range perFile {
				if asMap(pf) == nil {
					continue
				}
				fp := getStr(pf, "path")
				if fp == "" {
					fp = fallback
				}
				if oldT, ok1 := get(pf, "oldText").(string); ok1 {
					if newT, ok2 := get(pf, "newText").(string); ok2 {
						entries = append(entries, entry{fp, oldT, newT})
						continue
					}
				}
				if diff := getStr(pf, "diff"); diff != "" {
					for _, h := range parseOmpDiff(diff) {
						entries = append(entries, entry{fp, h.old, h.new})
					}
				}
			}
			if len(entries) == 1 {
				var fp any
				if entries[0].fp != "" {
					fp = entries[0].fp
				} else if in != nil {
					fp = in["file_path"]
				}
				return rest(map[string]any{"file_path": fp, "old_string": entries[0].old, "new_string": entries[0].new})
			}
			if len(entries) > 1 {
				distinct := map[string]bool{}
				var firstPath any
				for _, e := range entries {
					if e.fp != "" {
						distinct[e.fp] = true
						if firstPath == nil {
							firstPath = e.fp
						}
					}
				}
				if firstPath == nil && in != nil {
					firstPath = in["file_path"]
				}
				edits := make([]any, 0, len(entries))
				for _, e := range entries {
					if len(distinct) > 1 {
						edits = append(edits, map[string]any{"file_path": e.fp, "old_string": e.old, "new_string": e.new})
					} else {
						edits = append(edits, map[string]any{"old_string": e.old, "new_string": e.new})
					}
				}
				return map[string]any{"file_path": firstPath, "edits": edits}
			}
		}
		if diff := getStr(d, "diff"); diff != "" {
			hunks := parseOmpDiff(diff)
			fp := getStr(d, "path")
			if fp == "" && in != nil {
				fp = getStr(in, "file_path")
			}
			var fpAny any
			if fp != "" {
				fpAny = fp
			}
			if len(hunks) == 1 {
				return rest(map[string]any{"file_path": fpAny, "old_string": hunks[0].old, "new_string": hunks[0].new})
			}
			if len(hunks) > 1 {
				edits := make([]any, 0, len(hunks))
				for _, h := range hunks {
					edits = append(edits, map[string]any{"old_string": h.old, "new_string": h.new})
				}
				return map[string]any{"file_path": fpAny, "edits": edits}
			}
			if fp != "" && !truthy(get(in, "file_path")) {
				return rest(map[string]any{"file_path": fp})
			}
		}
	}
	if name == "TodoWrite" {
		if phases := asSlice(d["phases"]); phases != nil {
			todos := []any{}
			for _, ph := range phases {
				for _, t := range asSlice(get(ph, "tasks")) {
					c, ok := get(t, "content").(string)
					if !ok {
						continue
					}
					status := "pending"
					if st := getStr(t, "status"); st == "completed" || st == "in_progress" {
						status = st
					}
					todos = append(todos, map[string]any{"content": c, "status": status})
				}
			}
			out := map[string]any{"todos": todos}
			if in != nil {
				for k, v := range in {
					out[k] = v
				}
				out["todos"] = todos
			}
			return out
		}
	}
	if name == "ask_user_question" {
		if answers := asSlice(d["answers"]); len(answers) > 0 {
			if len(asSlice(get(in, "questions"))) == 0 {
				qs := []any{}
				for _, a := range answers {
					if q := getStr(a, "question"); trim(q) != "" {
						qs = append(qs, map[string]any{"question": q, "options": []any{}, "multiSelect": false})
					}
				}
				if len(qs) > 0 {
					out := map[string]any{"questions": qs}
					if in != nil {
						for k, v := range in {
							out[k] = v
						}
						out["questions"] = qs
					}
					return out
				}
			}
		}
	}
	if p := getStr(d, "path"); p != "" && getStr(in, "file_path") == "" {
		return rest(map[string]any{"file_path": p})
	}
	return nil
}

type ompDiffHunk struct{ old, new string }

func parseOmpDiff(diff string) []ompDiffHunk {
	var hunks []ompDiffHunk
	var oldLines, newLines []string
	changed := false
	lastOldLine := 0
	flush := func() {
		if changed {
			hunks = append(hunks, ompDiffHunk{old: strings.Join(oldLines, "\n"), new: strings.Join(newLines, "\n")})
		}
		oldLines, newLines, changed, lastOldLine = nil, nil, false, 0
	}
	for _, raw := range strings.Split(diff, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		m := reOmpDiffLine.FindStringSubmatch(line)
		if m == nil {
			flush()
			continue
		}
		op := m[1]
		n, _ := strconv.Atoi(m[2])
		body := m[3]
		if op == " " && lastOldLine > 0 && n > lastOldLine+1 {
			flush()
		}
		switch op {
		case " ":
			oldLines = append(oldLines, body)
			newLines = append(newLines, body)
			lastOldLine = n
		case "-":
			oldLines = append(oldLines, body)
			changed = true
			lastOldLine = n
		default:
			newLines = append(newLines, body)
			changed = true
		}
	}
	flush()
	return hunks
}

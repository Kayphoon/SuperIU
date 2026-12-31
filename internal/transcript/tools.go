package transcript

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---- generic JSON helpers -------------------------------------------------

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asSlice(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}

func get(v any, key string) any {
	if m := asMap(v); m != nil {
		return m[key]
	}
	return nil
}

func getPath(v any, keys ...string) any {
	for _, k := range keys {
		if x := get(v, k); x != nil {
			return x
		}
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func getStr(v any, keys ...string) string {
	for _, k := range keys {
		if s := str(get(v, k)); s != "" {
			return s
		}
	}
	return ""
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

func int64Of(v any) int64 {
	if f, ok := num(v); ok {
		return int64(f)
	}
	if s := str(v); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case json.Number:
		return x.String() != "" && x.String() != "0"
	}
	return true
}

// decodeJSON decodes one JSON value leniently (trailing bad bytes are
// tolerated only when the value itself parsed).
func decodeJSON(b []byte) (any, bool) {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, false
	}
	return v, true
}

func decodeJSONString(s string) (any, bool) {
	return decodeJSON([]byte(s))
}

// decodeJSONL splits data into non-empty lines and decodes each one,
// silently skipping lines that are not valid JSON.
func decodeJSONL(data []byte) []any {
	var out []any
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}
		if v, ok := decodeJSON([]byte(line)); ok {
			out = append(out, v)
		}
	}
	return out
}

// ---- text helpers ---------------------------------------------------------

var (
	reANSI           = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]|\x1b[=>78]`)
	reSystemReminder = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	reCodexCitation  = regexp.MustCompile(`(?s)<oai-mem-citation>.*?</oai-mem-citation>`)
	reCommandName    = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	reCommandArgs    = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	reTaskSummary    = regexp.MustCompile(`(?s)<task-notification>.*?<summary>(.*?)</summary>`)
	reLeadingTag     = regexp.MustCompile(`^\s*<([a-z][a-z0-9_-]*)[\s>]`)
	reAnyTag         = regexp.MustCompile(`^\s*<([a-z][a-z0-9-]*)>`)
	reShell          = regexp.MustCompile(`(^|/)(ba|z)?sh$`)
	reHTTPURL        = regexp.MustCompile(`(?i)^https?://`)
)

func stripANSI(s string) string { return reANSI.ReplaceAllString(s, "") }

func stripReminders(s string) string { return reSystemReminder.ReplaceAllString(s, "") }

func stripCodexCitations(s string) string { return reCodexCitation.ReplaceAllString(s, "") }

func trim(s string) string { return strings.TrimSpace(s) }

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// truncate cuts s to n UTF-16 units without splitting a surrogate pair,
// appending "\n…" when it cut.
func truncate(s string, n int) string {
	if n <= 0 {
		return s
	}
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > n {
			return s[:i] + "\n…"
		}
		units += w
	}
	return s
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func unescapeXML(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", "'")
	return strings.ReplaceAll(s, "&amp;", "&")
}

func isMachineMessage(text string) bool {
	m := reLeadingTag.FindStringSubmatch(text)
	return m != nil && m[1] != "pasted_content" && strings.Contains(text, "</"+m[1]+">")
}

// blocksOf turns a message content string into one text block, or returns
// the block array as it is.
func blocksOf(content any) []any {
	switch x := content.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": x}}
	case []any:
		return x
	}
	return nil
}

func contentText(content any) string {
	switch x := content.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, b := range x {
			switch str(get(b, "type")) {
			case "text", "input_text", "output_text":
				if t := str(get(b, "text")); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// ---- time helpers ---------------------------------------------------------

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999",
}

func parseTime(s string) (time.Time, bool) {
	s = trim(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func durationMs(start, end string) int64 {
	a, ok1 := parseTime(start)
	b, ok2 := parseTime(end)
	if !ok1 || !ok2 {
		return 0
	}
	d := b.Sub(a)
	if d <= 0 {
		return 0
	}
	return d.Milliseconds()
}

// ---- agent metadata -------------------------------------------------------

func normalizeKind(kind string) string {
	switch strings.ToLower(trim(kind)) {
	case "claude", "claude-code", "claude_code", "claudecode":
		return "claude"
	case "codex", "codex-cli":
		return "codex"
	case "pi", "omp", "pi-coding-agent":
		return "pi"
	case "agy", "antigravity", "antigravity-cli", "gemini":
		return "agy"
	}
	return strings.ToLower(trim(kind))
}

func agentDisplay(agent string) string {
	switch normalizeKind(agent) {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "pi":
		return "Pi"
	case "agy":
		return "agy"
	}
	return agent
}

func authorFor(agent, role string) string {
	switch role {
	case "user":
		return "User"
	case "system":
		return "System"
	default:
		return agentDisplay(agent)
	}
}

// ---- tool normalization ---------------------------------------------------

func newTool(id, name string, input any, createdAt string) *ToolInfo {
	t := &ToolInfo{
		ID:     id,
		Name:   name,
		Input:  trimInput(input),
		Status: StatusRunning,
	}
	if t.Name == "" {
		t.Name = "tool"
	}
	finalizeTool(t)
	return t
}

func trimInput(input any) any {
	if input == nil {
		return nil
	}
	if m, ok := input.(map[string]any); ok {
		return trimValue(m, 0)
	}
	if a, ok := input.([]any); ok {
		out := make([]any, 0, len(a))
		for _, v := range a {
			out = append(out, trimValue(v, 0))
		}
		return out
	}
	return input
}

func trimValue(v any, depth int) any {
	switch x := v.(type) {
	case string:
		return truncate(x, 4000)
	case []any:
		if depth > 3 {
			return "…"
		}
		if len(x) > 50 {
			x = x[:50]
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = trimValue(e, depth+1)
		}
		return out
	case map[string]any:
		if depth > 3 {
			return "…"
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = trimValue(e, depth+1)
		}
		return out
	}
	return v
}

// ToolSummary returns the one-line summary shown for a tool call in Alma's
// style, e.g. "Bash · npm test" or
// "Edit · internal/server/brief.go (+12 -3)".
func ToolSummary(name string, input any) string {
	detail := toolDetail(name, input)
	filePath, adds, dels := fileDiffOf(name, input)
	if detail == "" {
		detail = filePath
	}
	if detail != "" && (adds > 0 || dels > 0) && isEditTool(name) {
		detail += fmt.Sprintf(" (+%d -%d)", adds, dels)
	}
	if detail == "" {
		return name
	}
	return name + " · " + detail
}

func isEditTool(name string) bool {
	switch name {
	case "Edit", "MultiEdit", "Write", "NotebookEdit", "apply_patch":
		return true
	}
	return false
}

// toolDetail is Alma's toolSummary without the tool name prefix and without
// the diff suffix.
func toolDetail(name string, input any) string {
	s := ""
	strField := func(k string) string { return str(get(input, k)) }
	switch name {
	case "Bash":
		s = strField("description")
		if s == "" {
			s = strField("command")
		}
	case "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		s = strField("file_path")
		if s == "" {
			s = strField("notebook_path")
		}
	case "Grep", "Glob":
		s = strField("pattern")
	case "WebFetch":
		s = strField("url")
	case "WebSearch":
		s = strField("query")
	case "Agent", "Task":
		s = strField("description")
	case "Skill":
		s = strField("skill")
	case "TodoWrite", "todo_write", "todowrite", "update_plan", "update_steps":
		s = planSummary(coalesce(get(input, "todos"), get(input, "plan"), get(input, "steps")))
	case "AskUserQuestion", "ask_user_question":
		if list := asSlice(get(input, "questions")); len(list) > 0 {
			s = str(get(list[0], "question"))
		}
	case "TaskStop", "TaskOutput", "KillShell", "BashOutput":
		s = strField("task_id")
		if s == "" {
			s = strField("shell_id")
		}
		if s == "" {
			s = strField("bash_id")
		}
		if i := strings.LastIndexByte(s, '/'); i >= 0 {
			s = s[i+1:]
		}
	case "SendMessage":
		s = strField("summary")
		if s == "" {
			s = strField("message")
		}
	case "invoke_subagent":
		s = strField("Role")
		if s == "" {
			s = strField("Prompt")
		}
	case "schedule":
		s = strField("Prompt")
	case "apply_patch":
		file, _, _ := fileDiffOf(name, input)
		s = file
	default:
		for _, k := range []string{"description", "title", "command", "query", "url", "path", "file_path", "pattern", "name", "prompt", "message", "question", "action", "i"} {
			if s = strField(k); s != "" {
				break
			}
		}
		if s == "" {
			s = scriptArg(strField("input"))
		}
	}
	return truncate(collapse(s), 160)
}

func planSummary(v any) string {
	list := asSlice(v)
	if len(list) == 0 {
		return ""
	}
	done := 0
	for _, t := range list {
		text := ""
		for _, k := range []string{"content", "step", "title"} {
			if x := str(get(t, k)); trim(x) != "" {
				text = x
				break
			}
		}
		if str(get(t, "status")) == "in_progress" && text != "" {
			return text
		}
		if str(get(t, "status")) == "completed" {
			done++
		}
	}
	return strconv.Itoa(done) + "/" + strconv.Itoa(len(list))
}

var reScriptArg = regexp.MustCompile(`\b(?:prompt|query|description|url|path)[ \t]*:[ \t]*(?:"((?:[^"\\\n\r]|\\[^\n\r])*)"|'([^'\\\n\r]*)'|` + "`" + `([^` + "`" + `\\$]*)` + "`" + `)`)

func scriptArg(code string) string {
	if code == "" {
		return ""
	}
	m := reScriptArg.FindStringSubmatchIndex(code)
	if m == nil {
		return ""
	}
	if m[2] < 0 {
		if m[4] >= 0 {
			return code[m[4]:m[5]]
		}
		return code[m[6]:m[7]]
	}
	m1 := code[m[2]:m[3]]
	if v, ok := decodeJSONString(`"` + m1 + `"`); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return m1
}

func coalesce(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

// argsPreview is a short, single-line preview of a tool call's input.
func argsPreview(name string, input any) string {
	var s string
	switch name {
	case "Bash":
		s = getStr(input, "command")
	case "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		s = getStr(input, "file_path", "notebook_path", "path")
	case "Grep", "Glob":
		s = getStr(input, "pattern")
	case "WebFetch":
		s = getStr(input, "url")
	case "WebSearch":
		s = getStr(input, "query")
	case "apply_patch":
		s = getStr(input, "patch")
	}
	if s == "" && input != nil {
		if b, err := json.Marshal(input); err == nil {
			s = string(b)
		}
	}
	return truncate(collapse(s), 240)
}

func filePathOf(input any) string {
	p := getStr(input, "file_path", "notebook_path", "filePath", "path", "TargetFile")
	if p != "" {
		return p
	}
	if patch := getStr(input, "patch"); patch != "" {
		if f := patchFirstFile(patch); f != "" {
			return f
		}
	}
	return ""
}

var rePatchFile = regexp.MustCompile(`(?m)^\*\*\* (?:Update|Add|Delete) File: (.+)$`)

func patchFirstFile(patch string) string {
	if m := rePatchFile.FindStringSubmatch(patch); m != nil {
		return trim(m[1])
	}
	return ""
}

// patchDiffCounts counts +/- lines in a Codex apply_patch body.
func patchDiffCounts(patch string) (adds, dels int) {
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			adds++
		case strings.HasPrefix(line, "-"):
			dels++
		}
	}
	return adds, dels
}

// fileDiffOf returns the tool's target file and computed diff line counts.
func fileDiffOf(name string, input any) (filePath string, adds, dels int) {
	filePath = filePathOf(input)
	switch name {
	case "Edit":
		a, d := lineDiffCounts(getStr(input, "old_string"), getStr(input, "new_string"))
		return filePath, a, d
	case "MultiEdit":
		for _, e := range asSlice(get(input, "edits")) {
			a, d := lineDiffCounts(getStr(e, "old_string"), getStr(e, "new_string"))
			adds += a
			dels += d
		}
		return filePath, adds, dels
	case "Write":
		return filePath, countLines(getStr(input, "content")), 0
	case "apply_patch":
		a, d := patchDiffCounts(getStr(input, "patch"))
		return filePath, a, d
	}
	return filePath, 0, 0
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Count(s, "\n") + 1
}

// lineDiffCounts returns added and deleted line counts between two texts
// using an LCS diff; large inputs fall back to counting each side.
func lineDiffCounts(oldText, newText string) (adds, dels int) {
	if oldText == newText {
		return 0, 0
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		s = strings.TrimSuffix(s, "\n")
		return strings.Split(s, "\n")
	}
	oldLines, newLines := split(oldText), split(newText)
	if len(oldLines) == 0 {
		return len(newLines), 0
	}
	if len(newLines) == 0 {
		return 0, len(oldLines)
	}
	if len(oldLines)*len(newLines) > 4_000_000 {
		return len(newLines), len(oldLines)
	}
	prev := make([]int, len(newLines)+1)
	cur := make([]int, len(newLines)+1)
	for i := 1; i <= len(oldLines); i++ {
		for j := 1; j <= len(newLines); j++ {
			if oldLines[i-1] == newLines[j-1] {
				cur[j] = prev[j-1] + 1
			} else if prev[j] >= cur[j-1] {
				cur[j] = prev[j]
			} else {
				cur[j] = cur[j-1]
			}
		}
		prev, cur = cur, prev
		for j := range cur {
			cur[j] = 0
		}
	}
	lcs := prev[len(newLines)]
	return len(newLines) - lcs, len(oldLines) - lcs
}

// finalizeTool recomputes a tool's summary, preview, file path and diff
// counts from its current name and input.
func finalizeTool(t *ToolInfo) {
	if t == nil {
		return
	}
	filePath, adds, dels := fileDiffOf(t.Name, t.Input)
	t.FilePath = filePath
	t.Additions = adds
	t.Deletions = dels
	t.Summary = ToolSummary(t.Name, t.Input)
	t.ArgsPreview = argsPreview(t.Name, t.Input)
}

// setToolResult writes a call's result, status and duration.
func setToolResult(t *ToolInfo, text string, isError bool, startTime, endTime string) {
	if t == nil {
		return
	}
	t.Result = truncate(stripANSI(text), 6000)
	if isError {
		t.Status = StatusError
	} else {
		t.Status = StatusDone
	}
	if t.DurationMs == 0 && startTime != "" && endTime != "" {
		t.DurationMs = durationMs(startTime, endTime)
	}
}

package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"regexp"
	"strings"
)

// Page is a part of a conversation. Pass Next as after to get only what is
// new. Reset means that these messages replace everything shown before. More
// means that the record starts earlier than this page.
type Page struct {
	Messages    []Message
	Next        string
	Reset, More bool
}

const (
	firstPage = 16 << 20
	maxRow    = 32 << 20
	maxInput  = 6000
	maxResult = 12000
)

// mark names a place in a record together with the bytes before it, so that a
// rewritten record is noticed.
func mark(f *os.File, id string, offset int64) (string, error) {
	n := min(offset, 256)
	b := make([]byte, n)
	if _, err := f.ReadAt(b, offset-n); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	h := fnv.New64a()
	h.Write(b)
	return fmt.Sprintf("%s:%d:%x", id, offset, h.Sum64()), nil
}

// readPage parses the complete lines of a record after a mark.
func readPage(agent string, s source, after string) (Page, error) {
	f, err := os.Open(s.file)
	if err != nil {
		return Page{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return Page{}, errRecord
	}
	page := Page{Reset: true}
	var start int64
	// agy steps back by writing earlier step numbers again, which can remove
	// messages that were already shown. Its records are read whole.
	if after != "" && agent != "agy" {
		var offset int64
		if i := strings.IndexByte(after, ':'); i > 0 && after[:i] == s.id {
			fmt.Sscanf(after[i+1:], "%d:", &offset)
		}
		if now, err := mark(f, s.id, offset); err == nil && offset > 0 && offset <= st.Size() && now == after {
			start, page.Reset = offset, false
		}
	}
	if page.Reset && st.Size() > firstPage && agent != "agy" {
		start, page.More = st.Size()-firstPage, true
		// Begin at a whole line.
		b := make([]byte, maxRow)
		n, err := f.ReadAt(b, start)
		i := bytes.IndexByte(b[:n], '\n')
		if err != nil && !errors.Is(err, io.EOF) || i < 0 {
			return Page{}, errRecord
		}
		start += int64(i) + 1
	}
	in := bufio.NewReaderSize(io.NewSectionReader(f, start, st.Size()-start), 256<<10)
	end := start
	var rows []object
	var at []int64
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			break // The last line is still being written.
		}
		row, bad := decode(line)
		if bad == nil && row != nil {
			rows, at = append(rows, row), append(at, end)
		}
		end += int64(len(line))
	}
	if agent == "agy" {
		rows, at = agyKept(rows, at)
	}
	for i, row := range rows {
		for j, m := range rowMessages(agent, row) {
			m.ID = fmt.Sprintf("%s:%d:%d", s.id, at[i], j)
			page.Messages = append(page.Messages, m)
		}
	}
	page.Next, err = mark(f, s.id, end)
	return page, err
}

// agyKept drops steps that a later line started again from.
func agyKept(rows []object, at []int64) ([]object, []int64) {
	floor := -1.0
	var keep []object
	var kept []int64
	for i := len(rows) - 1; i >= 0; i-- {
		step, ok := rows[i]["step_index"].(float64)
		if ok && floor >= 0 && step >= floor {
			continue
		}
		if ok {
			floor = step
		}
		keep, kept = append(keep, rows[i]), append(kept, at[i])
	}
	for i, j := 0, len(keep)-1; i < j; i, j = i+1, j-1 {
		keep[i], keep[j], kept[i], kept[j] = keep[j], keep[i], kept[j], kept[i]
	}
	return keep, kept
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + fmt.Sprintf("\n…（省略 %d 字）", len(r)-n)
	}
	return s
}

func call(name string, input object, raw string) Message {
	if name == "exec" {
		if m := cellCommand.FindStringSubmatch(raw); m != nil {
			var cmd string
			if json.Unmarshal([]byte(`"`+m[1]+`"`), &cmd) == nil {
				input = object{"command": cmd}
			}
		}
	}
	if raw == "" && len(input) > 0 {
		b, _ := json.MarshalIndent(input, "", "  ")
		raw = string(b)
	}
	return Message{Role: "tool", Kind: toolKind(name), Title: stepText(name, input), Text: cut(raw, maxInput)}
}

func outcome(content any, failed bool) Message {
	text := ""
	switch v := content.(type) {
	case string:
		text = v
	case []any:
		var parts []string
		for _, b := range objects(v) {
			parts = append(parts, b.str("text"))
		}
		text = strings.Join(parts, "\n")
	case map[string]any:
		if text = object(v).str("content", "output"); text == "" {
			b, _ := json.Marshal(v)
			text = string(b)
		}
	}
	return Message{Role: "tool", Kind: "result", Text: cut(strings.TrimSpace(text), maxResult), Failed: failed}
}

var (
	// Codex's code mode runs commands from a JavaScript cell.
	cellCommand = regexp.MustCompile(`\bcmd:\s*"((?:[^"\\]|\\.)*)"`)
	agyRequest  = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	agyMeta     = regexp.MustCompile(`(?s)<(?:ADDITIONAL_METADATA|USER_SETTINGS_CHANGE)>.*?(?:</(?:ADDITIONAL_METADATA|USER_SETTINGS_CHANGE)>|$)`)
	agyHead     = regexp.MustCompile(`^(?:(?:Created|Completed) At: [^\n]*\n)+\n?`)
)

// rowMessages is what one line of a record adds to the conversation. Only
// documented text is taken: no encrypted reasoning, images or metadata.
func rowMessages(agent string, row object) []Message {
	var out []Message
	at := stamp(row)
	add := func(m Message) {
		if m.Role != "tool" && strings.TrimSpace(m.Text) == "" {
			return
		}
		m.At = at
		out = append(out, m)
	}
	say := func(role, text string) { add(Message{Role: role, Text: strings.TrimSpace(text)}) }
	switch agent {
	case "claude":
		if row["isSidechain"] == true {
			return nil
		}
		msg := row.obj("message")
		switch row.str("type") {
		case "attachment":
			// Typed while Claude was working.
			if a := row.obj("attachment"); a.str("type") == "queued_command" {
				text := a.str("prompt")
				if text == "" {
					text = joinText(a["prompt"])
				}
				if !strings.HasPrefix(text, "<") {
					say("user", text)
				}
			}
		case "user":
			if row["isCompactSummary"] == true {
				say("notice", "已压缩较早的对话")
				return out
			}
			for _, b := range objects(msg.list("content")) {
				if b.str("type") == "tool_result" {
					add(outcome(b["content"], b["is_error"] == true))
				}
			}
			text := joinText(msg["content"])
			switch {
			case row["isMeta"] == true, strings.HasPrefix(text, "<local-command-"), strings.HasPrefix(text, "<command-"), strings.HasPrefix(text, "<bash-"), strings.HasPrefix(text, "<system-reminder>"), strings.HasPrefix(text, "<task-notification>"):
			case strings.HasPrefix(text, "[Request interrupted by user"):
				say("notice", "已中断")
			default:
				say("user", text)
			}
		case "assistant":
			if row["isApiErrorMessage"] == true {
				say("notice", joinText(msg["content"]))
				return out
			}
			for _, b := range objects(msg.list("content")) {
				switch b.str("type") {
				case "thinking":
					say("thinking", b.str("thinking"))
				case "text":
					say("assistant", b.str("text"))
				case "tool_use":
					add(call(b.str("name"), b.obj("input"), ""))
				}
			}
		}
	case "codex":
		p := row.obj("payload")
		if row.str("type") == "event_msg" && p.str("type") == "turn_aborted" {
			say("notice", "已中断")
		}
		if row.str("type") == "compacted" {
			say("notice", "已压缩较早的对话")
		}
		if row.str("type") != "response_item" {
			return out
		}
		switch p.str("type") {
		case "message":
			var parts []string
			for _, b := range objects(p.list("content")) {
				switch b.str("type") {
				case "input_text", "output_text", "text":
					parts = append(parts, b.str("text"))
				}
			}
			text := strings.TrimSpace(strings.Join(parts, "\n"))
			switch p.str("role") {
			case "assistant":
				say("assistant", text)
			case "user":
				// Codex adds its own context as user messages.
				if !strings.HasPrefix(text, "<") && !strings.HasPrefix(text, "# AGENTS.md instructions") {
					say("user", text)
				}
			}
		case "reasoning":
			var parts []string
			for _, b := range objects(p.list("summary")) {
				parts = append(parts, b.str("text"))
			}
			say("thinking", strings.Join(parts, "\n\n"))
		case "function_call", "custom_tool_call", "local_shell_call", "web_search_call":
			name, raw := p.str("name"), p.str("arguments", "input")
			input, err := decode([]byte(raw))
			if err == nil {
				raw = ""
			}
			if action := p.obj("action"); action != nil {
				input = action
			}
			if name == "" {
				name = strings.TrimSuffix(p.str("type"), "_call")
			}
			add(call(name, input, raw))
		case "function_call_output", "custom_tool_call_output":
			add(outcome(p["output"], false))
		}
	case "pi":
		msg := row.obj("message")
		if row.str("type") == "compaction" {
			say("notice", "已压缩较早的对话")
		}
		if row.str("type") != "message" {
			return out
		}
		switch msg.str("role") {
		case "user":
			say("user", joinText(msg["content"]))
		case "toolResult":
			add(outcome(msg["content"], msg["isError"] == true))
		case "assistant":
			for _, b := range objects(msg.list("content")) {
				switch b.str("type") {
				case "thinking":
					say("thinking", b.str("thinking"))
				case "text":
					say("assistant", b.str("text"))
				case "toolCall":
					add(call(b.str("name"), b.obj("arguments"), ""))
				}
			}
			switch msg.str("stopReason") {
			case "aborted":
				say("notice", "已中断")
			case "error":
				say("notice", "出错："+msg.str("errorMessage"))
			}
		}
	case "agy":
		switch row.str("type") {
		case "USER_INPUT":
			text := row.str("content")
			if m := agyRequest.FindStringSubmatch(text); m != nil {
				text = m[1]
			}
			say("user", agyMeta.ReplaceAllString(text, ""))
		case "PLANNER_RESPONSE":
			say("thinking", row.str("thinking"))
			say("assistant", row.str("content"))
			for _, c := range objects(row.list("tool_calls")) {
				args := c.obj("args")
				if args == nil {
					args = c.obj("arguments")
				}
				add(call(c.str("name"), args, ""))
			}
		case "GENERIC":
			text := row.str("content", "error")
			add(outcome(agyHead.ReplaceAllString(text, ""), row.str("status") == "ERROR"))
		case "ERROR_MESSAGE":
			say("notice", row.str("error", "content"))
		case "CHECKPOINT":
			say("notice", "已压缩较早的对话")
		}
	case "agy-acp":
		kind := row.str("sessionUpdate", "type")
		switch kind {
		case "user_message":
			text := row.str("text")
			if text == "" {
				text = acpContentText(row["content"])
			}
			say("user", text)
		case "agent_message_chunk":
			text := row.str("text")
			if text == "" {
				text = acpContentText(row["content"])
			}
			say("assistant", text)
		case "agent_thought_chunk":
			text := row.str("text")
			if text == "" {
				text = acpContentText(row["content"])
			}
			say("thinking", text)
		case "tool_call":
			name := row.str("name", "title")
			m := call(name, row.obj("rawInput"), "")
			if title := row.str("title"); title != "" {
				m.Title = title
			}
			if k := row.str("kind"); k != "" && m.Kind == "other" {
				m.Kind = k
			}
			add(m)
		case "tool_call_update":
			status := row.str("status")
			if status == "completed" || status == "failed" || row["content"] != nil || row["rawOutput"] != nil {
				content := row["content"]
				if content == nil {
					content = row["rawOutput"]
				}
				if content != nil || status == "failed" {
					add(outcome(content, status == "failed"))
				}
			}
		case "interrupted":
			say("notice", "已中断")
		case "error":
			say("notice", "出错："+row.str("message", "text"))
		}
	}
	return out
}

func acpContentText(v any) string {
	switch c := v.(type) {
	case map[string]any:
		return strings.TrimSpace(object(c).str("text"))
	default:
		return joinText(v)
	}
}

// toolKind groups tool calls, so that a client can fold a run of them into
// "read 4 files, ran 2 commands".
func toolKind(name string) string {
	step := stepText(name, object{})
	for prefix, kind := range map[string]string{"读": "read", "改": "edit", "运行": "run", "搜索": "search", "看网页": "web", "派子代理": "agent", "更新步骤": "todo", "提问": "ask"} {
		if step == prefix || step == "改文件" && kind == "edit" {
			return kind
		}
	}
	return "other"
}

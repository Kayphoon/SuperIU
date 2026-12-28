package harness

import (
	"encoding/json"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

// Turn is what the end of a session record says about the current turn.
// State is empty when the record says nothing of one.
type Turn struct {
	State string // working, done, interrupted, error
	// Pending: a tool was called and its result has not come.
	Pending bool
	// Asks: the pending call is a question for the user.
	Asks bool
	At   int64 // ms, when the deciding line was written
	// Step is the latest action, Reply the latest finished answer.
	Step, Reply string
}

const tailBytes = 512 << 10

// tailLines returns the last whole JSON lines of a record, oldest first.
func tailLines(f *os.File, size int64) ([]object, error) {
	start := max(0, size-tailBytes)
	b, err := io.ReadAll(io.NewSectionReader(f, start, size-start))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(b), "\n")
	if start > 0 {
		lines = lines[1:]
	}
	var out []object
	for _, line := range lines {
		// The CLI may be halfway through its last line.
		if o, err := decode([]byte(line)); err == nil && o != nil {
			out = append(out, o)
		}
	}
	return out, nil
}

func stamp(row object) int64 {
	for _, key := range []string{"timestamp", "created_at"} {
		if t, err := time.Parse(time.RFC3339Nano, row.str(key)); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func objects(list []any) []object {
	var out []object
	for _, v := range list {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func joinText(content any) string {
	if s, ok := content.(string); ok {
		return strings.TrimSpace(s)
	}
	list, _ := content.([]any)
	var parts []string
	for _, b := range objects(list) {
		switch b.str("type") {
		case "text", "output_text":
			if s := strings.TrimSpace(b.str("text")); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// readTurn decides from the newest lines backwards, then fills in the latest
// step and reply, which can be older than the deciding line.
func readTurn(agent string, rows []object) Turn {
	var t Turn
	switch agent {
	case "claude":
		t = claudeTurn(rows)
	case "codex":
		t = codexTurn(rows)
	case "pi":
		t = piTurn(rows)
	case "agy":
		t = agyTurn(rows)
	}
	if t.State == "interrupted" {
		return t // The text above the interruption can be an unfinished answer.
	}
	for i := len(rows) - 1; i >= 0 && (t.Step == "" || t.Reply == ""); i-- {
		step, reply := said(agent, rows[i])
		if t.Step == "" {
			t.Step = step
		}
		if t.Reply == "" {
			t.Reply = reply
		}
	}
	return t
}

func claudeTurn(rows []object) Turn {
	var summary Turn
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if row["isSidechain"] == true {
			continue
		}
		msg := row.obj("message")
		at := stamp(row)
		switch row.str("type") {
		case "system":
			switch row.str("subtype") {
			case "turn_duration", "stop_hook_summary":
				// A summary can follow a user interruption in the same turn.
				if summary.State == "" {
					summary = Turn{State: "done", At: at}
				}
			}
		case "user":
			text := joinText(msg["content"])
			if strings.HasPrefix(text, "[Request interrupted by user") {
				return Turn{State: "interrupted", At: at}
			}
			if summary.State != "" {
				return summary
			}
			// Local commands and compaction summaries start no turn.
			if row["isMeta"] == true || row["isCompactSummary"] == true || strings.HasPrefix(text, "<local-command-") || strings.HasPrefix(text, "<command-name>") || strings.HasPrefix(text, "<bash-") {
				continue
			}
			return Turn{State: "working", At: at}
		case "assistant":
			if summary.State != "" {
				return summary
			}
			if row["isApiErrorMessage"] == true {
				return Turn{State: "error", At: at}
			}
			t := Turn{State: "working", At: at}
			for _, b := range objects(msg.list("content")) {
				if b.str("type") == "tool_use" {
					t.Pending = true
					t.Asks = t.Asks || b.str("name") == "AskUserQuestion"
				}
			}
			if !t.Pending && msg.str("stop_reason") == "end_turn" && joinText(msg["content"]) != "" {
				t.State = "done"
			}
			return t
		}
	}
	return summary
}

func codexTurn(rows []object) Turn {
	newest := ""
	for i := len(rows) - 1; i >= 0; i-- {
		typ := rows[i].obj("payload").str("type")
		switch rows[i].str("type") {
		case "event_msg":
			switch typ {
			case "turn_aborted":
				return Turn{State: "interrupted", At: stamp(rows[i])}
			case "task_complete":
				return Turn{State: "done", At: stamp(rows[i])}
			case "task_started":
				return Turn{State: "working", Pending: strings.HasSuffix(newest, "_call"), At: stamp(rows[i])}
			}
		case "response_item":
			if newest == "" {
				newest = typ
			}
		}
	}
	return Turn{}
}

func piTurn(rows []object) Turn {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].str("type") != "message" {
			continue
		}
		msg, at := rows[i].obj("message"), stamp(rows[i])
		switch msg.str("role") {
		case "user", "toolResult":
			return Turn{State: "working", At: at}
		case "assistant":
			switch msg.str("stopReason") {
			case "toolUse":
				t := Turn{State: "working", Pending: true, At: at}
				for _, b := range objects(msg.list("content")) {
					name := b.str("name")
					t.Asks = t.Asks || b.str("type") == "toolCall" && (name == "ask" || name == "ask_user_question" || name == "AskUserQuestion")
				}
				return t
			case "error":
				return Turn{State: "error", At: at}
			case "aborted":
				return Turn{State: "interrupted", At: at}
			case "stop", "length":
				return Turn{State: "done", At: at}
			}
			return Turn{State: "working", At: at}
		}
	}
	return Turn{}
}

// agy rewinds by writing an earlier step index again. Rows whose index is not
// below everything read so far belong to an abandoned branch.
func agyTurn(rows []object) Turn {
	results := 0
	floor := -1.0
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		step, ok := row["step_index"].(float64)
		if !ok || step < 0 || floor >= 0 && step >= floor {
			continue
		}
		floor = step
		at := stamp(row)
		// Canceling a single tool does not necessarily end the turn.
		if row.str("type") == "PLANNER_RESPONSE" || row.str("type") == "ERROR_MESSAGE" {
			switch row.str("status") {
			case "CANCELED", "INTERRUPTED":
				return Turn{State: "interrupted", At: at}
			}
		}
		switch row.str("type") {
		case "GENERIC":
			results++
		case "USER_INPUT", "CHECKPOINT":
			return Turn{State: "working", At: at}
		case "ERROR_MESSAGE":
			return Turn{State: "error", At: at}
		case "PLANNER_RESPONSE":
			calls := objects(row.list("tool_calls"))
			if len(calls) == 0 {
				return Turn{State: "done", At: at}
			}
			if results >= len(calls) {
				return Turn{State: "working", At: at}
			}
			t := Turn{State: "working", Pending: true, At: at}
			for k, c := range calls {
				t.Asks = t.Asks || c.str("name") == "ask_question" && results <= k
			}
			return t
		}
	}
	return Turn{}
}

// said is the tool step or the answer in one row.
func said(agent string, row object) (step, reply string) {
	switch agent {
	case "claude":
		if row["isSidechain"] == true || row.str("type") != "assistant" {
			return
		}
		msg := row.obj("message")
		for _, b := range objects(msg.list("content")) {
			if b.str("type") == "tool_use" {
				step = stepText(b.str("name"), b.obj("input"))
			}
		}
		return step, joinText(msg["content"])
	case "codex":
		p := row.obj("payload")
		if row.str("type") != "response_item" {
			return
		}
		switch p.str("type") {
		case "function_call", "custom_tool_call", "local_shell_call":
			input, err := decode([]byte(p.str("arguments")))
			if err != nil {
				input = object{"input": p.str("input", "arguments")}
			}
			return stepText(p.str("name"), input), ""
		case "message":
			if p.str("role") == "assistant" {
				return "", joinText(p["content"])
			}
		}
	case "pi":
		msg := row.obj("message")
		if msg.str("role") != "assistant" {
			return
		}
		for _, b := range objects(msg.list("content")) {
			if b.str("type") == "toolCall" {
				step = stepText(b.str("name"), b.obj("arguments"))
			}
		}
		return step, joinText(msg["content"])
	case "agy":
		if row.str("type") != "PLANNER_RESPONSE" {
			return
		}
		for _, c := range objects(row.list("tool_calls")) {
			args := c.obj("args")
			if args == nil {
				args = c.obj("arguments")
			}
			step = stepText(c.str("name"), args)
		}
		return step, strings.TrimSpace(row.str("content"))
	}
	return
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// stepText says in a few words what a tool call does. An unknown tool keeps
// its own name rather than a guess.
func stepText(name string, in object) string {
	file := path.Base(in.str("file_path", "path", "notebook_path", "AbsolutePath", "TargetFile"))
	if file == "." {
		file = ""
	}
	cmd := in.str("command", "cmd", "CommandLine")
	if cmd == "" {
		var words []string
		for _, w := range in.list("command") {
			if s, ok := w.(string); ok {
				words = append(words, s)
			}
		}
		cmd = strings.Join(words, " ")
	}
	switch strings.ToLower(name) {
	case "read", "view_file", "read_file":
		return strings.TrimSpace("读 " + file)
	case "edit", "multiedit", "write", "notebookedit", "write_to_file", "replace_file_content", "edit_file", "write_file":
		return strings.TrimSpace("改 " + file)
	case "apply_patch":
		return "改文件"
	case "bash", "shell", "exec", "exec_command", "run_command", "local_shell_call", "shell_command":
		return strings.TrimSpace("运行 " + clip(cmd, 60))
	case "grep", "glob", "find", "grep_search", "find_by_name", "websearch", "web_search", "search_web":
		return strings.TrimSpace("搜索 " + clip(in.str("pattern", "query", "Query", "Pattern"), 40))
	case "webfetch", "read_url_content":
		return "看网页"
	case "task", "agent", "invoke_subagent":
		return strings.TrimSpace("派子代理 " + clip(in.str("description", "Role"), 40))
	case "todowrite", "taskcreate", "taskupdate", "update_plan", "todo":
		return "更新步骤"
	case "askuserquestion", "ask_question", "ask_user_question", "ask":
		return "提问"
	case "":
		return ""
	}
	return clip(name, 40)
}

type tailKey struct {
	size  int64
	mtime time.Time
}

type tailEntry struct {
	key  tailKey
	turn Turn
}

var tails = struct {
	sync.Mutex
	m map[string]tailEntry
}{m: map[string]tailEntry{}}

// fileTurn re-reads a record only after it changed.
func fileTurn(agent, file string) (Turn, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return Turn{}, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return Turn{}, 0, errRecord
	}
	key := tailKey{st.Size(), st.ModTime()}
	tails.Lock()
	entry, ok := tails.m[file]
	tails.Unlock()
	if !ok || entry.key != key {
		rows, err := tailLines(f, st.Size())
		if err != nil {
			return Turn{}, 0, err
		}
		entry = tailEntry{key, readTurn(agent, rows)}
		if entry.turn.At == 0 {
			entry.turn.At = st.ModTime().UnixMilli()
		}
		tails.Lock()
		if len(tails.m) > 512 {
			clear(tails.m)
		}
		tails.m[file] = entry
		tails.Unlock()
	}
	return entry.turn, st.Size(), nil
}

// HookSettings is passed to one Claude session only. It changes no user file.
// "hook" reports to superiud and prints nothing, so it decides nothing. "guard"
// keeps the shell of a lead to reading and to dispatching.
func HookSettings(command string, lead bool) string {
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	type group struct {
		Matcher string `json:"matcher,omitempty"`
		Hooks   []hook `json:"hooks"`
	}
	events := map[string][]group{}
	for _, name := range []string{"SessionStart", "UserPromptSubmit", "PermissionRequest", "Notification", "Stop", "SessionEnd"} {
		events[name] = []group{{"", []hook{{"command", command + " hook", 5}}}}
	}
	if lead {
		events["PreToolUse"] = []group{{"Bash", []hook{{"command", command + " guard", 5}}}}
	}
	b, _ := json.Marshal(map[string]any{"hooks": events})
	return string(b)
}

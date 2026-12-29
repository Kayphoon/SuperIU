package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const guardReason = "你是主对话，只负责指挥，终端里只能用 superiud lead 和读文本的命令（cat、head、tail、ls、rg、grep、find、wc、git status/log/diff/show 等），不能重定向，也不能套命令。" +
	leadWaitReason + "要改东西或跑构建，项目主对话用 superiud lead start 派给线程，SuperIU 助手用 superiud lead tell 转给项目。"

// guard answers Claude Code's PreToolUse hook for the shell of a main chat.
// Dispatching needs no further question, because the user chose that. Reading
// keeps the user's own permission rules. Everything else is refused.
func guard(in io.Reader, out io.Writer) error {
	var event struct {
		Input struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	decision, reason := "deny", guardReason
	if json.NewDecoder(io.LimitReader(in, 8<<20)).Decode(&event) == nil {
		switch checkCommand(event.Input.Command) {
		case dispatching:
			decision, reason = "allow", ""
		case reading:
			return nil
		}
	}
	type answer struct {
		Event    string `json:"hookEventName"`
		Decision string `json:"permissionDecision"`
		Reason   string `json:"permissionDecisionReason,omitempty"`
	}
	return json.NewEncoder(out).Encode(map[string]answer{"hookSpecificOutput": {"PreToolUse", decision, reason}})
}

type verdict int

const (
	refused verdict = iota
	reading
	dispatching
)

var (
	heredoc   = regexp.MustCompile(`^(.*?)[ \t]+<<[ \t]*(?:'(\w+)'|"(\w+)")[ \t]*$`)
	gitReads  = []string{"status", "log", "diff", "show", "blame", "ls-files", "rev-parse", "shortlog", "grep"}
	readers   = []string{"cat", "head", "tail", "ls", "rg", "grep", "find", "wc", "pwd", "git", "stat", "file", "jq", "tree", "du", "diff"}
	forbidden = map[string][]string{
		"find": {"-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls"},
		"rg":   {"--pre", "--pre-glob", "--hostname-bin"},
		"git":  {"--output", "--ext-diff", "--textconv", "-O", "--open-files-in-pager", "-c", "--exec-path", "--no-index"},
		"tail": {"-f", "-F", "--follow", "--retry"},
		"tree": {"-o", "--output"},
		"file": {"-C", "--compile"},
	}
)

func checkCommand(command string) verdict {
	// The shell treats a carriage return as part of the delimiter.
	command = strings.Trim(command, " \t\n")
	// The text of a task may come from a here-document. With a quoted end mark
	// the shell changes nothing in it.
	first, rest, multi := strings.Cut(command, "\n")
	fed := false
	if m := heredoc.FindStringSubmatch(first); m != nil {
		end := m[2] + m[3]
		lines := strings.Split(rest, "\n")
		if !multi || slices.Index(lines, end) != len(lines)-1 {
			return refused
		}
		command, fed = m[1], true
	}
	steps, err := splitCommand(command)
	if err != nil || len(steps) == 0 {
		return refused
	}
	if isLead(steps[0]) {
		if len(steps) != 1 || fed && !leadInput(steps[0]) {
			return refused
		}
		// The read allowlist already excludes sleep, hc, loops and shell wrappers.
		// Only lead can otherwise dispatch a wait. Match the subcommand, never task text.
		if len(steps[0]) >= 3 && steps[0][2] == "wait" {
			return refused
		}
		return dispatching
	}
	if fed {
		return refused
	}
	for _, words := range steps {
		if !reads(words) {
			return refused
		}
	}
	return reading
}

func leadInput(words []string) bool {
	if len(words) < 3 || words[2] != "start" && words[2] != "send" && words[2] != "tell" {
		return false
	}
	for i, w := range words {
		if w == "--file=-" || w == "--file" && i+1 < len(words) && words[i+1] == "-" {
			return true
		}
	}
	return false
}

func isLead(words []string) bool {
	if len(words) < 2 || words[1] != "lead" {
		return false
	}
	if words[0] == "superiud" {
		return true
	}
	exe, err := os.Executable()
	return err == nil && filepath.IsAbs(words[0]) && words[0] == exe
}

func reads(words []string) bool {
	if !slices.Contains(readers, words[0]) {
		return false
	}
	if words[0] == "git" {
		i := 1
		for i+1 < len(words) && words[i] == "-C" {
			i += 2
		}
		if i >= len(words) || !slices.Contains(gitReads, words[i]) {
			return false
		}
		words = append([]string{"git"}, words[i+1:]...)
	}
	for _, w := range words[1:] {
		for _, bad := range forbidden[words[0]] {
			if forbiddenOption(w, bad) {
				return false
			}
		}
	}
	return true
}

func forbiddenOption(word, bad string) bool {
	// Some readers accept an unambiguous prefix of a long option, and
	// short options can be combined, as in tree -aoFILE.
	if strings.HasPrefix(bad, "--") {
		name, _, _ := strings.Cut(word, "=")
		return len(name) > 2 && strings.HasPrefix(bad, name)
	}
	if bad == "-c" {
		return strings.HasPrefix(word, bad)
	}
	if len(bad) == 2 && strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") {
		return strings.Contains(word[1:], bad[1:])
	}
	return word == bad
}

// splitCommand understands plain words, quotes, pipes and lists. Anything that
// could run or write something else, such as a redirection, a substitution, a
// variable or a background job, is an error.
func splitCommand(command string) ([][]string, error) {
	bad := errors.New("not a plain command")
	var steps [][]string
	var words []string
	var word strings.Builder
	open := false
	flush := func() {
		if open {
			words = append(words, word.String())
			word.Reset()
			open = false
		}
	}
	next := func() bool {
		flush()
		if len(words) == 0 {
			return false
		}
		steps, words = append(steps, words), nil
		return true
	}
	for i := 0; i < len(command); i++ {
		switch c := command[i]; c {
		case ' ', '\t':
			flush()
		case '\'':
			end := strings.IndexByte(command[i+1:], '\'')
			if end < 0 {
				return nil, bad
			}
			word.WriteString(command[i+1 : i+1+end])
			i, open = i+1+end, true
		case '"':
			open = true
			closed := false
			for i++; i < len(command); i++ {
				if command[i] == '"' {
					closed = true
					break
				}
				if command[i] == '$' || command[i] == '`' || command[i] == '!' {
					return nil, bad
				}
				if command[i] == '\\' && i+1 < len(command) {
					if command[i+1] == '\n' {
						return nil, bad
					}
					if strings.IndexByte("\"\\$`", command[i+1]) >= 0 {
						i++
					}
				}
				word.WriteByte(command[i])
			}
			if !closed {
				return nil, bad
			}
		case '|', '&', ';':
			if c != ';' && i+1 < len(command) && command[i+1] == c {
				i++
			} else if c == '&' || c == '|' && i+1 < len(command) && command[i+1] == '&' {
				return nil, bad
			}
			if !next() {
				return nil, bad
			}
		case '*', '?', '[':
			// A filename can supply a forbidden option or extra arguments to git -C.
			if len(words) > 0 && len(forbidden[words[0]]) > 0 &&
				(word.Len() == 0 || strings.HasPrefix(word.String(), "-") || words[len(words)-1] == "-C") {
				return nil, bad
			}
			word.WriteByte(c)
			open = true
		case '>', '<', '$', '`', '(', ')', '{', '}', '\\', '\n', '\r', '!', '#', '=':
			// "=" and "#" are plain inside a word such as --limit=5 or a#1.
			if (c == '=' || c == '#') && open && (len(words) > 0 || c == '#') {
				word.WriteByte(c)
				continue
			}
			return nil, bad
		default:
			word.WriteByte(c)
			open = true
		}
	}
	if !next() && len(steps) == 0 {
		return nil, bad
	}
	return steps, nil
}

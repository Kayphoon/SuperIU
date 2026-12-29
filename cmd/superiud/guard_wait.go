package main

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	waitHere       = regexp.MustCompile(`^<<-?[ \t]*(?:'([\w.-]+)'|"([\w.-]+)"|([\w.-]+))`)
	waitAssignment = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*=`)
)

// This is a check for common waits, not a shell sandbox. Keep it independent
// from checkCommand: the other hosts allow general shell work. Inspect command
// positions, not arbitrary arguments or the contents of dispatched tasks.
func blocksWait(command string) bool {
	return waitScript(command, 0)
}

func waitScript(script string, depth int) bool {
	if depth > 12 {
		return false
	}
	var words []string
	var word strings.Builder
	var quote byte
	var end string
	loops := 0
	flush := func() {
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	for i := 0; i < len(script); i++ {
		c := script[i]
		if quote != '\'' && c == '\\' && i+1 < len(script) {
			i++
			if script[i] != '\n' {
				word.WriteByte(script[i])
			}
			continue
		}
		if c == '\'' || c == '"' {
			if quote == 0 {
				quote = c
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
		}
		if quote != '\'' && (c == '`' || strings.HasPrefix(script[i:], "$(")) {
			start, close := i+1, byte('`')
			if c == '$' {
				start, close = i+2, ')'
			}
			if n := strings.IndexByte(script[start:], close); n >= 0 {
				if waitScript(script[start:start+n], depth+1) {
					return true
				}
				i = start + n
				word.WriteByte('$')
				continue
			}
		}
		if quote != 0 {
			word.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t', '\r':
			flush()
		case '#':
			if word.Len() != 0 {
				word.WriteByte(c)
			} else if n := strings.IndexByte(script[i:], '\n'); n >= 0 {
				i += n - 1
			} else {
				i = len(script)
			}
		case '<', '>':
			flush()
			if m := waitHere.FindStringSubmatch(script[i:]); m != nil {
				end = m[1] + m[2] + m[3]
				i += len(m[0]) - 1
			}
		case ';', '&', '|', '(', ')', '\n':
			flush()
			if len(words) > 0 {
				switch words[0] {
				case "while", "until", "for":
					loops++
				case "done":
					loops = max(0, loops-1)
				}
				if waitCommand(words, loops > 0, depth) {
					return true
				}
				words = words[:0]
			}
			if c == '\n' && end != "" {
				for i+1 < len(script) {
					line, _, _ := strings.Cut(script[i+1:], "\n")
					i += len(line) + 1
					if strings.TrimLeft(line, "\t") == end {
						break
					}
				}
				end = ""
			}
		default:
			word.WriteByte(c)
		}
	}
	flush()
	return waitCommand(words, loops > 0, depth)
}

func waitCommand(words []string, loop bool, depth int) bool {
	for len(words) > 0 {
		name, args := filepath.Base(words[0]), words[1:]
		if waitAssignment.MatchString(words[0]) {
			words = args
			continue
		}
		switch name {
		case "sleep", "wait", "watch":
			return true
		case "while", "until":
			if len(args) > 0 && (name == "while" && (args[0] == "true" || args[0] == ":") || name == "until" && args[0] == "false") {
				return true
			}
			loop = true
		case "tail":
			for _, flag := range args {
				if flag == "--" {
					break
				}
				if !strings.HasPrefix(flag, "-") {
					continue
				}
				// Skip only standalone flags and legacy counts (-20f). A short
				// option taking a value, such as -n, ends the cluster.
				short := strings.TrimLeft(flag[1:], "qvz0123456789")
				if strings.HasPrefix(short, "f") || strings.HasPrefix(short, "F") || forbiddenOption(flag, "--follow") {
					return true
				}
			}
			return false
		case "!", "{", "if", "then", "else", "elif", "do", "time":
		case "command", "exec", "builtin", "env", "timeout", "nohup", "hc":
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				flag := args[0]
				args = args[1:]
				if name == "command" && (flag == "-v" || flag == "-V") {
					return false
				}
				if len(args) > 0 && (flag == "--on" || flag == "-u" || flag == "-s" || flag == "-k" || flag == "--signal" || flag == "--kill-after") {
					args = args[1:]
				}
			}
			if name == "hc" {
				return waitsForThread(args, loop)
			}
			if name == "timeout" && len(args) > 0 {
				args = args[1:]
			}
		case "superiud":
			return len(args) > 0 && args[0] == "lead" && waitsForThread(args[1:], loop)
		case "bash", "sh", "dash", "zsh", "ksh":
			for i, flag := range args {
				if !strings.HasPrefix(flag, "-") {
					break
				}
				if !strings.HasPrefix(flag, "--") && strings.Contains(flag, "c") && i+1 < len(args) {
					return waitScript(args[i+1], depth+1)
				}
			}
			return false
		default:
			return false
		}
		words = args
	}
	return false
}

func waitsForThread(args []string, loop bool) bool {
	return len(args) > 0 && (args[0] == "wait" || loop && (args[0] == "status" || args[0] == "read"))
}

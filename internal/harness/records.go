package harness

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Message is one part of a conversation. Role is user, assistant, thinking,
// tool or notice. A tool call has its Kind and a short Title. Its outcome has
// the Kind "result".
type Message struct {
	ID, Role, Text string
	Kind, Title    string `json:",omitempty"`
	At             int64  `json:",omitempty"` // ms
	Failed         bool   `json:",omitempty"`
}

var errRecord = errors.New("no unambiguous current session record, use terminal view")
var sessionID = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,128}$`)
var codexID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var claudeEscape = regexp.MustCompile(`[^a-zA-Z0-9]`)

func Messages(root, agent, pane string) ([]Message, error) {
	h, ref, err := native.check(pane)
	if err != nil {
		return nil, err
	}
	path, err := filepath.EvalSymlinks(root)
	if err != nil || path != h.Root || agent != h.Agent || ref == nil || ref.Agent != agent || (h.Initial != nil && *h.Initial != *ref) {
		return nil, errRecord
	}
	source := "herdr:" + agent
	if agent == "agy" {
		source = "herdr:antigravity_cli"
	}
	if ref.Source != source {
		return nil, errRecord
	}
	messages, err := readRecord(h, *ref)
	if err != nil {
		return nil, err
	}
	// A session switch during a read invalidates the entire snapshot.
	_, current, err := native.check(pane)
	if err != nil || current == nil || *current != *ref {
		return nil, errRecord
	}
	return messages, nil
}

func readRecord(h handle, ref reference) ([]Message, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	file, id, err := locate(home, h, ref)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRecord, err)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRecord, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64<<20 {
		return nil, errRecord
	}
	messages, err := parse(io.LimitReader(f, st.Size()), h.Agent, id, h.Root)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRecord, err)
	}
	return messages, nil
}

// Only inspect known provider paths. Never follow a redirected provider directory.
func safePath(home, path string) bool {
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		home = filepath.Join(home, part)
		st, err := os.Lstat(home)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}
func locate(home string, h handle, r reference) (string, string, error) {
	id := r.Value
	var matches []string
	add := func(path string) {
		if safePath(home, path) {
			if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
				matches = append(matches, path)
			}
		}
	}
	suffix := func(dir, prefix, end string) error {
		if !safePath(home, dir) {
			return nil
		}
		names, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, n := range names {
			if strings.HasPrefix(n.Name(), prefix) && strings.HasSuffix(n.Name(), end) {
				add(filepath.Join(dir, n.Name()))
			}
		}
		return nil
	}
	if r.Kind == "path" && h.Agent == "pi" {
		dir := filepath.Join(home, ".pi/agent/sessions")
		if !strings.HasPrefix(id, dir+"/") || filepath.Clean(id) != id || !strings.HasSuffix(id, ".jsonl") {
			return "", "", errRecord
		}
		add(id)
		// Pi's standard filename embeds the same ID as the session header.
		_, id, _ = strings.Cut(strings.TrimSuffix(filepath.Base(id), ".jsonl"), "_")
		if !sessionID.MatchString(id) {
			return "", "", errRecord
		}
	} else {
		if r.Kind != "id" || !sessionID.MatchString(id) {
			return "", "", errRecord
		}
		switch h.Agent {
		case "claude":
			add(filepath.Join(home, ".claude/projects", claudeEscape.ReplaceAllString(h.Root, "-"), id+".jsonl"))
		case "pi":
			dir := "--" + strings.NewReplacer("/", "-", ":", "-", "\\", "-").Replace(strings.TrimPrefix(h.Root, "/")) + "--"
			if err := suffix(filepath.Join(home, ".pi/agent/sessions", dir), "", "_"+id+".jsonl"); err != nil {
				return "", "", err
			}
		case "codex":
			// UUIDv7 identifies the creation day. Check adjacent dates for time zones.
			if !codexID.MatchString(id) {
				return "", "", errRecord
			}
			ms, _ := strconv.ParseInt(id[:8]+id[9:13], 16, 64)
			for d := -1; d <= 1; d++ {
				date := time.UnixMilli(ms).UTC().AddDate(0, 0, d).Format("2006/01/02")
				if err := suffix(filepath.Join(home, ".codex/sessions", date), "rollout-", "-"+id+".jsonl"); err != nil {
					return "", "", err
				}
			}
		case "agy":
			for _, base := range []string{"antigravity-cli", "antigravity"} {
				add(filepath.Join(home, ".gemini", base, "brain", id, ".system_generated/logs/transcript.jsonl"))
			}
		}
	}
	if len(matches) != 1 {
		return "", "", fmt.Errorf("expected one transcript, found %d", len(matches))
	}
	return matches[0], id, nil
}

func parse(in io.Reader, agent, id, root string) ([]Message, error) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, 8<<20)
	var out []Message
	verified := false
	for line := 1; scanner.Scan(); line++ {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		row, err := decode(scanner.Bytes())
		if err != nil {
			return nil, fmt.Errorf("invalid JSON at line %d", line)
		}
		typ := row.str("type")
		msg := row.obj("message")
		switch agent {
		case "pi", "codex":
			if typ == "session" && agent == "pi" || typ == "session_meta" && agent == "codex" {
				meta := row
				if agent == "codex" {
					meta = row.obj("payload")
				}
				if verified || meta.str("cwd") != root || meta.str("id") == "" || (id != "" && id != meta.str("id")) {
					return nil, errRecord
				}
				verified = true
				id = meta.str("id")
				continue
			}
			if !verified {
				return nil, errRecord
			}
			if agent == "codex" {
				if typ != "response_item" {
					continue
				}
				msg = row.obj("payload")
			} else if typ != "message" {
				continue
			}
		case "claude":
			if sid := row.str("sessionId"); sid != "" && sid != id {
				return nil, errRecord
			}
			if typ != "user" && typ != "assistant" {
				continue
			}
			if row.str("sessionId") != id || row.str("cwd") != root {
				return nil, errRecord
			}
			verified = true
		case "agy":
			if cid := row.str("conversationId"); cid != "" && cid != id {
				return nil, errRecord
			}
			if cwd := row.str("cwd"); cwd != "" && cwd != root {
				return nil, errRecord
			}
			verified = true
			if msg == nil {
				msg = row
			}
		default:
			return nil, errRecord
		}
		for i, part := range render(msg) {
			part.ID = fmt.Sprintf("%s:%s:%d:%d", agent, id, line, i)
			out = append(out, part)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !verified || len(out) == 0 {
		return nil, errRecord
	}
	return out, nil
}

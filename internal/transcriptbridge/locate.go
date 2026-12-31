// Package transcriptbridge locates agent session files in their standard
// directories and maps SuperIU batch data to transcript progress_card parts.
package transcriptbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrNotFound is returned when no session file matches.
	ErrNotFound = errors.New("transcriptbridge: session file not found")
	// ErrUnsupportedAgent is returned for an agent other than claude, codex, pi or agy.
	ErrUnsupportedAgent = errors.New("transcriptbridge: unsupported agent")
)

var (
	reValidSessionID = regexp.MustCompile(`^[0-9a-fA-F-]+$`)
	reAgyUUID        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func normalizeAgent(agent string) string {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude", "claude-code", "claude_code", "claudecode":
		return "claude"
	case "codex", "codex-cli":
		return "codex"
	case "pi", "omp", "pi-coding-agent":
		return "pi"
	case "agy", "antigravity", "antigravity-cli", "gemini":
		return "agy"
	}
	return strings.ToLower(strings.TrimSpace(agent))
}

func homeDir() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return os.Getenv("HOME")
}

func validSessionID(id string) bool {
	return len(id) > 0 && len(id) <= 80 && reValidSessionID.MatchString(id)
}

func existsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func decodeJSON(b []byte) (any, bool) {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, false
	}
	return v, true
}

func get(v any, key string) any {
	if m, ok := v.(map[string]any); ok {
		return m[key]
	}
	return nil
}

func newestFile(paths []string) string {
	best := ""
	var bestMod time.Time
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if best == "" || st.ModTime().After(bestMod) || (st.ModTime().Equal(bestMod) && p > best) {
			best, bestMod = p, st.ModTime()
		}
	}
	return best
}

// LocateFile finds the session file of agent (claude, codex, pi or agy) for
// the given working directory and/or session ID under the standard home
// directories. With an empty sessionID it picks the newest session for cwd.
// now is used to check today's Codex rollout folder first.
func LocateFile(agent, cwd, sessionID string, now time.Time) (string, error) {
	home := homeDir()
	switch normalizeAgent(agent) {
	case "claude":
		return locateClaude(home, cwd, sessionID)
	case "codex":
		return locateCodex(home, cwd, sessionID, now)
	case "pi":
		return locatePi(home, cwd, sessionID)
	case "agy":
		return locateAgy(home, cwd, sessionID)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedAgent, agent)
	}
}

// ---- Claude Code ----------------------------------------------------------

// claudeProjectDir escapes a cwd the way Claude Code names its project folder
// (cwd.replace(/[^A-Za-z0-9]/g, '-')).
func claudeProjectDir(cwd string) string {
	var b strings.Builder
	for _, r := range cwd {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// resolveClaudeSessionPath accepts an explicit session path only when,
// after resolving symlinks, it is a regular .jsonl file inside one of the
// allowed Claude projects roots. Paths outside those roots are rejected.
func resolveClaudeSessionPath(roots []string, raw string) (string, error) {
	if !strings.HasSuffix(raw, ".jsonl") {
		return "", fmt.Errorf("%w: claude session path %q is not a .jsonl file", ErrNotFound, raw)
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("%w: claude session path %q", ErrNotFound, raw)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w: claude session path %q", ErrNotFound, raw)
	}
	if !strings.HasSuffix(resolved, ".jsonl") {
		return "", fmt.Errorf("%w: claude session path %q is not a .jsonl file", ErrNotFound, raw)
	}
	st, err := os.Stat(resolved)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("%w: claude session path %q", ErrNotFound, raw)
	}
	for _, root := range roots {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootResolved, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			continue
		}
		if pathInside(rootResolved, resolved) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("%w: claude session path %q outside Claude projects", ErrNotFound, raw)
}

func pathInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func claudeRoots(home string) []string {
	var dirs []string
	if env := os.Getenv("CLAUDE_CONFIG_DIR"); env != "" {
		dirs = append(dirs, env)
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".claude"))
	}
	var roots []string
	seen := map[string]bool{}
	for _, d := range dirs {
		p := filepath.Join(d, "projects")
		if !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	return roots
}

func locateClaude(home, cwd, sessionID string) (string, error) {
	roots := claudeRoots(home)
	raw := strings.TrimSpace(sessionID)
	if raw != "" && (filepath.IsAbs(raw) || strings.ContainsAny(raw, `/\`)) {
		return resolveClaudeSessionPath(roots, raw)
	}
	sessionID = strings.TrimSuffix(raw, ".jsonl")
	if sessionID != "" {
		if !validSessionID(sessionID) {
			return "", fmt.Errorf("%w: invalid claude session id %q", ErrNotFound, sessionID)
		}
		if cwd != "" {
			escaped := claudeProjectDir(cwd)
			for _, root := range roots {
				p := filepath.Join(root, escaped, sessionID+".jsonl")
				if existsFile(p) {
					return p, nil
				}
			}
		}
		for _, root := range roots {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				p := filepath.Join(root, e.Name(), sessionID+".jsonl")
				if existsFile(p) {
					return p, nil
				}
			}
		}
		return "", fmt.Errorf("%w: claude session %s", ErrNotFound, sessionID)
	}
	if cwd == "" {
		return "", fmt.Errorf("%w: claude needs cwd or session id", ErrNotFound)
	}
	escaped := claudeProjectDir(cwd)
	for _, root := range roots {
		dir := filepath.Join(root, escaped)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var files []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
		if p := newestFile(files); p != "" {
			return p, nil
		}
	}
	// Fall back to matching the session header's cwd across project folders.
	var candidates []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(root, e.Name())
			files, _ := os.ReadDir(dir)
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
					continue
				}
				p := filepath.Join(dir, f.Name())
				if sessionCwdMatches(p, cwd) {
					candidates = append(candidates, p)
				}
			}
		}
	}
	if p := newestFile(candidates); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%w: claude cwd %s", ErrNotFound, cwd)
}

// sessionCwdMatches checks the first JSON line (or prefix) of a session file
// for a cwd field equal to cwd.
func sessionCwdMatches(path, cwd string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	n, _ := f.Read(buf)
	if n <= 0 {
		return false
	}
	clean := filepath.Clean(cwd)
	lines := strings.Split(string(buf[:n]), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		v, ok := decodeJSON([]byte(line))
		if !ok {
			continue
		}
		if got, ok := get(v, "cwd").(string); ok && got != "" {
			return filepath.Clean(got) == clean
		}
		if got, ok := get(get(get(v, "payload"), "session_meta"), "cwd").(string); ok {
			return filepath.Clean(got) == clean
		}
		if payload := get(v, "payload"); payload != nil {
			if got, ok := get(payload, "cwd").(string); ok && got != "" {
				return filepath.Clean(got) == clean
			}
		}
	}
	return false
}

// ---- Codex ----------------------------------------------------------------

func codexHomes(home string) []string {
	var dirs []string
	if env := os.Getenv("CODEX_HOME"); env != "" {
		dirs = append(dirs, env)
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".codex"))
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if abs, err := filepath.Abs(d); err == nil {
			if !seen[abs] {
				seen[abs] = true
				out = append(out, abs)
			}
		}
	}
	return out
}

func codexRolloutMatch(name, id string) bool {
	if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
		return false
	}
	if id == "" {
		return true
	}
	return strings.HasSuffix(name, "-"+id+".jsonl") ||
		strings.Contains(name, "-"+id+"_") ||
		strings.HasSuffix(name, "_"+id+".jsonl")
}

func locateCodex(home, cwd, sessionID string, now time.Time) (string, error) {
	homes := codexHomes(home)
	if sessionID != "" {
		if !validSessionID(sessionID) {
			return "", fmt.Errorf("%w: invalid codex session id %q", ErrNotFound, sessionID)
		}
		// Check the current day's folder first (Codex writes today's rollout there).
		if !now.IsZero() {
			var quick []string
			for _, h := range homes {
				root := filepath.Join(h, "sessions")
				for d := 0; d < 2; d++ {
					dir := filepath.Join(root, now.AddDate(0, 0, -d).Format("2006/01/02"))
					entries, err := os.ReadDir(dir)
					if err != nil {
						continue
					}
					for _, e := range entries {
						if !e.IsDir() && codexRolloutMatch(e.Name(), sessionID) {
							quick = append(quick, filepath.Join(dir, e.Name()))
						}
					}
				}
			}
			if p := newestFile(quick); p != "" {
				return p, nil
			}
		}
		var candidates []string
		for _, h := range homes {
			root := filepath.Join(h, "sessions")
			_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil || d == nil {
					return nil
				}
				if !d.IsDir() && codexRolloutMatch(d.Name(), sessionID) {
					candidates = append(candidates, path)
				}
				return nil
			})
		}
		if p := newestFile(candidates); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("%w: codex session %s", ErrNotFound, sessionID)
	}
	if cwd == "" {
		return "", fmt.Errorf("%w: codex needs cwd or session id", ErrNotFound)
	}
	var candidates []string
	for _, h := range homes {
		root := filepath.Join(h, "sessions")
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			if !codexRolloutMatch(d.Name(), "") {
				return nil
			}
			if sessionCwdMatches(path, cwd) {
				candidates = append(candidates, path)
			}
			return nil
		})
	}
	if p := newestFile(candidates); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%w: codex cwd %s", ErrNotFound, cwd)
}

// ---- Pi -------------------------------------------------------------------

func piRoots(home string) []string {
	var roots []string
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
		roots = append(roots, filepath.Join(dir, "sessions"))
	}
	if home != "" {
		roots = append(roots,
			filepath.Join(home, ".pi", "agent", "sessions"),
			filepath.Join(home, ".omp", "agent", "sessions"),
		)
	}
	var out []string
	seen := map[string]bool{}
	for _, r := range roots {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

func piFolderName(cwd string) string {
	clean := strings.Trim(cwd, "/")
	clean = strings.ReplaceAll(clean, "/", "-")
	return "--" + clean + "--"
}

func locatePi(home, cwd, sessionID string) (string, error) {
	roots := piRoots(home)
	if sessionID != "" && filepath.IsAbs(sessionID) {
		clean := filepath.Clean(sessionID)
		if !strings.HasSuffix(clean, ".jsonl") || !existsFile(clean) {
			return "", fmt.Errorf("%w: pi session path %s", ErrNotFound, sessionID)
		}
		for _, root := range roots {
			r := filepath.Clean(root)
			if strings.HasPrefix(clean, r+string(filepath.Separator)) {
				return clean, nil
			}
		}
		return "", fmt.Errorf("%w: pi session path %s outside session roots", ErrNotFound, sessionID)
	}
	if sessionID != "" {
		if !validSessionID(sessionID) {
			return "", fmt.Errorf("%w: invalid pi session id %q", ErrNotFound, sessionID)
		}
		suffix := "_" + sessionID + ".jsonl"
		var candidates []string
		for _, root := range roots {
			_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil || d == nil || d.IsDir() {
					return nil
				}
				if strings.HasSuffix(d.Name(), suffix) || d.Name() == sessionID+".jsonl" {
					candidates = append(candidates, path)
				}
				return nil
			})
		}
		if p := newestFile(candidates); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("%w: pi session %s", ErrNotFound, sessionID)
	}
	if cwd == "" {
		return "", fmt.Errorf("%w: pi needs cwd or session id", ErrNotFound)
	}
	// Prefer pi's cwd-named folder, then fall back to session headers.
	var candidates []string
	for _, root := range roots {
		dir := filepath.Join(root, piFolderName(cwd))
		entries, err := os.ReadDir(dir)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
					candidates = append(candidates, filepath.Join(dir, e.Name()))
				}
			}
		}
	}
	if p := newestFile(candidates); p != "" {
		return p, nil
	}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			if sessionCwdMatches(path, cwd) {
				candidates = append(candidates, path)
			}
			return nil
		})
	}
	if p := newestFile(candidates); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%w: pi cwd %s", ErrNotFound, cwd)
}

// ---- agy / Antigravity ----------------------------------------------------

func agyRoots(home string) []string {
	var dirs []string
	if d := os.Getenv("ANTIGRAVITY_APP_DATA_DIR"); d != "" {
		dirs = append(dirs, d)
	}
	if d := os.Getenv("JETSKI_APP_DATA_DIR"); d != "" {
		dirs = append(dirs, d)
	}
	gemini := os.Getenv("ANTIGRAVITY_GEMINI_DIR")
	if gemini == "" && home != "" {
		gemini = filepath.Join(home, ".gemini")
	}
	if gemini != "" {
		dirs = append(dirs, filepath.Join(gemini, "antigravity-cli"))
		if entries, err := os.ReadDir(gemini); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				dir := filepath.Join(gemini, e.Name())
				if dirExists(filepath.Join(dir, "brain")) || dirExists(filepath.Join(dir, "presence")) {
					dirs = append(dirs, dir)
				}
			}
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func locateAgy(home, cwd, sessionID string) (string, error) {
	roots := agyRoots(home)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID != "" {
		if !reAgyUUID.MatchString(sessionID) {
			return "", fmt.Errorf("%w: invalid agy session id %q", ErrNotFound, sessionID)
		}
		low := strings.ToLower(sessionID)
		for _, root := range roots {
			candidates := []string{
				filepath.Join(root, "brain", low, ".system_generated", "logs", "transcript.jsonl"),
				filepath.Join(root, "brain", low, ".system_generated", "logs", "transcript_full.jsonl"),
				filepath.Join(root, "conversations", low+".json"),
				filepath.Join(root, "history", low+".json"),
				filepath.Join(root, "brain", low, "history.json"),
				filepath.Join(root, "brain", low, "session.json"),
			}
			for _, p := range candidates {
				if existsFile(p) {
					return p, nil
				}
			}
		}
		return "", fmt.Errorf("%w: agy session %s", ErrNotFound, sessionID)
	}
	if cwd == "" {
		return "", fmt.Errorf("%w: agy needs session id or cwd", ErrNotFound)
	}
	var candidates []string
	for _, root := range roots {
		brain := filepath.Join(root, "brain")
		entries, err := os.ReadDir(brain)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				for _, name := range []string{"transcript.jsonl", "transcript_full.jsonl"} {
					p := filepath.Join(brain, e.Name(), ".system_generated", "logs", name)
					if existsFile(p) && sessionCwdMatches(p, cwd) {
						candidates = append(candidates, p)
					}
				}
			}
		}
		if convs, err := os.ReadDir(filepath.Join(root, "conversations")); err == nil {
			for _, e := range convs {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				p := filepath.Join(root, "conversations", e.Name())
				if sessionCwdMatches(p, cwd) {
					candidates = append(candidates, p)
				}
			}
		}
	}
	if p := newestFile(candidates); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%w: agy cwd %s", ErrNotFound, cwd)
}

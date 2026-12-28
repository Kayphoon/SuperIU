package harness

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const uuidText = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`

var (
	rolloutPath  = regexp.MustCompile(`/sessions/\d{4}/\d{2}/\d{2}/rollout-[^/]*-(` + uuidText + `)\.jsonl$`)
	presencePath = regexp.MustCompile(`^(.+)/presence/(` + uuidText + `)\.lock$`)
)

// source is one session record that certainly belongs to a terminal.
type source struct{ file, id string }

// record finds the session a terminal is in. Claude and Pi were started with
// an ID of ours. Codex and agy keep a file of their session open, so the
// process itself answers. The newest file of a folder is never a guess here,
// because two terminals can share the folder.
func (h hcHandle) record() (source, error) {
	switch h.Agent {
	case "codex", "agy":
		return openSource("/proc", h.Agent, h.PID, h.Root)
	}
	file, id, err := h.recordFile()
	return source{file, id}, err
}

func openSource(proc, agent string, pid int64, root string) (source, error) {
	var found []source
	for _, target := range openFiles(proc, pid) {
		var s source
		switch agent {
		case "codex":
			m := rolloutPath.FindStringSubmatch(target)
			if m == nil || !mainRollout(target, m[1], root) {
				continue
			}
			s = source{target, m[1]}
		case "agy":
			m := presencePath.FindStringSubmatch(target)
			if m == nil {
				continue
			}
			s = source{filepath.Join(m[1], "brain", strings.ToLower(m[2]), ".system_generated/logs/transcript.jsonl"), m[2]}
		}
		if !slices.Contains(found, s) {
			found = append(found, s)
		}
	}
	if len(found) != 1 || !ownFile(found[0].file) {
		return source{}, fmt.Errorf("%w: %d open sessions", errRecord, len(found))
	}
	return found[0], nil
}

func ownFile(path string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && sys.Uid == uint32(os.Geteuid())
}

// openFiles lists what a process and its descendants have open. The npm
// launchers of Codex run the real program as a child.
func openFiles(proc string, pid int64) []string {
	var out []string
	queue, seen := []string{strconv.FormatInt(pid, 10)}, map[string]bool{}
	for len(queue) > 0 && len(seen) < 64 {
		id := queue[0]
		queue = queue[1:]
		if pid <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		dir := filepath.Join(proc, id)
		fds, _ := os.ReadDir(filepath.Join(dir, "fd"))
		for _, fd := range fds {
			if target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil && strings.HasPrefix(target, "/") {
				out = append(out, target)
			}
		}
		tasks, _ := os.ReadDir(filepath.Join(dir, "task"))
		for _, task := range tasks {
			b, _ := os.ReadFile(filepath.Join(dir, "task", task.Name(), "children"))
			queue = append(queue, strings.Fields(string(b))...)
		}
	}
	return out
}

func firstRow(path string) (object, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, 4<<20)).ReadString('\n')
	if err != nil {
		return nil, err // still being written
	}
	return decode([]byte(line))
}

// mainRollout rejects the records of Codex's own helpers, such as the approval
// reviewer and subagents, which run inside the same process.
func mainRollout(path, id, root string) bool {
	row, err := firstRow(path)
	if err != nil || row.str("type") != "session_meta" {
		return false
	}
	meta := row.obj("payload")
	if src := meta.obj("source"); src != nil && (src["subagent"] != nil || src["internal"] != nil) {
		return false
	}
	switch meta.str("thread_source") {
	case "subagent", "guardian_review", "memory_consolidation":
		return false
	}
	return strings.EqualFold(meta.str("id"), id) && meta.str("cwd") == root
}

var flags = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// hasFlag asks an installed CLI once whether it knows an option.
func hasFlag(program, flag string) bool {
	st, err := os.Stat(program)
	if err != nil {
		return false
	}
	key := fmt.Sprintf("%s\x00%d\x00%s", program, st.ModTime().UnixNano(), flag)
	flags.Lock()
	defer flags.Unlock()
	if known, ok := flags.m[key]; ok {
		return known
	}
	cmd := exec.Command(program, "--help")
	cmd.WaitDelay = time.Second
	timer := time.AfterFunc(8*time.Second, func() { cmd.Process.Kill() })
	out, err := cmd.CombinedOutput()
	if timer.Stop(); err != nil && len(out) == 0 {
		return false // Ask again next time.
	}
	flags.m[key] = strings.Contains(string(out), flag)
	return flags.m[key]
}

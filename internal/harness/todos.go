package harness

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Todo is one step of an agent's own checklist.
type Todo struct {
	Text  string
	State string // pending, working, done
}

// checklist follows one record. Claude changes single tasks, so the whole
// record counts, but every line is read only once.
type checklist struct {
	offset int64
	mark   string
	list   []Todo
	ids    []string          // task IDs beside list, for Claude's Task tools
	open   map[string]string // tool call to the subject of a task being created
}

var checklists = struct {
	sync.Mutex
	m map[string]*checklist
}{m: map[string]*checklist{}}

var (
	todoHints  = [][]byte{[]byte("TaskCreate"), []byte("TaskUpdate"), []byte("Task #"), []byte("odoWrite"), []byte("todo"), []byte("update_plan"), []byte("update_steps")}
	taskNumber = regexp.MustCompile(`Task #(\w+)`)
)

func fileTodos(agent, file string) []Todo {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	checklists.Lock()
	defer checklists.Unlock()
	c := checklists.m[file]
	if c != nil && c.offset > 0 {
		if now, err := mark(f, "", c.offset); err != nil || c.offset > st.Size() || now != c.mark {
			c = nil
		}
	}
	if c == nil {
		if len(checklists.m) > 512 {
			clear(checklists.m)
		}
		c = &checklist{open: map[string]string{}}
		checklists.m[file] = c
	}
	if c.offset < st.Size() {
		in := bufio.NewReaderSize(io.NewSectionReader(f, c.offset, st.Size()-c.offset), 256<<10)
		for {
			line, err := in.ReadBytes('\n')
			if err != nil {
				break
			}
			c.offset += int64(len(line))
			if slices.ContainsFunc(todoHints, func(h []byte) bool { return bytes.Contains(line, h) }) || len(c.open) > 0 {
				if row, err := decode(line); err == nil {
					c.read(agent, row)
				}
			}
		}
		c.mark, _ = mark(f, "", c.offset)
	}
	return slices.Clone(c.list)
}

func todoState(s string) string {
	switch strings.ToLower(s) {
	case "completed", "done", "complete":
		return "done"
	case "in_progress", "in-progress", "working", "active":
		return "working"
	}
	return "pending"
}

func (c *checklist) read(agent string, row object) {
	switch agent {
	case "claude":
		if row["isSidechain"] == true {
			return
		}
		for _, b := range objects(row.obj("message").list("content")) {
			switch b.str("type") {
			case "tool_use":
				c.call(b.str("name"), b.str("id"), b.obj("input"))
			case "tool_result":
				subject, ok := c.open[b.str("tool_use_id")]
				if !ok {
					continue
				}
				delete(c.open, b.str("tool_use_id"))
				if m := taskNumber.FindStringSubmatch(outcome(b["content"], false).Text); m != nil && b["is_error"] != true {
					c.list, c.ids = append(c.list, Todo{subject, "pending"}), append(c.ids, m[1])
				}
			}
		}
	case "codex":
		p := row.obj("payload")
		if input, err := decode([]byte(p.str("arguments"))); err == nil && p.str("type") == "function_call" {
			c.call(p.str("name"), "", input)
		}
	case "pi":
		for _, b := range objects(row.obj("message").list("content")) {
			if b.str("type") == "toolCall" {
				c.call(b.str("name"), "", b.obj("arguments"))
			}
		}
	case "agy":
		for _, b := range objects(row.list("tool_calls")) {
			c.call(b.str("name"), "", b.obj("args"))
		}
	}
}

func (c *checklist) call(name, id string, in object) {
	switch name {
	case "TaskCreate":
		if subject := in.str("subject", "title"); subject != "" && id != "" {
			c.open[id] = subject
		}
		return
	case "TaskUpdate":
		i := slices.Index(c.ids, in.str("taskId", "task_id"))
		if i < 0 {
			return
		}
		if in.str("status") == "deleted" {
			c.list, c.ids = slices.Delete(c.list, i, i+1), slices.Delete(c.ids, i, i+1)
			return
		}
		if s := in.str("status"); s != "" {
			c.list[i].State = todoState(s)
		}
		if s := in.str("subject"); s != "" {
			c.list[i].Text = s
		}
		return
	case "TodoWrite", "todo_write", "todowrite", "update_plan", "update_steps", "todo":
	default:
		return
	}
	for _, key := range []string{"todos", "plan", "steps"} {
		if _, ok := in[key].([]any); !ok {
			continue
		}
		var list []Todo
		for _, item := range objects(in.list(key)) {
			if text := item.str("content", "step", "title", "text"); text != "" {
				list = append(list, Todo{text, todoState(item.str("status", "state"))})
			}
		}
		c.list, c.ids = list, nil
		return
	}
}

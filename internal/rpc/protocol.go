// Package rpc defines the client-neutral SuperIU protocol. Operations address
// server-owned projects/threads; a terminal handle never crosses the boundary.
package rpc

import (
	"encoding/json"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
)

const Endpoint = "/v1/rpc"

// Protocol lets a newer client recognise an older superiud, which rejects
// fields that it does not know and leaves this at zero.
const Protocol = 3

// Request stays comparable, and every field is optional.
type Request struct {
	Op, Project, Feature, Thread                     string
	Name, Root, Instructions, Memory                 string
	Title, Notes, Status, Agent, Text, Key, Revision string
	Archived                                         bool

	// Cursor makes watch return at once when it is not the newest.
	Cursor string `json:",omitempty"`
	// After asks messages for what follows the Next of an earlier answer.
	After string `json:",omitempty"`
	// Item names one queued message for resend and discard.
	Item string `json:",omitempty"`
	// ID names one memory note for the WebUI editMemory operation.
	ID string `json:",omitempty"`
	// Session and Event come from a CLI hook on the same machine.
	Session string `json:",omitempty"`
	Event   string `json:",omitempty"`
	Note    *Note  `json:",omitempty"`
	// Terminal is supplied by hc to the calling lead or worker.
	Terminal string `json:",omitempty"`
	// Project tools use exact strings and a single atomic batch of paths.
	Old   string    `json:",omitempty"`
	New   string    `json:",omitempty"`
	Paths *[]string `json:",omitempty"`

	// Rev is the version of the project or task that an edit began from.
	Rev int64 `json:",omitempty"`
	// RequestID makes a write happen once. Retry asks for the first outcome
	// after a lost answer, with the newest Cursor the client has seen.
	RequestID string `json:",omitempty"`
	Retry     bool   `json:",omitempty"`

	Model    string `json:",omitempty"`
	Effort   string `json:",omitempty"`
	Dispatch string `json:",omitempty"`
	ReadOnly bool   `json:",omitempty"`
	// Pinned is the new state for pin.
	Pinned bool `json:",omitempty"`
	// Choice is the option of an answer, counted from 0.
	Choice string `json:",omitempty"`
	// TidyOff is the new state for autoTidy. tidy runs now, undoTidy takes
	// back the run named by Item, dropDigest takes the line in Text out.
	TidyOff bool `json:",omitempty"`
	// Path names one changed file for output or one context reference.
	Path  string `json:",omitempty"`
	Limit int    `json:",omitempty"`

	// Content is the complete replacement text for writeFile.
	Content string `json:",omitempty"`
	// Query is the case-insensitive keyword for searchMessages.
	Query string `json:",omitempty"`
}

// Reads tells which operations change nothing and can be repeated freely.
func (q Request) Reads() bool {
	switch q.Op {
	case "snapshot", "dirs", "screen", "messages", "watch", "task", "output", "projectDiff", "readFile", "searchMessages", "mcpInfo", "mcpRead":
		return true
	}
	return false
}

// Task is what a task's page shows beyond the live view.
type Task struct {
	Summary string
	Outputs []Output `json:",omitempty"`
	// Dirty: some of this is in no commit yet.
	Dirty bool `json:",omitempty"`
}

// Output is one thing a thread made: a changed file or a pull request.
type Output struct {
	Thread, Path   string
	Kind           string // code, doc, image, binary, link
	Status         string `json:",omitempty"`
	Added, Removed int    `json:",omitempty"`
	Preview        string `json:",omitempty"`
}

// Live is what superiud can see of one thread right now. Clients only show it.
type Live struct {
	Thread string
	// State: starting, working, needs_you, done, idle, error, ended, unknown.
	State string
	Since int64  `json:",omitempty"` // ms
	Step  string `json:",omitempty"`
	Reply string `json:",omitempty"`
	// Ask is the choice on screen. Terminal means that the wait can only be
	// ended in the terminal view, for example by signing in.
	Ask      *harness.Ask        `json:",omitempty"`
	Terminal bool                `json:",omitempty"`
	Queue    []projects.Outgoing `json:",omitempty"`
	Todos    []harness.Todo      `json:",omitempty"`
	// Size grows with the session record: fetch messages again when it moves.
	Size int64 `json:",omitempty"`
}

type Response struct {
	State                     *projects.State
	Revision, ID, Text, Error string
	Messages                  []harness.Message
	Dirs                      []string
	Root                      string

	Protocol int             `json:",omitempty"`
	Cursor   string          `json:",omitempty"`
	Live     map[string]Live `json:",omitempty"`
	// Next, Reset and More belong to Messages. See harness.Page.
	Next  string `json:",omitempty"`
	Reset bool   `json:",omitempty"`
	More  bool   `json:",omitempty"`
	Task  *Task  `json:",omitempty"`
	// Kind and Data describe an output. Data is set for a picture.
	Kind string `json:",omitempty"`
	Data []byte `json:",omitempty"`
	// Delivery of a send: sent, queued in the CLI, waiting on disk because the
	// CLI is not ready, or uncertain.
	Delivery string `json:",omitempty"`

	// MCP memory fields.
	CanWrite    bool     `json:",omitempty"`
	Handwritten []string `json:",omitempty"`
	MemoryNotes []string `json:",omitempty"`
	DigestLines []string `json:",omitempty"`

	// GitStatus is promoted to the top level for projectDiff only.
	*GitStatus `json:",omitempty"`
	// ReadFileResult is promoted to the top level for readFile only.
	*ReadFileResult `json:",omitempty"`
	// WriteFileResult is promoted to the top level for writeFile only.
	*WriteFileResult `json:",omitempty"`
	// SearchMessagesResult is promoted to the top level for searchMessages only.
	*SearchMessagesResult `json:",omitempty"`
}

// MarshalJSON promotes the embedded result structs to the top level while
// avoiding field-name collisions between their camelCase JSON tags (readFile
// and writeFile both expose filePath).
func (r Response) MarshalJSON() ([]byte, error) {
	type plain Response
	base := plain(r)
	base.GitStatus = nil
	base.ReadFileResult = nil
	base.WriteFileResult = nil
	base.SearchMessagesResult = nil
	raw, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	merge := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		for k, val := range m {
			fields[k] = val
		}
		return nil
	}
	if r.GitStatus != nil {
		if err := merge(r.GitStatus); err != nil {
			return nil, err
		}
	}
	if r.ReadFileResult != nil {
		if err := merge(r.ReadFileResult); err != nil {
			return nil, err
		}
	}
	if r.WriteFileResult != nil {
		if err := merge(r.WriteFileResult); err != nil {
			return nil, err
		}
	}
	if r.SearchMessagesResult != nil {
		if err := merge(r.SearchMessagesResult); err != nil {
			return nil, err
		}
	}
	return json.Marshal(fields)
}

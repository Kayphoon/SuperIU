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
	// Item names one queued message for queue operations and status.
	Item string `json:",omitempty"`
	// ConfirmInterrupt is set only after the user explicitly chooses to
	// interrupt the current turn for an engine without lossless steering.
	ConfirmInterrupt bool `json:",omitempty"`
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
	// SubPath and MaxEntries belong to listProjectFiles.
	SubPath    string `json:",omitempty"`
	MaxEntries int    `json:",omitempty"`
}

// Reads tells which operations change nothing and can be repeated freely.
func (q Request) Reads() bool {
	switch q.Op {
	case "snapshot", "dirs", "screen", "messages", "watch", "task", "output", "projectDiff", "readFile", "listProjectFiles", "searchMessages", "mcpInfo", "mcpRead", "queueStatus":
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
	Ask      *harness.Ask `json:",omitempty"`
	Terminal bool         `json:",omitempty"`
	// NeedsApproval marks a real permission request. With Ask it mirrors
	// Ask.Approval; with only a terminal dialog (Pi's Allow/Deny selector)
	// it is detected read-only and must still be handled in the terminal.
	NeedsApproval bool                `json:",omitempty"`
	Queue         []projects.Outgoing `json:",omitempty"`
	QueuePaused   bool                `json:",omitempty"`
	// QueueProjectHeld reports that the project's queue is held while a project-level wait is active.
	QueueProjectHeld bool `json:",omitempty"`
	// QueueRecoverError explains a blocked queue recovery that needs explicit retry.
	QueueRecoverError string         `json:",omitempty"`
	Todos             []harness.Todo `json:",omitempty"`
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
	// Delivery of a send/queue item: sent, waiting, queued, sending,
	// uncertain, delivered, discarded, edited, resumed, never, absent, or
	// unknown.
	Delivery string `json:",omitempty"`
	// Receipt is the durable terminal outcome when Delivery is delivered or
	// discarded.
	Receipt *projects.QueueReceipt `json:",omitempty"`

	// MCP memory fields.
	CanWrite    bool     `json:",omitempty"`
	Handwritten []string `json:",omitempty"`
	MemoryNotes []string `json:",omitempty"`
	DigestLines []string `json:",omitempty"`

	// The optional WebUI result structs are flattened to the top level by
	// MarshalJSON for their respective RPCs.
	GitStatus              *GitStatus              `json:"-"`
	ReadFileResult         *ReadFileResult         `json:"-"`
	ListProjectFilesResult *ListProjectFilesResult `json:"-"`
	WriteFileResult        *WriteFileResult        `json:"-"`
	SearchMessagesResult   *SearchMessagesResult   `json:"-"`
}

// MarshalJSON flattens the optional WebUI result structs into the top level
// while avoiding field-name collisions between their camelCase JSON tags.
func (r Response) MarshalJSON() ([]byte, error) {
	type alias Response
	base, err := json.Marshal(alias(r))
	if err != nil {
		return nil, err
	}
	if r.GitStatus == nil && r.ReadFileResult == nil && r.ListProjectFilesResult == nil &&
		r.WriteFileResult == nil && r.SearchMessagesResult == nil {
		return base, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(base, &fields); err != nil {
		return nil, err
	}
	merge := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var extra map[string]json.RawMessage
		if err := json.Unmarshal(raw, &extra); err != nil {
			return err
		}
		for k, value := range extra {
			fields[k] = value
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
	if r.ListProjectFilesResult != nil {
		if err := merge(r.ListProjectFilesResult); err != nil {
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

// UnmarshalJSON restores both the base fields and the flattened WebUI result
// structs into their typed pointers.
func (r *Response) UnmarshalJSON(data []byte) error {
	type alias Response
	var base alias
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	*r = Response(base)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	has := func(k string) bool { _, ok := raw[k]; return ok }
	switch {
	case has("bytesWritten") || has("saved"):
		var v WriteFileResult
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.WriteFileResult = &v
	case has("filePath") || has("content") || has("binary") || has("totalLines"):
		var v ReadFileResult
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.ReadFileResult = &v
	case has("branch") || has("ahead") || has("behind"):
		var v GitStatus
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.GitStatus = &v
	case has("files") && has("truncated"):
		var v ListProjectFilesResult
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.ListProjectFilesResult = &v
	case has("results"):
		var v SearchMessagesResult
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.SearchMessagesResult = &v
	}
	return nil
}

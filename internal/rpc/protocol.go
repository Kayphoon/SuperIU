// Package rpc defines the client-neutral SuperIU protocol. Operations address
// server-owned projects/threads; a terminal handle never crosses the boundary.
package rpc

import (
	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
)

const Endpoint = "/v1/rpc"

// Protocol lets a newer client recognise an older superiud, which rejects
// fields that it does not know and leaves this at zero.
const Protocol = 2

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
	// Session and Event come from a CLI hook on the same machine.
	Session string `json:",omitempty"`
	Event   string `json:",omitempty"`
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
	// Delivery of a send: sent, queued or uncertain.
	Delivery string `json:",omitempty"`
}

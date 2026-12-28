// Package rpc defines the client-neutral SuperIU protocol. Operations address
// server-owned projects/threads; a terminal handle never crosses the boundary.
package rpc

import (
	"github.com/Kayphoon/SuperIU/next/internal/harness"
	"github.com/Kayphoon/SuperIU/next/internal/projects"
)

const Endpoint = "/v1/rpc"

type Request struct {
	Op, Project, Feature, Thread                     string
	Name, Root, Instructions, Memory                 string
	Title, Notes, Status, Agent, Text, Key, Revision string
	Archived                                         bool
}

type Response struct {
	State                     *projects.State
	Revision, ID, Text, Error string
	Messages                  []harness.Message
	Dirs                      []string
	Root                      string
}

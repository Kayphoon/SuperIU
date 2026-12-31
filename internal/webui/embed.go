// Package webui provides the desktop WebUI shell for SuperIU: an embedded
// frontend, a loopback HTTP/SSE bridge, a rich mock backend and a real
// superiud RPC backend.
package webui

import (
	"embed"
	"io/fs"
)

// distFS holds the compiled frontend. A placeholder dist/index.html is checked
// in so `go build ./internal/webui` works in a clean checkout before npm runs.
//
//go:embed all:dist
var distFS embed.FS

// DistFS returns the embedded frontend rooted at dist/.
func DistFS() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

//go:build !embedspa

package web

import "io/fs"

// DistFS returns nil when the binary is built without the embedspa tag —
// no web/dist required, so `go build`/`go install` work from a clean clone.
// The API serves no SPA in this mode; CLI, MCP server, serve, and migrations
// all work normally. The Docker image builds with -tags embedspa for the UI.
func DistFS() fs.FS {
	return nil
}

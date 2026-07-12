//go:build embedspa

package web

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFS embed.FS

// DistFS returns the embedded React build filesystem.
// Returns nil if the dist directory is empty (dev mode).
func DistFS() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil
	}
	// Check if index.html exists
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}

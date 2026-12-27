// Package spa serves the embedded web UI.
package spa

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	// The files Vite names by a hash of their content live here. A name never
	// changes meaning, so a browser may keep one for good.
	assetsPrefix = "/assets/"
	// Written by the web build with the build's id. An open page asks for it
	// to learn whether a newer build is being served, so it is never cached.
	buildFile = "/build.json"

	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
	cacheNever      = "no-store"
)

// Handler serves a Single Page Application from the given filesystem: a file
// when the path names one, otherwise index.html, so that the client's router
// can take the path. API routes (/api/ and /health) are not handled here.
//
// What a browser may cache decides whether a reload after a deploy gets the
// new build:
//
//   - index.html, under any path, is revalidated on every load (no-cache, with
//     an ETag), because it names the build's scripts and stylesheets.
//   - a file under /assets/ is immutable.
//   - a path under /assets/ with no file is a 404, never index.html: a page
//     from an older build asking for a script that is gone must see a failed
//     load, not HTML served as a script.
//   - build.json is no-store.
func Handler(fsys fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(fsys))

	index, _ := fs.ReadFile(fsys, "index.html")
	sum := sha256.Sum256(index)
	indexTag := `"` + hex.EncodeToString(sum[:8]) + `"`

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", cacheRevalidate)
		w.Header().Set("ETag", indexTag)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(index))
	}

	return func(w http.ResponseWriter, r *http.Request) {
		// Don't serve SPA for API or health routes
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" {
			http.NotFound(w, r)
			return
		}

		clean := path.Clean("/" + r.URL.Path)
		isFile := false
		if name := strings.TrimPrefix(clean, "/"); name != "" && name != "index.html" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				isFile = true
			}
		}

		switch {
		case isFile && strings.HasPrefix(clean, assetsPrefix):
			w.Header().Set("Cache-Control", cacheImmutable)
		case isFile && clean == buildFile:
			w.Header().Set("Cache-Control", cacheNever)
		case isFile:
			w.Header().Set("Cache-Control", cacheRevalidate)
		case clean == buildFile, clean+"/" == assetsPrefix, strings.HasPrefix(clean, assetsPrefix):
			// A build without the file, or an asset of another build.
			w.Header().Set("Cache-Control", cacheNever)
			http.NotFound(w, r)
			return
		default:
			serveIndex(w, r)
			return
		}
		r.URL.Path = clean
		fileServer.ServeHTTP(w, r)
	}
}

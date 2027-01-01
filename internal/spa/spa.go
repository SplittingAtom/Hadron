// Package spa serves the embedded web UI.
package spa

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/splittingatom/hadron/internal/compress"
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
//
// Scripts, stylesheets, SVG images and index.html go out gzip-encoded to a
// client that accepts it. Each is compressed once, when it is first asked for,
// and kept: the server starts without waiting for it, whatever the number of
// files. A request for a range gets the plain file's, because a range counts
// the bytes of the form that is sent.
func Handler(fsys fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(fsys))

	index, _ := fs.ReadFile(fsys, "index.html")
	sum := sha256.Sum256(index)
	indexTag := `"` + hex.EncodeToString(sum[:8]) + `"`
	indexZipTag := `"` + hex.EncodeToString(sum[:8]) + `-gzip"`
	files := &zipped{fsys: fsys}

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", cacheRevalidate)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if body := files.forRequest(w, r, "index.html"); body != nil {
			w.Header().Set("ETag", indexZipTag)
			serveZipped(w, r, "", body)
			return
		}
		w.Header().Set("ETag", indexTag)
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
		if body := files.forRequest(w, r, strings.TrimPrefix(clean, "/")); body != nil {
			serveZipped(w, r, clean, body)
			return
		}
		r.URL.Path = clean
		fileServer.ServeHTTP(w, r)
	}
}

// zipped holds the gzip form of the files that have been asked for.
type zipped struct {
	fsys  fs.FS
	files sync.Map // name to func() []byte
}

// forRequest returns the gzip form of a file when that is what the request
// gets, and nil when it gets the plain one. It sets Vary on either.
func (z *zipped) forRequest(w http.ResponseWriter, r *http.Request, name string) []byte {
	switch path.Ext(name) {
	case ".js", ".css", ".svg", ".html":
	default: // fonts and images are compressed as they are
		return nil
	}
	compress.AddVary(w.Header())
	if r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Range") != "" || !compress.AcceptsGzip(r.Header) {
		return nil
	}
	// Requests that come while a file is being compressed wait for it.
	once, ok := z.files.Load(name)
	if !ok {
		once, _ = z.files.LoadOrStore(name, sync.OnceValue(func() []byte { return zip(z.fsys, name) }))
	}
	return once.(func() []byte)()
}

// zip compresses a file as far as gzip does, or returns nil when that does not
// make it smaller or the file cannot be read, which the plain form then says.
func zip(fsys fs.FS, name string) []byte {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // an error is a level that does not exist
	_, _ = gz.Write(raw)                                     // a bytes.Buffer takes everything
	_ = gz.Close()
	if out.Len() >= len(raw) {
		return nil
	}
	return bytes.Clone(out.Bytes()) // without the buffer's spare room
}

// serveZipped answers with the gzip form of a file. The type is set, or comes
// from the name as it does for the plain file.
func serveZipped(w http.ResponseWriter, r *http.Request, name string, body []byte) {
	w.Header().Set("Content-Encoding", "gzip")
	// ServeContent leaves the length out when there is an encoding.
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

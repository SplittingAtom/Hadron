package spa

import (
	"io/fs"
	"net/http"
	"strings"
)

// Handler serves a Single Page Application from the given filesystem.
// It serves static files if found, otherwise falls back to index.html
// for client-side routing. API routes (paths starting with /api/ or /health)
// are not handled by this handler.
func Handler(fsys fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(fsys))

	return func(w http.ResponseWriter, r *http.Request) {
		// Don't serve SPA for API or health routes
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" {
			http.NotFound(w, r)
			return
		}

		// Try to serve the file directly
		path := r.URL.Path
		if path == "/" {
			path = "/index.html"
		}

		// Check if file exists
		cleanPath := strings.TrimPrefix(path, "/")
		if _, err := fs.Stat(fsys, cleanPath); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}

		// Fallback to index.html for SPA routing
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	}
}

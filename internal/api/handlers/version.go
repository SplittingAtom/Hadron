package handlers

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/version"
)

// VersionHandler reports which build is running.
type VersionHandler struct{}

func NewVersionHandler() *VersionHandler {
	return &VersionHandler{}
}

// Get returns the version and the git commit the binary was built from.
func (h *VersionHandler) Get(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusOK, version.Get())
}

package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/splittingatom/hadron/internal/version"
)

// TestVersionIsReported covers the two places a deployment's build can be read.
func TestVersionIsReported(t *testing.T) {
	// The real values are set at link time; set them here to prove the
	// endpoints report what was linked in and not a constant.
	oldVersion, oldCommit := version.Version, version.Commit
	version.Version, version.Commit = "v9.9.9", "0123456789abcdef0123456789abcdef01234567"
	t.Cleanup(func() { version.Version, version.Commit = oldVersion, oldCommit })

	ts := newTestServer(t)

	t.Run("GET /api/v1/version", func(t *testing.T) {
		var got version.Info
		ts.do(http.MethodGet, "/api/v1/version", "", nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got != version.Get() {
			t.Errorf("version = %+v, want %+v", got, version.Get())
		}
	})

	t.Run("GET /health", func(t *testing.T) {
		resp := ts.do(http.MethodGet, "/health", "", nil).expectStatus(t, http.StatusOK)
		var got map[string]string
		if err := json.Unmarshal(resp.Body, &got); err != nil {
			t.Fatalf("decode: %v; body: %s", err, resp.Body)
		}
		if got["status"] != "ok" || got["version"] != "v9.9.9" || got["commit"] != version.Commit {
			t.Errorf("health = %v, want status ok with the linked version and commit", got)
		}
	})
}

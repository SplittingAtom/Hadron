package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A project's slug is its address, so one that would not open is refused, and
// what has always opened is still taken.
func TestProjectAddressOpens(t *testing.T) {
	ts := newTestServer(t)
	create := func(slug string) *apiResponse {
		return ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{"name": "Address", "slug": slug, "code": uniqueCode()}, ts.browserHeaders())
	}
	for _, bad := range []string{"a/b-testing", "a b", "what?", "a#1", "50%", `a\b`, "a\nb", ".", ".."} {
		code, message := errorOf(t, create(bad).expectStatus(t, http.StatusBadRequest))
		if code != "BAD_REQUEST" || !strings.Contains(message, "slug") || !strings.Contains(message, "address") {
			t.Errorf("slug %q: %s: %s", bad, code, message)
		}
	}
	suffix := strings.ToLower(uniqueCode())
	for _, good := range []string{"plain-", "Old_Name.", "東京-"} {
		slug := good + suffix
		create(slug).expectStatus(t, http.StatusCreated)
		ts.do(http.MethodGet, "/api/v1/projects/"+url.PathEscape(slug), "", nil).expectStatus(t, http.StatusOK)
	}
}

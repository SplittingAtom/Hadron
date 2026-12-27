package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/splittingatom/hadron/internal/api"
)

// The web UI as the web build leaves it: index.html, the files Vite names by
// content hash under assets/, and build.json with the build's id.
var uiBuild = fstest.MapFS{
	"index.html":            {Data: []byte(`<!doctype html><html><head><meta name="hadron-build" content="abc123"></head></html>`)},
	"assets/index-Ab12.js":  {Data: []byte(`console.log("hadron")`)},
	"assets/index-Cd34.css": {Data: []byte(`body{}`)},
	"build.json":            {Data: []byte(`{"id":"abc123"}`)},
	"vite.svg":              {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
}

func newUIServer(t *testing.T) *httptest.Server {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	srv := httptest.NewServer(api.BuildRouter(testPool, uiBuild))
	t.Cleanup(srv.Close)
	return srv
}

func getUI(t *testing.T, srv *httptest.Server, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

// A reload after a deploy gets the new build only if the browser asks again
// for index.html, and an open page learns of the deploy only if build.json is
// never cached.
func TestWebUICaching(t *testing.T) {
	srv := newUIServer(t)

	cases := []struct {
		name, path  string
		status      int
		cache       string
		contentType string
		isIndex     bool
	}{
		{"the root is index.html, revalidated", "/", 200, "no-cache", "text/html", true},
		{"a page's path is index.html, revalidated", "/projects/demo/board", 200, "no-cache", "text/html", true},
		{"index.html by name", "/index.html", 200, "no-cache", "text/html", true},
		{"a hashed script is immutable", "/assets/index-Ab12.js", 200, "public, max-age=31536000, immutable", "javascript", false},
		{"a hashed stylesheet is immutable", "/assets/index-Cd34.css", 200, "public, max-age=31536000, immutable", "text/css", false},
		{"a missing asset is a 404, not the page", "/assets/index-Zz99.js", 404, "no-store", "", false},
		{"a missing asset in a folder is a 404", "/assets/chunks/gone.css", 404, "no-store", "", false},
		{"the assets folder is not listed", "/assets/", 404, "no-store", "", false},
		{"the assets folder without the slash", "/assets", 404, "no-store", "", false},
		{"a path that climbs out of assets", "/assets/../build.json", 200, "no-store", "application/json", false},
		{"build.json is never stored", "/build.json", 200, "no-store", "application/json", false},
		{"another file is revalidated", "/vite.svg", 200, "no-cache", "image/svg+xml", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := getUI(t, srv, tc.path, nil)
			if resp.StatusCode != tc.status {
				t.Fatalf("GET %s = %d, want %d", tc.path, resp.StatusCode, tc.status)
			}
			if got := resp.Header.Get("Cache-Control"); got != tc.cache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.cache)
			}
			if got := resp.Header.Get("Content-Type"); !strings.Contains(got, tc.contentType) {
				t.Errorf("Content-Type = %q, want it to contain %q", got, tc.contentType)
			}
			if isIndex := strings.Contains(body, "<!doctype html>"); isIndex != tc.isIndex {
				t.Errorf("served index.html = %v, want %v (body %q)", isIndex, tc.isIndex, body)
			}
		})
	}

	t.Run("build.json carries the build's id", func(t *testing.T) {
		_, body := getUI(t, srv, "/build.json", nil)
		if body != `{"id":"abc123"}` {
			t.Errorf("build.json = %q", body)
		}
	})

	t.Run("index.html answers 304 to its own ETag", func(t *testing.T) {
		first, _ := getUI(t, srv, "/", nil)
		tag := first.Header.Get("ETag")
		if tag == "" {
			t.Fatal("index.html has no ETag")
		}
		again, body := getUI(t, srv, "/projects", map[string]string{"If-None-Match": tag})
		if again.StatusCode != http.StatusNotModified || body != "" {
			t.Errorf("revalidation = %d with body %q, want 304 and no body", again.StatusCode, body)
		}
		if got := again.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("Cache-Control on the 304 = %q, want no-cache", got)
		}
	})

	t.Run("the API is not answered with the page", func(t *testing.T) {
		resp, body := getUI(t, srv, "/api/v1/no-such-route", nil)
		if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "<!doctype html>") {
			t.Errorf("GET /api/v1/no-such-route = %d %q, want a 404 that is not index.html", resp.StatusCode, body)
		}
	})
}

// A build from before build.json existed, or a broken one: the page's check
// must get a 404 it can read as "unknown", not index.html.
func TestWebUIWithoutBuildFile(t *testing.T) {
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	srv := httptest.NewServer(api.BuildRouter(testPool, fstest.MapFS{"index.html": uiBuild["index.html"]}))
	t.Cleanup(srv.Close)

	resp, body := getUI(t, srv, "/build.json", nil)
	if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "<!doctype html>") {
		t.Errorf("GET /build.json = %d %q, want a 404 that is not index.html", resp.StatusCode, body)
	}
}

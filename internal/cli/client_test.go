package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTheAddressMayEndInASlash(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { path = r.URL.Path }))
	defer srv.Close()
	t.Setenv("HADRON_API_KEY", "k")
	for _, end := range []string{"", "/", "//"} {
		t.Setenv("HADRON_API_URL", srv.URL+end)
		fromEnv, err := NewClient()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []*Client{fromEnv, NewClientWithConfig(srv.URL+end, "k")} {
			if _, err := c.do(http.MethodGet, "/api/v1/projects", nil); err != nil || path != "/api/v1/projects" {
				t.Errorf("with %q: asked for %q, %v", end, path, err)
			}
		}
	}
}

package githubsync

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// GitHub compresses its answers to a client that says it takes them, which
// Go's does by itself as long as nobody sets the header.
func TestTheClientReadsCompressedAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding = %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_ = json.NewEncoder(gz).Encode([]map[string]int{{"number": 7}})
		_ = gz.Close()
	}))
	defer srv.Close()
	client, err := NewClient(srv.URL, "t", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var out []pullRequest
	if err := client.get(context.Background(), "pulls", nil, &out); err != nil || len(out) != 1 || out[0].Number != 7 {
		t.Errorf("read %v, %v", out, err)
	}
}

package cli

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The server compresses large answers to a client that says it takes them,
// which Go's does by itself as long as nobody sets the header.
func TestTheClientReadsCompressedAnswers(t *testing.T) {
	want := strings.Repeat("a long ticket ", 500)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding = %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_ = json.NewEncoder(gz).Encode(map[string]string{"data": want})
		_ = gz.Close()
	}))
	defer srv.Close()
	raw, err := NewClientWithConfig(srv.URL, "key").Get("/")
	var got string
	if err != nil || json.Unmarshal(raw, &got) != nil || got != want {
		t.Errorf("read %d bytes, %v", len(raw), err)
	}
}

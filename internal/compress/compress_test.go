package compress

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAcceptsGzip(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  bool
	}{
		{nil, false},
		{[]string{""}, false},
		{[]string{"gzip"}, true},
		{[]string{"GZIP"}, true},
		{[]string{"x-gzip"}, true},
		{[]string{"gzip, deflate, br, zstd"}, true},
		{[]string{"br;q=1.0, gzip;q=0.8, *;q=0.1"}, true},
		{[]string{"gzip ; Q=0.5"}, true},
		{[]string{"deflate", "gzip"}, true},
		{[]string{"*"}, true},
		{[]string{"br, *;q=0.1"}, true},
		{[]string{"gzip;q=0"}, false},
		{[]string{"gzip;q=0.000"}, false},
		{[]string{"gzip; q=0, *"}, false},
		{[]string{"*;q=0"}, false},
		{[]string{"*;q=0, gzip"}, true},
		{[]string{"identity"}, false},
		{[]string{"identity, gzip;q=0.5"}, false},
		{[]string{"identity;q=0.5, gzip"}, true},
		{[]string{"identity;q=0, gzip;q=0.1"}, true},
		{[]string{"br"}, false},
		{[]string{"not-gzip, gzipped"}, false},
		{[]string{"gzip;q=much"}, false},
		{[]string{"gzip;q=NaN"}, false},
		{[]string{"gzip;q=2"}, false},
		{[]string{"gzip;level=1"}, false},
	} {
		if got := AcceptsGzip(http.Header{"Accept-Encoding": tc.lines}); got != tc.want {
			t.Errorf("AcceptsGzip(%q) = %v, want %v", tc.lines, got, tc.want)
		}
	}
}

var long = strings.Repeat(`{"title":"a ticket"},`, 500)

// serve runs a handler behind Answers and returns the answer as it is on the
// wire.
func serve(t *testing.T, method, accept string, h http.HandlerFunc) (*http.Response, []byte) {
	t.Helper()
	srv := httptest.NewServer(Answers(func(*http.Request) bool { return true })(h))
	defer srv.Close()
	req, _ := http.NewRequest(method, srv.URL, nil)
	if accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func unzip(t *testing.T, body []byte) string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAnswers(t *testing.T) {
	write := func(status int, body string, headers ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			for i := 0; i < len(headers); i += 2 {
				w.Header().Set(headers[i], headers[i+1])
			}
			w.WriteHeader(status)
			for rest := body; rest != ""; { // in pieces, as a stream would be
				n := min(len(rest), 700)
				if n, err := io.WriteString(w, rest[:n]); err != nil || n != min(len(rest), 700) {
					t.Errorf("Write = %d, %v", n, err)
				}
				rest = rest[n:]
			}
		}
	}
	for _, tc := range []struct {
		name, method, accept string
		handler              http.HandlerFunc
		status               int
		zipped, vary         bool
		body                 string
	}{
		{"a long answer", "GET", "gzip", write(200, long), 200, true, true, long},
		{"Markdown", "GET", "gzip", write(200, long, "Content-Type", "text/markdown; charset=utf-8"), 200, true, true, long},
		{"with its length given", "GET", "gzip", write(200, long, "Content-Length", fmt.Sprint(len(long))), 200, true, true, long},
		{"of exactly the smallest size", "GET", "gzip", write(200, long[:MinSize]), 200, true, true, long[:MinSize]},
		{"a client that does not ask", "GET", "", write(200, long), 200, false, true, long},
		{"a client that refuses", "GET", "gzip;q=0", write(200, long), 200, false, true, long},
		{"a short answer", "GET", "gzip", write(200, long[:MinSize-1]), 200, false, true, long[:MinSize-1]},
		{"a short answer with its length", "GET", "gzip", write(200, "{}", "Content-Length", "2"), 200, false, true, "{}"},
		{"an empty answer", "GET", "gzip", write(200, ""), 200, false, true, ""},
		{"an error", "GET", "gzip", write(500, long), 500, false, false, long},
		{"created", "GET", "gzip", write(201, long), 201, false, false, long},
		{"partial content", "GET", "gzip", write(206, long), 206, false, false, long},
		{"not modified", "GET", "gzip", write(304, ""), 304, false, false, ""},
		{"a write", "POST", "gzip", write(200, long), 200, false, false, long},
		{"CSV", "GET", "gzip", write(200, long, "Content-Type", "text/csv"), 200, false, false, long},
		{"already encoded", "GET", "gzip", write(200, long, "Content-Encoding", "br"), 200, false, false, long},
		{"not to be changed", "GET", "gzip", write(200, long, "Cache-Control", "no-store, no-transform"), 200, false, false, long},
		{"no type", "GET", "gzip", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, long) }, 200, false, false, long},
		{"no status", "GET", "gzip", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, long)
		}, 200, true, true, long},
		{"nothing at all", "GET", "gzip", func(http.ResponseWriter, *http.Request) {}, 200, false, false, ""},
		{"a second status is ignored", "GET", "gzip", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			w.WriteHeader(500)
			io.WriteString(w, "{}")
		}, 200, false, true, "{}"},
		{"early hints come first", "GET", "gzip", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			write(200, long)(w, r)
		}, 200, true, true, long},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := serve(t, tc.method, tc.accept, tc.handler)
			if resp.StatusCode != tc.status {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if got := resp.Header.Get("Content-Encoding") == "gzip"; got != tc.zipped {
				t.Fatalf("compressed = %v, want %v", got, tc.zipped)
			}
			if got := resp.Header.Get("Vary") == "Accept-Encoding"; got != tc.vary {
				t.Errorf("Vary set = %v, want %v", got, tc.vary)
			}
			text := string(body)
			if tc.zipped {
				if n := resp.Header.Get("Content-Length"); n != "" && n != fmt.Sprint(len(body)) {
					t.Errorf("Content-Length = %s, the body has %d bytes", n, len(body))
				}
				text = unzip(t, body)
			}
			if text != tc.body {
				t.Errorf("the body has %d bytes, want the %d written", len(text), len(tc.body))
			}
		})
	}
}

func TestAnETagIsWeakOnTheCompressedForm(t *testing.T) {
	for tag, want := range map[string]string{`"v1"`: `W/"v1"`, `W/"v1"`: `W/"v1"`} {
		h := func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", tag)
			io.WriteString(w, long)
		}
		if resp, _ := serve(t, "GET", "gzip", h); resp.Header.Get("ETag") != want {
			t.Errorf("ETag %s compressed = %s, want %s", tag, resp.Header.Get("ETag"), want)
		}
		if resp, _ := serve(t, "GET", "", h); resp.Header.Get("ETag") != tag {
			t.Errorf("ETag %s plain = %s, want it as it was", tag, resp.Header.Get("ETag"))
		}
	}
}

// A handler that flushes reaches the client at once, with http.Flusher and with
// http.ResponseController, and may set deadlines.
func TestFlushing(t *testing.T) {
	flushers := map[string]func(http.ResponseWriter){
		"http.Flusher": func(w http.ResponseWriter) { w.(http.Flusher).Flush() },
		"ResponseController": func(w http.ResponseWriter) {
			c := http.NewResponseController(w)
			if err := errors.Join(c.SetWriteDeadline(time.Now().Add(time.Minute)), c.Flush()); err != nil {
				t.Error(err)
			}
		},
	}
	for name, flush := range flushers {
		for _, tc := range []struct {
			name, first string
			zipped      bool
		}{{"before a byte", "", false}, {"early", "{}", false}, {"late", long, true}} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				arrived := make(chan struct{})
				srv := httptest.NewServer(Answers(func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, tc.first)
					flush(w)
					<-arrived // so what comes before it is not waiting for the end
					io.WriteString(w, long)
				})))
				defer srv.Close()
				req, _ := http.NewRequest("GET", srv.URL, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if got := resp.Header.Get("Content-Encoding") == "gzip"; got != tc.zipped {
					t.Fatalf("compressed = %v, want %v", got, tc.zipped)
				}
				var body io.Reader = resp.Body
				if tc.zipped {
					if body, err = gzip.NewReader(body); err != nil {
						t.Fatal(err)
					}
				}
				first := make([]byte, len(tc.first))
				if _, err := io.ReadFull(body, first); err != nil || string(first) != tc.first {
					t.Fatalf("before the rest was written the client read %d bytes, %v", len(first), err)
				}
				close(arrived)
				if rest, err := io.ReadAll(body); err != nil || string(rest) != long {
					t.Errorf("the rest is %d bytes, %v", len(rest), err)
				}
			})
		}
	}
}

// A body that a panic cut off must not look whole.
func TestAPanicDoesNotFinishTheAnswer(t *testing.T) {
	recorded := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	run := func(w http.ResponseWriter, body string) (recovered any) {
		defer func() { recovered = recover() }()
		Answers(func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, body)
			panic(http.ErrAbortHandler)
		})).ServeHTTP(w, req)
		return nil
	}
	if run(recorded, long) != http.ErrAbortHandler {
		t.Error("the panic did not come through")
	}
	if gz, err := gzip.NewReader(recorded.Body); err == nil {
		if _, err = io.ReadAll(gz); err == nil {
			t.Error("the cut answer reads as a whole one")
		}
	}
	// Nothing of a short answer has gone out, so Recoverer can still say 500.
	short := httptest.NewRecorder()
	run(short, "{}")
	short.WriteHeader(500)
	if short.Code != 500 || short.Body.Len() != 0 {
		t.Errorf("after a panic in a short answer: %d %q", short.Code, short.Body)
	}
}

type goneClient struct{ http.ResponseWriter }

var errGone = errors.New("the client has gone")

func (goneClient) Write([]byte) (int, error) { return 0, errGone }

func TestAClientThatHasGone(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	for _, size := range []int{10, MinSize, 4 << 20} {
		var got error
		Answers(func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(make([]byte, size))
			got = http.NewResponseController(w).Flush()
		})).ServeHTTP(goneClient{httptest.NewRecorder()}, req)
		if !errors.Is(got, errGone) {
			t.Errorf("%d bytes: the handler was told %v", size, got)
		}
	}
}

// The writers are shared between requests, one at a time.
func TestConcurrentAnswers(t *testing.T) {
	srv := httptest.NewServer(Answers(func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, strings.Repeat(r.URL.Path, 2000))
		if strings.HasSuffix(r.URL.Path, "7") {
			panic(http.ErrAbortHandler)
		}
	})))
	defer srv.Close()
	var wg sync.WaitGroup
	for i := range 80 {
		wg.Go(func() {
			path := fmt.Sprintf("/caller-%d", i)
			resp, err := srv.Client().Get(srv.URL + path)
			if err != nil {
				return // cut off before its headers
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if cut := i%10 == 7; cut != (err != nil) || !cut && string(body) != strings.Repeat(path, 2000) {
				t.Errorf("%s: %d bytes, %v", path, len(body), err)
			}
		})
	}
	wg.Wait()
}

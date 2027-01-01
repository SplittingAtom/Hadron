package spa

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

var (
	page   = `<!doctype html><html>` + strings.Repeat("<meta>", 200) + `</html>`
	script = strings.Repeat("console.log('hadron');", 500)
	style  = strings.Repeat("body{color:red}", 200)
	image  = `<svg xmlns="http://www.w3.org/2000/svg">` + strings.Repeat("<g/>", 300) + `</svg>`
	font   = strings.Repeat("woff", 500)
)

func build() fstest.MapFS {
	files := fstest.MapFS{}
	for name, text := range map[string]string{
		"index.html": page, "assets/index-Ab12.js": script, "assets/index-Cd34.css": style, "icon.svg": image,
		"assets/inter.woff2": font, "assets/tiny.js": "1", "build.json": `{"id":"abc"}`, "assets/a.png": font,
	} {
		files[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return files
}

func ask(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func plainOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Header().Get("Content-Encoding") == "" {
		return w.Body.String()
	}
	gz, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestFilesAreCompressed(t *testing.T) {
	h := Handler(build())
	for _, tc := range []struct {
		path, body, cache, contentType string
		zips, vary                     bool
	}{
		{"/", page, cacheRevalidate, "text/html; charset=utf-8", true, true},
		{"/projects/demo/board", page, cacheRevalidate, "text/html; charset=utf-8", true, true},
		{"/assets/index-Ab12.js", script, cacheImmutable, "text/javascript; charset=utf-8", true, true},
		{"/assets/index-Cd34.css", style, cacheImmutable, "text/css; charset=utf-8", true, true},
		{"/icon.svg", image, cacheRevalidate, "image/svg+xml", true, true},
		{"/assets/tiny.js", "1", cacheImmutable, "text/javascript; charset=utf-8", false, true},
		{"/assets/inter.woff2", font, cacheImmutable, "", false, false},
		{"/assets/a.png", font, cacheImmutable, "image/png", false, false},
		{"/build.json", `{"id":"abc"}`, cacheNever, "application/json", false, false},
	} {
		for accept, zipped := range map[string]bool{"gzip, deflate, br": tc.zips, "": false, "gzip;q=0": false, "br": false, "*": tc.zips} {
			name := tc.path + " to a client that accepts " + strconv.Quote(accept)
			got := ask(h, http.MethodGet, tc.path, "Accept-Encoding", accept)
			head := got.Header()
			if got.Code != 200 || (head.Get("Content-Encoding") == "gzip") != zipped || plainOf(t, got) != tc.body {
				t.Errorf("%s: %d, encoding %q, %d bytes", name, got.Code, head.Get("Content-Encoding"), got.Body.Len())
			}
			if (head.Get("Vary") == "Accept-Encoding") != tc.vary || head.Get("Cache-Control") != tc.cache || !strings.HasPrefix(head.Get("Content-Type"), tc.contentType) {
				t.Errorf("%s: headers %v", name, head)
			}
			if n := head.Get("Content-Length"); n != strconv.Itoa(got.Body.Len()) {
				t.Errorf("%s: Content-Length %q for %d bytes", name, n, got.Body.Len())
			}
			// HEAD says what GET would.
			asked := ask(h, http.MethodHead, tc.path, "Accept-Encoding", accept)
			if asked.Code != 200 || asked.Body.Len() != 0 {
				t.Errorf("HEAD %s: %d with %d bytes", name, asked.Code, asked.Body.Len())
			}
			for _, field := range []string{"Content-Encoding", "Content-Length", "Content-Type", "Vary", "ETag", "Cache-Control"} {
				if asked.Header().Get(field) != head.Get(field) {
					t.Errorf("HEAD %s: %s = %q, GET has %q", name, field, asked.Header().Get(field), head.Get(field))
				}
			}
		}
	}
}

func TestEachFormOfThePageHasItsETag(t *testing.T) {
	h := Handler(build())
	plain := ask(h, "GET", "/").Header().Get("ETag")
	zipped := ask(h, "GET", "/", "Accept-Encoding", "gzip").Header().Get("ETag")
	if plain == "" || zipped == "" || plain == zipped {
		t.Fatalf("ETags %q and %q, want two", plain, zipped)
	}
	for _, tc := range []struct {
		accept, tag string
		want        int
	}{
		{"", plain, 304}, {"gzip", zipped, 304}, {"gzip", plain + ", " + zipped, 304}, {"gzip", "W/" + zipped, 304},
		{"", zipped, 200}, {"gzip", plain, 200}, {"gzip", `"old"`, 200},
	} {
		got := ask(h, "GET", "/", "Accept-Encoding", tc.accept, "If-None-Match", tc.tag)
		if got.Code != tc.want {
			t.Errorf("accepting %q with %s: %d, want %d", tc.accept, tc.tag, got.Code, tc.want)
		}
		if head := got.Header(); got.Code == 304 && (got.Body.Len() != 0 || head.Get("Content-Encoding") != "" || head.Get("Vary") == "" || head.Get("ETag") == "" || head.Get("Cache-Control") != cacheRevalidate) {
			t.Errorf("the 304 has %d bytes and headers %v", got.Body.Len(), head)
		}
	}
}

func TestARangeIsOfThePlainFile(t *testing.T) {
	h := Handler(build())
	for path, body := range map[string]string{"/assets/index-Ab12.js": script, "/": page} {
		got := ask(h, "GET", path, "Accept-Encoding", "gzip", "Range", "bytes=10-19")
		if got.Code != 206 || got.Header().Get("Content-Encoding") != "" || got.Body.String() != body[10:20] || got.Header().Get("Vary") == "" {
			t.Errorf("%s: %d %q %v", path, got.Code, got.Body, got.Header())
		}
	}
	// To go on with a compressed copy by its ETag is to start again.
	tag := ask(h, "GET", "/", "Accept-Encoding", "gzip").Header().Get("ETag")
	if got := ask(h, "GET", "/", "Accept-Encoding", "gzip", "Range", "bytes=10-19", "If-Range", tag); got.Code != 200 || got.Body.String() != page {
		t.Errorf("If-Range with the compressed form's tag: %d, %d bytes", got.Code, got.Body.Len())
	}
}

// counted counts how often a file is read.
type counted struct {
	fstest.MapFS
	reads atomic.Int64
}

func (c *counted) ReadFile(name string) ([]byte, error) {
	if name == "assets/index-Ab12.js" {
		c.reads.Add(1)
	}
	return fs.ReadFile(c.MapFS, name)
}

func TestAFileIsCompressedOnceAndWhenItIsAskedFor(t *testing.T) {
	files := &counted{MapFS: build()}
	h := Handler(files)
	if n := files.reads.Load(); n != 0 {
		t.Errorf("the script was read %d times before anybody asked", n)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if got := ask(h, "GET", "/assets/index-Ab12.js", "Accept-Encoding", "gzip"); plainOf(t, got) != script {
				t.Error("the script came back different")
			}
		})
	}
	wg.Wait()
	if n := files.reads.Load(); n != 1 {
		t.Errorf("the script was compressed %d times, want once", n)
	}
}

func TestAMissingPageIsNotCompressed(t *testing.T) {
	if got := ask(Handler(fstest.MapFS{}), "GET", "/", "Accept-Encoding", "gzip"); got.Header().Get("Content-Encoding") != "" || got.Body.Len() != 0 {
		t.Errorf("%v %q", got.Header(), got.Body)
	}
}

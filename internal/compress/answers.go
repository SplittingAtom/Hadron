package compress

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	// MinSize is the smallest answer that is compressed. Below it an answer
	// fits in a packet as it is.
	MinSize = 1024

	// level of the answers, which are compressed again for every request. On
	// lists of tickets 2 takes the time of 1 and makes them 6% smaller; 6 makes
	// them another 9% smaller in nearly twice the time, which is more than the
	// bytes it saves take on a local network.
	level = 2
)

// writers are kept between requests: one is about a megabyte to allocate.
var writers = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(io.Discard, level) // an error is a level that does not exist
	return gz
}}

// Answers compresses an answer when all of this holds: the request is a GET
// that accepts gzip, allowed says that the route's answers may be compressed,
// the status is 200, the type is JSON or Markdown, and the body is at least
// MinSize. Any other answer goes out as the handler wrote it.
//
// allowed is asked when the handler starts its answer, so the router has found
// the route by then.
//
// It is not chi's middleware.Compress, which finds "gzip" anywhere in the
// header, "gzip;q=0" included, has no smallest size, and compresses errors and
// partial content.
func Answers(allowed func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			a := &answer{ResponseWriter: w, r: r, allowed: allowed}
			// Also after a panic, which must not finish the answer: a client
			// has to see that a body which was cut off is not whole.
			defer a.release()
			next.ServeHTTP(a, r)
			a.finish()
		})
	}
}

type state int

const (
	untouched state = iota // the handler has not started its answer
	waiting                // it has, and the first MinSize bytes are collected
	plain                  // goes out as it is written
	zipping                // goes out through gz
)

// answer is the http.ResponseWriter of one request.
type answer struct {
	http.ResponseWriter
	r       *http.Request
	allowed func(*http.Request) bool

	state state
	held  []byte // the body so far, while waiting
	gz    *gzip.Writer
}

func (a *answer) WriteHeader(status int) {
	if a.state != untouched {
		// A second call, which the server logs; but not while the first has
		// not reached it, or the second would win.
		if a.state != waiting {
			a.ResponseWriter.WriteHeader(status)
		}
		return
	}
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		a.ResponseWriter.WriteHeader(status) // and the answer is still to come
		return
	}
	if status != http.StatusOK || !compressible(a.Header()) || !a.allowed(a.r) {
		a.state = plain
		a.ResponseWriter.WriteHeader(status)
		return
	}
	AddVary(a.Header())
	if !AcceptsGzip(a.r.Header) || a.knownSmall() {
		a.state = plain
		a.ResponseWriter.WriteHeader(status)
		return
	}
	a.state = waiting
}

// compressible reports whether the headers are of an answer that gains from it
// and that nobody has encoded, cut or forbidden to change.
func compressible(h http.Header) bool {
	if h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" ||
		strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-transform") {
		return false
	}
	media, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	return media == "application/json" || media == "text/markdown"
}

func (a *answer) knownSmall() bool {
	n, err := strconv.Atoi(a.Header().Get("Content-Length"))
	return err == nil && n < MinSize
}

func (a *answer) Write(b []byte) (int, error) {
	if a.state == untouched {
		a.WriteHeader(http.StatusOK)
	}
	switch a.state {
	case zipping:
		return a.gz.Write(b)
	case plain:
		return a.ResponseWriter.Write(b)
	}
	if len(a.held)+len(b) < MinSize {
		a.held = append(a.held, b...)
		return len(b), nil
	}
	a.startZipping()
	if _, err := a.gz.Write(a.held); err != nil {
		return 0, err
	}
	a.held = nil
	return a.gz.Write(b)
}

func (a *answer) startZipping() {
	h := a.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	// The same content in other bytes. A strong ETag would say the bytes are
	// the same; a weak one still matches in If-None-Match.
	if tag := h.Get("ETag"); strings.HasPrefix(tag, `"`) {
		h.Set("ETag", "W/"+tag)
	}
	a.state = zipping
	a.ResponseWriter.WriteHeader(http.StatusOK)
	a.gz = writers.Get().(*gzip.Writer)
	a.gz.Reset(a.ResponseWriter)
}

// startPlain sends what was held back.
func (a *answer) startPlain() error {
	a.state = plain
	a.ResponseWriter.WriteHeader(http.StatusOK)
	if len(a.held) == 0 {
		return nil
	}
	_, err := a.ResponseWriter.Write(a.held)
	a.held = nil
	return err
}

// FlushError is what http.ResponseController calls. An answer that is flushed
// before it reached MinSize is a stream, and is not compressed.
func (a *answer) FlushError() error {
	switch a.state {
	case untouched:
		a.WriteHeader(http.StatusOK)
		if a.state == waiting {
			if err := a.startPlain(); err != nil {
				return err
			}
		}
	case waiting:
		if err := a.startPlain(); err != nil {
			return err
		}
	case zipping:
		if err := a.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(a.ResponseWriter).Flush()
}

// Flush makes it an http.Flusher.
func (a *answer) Flush() { _ = a.FlushError() }

// Unwrap lets http.ResponseController reach the connection, for deadlines.
func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// finish ends the answer of a handler that returned. An error is a client that
// has gone, as it is for a handler that does not look at what Write returns.
func (a *answer) finish() {
	switch a.state {
	case waiting:
		_ = a.startPlain()
	case zipping:
		_ = a.gz.Close()
	}
}

func (a *answer) release() {
	if a.gz != nil {
		a.gz.Reset(io.Discard) // lets go of the request
		writers.Put(a.gz)
		a.gz = nil
	}
}

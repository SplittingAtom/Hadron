// Package reqbody reads the JSON body of a request within limits, for the REST
// API and the MCP endpoint alike. What is over a limit is refused before
// anything decodes it.
package reqbody

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
)

// The limits of one body. They are far above what anybody sends: the largest
// things are a long spec and a bulk change of a hundred tickets.
const (
	MaxBytes  = 2 << 20
	MaxValues = 50_000
	MaxDepth  = 100
)

const (
	// A body above either of these is large: the request takes a turn.
	largeBytes  = 256 << 10
	largeValues = 5_000
	// largeAtOnce is how many of those are worked on at a time.
	largeAtOnce = 1
)

// LimitError refuses a body that is over a limit. Nothing of it was used.
type LimitError struct{ message string }

func (e *LimitError) Error() string { return e.message }

var (
	errBytes  = &LimitError{fmt.Sprintf("the request body is larger than %d MiB (%d bytes); send less in one request", MaxBytes>>20, MaxBytes)}
	errValues = &LimitError{fmt.Sprintf("the request body holds more than %d JSON values; send less in one request", MaxValues)}
	errDepth  = &LimitError{fmt.Sprintf("the request body is nested more than %d levels deep", MaxDepth)}
)

// Read returns the request's body, or a *LimitError when it is over a limit.
func Read(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	var body bytes.Buffer
	if r.ContentLength > 0 && r.ContentLength <= MaxBytes {
		// Room for all of it at once: growing step by step takes several times the
		// memory, and bodies that wait for their turn are kept.
		body.Grow(int(r.ContentLength) + bytes.MinRead)
	}
	_, err := body.ReadFrom(http.MaxBytesReader(w, r.Body, MaxBytes))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		return nil, errBytes
	}
	if err != nil {
		return nil, err
	}
	return body.Bytes(), Check(body.Bytes())
}

// Check returns a *LimitError for a JSON text over a limit.
func Check(data []byte) error {
	_, err := count(data)
	return err
}

// count returns no fewer than the values of a JSON text, and refuses too many of
// them and too deep a nesting, in one pass that allocates nothing. Whether it is
// JSON is for the decoder to say.
func count(data []byte) (values int, err error) {
	values = 1
	depth, inString := 0, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			switch c {
			case '\\':
				i++ // what it escapes does not end the string
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case ',':
			values++
		case '[', '{':
			values++
			if depth++; depth > MaxDepth {
				return values, errDepth
			}
		case ']', '}':
			depth--
		}
		if values > MaxValues {
			return values, errValues
		}
	}
	return values, nil
}

func large(data []byte) bool {
	if len(data) > largeBytes {
		return true
	}
	values, _ := count(data)
	return values > largeValues
}

var turns = make(chan struct{}, largeAtOnce)

type turnKey struct{}

// turn is the turn of one request, and its http.ResponseWriter.
type turn struct {
	http.ResponseWriter
	end func() // nil until Take
}

func (t *turn) release() {
	if t.end != nil {
		t.end()
	}
}

// Write ends the turn: the answer is made, and a slow reader is not to hold one.
func (t *turn) Write(p []byte) (int, error) {
	t.release()
	return t.ResponseWriter.Write(p)
}

// Unwrap is for http.ResponseController.
func (t *turn) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// Turns stands before the handlers that call Take, and ends the turn of a
// request when its answer is made.
func Turns(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		t := &turn{ResponseWriter: w}
		defer t.release()
		next.ServeHTTP(t, r.WithContext(context.WithValue(r.Context(), turnKey{}, t)))
	})
}

// Take waits until a request with this body may go on, so that the
// memory of large ones does not add up: not of the decoded body, nor of what is
// made of it. It is called once the body is read, so a slow sender holds no turn.
// The error is that of ctx, which ended first.
func Take(ctx context.Context, data []byte) error {
	t, _ := ctx.Value(turnKey{}).(*turn)
	if t == nil || t.end != nil || !large(data) {
		return nil
	}
	select {
	case turns <- struct{}{}:
		t.end = sync.OnceFunc(func() { <-turns })
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for the turn of a large request: %w", ctx.Err())
	}
}

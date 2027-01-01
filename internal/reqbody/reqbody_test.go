package reqbody

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
)

func list(n int) string { return "[" + strings.Repeat("0,", n-1) + "0]" }

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"an object", `{"title": "t", "labels": ["a", "b"]}`, nil},
		{"nothing", ``, nil},
		{"not JSON", `]]}{,"`, nil},
		{"values at the limit", list(MaxValues - 1), nil},
		{"values over the limit", list(MaxValues), errValues},
		{"depth at the limit", strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth), nil},
		{"depth over the limit", strings.Repeat("[", MaxDepth+1), errDepth},
		{"punctuation in a string", `"` + strings.Repeat(`,[{\"\\`, MaxValues) + `"`, nil},
		{"after a string with escapes", `["\\\"",` + list(MaxValues)[1:], errValues},
	} {
		if err := Check([]byte(tc.body)); err != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	body := []byte(list(MaxValues - 1))
	if n := testing.AllocsPerRun(10, func() { _ = Check(body) }); n != 0 {
		t.Errorf("Check allocates %v times", n)
	}
}

func TestRead(t *testing.T) {
	for _, known := range []bool{true, false} {
		read := func(body string) ([]byte, error) {
			var r io.Reader = strings.NewReader(body)
			if !known {
				r = io.MultiReader(r)
			}
			return Read(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", r))
		}
		at := strings.Repeat(" ", MaxBytes)
		if data, err := read(at); err != nil || string(data) != at {
			t.Errorf("at the limit, length known %v: %d bytes, %v", known, len(data), err)
		}
		if _, err := read(at + " "); err != errBytes {
			t.Errorf("over the limit, length known %v: %v", known, err)
		}
	}
	broken := httptest.NewRequest(http.MethodPost, "/", io.MultiReader(strings.NewReader("{"), failing{}))
	if _, err := Read(httptest.NewRecorder(), broken); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("a body that breaks off: %v", err)
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }

// A large request waits for the one before it, until that one answers or its
// own context ends. A small one never waits.
func TestTurns(t *testing.T) {
	large, many, small := []byte(strings.Repeat(" ", largeBytes+1)), []byte(list(largeValues+1)), []byte(list(100))
	outside := turns // a channel made in the bubble is of no use after it
	defer func() { turns = outside }()
	synctest.Test(t, func(t *testing.T) {
		turns = make(chan struct{}, largeAtOnce)

		// serve runs a request that takes its turn and answers when told to.
		serve := func(ctx context.Context, body []byte) (took, answered chan error, answer, finish chan struct{}) {
			took, answered, answer, finish = make(chan error, 1), make(chan error, 1), make(chan struct{}), make(chan struct{})
			h := Turns(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				err := Take(r.Context(), body)
				took <- err
				if err != nil {
					return
				}
				if err := Take(r.Context(), body); err != nil { // has it already
					t.Error(err)
				}
				<-answer
				_, err = w.Write([]byte("ok"))
				answered <- err
				<-finish
			}))
			go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx))
			synctest.Wait()
			return
		}

		took, _, answer, finish := serve(t.Context(), large)
		if len(took) != 1 {
			t.Fatal("the first did not get its turn")
		}
		waits, _, answer2, finish2 := serve(t.Context(), many)
		if len(waits) != 0 {
			t.Fatal("the second did not wait")
		}
		passes, _, answer3, finish3 := serve(t.Context(), small)
		if len(passes) != 1 {
			t.Error("a small one waited")
		}
		ctx, cancel := context.WithCancel(t.Context())
		gone, _, _, _ := serve(ctx, large)
		cancel()
		if err := <-gone; !errors.Is(err, context.Canceled) {
			t.Errorf("one whose client left: %v", err)
		}

		close(answer) // it has answered, and has not returned
		synctest.Wait()
		if len(waits) != 1 {
			t.Error("the second did not get its turn when the first answered")
		}
		for _, c := range []chan struct{}{finish, answer2, finish2, answer3, finish3} {
			close(c)
		}
		synctest.Wait()
		if len(turns) != 0 {
			t.Errorf("%d turns are still held", len(turns))
		}
	})
}

// A handler that answers nothing, or panics, gives its turn back.
func TestTurnEndsWithTheHandler(t *testing.T) {
	large := []byte(strings.Repeat(" ", largeBytes+1))
	for _, panics := range []bool{false, true} {
		func() {
			defer func() { _ = recover() }()
			Turns(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if err := Take(r.Context(), large); err != nil || len(turns) != 1 {
					t.Errorf("%d turns, %v", len(turns), err)
				}
				if panics {
					panic("x")
				}
			})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
		}()
		if len(turns) != 0 {
			t.Fatalf("panics %v: the turn is still held", panics)
		}
	}
	// Reads carry no body and take no turn.
	w := httptest.NewRecorder()
	Turns(http.HandlerFunc(func(got http.ResponseWriter, _ *http.Request) {
		if got != http.ResponseWriter(w) {
			t.Error("a read is wrapped")
		}
	})).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if err := http.NewResponseController(&turn{ResponseWriter: w}).Flush(); err != nil || !w.Flushed {
		t.Errorf("flush: %v", err)
	}
}

package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/splittingatom/hadron/internal/service"
)

// A bulk result never carries the database's own text, and what is no refusal
// is in the log.
func TestBulkError(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	for _, tc := range []struct {
		err           error
		code, message string
		level         string // of the log line, empty for none
	}{
		{service.ErrUnknownTicket, "NOT_FOUND", "invalid or unknown ticket ID", ""},
		{pgx.ErrNoRows, "NOT_FOUND", "ticket not found", ""},
		{errors.New("a done ticket is closed"), "BAD_REQUEST", "a done ticket is closed", ""},
		{&pgconn.PgError{Code: "22001", Message: "raw text"}, "BAD_REQUEST", "a field holds a value the server cannot store: it is missing, too long or not one of the allowed values", "WARN"},
		{&pgconn.PgError{Code: "40P01", Message: "raw text"}, "INTERNAL_ERROR", "the request could not be carried out", "ERROR"},
		{fmt.Errorf("raw text: %w", &net.OpError{Op: "read", Err: errors.New("raw text")}), "INTERNAL_ERROR", "the request could not be carried out", "ERROR"},
		{fmt.Errorf("raw text: %w", io.ErrUnexpectedEOF), "INTERNAL_ERROR", "the request could not be carried out", "ERROR"},
	} {
		log.Reset()
		got := bulkError(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), tc.err)
		if got.Code != tc.code || got.Message != tc.message {
			t.Errorf("%v: %+v", tc.err, got)
		}
		if line := log.String(); tc.level == "" && line != "" || tc.level != "" && !(strings.Contains(line, "level="+tc.level) && strings.Contains(line, "raw text")) {
			t.Errorf("%v: logged %q", tc.err, line)
		}
	}
}

// A 500 goes through writeInternal, which logs the cause.
func TestNoHandlerWritesA500Itself(t *testing.T) {
	paths, _ := filepath.Glob("*.go")
	direct := regexp.MustCompile(`http\.StatusInternalServerError|\bwrite(?:Error|JSON)\([^"\n]*\b500\b|WriteHeader\(500\)`)
	found := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(source), "\n") {
			if !direct.MatchString(line) {
				continue
			}
			if found++; path != "helpers.go" {
				t.Errorf("%s:%d answers 500 itself; use writeInternal, which logs the cause", path, i+1)
			}
		}
	}
	if found != 1 {
		t.Errorf("%d places answer 500, want the one in writeInternal", found)
	}
}

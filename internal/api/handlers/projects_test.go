package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An error the project handlers do not recognise may be the database's own
// text. It is answered with 500 and a fixed message, never with the cause.
func TestUnknownProjectErrorIsNotSentToTheCaller(t *testing.T) {
	rec := httptest.NewRecorder()
	cause := errors.New(`ERROR: relation "projects" does not exist (SQLSTATE 42P01)`)
	writeProjectError(rec, httptest.NewRequest(http.MethodPatch, "/projects/demo", nil), cause, "failed to update project")

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"INTERNAL_ERROR"`) || !strings.Contains(body, "failed to update project") {
		t.Errorf("body = %s", body)
	}
	if strings.Contains(body, "SQLSTATE") || strings.Contains(body, "relation") {
		t.Errorf("the cause reached the caller: %s", body)
	}
}

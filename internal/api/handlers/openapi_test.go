package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAPIHandlerBuildsOnce(t *testing.T) {
	builds := 0
	h := NewOpenAPIHandler(func() ([]byte, error) {
		builds++
		return []byte(`{"openapi":"3.0.3"}`), nil
	})
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != `{"openapi":"3.0.3"}` || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("response = %d %q (%s)", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
		}
	}
	if builds != 1 {
		t.Errorf("the document was built %d times, want once", builds)
	}
}

func TestOpenAPIHandlerReportsAFailedBuild(t *testing.T) {
	h := NewOpenAPIHandler(func() ([]byte, error) { return nil, errors.New("cannot encode") })
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "INTERNAL_ERROR") {
		t.Errorf("response = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "cannot encode") {
		t.Errorf("the cause was sent to the client: %s", rec.Body)
	}
}

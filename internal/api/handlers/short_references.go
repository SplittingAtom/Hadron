package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// A spec or an agent run is named by its UUID or by its short reference
// (HDN-S3, HDN-R12), in a path, a query and a body alike. The handlers go on
// working with UUIDs: what a request names is turned into one here. In a body
// a field that takes either is a UUID field tagged `ref:"spec"` or
// `ref:"run"`.

type shortReferencesKey struct{}

// ShortReferences gives the handlers behind it what they need to read short
// references. It goes on the project routes, after the project is known.
func ShortReferences(svc *service.ShortReferenceService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), shortReferencesKey{}, svc)))
		})
	}
}

// resolveShortRef returns the UUID of the spec or run that raw names in the
// request's project.
func resolveShortRef(r *http.Request, kind models.ShortRefKind, raw string) (uuid.UUID, error) {
	svc, _ := r.Context().Value(shortReferencesKey{}).(*service.ShortReferenceService)
	project := middleware.GetProject(r.Context())
	if svc == nil || project == nil {
		return uuid.Parse(raw)
	}
	return svc.Resolve(r.Context(), project, kind, raw)
}

// pathShortRef reads the spec or run a path names. When it names none it
// answers and returns false: 404 for a reference nothing has, and malformed
// for a value that is neither a reference nor a UUID.
func pathShortRef(w http.ResponseWriter, r *http.Request, param string, kind models.ShortRefKind, malformed int) (uuid.UUID, bool) {
	id, err := resolveShortRef(r, kind, chi.URLParam(r, param))
	if err == nil {
		return id, true
	}
	var unknown *service.UnknownReferenceError
	switch {
	case !errors.As(err, &unknown):
		writeInternal(w, r, err, "failed to find the "+string(kind))
	case unknown.Malformed && malformed == http.StatusBadRequest:
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	default:
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", string(kind)+" not found: "+err.Error())
	}
	return uuid.Nil, false
}

// shortRefParam reads a query parameter that names a spec or a run.
func shortRefParam(r *http.Request, q url.Values, name string, kind models.ShortRefKind) (*uuid.UUID, error) {
	raw := q.Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := resolveShortRef(r, kind, raw)
	var unknown *service.UnknownReferenceError
	switch {
	case errors.As(err, &unknown):
		return nil, &fieldError{Field: name, Message: err.Error()}
	case err != nil:
		return nil, &fieldError{Field: name, Message: "could not be looked up; try again"}
	}
	return &id, nil
}

// expandShortRefs replaces the short references in a request body by the
// UUIDs they stand for, in the fields of target tagged `ref`. A body it
// cannot read is returned as it is, for the decoder to refuse.
func expandShortRefs(r *http.Request, data []byte, target reflect.Type) ([]byte, error) {
	return expandRefs(data, target, "", func(kind models.ShortRefKind, raw string) (uuid.UUID, error) {
		return resolveShortRef(r, kind, raw)
	})
}

// expandRefs is expandShortRefs for an object that sits under prefix in the
// body, with what looks a reference up.
func expandRefs(data []byte, target reflect.Type, prefix string, resolve func(models.ShortRefKind, string) (uuid.UUID, error)) ([]byte, error) {
	kinds := map[string]models.ShortRefKind{}
	for i := range target.NumField() {
		f := target.Field(i)
		if kind := f.Tag.Get("ref"); kind != "" {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			kinds[name] = models.ShortRefKind(kind)
		}
	}
	if len(kinds) == 0 {
		return data, nil
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(data, &body) != nil {
		return data, nil
	}
	changed := false
	for name, kind := range kinds {
		var text string
		if raw, sent := body[name]; !sent || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &text) != nil {
			continue
		}
		if _, err := uuid.Parse(text); err == nil {
			continue
		}
		id, err := resolve(kind, text)
		if err != nil {
			var unknown *service.UnknownReferenceError
			if errors.As(err, &unknown) {
				return nil, &fieldError{Field: prefix + name, Message: err.Error()}
			}
			return nil, err
		}
		body[name], _ = json.Marshal(id)
		changed = true
	}
	if !changed {
		return data, nil
	}
	return json.Marshal(body)
}

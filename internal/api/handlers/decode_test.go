package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/splittingatom/hadron/internal/models"
)

type stamp struct{ text string }

func (s *stamp) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("bad stamp")
	}
	s.text = string(b)
	return nil
}

type inner struct {
	Name string `json:"name"`
}

type embedded struct {
	Note string `json:"note,omitempty"`
}

type sample struct {
	embedded
	ID       uuid.UUID           `json:"id"`
	When     *time.Time          `json:"when,omitempty"`
	Count    int                 `json:"count"`
	Ratio    float64             `json:"ratio"`
	On       bool                `json:"on"`
	Priority models.Priority     `json:"priority"`
	Effort   *models.Effort      `json:"effort,omitempty"`
	Status   models.TicketStatus `json:"status" enum:"-"`
	Tags     map[string]int      `json:"tags"`
	Items    []inner             `json:"items"`
	Any      any                 `json:"any"`
	Stamp    stamp               `json:"stamp"`
	Spec     *uuid.UUID          `json:"spec" expect:"the UUID of a spec"`
	Untagged string
	Hidden   string `json:"-"`
	private  string
}

func parse(t *testing.T, body string, dst any, refused map[string]string) (map[string]json.RawMessage, error) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	return parseBody(httptest.NewRecorder(), r, dst, refused)
}

func TestParseBodyAccepts(t *testing.T) {
	var s sample
	sent, err := parse(t, `{
		"note": "n", "id": "00000000-0000-4000-8000-000000000000", "when": "2026-01-31T09:00:00Z",
		"count": 3, "ratio": 1.5, "on": true, "priority": "", "effort": "small", "status": "anything",
		"tags": {"a": 1}, "items": [{"name": "x"}, null], "any": [1, "two"], "stamp": "ok",
		"spec": null, "Untagged": "u"
	}`, &s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Note != "n" || s.Count != 3 || s.Ratio != 1.5 || !s.On || *s.Effort != models.EffortSmall ||
		s.Tags["a"] != 1 || len(s.Items) != 2 || s.Stamp.text != "ok" || s.Untagged != "u" || s.When == nil {
		t.Errorf("decoded %+v", s)
	}
	if string(sent["spec"]) != "null" {
		t.Errorf("sent[spec] = %q, want null", sent["spec"])
	}
	if _, present := sent["Hidden"]; present {
		t.Error("a field that was not sent is reported as sent")
	}
	_ = s.private
}

func TestParseBodyRefuses(t *testing.T) {
	cases := []struct{ body, want string }{
		{``, "the request body is empty: expected a JSON object {note?, id, when?, count, "},
		{`   `, "the request body is empty"},
		{`{"count": 1`, "the request body is not valid JSON: it ends before the value is complete"},
		{`{"count": 1,}`, "the request body is not valid JSON: invalid character '}' looking for beginning of object key string, at line 1, column 13"},
		{`{"count": 1} x`, "the request body holds more than one JSON value"},
		{`"text"`, "the request body: expected a JSON object {note?, id, "},
		{`null`, "the request body: expected a JSON object {"},
		{`{"Hidden": "x"}`, "Hidden: unknown field; accepted fields are note, id, when, count, ratio, on, priority, effort, status, tags, items, any, stamp, spec, Untagged"},
		{`{"private": "x"}`, "private: unknown field"},
		{`{"id": 5}`, "id: expected a UUID, got a number"},
		{`{"id": "five"}`, `id: expected a UUID, got "five"`},
		{`{"when": true}`, "when: expected an RFC 3339 timestamp, got a boolean"},
		{`{"when": "2026-01-31"}`, `when: expected an RFC 3339 timestamp (2026-01-31T09:00:00Z), got "2026-01-31"`},
		{`{"count": "3"}`, "count: expected an integer, got a string"},
		{`{"count": 3.5}`, "count: expected an integer, got 3.5"},
		{`{"ratio": []}`, "ratio: expected a number, got a list"},
		{`{"ratio": 1e999}`, "ratio: expected a number, got 1e999"},
		{`{"on": {}}`, "on: expected true or false, got an object"},
		{`{"priority": "urgent"}`, `priority: "urgent" is not a valid priority; valid values are critical, high, medium, low`},
		{`{"priority": 1}`, "priority: expected one of critical, high, medium, low, got a number"},
		{`{"effort": ""}`, `effort: "" is not a valid effort; valid values are trivial, small, medium, large, epic`},
		{`{"status": 1}`, "status: expected a string, got a number"},
		{`{"tags": []}`, "tags: expected an object, got a list"},
		{`{"tags": {"a": "x"}}`, "tags.a: expected an integer, got a string"},
		{`{"items": {}}`, "items: expected a list, each item {name}, got an object"},
		{`{"items": [{"name": "a"}, {"nom": "b"}]}`, "items[1].nom: unknown field; accepted fields are name"},
		{`{"items": [[]]}`, "items[0]: expected {name}, got a list"},
		{`{"spec": "x"}`, `spec: expected the UUID of a spec, got "x"`},
		{`{"spec": 4}`, "spec: expected the UUID of a spec, got 4"},
		{`{"stamp": "bad"}`, "stamp: bad stamp"},
		{`{"note": 1}`, "note: expected a string, got a number"},
		{`{"lane": 1}`, "lane: not yet"},
	}
	for _, tc := range cases {
		var s sample
		_, err := parse(t, tc.body, &s, map[string]string{"lane": "not yet"})
		if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%s\n  error = %v\n  want prefix %q", tc.body, err, tc.want)
		}
	}
}

func TestParseBodyThatCannotBeRead(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", iotest.ErrReader(errors.New("connection reset")))
	var s sample
	if _, err := parseBody(httptest.NewRecorder(), r, &s, nil); err == nil || err.Error() != "the request body could not be read" {
		t.Errorf("error = %v", err)
	}
}

func TestDecodeBodyAnswers400(t *testing.T) {
	rec := httptest.NewRecorder()
	var s sample
	if decodeBody(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"zz": 1}`)), &s) {
		t.Fatal("an unknown field was accepted")
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"BAD_REQUEST"`) ||
		!strings.Contains(rec.Body.String(), "zz: unknown field") {
		t.Errorf("status %d, body %s", rec.Code, rec.Body)
	}
	if !decodeBody(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"count": 2}`)), &s) || s.Count != 2 {
		t.Errorf("a valid body was refused: %+v", s)
	}
}

func TestDescribeType(t *testing.T) {
	for want, value := range map[string]any{
		"a string":                 "",
		"an object":                map[string]int{},
		"any value":                make(chan int),
		"a list, each item a UUID": []uuid.UUID{},
		"a list, each item a list, each item a number": [][]float32{},
	} {
		if got := describeType(reflect.TypeOf(value)); got != want {
			t.Errorf("describeType(%T) = %q, want %q", value, got, want)
		}
	}
	// A type the check does not know is let through to the decoder.
	if err := checkValue("x", "v", reflect.TypeOf(make(chan int)), false); err != nil {
		t.Errorf("checkValue on an unknown kind: %v", err)
	}
}

// Every request struct a handler decodes can be described: no field falls
// through to "any value" except those declared as any.
func TestRequestStructsAreDescribable(t *testing.T) {
	for _, req := range []any{
		models.CreateTicketRequest{}, models.UpdateTicketRequest{}, models.CreateSpecRequest{},
		models.UpdateSpecRequest{}, models.CreateProjectRequest{}, models.UpdateProjectRequest{},
		models.CreateAPIKeyRequest{}, models.ReportCostRequest{}, models.TransitionTicketRequest{},
	} {
		for _, f := range bodyFields(reflect.TypeOf(req)) {
			if strings.Contains(describeType(f.Type), "any value") {
				t.Errorf("%T.%s is described as any value", req, f.Name)
			}
		}
	}
}

func TestCheckQuery(t *testing.T) {
	allowed := []QueryParam{param("q"), intParam("limit", 1, 50), enumParam("priority", models.Priority(""))}
	cases := []struct{ query, want string }{
		{"q=x&limit=50&priority=high", ""},
		{"q=&limit=&priority=", ""},
		{"zz=1", "zz: unknown query parameter; accepted parameters are q, limit, priority"},
		{"limit=51", `limit: expected an integer from 1 to 50, got "51"`},
		{"limit=ten", `limit: expected an integer from 1 to 50, got "ten"`},
		{"priority=urgent", `priority: "urgent" is not a valid priority; valid values are critical, high, medium, low`},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil)
		err := checkQuery(r, allowed)
		if got := fmt.Sprint(err); (tc.want == "" && err != nil) || (tc.want != "" && got != tc.want) {
			t.Errorf("%s: error = %v, want %q", tc.query, err, tc.want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/?"+url.Values{"x": {"1"}}.Encode(), nil)
	if err := checkQuery(r, nil); err == nil || err.Error() != "x: unknown query parameter; this endpoint takes no query parameters" {
		t.Errorf("error = %v", err)
	}
	if RouteKey("/") != "/" || RouteKey("/a/") != "/a" {
		t.Error("RouteKey")
	}
}

// Every filter parseTicketFilter reads is declared, or StrictQuery would
// refuse it before the handler saw it.
func TestTicketFilterParamsAreDeclared(t *testing.T) {
	declared := map[string]bool{}
	for _, p := range ticketFilterParams {
		declared[p.Name] = true
	}
	for _, name := range []string{
		"status", "type", "ticket_type", "priority", "spec_id", "sub_project_id", "assigned_to", "label",
		"search", "q", "created_after", "created_before", "closed_after", "closed_before", "updated_after",
		"sort", "order", "lane", "wave", "stage",
	} {
		if !declared[name] {
			t.Errorf("%s is not declared", name)
		}
		// A declared filter is read: a value it cannot use is refused by the
		// parser, or changes the filter.
		r := httptest.NewRequest(http.MethodGet, "/?"+name+"=zz-not-a-value", nil)
		filter, err := parseTicketFilter(r)
		if err == nil && reflect.DeepEqual(filter, models.TicketFilter{}) {
			t.Errorf("%s is declared but parseTicketFilter does not read it", name)
		}
	}
}

func TestWriteRefusalAndInternal(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   string
	}{
		{errors.New("title is required"), http.StatusBadRequest, "title is required"},
		{&pgconn.PgError{Code: "23503", Message: "violates foreign key constraint"}, http.StatusBadRequest, "refers to a record that does not exist"},
		{fmt.Errorf("create: %w", &pgconn.PgError{Code: "23505", Message: "duplicate key value"}), http.StatusBadRequest, "already exists"},
		{&pgconn.PgError{Code: "22P02", Message: "invalid input value for enum"}, http.StatusBadRequest, "cannot store"},
		{fmt.Errorf("create: %w", &net.OpError{Op: "dial", Err: errors.New("connection refused")}), http.StatusInternalServerError, "the request could not be carried out"},
		{&pgconn.PgError{Code: "57014", Message: "canceling statement"}, http.StatusInternalServerError, "the request could not be carried out"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		writeRefusal(rec, httptest.NewRequest(http.MethodPost, "/", nil), tc.err)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%v: status %d, body %s", tc.err, rec.Code, rec.Body)
		}
		var pgErr *pgconn.PgError
		if errors.As(tc.err, &pgErr) && strings.Contains(rec.Body.String(), pgErr.Message) {
			t.Errorf("%v: the database's text was sent: %s", tc.err, rec.Body)
		}
	}

	rec := httptest.NewRecorder()
	writeInternal(rec, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("pq: secret detail"), "failed to get ticket")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret detail") ||
		!strings.Contains(rec.Body.String(), "failed to get ticket") {
		t.Errorf("status %d, body %s", rec.Code, rec.Body)
	}
}

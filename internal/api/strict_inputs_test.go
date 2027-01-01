package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/reqbody"
)

// doRaw sends a body exactly as written, so a test can send what is not JSON.
func (ts *testServer) doRaw(method, path, apiKey, body string) *apiResponse {
	ts.t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		ts.t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)
	resp, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.t.Fatalf("read response body: %v", err)
	}
	return &apiResponse{Status: resp.StatusCode, Body: raw}
}

// refusal checks that a response is a 400 in the standard error envelope and
// returns its message.
func refusal(t *testing.T, what string, resp *apiResponse) string {
	t.Helper()
	if resp.Status != http.StatusBadRequest {
		t.Errorf("%s: status = %d, want 400; body: %s", what, resp.Status, resp.Body)
		return ""
	}
	if code := resp.errorCode(t); code != "BAD_REQUEST" {
		t.Errorf("%s: error code = %q, want BAD_REQUEST; body: %s", what, code, resp.Body)
	}
	return resp.errorMessage(t)
}

// bodylessWrites are the POST and PATCH routes that take no body. Every other
// POST and PATCH route must refuse a body it cannot accept; a new route that
// takes none is added here.
var bodylessWrites = map[string]bool{
	"POST /api/v1/projects/{slug}/keys/{keyID}/rotate":       true,
	"POST /api/v1/projects/{slug}/memories/{memoryID}/erase": true,
	"POST /api/v1/projects/{slug}/archive":                   true,
	"POST /api/v1/projects/{slug}/restore":                   true,
	"POST /api/v1/projects/{slug}/lanes/{laneID}/heartbeat":  true,
}

// routeQuery is the query string a route needs before it looks at its body.
var routeQuery = map[string]string{
	"PATCH /api/v1/suggestions": "?id=00000000-0000-4000-8000-000000000000",
}

// TestStrictInputs walks every route the router serves (requirement A1):
//
//   - a query parameter the route does not take is 400, naming the parameter
//   - on a route that takes a body, a field it does not know is 400, naming
//     the field, a body that is not JSON is 400, saying so, and one over
//     reqbody.MaxBytes is 413
//
// The walk is over the real router, so a route added later is held to the
// same rules without being listed here. One that decodes its body some other
// way than handlers.decodeBody fails the body checks.
func TestStrictInputs(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Strict inputs ticket")
	routes := allRoutes(t, project.Slug, ticketID)
	if len(routes) < 45 {
		t.Fatalf("route walk found only %d routes", len(routes))
	}

	served := map[string]bool{}
	for _, rt := range routes {
		served[rt.method+" "+rt.pattern] = true
	}

	t.Run("an unknown query parameter is refused on every route", func(t *testing.T) {
		for _, rt := range routes {
			what := rt.method + " " + rt.pattern
			resp := ts.do(rt.method, rt.path+"?zz_unknown=1", project.APIKey, nil)
			msg := refusal(t, what, resp)
			if !strings.HasPrefix(msg, "zz_unknown: unknown query parameter; ") {
				t.Errorf("%s: message = %q", what, msg)
			}
			// The message says what the route does take.
			for _, p := range handlers.QueryParams[what] {
				if !strings.Contains(msg, p.Name) {
					t.Errorf("%s: message does not list %q: %q", what, p.Name, msg)
				}
			}
			if len(handlers.QueryParams[what]) == 0 && !strings.Contains(msg, "takes no query parameters") {
				t.Errorf("%s: message = %q", what, msg)
			}
		}
	})

	t.Run("every route with declared query parameters exists", func(t *testing.T) {
		for key := range handlers.QueryParams {
			if !served[key] {
				t.Errorf("handlers.QueryParams lists %q, which the router does not serve", key)
			}
		}
	})

	t.Run("an unknown body field and a malformed body are refused on every route that takes a body", func(t *testing.T) {
		// An owner key, so that the owner-only routes get as far as their body.
		key := ts.newOwnerKey(project, "strict-inputs-owner")
		// And a person, for the routes that no key gets into.
		people := newSignInServer(t)
		theirs := people.newProject()
		person, _ := people.siteAdmin()
		send := func(method, path, raw string) *apiResponse {
			if strings.Contains(path, "/members") || strings.HasPrefix(path, provisioningPath) {
				return person.sendRaw(method, strings.Replace(path, project.Slug, theirs.Slug, 1), raw, nil)
			}
			return ts.doRaw(method, path, key, raw)
		}
		checked := 0
		tooLarge := paddedBody(`{"zz_unknown": 1}`, reqbody.MaxBytes+1)
		for _, rt := range routes {
			what := rt.method + " " + rt.pattern
			if rt.method != http.MethodPost && rt.method != http.MethodPatch {
				continue
			}
			if bodylessWrites[what] {
				continue
			}
			checked++
			path := rt.path + routeQuery[what]

			msg := refusal(t, what+" with an unknown field", send(rt.method, path, `{"zz_unknown": 1}`))
			if !strings.HasPrefix(msg, "zz_unknown: unknown field; accepted fields are ") {
				t.Errorf("%s with an unknown field: message = %q", what, msg)
			}

			msg = refusal(t, what+" with malformed JSON", send(rt.method, path, `{"zz_unknown": `))
			if !strings.Contains(msg, "not valid JSON") {
				t.Errorf("%s with malformed JSON: message = %q", what, msg)
			}

			msg = refusal(t, what+" with an empty body", send(rt.method, path, ""))
			if !strings.Contains(msg, "the request body is empty: expected a JSON object {") {
				t.Errorf("%s with an empty body: message = %q", what, msg)
			}

			if resp := send(rt.method, path, tooLarge); resp.Status != http.StatusRequestEntityTooLarge || resp.errorCode(t) != "REQUEST_TOO_LARGE" {
				t.Errorf("%s with a body over the limit: %d %s", what, resp.Status, resp.Body)
			}
		}
		if checked < 20 {
			t.Fatalf("only %d routes take a body", checked)
		}
		for key := range bodylessWrites {
			if !served[key] {
				t.Errorf("bodylessWrites lists %q, which the router does not serve", key)
			}
		}
	})
}

// A wrongly shaped body is refused naming the field, the shape it expects and,
// for an enum, the values it takes.
func TestBodyValidationMessages(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Validation ticket")
	base := "/api/v1/projects/" + project.Slug
	one := base + "/tickets/" + ticketID
	ticket := func(extra map[string]any) map[string]any {
		body := map[string]any{"title": "Wrongly shaped", "description": "d"}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}

	cases := []struct {
		name, method, path string
		body               any
		want               string
	}{
		{"criteria as strings", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"acceptance_criteria": []any{"it works"}}),
			"acceptance_criteria[0]: expected {id, description, passed?}, got a string"},
		{"the second criterion is wrong", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"acceptance_criteria": []any{map[string]any{"id": "ac-1", "description": "d"}, 7}}),
			"acceptance_criteria[1]: expected {id, description, passed?}, got a number"},
		{"an unknown field inside a criterion", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"acceptance_criteria": []any{map[string]any{"id": "ac-1", "text": "d"}}}),
			"acceptance_criteria[0].text: unknown field; accepted fields are id, description, passed"},
		{"a criterion field of the wrong type", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"acceptance_criteria": []any{map[string]any{"id": 1}}}),
			"acceptance_criteria[0].id: expected a string, got a number"},
		{"criteria that are not a list", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"acceptance_criteria": "it works"}),
			"acceptance_criteria: expected a list, each item {id, description, passed?}, got a string"},
		{"labels that are not strings", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"labels": []any{"a", 2}}),
			"labels[1]: expected a string, got a number"},
		{"a title that is a number", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"title": 5}),
			"title: expected a string, got a number"},
		{"a spec id that is not a UUID", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"spec_id": "the-spec"}),
			`spec_id: expected a spec's display id (such as HDN-S3) or UUID, got "the-spec"`},
		{"links that are not objects", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"links": []any{"HDN-1"}}),
			"links[0]: expected {ticket_id, link_type}, got a string"},
		{"a field in the wrong case", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"Priority": "high"}),
			"Priority: unknown field; accepted fields are "},
		{"a body that is a list", http.MethodPost, base + "/tickets", []any{ticket(nil)},
			"the request body: expected a JSON object {sub_project_id?, spec_id?, parent_ticket_id?, title, description, "},
		{"a cost that is text", http.MethodPost, one + "/cost",
			map[string]any{"tokens_in": "many"}, "tokens_in: expected an integer, got a string"},
		{"a cost that is a fraction", http.MethodPost, one + "/cost",
			map[string]any{"tokens_in": 1.5}, "tokens_in: expected an integer, got 1.5"},
		{"dollars as text", http.MethodPost, one + "/cost",
			map[string]any{"dollars": "0.5"}, "dollars: expected a number, got a string"},
		{"passed as text", http.MethodPost, one + "/criteria/ac-1",
			map[string]any{"passed": "yes"}, "passed: expected true or false, got a string"},
		{"an expiry that is not a time", http.MethodPost, base + "/keys",
			map[string]any{"name": "k", "expires_at": "tomorrow"},
			`expires_at: expected an RFC 3339 timestamp (2026-01-31T09:00:00Z), got "tomorrow"`},
		{"project settings of the wrong shape", http.MethodPatch, base,
			map[string]any{"settings": map[string]any{"agent_defaults": map[string]any{"max_attempts": "3"}}},
			"settings.agent_defaults.max_attempts: expected an integer, got a string"},
		{"an unknown project setting", http.MethodPatch, base,
			map[string]any{"settings": map[string]any{"colour": "red"}},
			"settings.colour: unknown field; accepted fields are labels, default_branch, agent_defaults"},
		{"a wave placement", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"wave": 1}), "wave: expected a string, got a number"},
		{"a wave named in another field", http.MethodPost, base + "/tickets",
			ticket(map[string]any{"wave_id": "HDN-L1-W1"}), "wave_id: a new ticket is placed in a wave with wave"},
		{"a lane status that is not one", http.MethodPost, base + "/lanes/HDN-L1/transition",
			map[string]any{"status": "done"}, `status: "done" is not a valid lane status; valid values are planned, active, at_gate, closed, abandoned`},
		{"a wave status that is not one", http.MethodPost, base + "/waves/HDN-L1-W1/transition",
			map[string]any{"status": "done"}, `status: "done" is not a valid wave status; valid values are planned, active, merged, deployed, closed, cancelled`},
		{"an agent cap that is not a number", http.MethodPost, base + "/lanes",
			map[string]any{"name": "L", "agent_cap": "two"}, "agent_cap: expected an integer, got a string"},
		{"wave tickets that are not a list", http.MethodPut, base + "/waves/HDN-L1-W1/tickets",
			map[string]any{"tickets": "HDN-1", "reason": "r"}, "tickets: expected a list, each item a string, got a string"},
		{"a lane's status in a PATCH", http.MethodPatch, base + "/lanes/HDN-L1",
			map[string]any{"status": "active"}, "status: status cannot be changed via PATCH"},
		{"a status in a PATCH", http.MethodPatch, one,
			map[string]any{"status": "done"}, "status: status cannot be changed via PATCH"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := refusal(t, tc.name, ts.do(tc.method, tc.path, project.APIKey, tc.body))
			if !strings.HasPrefix(msg, tc.want) {
				t.Errorf("message = %q\nwant prefix %q", msg, tc.want)
			}
		})
	}

	t.Run("a body with trailing data", func(t *testing.T) {
		msg := refusal(t, "trailing", ts.doRaw(http.MethodPost, one+"/notes", project.APIKey, `{"notes": "a"} {"notes": "b"}`))
		if !strings.Contains(msg, "more than one JSON value") {
			t.Errorf("message = %q", msg)
		}
	})

	t.Run("malformed JSON says where", func(t *testing.T) {
		msg := refusal(t, "malformed", ts.doRaw(http.MethodPost, one+"/notes", project.APIKey, "{\n  \"notes\": oops\n}"))
		if !strings.Contains(msg, "not valid JSON") || !strings.Contains(msg, "at line 2, column 12") {
			t.Errorf("message = %q", msg)
		}
	})

	t.Run("null is a field left out", func(t *testing.T) {
		ts.do(http.MethodPost, base+"/tickets", project.APIKey,
			ticket(map[string]any{"labels": nil, "effort": nil, "spec_id": nil})).expectStatus(t, http.StatusCreated)
	})

	t.Run("nothing answers with a bare 'invalid request body'", func(t *testing.T) {
		for _, tc := range cases {
			resp := ts.do(tc.method, tc.path, project.APIKey, tc.body)
			if strings.Contains(string(resp.Body), "invalid request body") {
				t.Errorf("%s: %s", tc.name, resp.Body)
			}
		}
	})
}

// Every refusal of an enum value lists the values the enum takes.
func TestEnumErrorsListTheValidValues(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Enum ticket")
	base := "/api/v1/projects/" + project.Slug
	one := base + "/tickets/" + ticketID

	var spec struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, base+"/specs", project.APIKey,
		map[string]any{"title": "Enum spec", "description": "d", "author": "t"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)

	enum := func(e models.Enum) []string { return e.EnumValues() }
	ticketBody := func(field string, value any) map[string]any {
		return map[string]any{"title": "Enum", "description": "d", field: value}
	}

	cases := []struct {
		name, method, path string
		body               any
		field              string
		values             []string
	}{
		{"create: ticket_type", http.MethodPost, base + "/tickets", ticketBody("ticket_type", "chore"), "ticket_type", enum(models.TicketType(""))},
		{"create: priority", http.MethodPost, base + "/tickets", ticketBody("priority", "urgent"), "priority", enum(models.Priority(""))},
		{"create: effort", http.MethodPost, base + "/tickets", ticketBody("effort", "huge"), "effort", enum(models.Effort(""))},
		{"create: status", http.MethodPost, base + "/tickets", ticketBody("status", "open"), "status", []string{"backlog", "ready"}},
		{"create: link type", http.MethodPost, base + "/tickets",
			ticketBody("links", []any{map[string]any{"ticket_id": ticketID, "link_type": "blocks"}}),
			"links[0].link_type", enum(models.TicketLinkType(""))},
		{"update: ticket_type", http.MethodPatch, one, map[string]any{"ticket_type": "chore"}, "ticket_type", enum(models.TicketType(""))},
		{"update: priority", http.MethodPatch, one, map[string]any{"priority": "urgent"}, "priority", enum(models.Priority(""))},
		{"update: effort", http.MethodPatch, one, map[string]any{"effort": "huge"}, "effort", enum(models.Effort(""))},
		{"update: an empty effort", http.MethodPatch, one, map[string]any{"effort": ""}, "effort", enum(models.Effort(""))},
		{"update: a priority of the wrong type", http.MethodPatch, one, map[string]any{"priority": 1}, "priority", enum(models.Priority(""))},
		{"transition: status", http.MethodPost, one + "/transition", map[string]any{"status": "closed"}, "status", enum(models.TicketStatus(""))},
		{"link: link_type", http.MethodPost, one + "/links", map[string]any{"ticket_id": ticketID, "link_type": "blocks"}, "link_type", enum(models.TicketLinkType(""))},
		{"log: kind", http.MethodPost, one + "/log", map[string]any{"message": "m", "kind": "note"}, "kind", enum(models.LogKind(""))},
		{"spec transition: status", http.MethodPost, base + "/specs/" + spec.ID + "/transition", map[string]any{"status": "done"}, "status", enum(models.SpecStatus(""))},
		{"suggestion: status", http.MethodPatch, "/api/v1/suggestions?id=00000000-0000-4000-8000-000000000000", map[string]any{"status": "closed"}, "status", enum(models.SuggestionStatus(""))},
		{"suggestion: no status", http.MethodPatch, "/api/v1/suggestions?id=00000000-0000-4000-8000-000000000000", map[string]any{}, "status", enum(models.SuggestionStatus(""))},
		{"key: role", http.MethodPost, base + "/keys", map[string]any{"name": "k", "role": "admin"}, "role", []string{"agent", "owner"}},

		{"query: ticket status", http.MethodGet, base + "/tickets?status=ready,open", nil, "status", enum(models.TicketStatus(""))},
		{"query: ticket type", http.MethodGet, base + "/tickets?type=chore", nil, "type", enum(models.TicketType(""))},
		{"query: ticket priority", http.MethodGet, base + "/tickets/count?priority=urgent", nil, "priority", enum(models.Priority(""))},
		{"query: sort", http.MethodGet, base + "/tickets?sort=colour", nil, "sort", []string{"created_at", "updated_at", "closed_at", "priority"}},
		{"query: order", http.MethodGet, base + "/tickets?order=up", nil, "order", []string{"asc", "desc"}},
		{"query: next type", http.MethodGet, base + "/tickets/next?type=chore", nil, "type", enum(models.TicketType(""))},
		{"query: next priority", http.MethodGet, base + "/tickets/next?priority=urgent", nil, "priority", enum(models.Priority(""))},
		{"query: log kind", http.MethodGet, one + "/log?kind=note", nil, "kind", enum(models.LogKind(""))},
		{"query: spec status", http.MethodGet, base + "/specs?status=done", nil, "status", enum(models.SpecStatus(""))},
		{"query: suggestion status", http.MethodGet, "/api/v1/suggestions?status=closed", nil, "status", enum(models.SuggestionStatus(""))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := refusal(t, tc.name, ts.do(tc.method, tc.path, project.APIKey, tc.body))
			if !strings.HasPrefix(msg, tc.field+": ") && !strings.HasPrefix(msg, tc.field+" ") {
				t.Errorf("message does not start with the field %q: %q", tc.field, msg)
			}
			for _, value := range tc.values {
				if !strings.Contains(msg, value) {
					t.Errorf("message does not list %q: %q", value, msg)
				}
			}
		})
	}

	t.Run("a transition the status does not allow lists the ones it does", func(t *testing.T) {
		msg := refusal(t, "ticket", ts.do(http.MethodPost, one+"/transition", project.APIKey, map[string]any{"status": "done"}))
		for _, value := range models.ValidTicketTransitions[models.TicketStatusBacklog] {
			if !strings.Contains(msg, string(value)) {
				t.Errorf("message does not list %q: %q", value, msg)
			}
		}
		msg = refusal(t, "spec", ts.do(http.MethodPost, base+"/specs/"+spec.ID+"/transition", project.APIKey, map[string]any{"status": "complete"}))
		if !strings.Contains(msg, "review") {
			t.Errorf("message does not list review: %q", msg)
		}
	})

	t.Run("the URL's link type", func(t *testing.T) {
		msg := refusal(t, "unlink", ts.do(http.MethodDelete, one+"/links/blocks/"+ticketID, project.APIKey, nil))
		for _, value := range enum(models.TicketLinkType("")) {
			if !strings.Contains(msg, value) {
				t.Errorf("message does not list %q: %q", value, msg)
			}
		}
	})
}

// Query parameters with a range are refused outside it, not replaced by a
// default.
func TestQueryRanges(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Range ticket")
	base := "/api/v1/projects/" + project.Slug

	refused := []struct{ path, want string }{
		{base + "/tickets?per_page=500", `per_page: expected an integer from 1 to 200, got "500"`},
		{base + "/tickets?per_page=0", `per_page: expected an integer from 1 to 200, got "0"`},
		{base + "/tickets?per_page=many", `per_page: expected an integer from 1 to 200, got "many"`},
		{base + "/tickets?page=0", `page: expected an integer from 1 to 10000000, got "0"`},
		{base + "/specs?per_page=201", `per_page: expected an integer from 1 to 200, got "201"`},
		{base + "/sub-projects?page=-1", `page: expected an integer from 1 to 10000000, got "-1"`},
		{"/api/v1/projects?per_page=1000", `per_page: expected an integer from 1 to 200, got "1000"`},
		{"/api/v1/suggestions?per_page=x", `per_page: expected an integer from 1 to 200, got "x"`},
		{"/api/v1/activity?limit=201", `limit: expected an integer from 1 to 200, got "201"`},
		{base + "/memories?limit=0", `limit: expected an integer from 1 to 200, got "0"`},
		{base + "/analytics?days=400", `days: expected an integer from 1 to 365, got "400"`},
		{base + "/tickets/search?q=x&limit=51", `limit: expected an integer from 1 to 50, got "51"`},
		{base + "/tickets/" + ticketID + "/log?per_page=201", `per_page: expected an integer from 1 to 200, got "201"`},
		{base + "/tickets/count?per_page=201", `per_page: expected an integer from 1 to 200, got "201"`},
	}
	for _, tc := range refused {
		if msg := refusal(t, tc.path, ts.do(http.MethodGet, tc.path, project.APIKey, nil)); msg != tc.want {
			t.Errorf("%s: message = %q, want %q", tc.path, msg, tc.want)
		}
	}

	served := []string{
		base + "/tickets?per_page=200&page=1&sort=updated_at&order=desc",
		base + "/tickets?per_page=&status=",
		base + "/tickets/count?per_page=1&page=3&sort=closed_at",
		base + "/tickets/summary?label=x&order=asc",
		base + "/specs?per_page=200&status=draft",
		base + "/analytics?days=365",
		base + "/memories?limit=200",
		base + "/ignite?agent=someone",
		"/api/v1/activity?limit=50&projects=",
		"/api/v1/onboarding?format=json",
		"/api/v1/agent-api?format=json",
	}
	for _, path := range served {
		ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK)
	}

	t.Run("the page size is the one asked for", func(t *testing.T) {
		var page struct {
			Pagination struct {
				PerPage int `json:"per_page"`
			} `json:"pagination"`
		}
		ts.do(http.MethodGet, base+"/tickets?per_page=200", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &page)
		if page.Pagination.PerPage != 200 {
			t.Errorf("per_page = %d, want 200", page.Pagination.PerPage)
		}
	})

	t.Run("a path the router does not serve is still 404", func(t *testing.T) {
		ts.do(http.MethodGet, base+"/nothing-here?x=1", project.APIKey, nil).expectStatus(t, http.StatusNotFound)
	})
}

// A rule the database holds is answered in fixed words, never in its own. (A
// duplicate sub-project slug has an answer of its own, 409: see
// TestSubProjectCreateValidation.)
func TestDatabaseTextIsNotSent(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug

	cases := []struct {
		name, path string
		body       map[string]any
	}{
		{"a ticket in a sub-project that does not exist", base + "/tickets", map[string]any{
			"title": "t", "description": "d", "sub_project_id": "00000000-0000-4000-8000-000000000000"}},
		{"a spec in a sub-project that does not exist", base + "/specs", map[string]any{
			"title": "t", "description": "d", "author": "a", "sub_project_id": "00000000-0000-4000-8000-000000000000"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := ts.do(http.MethodPost, tc.path, project.APIKey, tc.body)
			msg := refusal(t, tc.name, resp)
			for _, leak := range []string{"SQLSTATE", "constraint", "violates", "ERROR:", "relation"} {
				if strings.Contains(string(resp.Body), leak) {
					t.Errorf("the response carries database text (%q): %s", leak, resp.Body)
				}
			}
			if msg == "" {
				t.Errorf("no message: %s", resp.Body)
			}
		})
	}
}

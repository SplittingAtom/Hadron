package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/openapi"
)

// The web UI's page tests run against a stand-in for this server
// (web/src/test/strict-server.ts) that refuses what the server refuses: a
// route it does not have, a query parameter a route does not take, an integer
// outside its range, a body field an endpoint does not accept. What it knows
// of the server is one file, webRoutesFile, and that file is not written by
// hand: it is read off the OpenAPI document, which is itself built from the
// router, handlers.QueryParams and the request structs. The test below fails
// when the file and the document differ, so the stand-in cannot fall behind
// the server (as it had, on the stage, lane and wave ticket filters).
const webRoutesFile = "web/src/test/server-routes.json"

// updateWebEnv, set to 1, makes the test write the file instead of failing.
const updateWebEnv = "HADRON_UPDATE_WEB"

// webRoutes is every route under /api/v1 as the stand-in spells it: "METHOD
// path" without the prefix, with the route's query parameters and, when it
// takes a body, the body's fields.
//
// A query parameter is true (any text), [min, max] (an integer in a range) or
// a list of values (an enum, or a comma-separated list of an enum's values).
// A body field is true (any value), an object of its own fields, or a
// one-item list holding the fields of each item of a list of objects.
func webRoutes(t *testing.T) map[string]any {
	t.Helper()
	doc := apiDocument()
	routes := map[string]any{}
	for template, item := range doc.Paths {
		path, underAPI := strings.CutPrefix(template, "/api/v1")
		if !underAPI {
			continue
		}
		for method, op := range item {
			route := map[string]any{}
			query := map[string]any{}
			for _, p := range op.Parameters {
				if p.In == "query" {
					query[p.Name] = webQueryParam(t, doc, p)
				}
			}
			if len(query) > 0 {
				route["query"] = query
			}
			if op.RequestBody != nil {
				schema := op.RequestBody.Content["application/json"].Schema
				fields, isObject := webBodyFields(t, doc, schema, nil).(map[string]any)
				if !isObject {
					t.Errorf("%s %s: the request body is not an object with fields", method, template)
				}
				route["body"] = fields
			}
			routes[strings.ToUpper(method)+" "+path] = route
		}
	}
	return routes
}

// webOpenQuery names the query parameters whose schema lists values and whose
// every other value the server still takes: format is json or, for anything
// else, Markdown. The stand-in must not refuse what the server takes, so it
// checks no value of these. TestWebStrictServerRefusesOnlyWhatTheServerRefuses
// fails for a parameter that belongs here and is not, or is here and need not
// be.
var webOpenQuery = map[string]bool{"format": true}

func webQueryParam(t *testing.T, doc *openapi.Document, p *openapi.Parameter) any {
	t.Helper()
	if webOpenQuery[p.Name] {
		return true
	}
	schema, ok := doc.Resolve(p.Schema)
	if !ok {
		t.Fatalf("the schema of the query parameter %s does not resolve", p.Name)
	}
	if schema.Type == "array" && schema.Items != nil {
		if schema, ok = doc.Resolve(schema.Items); !ok {
			t.Fatalf("the items of the query parameter %s do not resolve", p.Name)
		}
	}
	switch {
	case len(schema.Enum) > 0:
		return schema.Enum
	case schema.Type == "integer" && schema.Minimum != nil && schema.Maximum != nil:
		return []int{*schema.Minimum, *schema.Maximum}
	}
	return true
}

// webBodyFields is the fields of a request schema, as deep as the schema says
// what they are. Anything the schema leaves open (a free-form object, a
// choice between shapes, a scalar) is true. within holds the components
// being read, so a schema that contains itself ends.
func webBodyFields(t *testing.T, doc *openapi.Document, schema *openapi.Schema, within []string) any {
	t.Helper()
	if schema == nil {
		return true
	}
	if schema.Ref != "" {
		for _, name := range within {
			if name == schema.Ref {
				return true
			}
		}
		within = append(within[:len(within):len(within)], schema.Ref)
	}
	resolved, ok := doc.Resolve(schema)
	if !ok {
		t.Fatalf("the request schema %s does not resolve", schema.Ref)
	}
	switch {
	case resolved.Type == "array":
		if item, isObject := webBodyFields(t, doc, resolved.Items, within).(map[string]any); isObject {
			return []any{item}
		}
	case len(resolved.Properties) > 0 && resolved.AdditionalProperties == nil:
		fields := map[string]any{}
		for name, property := range resolved.Properties {
			fields[name] = webBodyFields(t, doc, property, within)
		}
		return fields
	}
	return true
}

// TestWebStrictServerKnowsTheServersRoutes holds the file the web UI's
// stand-in server reads to the OpenAPI document.
func TestWebStrictServerKnowsTheServersRoutes(t *testing.T) {
	routes := webRoutes(t)
	if len(documentProblems) > 0 {
		t.Fatalf("the OpenAPI document has problems: %v", documentProblems)
	}
	want, err := json.MarshalIndent(routes, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')

	_, thisFile, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(thisFile), "..", "..", webRoutesFile)
	if os.Getenv(updateWebEnv) == "1" {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; write it with %s=1 go test ./internal/api -run TestWebStrictServer", err, updateWebEnv)
	}
	if bytes.Equal(got, want) {
		return
	}
	var file map[string]any
	if err := json.Unmarshal(got, &file); err != nil {
		t.Fatalf("%s: %v", webRoutesFile, err)
	}
	for route, spec := range routes {
		in, known := file[route]
		if !known {
			t.Errorf("the server has %s and %s does not", route, webRoutesFile)
			continue
		}
		a, _ := json.Marshal(spec)
		b, _ := json.Marshal(in)
		if !bytes.Equal(a, b) {
			t.Errorf("%s:\n  the server accepts %s\n  %s has    %s", route, a, webRoutesFile, b)
		}
	}
	for route := range file {
		if _, served := routes[route]; !served {
			t.Errorf("%s has %s, which the server does not serve", webRoutesFile, route)
		}
	}
	t.Errorf("%s is not what the server accepts. It is generated: %s=1 go test ./internal/api -run TestWebStrictServer writes it, and the web tests then run against the new file",
		webRoutesFile, updateWebEnv)
}

// TestWebStrictServerRefusesOnlyWhatTheServerRefuses puts every value check
// the stand-in makes on a query parameter to the real server: each value the
// file lists is one the server does not answer 400 to, and a value outside
// the list or the range is one it does. So the stand-in is neither stricter
// than the server (a page's test failing wrongly) nor laxer.
func TestWebStrictServerRefusesOnlyWhatTheServerRefuses(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	laneID, _ := ts.newLane(project, 1)
	var waveID string
	if err := testPool.QueryRow(context.Background(),
		`INSERT INTO waves (lane_id, seq) VALUES ($1, 1) RETURNING id::text`, laneID).Scan(&waveID); err != nil {
		t.Fatalf("insert a wave: %v", err)
	}
	ids := map[string]string{
		"{slug}":     project.Slug,
		"{ticketID}": ts.newTicket(project, "A ticket to read the log of"),
		"{laneID}":   laneID,
		"{waveID}":   waveID,
		// No such memory: the value is checked before it is looked for.
		"{memoryID}":     uuid.NewString(),
		"{benchmarkRef}": "no-such-benchmark",
	}

	// ask sends one value of one parameter and returns the status, and
	// whether a refusal is about that parameter ("limit: expected ...") and
	// not about something else the request lacks.
	ask := func(method, path, name, value string) (status int, aboutIt bool) {
		resp := ts.do(method, "/api/v1"+path+"?"+url.Values{name: {value}}.Encode(), project.APIKey, nil)
		var body struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(resp.Body, &body)
		return resp.Status, strings.HasPrefix(body.Error.Message, name+":")
	}

	checked := 0
	for route, spec := range webRoutes(t) {
		query, _ := spec.(map[string]any)["query"].(map[string]any)
		method, path, _ := strings.Cut(route, " ")
		for placeholder, id := range ids {
			path = strings.ReplaceAll(path, placeholder, id)
		}
		for name, values := range query {
			var inside, outside []string
			switch values := values.(type) {
			case []string:
				inside, outside = values, []string{"not-a-value"}
			case []int:
				inside = []string{fmt.Sprint(values[0]), fmt.Sprint(values[1])}
				outside = []string{fmt.Sprint(values[0] - 1), fmt.Sprint(values[1] + 1), "many"}
			default:
				continue
			}
			if method != http.MethodGet && !strings.Contains(path, "/memories/") || strings.Contains(path, "{") {
				t.Errorf("%s: the value of %s is checked and this test does not know how to ask the server about it", route, name)
				continue
			}
			for _, value := range inside {
				if got, aboutIt := ask(method, path, name, value); got == http.StatusBadRequest && aboutIt {
					t.Errorf("%s: the stand-in takes %s=%s and the server refuses it", route, name, value)
				}
			}
			for _, value := range outside {
				if got, aboutIt := ask(method, path, name, value); got != http.StatusBadRequest || !aboutIt {
					t.Errorf("%s: the stand-in refuses %s=%s and the server answers %d, or refuses something else", route, name, value, got)
				}
			}
			checked++
		}
	}
	if checked < 30 {
		t.Errorf("%d query parameters had their values checked; more were expected", checked)
	}

	// A parameter is left open only while the server takes any value for it.
	for route, spec := range webRoutes(t) {
		query, _ := spec.(map[string]any)["query"].(map[string]any)
		method, path, _ := strings.Cut(route, " ")
		for name := range query {
			if !webOpenQuery[name] || method != http.MethodGet {
				continue
			}
			if got, _ := ask(method, strings.ReplaceAll(path, "{slug}", project.Slug), name, "not-a-value"); got == http.StatusBadRequest {
				t.Errorf("%s: %s is in webOpenQuery and the server refuses a value of it", route, name)
			}
		}
	}
}

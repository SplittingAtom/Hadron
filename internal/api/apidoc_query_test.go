package api

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/openapi"
)

// TestOpenAPIQueryParametersAreTheOnesTheServerAccepts: the query parameters
// of every operation in the document are the ones handlers.QueryParams lets
// through for its route, less the ticket filters that are only ever refused.
// A range or an enum in that table is the parameter's schema.
func TestOpenAPIQueryParametersAreTheOnesTheServerAccepts(t *testing.T) {
	router := BuildRouter(nil, nil)
	doc, problems := Document(router)
	for _, problem := range problems {
		t.Error(problem)
	}

	withQuery := 0
	for _, rt := range Routes(router) {
		var want []string
		for _, allowed := range handlers.QueryParams[rt.Key()] {
			if !handlers.DeferredTicketFilter(allowed.Name) {
				want = append(want, allowed.Name)
			}
		}
		op := doc.Paths[rt.Pattern][strings.ToLower(rt.Method)]
		var got []string
		for _, p := range op.Parameters {
			if p.In == "query" {
				got = append(got, p.Name)
			}
		}
		sort.Strings(want)
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the document has the query parameters %v, the server accepts %v", rt.Key(), got, want)
		}
		if len(want) > 0 {
			withQuery++
		}
	}
	if withQuery < 15 {
		t.Errorf("%d routes take query parameters; the table was expected to hold more", withQuery)
	}
	for key := range handlers.QueryParams {
		if _, ok := routeDocs[key]; !ok {
			t.Errorf("handlers.QueryParams has %s, which is not a documented route", key)
		}
	}

	param := func(method, path, name string) *openapi.Parameter {
		t.Helper()
		for _, p := range doc.Paths[path][method].Parameters {
			if p.In == "query" && p.Name == name {
				return p
			}
		}
		t.Fatalf("%s %s has no query parameter %s", method, path, name)
		return nil
	}
	perPage := param("get", "/api/v1/projects/{slug}/tickets", "per_page").Schema
	if perPage.Type != "integer" || perPage.Minimum == nil || *perPage.Minimum != 1 ||
		perPage.Maximum == nil || *perPage.Maximum != handlers.MaxPerPage {
		t.Errorf("per_page = %+v, want an integer from 1 to %d", perPage, handlers.MaxPerPage)
	}
	if status := param("get", "/api/v1/projects/{slug}/specs", "status").Schema; status.Ref != "#/components/schemas/SpecStatus" {
		t.Errorf("the spec list's status = %+v, want the SpecStatus enum", status)
	}
	if got := doc.Components.Schemas["SuggestionStatus"].Enum; len(got) != len(models.SuggestionStatuses) {
		t.Errorf("SuggestionStatus = %v", got)
	}
}

func TestQueryOfReportsADisagreement(t *testing.T) {
	const memories = "GET /api/v1/projects/{slug}/memories"

	params, problems := queryOf(memories, nil)
	if len(params) != 1 || params[0].Name != "limit" || params[0].Max != 200 {
		t.Errorf("an accepted parameter without a description is left out or unbounded: %+v", params)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "accepts the query parameter limit") {
		t.Errorf("problems = %v", problems)
	}

	params, problems = queryOf(memories, []openapi.Param{{Name: "limit"}, {Name: "since"}})
	if len(params) != 1 {
		t.Errorf("a parameter the server refuses is in the document: %+v", params)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "since") || !strings.Contains(problems[0], "refuses") {
		t.Errorf("problems = %v", problems)
	}

	if _, problems := queryOf(memories, []openapi.Param{{Name: "limit"}}); len(problems) != 0 {
		t.Errorf("an agreeing entry was reported: %v", problems)
	}
}

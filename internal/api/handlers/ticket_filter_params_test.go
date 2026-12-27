package handlers

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

// filterSamples holds a value the parser accepts for each ticket filter that
// does not take any string.
var filterSamples = map[string]string{
	"status":         string(models.TicketStatuses[0]),
	"type":           string(models.TicketTypes[0]),
	"ticket_type":    string(models.TicketTypes[0]),
	"priority":       string(models.Priorities[0]),
	"spec_id":        "11111111-1111-4111-8111-111111111111",
	"sub_project_id": "11111111-1111-4111-8111-111111111111",
	"created_after":  "2026-01-31T09:00:00Z",
	"created_before": "2026-01-31T09:00:00Z",
	"closed_after":   "2026-01-31T09:00:00Z",
	"closed_before":  "2026-01-31T09:00:00Z",
	"updated_after":  "2026-01-31T09:00:00Z",
	"sort":           ticketSortColumns()[0],
	"order":          "asc",
	"lane":           "HDN-L3",
	"wave":           "11111111-1111-4111-8111-111111111111",
}

// TestTicketFilterParamsReachTheWholeFilter holds ticketFilterParams, the
// list the server enforces and the OpenAPI document is built from, to
// parseTicketFilter: each parameter that is not deferred is accepted, and
// together they reach every field of the filter, so a filter added to the
// parser and not to the list fails here.
func TestTicketFilterParamsReachTheWholeFilter(t *testing.T) {
	all := url.Values{}
	for _, p := range ticketFilterParams {
		if DeferredTicketFilter(p.Name) {
			continue
		}
		value, ok := filterSamples[p.Name]
		if !ok {
			value = "sample"
		}
		all.Set(p.Name, value)

		one := url.Values{p.Name: {value}}
		filter, err := parseTicketFilter(httptest.NewRequest("GET", "/tickets?"+one.Encode(), nil))
		if err != nil {
			t.Errorf("%s=%s was refused: %v", p.Name, value, err)
			continue
		}
		if reflect.DeepEqual(filter, models.TicketFilter{}) {
			t.Errorf("%s is declared and the parser does not read it", p.Name)
		}
	}

	filter, err := parseTicketFilter(httptest.NewRequest("GET", "/tickets?"+all.Encode(), nil))
	if err != nil {
		t.Fatalf("every parameter at once was refused: %v", err)
	}
	value := reflect.ValueOf(filter)
	for i := 0; i < value.NumField(); i++ {
		if value.Field(i).IsZero() {
			t.Errorf("no declared parameter sets TicketFilter.%s", value.Type().Field(i).Name)
		}
	}

	if DeferredTicketFilter("status") || !DeferredTicketFilter(deferredTicketFilters[0][0]) {
		t.Error("DeferredTicketFilter does not tell a deferred filter from a working one")
	}
}

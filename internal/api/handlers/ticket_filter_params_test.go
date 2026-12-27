package handlers

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/openapi"
)

// sampleValue returns a value the parameter accepts.
func sampleValue(t *testing.T, p openapi.Param) string {
	t.Helper()
	switch {
	case len(p.Enum) > 0:
		return p.Enum[0]
	case p.Type == nil:
		return "sample"
	case p.Type == reflect.TypeOf(uuid.UUID{}):
		return "11111111-1111-4111-8111-111111111111"
	case p.Type == reflect.TypeOf(time.Time{}):
		return "2026-01-31T09:00:00Z"
	}
	if enum, ok := reflect.Zero(p.Type).Interface().(openapi.Enumerated); ok {
		return enum.EnumValues()[0]
	}
	t.Fatalf("no sample value for parameter %s of type %s", p.Name, p.Type)
	return ""
}

// TestTicketFilterParamsMatchTheParser holds the declared parameter list to
// parseTicketFilter in both directions: each declared parameter is read (it
// changes the filter), and the declared parameters together reach every
// field of the filter, so a filter added to the parser and not to the list
// fails here.
func TestTicketFilterParamsMatchTheParser(t *testing.T) {
	all := url.Values{}
	for _, p := range TicketFilterParams {
		value := sampleValue(t, p)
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

	// A filter the parser refuses is not declared.
	for _, deferred := range deferredTicketFilters {
		for _, p := range TicketFilterParams {
			if p.Name == deferred[0] {
				t.Errorf("%s is declared and the parser refuses it", p.Name)
			}
		}
	}
	if len(PaginationQuery) != 2 {
		t.Errorf("pagination parameters = %v", PaginationQuery)
	}
}

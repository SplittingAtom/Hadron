package handlers

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
)

// deferredTicketFilters are filters the v0.2 spec names whose data does not
// exist yet, with the feature each one waits for. They are refused rather than
// ignored: an ignored filter returns every ticket, which reads as a wrong
// answer instead of a missing feature.
var deferredTicketFilters = [][2]string{
	{"stage", "pipeline stages"},
}

// DeferredTicketFilter reports whether name is a ticket filter that is
// accepted only to be refused with its own message. The OpenAPI document
// leaves those out.
func DeferredTicketFilter(name string) bool {
	for _, deferred := range deferredTicketFilters {
		if deferred[0] == name {
			return true
		}
	}
	return false
}

const maxTicketQuery = 500

// ticketFilterParams are the query parameters parseTicketFilter reads. A name
// that is not here never reaches it: StrictQuery refuses the request. The
// deferred filters are listed so that they get their own answer.
var ticketFilterParams = params(
	"status", "type", "ticket_type", "priority", "spec_id", "sub_project_id", "assigned_to",
	"label", "search", "q",
	"created_after", "created_before", "closed_after", "closed_before", "updated_after",
	"sort", "order",
	"lane", "wave",
	"stage",
)

// ticketSortColumns lists the columns GET /tickets can sort by, in
// alphabetical order.
func ticketSortColumns() []string {
	columns := make([]string, 0, len(models.TicketSortColumns))
	for c := range models.TicketSortColumns {
		columns = append(columns, c)
	}
	sort.Strings(columns)
	return columns
}

// parseTicketFilter reads the ticket filters and the sort from the query
// string. GET /tickets, /tickets/count and /tickets/summary share it. An error
// names the parameter and says what was expected.
func parseTicketFilter(r *http.Request) (models.TicketFilter, error) {
	q := r.URL.Query()
	filter := models.TicketFilter{}

	for _, deferred := range deferredTicketFilters {
		if q.Has(deferred[0]) {
			return filter, fmt.Errorf("%s: this filter is not available yet; it arrives with %s", deferred[0], deferred[1])
		}
	}

	var err error
	if filter.Status, err = enumList(q, "status", models.TicketStatuses); err != nil {
		return filter, err
	}
	// The ticket type is `ticket_type` on a ticket and `type` on
	// GET /tickets/next, so the filter answers to both names.
	for _, name := range []string{"type", "ticket_type"} {
		types, err := enumList(q, name, models.TicketTypes)
		if err != nil {
			return filter, err
		}
		filter.TicketType = append(filter.TicketType, types...)
	}
	if filter.Priority, err = enumList(q, "priority", models.Priorities); err != nil {
		return filter, err
	}
	if filter.SpecID, err = uuidParam(q, "spec_id"); err != nil {
		return filter, err
	}
	if filter.SubProjectID, err = uuidParam(q, "sub_project_id"); err != nil {
		return filter, err
	}
	if a := q.Get("assigned_to"); a != "" {
		filter.AssignedTo = &a
	}
	filter.Labels = splitList(q.Get("label"))
	filter.Search = q.Get("search")
	filter.Query = strings.TrimSpace(q.Get("q"))
	// The same bound /tickets/search puts on its query, to cap the cost.
	if len(filter.Query) > maxTicketQuery {
		// The cut can land inside a character; the broken tail is dropped.
		filter.Query = strings.ToValidUTF8(filter.Query[:maxTicketQuery], "")
	}

	for name, target := range map[string]**time.Time{
		"created_after":  &filter.CreatedAfter,
		"created_before": &filter.CreatedBefore,
		"closed_after":   &filter.ClosedAfter,
		"closed_before":  &filter.ClosedBefore,
		"updated_after":  &filter.UpdatedAfter,
	} {
		if *target, err = timeParam(q, name); err != nil {
			return filter, err
		}
	}

	if err := laneFilters(strings.TrimSpace(q.Get("lane")), strings.TrimSpace(q.Get("wave")), &filter); err != nil {
		return filter, err
	}

	filter.Sort = q.Get("sort")
	if _, ok := models.TicketSortColumns[filter.Sort]; filter.Sort != "" && !ok {
		return filter, fmt.Errorf("sort: expected one of %s, got %q", strings.Join(ticketSortColumns(), ", "), filter.Sort)
	}
	filter.Order = q.Get("order")
	if filter.Order != "" && filter.Order != "asc" && filter.Order != "desc" {
		return filter, fmt.Errorf("order: expected asc or desc, got %q", filter.Order)
	}

	return filter, nil
}

// splitList splits a comma-separated parameter, dropping empty entries.
func splitList(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// enumList reads a comma-separated parameter whose values must all belong to
// an enum.
func enumList[T ~string](q url.Values, name string, valid []T) ([]T, error) {
	var out []T
	for _, v := range splitList(q.Get(name)) {
		known := false
		for _, candidate := range valid {
			if string(candidate) == v {
				known = true
				break
			}
		}
		if !known {
			names := make([]string, len(valid))
			for i, candidate := range valid {
				names[i] = string(candidate)
			}
			return nil, fmt.Errorf("%s: expected one or more of %s (comma-separated), got %q", name, strings.Join(names, ", "), v)
		}
		out = append(out, T(v))
	}
	return out, nil
}

func uuidParam(q url.Values, name string) (*uuid.UUID, error) {
	raw := q.Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: expected a UUID, got %q", name, raw)
	}
	return &id, nil
}

// timeParam reads a point in time: an RFC 3339 timestamp, or a plain date,
// which means the start of that day in UTC.
func timeParam(q url.Values, name string) (*time.Time, error) {
	raw := strings.TrimSpace(q.Get(name))
	if raw == "" {
		return nil, nil
	}
	// A "+" in a query string decodes to a space, so an offset such as
	// +02:00 sent without escaping arrives as " 02:00". No valid value holds
	// a space, so it is put back.
	t, err := time.Parse(time.RFC3339, strings.ReplaceAll(raw, " ", "+"))
	if err != nil {
		t, err = time.Parse(time.DateOnly, raw)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: expected an RFC 3339 timestamp (2026-01-31T09:00:00Z) or a date (2026-01-31, midnight UTC), got %q", name, raw)
	}
	return &t, nil
}

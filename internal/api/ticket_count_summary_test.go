package api_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

type ticketSummary struct {
	Total    int            `json:"total"`
	ByStatus map[string]int `json:"by_status"`
	ByLabel  map[string]int `json:"by_label"`
}

func (f *filterFixture) count(t *testing.T, query string) int {
	t.Helper()
	var out struct {
		Count *int `json:"count"`
	}
	f.ts.do(http.MethodGet, f.base+"/count?"+query, f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	if out.Count == nil {
		t.Fatalf("count?%s returned no count", query)
	}
	return *out.Count
}

func (f *filterFixture) summary(t *testing.T, query string) ticketSummary {
	t.Helper()
	var out ticketSummary
	f.ts.do(http.MethodGet, f.base+"/summary?"+query, f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// statuses fills in the statuses a case does not name with zero: the summary
// reports every status.
func statuses(nonZero map[string]int) map[string]int {
	out := map[string]int{
		"backlog": 0, "ready": 0, "assigned": 0, "in_progress": 0, "in_review": 0,
		"done": 0, "blocked": 0, "changes_requested": 0, "cancelled": 0,
	}
	for k, v := range nonZero {
		out[k] = v
	}
	return out
}

// The count is checked against the table the list is checked against, so a
// filter that the list honours and the count does not fails here.
func TestTicketCountHonoursEveryListFilter(t *testing.T) {
	f := newFilterFixture(t)

	for _, tc := range filterCases(f) {
		t.Run(tc.query, func(t *testing.T) {
			want := 0
			if tc.want != "" {
				want = len(strings.Split(tc.want, ","))
			}
			if got := f.count(t, tc.query); got != want {
				t.Errorf("count = %d, want %d", got, want)
			}
			if _, total := f.list(t, tc.query); total != want {
				t.Errorf("the list's total = %d, want %d", total, want)
			}
		})
	}

	t.Run("sort, order and paging do not change the count", func(t *testing.T) {
		if got := f.count(t, "label=backend&sort=closed_at&order=asc&per_page=1&page=3"); got != 3 {
			t.Errorf("count = %d, want 3", got)
		}
	})

	t.Run("closed today", func(t *testing.T) {
		today := time.Now().UTC().Format(time.DateOnly)
		if got := f.count(t, "closed_after="+today); got != 0 {
			t.Errorf("closed today before closing anything = %d, want 0", got)
		}
		f.post(t, "keys", "transition", map[string]any{"status": "cancelled", "reason": "dropped", "agent_id": "owner"})
		if got := f.count(t, "closed_after="+today); got != 1 {
			t.Errorf("closed today = %d, want 1", got)
		}
	})
}

func TestTicketSummary(t *testing.T) {
	f := newFilterFixture(t)

	cases := []struct {
		query    string
		total    int
		byStatus map[string]int
		byLabel  map[string]int
	}{
		// The deleted ticket (cancelled, backend and security) is in none of these.
		{"", 4,
			map[string]int{"backlog": 1, "in_progress": 1, "cancelled": 2},
			map[string]int{"backend": 3, "frontend": 2, "security": 1}},
		{"label=backend", 3,
			map[string]int{"backlog": 1, "cancelled": 2},
			map[string]int{"backend": 3, "frontend": 1, "security": 1}},
		{"status=cancelled", 2,
			map[string]int{"cancelled": 2},
			map[string]int{"backend": 2, "frontend": 1}},
		{"type=feature&closed_after=2026-02-01", 1,
			map[string]int{"cancelled": 1},
			map[string]int{"backend": 1, "frontend": 1}},
		{"assigned_to=agent-x&q=dashboard", 1,
			map[string]int{"in_progress": 1},
			map[string]int{"frontend": 1}},
		{"created_before=2026-01-01", 0, nil, map[string]int{}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			got := f.summary(t, tc.query)
			if got.Total != tc.total {
				t.Errorf("total = %d, want %d", got.Total, tc.total)
			}
			if want := statuses(tc.byStatus); !reflect.DeepEqual(got.ByStatus, want) {
				t.Errorf("by_status = %v, want %v", got.ByStatus, want)
			}
			if !reflect.DeepEqual(got.ByLabel, tc.byLabel) {
				t.Errorf("by_label = %v, want %v", got.ByLabel, tc.byLabel)
			}
			if count := f.count(t, tc.query); count != got.Total {
				t.Errorf("summary total = %d but count = %d", got.Total, count)
			}
		})
	}

	// A ticket with no labels, and one whose label is listed twice, are each
	// one ticket.
	f.ts.newTicket(f.project, "No labels at all")
	f.create(t, "keys", "bug", "low", "d", "security", "security")
	got := f.summary(t, "")
	if got.Total != 6 || got.ByStatus["backlog"] != 3 {
		t.Errorf("total = %d, backlog = %d, want 6 and 3", got.Total, got.ByStatus["backlog"])
	}
	if want := map[string]int{"backend": 3, "frontend": 2, "security": 2}; !reflect.DeepEqual(got.ByLabel, want) {
		t.Errorf("by_label = %v, want %v", got.ByLabel, want)
	}

	// A project without lanes has both maps, empty, so a client never has to
	// test for a missing one.
	raw := string(f.ts.do(http.MethodGet, f.base+"/summary", f.project.APIKey, nil).Body)
	for _, want := range []string{`"by_lane":{}`, `"by_wave":{}`} {
		if !strings.Contains(raw, want) {
			t.Errorf("summary of a project without lanes lacks %s: %s", want, raw)
		}
	}
}

// An empty project still answers with the whole shape, so a client never has
// to test for a missing map.
func TestTicketCountAndSummaryOfAnEmptyProject(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	f := &filterFixture{ts: ts, project: project, base: "/api/v1/projects/" + project.Slug + "/tickets"}

	if got := f.count(t, ""); got != 0 {
		t.Errorf("count = %d, want 0", got)
	}
	got := f.summary(t, "")
	if got.Total != 0 || !reflect.DeepEqual(got.ByStatus, statuses(nil)) || got.ByLabel == nil || len(got.ByLabel) != 0 {
		t.Errorf("summary = %+v, want zero for every status and an empty by_label", got)
	}
}

// Count and summary refuse a bad filter exactly as the list does, and are not
// mistaken for ticket ids by the /tickets/{id} route.
func TestTicketCountAndSummaryRouting(t *testing.T) {
	f := newFilterFixture(t)

	for _, endpoint := range []string{"/count", "/summary"} {
		for _, tc := range []struct{ query, param string }{
			{"status=open", "status"},
			{"closed_after=today", "closed_after"},
			{"label=backend&lane=auth", "lane"},
			{"wave=2", "wave"},
			{"wave=HDN-L1", "wave"},
			{"stage=shipped", "stage"},
			{"sort=nothing", "sort"},
		} {
			resp := f.ts.do(http.MethodGet, f.base+endpoint+"?"+tc.query, f.project.APIKey, nil)
			if resp.Status != http.StatusBadRequest || !strings.HasPrefix(resp.errorMessage(t), tc.param+": ") {
				t.Errorf("GET %s?%s: status = %d, body: %s", endpoint, tc.query, resp.Status, resp.Body)
			}
		}

		// Reads need no key; writes to the same path are not routes.
		f.ts.do(http.MethodGet, f.base+endpoint, "", nil).expectStatus(t, http.StatusOK)
		f.ts.do(http.MethodPost, f.base+endpoint, f.project.APIKey, map[string]any{}).expectStatus(t, http.StatusMethodNotAllowed)
	}

	// A key for another project does not open this one.
	other := f.ts.newProject()
	for _, endpoint := range []string{"/count", "/summary"} {
		resp := f.ts.do(http.MethodGet, f.base+endpoint, other.APIKey, nil)
		if resp.Status != http.StatusForbidden && resp.Status != http.StatusUnauthorized {
			t.Errorf("GET %s with another project's key: status = %d, want it refused", endpoint, resp.Status)
		}
	}
}

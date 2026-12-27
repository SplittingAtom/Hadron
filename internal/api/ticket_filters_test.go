package api_test

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

// filterFixture is one project holding a small, known set of tickets, used to
// check what each list filter selects.
//
//	keys     bug          high    backend,security  created Jan 10
//	paging   feature      medium  frontend          created Jan 11 00:00, claimed by agent-x
//	export   enhancement  low     backend           created Jan 12, closed Feb 1 08:00
//	archive  feature      medium  backend,frontend  created Jan 13, closed Feb 2 00:00
//	ghost    bug          high    backend,security  deleted: no filter may return it
type filterFixture struct {
	ts      *testServer
	project testProject
	base    string
	ids     map[string]string
	display map[string]string
}

var filterTitles = map[string]string{
	"keys":    "Rotate signing keys",
	"paging":  "Dashboard pagination",
	"export":  "Export CSV report",
	"archive": "Archive old projects",
	"ghost":   "Rotate signing keys again",
}

func newFilterFixture(t *testing.T) *filterFixture {
	t.Helper()
	ts := newTestServer(t)
	project := ts.newProject()
	f := &filterFixture{
		ts: ts, project: project,
		base:    "/api/v1/projects/" + project.Slug + "/tickets",
		ids:     map[string]string{},
		display: map[string]string{},
	}

	f.create(t, "keys", "bug", "high", "Signing keys are a year old", "backend", "security")
	f.create(t, "paging", "feature", "medium", "The table needs pages", "frontend")
	f.create(t, "export", "enhancement", "low", "Download the table", "backend")
	f.create(t, "archive", "feature", "medium", "Hide finished work", "backend", "frontend")
	f.create(t, "ghost", "bug", "high", "Signing keys are a year old", "backend", "security")

	f.post(t, "paging", "transition", map[string]any{"status": "ready"})
	f.post(t, "paging", "claim", map[string]any{"agent_id": "agent-x", "agent_provider": "test"})
	for _, name := range []string{"export", "archive", "ghost"} {
		f.post(t, name, "transition", map[string]any{"status": "cancelled", "reason": "not needed", "agent_id": "owner"})
	}
	ts.do(http.MethodDelete, f.base+"/"+f.ids["ghost"], project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	f.setTime(t, "keys", "created_at", "2026-01-10T12:00:00Z")
	f.setTime(t, "paging", "created_at", "2026-01-11T00:00:00Z")
	f.setTime(t, "export", "created_at", "2026-01-12T12:00:00Z")
	f.setTime(t, "archive", "created_at", "2026-01-13T12:00:00Z")
	f.setTime(t, "ghost", "created_at", "2026-01-10T12:00:00Z")
	f.setTime(t, "export", "closed_at", "2026-02-01T08:00:00Z")
	f.setTime(t, "archive", "closed_at", "2026-02-02T00:00:00Z")
	f.setTime(t, "ghost", "closed_at", "2026-02-01T08:00:00Z")
	return f
}

func (f *filterFixture) create(t *testing.T, name, ticketType, priority, description string, labels ...string) {
	t.Helper()
	var out struct {
		ID        string `json:"id"`
		DisplayID string `json:"display_id"`
	}
	f.ts.do(http.MethodPost, f.base, f.project.APIKey, map[string]any{
		"title": filterTitles[name], "description": description,
		"ticket_type": ticketType, "priority": priority, "labels": labels,
	}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	f.ids[name] = out.ID
	f.display[name] = out.DisplayID
}

func (f *filterFixture) post(t *testing.T, name, action string, body map[string]any) {
	t.Helper()
	f.ts.do(http.MethodPost, f.base+"/"+f.ids[name]+"/"+action, f.project.APIKey, body).expectStatus(t, http.StatusOK)
}

// setTime puts a ticket's timestamp in the past, which the API cannot do.
func (f *filterFixture) setTime(t *testing.T, name, column, value string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(),
		`UPDATE tickets SET `+column+` = $1 WHERE id = $2`, at, f.ids[name]); err != nil {
		t.Fatalf("set %s of %s: %v", column, name, err)
	}
}

// names maps the tickets a response lists back to their fixture names, in the
// order returned.
func (f *filterFixture) names(t *testing.T, resp *apiResponse) ([]string, int) {
	t.Helper()
	var items []struct {
		ID string `json:"id"`
	}
	total := resp.expectStatus(t, http.StatusOK).decodeItems(t, &items)
	byID := map[string]string{}
	for name, id := range f.ids {
		byID[id] = name
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, byID[item.ID])
	}
	return out, total
}

func (f *filterFixture) list(t *testing.T, query string) ([]string, int) {
	t.Helper()
	return f.names(t, f.ts.do(http.MethodGet, f.base+"?"+query, f.project.APIKey, nil))
}

func sorted(names []string) string {
	out := append([]string{}, names...)
	sort.Strings(out)
	return strings.Join(out, ",")
}

// filterCases is every filter alone and in combination, with the tickets it
// must select. The count endpoint is checked against the same table.
func filterCases(f *filterFixture) []struct{ query, want string } {
	return []struct{ query, want string }{
		{"", "archive,export,keys,paging"},

		// Filters that existed before.
		{"status=cancelled", "archive,export"},
		{"status=backlog,in_progress", "keys,paging"},
		{"priority=high,low", "export,keys"},
		{"search=signing", "keys"},

		// type and ticket_type are the same filter.
		{"type=feature", "archive,paging"},
		{"ticket_type=feature", "archive,paging"},
		{"type=bug,enhancement", "export,keys"},
		{"type=bug&ticket_type=enhancement", "export,keys"},

		{"assigned_to=agent-x", "paging"},
		{"assigned_to=nobody", ""},

		// Several labels narrow: a ticket must carry all of them.
		{"label=backend", "archive,export,keys"},
		{"label=backend,frontend", "archive"},
		{"label=security,backend", "keys"},
		{"label=missing", ""},

		// After is inclusive, before is exclusive.
		{"created_after=2026-01-11T00:00:00Z", "archive,export,paging"},
		{"created_after=2026-01-11", "archive,export,paging"},
		{"created_after=2026-01-11T00:00:01Z", "archive,export"},
		{"created_before=2026-01-11T00:00:00Z", "keys"},
		{"created_before=2026-01-11", "keys"},
		{"created_after=2026-01-11&created_before=2026-01-12", "paging"},
		{"created_after=" + url.QueryEscape("2026-01-11T02:00:00+02:00"), "archive,export,paging"},
		{"created_after=2026-01-11T02:00:00+02:00", "archive,export,paging"},

		// Open tickets have no closed_at, so a closed bound leaves them out.
		{"closed_after=2026-02-01", "archive,export"},
		{"closed_after=2026-02-02", "archive"},
		{"closed_after=2026-02-03", ""},
		{"closed_before=2026-02-02", "export"},
		{"closed_after=2026-02-01&closed_before=2026-02-02", "export"},

		{"updated_after=2026-01-01", "archive,export,keys,paging"},
		{"updated_after=2999-01-01", ""},

		// q matches the way /tickets/search does.
		{"q=pagination", "paging"},
		{"q=PAGINATION", "paging"},
		{"q=" + url.QueryEscape("dashbord paginaton"), "paging"},
		{"q=" + f.display["export"], "export"},
		{"q=" + url.QueryEscape("signing keys"), "keys"},
		{"q=zzzzqqqq", ""},
		// A long query is cut to 500 bytes, as search does, without breaking a character.
		{"q=pagination" + strings.Repeat("+pagination", 80), "paging"},
		{"q=" + url.QueryEscape("pagination "+strings.Repeat("é", 300)), "paging"},

		// Combined.
		{"label=backend&status=cancelled", "archive,export"},
		{"label=backend&status=cancelled&type=feature", "archive"},
		{"label=backend&type=bug&priority=high&q=signing", "keys"},
		{"status=cancelled&closed_after=2026-02-01&closed_before=2026-02-02&label=backend", "export"},
		{"type=feature&created_after=2026-01-12", "archive"},
		{"assigned_to=agent-x&label=frontend&status=in_progress&q=dashboard&created_before=2026-01-12", "paging"},
		{"assigned_to=agent-x&label=backend", ""},
	}
}

func TestTicketListFilters(t *testing.T) {
	f := newFilterFixture(t)

	for _, tc := range filterCases(f) {
		t.Run(tc.query, func(t *testing.T) {
			got, total := f.list(t, tc.query)
			if sorted(got) != tc.want {
				t.Errorf("tickets = %q, want %q", sorted(got), tc.want)
			}
			if total != len(got) {
				t.Errorf("pagination total = %d, items = %d", total, len(got))
			}
		})
	}
}

// An agent asking what was closed today makes one call: closed_after with
// today's date.
func TestTicketListClosedToday(t *testing.T) {
	f := newFilterFixture(t)
	today := time.Now().UTC().Format(time.DateOnly)

	// keys is closed now; export was closed an hour before today began.
	f.post(t, "keys", "transition", map[string]any{"status": "cancelled", "reason": "dropped", "agent_id": "owner"})
	startOfDay, _ := time.Parse(time.DateOnly, today)
	f.setTime(t, "export", "closed_at", startOfDay.Add(-time.Hour).Format(time.RFC3339))

	got, total := f.list(t, "closed_after="+today)
	if sorted(got) != "keys" || total != 1 {
		t.Errorf("closed today = %q (total %d), want keys", sorted(got), total)
	}
}

// updated_at is set by the database, so this test moves real time forward
// instead of writing the column.
func TestTicketListUpdatedAfter(t *testing.T) {
	f := newFilterFixture(t)

	time.Sleep(50 * time.Millisecond)
	mark := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(50 * time.Millisecond)
	f.ts.do(http.MethodPatch, f.base+"/"+f.ids["paging"], f.project.APIKey,
		map[string]any{"priority": "critical"}).expectStatus(t, http.StatusOK)

	got, _ := f.list(t, "updated_after="+mark)
	if sorted(got) != "paging" {
		t.Errorf("updated after the mark = %q, want paging", sorted(got))
	}
}

func TestTicketListSort(t *testing.T) {
	f := newFilterFixture(t)
	f.setTime(t, "paging", "started_at", "2026-01-20T00:00:00Z")
	f.setTime(t, "keys", "started_at", "2026-01-21T00:00:00Z")
	f.setTime(t, "keys", "completed_at", "2026-01-22T00:00:00Z")

	cases := []struct{ query, want string }{
		{"", "archive,export,paging,keys"}, // newest first by default
		{"sort=created_at&order=asc", "keys,paging,export,archive"},
		{"sort=created_at&order=desc", "archive,export,paging,keys"},
		// A ticket without the timestamp sorts last in both directions.
		{"sort=closed_at&order=desc&status=cancelled,in_progress", "archive,export,paging"},
		{"sort=closed_at&order=asc&status=cancelled,in_progress", "export,archive,paging"},
		{"sort=started_at&order=asc&type=bug,feature&status=backlog,in_progress", "paging,keys"},
		{"sort=started_at&order=desc&status=backlog,in_progress", "keys,paging"},
		{"sort=completed_at&order=asc&status=backlog,in_progress", "keys,paging"},
		{"sort=title&order=asc", "archive,paging,export,keys"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			got, _ := f.list(t, tc.query)
			if strings.Join(got, ",") != tc.want {
				t.Errorf("order = %q, want %q", strings.Join(got, ","), tc.want)
			}
		})
	}

	t.Run("updated_at", func(t *testing.T) {
		time.Sleep(20 * time.Millisecond)
		f.ts.do(http.MethodPatch, f.base+"/"+f.ids["export"], f.project.APIKey,
			map[string]any{"priority": "critical"}).expectStatus(t, http.StatusOK)
		if got, _ := f.list(t, "sort=updated_at&order=desc"); got[0] != "export" {
			t.Errorf("most recently updated = %q, want export", got[0])
		}
		if got, _ := f.list(t, "sort=updated_at&order=asc"); got[len(got)-1] != "export" {
			t.Errorf("order = %v, want export last", got)
		}
	})

	t.Run("pages follow the sort and keep the filter's total", func(t *testing.T) {
		first, total := f.list(t, "label=backend&sort=created_at&order=asc&per_page=2&page=1")
		second, _ := f.list(t, "label=backend&sort=created_at&order=asc&per_page=2&page=2")
		if strings.Join(first, ",") != "keys,export" || strings.Join(second, ",") != "archive" || total != 3 {
			t.Errorf("pages = %v then %v, total %d", first, second, total)
		}
	})
}

// A value the filter cannot use is refused with a message that starts with the
// parameter's name, never ignored.
func TestTicketListRejectsBadFilters(t *testing.T) {
	f := newFilterFixture(t)

	cases := []struct{ query, param, mentions string }{
		{"status=open", "status", "in_review"},
		{"status=done,nope", "status", `"nope"`},
		{"type=story", "type", "enhancement"},
		{"ticket_type=story", "ticket_type", "enhancement"},
		{"priority=urgent", "priority", "critical"},
		{"spec_id=7", "spec_id", "UUID"},
		{"sub_project_id=web", "sub_project_id", "UUID"},
		{"created_after=yesterday", "created_after", "RFC 3339"},
		{"created_before=2026-13-01", "created_before", "RFC 3339"},
		{"closed_after=01/02/2026", "closed_after", "RFC 3339"},
		{"closed_before=1767225600", "closed_before", "RFC 3339"},
		{"updated_after=2026-01-01T10:00", "updated_after", "RFC 3339"},
		{"sort=deleted_at", "sort", "closed_at"},
		{"order=up", "order", "asc or desc"},
		// Named by the spec, but its data arrives in a later phase.
		{"stage=in_ci", "stage", "not available yet"},
		{"label=backend&stage=merged", "stage", "not available yet"},
		// A lane or a wave is a display id or a UUID.
		{"wave=1", "wave", "HDN-L3-W2"},
		{"lane=auth", "lane", "HDN-L3"},
		{"lane=HDN-L1-W1", "lane", "HDN-L3"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			resp := f.ts.do(http.MethodGet, f.base+"?"+tc.query, f.project.APIKey, nil).expectStatus(t, http.StatusBadRequest)
			if code := resp.errorCode(t); code != "BAD_REQUEST" {
				t.Errorf("code = %q, want BAD_REQUEST", code)
			}
			msg := resp.errorMessage(t)
			if !strings.HasPrefix(msg, tc.param+": ") || !strings.Contains(msg, tc.mentions) {
				t.Errorf("message = %q, want it to start with %q and mention %q", msg, tc.param+": ", tc.mentions)
			}
		})
	}

	// An empty value is the same as leaving the filter out.
	if got, _ := f.list(t, "status=&label=&created_after=&q=&sort=&order=&lane=&wave="); sorted(got) != "archive,export,keys,paging" {
		t.Errorf("empty filters = %q, want every ticket", sorted(got))
	}
}

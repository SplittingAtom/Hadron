package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The tests in this file cover the typed project settings (HDN-23):
// merged_means_done, lane_stale_minutes and run_overdue_minutes, read and
// written through the project endpoints.

type settingsView struct {
	Labels            []string       `json:"labels"`
	MergedMeansDone   *bool          `json:"merged_means_done"`
	LaneStaleMinutes  *int           `json:"lane_stale_minutes"`
	RunOverdueMinutes map[string]int `json:"run_overdue_minutes"`
	DefaultAgentCap   *int           `json:"default_agent_cap"`
}

type projectSettingsFixture struct {
	ts      *testServer
	project testProject
	path    string
}

func newProjectSettings(t *testing.T) *projectSettingsFixture {
	ts := newTestServer(t)
	project := ts.newProject()
	return &projectSettingsFixture{ts: ts, project: project, path: "/api/v1/projects/" + project.Slug}
}

func (f *projectSettingsFixture) read(t *testing.T) settingsView {
	t.Helper()
	var out struct {
		Settings settingsView `json:"settings"`
	}
	f.ts.do(http.MethodGet, f.path, f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out.Settings
}

func (f *projectSettingsFixture) patch(key string, settings map[string]any) *apiResponse {
	return f.ts.do(http.MethodPatch, f.path, key, map[string]any{"settings": settings})
}

// stored reads projects.settings as the database holds it.
func (f *projectSettingsFixture) stored(t *testing.T) map[string]any {
	t.Helper()
	var raw []byte
	if err := testPool.QueryRow(context.Background(), `SELECT settings FROM projects WHERE slug = $1`, f.project.Slug).Scan(&raw); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode settings %s: %v", raw, err)
	}
	return out
}

func assertSettings(t *testing.T, got settingsView, on bool, stale int, overdue map[string]int) {
	t.Helper()
	if got.MergedMeansDone == nil || *got.MergedMeansDone != on {
		t.Errorf("merged_means_done = %v, want %v", got.MergedMeansDone, on)
	}
	if got.LaneStaleMinutes == nil || *got.LaneStaleMinutes != stale {
		t.Errorf("lane_stale_minutes = %v, want %d", got.LaneStaleMinutes, stale)
	}
	if len(got.RunOverdueMinutes) != len(overdue) {
		t.Errorf("run_overdue_minutes = %v, want %v", got.RunOverdueMinutes, overdue)
	}
	for role, minutes := range overdue {
		if got.RunOverdueMinutes[role] != minutes {
			t.Errorf("run_overdue_minutes.%s = %d, want %d", role, got.RunOverdueMinutes[role], minutes)
		}
	}
}

var defaultOverdue = map[string]int{"implementer": 120, "reviewer": 45, "chore": 30, "other": 60}

func TestProjectSettingsDefaults(t *testing.T) {
	f := newProjectSettings(t)

	// A project that never set anything reads its defaults, from every
	// endpoint that returns a project.
	assertSettings(t, f.read(t), false, 30, defaultOverdue)
	if cap := f.read(t).DefaultAgentCap; cap == nil || *cap != 3 {
		t.Errorf("default_agent_cap = %v on a project that never set it, want the default 3", cap)
	}

	var listed []struct {
		Slug     string       `json:"slug"`
		Settings settingsView `json:"settings"`
	}
	f.ts.do(http.MethodGet, "/api/v1/projects?per_page=100", "", nil).expectStatus(t, http.StatusOK).decodeItems(t, &listed)
	found := false
	for _, p := range listed {
		if p.Slug == f.project.Slug {
			found = true
			assertSettings(t, p.Settings, false, 30, defaultOverdue)
		}
	}
	if !found {
		t.Error("the project is not in the first page of the list")
	}

	var created struct {
		Settings settingsView `json:"settings"`
	}
	f.ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "With settings", "slug": unique("set"), "code": uniqueCode(),
		"settings": map[string]any{"merged_means_done": true, "run_overdue_minutes": map[string]any{"chore": 10}},
	}, f.ts.browserHeaders()).expectStatus(t, http.StatusCreated).decodeData(t, &created)
	assertSettings(t, created.Settings, true, 30, map[string]int{"implementer": 120, "reviewer": 45, "chore": 10, "other": 60})
}

func TestProjectSettingsUpdate(t *testing.T) {
	f := newProjectSettings(t)

	// The answer to the PATCH carries the settings in effect.
	var patched struct {
		Settings settingsView `json:"settings"`
	}
	f.patch(f.project.APIKey, map[string]any{
		"merged_means_done": true, "lane_stale_minutes": 20, "run_overdue_minutes": map[string]any{"reviewer": 90},
	}).expectStatus(t, http.StatusOK).decodeData(t, &patched)
	want := map[string]int{"implementer": 120, "reviewer": 90, "chore": 30, "other": 60}
	assertSettings(t, patched.Settings, true, 20, want)
	assertSettings(t, f.read(t), true, 20, want)

	// A setting that is left out is kept, and so is a role.
	f.patch(f.project.APIKey, map[string]any{"run_overdue_minutes": map[string]any{"other": 15}}).expectStatus(t, http.StatusOK)
	want["other"] = 15
	assertSettings(t, f.read(t), true, 20, want)
	f.patch(f.project.APIKey, map[string]any{"labels": []string{"a", "b"}}).expectStatus(t, http.StatusOK)
	assertSettings(t, f.read(t), true, 20, want)

	// A PATCH of another field leaves the settings alone.
	f.ts.do(http.MethodPatch, f.path, f.project.APIKey, map[string]any{"description": "changed"}).expectStatus(t, http.StatusOK)
	assertSettings(t, f.read(t), true, 20, want)
	if labels := f.read(t).Labels; strings.Join(labels, ",") != "a,b" {
		t.Errorf("labels = %v, want a and b", labels)
	}

	// The web UI, which sends no key, may change them too.
	f.ts.doWithHeaders(http.MethodPatch, f.path, "", map[string]any{
		"settings": map[string]any{"merged_means_done": false, "lane_stale_minutes": 45},
	}, f.ts.browserHeaders()).expectStatus(t, http.StatusOK)
	assertSettings(t, f.read(t), false, 45, want)

	// Only what was set is stored: the defaults are not written.
	stored := f.stored(t)
	if _, written := stored["default_agent_cap"]; written {
		t.Errorf("default_agent_cap was stored without being set: %v", stored)
	}
	if roles, _ := stored["run_overdue_minutes"].(map[string]any); len(roles) != 2 {
		t.Errorf("stored run_overdue_minutes = %v, want only reviewer and other", stored["run_overdue_minutes"])
	}
}

// projects.settings is free-form JSON: a key this build does not know, stored
// by an import or an older build, is neither refused on read nor dropped by a
// later update.
func TestProjectSettingsKeepUnknownStoredKeys(t *testing.T) {
	f := newProjectSettings(t)
	if _, err := testPool.Exec(context.Background(),
		`UPDATE projects SET settings = '{"labels":["x"],"future_setting":{"a":1},"agent_defaults":{"provider":"p"}}' WHERE slug = $1`,
		f.project.Slug); err != nil {
		t.Fatal(err)
	}
	assertSettings(t, f.read(t), false, 30, defaultOverdue)

	f.patch(f.project.APIKey, map[string]any{"lane_stale_minutes": 10}).expectStatus(t, http.StatusOK)
	stored := f.stored(t)
	if future, _ := stored["future_setting"].(map[string]any); future["a"] != float64(1) {
		t.Errorf("the unknown key was not kept: %v", stored)
	}
	if stored["lane_stale_minutes"] != float64(10) || stored["agent_defaults"] == nil || stored["labels"] == nil {
		t.Errorf("stored settings = %v", stored)
	}

	// A project whose settings column holds JSON null takes settings too.
	if _, err := testPool.Exec(context.Background(), `UPDATE projects SET settings = 'null' WHERE slug = $1`, f.project.Slug); err != nil {
		t.Fatal(err)
	}
	assertSettings(t, f.read(t), false, 30, defaultOverdue)
	f.patch(f.project.APIKey, map[string]any{"merged_means_done": true}).expectStatus(t, http.StatusOK)
	assertSettings(t, f.read(t), true, 30, defaultOverdue)
}

func TestProjectSettingsRefusals(t *testing.T) {
	f := newProjectSettings(t)
	f.patch(f.project.APIKey, map[string]any{"lane_stale_minutes": 25}).expectStatus(t, http.StatusOK)

	cases := []struct {
		name     string
		settings map[string]any
		want     string // the message starts with the field
	}{
		{"zero", map[string]any{"lane_stale_minutes": 0}, "settings.lane_stale_minutes: expected a whole number of minutes from 1 to 10080, got 0"},
		{"negative", map[string]any{"lane_stale_minutes": -5}, "settings.lane_stale_minutes: expected a whole number of minutes from 1 to 10080, got -5"},
		{"over the bound", map[string]any{"lane_stale_minutes": 10081}, "settings.lane_stale_minutes: expected a whole number of minutes from 1 to 10080, got 10081"},
		{"a fraction", map[string]any{"lane_stale_minutes": 1.5}, "settings.lane_stale_minutes: expected an integer, got 1.5"},
		{"text", map[string]any{"lane_stale_minutes": "30"}, "settings.lane_stale_minutes: expected"},
		{"role zero", map[string]any{"run_overdue_minutes": map[string]any{"reviewer": 0}}, "settings.run_overdue_minutes.reviewer: expected a whole number of minutes from 1 to 10080, got 0"},
		{"role over the bound", map[string]any{"run_overdue_minutes": map[string]any{"other": 99999}}, "settings.run_overdue_minutes.other: expected a whole number of minutes from 1 to 10080, got 99999"},
		{"unknown role", map[string]any{"run_overdue_minutes": map[string]any{"tester": 10}}, "settings.run_overdue_minutes.tester: unknown field; accepted fields are implementer, reviewer, chore, other"},
		{"not a flag", map[string]any{"merged_means_done": "yes"}, "settings.merged_means_done: expected"},
		{"unknown setting", map[string]any{"merged_is_done": true}, "settings.merged_is_done: unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := f.patch(f.project.APIKey, tc.settings).expectStatus(t, http.StatusBadRequest)
			if _, message := errorOf(t, resp); !strings.HasPrefix(message, tc.want) {
				t.Errorf("message = %q, want it to start %q", message, tc.want)
			}
		})
	}
	// A refused value on create is refused the same way.
	resp := f.ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "Bad settings", "slug": unique("bad"), "code": uniqueCode(), "settings": map[string]any{"lane_stale_minutes": 0},
	}, f.ts.browserHeaders()).expectStatus(t, http.StatusBadRequest)
	if _, message := errorOf(t, resp); !strings.HasPrefix(message, "settings.lane_stale_minutes: ") {
		t.Errorf("create message = %q", message)
	}

	// Nothing a refusal named was stored.
	assertSettings(t, f.read(t), false, 25, defaultOverdue)
}

// default_agent_cap is the owner's to set (owner decision, 2026-12-27). Its
// use belongs to HDN-24; here it is stored only for an owner key.
func TestDefaultAgentCapTakesAnOwnerKey(t *testing.T) {
	f := newProjectSettings(t)
	owner := f.ts.newOwnerKey(f.project, "owner")
	other := f.ts.newProject()
	otherOwner := f.ts.newOwnerKey(other, "owner")

	refused := func(t *testing.T, resp *apiResponse) {
		t.Helper()
		resp.expectStatus(t, http.StatusForbidden)
		if code, message := errorOf(t, resp); code != "OWNER_KEY_REQUIRED" || !strings.HasPrefix(message, "settings.default_agent_cap: ") {
			t.Errorf("refusal = %s %q", code, message)
		}
	}
	refused(t, f.patch(f.project.APIKey, map[string]any{"default_agent_cap": 5}))
	refused(t, f.ts.doWithHeaders(http.MethodPatch, f.path, "", map[string]any{"settings": map[string]any{"default_agent_cap": 5}}, f.ts.browserHeaders()))
	refused(t, f.ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "Capped", "slug": unique("cap"), "code": uniqueCode(), "settings": map[string]any{"default_agent_cap": 5},
	}, f.ts.browserHeaders()))
	// Another project's owner key does not reach this project at all.
	if resp := f.patch(otherOwner, map[string]any{"default_agent_cap": 5}); resp.Status == http.StatusOK {
		t.Errorf("another project's owner key set the cap: %s", resp.Body)
	}
	// A refusal stores nothing, the other settings in the request included.
	refused(t, f.patch(f.project.APIKey, map[string]any{"default_agent_cap": 5, "lane_stale_minutes": 12}))
	if got := f.read(t); *got.DefaultAgentCap != 3 || *got.LaneStaleMinutes != 30 {
		t.Errorf("a refused request stored something: %+v", got)
	}

	f.patch(owner, map[string]any{"default_agent_cap": 5}).expectStatus(t, http.StatusOK)
	if got := f.read(t).DefaultAgentCap; got == nil || *got != 5 {
		t.Errorf("default_agent_cap = %v, want 5", got)
	}
	for _, bad := range []int{0, -1, 101} {
		resp := f.patch(owner, map[string]any{"default_agent_cap": bad}).expectStatus(t, http.StatusBadRequest)
		if _, message := errorOf(t, resp); !strings.HasPrefix(message, "settings.default_agent_cap: expected a whole number of agents from 1 to 100") {
			t.Errorf("message = %q", message)
		}
	}
	// An agent key still changes the settings that are not the owner's.
	f.patch(f.project.APIKey, map[string]any{"lane_stale_minutes": 12}).expectStatus(t, http.StatusOK)
	if got := f.read(t); *got.DefaultAgentCap != 5 || *got.LaneStaleMinutes != 12 {
		t.Errorf("settings = %+v, want the cap kept and the threshold changed", got)
	}
}

// lane_stale_minutes is the threshold ignite uses to say whether a lane's
// coordinator is live.
func TestLaneStaleMinutesDecidesWhoIsLive(t *testing.T) {
	r := newResumeLane(t)
	line := func(t *testing.T) string {
		t.Helper()
		for _, l := range strings.Split(r.briefingFor(t, "fresh-1"), "\n") {
			if strings.HasPrefix(l, "Coordinator: ") {
				return l
			}
		}
		t.Fatal("no coordinator line in the briefing")
		return ""
	}
	setStale := func(minutes int) {
		r.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"lane_stale_minutes": minutes}}).expectStatus(t, http.StatusOK)
		// Changing the project is not a heartbeat of its lanes.
		r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '20 minutes' WHERE id = $1`, r.lane.ID)
	}

	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '20 minutes' WHERE id = $1`, r.lane.ID)
	if got := line(t); !strings.Contains(got, "Another coordinator appears to be live (a heartbeat within 30 min)") {
		t.Errorf("with the default, 20 minutes after a heartbeat: %s", got)
	}
	setStale(10)
	if got := line(t); !strings.Contains(got, "No coordinator appears to be live (no heartbeat for over 10 min)") {
		t.Errorf("with lane_stale_minutes 10, 20 minutes after a heartbeat: %s", got)
	}
	setStale(60)
	if got := line(t); !strings.Contains(got, "Another coordinator appears to be live (a heartbeat within 60 min)") {
		t.Errorf("with lane_stale_minutes 60, 20 minutes after a heartbeat: %s", got)
	}
}

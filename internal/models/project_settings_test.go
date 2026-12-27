package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func intp(n int) *int { return &n }

// Every run role has a field in RunOverdueMinutes, a default and a threshold.
func TestRunOverdueMinutesCoversEveryRole(t *testing.T) {
	fields := map[string]bool{}
	shape := reflect.TypeFor[RunOverdueMinutes]()
	for i := range shape.NumField() {
		name, _, _ := strings.Cut(shape.Field(i).Tag.Get("json"), ",")
		fields[name] = true
	}
	if len(fields) != len(RunRoles) {
		t.Errorf("RunOverdueMinutes has %d fields for %d roles", len(fields), len(RunRoles))
	}
	all := &RunOverdueMinutes{Implementer: intp(1), Reviewer: intp(2), Chore: intp(3), Other: intp(4)}
	seen := map[int]bool{}
	for _, role := range RunRoles {
		if !fields[string(role)] {
			t.Errorf("role %s has no field in RunOverdueMinutes", role)
		}
		if _, ok := defaultRunOverdueMinutes[role]; !ok {
			t.Errorf("role %s has no default overdue threshold", role)
		}
		n := all.of(role)
		if n == nil || seen[*n] {
			t.Errorf("role %s does not read its own field", role)
			continue
		}
		seen[*n] = true
	}
}

func TestProjectSettingsThresholds(t *testing.T) {
	var unset *ProjectSettings
	on := true
	set := &ProjectSettings{
		MergedMeansDone:   &on,
		LaneStaleMinutes:  intp(12),
		RunOverdueMinutes: &RunOverdueMinutes{Reviewer: intp(5), Other: intp(7)},
	}

	if unset.ClosesOnMerge() || (&ProjectSettings{}).ClosesOnMerge() || !set.ClosesOnMerge() {
		t.Error("ClosesOnMerge: want off for nil and unset, on when set")
	}
	if got := unset.LaneStaleAfter(); got != 30*time.Minute {
		t.Errorf("default LaneStaleAfter = %s", got)
	}
	if got := set.LaneStaleAfter(); got != 12*time.Minute {
		t.Errorf("LaneStaleAfter = %s", got)
	}
	for role, want := range map[RunRole]time.Duration{
		RunRoleImplementer: 120 * time.Minute, RunRoleReviewer: 45 * time.Minute,
		RunRoleChore: 30 * time.Minute, RunRoleOther: 60 * time.Minute,
		// A role this build has no threshold for takes "other".
		RunRole("auditor"): 60 * time.Minute,
	} {
		if got := unset.RunOverdueAfter(role); got != want {
			t.Errorf("default RunOverdueAfter(%s) = %s, want %s", role, got, want)
		}
	}
	for role, want := range map[RunRole]time.Duration{
		RunRoleImplementer: 120 * time.Minute, RunRoleReviewer: 5 * time.Minute,
		RunRoleChore: 30 * time.Minute, RunRoleOther: 7 * time.Minute, RunRole("auditor"): 7 * time.Minute,
	} {
		if got := set.RunOverdueAfter(role); got != want {
			t.Errorf("RunOverdueAfter(%s) = %s, want %s", role, got, want)
		}
	}
	// A stored value that is out of range, written by hand, gives the default.
	broken := &ProjectSettings{LaneStaleMinutes: intp(0), RunOverdueMinutes: &RunOverdueMinutes{Chore: intp(-3)}}
	if broken.LaneStaleAfter() != 30*time.Minute || broken.RunOverdueAfter(RunRoleChore) != 30*time.Minute {
		t.Error("an out-of-range stored threshold did not fall back to the default")
	}

	// WithDefaults fills what is unset and keeps the rest, without changing
	// the settings it was called on.
	full := set.WithDefaults()
	if !*full.MergedMeansDone || *full.LaneStaleMinutes != 12 || *full.RunOverdueMinutes.Implementer != 120 ||
		*full.RunOverdueMinutes.Reviewer != 5 || *full.RunOverdueMinutes.Chore != 30 || *full.RunOverdueMinutes.Other != 7 {
		encoded, _ := json.Marshal(full)
		t.Errorf("WithDefaults = %s", encoded)
	}
	if set.RunOverdueMinutes.Implementer != nil || set.DefaultAgentCap != nil {
		t.Error("WithDefaults changed its receiver")
	}
	// The agent cap of a new lane is 3 until the owner sets one.
	five := 5
	owned := &ProjectSettings{DefaultAgentCap: &five}
	if *full.DefaultAgentCap != 3 || set.NewLaneAgentCap() != 3 || unset.NewLaneAgentCap() != 3 ||
		owned.NewLaneAgentCap() != 5 || *owned.WithDefaults().DefaultAgentCap != 5 {
		t.Error("the default agent cap is not 3, or the owner's is not kept")
	}
	if d := unset.WithDefaults(); *d.MergedMeansDone || *d.LaneStaleMinutes != 30 || *d.RunOverdueMinutes.Chore != 30 {
		t.Error("WithDefaults of nil settings is not the defaults")
	}
}

func TestProjectSettingsValidate(t *testing.T) {
	var unset *ProjectSettings
	if err := unset.Validate(); err != nil {
		t.Errorf("nil settings: %v", err)
	}
	ok := &ProjectSettings{LaneStaleMinutes: intp(1), RunOverdueMinutes: &RunOverdueMinutes{Other: intp(MaxThresholdMinutes)}, DefaultAgentCap: intp(MaxDefaultAgentCap)}
	if err := ok.Validate(); err != nil {
		t.Errorf("settings at the bounds: %v", err)
	}
	for field, s := range map[string]*ProjectSettings{
		"settings.lane_stale_minutes":              {LaneStaleMinutes: intp(0)},
		"settings.run_overdue_minutes.implementer": {RunOverdueMinutes: &RunOverdueMinutes{Implementer: intp(MaxThresholdMinutes + 1)}},
		"settings.run_overdue_minutes.chore":       {RunOverdueMinutes: &RunOverdueMinutes{Chore: intp(-1)}},
		"settings.default_agent_cap":               {DefaultAgentCap: intp(0)},
	} {
		err, _ := s.Validate().(*SettingError)
		if err == nil || err.Field != field || !strings.HasPrefix(err.Error(), field+": expected a whole number") {
			t.Errorf("%s: error = %v", field, err)
		}
	}
}

func TestMergeStoredProjectSettings(t *testing.T) {
	on := true
	cases := []struct {
		name   string
		stored string
		patch  *ProjectSettings
		want   string
	}{
		{"nothing stored", ``, &ProjectSettings{MergedMeansDone: &on}, `{"merged_means_done":true}`},
		{"null stored", `null`, &ProjectSettings{LaneStaleMinutes: intp(5)}, `{"lane_stale_minutes":5}`},
		{"not an object", `[1,2]`, &ProjectSettings{LaneStaleMinutes: intp(5)}, `{"lane_stale_minutes":5}`},
		{"no patch", `{"labels":["a"]}`, nil, `{"labels":["a"]}`},
		{"unknown key kept", `{"future":{"x":1},"lane_stale_minutes":9}`, &ProjectSettings{LaneStaleMinutes: intp(5)}, `{"future":{"x":1},"lane_stale_minutes":5}`},
		{"roles merged", `{"run_overdue_minutes":{"chore":3,"reviewer":4}}`, &ProjectSettings{RunOverdueMinutes: &RunOverdueMinutes{Reviewer: intp(8), Other: intp(9)}},
			`{"run_overdue_minutes":{"chore":3,"other":9,"reviewer":8}}`},
		{"roles over a broken value", `{"run_overdue_minutes":7}`, &ProjectSettings{RunOverdueMinutes: &RunOverdueMinutes{Other: intp(9)}}, `{"run_overdue_minutes":{"other":9}}`},
		{"labels replaced", `{"labels":["a"]}`, &ProjectSettings{Labels: []string{"b"}}, `{"labels":["b"]}`},
		{"labels emptied", `{"labels":["a"],"default_branch":"main"}`, &ProjectSettings{Labels: []string{}}, `{"default_branch":"main"}`},
	}
	for _, tc := range cases {
		got, err := MergeStoredProjectSettings([]byte(tc.stored), tc.patch)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s, %v; want %s", tc.name, got, err, tc.want)
		}
	}

	if s, err := ParseStoredProjectSettings(nil); err != nil || s == nil {
		t.Errorf("no stored settings: %v, %v", s, err)
	}
	if s, err := ParseStoredProjectSettings([]byte(`{"future":1,"lane_stale_minutes":4}`)); err != nil || *s.LaneStaleMinutes != 4 {
		t.Errorf("an unknown stored key: %v, %v", s, err)
	}
	if _, err := ParseStoredProjectSettings([]byte(`{"lane_stale_minutes":"soon"}`)); err == nil {
		t.Error("a stored setting of the wrong type was read")
	}
}

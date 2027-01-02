package cli

import (
	"strings"
	"testing"
)

// `hadron settings set default-agent-cap N` is the owner's command: the API
// refuses it for an agent key, and the refusal says an owner key is needed.
func TestSettingsSetDefaultAgentCap(t *testing.T) {
	in := newInstance(t)

	refusal := in.refused(cmdSettings, "set", "default-agent-cap", "5")
	contains(t, refusal, "OWNER_KEY_REQUIRED", "an owner API key for this project is required to change the default agent cap")
	if got := in.ok(cmdLane, "new", "Before"); !strings.Contains(got, "(planned, cap 3)") {
		t.Errorf("lane new printed %q, want the default cap 3", got)
	}

	in.asOwner()
	want(t, in.ok(cmdSettings, "set", "default-agent-cap", "5"),
		"project "+in.slug+": default agent cap 5 for lanes created from now on\n")
	// The lanes created afterwards have it; the one that exists keeps its cap.
	if got := in.ok(cmdLane, "new", "After"); !strings.Contains(got, "(planned, cap 5)") {
		t.Errorf("lane new printed %q, want the new default cap 5", got)
	}
	contains(t, in.ok(cmdLane, "ls"), "cap 3  Before", "cap 5  After")

	contains(t, in.refused(cmdSettings, "set", "default-agent-cap", "0"), "settings.default_agent_cap: expected a whole number of agents from 1 to 100")
}

// `hadron settings set github-sync on` is the owner's command too.
func TestSettingsSetGitHubSync(t *testing.T) {
	in := newInstance(t)
	contains(t, in.refused(cmdSettings, "set", "github-sync", "on"), "OWNER_KEY_REQUIRED", "settings.github_sync")
	in.asOwner()
	want(t, in.ok(cmdSettings, "set", "github-sync", "on"), "project "+in.slug+": GitHub sync on\n")
	want(t, in.ok(cmdSettings, "set", "github-sync", "off"), "project "+in.slug+": GitHub sync off\n")
	if err := cmdSettings(nil, "/p", []string{"set", "github-sync", "sometimes"}, nil); err == nil || !strings.Contains(err.Error(), "github-sync: expected on or off") {
		t.Errorf("github-sync sometimes: %v", err)
	}
}

// The settings that are not the owner's take any key.
func TestSettingsSetWorkflowSettings(t *testing.T) {
	in := newInstance(t)
	want(t, in.ok(cmdSettings, "set", "merged-means-done", "on"), "project "+in.slug+": merged means done on\n")
	want(t, in.ok(cmdSettings, "set", "lane-stale-minutes", "45"), "project "+in.slug+": lane stale minutes 45\n")
	want(t, in.ok(cmdSettings, "set", "run-overdue-minutes", "reviewer", "20"), "project "+in.slug+": run overdue minutes for reviewer 20\n")
	want(t, in.ok(cmdSettings, "set", "benchmarks-not-needed", "on"), "project "+in.slug+": benchmarks not needed on\n")
	contains(t, in.refused(cmdSettings, "set", "benchmark-environment", "live"), "OWNER_KEY_REQUIRED")
	var project struct {
		Settings struct {
			MergedMeansDone   bool           `json:"merged_means_done"`
			LaneStaleMinutes  int            `json:"lane_stale_minutes"`
			RunOverdueMinutes map[string]int `json:"run_overdue_minutes"`
			DefaultAgentCap   int            `json:"default_agent_cap"`
		} `json:"settings"`
	}
	in.get("", &project)
	s := project.Settings
	if !s.MergedMeansDone || s.LaneStaleMinutes != 45 || s.RunOverdueMinutes["reviewer"] != 20 || s.RunOverdueMinutes["chore"] != 30 || s.DefaultAgentCap != 3 {
		t.Errorf("settings = %+v", s)
	}
	want(t, in.ok(cmdSettings, "set", "merged-means-done", "off"), "project "+in.slug+": merged means done off\n")
	contains(t, in.refused(cmdSettings, "set", "lane-stale-minutes", "0"), "settings.lane_stale_minutes")
	contains(t, in.refused(cmdSettings, "set", "run-overdue-minutes", "pilot", "5"), "pilot")
}

func TestSettingsUsage(t *testing.T) {
	for _, args := range [][]string{
		nil, {"set"}, {"set", "default-agent-cap"}, {"set", "labels", "5"},
		{"get", "default-agent-cap", "5"}, {"set", "default-agent-cap", "5", "6"}, {"set", "run-overdue-minutes", "5"},
	} {
		err := cmdSettings(nil, "/p", args, nil)
		if err == nil || !strings.Contains(err.Error(), "usage: hadron settings set <setting> <value>") || !strings.Contains(err.Error(), "Needs an owner key") {
			t.Errorf("settings %v: %v, want the usage, which says an owner key is needed", args, err)
		}
	}
	for _, args := range [][]string{
		{"set", "default-agent-cap", "many"}, {"set", "lane-stale-minutes", "many"}, {"set", "run-overdue-minutes", "chore", "many"},
	} {
		if err := cmdSettings(nil, "/p", args, nil); err == nil || !strings.Contains(err.Error(), `expected a whole number, got "many"`) {
			t.Errorf("settings %v: %v", args, err)
		}
	}
	if err := cmdSettings(nil, "/p", []string{"set", "merged-means-done", "maybe"}, nil); err == nil || !strings.Contains(err.Error(), "expected on or off") {
		t.Errorf("merged-means-done maybe: %v", err)
	}
	contains(t, laneUsage, "--cap needs an owner key", "the project's default agent cap")
}

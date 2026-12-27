package models

import (
	"testing"
	"time"
)

func TestLaneSetHealth(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	const after = 30 * time.Minute
	for name, tc := range map[string]struct {
		status  LaneStatus
		beat    *time.Time
		stale   bool
		wantAge int64
	}{
		"active, a second inside the threshold":  {LaneStatusActive, ago(after - time.Second), false, 1799},
		"active, exactly at the threshold":       {LaneStatusActive, ago(after), false, 1800},
		"active, a second past the threshold":    {LaneStatusActive, ago(after + time.Second), true, 1801},
		"active, no heartbeat":                   {LaneStatusActive, nil, true, -1},
		"active, a heartbeat ahead of the clock": {LaneStatusActive, ago(-time.Minute), false, 0},
		"planned, long silent":                   {LaneStatusPlanned, ago(24 * time.Hour), false, 86400},
		"planned, no heartbeat":                  {LaneStatusPlanned, nil, false, -1},
		"at its gate, long silent":               {LaneStatusAtGate, ago(24 * time.Hour), false, 86400},
		"closed, long silent":                    {LaneStatusClosed, ago(24 * time.Hour), false, 86400},
		"abandoned, long silent":                 {LaneStatusAbandoned, ago(24 * time.Hour), false, 86400},
	} {
		// Whatever the lane held before is replaced.
		stale := int64(7)
		lane := Lane{Status: tc.status, LastHeartbeatAt: tc.beat, Stale: !tc.stale, HeartbeatAgeSeconds: &stale}
		lane.SetHealth(after, now)
		if lane.Stale != tc.stale {
			t.Errorf("%s: stale = %v, want %v", name, lane.Stale, tc.stale)
		}
		switch {
		case tc.wantAge < 0 && lane.HeartbeatAgeSeconds != nil:
			t.Errorf("%s: heartbeat age = %d, want none", name, *lane.HeartbeatAgeSeconds)
		case tc.wantAge >= 0 && (lane.HeartbeatAgeSeconds == nil || *lane.HeartbeatAgeSeconds != tc.wantAge):
			t.Errorf("%s: heartbeat age = %v, want %d", name, lane.HeartbeatAgeSeconds, tc.wantAge)
		}
	}
	// The statuses a lane can be stale in are the ones SetHealth flags.
	for _, status := range LaneStatuses {
		lane := Lane{Status: status}
		lane.SetHealth(after, now)
		can := false
		for _, s := range LaneStaleStatuses {
			can = can || s == status
		}
		if lane.Stale != can {
			t.Errorf("a %s lane with no heartbeat: stale = %v, and LaneStaleStatuses says %v", status, lane.Stale, can)
		}
	}
}

func TestRunSetHealth(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	minutes := func(n int) *int { return &n }
	settings := &ProjectSettings{RunOverdueMinutes: &RunOverdueMinutes{Reviewer: minutes(10)}}
	for name, tc := range map[string]struct {
		settings  *ProjectSettings
		role      RunRole
		status    RunStatus
		running   time.Duration
		overdue   bool
		wantAfter int64
	}{
		"implementer inside the default":       {nil, RunRoleImplementer, RunStatusRunning, 120*time.Minute - time.Second, false, 7200},
		"implementer at the default":           {nil, RunRoleImplementer, RunStatusRunning, 120 * time.Minute, false, 7200},
		"implementer past the default":         {nil, RunRoleImplementer, RunStatusRunning, 120*time.Minute + time.Second, true, 7200},
		"chore past its default":               {nil, RunRoleChore, RunStatusRunning, 31 * time.Minute, true, 1800},
		"other inside its default":             {nil, RunRoleOther, RunStatusRunning, 59 * time.Minute, false, 3600},
		"reviewer past the project's":          {settings, RunRoleReviewer, RunStatusRunning, 11 * time.Minute, true, 600},
		"reviewer inside the project's":        {settings, RunRoleReviewer, RunStatusRunning, 9 * time.Minute, false, 600},
		"a role the project left alone":        {settings, RunRoleImplementer, RunStatusRunning, 119 * time.Minute, false, 7200},
		"succeeded after a long time":          {nil, RunRoleChore, RunStatusSucceeded, 5 * time.Hour, false, 0},
		"failed after a long time":             {nil, RunRoleChore, RunStatusFailed, 5 * time.Hour, false, 0},
		"abandoned after a long time":          {nil, RunRoleChore, RunStatusAbandoned, 5 * time.Hour, false, 0},
		"a role with no threshold has other's": {nil, RunRole("auditor"), RunStatusRunning, 61 * time.Minute, true, 3600},
	} {
		view := AgentRunView{AgentRun: AgentRun{Role: tc.role, Status: tc.status, StartedAt: now.Add(-tc.running)}, Overdue: !tc.overdue, OverdueAfterSeconds: 7}
		view.SetHealth(tc.settings, now)
		if view.Overdue != tc.overdue || view.OverdueAfterSeconds != tc.wantAfter {
			t.Errorf("%s: overdue = %v after %d s, want %v after %d s", name, view.Overdue, view.OverdueAfterSeconds, tc.overdue, tc.wantAfter)
		}
	}
}

func TestHealthThresholdsOf(t *testing.T) {
	stale, reviewer := 5, 10
	th := HealthThresholdsOf(&Project{Settings: &ProjectSettings{
		LaneStaleMinutes: &stale, RunOverdueMinutes: &RunOverdueMinutes{Reviewer: &reviewer}}})
	if th.LaneStale != 5*time.Minute || th.RunOverdue[RunRoleReviewer] != 10*time.Minute || th.RunOverdue[RunRoleImplementer] != 120*time.Minute {
		t.Errorf("thresholds = %+v", th)
	}
	// A project with no settings has the defaults, for every role.
	th = HealthThresholdsOf(&Project{})
	if th.LaneStale != DefaultLaneStaleMinutes*time.Minute || len(th.RunOverdue) != len(RunRoles) {
		t.Errorf("default thresholds = %+v", th)
	}
	for _, role := range RunRoles {
		if th.RunOverdue[role] <= 0 {
			t.Errorf("no default threshold for %s", role)
		}
	}
}

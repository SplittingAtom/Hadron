package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ProjectSettings is what a project stores in projects.settings, a JSON
// object. This file is the one place that says which settings exist, what
// each defaults to and what values it takes.
//
// A setting that is nil was never set: the project has the default, which
// the methods below return. In a PATCH /projects/{slug} body a setting that
// is left out is kept as it is (MergeStoredProjectSettings).
type ProjectSettings struct {
	Labels        []string       `json:"labels,omitempty"`
	DefaultBranch string         `json:"default_branch,omitempty"`
	AgentDefaults *AgentDefaults `json:"agent_defaults,omitempty"`

	// MergedMeansDone lets milestone events move tickets: see ClosesOnMerge.
	MergedMeansDone *bool `json:"merged_means_done,omitempty" doc:"When true, a pr_opened event moves its ticket from in_progress to in_review, and a merged event closes its ticket as done with the merge as the completion evidence. False by default: events then never change a ticket's status. A ticket closed wrongly is opened again with POST /tickets/{id}/reopen, which takes an owner key."`
	// LaneStaleMinutes is the age of a lane's last heartbeat past which the
	// lane is stale: see LaneStaleAfter.
	LaneStaleMinutes *int `json:"lane_stale_minutes,omitempty" doc:"Minutes after a lane's last heartbeat at which its coordinator no longer counts as live and the lane is stale. A whole number from 1 to 10080; 30 by default."`
	// RunOverdueMinutes is how long an agent run of each role may be running
	// before it is overdue: see RunOverdueAfter.
	RunOverdueMinutes *RunOverdueMinutes `json:"run_overdue_minutes,omitempty" doc:"Minutes an agent run may be running before it is overdue, by the run's role. Each is a whole number from 1 to 10080. A role left out keeps its value."`
	// DefaultAgentCap is the agent cap a new lane gets: see NewLaneAgentCap.
	// Only an owner key changes it.
	DefaultAgentCap *int `json:"default_agent_cap,omitempty" doc:"The agent cap a lane gets when it is created, unless an owner key creates it with another. A whole number from 1 to 100; 3 by default. Only an owner key may change it, and a change applies to lanes created afterwards: the lanes that exist keep their caps."`
	// GitHubSync lets the GitHub sync job report this project's pull
	// requests: see SyncsGitHub. Only an owner key changes it.
	GitHubSync *bool `json:"github_sync,omitempty" doc:"When true, and the deployment runs the GitHub sync job, the job reads the pull requests of the project's repository and records pr_opened, ci, merge_queued, merge_dropped and merged events on the tickets they name, with source github_sync. With merged_means_done also on, a merge then closes its ticket with no agent call. False by default. Only an owner key may change it."`
	// CoordinatorNotes makes the project's memories notes: see KeepsNotes.
	CoordinatorNotes *bool `json:"coordinator_notes,omitempty" doc:"When true, the project's memories are coordinator's notes: each has a reference, a title, a type, a status, a version and a history, and a coordinator accepts, edits and pins them. False by default: memories then work as they do without it. Switching it off loses nothing."`
	// BenchmarkEnvironment is where gates look: see GateEnvironment. Only an
	// owner key changes it.
	BenchmarkEnvironment *string `json:"benchmark_environment,omitempty" doc:"The environment whose benchmark runs and flags a gate needs; production by default. Runs under another name, such as heavy tests, never count for a gate. Only an owner key may change it."`
	// BenchmarksNotNeeded marks a project that needs none.
	BenchmarksNotNeeded *bool `json:"benchmarks_not_needed,omitempty" doc:"When true, the project is marked as not needing benchmarks. False by default. It changes no gate: a project that has active benchmarks all the same is held to them."`
}

type AgentDefaults struct {
	Provider       string `json:"provider,omitempty"`
	MaxAttempts    int    `json:"max_attempts,omitempty"`
	TimeoutMinutes int    `json:"timeout_minutes,omitempty"`
}

// RunOverdueMinutes holds the overdue threshold of each run role, in minutes.
// It has one field per role in RunRoles; a test fails when a role has none.
type RunOverdueMinutes struct {
	Implementer *int `json:"implementer,omitempty" doc:"120 by default."`
	Reviewer    *int `json:"reviewer,omitempty" doc:"45 by default."`
	Chore       *int `json:"chore,omitempty" doc:"30 by default."`
	Other       *int `json:"other,omitempty" doc:"60 by default. Also the threshold of a role that has none of its own."`
}

// The defaults, and the bounds of what may be set.
const (
	DefaultLaneStaleMinutes = 30
	// MaxThresholdMinutes is the longest a threshold may be: a week. A
	// longer one would never flag anything.
	MaxThresholdMinutes = 7 * 24 * 60
	// MaxDefaultAgentCap is the most agents default_agent_cap, or a lane's
	// own agent cap, may allow.
	MaxDefaultAgentCap = 100
	// DefaultBenchmarkEnvironment is benchmark_environment until it is set.
	DefaultBenchmarkEnvironment = "production"
	maxBenchmarkEnvironment     = 100
)

// defaultRunOverdueMinutes is each role's overdue threshold in a project that
// has not set one.
var defaultRunOverdueMinutes = map[RunRole]int{
	RunRoleImplementer: 120,
	RunRoleReviewer:    45,
	RunRoleChore:       30,
	RunRoleOther:       60,
}

// of returns the threshold set for a role, or nil when none is.
func (m *RunOverdueMinutes) of(role RunRole) *int {
	if m == nil {
		return nil
	}
	switch role {
	case RunRoleImplementer:
		return m.Implementer
	case RunRoleReviewer:
		return m.Reviewer
	case RunRoleChore:
		return m.Chore
	case RunRoleOther:
		return m.Other
	}
	return nil
}

// ClosesOnMerge reports whether merged_means_done is on: milestone events
// then move the project's tickets. It is off unless the project set it.
func (s *ProjectSettings) ClosesOnMerge() bool {
	return s != nil && s.MergedMeansDone != nil && *s.MergedMeansDone
}

// SyncsGitHub reports whether github_sync is on: the GitHub sync job then
// reads the pull requests of the project's repository and records their
// events. It is off unless the project's owner set it.
func (s *ProjectSettings) SyncsGitHub() bool {
	return s != nil && s.GitHubSync != nil && *s.GitHubSync
}

// KeepsNotes reports whether coordinator_notes is on: the project's memories
// are then coordinator's notes. It is off unless the project set it.
func (s *ProjectSettings) KeepsNotes() bool {
	return s != nil && s.CoordinatorNotes != nil && *s.CoordinatorNotes
}

// GateEnvironment is the environment whose benchmarks a gate looks at.
func (s *ProjectSettings) GateEnvironment() string {
	if s != nil && s.BenchmarkEnvironment != nil && *s.BenchmarkEnvironment != "" {
		return *s.BenchmarkEnvironment
	}
	return DefaultBenchmarkEnvironment
}

// LaneStaleAfter is how long after a lane's last heartbeat the lane is stale
// and its coordinator no longer counts as live: the project's
// lane_stale_minutes, or the default.
func (s *ProjectSettings) LaneStaleAfter() time.Duration {
	if s != nil && s.LaneStaleMinutes != nil && *s.LaneStaleMinutes > 0 {
		return time.Duration(*s.LaneStaleMinutes) * time.Minute
	}
	return DefaultLaneStaleMinutes * time.Minute
}

// RunOverdueAfter is how long an agent run of the given role may be running
// before it is overdue: the project's run_overdue_minutes for the role, or
// the role's default. A role with neither has the threshold of "other".
func (s *ProjectSettings) RunOverdueAfter(role RunRole) time.Duration {
	return time.Duration(s.runOverdueMinutes(role)) * time.Minute
}

func (s *ProjectSettings) runOverdueMinutes(role RunRole) int {
	var set *RunOverdueMinutes
	if s != nil {
		set = s.RunOverdueMinutes
	}
	if n := set.of(role); n != nil && *n > 0 {
		return *n
	}
	if n, known := defaultRunOverdueMinutes[role]; known {
		return n
	}
	if role != RunRoleOther {
		return s.runOverdueMinutes(RunRoleOther)
	}
	return defaultRunOverdueMinutes[RunRoleOther]
}

// NewLaneAgentCap is the agent cap a lane of the project gets when it is
// created: the project's default_agent_cap, or DefaultAgentCap. Changing the
// setting changes no lane that exists.
func (s *ProjectSettings) NewLaneAgentCap() int {
	if s != nil && s.DefaultAgentCap != nil && *s.DefaultAgentCap > 0 {
		return *s.DefaultAgentCap
	}
	return DefaultAgentCap
}

// WithDefaults returns the settings as the project has them in effect: every
// setting that was never set carries its default. It is what the API returns.
func (s *ProjectSettings) WithDefaults() *ProjectSettings {
	out := ProjectSettings{}
	if s != nil {
		out = *s
	}
	on := out.ClosesOnMerge()
	out.MergedMeansDone = &on
	sync := out.SyncsGitHub()
	out.GitHubSync = &sync
	notes := out.KeepsNotes()
	out.CoordinatorNotes = &notes
	environment := out.GateEnvironment()
	out.BenchmarkEnvironment = &environment
	notNeeded := s != nil && s.BenchmarksNotNeeded != nil && *s.BenchmarksNotNeeded
	out.BenchmarksNotNeeded = &notNeeded
	agentCap := out.NewLaneAgentCap()
	out.DefaultAgentCap = &agentCap
	stale := int(out.LaneStaleAfter() / time.Minute)
	out.LaneStaleMinutes = &stale
	minutes := func(role RunRole) *int {
		n := s.runOverdueMinutes(role)
		return &n
	}
	out.RunOverdueMinutes = &RunOverdueMinutes{
		Implementer: minutes(RunRoleImplementer),
		Reviewer:    minutes(RunRoleReviewer),
		Chore:       minutes(RunRoleChore),
		Other:       minutes(RunRoleOther),
	}
	return &out
}

// SettingError is the refusal of one setting. Field is its path in a project
// body, as in "settings.run_overdue_minutes.reviewer".
type SettingError struct {
	Field   string
	Message string
}

func (e *SettingError) Error() string { return e.Field + ": " + e.Message }

// Validate checks the values of the settings that are set. A threshold is a
// whole number of minutes from 1 to MaxThresholdMinutes. It returns a
// *SettingError naming the first setting that is refused.
func (s *ProjectSettings) Validate() error {
	if s == nil {
		return nil
	}
	minutes := func(field string, n *int) error {
		if n != nil && (*n < 1 || *n > MaxThresholdMinutes) {
			return &SettingError{Field: "settings." + field, Message: fmt.Sprintf(
				"expected a whole number of minutes from 1 to %d, got %d", MaxThresholdMinutes, *n)}
		}
		return nil
	}
	if err := minutes("lane_stale_minutes", s.LaneStaleMinutes); err != nil {
		return err
	}
	for _, role := range RunRoles {
		if err := minutes("run_overdue_minutes."+string(role), s.RunOverdueMinutes.of(role)); err != nil {
			return err
		}
	}
	if n := s.DefaultAgentCap; n != nil && (*n < 1 || *n > MaxDefaultAgentCap) {
		return &SettingError{Field: "settings.default_agent_cap", Message: fmt.Sprintf(
			"expected a whole number of agents from 1 to %d, got %d", MaxDefaultAgentCap, *n)}
	}
	if e := s.BenchmarkEnvironment; e != nil && (*e == "" || *e != strings.TrimSpace(*e) || strings.ContainsRune(*e, 0) || utf8.RuneCountInString(*e) > maxBenchmarkEnvironment) {
		return &SettingError{Field: "settings.benchmark_environment", Message: fmt.Sprintf(
			"expected the name of an environment, with no space around it and at most %d characters", maxBenchmarkEnvironment)}
	}
	return nil
}

// ParseStoredProjectSettings reads projects.settings. The column is free-form
// JSON: a key this build does not know is ignored here and kept in the
// database (MergeStoredProjectSettings never drops one), and SQL NULL, JSON
// null and an empty value all mean no settings.
func ParseStoredProjectSettings(raw []byte) (*ProjectSettings, error) {
	s := &ProjectSettings{}
	if len(raw) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return nil, fmt.Errorf("unmarshal settings: %w", err)
	}
	return s, nil
}

// MergeStoredProjectSettings applies the settings a request sent to the
// stored JSON and returns what to store. A setting the request names replaces
// the stored one, and every other key is kept, including keys this build
// does not know. run_overdue_minutes is merged role by role, and an empty
// labels list removes the labels.
func MergeStoredProjectSettings(stored []byte, patch *ProjectSettings) ([]byte, error) {
	merged := map[string]json.RawMessage{}
	if len(stored) > 0 {
		// Anything but an object (null, or a value written by hand) holds no
		// settings to keep.
		_ = json.Unmarshal(stored, &merged)
		if merged == nil {
			merged = map[string]json.RawMessage{}
		}
	}
	if patch == nil {
		return json.Marshal(merged)
	}

	encoded, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	sent := map[string]json.RawMessage{}
	if err := json.Unmarshal(encoded, &sent); err != nil {
		return nil, err
	}
	for key, value := range sent {
		if key == "run_overdue_minutes" {
			roles := map[string]json.RawMessage{}
			_ = json.Unmarshal(merged[key], &roles)
			if roles == nil {
				roles = map[string]json.RawMessage{}
			}
			update := map[string]json.RawMessage{}
			_ = json.Unmarshal(value, &update)
			for role, n := range update {
				roles[role] = n
			}
			if value, err = json.Marshal(roles); err != nil {
				return nil, err
			}
		}
		merged[key] = value
	}
	if patch.Labels != nil && len(patch.Labels) == 0 {
		delete(merged, "labels")
	}
	return json.Marshal(merged)
}

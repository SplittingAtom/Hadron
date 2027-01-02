package models

import (
	"strconv"
	"time"

	"github.com/google/uuid"
)

// BenchmarkSummary says in a few numbers whether a project's benchmarks need
// somebody.
type BenchmarkSummary struct {
	Total  int `json:"total" doc:"How many benchmarks the project has, those that are switched off too."`
	Active int `json:"active"`
	// NotNeeded is the setting, for the page to say so.
	NotNeeded   bool       `json:"not_needed" doc:"The project setting benchmarks_not_needed."`
	Environment string     `json:"environment" doc:"The project setting benchmark_environment, which the fields below about runs are about."`
	NewestRunAt *time.Time `json:"newest_run_at,omitempty" doc:"When the newest run there was measured. Voided runs and history do not count. Left out when there is none."`
	// ResultsDue is never set without active benchmarks.
	ResultsDue bool                `json:"results_due" doc:"Whether somebody should collect results."`
	DueReason  BenchmarksDueReason `json:"due_reason,omitempty" doc:"Why, when they are due: none (no run yet), week (the newest was measured more than 7 days ago) or deployment (one that Hadron has on record ended after it)."`
	Flagged    int                 `json:"flagged" doc:"How many of those that wait are flags."`
	Proposed   int                 `json:"proposed" doc:"How many of those that wait are proposed numbers."`
	Waiting    []BenchmarkWaiting  `json:"waiting" doc:"What needs the owner, in any environment: each open question about a benchmark that is switched on, and each flag whose acceptance no longer counts and that has no ticket. Flags come first, then proposals, each the oldest first."`
}

// BenchmarkWaits is what kind of answer is waited for.
type BenchmarkWaits string

const (
	BenchmarkWaitsFlagged  BenchmarkWaits = "flagged"
	BenchmarkWaitsProposed BenchmarkWaits = "proposed"
	BenchmarkWaitsAsked    BenchmarkWaits = "asked"
)

func (BenchmarkWaits) EnumName() string { return "kind" }
func (BenchmarkWaits) EnumValues() []string {
	return enumStrings([]BenchmarkWaits{BenchmarkWaitsFlagged, BenchmarkWaitsProposed, BenchmarkWaitsAsked})
}

// BenchmarkWaiting is one thing about a benchmark that waits for the owner.
type BenchmarkWaiting struct {
	Kind               BenchmarkWaits     `json:"kind" doc:"flagged (worse or over target), proposed (a number to approve) or asked (another question)."`
	DecisionKey        string             `json:"decision_key" doc:"The decision to answer. One of a flag whose acceptance has ended is answered with supersede until Hadron asks anew with the next run."`
	BenchmarkID        uuid.UUID          `json:"-"`
	BenchmarkDisplayID string             `json:"benchmark_display_id"`
	Environment        string             `json:"environment,omitempty" doc:"Left out when it is not about one."`
	Proposal           *BenchmarkProposal `json:"proposal,omitempty"`
	Since              time.Time          `json:"since" doc:"When the flag was opened, or the question asked."`
}

// BenchmarksDueReason is why results are due.
type BenchmarksDueReason string

const (
	BenchmarksDueNone       BenchmarksDueReason = "none"
	BenchmarksDueWeek       BenchmarksDueReason = "week"
	BenchmarksDueDeployment BenchmarksDueReason = "deployment"
)

func (BenchmarksDueReason) EnumName() string { return "due reason" }
func (BenchmarksDueReason) EnumValues() []string {
	return enumStrings([]BenchmarksDueReason{BenchmarksDueNone, BenchmarksDueWeek, BenchmarksDueDeployment})
}

// BenchmarksDueAfter is how old the newest run may be.
const BenchmarksDueAfter = 7 * 24 * time.Hour

// Due sets whether results are due. deployed is when the last succeeded
// deployment on record ended, nil for none.
func (s *BenchmarkSummary) Due(deployed *time.Time, now time.Time) {
	switch {
	case s.Active == 0:
	case s.NewestRunAt == nil:
		s.DueReason = BenchmarksDueNone
	case deployed != nil && deployed.After(*s.NewestRunAt):
		s.DueReason = BenchmarksDueDeployment
	case now.Sub(*s.NewestRunAt) > BenchmarksDueAfter:
		s.DueReason = BenchmarksDueWeek
	}
	s.ResultsDue = s.DueReason != ""
}

// BriefingLine is what a briefing says about the benchmarks, in at most 40
// tokens, and nothing when there is nothing to say.
func (s *BenchmarkSummary) BriefingLine() string {
	what := ""
	if s.ResultsDue {
		what = "results are due"
	}
	if s.Flagged > 0 {
		if what != "" {
			what += ", "
		}
		what += strconv.Itoa(s.Flagged) + " flagged"
	}
	if what == "" {
		return ""
	}
	return "Benchmarks: " + what + ". Tell the user once, now. Collect results only when asked."
}

// BenchmarkPoint is one result of a trend.
type BenchmarkPoint struct {
	MeasuredAt time.Time `json:"measured_at"`
	Value      float64   `json:"value"`
	Compared   bool      `json:"compared" doc:"false when it had too few samples to be compared."`
}

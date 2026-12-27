package models

import (
	"time"

	"github.com/google/uuid"
)

// Telemetry is the answer of GET /lanes/{id}/telemetry and GET /telemetry:
// every figure about how a lane, or the whole project, is going. Each group
// is always present; a group with nothing to count carries zeros, empty lists
// and null quantiles.
//
// The figures are computed when they are read. Nothing here is stored.
type Telemetry struct {
	// Scope is lane for one lane and project for the whole project.
	Scope TelemetryScope `json:"scope"`
	// Lane names the lane of a lane's telemetry.
	Lane   *LaneSummary    `json:"lane,omitempty"`
	Window TelemetryWindow `json:"window"`

	Progress    TelemetryProgress    `json:"progress"`
	Plan        TelemetryPlan        `json:"plan"`
	Stages      []StageDuration      `json:"stages"`
	Rework      TelemetryRework      `json:"rework"`
	Cost        TelemetryCost        `json:"cost"`
	Concurrency TelemetryConcurrency `json:"concurrency"`
	Health      TelemetryHealth      `json:"health"`
}

// TelemetryScope says what a telemetry answer covers.
type TelemetryScope string

const (
	TelemetryScopeLane    TelemetryScope = "lane"
	TelemetryScopeProject TelemetryScope = "project"
)

// TelemetryScopes lists every telemetry scope.
var TelemetryScopes = []TelemetryScope{TelemetryScopeLane, TelemetryScopeProject}

func (TelemetryScope) EnumName() string     { return "telemetry scope" }
func (TelemetryScope) EnumValues() []string { return enumStrings(TelemetryScopes) }

// TelemetryWindow is the stretch of time the answer covers, and the width of
// one point of its two series (progress.burn_up and concurrency.series).
type TelemetryWindow struct {
	// From and To bound the series. For a lane they are when it started (when
	// it was created, for a lane that has not started) and when it closed
	// (now, for a lane that has not). For the project they are days ago and
	// now.
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Days is the window asked for. It is left out of a lane's telemetry,
	// which covers the lane's whole life.
	Days int `json:"days,omitempty"`
	// BucketSeconds is the time between two points of a series. It is chosen
	// so that a series has at most 60 points, from one minute up.
	BucketSeconds int64 `json:"bucket_seconds"`
}

// TelemetryProgress is how far the tickets of the scope have come.
type TelemetryProgress struct {
	// Tickets is how many tickets the scope holds; Done, Cancelled and Merged
	// count those of them that are done, that are cancelled, and that have a
	// merged event (whatever their status).
	Tickets   int `json:"tickets"`
	Done      int `json:"done"`
	Cancelled int `json:"cancelled"`
	Merged    int `json:"merged"`
	// PercentDone is done as a percentage of the tickets that are not
	// cancelled, 0 when there are none.
	PercentDone float64       `json:"percent_done"`
	ByStatus    []StatusCount `json:"by_status"`
	// BurnUp is the scope over time: one point per bucket from window.from,
	// and a last point at window.to.
	BurnUp []BurnUpPoint `json:"burn_up"`
}

// BurnUpPoint is the state of the scope at one instant.
type BurnUpPoint struct {
	At time.Time `json:"at"`
	// Scope is the tickets that were in the lane by then and not cancelled.
	Scope int `json:"scope"`
	// Merged is the tickets whose first merged event had occurred by then,
	// and Done the tickets that had been closed as done.
	Merged int `json:"merged"`
	Done   int `json:"done"`
}

// TelemetryPlan compares the plan a lane started with to what it holds now.
type TelemetryPlan struct {
	// Planned is the tickets that were in the lane when it started (all of
	// them, for a lane that has not started), and Added the tickets that
	// joined it afterwards.
	Planned int `json:"planned"`
	Added   int `json:"added"`
	// Removed is the tickets taken out of the lane after it started that are
	// not in it now.
	Removed int `json:"removed"`
	// PlanChanges is the lane log's plan_change entries, and PlanChangesMidLane
	// those written after the lane started.
	PlanChanges        int `json:"plan_changes"`
	PlanChangesMidLane int `json:"plan_changes_mid_lane"`
	// AddedTickets names the tickets counted in Added, in the order they
	// joined, the first 50.
	AddedTickets []string `json:"added_tickets"`
}

// TelemetryStage names one interval of a ticket's way through the pipeline.
type TelemetryStage string

const (
	TelemetryStageBuild            TelemetryStage = "build"
	TelemetryStagePRToCIPass       TelemetryStage = "pr_to_ci_pass"
	TelemetryStageReview           TelemetryStage = "review"
	TelemetryStageMergeQueue       TelemetryStage = "merge_queue"
	TelemetryStageMergedToDeployed TelemetryStage = "merged_to_deployed"
	TelemetryStageLeadTime         TelemetryStage = "lead_time"
)

// TelemetryStages lists every interval, in pipeline order with the lead time
// last. A telemetry answer has one StageDuration for each, in this order.
var TelemetryStages = []TelemetryStage{
	TelemetryStageBuild, TelemetryStagePRToCIPass, TelemetryStageReview,
	TelemetryStageMergeQueue, TelemetryStageMergedToDeployed, TelemetryStageLeadTime,
}

func (TelemetryStage) EnumName() string     { return "telemetry stage" }
func (TelemetryStage) EnumValues() []string { return enumStrings(TelemetryStages) }

// StageDuration is how long one interval took across the tickets that have
// it. A ticket gives at most one sample to each interval.
type StageDuration struct {
	Stage TelemetryStage `json:"stage"`
	// Count is how many tickets gave a sample.
	Count int `json:"count"`
	// P50Seconds and P90Seconds are the median and the 90th percentile of the
	// samples, interpolated between the two nearest when the rank falls
	// between them. Null when there is no sample.
	P50Seconds *float64 `json:"p50_seconds"`
	P90Seconds *float64 `json:"p90_seconds"`
}

// TelemetryRework counts the work that was done more than once.
type TelemetryRework struct {
	FixRounds  ReworkFixRounds  `json:"fix_rounds"`
	CI         ReworkCI         `json:"ci"`
	QueueDrops ReworkQueueDrops `json:"queue_drops"`
	FlakyTests ReworkFlakyTests `json:"flaky_tests"`
	Reviews    ReworkReviews    `json:"reviews"`
}

// ReworkFixRounds counts fix_round events.
type ReworkFixRounds struct {
	Total int `json:"total"`
	// Tickets is how many tickets have at least one, and MaxPerTicket the
	// most any one ticket has.
	Tickets      int `json:"tickets"`
	MaxPerTicket int `json:"max_per_ticket"`
}

// ReworkCI counts ci events: one per CI run reported.
type ReworkCI struct {
	Runs   int `json:"runs"`
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	// FailRate is failed over runs, from 0 to 1. Null when no run was
	// reported.
	FailRate *float64 `json:"fail_rate"`
}

// ReworkQueueDrops counts merge_dropped events. ByReason has every reason,
// in the order of MergeDropReasons, also those that never happened.
type ReworkQueueDrops struct {
	Total    int               `json:"total"`
	ByReason []QueueDropReason `json:"by_reason"`
}

// QueueDropReason is how many pull requests left the merge queue for one
// reason.
type QueueDropReason struct {
	Reason MergeDropReason `json:"reason"`
	Count  int             `json:"count"`
}

// ReworkFlakyTests counts flaky_test events.
type ReworkFlakyTests struct {
	Total int `json:"total"`
	// DistinctTests is how many different tests were reported, and Tests the
	// ten reported most often.
	DistinctTests int         `json:"distinct_tests"`
	Tests         []FlakyTest `json:"tests"`
}

// FlakyTest is one test and how often it was reported flaky.
type FlakyTest struct {
	Test  string `json:"test"`
	Count int    `json:"count"`
}

// ReworkReviews counts review events and adds up their findings.
type ReworkReviews struct {
	Total            int `json:"total"`
	Approved         int `json:"approved"`
	ChangesRequested int `json:"changes_requested"`
	Rejected         int `json:"rejected"`
	// FixNow, FollowUp and Dropped are the findings of every review, by what
	// was decided about them. FollowUp is the review follow-ups.
	FixNow   int `json:"fix_now"`
	FollowUp int `json:"follow_up"`
	Dropped  int `json:"dropped"`
}

// TelemetryCost is what the agent runs of the scope cost. Count in each
// CostBreakdown is the number of runs. Cost reported on a ticket without a
// run (POST /tickets/{id}/cost) has no role, model, wave or time and is not
// here: GET /analytics has it.
type TelemetryCost struct {
	Total CostBreakdown `json:"total"`
	// ByLane, ByWave, ByRole and ByModel split the total. The label is the
	// lane's or the wave's display id, the role, or the model; it is empty
	// for the runs that have no lane, no wave or no model.
	ByLane  []CostBreakdown `json:"by_lane"`
	ByWave  []CostBreakdown `json:"by_wave"`
	ByRole  []CostBreakdown `json:"by_role"`
	ByModel []CostBreakdown `json:"by_model"`
	// PerDoneTicket is the total divided by the tickets that are done.
	PerDoneTicket CostPerDoneTicket `json:"per_done_ticket"`
}

// CostPerDoneTicket is the cost of the scope's runs for each ticket done.
// Dollars and Tokens are null when no ticket is done.
type CostPerDoneTicket struct {
	DoneTickets int      `json:"done_tickets"`
	Dollars     *float64 `json:"dollars"`
	Tokens      *float64 `json:"tokens"`
}

// TelemetryConcurrency is how many agent runs were running at once, against
// the agent cap.
type TelemetryConcurrency struct {
	// Cap is the lane's agent cap as it is now; for the project, the sum of
	// the caps of its active lanes. The cap's history is not kept.
	Cap int `json:"cap"`
	// Running is how many runs are running now, and Peak the most that ran at
	// once within the window.
	Running int `json:"running"`
	Peak    int `json:"peak"`
	// CapExceeded is how many runs were started with their lane already at
	// its cap: the lane log's cap_exceeded entries within the window.
	CapExceeded int `json:"cap_exceeded"`
	// Series has one point per bucket from window.from.
	Series []ConcurrencyPoint `json:"series"`
}

// ConcurrencyPoint is the most runs that were running at once during the
// bucket that starts at At.
type ConcurrencyPoint struct {
	At      time.Time `json:"at"`
	Running int       `json:"running"`
}

// TelemetryHealth says what needs attention now.
type TelemetryHealth struct {
	StaleLanes  int `json:"stale_lanes"`
	RunningRuns int `json:"running_runs"`
	OverdueRuns int `json:"overdue_runs"`
	// GatesAwaitingOwner is the submitted gates, and OpenDecisions the
	// decisions that are neither answered nor superseded. For a lane they
	// are the lane's own.
	GatesAwaitingOwner int `json:"gates_awaiting_owner"`
	OpenDecisions      int `json:"open_decisions"`
	// Lanes is the lane itself or, for the project, every lane that is
	// planned, active or at its gate, and every lane closed or abandoned
	// within the window, in number order.
	Lanes []LaneHealth `json:"lanes"`
	// Overdue lists the overdue runs, longest running first.
	Overdue []OverdueRun `json:"overdue"`
}

// LaneHealth is one lane's state now: whether its coordinator is alive, how
// many agents it runs against its cap, and how far its tickets are.
type LaneHealth struct {
	LaneID    uuid.UUID  `json:"lane_id"`
	DisplayID string     `json:"display_id"`
	Name      string     `json:"name"`
	Status    LaneStatus `json:"status"`
	AgentCap  int        `json:"agent_cap"`
	// Stale and HeartbeatAgeSeconds are the lane's own fields of the same
	// name (see Lane).
	Stale               bool       `json:"stale"`
	LastHeartbeatAt     *time.Time `json:"last_heartbeat_at"`
	HeartbeatAgeSeconds *int64     `json:"heartbeat_age_seconds"`
	RunningRuns         int        `json:"running_runs"`
	OverdueRuns         int        `json:"overdue_runs"`
	// Tickets, Done and Cancelled count the lane's tickets as
	// progress.tickets, done and cancelled do.
	Tickets   int `json:"tickets"`
	Done      int `json:"done"`
	Cancelled int `json:"cancelled"`

	// ProjectID and ProjectSlug say whose lane it is, for a reader of every
	// project at once. They are not part of the API's answer.
	ProjectID   uuid.UUID `json:"-"`
	ProjectSlug string    `json:"-"`
}

// OverdueRun is a run that has been running for longer than its role allows.
type OverdueRun struct {
	ID              uuid.UUID `json:"id"`
	Role            RunRole   `json:"role"`
	Model           string    `json:"model,omitempty"`
	Label           string    `json:"label,omitempty"`
	LaneDisplayID   string    `json:"lane_display_id,omitempty"`
	TicketDisplayID string    `json:"ticket_display_id,omitempty"`
	StartedAt       time.Time `json:"started_at"`
	// RunningSeconds is how long it has been running, and
	// OverdueAfterSeconds its role's threshold.
	RunningSeconds      int64 `json:"running_seconds"`
	OverdueAfterSeconds int64 `json:"overdue_after_seconds"`
}

// HealthThresholds are one project's stale and overdue thresholds as its
// settings give them. The queries that count stale lanes and overdue runs
// take them as arguments, so the defaults live in one place:
// ProjectSettings.LaneStaleAfter and RunOverdueAfter.
type HealthThresholds struct {
	ProjectID  uuid.UUID
	LaneStale  time.Duration
	RunOverdue map[RunRole]time.Duration
}

// HealthThresholdsOf reads a project's thresholds from its settings.
func HealthThresholdsOf(p *Project) HealthThresholds {
	th := HealthThresholds{ProjectID: p.ID, LaneStale: p.Settings.LaneStaleAfter(), RunOverdue: map[RunRole]time.Duration{}}
	for _, role := range RunRoles {
		th.RunOverdue[role] = p.Settings.RunOverdueAfter(role)
	}
	return th
}

// LaneStaleStatuses are the statuses in which a lane can be stale. Only an
// active lane has a coordinator who is expected to write to it: a planned
// lane has not started, a lane at its gate waits for the owner, and a closed
// or abandoned lane is over.
var LaneStaleStatuses = []LaneStatus{LaneStatusActive}

// SetHealth fills the lane's fields that are computed when it is read:
// HeartbeatAgeSeconds, and Stale, which is true for an active lane whose last
// heartbeat is more than staleAfter ago, or that has none.
func (l *Lane) SetHealth(staleAfter time.Duration, now time.Time) {
	l.HeartbeatAgeSeconds = nil
	live := false
	if l.LastHeartbeatAt != nil {
		age := now.Sub(*l.LastHeartbeatAt)
		if age < 0 {
			age = 0
		}
		seconds := int64(age / time.Second)
		l.HeartbeatAgeSeconds = &seconds
		live = age <= staleAfter
	}
	l.Stale = l.Status == LaneStatusActive && !live
}

// IsOverdue reports whether the run is running and has been for more than
// overdueAfter.
func (r *AgentRun) IsOverdue(overdueAfter time.Duration, now time.Time) bool {
	return r.Status == RunStatusRunning && now.Sub(r.StartedAt) > overdueAfter
}

// SetHealth fills the run's fields that are computed when it is read: Overdue
// and, while it is running, OverdueAfterSeconds, its role's threshold.
func (v *AgentRunView) SetHealth(settings *ProjectSettings, now time.Time) {
	after := settings.RunOverdueAfter(v.Role)
	v.Overdue = v.IsOverdue(after, now)
	v.OverdueAfterSeconds = 0
	if v.Status == RunStatusRunning {
		v.OverdueAfterSeconds = int64(after / time.Second)
	}
}

// TelemetryScrape is every project's figures for one read of /metrics.
type TelemetryScrape struct {
	// Projects has one entry per project, in slug order.
	Projects []ProjectHealth
	// Lanes is every lane that is planned, active or at its gate, across
	// projects: the lanes worth a series of their own.
	Lanes []LaneHealth
	// Runs counts the running runs by project, lane and role.
	Runs []RunningCount
	// RunTotals adds up every run ever recorded, by project, role and model.
	RunTotals []RunTotal
	// Events counts every milestone event ever recorded, by project, type
	// and result.
	Events []EventCount
	// Stages has the stage durations of each project over the scrape's
	// window, for the stages that have a sample.
	Stages []ProjectStageDuration
}

// ProjectHealth is one project's counts for a scrape.
type ProjectHealth struct {
	ProjectID   uuid.UUID
	ProjectSlug string
	// LanesByStatus has every lane status, also those no lane is in.
	LanesByStatus      map[LaneStatus]int
	StaleLanes         int
	RunningRuns        int
	OverdueRuns        int
	GatesAwaitingOwner int
	OpenDecisions      int
}

// RunningCount is the running runs of one role in one lane. LaneDisplayID is
// empty for runs outside a lane.
type RunningCount struct {
	ProjectSlug   string
	LaneDisplayID string
	Role          RunRole
	Running       int
	Overdue       int
}

// RunTotal is what the runs of one role and model cost a project, on one
// side: measured or estimated.
type RunTotal struct {
	ProjectSlug string
	Role        RunRole
	Model       string
	Estimated   bool
	Runs        int
	TokensIn    int64
	TokensOut   int64
	Dollars     float64
}

// EventCount is how many milestone events of one type and result a project
// has. Result is a ci event's result, a review's verdict or a queue drop's
// reason, and empty for the other types: never free text.
type EventCount struct {
	ProjectSlug string
	Type        EventType
	Result      string
	Count       int
}

// ProjectStageDuration is one stage's durations in one project.
type ProjectStageDuration struct {
	ProjectSlug string
	StageDuration
}

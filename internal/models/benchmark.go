package models

import (
	"time"

	"github.com/google/uuid"
)

// Benchmark is one number a project watches, such as the time to read one
// ticket. Its key, unit, better and kind never change.
type Benchmark struct {
	ID           uuid.UUID       `json:"id"`
	ProjectID    uuid.UUID       `json:"project_id"`
	DisplayID    string          `json:"display_id" doc:"The benchmark's reference, such as HDN-B3."`
	Key          string          `json:"key" doc:"The short name the script uses, unique in the project."`
	Name         string          `json:"name"`
	Area         string          `json:"area" doc:"What it is listed under, such as Pages, API or Agents."`
	Unit         string          `json:"unit"`
	Better       BenchmarkBetter `json:"better"`
	Kind         BenchmarkKind   `json:"kind"`
	LimitPercent float64         `json:"limit_percent" doc:"How much worse than the baseline is accepted, in percent."`
	Target       *float64        `json:"target" doc:"The number it should meet, in its unit. null until one is proposed."`
	TargetReason string          `json:"target_reason,omitempty" doc:"Why the target is what it is now."`
	// TargetApproved is whether the target counts.
	TargetApproved   bool       `json:"target_approved" doc:"Whether the target counts. Until it is approved it is a proposal, and cannot be missed."`
	ApprovedTarget   *float64   `json:"approved_target,omitempty" doc:"The value target_approved_by approved. It differs from target once that was made stricter without an approval."`
	TargetApprovedBy string     `json:"target_approved_by,omitempty" doc:"Who approved approved_target."`
	TargetApprovedAt *time.Time `json:"target_approved_at,omitempty"`
	// Set while target is stricter than what was approved.
	TargetTightenedBy string     `json:"target_tightened_by,omitempty" doc:"Who made the target stricter than approved_target, with no approval. Left out when target is what was approved."`
	TargetTightenedAt *time.Time `json:"target_tightened_at,omitempty"`
	How               string     `json:"how" doc:"The command that measures it, and a link to the script."`
	Method            int        `json:"method" doc:"Goes up when the script, or what it measures, changes. Each method has baselines of its own."`
	Active            bool       `json:"active"`
	CreatedBy         string     `json:"created_by"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// BenchmarkStatus is a benchmark with how it stands in one environment, worked
// out when it is read.
type BenchmarkStatus struct {
	Benchmark
	Environment  string   `json:"environment" doc:"The environment the fields below are about: the one asked for, or else that of the benchmark's newest run. Empty when it has none."`
	Environments []string `json:"environments" doc:"Every environment the benchmark has results in, history included."`
	BenchmarkVerdict
	// An environment is not hidden by a newer run in another.
	WorseIn      []string           `json:"worse_in" doc:"Every environment where the benchmark is worse, whichever environment the other fields are about. By the newest result there that was measured and compared, so a failed run hides nothing."`
	OverTargetIn []string           `json:"over_target_in" doc:"Every environment where it is over target, by the same result."`
	ComparedRuns int                `json:"compared_runs" doc:"How many runs with the current method were compared. The first 3 make the baseline."`
	Baseline     *BenchmarkBaseline `json:"baseline,omitempty" doc:"Left out until there is one."`
	Latest       *BenchmarkResult   `json:"latest,omitempty" doc:"The newest result with the current method that is neither voided nor history, compared or not."`
	// Judged is set when Latest was not compared, and the state comes from an
	// earlier result.
	Judged *BenchmarkResult `json:"judged,omitempty" doc:"The result the state comes from, when that is not latest, which then had too few samples to be compared."`
	// Flags has one for each environment in worse_in and over_target_in, once a
	// run or a change has been stored since it is.
	Flags   []BenchmarkFlag   `json:"flags" doc:"The open flags, one at most for each environment where the benchmark is worse or over target, and whether each is accepted."`
	Trend   []BenchmarkPoint  `json:"trend,omitempty" doc:"Only with ?trend=: the newest values in this environment with the current method, the first measured first. Voided runs, history and failures are left out."`
	Earlier []BenchmarkMethod `json:"earlier_methods,omitempty" doc:"What earlier methods ended with in this environment, the newest method first and at most 20: what each new baseline replaced. Left out of the list of benchmarks."`
}

// BenchmarkMethod is what an earlier method of a benchmark ended with in one
// environment.
type BenchmarkMethod struct {
	Method        int                `json:"method"`
	Baseline      *BenchmarkBaseline `json:"baseline,omitempty" doc:"The last one it had. Left out when it had none."`
	Last          *BenchmarkResult   `json:"last,omitempty" doc:"Its newest result that was compared."`
	ChangePercent *float64           `json:"change_percent" doc:"last against baseline, in percent of it. A decline that several new methods hid shows here, method by method. null without both, and for a baseline of 0."`
}

// BenchmarkBaseline is the number results are compared with, for one
// environment and method.
type BenchmarkBaseline struct {
	Environment string      `json:"environment"`
	Method      int         `json:"method"`
	Value       float64     `json:"value"`
	RunIDs      []uuid.UUID `json:"run_ids" doc:"The runs it was taken from: the first 3, or the one it was set from. Empty for a number given by hand."`
	CreatedAt   time.Time   `json:"created_at"`
	ReplacedAt  *time.Time  `json:"replaced_at,omitempty" doc:"When another took its place. Left out on the one in force."`
}

// BenchmarkField is what a BenchmarkChange changed.
type BenchmarkField string

const (
	BenchmarkFieldBaseline BenchmarkField = "baseline"
	BenchmarkFieldLimit    BenchmarkField = "limit"
	BenchmarkFieldTarget   BenchmarkField = "target"
	BenchmarkFieldMethod   BenchmarkField = "method"
	BenchmarkFieldActive   BenchmarkField = "active"
	// BenchmarkFieldAcceptance records an acceptance, and its end by an answer.
	BenchmarkFieldAcceptance BenchmarkField = "acceptance"
)

func (BenchmarkField) EnumName() string { return "benchmark field" }
func (BenchmarkField) EnumValues() []string {
	return enumStrings([]BenchmarkField{BenchmarkFieldBaseline, BenchmarkFieldLimit, BenchmarkFieldTarget,
		BenchmarkFieldMethod, BenchmarkFieldActive, BenchmarkFieldAcceptance})
}

// BenchmarkChange is one change to what a benchmark is held to. Who decided it
// and who entered it are kept apart: an agent enters what a person decided.
type BenchmarkChange struct {
	Field       BenchmarkField `json:"field"`
	Environment string         `json:"environment,omitempty" doc:"Set for a baseline and an acceptance."`
	OldValue    any            `json:"old_value" doc:"A number, true or false for active, or the last day of an acceptance. null when there was none."`
	NewValue    any            `json:"new_value"`
	Reason      string         `json:"reason"`
	ApprovedBy  string         `json:"approved_by,omitempty" doc:"Who decided it, as the caller said. Left out when nobody had to."`
	EnteredBy   string         `json:"entered_by"`
	CreatedAt   time.Time      `json:"created_at"`
}

// BenchmarkMeasurement is one of the two measurements of a result.
type BenchmarkMeasurement struct {
	Value   float64  `json:"value" doc:"In the benchmark's unit, from 0 to 1e15."`
	Samples *int     `json:"samples,omitempty" doc:"How many samples it was made from; for an observed benchmark, how many events. An exact one needs none."`
	Low     *float64 `json:"low,omitempty"`
	High    *float64 `json:"high,omitempty"`
}

// BenchmarkDataSize is how much data there was when a result was measured. It
// explains a change and excuses none.
type BenchmarkDataSize struct {
	Count int64  `json:"count"`
	Of    string `json:"of" doc:"What was counted, such as tickets. At most 100 characters."`
}

// BenchmarkResult is what one run found for one benchmark.
type BenchmarkResult struct {
	BenchmarkID uuid.UUID             `json:"benchmark_id"`
	DisplayID   string                `json:"display_id"`
	Key         string                `json:"key"`
	Name        string                `json:"name"`
	Unit        string                `json:"unit"`
	Method      int                   `json:"method"`
	First       *BenchmarkMeasurement `json:"first,omitempty"`
	Second      *BenchmarkMeasurement `json:"second,omitempty"`
	Value       *float64              `json:"value" doc:"The result that counts: the better of first and second. null when it could not be measured."`
	DataSize    *BenchmarkDataSize    `json:"data_size,omitempty"`
	Error       string                `json:"error,omitempty" doc:"Why it could not be measured."`
	Compared    bool                  `json:"compared" doc:"Whether it is compared with a baseline. History, a voided run, a failure and too few samples are not."`
	// Run is left out where the result is listed under its run.
	Run *BenchmarkRun `json:"run,omitempty" doc:"The run it is from. Left out in the answer about that run."`
}

// BenchmarkRun is one session of measuring. It is never changed, only voided.
type BenchmarkRun struct {
	ID             uuid.UUID  `json:"id"`
	RunKey         string     `json:"run_key" doc:"The job's own id for the run, unique in the project."`
	Environment    string     `json:"environment"`
	Version        string     `json:"version" doc:"The commit of the system that was measured."`
	MeasuredAt     time.Time  `json:"measured_at"`
	Note           string     `json:"note,omitempty"`
	History        bool       `json:"history" doc:"Measured differently, with other machines or tools: shown, and never compared."`
	SentBy         string     `json:"sent_by"`
	CreatedAt      time.Time  `json:"created_at" doc:"When it was sent."`
	VoidedAt       *time.Time `json:"voided_at,omitempty"`
	VoidedBy       string     `json:"voided_by,omitempty"`
	VoidReason     string     `json:"void_reason,omitempty"`
	VoidApprovedBy string     `json:"void_approved_by,omitempty" doc:"Who approved the voiding, as the caller said. voided_by is who entered it."`
	ResultCount    int        `json:"result_count"`
	FailedCount    int        `json:"failed_count" doc:"How many of the results are failures."`
}

// BenchmarkRunDetail is a run with its results.
type BenchmarkRunDetail struct {
	BenchmarkRun
	Results []BenchmarkResult `json:"results"`
	Warning string            `json:"warning,omitempty" doc:"Set on the answer to POST /benchmark-runs when the run_key was known and the run that was sent differs from the stored one. Nothing of it was stored. The same text is in meta.warnings."`
}

// BenchmarkHistory is what a benchmark's chart is drawn from.
type BenchmarkHistory struct {
	Results   []BenchmarkResult   `json:"results" doc:"The newest measured first, those of voided runs, history and earlier methods too."`
	Baselines []BenchmarkBaseline `json:"baselines" doc:"Every baseline there was, the newest first."`
	Changes   []BenchmarkChange   `json:"changes" doc:"The newest first."`
}

// The bounds of what is sent.
const (
	MaxBenchmarkLimit  = 1000 // percent
	MaxBenchmarkMethod = 1_000_000
	// MaxBenchmarkValue bounds every value, target and baseline.
	MaxBenchmarkValue = 1e15
	// BaselineRuns is how many runs make a baseline.
	BaselineRuns = 3
)

// BenchmarkApproval is the part of a request that says who decided a change
// and why.
type BenchmarkApproval struct {
	Reason     string `json:"reason,omitempty" max:"2000" doc:"Why. Required for a change to a baseline, limit, target, method or active state."`
	ApprovedBy string `json:"approved_by,omitempty" max:"255" doc:"The Project Admin or owner who approved it. Never enter an approval nobody gave. Without it a looser value is 403 APPROVAL_REQUIRED."`
	AgentID    string `json:"agent_id,omitempty" max:"255" doc:"Who enters it. The key's agent label or name when left out."`
}

// CreateBenchmarkRequest defines a benchmark.
type CreateBenchmarkRequest struct {
	Key          string          `json:"key" openapi:"required" max:"100" doc:"Lower-case letters, digits, dots, hyphens and underscores. It never changes."`
	Name         string          `json:"name" openapi:"required" max:"200"`
	Area         string          `json:"area" openapi:"required" max:"100" doc:"What it is listed under, such as Pages, API or Agents."`
	Unit         string          `json:"unit" openapi:"required" max:"50"`
	Better       BenchmarkBetter `json:"better" openapi:"required"`
	Kind         BenchmarkKind   `json:"kind" openapi:"required" doc:"timed is measured twice; exact is a size or a count; observed is read from records of normal use."`
	LimitPercent *float64        `json:"limit_percent,omitempty" doc:"15 for timed and observed and 5 for exact when left out. A wider one needs approval."`
	Target       *float64        `json:"target,omitempty" doc:"A proposal, with a reason, unless approved_by is sent too."`
	How          string          `json:"how" openapi:"required" max:"2000" doc:"The command that measures it, and a link to the script."`
	Method       *int            `json:"method,omitempty" doc:"1 or left out: a new benchmark starts at method 1. It is taken so that a file of definitions can name it."`
	BenchmarkApproval
}

// UpdateBenchmarkRequest changes the fields it has.
type UpdateBenchmarkRequest struct {
	Name         *string  `json:"name,omitempty" max:"200"`
	Area         *string  `json:"area,omitempty" max:"100"`
	How          *string  `json:"how,omitempty" max:"2000"`
	LimitPercent *float64 `json:"limit_percent,omitempty" doc:"A wider limit needs approval."`
	Target       *float64 `json:"target,omitempty" doc:"With approved_by it counts from now on. Without, it is a proposal, unless an approved target is made stricter, which goes on counting. Making an approved one easier needs approval."`
	Method       *int     `json:"method,omitempty" doc:"A higher number than now: a new baseline starts. Needs approval while the benchmark is worse or over target in any environment."`
	Active       *bool    `json:"active,omitempty" doc:"Switching it off needs approval."`
	BenchmarkApproval
}

// SetBenchmarkBaselineRequest takes the baseline from a run, or gives a value.
type SetBenchmarkBaselineRequest struct {
	RunID       *uuid.UUID `json:"run_id,omitempty" doc:"A run whose result becomes the baseline of its environment."`
	Value       *float64   `json:"value,omitempty"`
	Environment string     `json:"environment,omitempty" max:"100" doc:"Required with value. With run_id it is the run's."`
	Reason      string     `json:"reason" openapi:"required" max:"2000" doc:"Why."`
	ApprovedBy  string     `json:"approved_by,omitempty" max:"255" doc:"As in a change to the benchmark. Needed for a worse baseline, and for one where there is none yet."`
	AgentID     string     `json:"agent_id,omitempty" max:"255" doc:"Who enters it. The key's agent label or name when left out."`
}

// SendBenchmarkRunRequest is a run with its results, as a job writes it.
type SendBenchmarkRunRequest struct {
	RunKey      string                `json:"run_key" openapi:"required" max:"255" doc:"The job's own id for the run. Sent again it stores nothing and answers with the stored run."`
	Environment string                `json:"environment" openapi:"required" max:"100"`
	Version     string                `json:"version" openapi:"required" max:"255" doc:"The commit of the system that was measured."`
	MeasuredAt  *time.Time            `json:"measured_at" openapi:"required" doc:"When the first measurement began. Not before 2000 and not in the future."`
	Note        string                `json:"note,omitempty" max:"2000"`
	History     bool                  `json:"history,omitempty" doc:"An older measurement, made differently: it is shown, never compared, and may have any method."`
	Results     []SendBenchmarkResult `json:"results" openapi:"required" doc:"At least one, each for another benchmark."`
	AgentID     string                `json:"agent_id,omitempty" max:"255" doc:"Who sends it. The key's agent label or name when left out."`
}

// SendBenchmarkResult is one result of a run that is sent.
type SendBenchmarkResult struct {
	Key      string                `json:"key" openapi:"required" doc:"The benchmark's key."`
	Method   int                   `json:"method" openapi:"required" doc:"The benchmark's current method."`
	First    *BenchmarkMeasurement `json:"first,omitempty" doc:"Required unless error is sent. The samples are required for timed and observed."`
	Second   *BenchmarkMeasurement `json:"second,omitempty" doc:"Required for timed, and taken for no other kind."`
	DataSize *BenchmarkDataSize    `json:"data_size,omitempty"`
	Error    string                `json:"error,omitempty" doc:"Why it could not be measured. At most 2000 characters."`
}

// VoidBenchmarkRunRequest voids a run.
type VoidBenchmarkRunRequest struct {
	Reason     string `json:"reason" openapi:"required" max:"2000"`
	ApprovedBy string `json:"approved_by,omitempty" max:"255" doc:"The Project Admin or owner who approved it. Needed when voiding the run would end or ease that a benchmark is worse or over target, or would remove a compared result before there is a baseline; 403 APPROVAL_REQUIRED without it."`
	AgentID    string `json:"agent_id,omitempty" max:"255" doc:"Who voids it. The key's agent label or name when left out."`
}

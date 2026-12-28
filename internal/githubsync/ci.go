package githubsync

import (
	"math"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

// ciOutcome is what CI said about one commit.
type ciOutcome struct {
	// Result is pass or fail, and empty when there is nothing to report:
	// CI is still running, or nothing ran on the commit.
	Result models.CIResult
	// Pending says something is still running or waiting.
	Pending bool
	// Started and Finished are the first start and the last end of what
	// ran, for the event's time and its minutes.
	Started, Finished time.Time
}

// minutes is how long CI took, to a tenth of a minute.
func (o ciOutcome) minutes() float64 {
	if o.Started.IsZero() || !o.Finished.After(o.Started) {
		return 0
	}
	return math.Round(o.Finished.Sub(o.Started).Minutes()*10) / 10
}

// outcome works out what CI said about a commit from its GitHub Actions runs
// and its combined commit status. These are the rules:
//
//   - Each workflow counts once, by its latest run on the commit (the highest
//     run number); a re-run replaces the run it repeats.
//   - A run that is not completed, or that waits for approval
//     (action_required), is pending. So is a combined status of pending that
//     has at least one status.
//   - A completed run counts as a failure when it concluded failure,
//     timed_out or startup_failure, and as a success when it concluded
//     success. cancelled, skipped, neutral and stale say nothing either way.
//   - A combined status of failure (which covers error) is a failure, and of
//     success a success. A commit with no statuses says nothing.
//   - While anything is pending there is no result, whatever has already
//     failed: the event is written once, when CI has finished.
//   - Otherwise any failure makes the result fail, and at least one success
//     with no failure makes it pass. Nothing that counts means no result.
func outcome(runs []workflowRun, status *combinedStatus) ciOutcome {
	var out ciOutcome
	passed, failed := false, false
	span := func(start, end time.Time) {
		if !start.IsZero() && (out.Started.IsZero() || start.Before(out.Started)) {
			out.Started = start
		}
		if end.After(out.Finished) {
			out.Finished = end
		}
	}

	latest := map[int64]workflowRun{}
	for _, run := range runs {
		if kept, ok := latest[run.WorkflowID]; !ok || run.RunNumber > kept.RunNumber {
			latest[run.WorkflowID] = run
		}
	}
	for _, run := range latest {
		if run.Status != "completed" || run.Conclusion == "action_required" {
			out.Pending = true
			continue
		}
		switch run.Conclusion {
		case "success":
			passed = true
		case "failure", "timed_out", "startup_failure":
			failed = true
		default:
			continue
		}
		start := run.RunStartedAt
		if start.IsZero() {
			start = run.CreatedAt
		}
		span(start, run.UpdatedAt)
	}

	if status != nil && status.TotalCount > 0 {
		switch status.State {
		case "success":
			passed = true
		case "failure", "error":
			failed = true
		default:
			out.Pending = true
		}
		for _, s := range status.Statuses {
			span(s.CreatedAt, s.UpdatedAt)
		}
	}

	switch {
	case out.Pending:
	case failed:
		out.Result = models.CIResultFail
	case passed:
		out.Result = models.CIResultPass
	}
	return out
}

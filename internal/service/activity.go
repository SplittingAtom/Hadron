package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// ActivityService builds the parts of the cross-project activity feed that
// are more than one read: the timeline, which merges four sources and folds
// bursts, and what the feed flags as it stands now.
type ActivityService struct {
	activity  *repository.ActivityRepo
	telemetry *repository.TelemetryRepo
	now       func() time.Time
}

func NewActivityService(activity *repository.ActivityRepo, telemetry *repository.TelemetryRepo) *ActivityService {
	return &ActivityService{activity: activity, telemetry: telemetry, now: time.Now}
}

// activityScan is how many entries of each source are read for a timeline of
// limit rows: a burst folds into one row, so more entries than rows are
// needed. A burst therefore holds no more than was read: with a small limit
// a long one is cut short at its older end.
func activityScan(limit int) int { return 4 * limit }

// Timeline returns what happened lately, newest first, in at most limit
// rows, and the stale lanes and overdue runs as they stand now.
//
// The rows are the tickets' log entries (without the ones that mirror a
// milestone event), the milestone events, the starts and ends of agent runs,
// and the lane log entries of models.ActivityLaneEvents. Entries about the
// same ticket, or the same run when it has no ticket, that follow one
// another by no more than models.ActivityBurstGap are one row: the newest,
// with the others under Earlier. A lane entry is always a row of its own.
func (s *ActivityService) Timeline(ctx context.Context, limit int, f repository.ProjectFilter) ([]models.ActivityItem, *models.ActivityAttention, error) {
	now := s.now()
	thresholds, err := s.telemetry.AllThresholds(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read thresholds: %w", err)
	}
	scan := activityScan(limit)

	logs, err := s.activity.TimelineLogs(ctx, scan, f)
	if err != nil {
		return nil, nil, fmt.Errorf("read log entries: %w", err)
	}
	milestones, err := s.activity.TimelineMilestones(ctx, thresholds, scan, f, now)
	if err != nil {
		return nil, nil, fmt.Errorf("read milestone events: %w", err)
	}
	runs, err := s.activity.TimelineRuns(ctx, thresholds, scan, f, now)
	if err != nil {
		return nil, nil, fmt.Errorf("read runs: %w", err)
	}
	laneEntries, err := s.activity.TimelineLaneEntries(ctx, scan, f)
	if err != nil {
		return nil, nil, fmt.Errorf("read lane entries: %w", err)
	}

	items := make([]models.ActivityItem, 0, len(logs)+len(milestones)+len(runs)+len(laneEntries))
	for _, e := range logs {
		items = append(items, logItem(e))
	}
	for _, m := range milestones {
		m.Item.Summary = describeEvent(m.Event)
		m.Item.Attention = milestoneNeedsAttention(m.Event)
		items = append(items, m.Item)
	}
	for _, r := range runs {
		r.Summary = runSummary(r)
		r.Attention = r.Run.Overdue && r.Kind == models.ActivityKindRunStarted ||
			r.Kind == models.ActivityKindRunEnded && (r.Run.Status == models.RunStatusFailed || r.Run.Status == models.RunStatusAbandoned)
		items = append(items, r)
	}
	for _, l := range laneEntries {
		l.Attention = laneEventNeedsAttention[l.Event]
		items = append(items, l)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].At.Equal(items[j].At) {
			return items[i].At.After(items[j].At)
		}
		return items[i].ID < items[j].ID
	})
	// Each source was cut to its newest scan entries, so below the oldest
	// entry of a source that was cut the timeline would have gaps: it ends
	// there.
	floor := time.Time{}
	cut := func(n int, oldest func() time.Time) {
		if n == scan && oldest().After(floor) {
			floor = oldest()
		}
	}
	cut(len(logs), func() time.Time { return logs[len(logs)-1].Timestamp })
	cut(len(milestones), func() time.Time { return milestones[len(milestones)-1].Item.At })
	cut(len(runs), func() time.Time { return runs[len(runs)-1].At })
	cut(len(laneEntries), func() time.Time { return laneEntries[len(laneEntries)-1].At })
	for i, it := range items {
		if it.At.Before(floor) {
			items = items[:i]
			break
		}
	}

	rows := foldBursts(items, models.ActivityBurstGap)
	if len(rows) > limit {
		rows = rows[:limit]
	}

	attention := &models.ActivityAttention{}
	if attention.StaleLanes, err = s.activity.StaleLanes(ctx, thresholds, f, now); err != nil {
		return nil, nil, fmt.Errorf("read stale lanes: %w", err)
	}
	if attention.OverdueRuns, err = s.activity.OverdueRuns(ctx, thresholds, f, now); err != nil {
		return nil, nil, fmt.Errorf("read overdue runs: %w", err)
	}
	return rows, attention, nil
}

// logItem is a ticket's log entry as a timeline row.
func logItem(e models.ActivityEvent) models.ActivityItem {
	ticketID := e.TicketID
	it := models.ActivityItem{
		ID: string(models.ActivityKindLog) + ":" + e.ID.String(), Kind: models.ActivityKindLog, At: e.Timestamp,
		Event: e.EventType, Summary: e.Message,
		ProjectSlug: e.ProjectSlug, ProjectName: e.ProjectName,
		TicketID: &ticketID, TicketTitle: e.TicketTitle, TicketStatus: e.TicketStatus,
	}
	if e.TicketDisplayID != nil {
		it.TicketDisplayID = *e.TicketDisplayID
	}
	if e.AssignedTo != nil {
		it.Actor = *e.AssignedTo
	}
	return it
}

// runSummary words the start or the end of a run: "Run started: implementer,
// model-a (impl-2)", "Run succeeded after 42 min: reviewer".
func runSummary(it models.ActivityItem) string {
	who := string(it.Run.Role)
	if it.Run.Model != "" {
		who += ", " + it.Run.Model
	}
	if it.Run.Label != "" {
		who += fmt.Sprintf(" (%s)", oneLine(it.Run.Label, igniteTitleLength))
	}
	if it.Kind == models.ActivityKindRunStarted {
		return "Run started: " + who
	}
	return fmt.Sprintf("Run %s after %s: %s", it.Run.Status, span(time.Duration(it.Run.DurationSeconds)*time.Second), who)
}

// milestoneNeedsAttention says whether an event is one somebody should look
// at: CI that did not pass, a pull request dropped from the merge queue, a
// flaky test, a review that is not an approval.
func milestoneNeedsAttention(e models.TicketEvent) bool {
	text := func(key string) string {
		s, _ := e.Data[key].(string)
		return s
	}
	switch e.Type {
	case models.EventTypeCI:
		return text("result") != "pass"
	case models.EventTypeReview:
		return text("verdict") != "approved"
	case models.EventTypeMergeDropped, models.EventTypeFlakyTest:
		return true
	}
	return false
}

// laneEventNeedsAttention holds the lane events somebody should look at: a
// gate that waits for the owner or came back from the owner, a deploy that
// did not hold, and a run started over the agent cap.
var laneEventNeedsAttention = map[string]bool{
	"gate_submitted": true, "gate_rejected": true,
	"deploy_failed": true, "deploy_rolled_back": true,
	string(models.LaneLogKindCapExceeded): true,
}

// burstKey is what a timeline entry is about, for folding: its ticket, or its
// run when it has no ticket. A lane entry has none and is never folded.
func burstKey(it *models.ActivityItem) string {
	switch {
	case it.Kind == models.ActivityKindLane:
		return ""
	case it.TicketID != nil && *it.TicketID != uuid.Nil:
		return "ticket:" + it.TicketID.String()
	case it.Run != nil:
		return "run:" + it.Run.ID.String()
	}
	return ""
}

// foldBursts turns entries, newest first, into rows, newest first. An entry
// joins the row of the entry about the same thing that follows it in time
// when the two are no more than gap apart, whatever lies between them in the
// feed: three agents writing at once do not break each other's bursts. Each
// entry keeps its own Attention: a reader that draws a row asks its Earlier
// too.
func foldBursts(items []models.ActivityItem, gap time.Duration) []models.ActivityItem {
	rows := make([]models.ActivityItem, 0, len(items))
	type burst struct {
		row    int
		oldest time.Time
	}
	open := map[string]*burst{}
	for _, it := range items {
		key := burstKey(&it)
		if b := open[key]; key != "" && b != nil && b.oldest.Sub(it.At) <= gap {
			head := &rows[b.row]
			head.Earlier = append(head.Earlier, it)
			b.oldest = it.At
			continue
		}
		rows = append(rows, it)
		if key != "" {
			open[key] = &burst{row: len(rows) - 1, oldest: it.At}
		}
	}
	return rows
}

// span is a length of time in the briefing's units: "12 min", "3h", "2d".
func span(d time.Duration) string {
	switch {
	case d < 0:
		return "0 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

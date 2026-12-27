package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// WithLanes gives the briefing its Lanes section.
func (s *IgniteService) WithLanes(lanes *repository.LaneRepo, waves *repository.WaveRepo, runs *repository.AgentRunRepo, events *repository.TicketEventRepo) *IgniteService {
	s.laneRepo, s.waveRepo, s.runRepo, s.eventRepo = lanes, waves, runs, events
	return s
}

// WithDecisions gives the briefing its Open decisions section.
func (s *IgniteService) WithDecisions(decisions *repository.DecisionRepo) *IgniteService {
	s.decisionRepo = decisions
	return s
}

// What the Lanes and Open decisions sections show at most, so that a large
// lane cannot crowd the rest of the briefing out. Each cut says how many were
// left out and where to read them.
const (
	igniteWaveTickets   = 12
	igniteLaneRuns      = 10
	igniteOpenDecisions = 10
	igniteTitleLength   = 70
	igniteTextLength    = 300
)

// writeLanes writes the Lanes section: what a coordinator with no other
// context needs to pick an active lane up. For each active lane that is what
// it is for, where it is (its waves, and the tickets of the current one with
// its stage and latest milestone), who is working (the running runs) and what
// to do next.
//
// It writes nothing for a project with no active lane. It makes five queries
// however many lanes are active: lanes, their waves, the current waves'
// tickets, those tickets' latest events, and the running runs. A ticket's
// stage is derived here, as models.DeriveStage does for a ticket read, from
// what those queries and the open decisions already hold.
func (s *IgniteService) writeLanes(ctx context.Context, b *strings.Builder, project *models.Project, open []models.Decision, now time.Time) error {
	if s.laneRepo == nil {
		return nil
	}
	lanes, err := s.laneRepo.List(ctx, project.ID, []models.LaneStatus{models.LaneStatusActive})
	if err != nil {
		return fmt.Errorf("list active lanes: %w", err)
	}
	if len(lanes) == 0 {
		return nil
	}

	laneIDs := make([]uuid.UUID, len(lanes))
	for i, l := range lanes {
		laneIDs[i] = l.ID
	}
	waves, err := s.waveRepo.ListByLanes(ctx, laneIDs)
	if err != nil {
		return fmt.Errorf("list waves: %w", err)
	}
	var currentIDs []uuid.UUID
	current := map[uuid.UUID][]models.Wave{}
	for _, l := range lanes {
		current[l.ID] = currentWaves(waves[l.ID])
		for _, w := range current[l.ID] {
			currentIDs = append(currentIDs, w.ID)
		}
	}
	tickets, err := s.waveRepo.ListTicketRefs(ctx, currentIDs)
	if err != nil {
		return fmt.Errorf("list wave tickets: %w", err)
	}
	var ticketIDs []uuid.UUID
	for _, refs := range tickets {
		for _, t := range refs {
			ticketIDs = append(ticketIDs, t.TicketID)
		}
	}
	// The latest event that moves a ticket is both its milestone and what its
	// stage is derived from.
	latest, err := s.eventRepo.LatestByTickets(ctx, ticketIDs, models.StageNeutralEventTypes...)
	if err != nil {
		return fmt.Errorf("latest ticket events: %w", err)
	}
	running, err := s.runRepo.ListRunningInLanes(ctx, project.ID, laneIDs)
	if err != nil {
		return fmt.Errorf("list running runs: %w", err)
	}
	runs := map[uuid.UUID][]repository.LaneRun{}
	for _, r := range running {
		runs[*r.LaneID] = append(runs[*r.LaneID], r)
	}

	fmt.Fprintf(b, "\n## Lanes (%d active)\n", len(lanes))
	for _, l := range lanes {
		writeLane(b, &l, waves[l.ID], current[l.ID], tickets, latest, runs[l.ID], open, now)
	}
	b.WriteString("(Whole plan: GET /lanes/{id}. History: GET /lanes/{id}/log. Say what comes next: POST /lanes/{id}/next. While waiting: POST /lanes/{id}/heartbeat.)\n")
	return nil
}

// currentWaves picks the waves a lane is working on now: its active waves;
// failing that the first one that is merged or deployed and so still to be
// finished; failing that the first one planned. It returns none for a lane
// whose waves are all closed or cancelled, and for one without waves.
func currentWaves(waves []models.Wave) []models.Wave {
	var active []models.Wave
	var unfinished, planned *models.Wave
	for i, w := range waves {
		switch w.Status {
		case models.WaveStatusActive:
			active = append(active, w)
		case models.WaveStatusMerged, models.WaveStatusDeployed:
			if unfinished == nil {
				unfinished = &waves[i]
			}
		case models.WaveStatusPlanned:
			if planned == nil {
				planned = &waves[i]
			}
		}
	}
	switch {
	case len(active) > 0:
		return active
	case unfinished != nil:
		return []models.Wave{*unfinished}
	case planned != nil:
		return []models.Wave{*planned}
	}
	return nil
}

func writeLane(b *strings.Builder, l *models.Lane, waves, current []models.Wave,
	tickets map[uuid.UUID][]models.WaveTicketRef, latest map[uuid.UUID]models.TicketEvent,
	runs []repository.LaneRun, open []models.Decision, now time.Time) {

	heartbeat := "no heartbeat yet"
	if l.LastHeartbeatAt != nil {
		heartbeat = fmt.Sprintf("last heartbeat %d min ago", minutesSince(now, *l.LastHeartbeatAt))
	}
	coordinator := ""
	if l.Coordinator != "" {
		coordinator = ", coordinator " + l.Coordinator
	}
	fmt.Fprintf(b, "### %s %s (%s%s, %s)\n", l.DisplayID, oneLine(l.Name, igniteTitleLength), l.Status, coordinator, heartbeat)
	if l.Goal != "" {
		fmt.Fprintf(b, "Goal: %s\n", oneLine(l.Goal, igniteTextLength))
	}

	// A ticket with an open decision about it is waiting on the owner.
	waiting := map[uuid.UUID]bool{}
	for _, d := range open {
		if d.TicketID != nil {
			waiting[*d.TicketID] = true
		}
	}

	isCurrent := map[uuid.UUID]bool{}
	for _, w := range current {
		isCurrent[w.ID] = true
	}
	if len(waves) == 0 {
		b.WriteString("Waves: none planned yet.\n")
	} else {
		parts := make([]string, len(waves))
		for i, w := range waves {
			parts[i] = fmt.Sprintf("%s %s", w.DisplayID, w.Status)
			if isCurrent[w.ID] {
				parts[i] += " (current)"
			}
		}
		fmt.Fprintf(b, "Waves: %s\n", strings.Join(parts, "; "))
		if len(current) == 0 {
			b.WriteString("Every wave is closed or cancelled: plan another wave or close the lane.\n")
		}
	}

	for _, w := range current {
		refs := tickets[w.ID]
		name := ""
		if w.Name != "" {
			name = fmt.Sprintf(" %q", oneLine(w.Name, igniteTitleLength))
		}
		fmt.Fprintf(b, "Current wave %s%s, %s, %s in order:\n", w.DisplayID, name, w.Status, counted(len(refs), "ticket"))
		for i, t := range refs {
			if i == igniteWaveTickets {
				fmt.Fprintf(b, "(%d more: GET /lanes/%s)\n", len(refs)-i, l.DisplayID)
				break
			}
			ref := t.DisplayID
			if ref == "" {
				ref = t.TicketID.String()[:8]
			}
			state := string(t.Status)
			milestone := "no milestone yet"
			var event *models.TicketEvent
			if e, ok := latest[t.TicketID]; ok {
				event = &e
				milestone = fmt.Sprintf("%s, %d min ago", describeEvent(e), minutesSince(now, e.OccurredAt))
			}
			if stage := models.DeriveStage(t.Status, event, waiting[t.TicketID]); stage != "" {
				state += ", " + string(stage)
			}
			fmt.Fprintf(b, "- %s [%s] %s: %s\n", ref, state, oneLine(t.Title, igniteTitleLength), milestone)
		}
	}

	if len(runs) == 0 {
		fmt.Fprintf(b, "Running: no runs (agent cap %d)\n", l.AgentCap)
	} else {
		fmt.Fprintf(b, "Running: %s (agent cap %d)\n", counted(len(runs), "run"), l.AgentCap)
	}
	for i, r := range runs {
		if i == igniteLaneRuns {
			fmt.Fprintf(b, "(%d more: GET /runs?status=running&lane=%s)\n", len(runs)-i, l.DisplayID)
			break
		}
		model := r.Model
		if model == "" {
			model = "model not recorded"
		}
		ticket := "no ticket"
		switch {
		case r.TicketDisplayID != "":
			ticket = r.TicketDisplayID
		case r.TicketID != nil:
			ticket = r.TicketID.String()[:8]
		}
		line := fmt.Sprintf("%s, %s, %s, running %d min", r.Role, model, ticket, minutesSince(now, r.StartedAt))
		if r.Label != "" {
			line += fmt.Sprintf(" (%s)", oneLine(r.Label, igniteTitleLength))
		}
		fmt.Fprintf(b, "- %s\n", line)
	}

	if l.Next == "" {
		b.WriteString("Next: not set\n")
	} else {
		said := ""
		if l.NextUpdatedAt != nil {
			said = fmt.Sprintf(" (said %d min ago)", minutesSince(now, *l.NextUpdatedAt))
		}
		fmt.Fprintf(b, "Next: %s%s\n", oneLine(l.Next, igniteTextLength), said)
	}

	var keys []string
	for _, d := range open {
		if d.LaneID != nil && *d.LaneID == l.ID {
			keys = append(keys, d.Key)
		}
	}
	if len(keys) > 0 {
		fmt.Fprintf(b, "Waiting on open decisions: %s (below)\n", strings.Join(keys, ", "))
	}
}

// writeOpenDecisions writes the project's open questions, oldest first: the
// key, what it is about, the question, the options and how long it has
// waited. It writes nothing when there are none.
func writeOpenDecisions(b *strings.Builder, open []models.Decision, now time.Time) {
	if len(open) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Open decisions (%d, waiting for an answer)\n", len(open))
	for i, d := range open {
		if i == igniteOpenDecisions {
			fmt.Fprintf(b, "(%d more: GET /decisions?status=open)\n", len(open)-i)
			break
		}
		line := fmt.Sprintf("%s (%s): %s", d.Key, decisionTarget(&d), oneLine(d.Question, igniteTextLength))
		if len(d.Options) > 0 {
			line += fmt.Sprintf(" Options: %s.", oneLine(strings.Join(d.Options, " | "), igniteTextLength))
		}
		fmt.Fprintf(b, "- %s Asked by %s, waiting %s.\n", line, d.AskedBy, waited(now, d.CreatedAt))
	}
	b.WriteString("(An open question is not decided: do not act on a guess. Record the owner's answer with POST /decisions/{key}/answer.)\n")
}

// decisionTarget names what a decision is about.
func decisionTarget(d *models.Decision) string {
	switch {
	case d.TicketDisplayID != "":
		return "ticket " + d.TicketDisplayID
	case d.TicketID != nil:
		return "ticket " + d.TicketID.String()[:8]
	case d.LaneDisplayID != "":
		return "lane " + d.LaneDisplayID
	case d.SpecTitle != "":
		return fmt.Sprintf("spec %q", oneLine(d.SpecTitle, igniteTitleLength))
	case d.SpecID != nil:
		return "spec " + d.SpecID.String()[:8]
	}
	return "no target"
}

// describeEvent is a milestone event in a few words: its type and the one
// datum that says how it went.
func describeEvent(e models.TicketEvent) string {
	text := func(key string) string {
		s, _ := e.Data[key].(string)
		return s
	}
	number := func(key string) (int, bool) {
		n, ok := e.Data[key].(float64)
		return int(n), ok
	}
	detail := ""
	switch e.Type {
	case models.EventTypePROpened, models.EventTypeMergeQueued, models.EventTypeMerged:
		if n, ok := number("pr_number"); ok {
			detail = fmt.Sprintf("#%d", n)
		}
	case models.EventTypeCI:
		detail = text("result")
	case models.EventTypeReview:
		detail = text("verdict")
	case models.EventTypeFixRound:
		if n, ok := number("round"); ok {
			detail = fmt.Sprintf("%d", n)
		}
	case models.EventTypeMergeDropped:
		detail = text("reason")
	}
	if detail == "" {
		return string(e.Type)
	}
	return string(e.Type) + " " + oneLine(detail, igniteTitleLength)
}

// counted is a count with what it counts: "1 run", "3 runs", "0 tickets".
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// minutesSince is the whole minutes from then to now, never negative.
func minutesSince(now, then time.Time) int {
	if d := now.Sub(then); d > 0 {
		return int(d.Minutes())
	}
	return 0
}

// waited says how long something has been waiting.
func waited(now, then time.Time) string {
	d := now.Sub(then)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", minutesSince(now, then))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// oneLine is s on one line, cut to n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

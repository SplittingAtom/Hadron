package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// IgniteService produces a compact session-orientation briefing for agents:
// the active lanes, the open decisions, current work, the ready queue,
// blocked work, and recent completions.
type IgniteService struct {
	ticketRepo    *repository.TicketRepo
	analyticsRepo *repository.AnalyticsRepo
	memoryRepo    *repository.MemoryRepo

	// Set by WithLanes and WithDecisions. Without them the briefing has no
	// Lanes and no Open decisions section.
	laneRepo     *repository.LaneRepo
	waveRepo     *repository.WaveRepo
	runRepo      *repository.AgentRunRepo
	eventRepo    *repository.TicketEventRepo
	decisionRepo *repository.DecisionRepo
	deployRepo   *repository.DeployRepo
	// Set by WithGates; see ignite_gates.go.
	gateRepo *repository.GateRepo
}

func NewIgniteService(ticketRepo *repository.TicketRepo, analyticsRepo *repository.AnalyticsRepo, memoryRepo *repository.MemoryRepo) *IgniteService {
	return &IgniteService{ticketRepo: ticketRepo, analyticsRepo: analyticsRepo, memoryRepo: memoryRepo}
}

const igniteListLimit = 5

// Ignite renders the briefing as markdown. agent, when set, highlights that
// agent's own in-progress work.
func (s *IgniteService) Ignite(ctx context.Context, project *models.Project, agent string) (string, error) {
	var b strings.Builder

	title := project.Name
	if project.Code != "" {
		title = fmt.Sprintf("%s (%s)", project.Name, project.Code)
	}
	fmt.Fprintf(&b, "# Hadron: %s\n", title)

	now := time.Now()

	// Durable project memories come first: they shape how the work below
	// should be approached.
	memories, err := s.memoryRepo.List(ctx, project.ID, 10)
	if err != nil {
		return "", fmt.Errorf("list memories: %w", err)
	}
	if len(memories) > 0 {
		b.WriteString("\n## Project notes (remembered)\n")
		for _, m := range memories {
			fmt.Fprintf(&b, "- %s\n", strings.ReplaceAll(m.Body, "\n", " "))
		}
	}

	// Open questions are read once: the Lanes section names each lane's, and
	// the Open decisions section lists them all.
	var openDecisions []models.Decision
	if s.decisionRepo != nil {
		if openDecisions, err = s.decisionRepo.ListOpen(ctx, project.ID); err != nil {
			return "", fmt.Errorf("list open decisions: %w", err)
		}
	}
	// The active lanes are read once too: the Lanes section shows them, and
	// every list below marks the tickets that belong to one.
	lanes, err := s.loadLanes(ctx, project, agent, now)
	if err != nil {
		return "", err
	}
	if err := s.loadGates(ctx, project, lanes); err != nil {
		return "", err
	}
	// With a lane active the blocked tickets are read before the Lanes
	// section is written: it says of each of its tickets what blocks it.
	var blocked []repository.BlockedTicket
	blockedTotal := 0
	if lanes.active() {
		if blocked, blockedTotal, err = s.ticketRepo.ListBlockedReady(ctx, project.ID, igniteReadyScan); err != nil {
			return "", fmt.Errorf("list blocked: %w", err)
		}
		lanes.blockedBy = map[uuid.UUID][]string{}
		for _, t := range blocked {
			lanes.blockedBy[t.ID] = t.BlockerRefs
		}
	}
	lanes.writeLanes(&b, openDecisions, now)
	lanes.writeAwaitingGates(&b, now)
	writeOpenDecisions(&b, lanes.base, openDecisions, now)

	// In-progress work, the agent's own first.
	inProgress, _, err := s.ticketRepo.List(ctx, project.ID,
		models.TicketFilter{Status: []models.TicketStatus{models.TicketStatusAssigned, models.TicketStatusInProgress}},
		models.PaginationParams{Page: 1, PerPage: igniteListLimit},
	)
	if err != nil {
		return "", fmt.Errorf("list in-progress: %w", err)
	}
	if len(inProgress) > 0 {
		b.WriteString("\n## In progress\n")
		for _, t := range inProgress {
			you := ""
			if agent != "" && t.AssignedTo == agent {
				you = " (you)"
			}
			line := fmt.Sprintf("%s [%s] %s — %s%s", ticketRef(&t), t.Status, t.Title, t.AssignedTo, you)
			switch {
			case t.StartedAt == nil:
			case lanes.active() && len(lanes.ticketRuns[t.ID]) > 0:
				// One clock for one ticket: its run's, which is the one the
				// Lanes section shows on the run's line and the ticket's. The
				// claim came a little before or after and adds nothing.
				line += fmt.Sprintf(", %s, attempt %d", lanes.runMark(t.ID, false, now), t.Attempts)
			case lanes.active():
				// The Lanes section counts in "min", and so does this. It is
				// the claim's time, and says so.
				line += fmt.Sprintf(", claimed %s ago, attempt %d", waited(now, *t.StartedAt), t.Attempts)
			default:
				line += fmt.Sprintf(", started %s, attempt %d", ago(now, *t.StartedAt), t.Attempts)
			}
			line += lanes.mark(t.ID)
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}

	if lanes.active() {
		if err := s.writeReadyWithLanes(ctx, &b, project, lanes, now); err != nil {
			return "", err
		}
	} else if err := s.writeReady(ctx, &b, project); err != nil {
		return "", err
	}

	// Ready but blocked.
	if lanes.active() {
		lanes.writeBlockedWithLanes(&b, blocked, blockedTotal, now)
	} else {
		blocked, _, err := s.ticketRepo.ListBlockedReady(ctx, project.ID, igniteListLimit)
		if err != nil {
			return "", fmt.Errorf("list blocked: %w", err)
		}
		if len(blocked) > 0 {
			b.WriteString("\n## Blocked (finish the blockers first)\n")
			for _, t := range blocked {
				ref := t.DisplayID
				if ref == "" {
					ref = t.ID.String()[:8]
				}
				fmt.Fprintf(&b, "- %s %s — blocked by %s\n", ref, t.Title, strings.Join(t.BlockerRefs, ", "))
			}
		}
	}

	// Recently closed: completions with their evidence, and cancellations, so
	// nobody picks up work that was called off.
	closed, _, err := s.ticketRepo.List(ctx, project.ID,
		models.TicketFilter{
			Status: []models.TicketStatus{models.TicketStatusDone, models.TicketStatusCancelled},
			Sort:   "closed_at", Order: "desc",
		},
		models.PaginationParams{Page: 1, PerPage: igniteListLimit},
	)
	if err != nil {
		return "", fmt.Errorf("list closed: %w", err)
	}
	if len(closed) > 0 {
		b.WriteString("\n## Recently closed\n")
		for _, t := range closed {
			line := fmt.Sprintf("%s %s", ticketRef(&t), t.Title)
			if t.Status == models.TicketStatusCancelled {
				line += " [cancelled]"
			}
			if t.CompletionSummary != "" {
				line += fmt.Sprintf(" — %q", truncate(t.CompletionSummary, 120))
			}
			if t.CommitSHA != "" {
				line += fmt.Sprintf(" (commit %s)", truncate(t.CommitSHA, 12))
			}
			line += lanes.mark(t.ID)
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}

	// Awaiting human review.
	inReview, reviewTotal, err := s.ticketRepo.List(ctx, project.ID,
		models.TicketFilter{Status: []models.TicketStatus{models.TicketStatusInReview}},
		models.PaginationParams{Page: 1, PerPage: igniteListLimit},
	)
	if err != nil {
		return "", fmt.Errorf("list in-review: %w", err)
	}
	switch {
	case len(inReview) == 0:
	case lanes.active():
		// A lane's ticket in review is its coordinator's to close, not a
		// human's to look at.
		fmt.Fprintf(&b, "\n## In review (%d)\n", reviewTotal)
		for _, t := range inReview {
			if mark := lanes.marks[t.ID]; mark != "" {
				fmt.Fprintf(&b, "- %s %s — in review (%s): the lane's coordinator closes it\n", ticketRef(&t), t.Title, mark)
			} else {
				fmt.Fprintf(&b, "- %s %s — awaiting human\n", ticketRef(&t), t.Title)
			}
		}
	default:
		fmt.Fprintf(&b, "\n## In review, awaiting human (%d)\n", reviewTotal)
		for _, t := range inReview {
			fmt.Fprintf(&b, "- %s %s\n", ticketRef(&t), t.Title)
		}
	}

	// Active specs with progress.
	specs, err := s.analyticsRepo.GetSpecProgress(ctx, project.ID)
	if err != nil {
		return "", fmt.Errorf("spec progress: %w", err)
	}
	if len(specs) > 0 {
		b.WriteString("\n## Active specs\n")
		for _, sp := range specs {
			fmt.Fprintf(&b, "- %q (%s) — %d/%s done\n", sp.Title, sp.Status, sp.Done, counted(sp.Total, "ticket"))
		}
	}

	if lanes.active() {
		writeRemindersWithLanes(&b, lanes.base)
	} else {
		b.WriteString(igniteReminders)
	}

	return b.String(), nil
}

// igniteReminders closes the briefing of a project with no active lane. It
// names the MCP tools, as it did before lanes.
const igniteReminders = "\n## Workflow reminders\n" +
	"- Search before creating: hadron_search_tickets (avoid duplicates; link overlaps with hadron_link_tickets)\n" +
	"- Claim before working: hadron_claim_ticket (blocked tickets cannot be claimed)\n" +
	"- Complete with evidence: hadron_complete_ticket requires a summary; include commit_sha and verification\n" +
	"- Learned something durable (a convention, gotcha, or decision)? Store it with hadron_remember\n"

// writeRemindersWithLanes closes the briefing of a project with an active
// lane. The Lanes section speaks REST and CLI, because lanes have no MCP
// tools, so each reminder gives all three forms of the same call.
func writeRemindersWithLanes(b *strings.Builder, base string) {
	fmt.Fprintf(b, "\n## Workflow reminders (each as REST | CLI | MCP tool; REST paths are under %s)\n", base)
	b.WriteString("- Search before creating: GET /tickets/search?q=... | hadron search \"query\" | hadron_search_tickets (avoid duplicates; link overlaps: POST /tickets/{id}/links | hadron link | hadron_link_tickets)\n" +
		"- Claim before working: POST /tickets/{id}/claim | hadron claim <ticket> | hadron_claim_ticket (blocked tickets cannot be claimed)\n" +
		"- Complete with evidence: POST /tickets/{id}/complete | hadron done <ticket> --summary=... | hadron_complete_ticket (a summary is required; include commit_sha and verification)\n" +
		"- Learned something durable (a convention, gotcha, or decision)? POST /memories | hadron remember \"insight\" | hadron_remember\n" +
		"- Lanes, waves, runs, milestone events and decisions: REST or CLI only (hadron lane, wave, run, event, hb, decision); they have no MCP tools\n")
}

// writeReady writes the ready queue of a project with no active lane: the
// unblocked ready tickets by priority.
func (s *IgniteService) writeReady(ctx context.Context, b *strings.Builder, project *models.Project) error {
	ready, readyTotal, err := s.ticketRepo.ListReadyUnblocked(ctx, project.ID, igniteListLimit)
	if err != nil {
		return fmt.Errorf("list ready: %w", err)
	}
	b.WriteString("\n## Ready now (unblocked; active wave first, then by priority)\n")
	if len(ready) == 0 {
		b.WriteString("Nothing is ready. Check the backlog or ask a human to promote tickets.\n")
	}
	for _, t := range ready {
		fmt.Fprintf(b, "- %s [%s/%s] %s\n", ticketRef(&t), t.Priority, t.TicketType, t.Title)
	}
	if readyTotal > len(ready) {
		fmt.Fprintf(b, "(%d more — use hadron_next_ticket to claim the top one)\n", readyTotal-len(ready))
	}
	return nil
}

// writeReadyWithLanes writes the ready queue of a project with an active
// lane. What to do next is the lane's Next line, so the queue says so, and
// it keeps apart the lanes' tickets, the tickets not yet planned into a wave, and
// the gates, which are the owner's to approve and not work to pick up. A
// ticket that has a running run is being worked on, claimed or not, so it is
// not offered; and a lane at its agent cap says its tickets wait.
func (s *IgniteService) writeReadyWithLanes(ctx context.Context, b *strings.Builder, project *models.Project, lanes *laneBriefing, now time.Time) error {
	ready, readyTotal, err := s.ticketRepo.ListReadyUnblocked(ctx, project.ID, igniteReadyScan)
	if err != nil {
		return fmt.Errorf("list ready: %w", err)
	}
	var inLane, outside, gates []models.Ticket
	running := 0
	for _, t := range ready {
		switch {
		case len(lanes.ticketRuns[t.ID]) > 0:
			running++
		case hasLabel(&t, gateLabel):
			gates = append(gates, t)
		case lanes.inOpenWave[t.ID] > 0:
			inLane = append(inLane, t)
		default:
			outside = append(outside, t)
		}
	}
	// The query ranks the tickets of active waves only; a lane's ready work
	// can also sit in a wave that is planned or merged.
	sort.SliceStable(inLane, func(i, j int) bool { return lanes.inOpenWave[inLane[i].ID] < lanes.inOpenWave[inLane[j].ID] })
	b.WriteString("\n## Ready now (unblocked)\n" +
		"A lane is active: what to do next is its `Next:` line above, not the top of this list.\n")
	for i := range lanes.lanes {
		if l := &lanes.lanes[i]; lanes.atCap(l) {
			fmt.Fprintf(b, "%s is at its agent cap (%d running, cap %d): start none of its ready tickets until a run ends. The cap is the owner's to change, with an owner key.\n",
				l.DisplayID, len(lanes.runs[l.ID]), l.AgentCap)
		}
	}
	// A ticket with a running run is in its wave's list above, not here.
	shown := running
	group := func(heading, none string, tickets []models.Ticket, line func(*models.Ticket) string) {
		if len(tickets) == 0 {
			if none != "" {
				b.WriteString(none + "\n")
			}
			return
		}
		b.WriteString(heading + "\n")
		for i := range tickets {
			if i == igniteListLimit {
				break
			}
			shown++
			fmt.Fprintf(b, "- %s\n", line(&tickets[i]))
		}
	}
	work := func(t *models.Ticket) string {
		return fmt.Sprintf("%s [%s/%s] %s%s", ticketRef(t), t.Priority, t.TicketType, t.Title, lanes.mark(t.ID))
	}
	group("In a lane's waves, in wave order:", "In a lane's waves: nothing is ready.", inLane, work)
	group("Not yet planned into a wave (a lane's goal may name them):", "", outside, work)
	group("Gates (label `gate`): the owner's to approve, not work to claim:", "", gates, func(t *models.Ticket) string {
		return fmt.Sprintf("%s %s%s", ticketRef(t), t.Title, lanes.mark(t.ID))
	})
	if readyTotal > shown {
		fmt.Fprintf(b, "(%d more: GET %s/tickets?status=ready)\n", readyTotal-shown, lanes.base)
	}
	return nil
}

func hasLabel(t *models.Ticket, label string) bool {
	for _, l := range t.Labels {
		if l == label {
			return true
		}
	}
	return false
}

func ticketRef(t *models.Ticket) string {
	if t.DisplayID != "" {
		return t.DisplayID
	}
	return t.ID.String()[:8]
}

func ago(now, then time.Time) string {
	d := now.Sub(then)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

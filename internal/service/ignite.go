package service

import (
	"context"
	"fmt"
	"strings"
	"time"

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
	if err := s.writeLanes(ctx, &b, project, openDecisions, now); err != nil {
		return "", err
	}
	writeOpenDecisions(&b, openDecisions, now)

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
			if t.StartedAt != nil {
				line += fmt.Sprintf(", started %s, attempt %d", ago(now, *t.StartedAt), t.Attempts)
			}
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}

	// Ready and unblocked: an active wave's tickets first, then by priority.
	ready, readyTotal, err := s.ticketRepo.ListReadyUnblocked(ctx, project.ID, igniteListLimit)
	if err != nil {
		return "", fmt.Errorf("list ready: %w", err)
	}
	b.WriteString("\n## Ready now (unblocked; active wave first, then by priority)\n")
	if len(ready) == 0 {
		b.WriteString("Nothing is ready. Check the backlog or ask a human to promote tickets.\n")
	}
	for _, t := range ready {
		fmt.Fprintf(&b, "- %s [%s/%s] %s\n", ticketRef(&t), t.Priority, t.TicketType, t.Title)
	}
	if readyTotal > len(ready) {
		fmt.Fprintf(&b, "(%d more — use hadron_next_ticket to claim the top one)\n", readyTotal-len(ready))
	}

	// Ready but blocked.
	blocked, err := s.ticketRepo.ListBlockedReady(ctx, project.ID, igniteListLimit)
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
	if len(inReview) > 0 {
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

	b.WriteString("\n## Workflow reminders\n" +
		"- Search before creating: hadron_search_tickets (avoid duplicates; link overlaps with hadron_link_tickets)\n" +
		"- Claim before working: hadron_claim_ticket (blocked tickets cannot be claimed)\n" +
		"- Complete with evidence: hadron_complete_ticket requires a summary; include commit_sha and verification\n" +
		"- Learned something durable (a convention, gotcha, or decision)? Store it with hadron_remember\n")

	return b.String(), nil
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

package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// MergedMeansDoneSetting names the project setting that lets events move
// tickets, in the log entries of the moves it causes.
const MergedMeansDoneSetting = "merged_means_done"

// eventMover is what a project with merged_means_done on does with an event
// once it is stored. It is built before the transaction, with everything the
// decision needs that is not the ticket's own row.
type eventMover struct {
	ticket *models.Ticket
	// actor is who reported the event: the key's agent label or name, or
	// web_ui. An event from the GitHub sync is recorded as github_sync.
	actor string
	// opened is the ticket's pr_opened event for the pull request a merged
	// event names, nil when there is none.
	opened *models.TicketEvent
	// blockers are the unfinished tickets that block this one.
	blockers []repository.OpenBlocker
}

// mover prepares the decision for an event in a project that has
// merged_means_done on. It returns nil for an event type that never moves a
// ticket.
func (s *TicketEventService) mover(ctx context.Context, ticket *models.Ticket, event *models.TicketEvent, actor string) (*eventMover, error) {
	m := &eventMover{ticket: ticket, actor: actor}
	switch event.Type {
	case models.EventTypePROpened:
	case models.EventTypeMerged:
		opened, err := s.events.ListByTicket(ctx, ticket.ID)
		if err != nil {
			return nil, err
		}
		for i := range opened {
			if opened[i].Type == models.EventTypePROpened && opened[i].DedupeKey() == event.DedupeKey() {
				m.opened = &opened[i]
			}
		}
		if m.blockers, err = s.tickets.repo.GetOpenBlockers(ctx, ticket.ID); err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	return m, nil
}

// decide says what a stored event does to its ticket, given the ticket as it
// stands in the transaction. These are all the moves events make:
//
//   - pr_opened moves a ticket that is in_progress to in_review, with the
//     pull request's URL and branch as evidence. It writes no summary: the
//     event says a pull request exists, not what was done. In any other
//     status the ticket stays.
//   - merged moves a ticket in any open status to done: a merge is a fact, so
//     it closes the ticket whether or not it was claimed, was sent back with
//     changes requested, or is blocked by an unfinished ticket (the log entry
//     names the blockers). Acceptance criteria without a recorded result do
//     not stop it, as they do not stop a manual completion. A ticket that is
//     already done or cancelled stays as it is.
func (m *eventMover) decide(e *models.TicketEvent, t repository.EventTicket) *repository.TicketMove {
	by := m.actor
	if e.Source == models.EventSourceGitHubSync || by == "" {
		by = string(e.Source)
	}
	str := func(key string) string {
		v, _ := e.Data[key].(string)
		return strings.TrimSpace(v)
	}
	pr, _ := strings.CutPrefix(e.DedupeKey(), "pr:")
	// What every move's log entry carries: how the ticket moved and which
	// event moved it.
	metadata := func(to models.TicketStatus) map[string]string {
		return map[string]string{
			"from_status": string(t.Status),
			"to_status":   string(to),
			"event_id":    e.ID.String(),
			"event_type":  string(e.Type),
			"moved_by":    by,
			"setting":     MergedMeansDoneSetting,
			"pr_number":   pr,
		}
	}

	switch e.Type {
	case models.EventTypePROpened:
		if t.Status != models.TicketStatusInProgress {
			return nil
		}
		move := &repository.TicketMove{
			To:             models.TicketStatusInReview,
			PullRequestURL: str("pr_url"),
			Branch:         str("branch"),
		}
		meta := metadata(move.To)
		meta["pr_url"], meta["branch"] = move.PullRequestURL, move.Branch
		move.Log = &models.ExecutionLogEntry{
			Attempt:   t.Attempts,
			EventType: "completed",
			Message: fmt.Sprintf("Moved to in_review by a pr_opened event from %s: pull request #%s opened (%s)",
				by, pr, move.PullRequestURL),
			Metadata: meta,
		}
		return move

	case models.EventTypeMerged:
		if t.Status.IsClosed() {
			return nil
		}
		move := &repository.TicketMove{
			To:        models.TicketStatusDone,
			ClosedBy:  by,
			CommitSHA: str("commit_sha"),
		}
		// The pull request that merged is the evidence: its URL and branch,
		// when its pr_opened event is on the ticket, replace what was
		// recorded before.
		prURL := t.PullRequestURL
		if m.opened != nil {
			move.PullRequestURL, _ = m.opened.Data["pr_url"].(string)
			move.Branch, _ = m.opened.Data["branch"].(string)
			if move.PullRequestURL != "" {
				prURL = move.PullRequestURL
			}
		}
		// A summary the agent wrote says more than this one, so it is kept.
		if t.CompletionSummary == "" {
			move.Summary = fmt.Sprintf("Merged in pull request #%s (%s)", pr, shortCommit(move.CommitSHA))
		}

		message := fmt.Sprintf("Closed by a merged event from %s: pull request #%s merged as %s", by, pr, move.CommitSHA)
		if prURL != "" {
			message += " (" + prURL + ")"
		}
		if t.Status != models.TicketStatusInReview {
			message += fmt.Sprintf("; the ticket was %s", t.Status)
		}
		meta := metadata(move.To)
		meta["closed_by"], meta["commit_sha"], meta["pr_url"] = by, move.CommitSHA, prURL
		if len(m.blockers) > 0 {
			names := make([]string, len(m.blockers))
			for i, b := range m.blockers {
				names[i] = fmt.Sprintf("%s (%s)", b.DisplayID, b.Status)
			}
			message += "; closed while blocked by " + strings.Join(names, ", ")
			meta["open_blockers"] = strings.Join(names, ", ")
		}
		move.Log = &models.ExecutionLogEntry{
			Attempt:   t.Attempts,
			EventType: "completed",
			Message:   message,
			Metadata:  meta,
		}
		return move
	}
	return nil
}

// shortCommit is a commit as a person writes it: its first twelve characters.
func shortCommit(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// closesOnMerge reports whether the project has merged_means_done on.
func (s *TicketEventService) closesOnMerge(ctx context.Context, projectID uuid.UUID) (bool, error) {
	project, err := s.tickets.projectRepo.GetByID(ctx, projectID)
	if err != nil {
		return false, err
	}
	return project.Settings.ClosesOnMerge(), nil
}

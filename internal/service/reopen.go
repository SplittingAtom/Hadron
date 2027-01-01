package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// Reopen returns a done or cancelled ticket to ready, so that it can be
// claimed again. It is the one way out of a closed status. The caller must
// already have established that the request carries an owner key; actor is
// who asked.
//
// reason is required. It is kept in the ticket's log together with what the
// reopen cleared: the closed_at and closed_by the ticket had, when it was
// completed and who held it. The completion evidence, the criteria results,
// the cost and the notes stay on the ticket as the record of the earlier
// attempt; the next completion replaces the evidence.
func (s *TicketService) Reopen(ctx context.Context, projectID, ticketID uuid.UUID, reason, actor string) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if !t.Status.IsClosed() {
		return nil, fmt.Errorf("only a done or cancelled ticket can be reopened (current: %s)", t.Status)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("reason is required to reopen a ticket: say why the work is open again")
	}
	if len(actor) > 255 {
		return nil, fmt.Errorf("agent_id must be 255 characters or fewer")
	}

	moved, err := s.repo.Reopen(ctx, projectID, ticketID, t.Status)
	if err != nil {
		return nil, err
	}
	if !moved {
		if _, err := s.live(ctx, projectID, ticketID); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("ticket is no longer %s: another request changed it; read it again and retry", t.Status)
	}

	stamp := func(at *time.Time) string {
		if at == nil {
			return ""
		}
		return at.UTC().Format(time.RFC3339)
	}
	was := fmt.Sprintf("was %s", t.Status)
	if t.ClosedAt != nil {
		was += fmt.Sprintf(", closed %s", stamp(t.ClosedAt))
		if t.ClosedBy != "" {
			was += " by " + t.ClosedBy
		}
	}
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts,
		EventType: "reopened",
		Message:   fmt.Sprintf("Reopened by %s: %s (%s)", actor, reason, was),
		Metadata: map[string]string{
			"reason":       reason,
			"reopened_by":  actor,
			"from_status":  string(t.Status),
			"closed_at":    stamp(t.ClosedAt),
			"closed_by":    t.ClosedBy,
			"completed_at": stamp(t.CompletedAt),
			"assigned_to":  t.AssignedTo,
		},
	})

	return s.repo.GetByID(ctx, projectID, ticketID)
}

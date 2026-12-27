package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// BlockedError reports that a ticket cannot be started because tickets it
// depends on are unfinished. It names them. Handlers map it to 400 BLOCKED.
type BlockedError struct {
	Blockers []repository.OpenBlocker
}

func (e *BlockedError) Error() string {
	refs := make([]string, len(e.Blockers))
	for i, b := range e.Blockers {
		ref := b.DisplayID
		if ref == "" {
			ref = b.ID.String()
		}
		refs[i] = fmt.Sprintf("%s (%s)", ref, b.Status)
	}
	return fmt.Sprintf("ticket is blocked by unfinished work: %s — complete the blockers first", strings.Join(refs, ", "))
}

// DependencyError reports a dependency that cannot be made: on the ticket
// itself, or one that would close a cycle. Handlers map it to 400.
type DependencyError struct {
	msg string
}

func (e *DependencyError) Error() string { return e.msg }

// startable returns a BlockedError when the ticket has unfinished blockers.
// Claim and the move to in_progress both ask it, so a blocked ticket cannot be
// started by any route.
func (s *TicketService) startable(ctx context.Context, ticketID uuid.UUID) error {
	blockers, err := s.repo.GetOpenBlockers(ctx, ticketID)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &BlockedError{Blockers: blockers}
	}
	return nil
}

// depRef names a ticket in a message: its display id, or its whole id when it
// has none.
func depRef(t *models.Ticket) string {
	if t.DisplayID != "" {
		return t.DisplayID
	}
	return t.ID.String()
}

// checkDependency refuses a dependency of a ticket on itself and one that
// would close a cycle: blocker may not already wait, directly or through
// other tickets, on blocked.
func (s *TicketService) checkDependency(ctx context.Context, blocker, blocked *models.Ticket) error {
	if blocker.ID == blocked.ID {
		return &DependencyError{msg: fmt.Sprintf("%s cannot depend on itself", depRef(blocker))}
	}
	cycle, err := s.repo.DependencyPathExists(ctx, blocked.ID, blocker.ID)
	if err != nil {
		return err
	}
	if cycle {
		return &DependencyError{msg: fmt.Sprintf(
			"%s cannot block %s: %s already waits on %s, directly or through other tickets, so the two would wait on each other",
			depRef(blocker), depRef(blocked), depRef(blocker), depRef(blocked))}
	}
	return nil
}

// AddDependencies makes ticketID wait on each ticket in blockedBy and makes
// each ticket in blocks wait on ticketID. Every ticket must be in the project
// and not deleted. Nothing is added unless every dependency is allowed; one
// that already exists is left as it is.
func (s *TicketService) AddDependencies(ctx context.Context, projectID, ticketID uuid.UUID, blockedBy, blocks []uuid.UUID) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if len(blockedBy)+len(blocks) == 0 {
		return nil, &DependencyError{msg: "name at least one ticket in blocked_by or blocks"}
	}

	type edge struct {
		blocker, blocked *models.Ticket
		added            bool
	}
	var edges []edge
	for _, id := range blockedBy {
		other, err := s.live(ctx, projectID, id)
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge{blocker: other, blocked: t})
	}
	for _, id := range blocks {
		other, err := s.live(ctx, projectID, id)
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge{blocker: t, blocked: other})
	}

	// Each dependency is checked against the graph as the ones before it in
	// this request left it, so a request cannot close a cycle with itself.
	// When one is refused, what the request added before it is taken back; a
	// dependency that was there already is not this request's to remove.
	for i := range edges {
		e := &edges[i]
		err := s.checkDependency(ctx, e.blocker, e.blocked)
		if err == nil {
			e.added, err = s.repo.AddDependency(ctx, e.blocker.ID, e.blocked.ID)
		}
		if err != nil {
			for _, earlier := range edges[:i] {
				if earlier.added {
					_, _ = s.repo.RemoveDependency(ctx, earlier.blocker.ID, earlier.blocked.ID)
				}
			}
			return nil, err
		}
	}

	for _, e := range edges {
		if e.added {
			s.logDependency(ctx, e.blocker, e.blocked, true)
		}
	}
	return s.repo.GetByID(ctx, projectID, ticketID)
}

// RemoveDependencies removes the dependencies of ticketID on each ticket in
// blockedBy and of each ticket in blocks on ticketID. Removing one that is not
// there does nothing. The other end may be a deleted ticket, or one that is no
// longer in the project, so that a stale dependency can always be removed.
func (s *TicketService) RemoveDependencies(ctx context.Context, projectID, ticketID uuid.UUID, blockedBy, blocks []uuid.UUID) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if len(blockedBy)+len(blocks) == 0 {
		return nil, &DependencyError{msg: "name at least one ticket in blocked_by or blocks"}
	}

	remove := func(blockerID, blockedID, otherID uuid.UUID) error {
		removed, err := s.repo.RemoveDependency(ctx, blockerID, blockedID)
		if err != nil || !removed {
			return err
		}
		// The log names the other ticket when it can still be read here.
		other, err := s.repo.GetByID(ctx, projectID, otherID)
		if err != nil {
			other = &models.Ticket{ID: otherID}
		}
		if blockerID == t.ID {
			s.logDependency(ctx, t, other, false)
		} else {
			s.logDependency(ctx, other, t, false)
		}
		return nil
	}
	for _, id := range blockedBy {
		if err := remove(id, t.ID, id); err != nil {
			return nil, err
		}
	}
	for _, id := range blocks {
		if err := remove(t.ID, id, id); err != nil {
			return nil, err
		}
	}
	return s.repo.GetByID(ctx, projectID, ticketID)
}

// logDependency records a dependency that was added or removed in the log of
// both tickets.
func (s *TicketService) logDependency(ctx context.Context, blocker, blocked *models.Ticket, added bool) {
	blockerMsg := fmt.Sprintf("No longer blocks %s", depRef(blocked))
	blockedMsg := fmt.Sprintf("No longer blocked by %s", depRef(blocker))
	if added {
		blockerMsg = fmt.Sprintf("Now blocks %s: %s", depRef(blocked), blocked.Title)
		blockedMsg = fmt.Sprintf("Now blocked by %s: %s", depRef(blocker), blocker.Title)
	}
	meta := map[string]string{"blocker": depRef(blocker), "blocked": depRef(blocked)}
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID: blocker.ID, Attempt: blocker.Attempts, EventType: "progress", Message: blockerMsg, Metadata: meta,
	})
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID: blocked.ID, Attempt: blocked.Attempts, EventType: "progress", Message: blockedMsg, Metadata: meta,
	})
}

// checkNewTicketDependencies checks the dependencies a ticket is to be created
// with, before it exists: every ticket named is in the project and not
// deleted, and the new ticket would not close a cycle, which it would if a
// ticket it is to block already blocks one it is to wait on.
func (s *TicketService) checkNewTicketDependencies(ctx context.Context, projectID uuid.UUID, blocks, blockedBy []uuid.UUID) error {
	load := func(field string, ids []uuid.UUID) ([]*models.Ticket, error) {
		tickets := make([]*models.Ticket, 0, len(ids))
		for _, id := range ids {
			t, err := s.repo.GetByID(ctx, projectID, id)
			if err != nil {
				return nil, fmt.Errorf("%s: ticket %s was not found in this project", field, id)
			}
			if t.DeletedAt != nil {
				return nil, deletedTicket(t)
			}
			tickets = append(tickets, t)
		}
		return tickets, nil
	}
	blocked, err := load("blocks", blocks)
	if err != nil {
		return err
	}
	blockers, err := load("blocked_by", blockedBy)
	if err != nil {
		return err
	}
	for _, after := range blocked {
		for _, before := range blockers {
			cycle := after.ID == before.ID
			if !cycle {
				if cycle, err = s.repo.DependencyPathExists(ctx, after.ID, before.ID); err != nil {
					return err
				}
			}
			if cycle {
				return &DependencyError{msg: fmt.Sprintf(
					"the new ticket cannot block %s and be blocked by %s: %s already waits on %s, so they would wait on each other",
					depRef(after), depRef(before), depRef(before), depRef(after))}
			}
		}
	}
	return nil
}

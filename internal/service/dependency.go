package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

const noDependencyNamed = "name at least one ticket in blocked_by or blocks"

// dependencyChange describes one dependency for the repository, with the log
// lines for adding it (added) or removing it.
func dependencyChange(blocker, blocked *models.Ticket, added bool) repository.DependencyChange {
	c := repository.DependencyChange{
		BlockerID:  blocker.ID,
		BlockedID:  blocked.ID,
		BlockerLog: fmt.Sprintf("No longer blocks %s", ticketName(blocked)),
		BlockedLog: fmt.Sprintf("No longer blocked by %s", ticketName(blocker)),
		Metadata:   map[string]string{"blocker": ticketName(blocker), "blocked": ticketName(blocked)},
	}
	if added {
		c.BlockerLog = fmt.Sprintf("Now blocks %s: %s", ticketName(blocked), blocked.Title)
		c.BlockedLog = fmt.Sprintf("Now blocked by %s: %s", ticketName(blocker), blocker.Title)
	}
	return c
}

// AddDependencies makes the ticket wait on each ticket in req.BlockedBy and
// makes each ticket in req.Blocks wait on it. The tickets are named and
// checked as they are when a ticket is created (ticketRef): each a live ticket
// of the project, by UUID or display id, and a refusal starts with the field
// and index. A ticket cannot depend on itself, and a dependency that would
// close a cycle is refused. The request is one transaction: every dependency
// is added, or none; one that already exists is left as it is.
func (s *TicketService) AddDependencies(ctx context.Context, projectID, ticketID uuid.UUID, req models.DependencyRequest) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if len(req.BlockedBy)+len(req.Blocks) == 0 {
		return nil, &InvalidFieldError{Field: "blocked_by", Message: noDependencyNamed}
	}

	type edge struct {
		field            string
		blocker, blocked *models.Ticket
	}
	var edges []edge
	var changes []repository.DependencyChange
	resolve := func(name string, refs []string, blocks bool) error {
		for i, raw := range refs {
			e := edge{field: fmt.Sprintf("%s[%d]", name, i), blocked: t}
			other, err := s.ticketRef(ctx, projectID, e.field, raw)
			if err != nil {
				return err
			}
			if other.ID == t.ID {
				return &InvalidFieldError{Field: e.field, Message: ticketName(t) + " cannot depend on itself"}
			}
			e.blocker = other
			if blocks {
				e.blocker, e.blocked = t, other
			}
			edges = append(edges, e)
			changes = append(changes, dependencyChange(e.blocker, e.blocked, true))
		}
		return nil
	}
	if err := resolve("blocked_by", req.BlockedBy, false); err != nil {
		return nil, err
	}
	if err := resolve("blocks", req.Blocks, true); err != nil {
		return nil, err
	}

	if err := s.repo.AddDependencies(ctx, projectID, changes); err != nil {
		var cycle *repository.DependencyCycleError
		if errors.As(err, &cycle) {
			e := edges[cycle.Index]
			return nil, &InvalidFieldError{Field: e.field, Message: fmt.Sprintf(
				"%s cannot block %s: %s already waits on %s, directly or through other tickets, so the two would wait on each other",
				ticketName(e.blocker), ticketName(e.blocked), ticketName(e.blocker), ticketName(e.blocked))}
		}
		return nil, err
	}
	return s.repo.GetByID(ctx, projectID, ticketID)
}

// RemoveDependencies removes the dependencies of the ticket on each ticket in
// req.BlockedBy and of each ticket in req.Blocks on it, in one transaction.
// Removing one that is not there does nothing. A display id must name a ticket
// of the project. A UUID is taken as given: the other end may be a deleted
// ticket, or one that is not in the project, so that a stale dependency can
// always be removed.
func (s *TicketService) RemoveDependencies(ctx context.Context, projectID, ticketID uuid.UUID, req models.DependencyRequest) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if len(req.BlockedBy)+len(req.Blocks) == 0 {
		return nil, &InvalidFieldError{Field: "blocked_by", Message: noDependencyNamed}
	}

	var changes []repository.DependencyChange
	resolve := func(name string, refs []string, blocks bool) error {
		for i, raw := range refs {
			field := fmt.Sprintf("%s[%d]", name, i)
			raw = strings.TrimSpace(raw)
			if raw == "" {
				return &InvalidFieldError{Field: field, Message: "expected a ticket's UUID or display id, got an empty value"}
			}
			id, err := uuid.Parse(raw)
			if err != nil {
				id, err = s.repo.GetIDByDisplayID(ctx, projectID, strings.ToUpper(raw))
				if errors.Is(err, pgx.ErrNoRows) {
					return &InvalidFieldError{Field: field, Message: "no ticket " + raw}
				}
				if err != nil {
					return err
				}
			}
			// The log names the other ticket when it can still be read here.
			other, err := s.repo.GetByID(ctx, projectID, id)
			if errors.Is(err, pgx.ErrNoRows) {
				other = &models.Ticket{ID: id}
			} else if err != nil {
				return err
			}
			blocker, blocked := other, t
			if blocks {
				blocker, blocked = t, other
			}
			changes = append(changes, dependencyChange(blocker, blocked, false))
		}
		return nil
	}
	if err := resolve("blocked_by", req.BlockedBy, false); err != nil {
		return nil, err
	}
	if err := resolve("blocks", req.Blocks, true); err != nil {
		return nil, err
	}

	if err := s.repo.RemoveDependencies(ctx, changes); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, projectID, ticketID)
}

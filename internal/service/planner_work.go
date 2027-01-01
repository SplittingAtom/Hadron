package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// PlannerWorkService is the work of an agent that files and shapes tickets and
// writes specs as whole steps, as AgentWorkService is that of one who works them. Each part of
// a step is the call the REST API makes for it, in one transaction.
type PlannerWorkService struct {
	tx      *repository.Transactor
	tickets *TicketService
	specs   *SpecService
}

func NewPlannerWorkService(tx *repository.Transactor, tickets *TicketService, specs *SpecService) *PlannerWorkService {
	return &PlannerWorkService{tx: tx, tickets: tickets, specs: specs}
}

// closeTitle is the trigram similarity from which two titles count as a close
// match. A title in other words of the same meaning scores 0.55 to 0.9, and
// one that shares only its subject 0.5 or less. Titles that differ in one
// word score like the first; asking about those costs one more call, and a
// duplicate that is missed costs the work twice.
const closeTitle = 0.55

// nearTitle is the similarity from which a ticket is mentioned beside the one
// just filed. Between the two are duplicates in other words and tickets that
// only share a subject, which a title alone does not tell apart.
const nearTitle = 0.35

// maxTitleMatches is how many close matches are returned.
const maxTitleMatches = 5

// Filed is what File did.
type Filed struct {
	// Ticket is the ticket the filing made, nil when none was made because of
	// Matches.
	Ticket *models.Ticket
	// Again is true when an earlier filing, the same as this one, made it.
	Again bool
	// Matches are the tickets with a closely matching title. Beside a Ticket
	// they are those with a title less like it, for the caller to look at.
	Matches []models.Ticket
}

// File creates a ticket unless one with a closely matching title exists;
// anyway creates it all the same. The same filing by the same actor gives the
// ticket the first one made, with anyway or without, also when both arrive
// at once. criteria are statements and get the ids ac-1, ac-2 and on.
func (s *PlannerWorkService) File(ctx context.Context, projectID uuid.UUID, req models.CreateTicketRequest, criteria []string, anyway bool, actor string) (*Filed, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	var err error
	if req.AcceptanceCriteria, _, err = addCriteria(&models.Ticket{}, criteria); err != nil {
		return nil, err
	}
	// Before the search for a close title, which would answer instead.
	if err = checkLengths(req); err != nil {
		return nil, err
	}
	if req.IdempotencyKey, err = filingKey(req, actor); err != nil {
		return nil, err
	}
	out := &Filed{}
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		// Under the lock an equal filing is either stored or not yet begun.
		if err := s.tickets.repo.LockFiling(ctx, projectID); err != nil {
			return err
		}
		first, err := s.tickets.repo.GetByIdempotencyKey(ctx, projectID, req.IdempotencyKey)
		switch {
		case err == nil && first.DeletedAt != nil:
			return fmt.Errorf("this same call filed %s, which was deleted; change the title or the description to file it again", ticketName(first))
		case err == nil:
			out.Ticket, out.Again = first, true
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if !anyway {
			near := s.tickets.repo.TitleMatches
			if out.Matches, err = near(ctx, projectID, req.Title, closeTitle, maxTitleMatches); err != nil || len(out.Matches) > 0 {
				return err
			}
			if out.Matches, err = near(ctx, projectID, req.Title, nearTitle, maxTitleMatches); err != nil {
				return err
			}
		}
		out.Ticket, _, err = s.tickets.Create(ctx, projectID, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// filingKey is the idempotency key of a filing: what is filed, and by whom.
func filingKey(req models.CreateTicketRequest, actor string) (string, error) {
	content, err := json.Marshal([]any{actor, req})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return "filed:" + hex.EncodeToString(sum[:]), nil
}

// addCriteria returns the ticket's criteria with the statements added, and
// the ids they got. An id is never given twice, also not when a result is on
// record for a criterion that is gone, so a result stays with the statement
// it was reported on. A statement the ticket has is not added again.
func addCriteria(t *models.Ticket, statements []string) (all []models.AcceptanceCriterion, ids []string, err error) {
	last := 0
	used := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "ac-")); err == nil && n > last {
			last = n
		}
	}
	has := map[string]bool{}
	all = append(all, t.AcceptanceCriteria...)
	for _, c := range all {
		used(c.ID)
		has[strings.TrimSpace(c.Description)] = true
	}
	for _, r := range t.CriteriaResults {
		used(r.CriterionID)
	}
	for i, statement := range statements {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			return nil, nil, &InvalidFieldError{Field: fmt.Sprintf("criteria[%d]", i), Message: "expected a statement, got an empty value"}
		}
		if has[statement] {
			continue
		}
		has[statement] = true
		last++
		id := fmt.Sprintf("ac-%d", last)
		all = append(all, models.AcceptanceCriterion{ID: id, Description: statement})
		ids = append(ids, id)
	}
	return all, ids, nil
}

// TicketChange is what Change does to each ticket it is given. What is nil or
// empty stays as it is.
type TicketChange struct {
	// Fields are the plain fields. The title and the description are one
	// ticket's own.
	Fields models.UpdateTicketRequest
	// Criteria are statements to add; see addCriteria.
	Criteria                []string
	AddLabels, RemoveLabels []string
	BlockedBy, Unblock      []string
	// Links are the tickets to link to, by the type of the link.
	Links  map[models.TicketLinkType][]string
	Status models.TicketStatus
	Reason string
	// Evidence closes the ticket, as BulkClose does. It goes with done.
	Evidence models.CompleteTicketRequest
}

// ChangedTicket is what Change did to one ticket.
type ChangedTicket struct {
	// Ref is the ticket as the caller named it.
	Ref string
	// Ticket is the ticket after the change, nil when Err is set.
	Ticket *models.Ticket
	// CriteriaIDs are the ids of the criteria that were added.
	CriteriaIDs []string
	// Err is why nothing of the change was made.
	Err error
}

func (c *TicketChange) hasFields() bool {
	f := c.Fields
	return f.Title != nil || f.Description != nil || f.TicketType != nil || f.Priority != nil || f.SpecID != nil || f.DetachSpec
}

// links counts the tickets to link to.
func (c *TicketChange) links() int {
	n := 0
	for _, refs := range c.Links {
		n += len(refs)
	}
	return n
}

// check refuses a change that is wrong whatever the ticket.
func (c *TicketChange) check(tickets int) error {
	if err := CheckBulkSize(tickets); err != nil {
		return named(err, "tickets", "tasks")
	}
	if !c.hasFields() && c.Status == "" && c.Evidence.IsEmpty() &&
		len(c.Criteria)+len(c.AddLabels)+len(c.RemoveLabels)+len(c.BlockedBy)+len(c.Unblock)+c.links() == 0 {
		return errors.New("nothing to change: send at least one of status, set and links")
	}
	for name, text := range map[string]*string{"title": c.Fields.Title, "description": c.Fields.Description} {
		switch {
		case text == nil:
		case tickets > 1:
			return &InvalidFieldError{Field: name, Message: fmt.Sprintf("is changed on one task at a time, got %d", tickets)}
		case strings.TrimSpace(*text) == "":
			return &InvalidFieldError{Field: name, Message: "cannot be empty; leave it out to keep it"}
		}
	}
	if _, _, err := addCriteria(&models.Ticket{}, c.Criteria); err != nil {
		return named(err, "criteria", "add_criteria")
	}
	if len(c.AddLabels)+len(c.RemoveLabels) > 0 {
		var err error
		if c.AddLabels, c.RemoveLabels, err = CheckBulkLabels(c.AddLabels, c.RemoveLabels); err != nil {
			return named(named(err, "add", "add_labels"), "remove", "remove_labels")
		}
	}
	if !c.Evidence.IsEmpty() && c.Status != models.TicketStatusDone {
		return errors.New("summary, evidence, commit and pr_url close a merged task: send them with status done")
	}
	if c.Status == "" && strings.TrimSpace(c.Reason) != "" {
		return &InvalidFieldError{Field: "reason", Message: "goes with the status it is the reason for"}
	}
	return nil
}

// named is a refusal of the field from, or of an entry of it, under the name
// the caller knows it by.
func named(err error, from, to string) error {
	var field *InvalidFieldError
	if !errors.As(err, &field) {
		return err
	}
	rest, is := strings.CutPrefix(field.Field, from)
	if !is || (rest != "" && rest[0] != '[') {
		return err
	}
	return &InvalidFieldError{Field: to + rest, Message: strings.Replace(field.Message, "is also in remove:", "is also in remove_labels:", 1)}
}

// Change makes the same change on each ticket. Everything asked of one ticket
// is stored or nothing of it, and one that is refused neither stops nor
// undoes the others. The error is for a call that is wrong as a whole, which
// changes nothing.
func (s *PlannerWorkService) Change(ctx context.Context, projectID uuid.UUID, refs []string, change TicketChange, actor string) ([]ChangedTicket, error) {
	if err := change.check(len(refs)); err != nil {
		return nil, err
	}
	// A ticket that cannot be linked to fails the call, as in a bulk link.
	links := map[models.TicketLinkType][]*models.Ticket{}
	for _, linkType := range models.LinkTypes {
		for i, ref := range change.Links[linkType] {
			target, err := s.tickets.ticketRef(ctx, projectID, fmt.Sprintf("%s[%d]", linkType, i), ref)
			if err != nil {
				return nil, err
			}
			links[linkType] = append(links[linkType], target)
		}
	}
	var out []ChangedTicket
	outcomes := s.tickets.bulk(ctx, projectID, refs, func(_ int, t *models.Ticket, _ *BulkOutcome) error {
		done := ChangedTicket{}
		err := s.tx.InTx(ctx, func(ctx context.Context) error {
			return s.change(ctx, t, change, links, actor, &done)
		})
		out = append(out, done)
		return err
	})
	// out has an entry for each outcome whose reference named a ticket.
	changed := make([]ChangedTicket, len(outcomes))
	for i, outcome := range outcomes {
		if outcome.Ticket != nil {
			changed[i], out = out[0], out[1:]
			outcome.Ref = ticketName(outcome.Ticket)
		}
		changed[i].Ref, changed[i].Err = outcome.Ref, outcome.Err
	}
	return changed, nil
}

// change is Change for one ticket, in its transaction. The status comes last,
// so that a ticket can be unblocked and started, and is judged as it then is.
func (s *PlannerWorkService) change(ctx context.Context, t *models.Ticket, c TicketChange, links map[models.TicketLinkType][]*models.Ticket, actor string, done *ChangedTicket) error {
	projectID, id := t.ProjectID, t.ID
	if err := s.tickets.repo.Lock(ctx, projectID, id); err != nil {
		return err
	}
	t, err := s.tickets.live(ctx, projectID, id)
	if err != nil {
		return err
	}
	fields := c.Fields
	if len(c.Criteria) > 0 {
		if fields.AcceptanceCriteria, done.CriteriaIDs, err = addCriteria(t, c.Criteria); err != nil {
			return err
		}
	}
	if c.hasFields() || len(done.CriteriaIDs) > 0 {
		if _, err := s.tickets.Update(ctx, projectID, id, fields); err != nil {
			return named(err, "spec_id", "spec")
		}
	}
	if len(c.AddLabels)+len(c.RemoveLabels) > 0 {
		if _, _, err := s.tickets.repo.EditLabels(ctx, projectID, id, c.AddLabels, c.RemoveLabels); err != nil {
			return err
		}
	}
	if len(c.Unblock) > 0 {
		if _, err := s.tickets.RemoveDependencies(ctx, projectID, id, models.DependencyRequest{BlockedBy: c.Unblock}); err != nil {
			return named(err, "blocked_by", "unblock")
		}
	}
	if len(c.BlockedBy) > 0 {
		if _, err := s.tickets.AddDependencies(ctx, projectID, id, models.DependencyRequest{BlockedBy: c.BlockedBy}); err != nil {
			return err
		}
	}
	for _, linkType := range models.LinkTypes {
		for _, target := range links[linkType] {
			if err := s.tickets.Link(ctx, projectID, id, target.ID, linkType); err != nil {
				return err
			}
		}
	}
	if c.Status != "" {
		if err := s.move(ctx, t, c, actor); err != nil {
			return err
		}
	}
	done.Ticket, err = s.tickets.GetByID(ctx, projectID, id)
	return err
}

// move changes a ticket's status. A move to done with evidence is a close.
func (s *PlannerWorkService) move(ctx context.Context, t *models.Ticket, c TicketChange, actor string) error {
	reason := strings.TrimSpace(c.Reason)
	closes := !c.Evidence.IsEmpty()
	if closes {
		if err := s.tickets.closeWithEvidence(ctx, t, mergeEvidence(c.Evidence, models.CompleteTicketRequest{}), actor); err != nil {
			return named(err, "commit_sha", "commit")
		}
	} else if err := s.tickets.Transition(ctx, t.ProjectID, t.ID, models.TransitionTicketRequest{Status: c.Status, Reason: reason}, actor); err != nil {
		return err
	}
	// A cancel, and a move to done without evidence, log their reason.
	if reason == "" || (c.Status.IsClosed() && !closes) {
		return nil
	}
	entry := models.AppendLogRequest{EventType: "progress", Message: fmt.Sprintf("Moved to %s: %s", c.Status, reason), Metadata: map[string]any{"agent": actor}}
	if c.Status == models.TicketStatusBlocked {
		// As a report of it is logged: a lane's brief reads the reason here.
		entry.Kind, entry.Message = string(models.LogKindWarning), "Blocked: "+reason
	}
	_, err := s.tickets.AppendLog(ctx, t.ProjectID, t.ID, entry)
	return err
}

// SpecChange is what ReviseSpec does to a spec. What is nil or empty stays as
// it is.
type SpecChange struct {
	Title *string
	// Text is the text the caller sends, for the whole spec or a section.
	Text *string
	// Revise says which fields Text changes, given the spec as it is stored.
	// The spec is locked meanwhile, so what Revise leaves alone is not older
	// than what another caller wrote.
	Revise func(*models.Spec) (models.UpdateSpecRequest, error)
	// Move is the change of status, made after the revision.
	Move models.TransitionSpecRequest
}

func (c *SpecChange) check() error {
	if c.Title == nil && c.Text == nil && c.Move.Status == "" && c.Move.ApprovedBy == "" {
		return errors.New("nothing to change: send at least one of title, text and status")
	}
	for name, text := range map[string]*string{"title": c.Title, "text": c.Text} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return &InvalidFieldError{Field: name, Message: "cannot be empty; leave it out to keep it"}
		}
	}
	return nil
}

// CreateSpec creates a spec and, when move has a status, moves it there: both
// or neither.
func (s *PlannerWorkService) CreateSpec(ctx context.Context, projectID uuid.UUID, req models.CreateSpecRequest, move models.TransitionSpecRequest) (*models.Spec, error) {
	req.Title = strings.TrimSpace(req.Title)
	if strings.TrimSpace(req.Description) == "" {
		req.Description = ""
	}
	var out *models.Spec
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		spec, err := s.specs.Create(ctx, projectID, req)
		if err != nil {
			return err
		}
		out, err = s.moveSpec(ctx, projectID, spec.ID, move)
		return err
	})
	return out, err
}

// ReviseSpec changes a spec and moves it, all of it or nothing. Revisions of
// one spec that arrive together are made one after the other.
func (s *PlannerWorkService) ReviseSpec(ctx context.Context, projectID, specID uuid.UUID, change SpecChange) (*models.Spec, error) {
	if err := change.check(); err != nil {
		return nil, err
	}
	var out *models.Spec
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.specs.repo.Lock(ctx, projectID, specID); err != nil {
			return err
		}
		spec, err := s.specs.live(ctx, projectID, specID)
		if err != nil {
			return err
		}
		fields, err := change.Revise(spec)
		if err != nil {
			return err
		}
		if change.Title != nil {
			title := strings.TrimSpace(*change.Title)
			fields.Title = &title
		}
		if change.Title != nil || change.Text != nil {
			if _, err := s.specs.Update(ctx, projectID, specID, fields); err != nil {
				return err
			}
		}
		out, err = s.moveSpec(ctx, projectID, specID, change.Move)
		return err
	})
	return out, err
}

// moveSpec changes a spec's status, when move has one, and returns the spec.
func (s *PlannerWorkService) moveSpec(ctx context.Context, projectID, specID uuid.UUID, move models.TransitionSpecRequest) (*models.Spec, error) {
	move.ApprovedBy = strings.TrimSpace(move.ApprovedBy)
	if move.ApprovedBy != "" && move.Status != models.SpecStatusApproved {
		return nil, &InvalidFieldError{Field: "approved_by", Message: "goes with status approved"}
	}
	if move.Status != "" {
		if err := s.specs.Transition(ctx, projectID, specID, move); err != nil {
			return nil, err
		}
	}
	return s.specs.GetByID(ctx, projectID, specID)
}

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// Bulk operations apply one single-ticket operation to a list of tickets.
// Each ticket is handled on its own, by the same service method its
// single-ticket endpoint calls, so the rules are the same and a refusal on one
// ticket neither stops nor undoes the others.

// ErrUnknownTicket says a bulk request named a ticket the project does not
// have.
var ErrUnknownTicket = errors.New("invalid or unknown ticket ID")

// BulkOutcome is what a bulk operation did to one ticket.
type BulkOutcome struct {
	// Ref is the ticket as the request named it.
	Ref string
	// Ticket is the ticket the reference named, as it was before the
	// operation; nil when it named none.
	Ticket *models.Ticket
	// Status is the ticket's status after a transition or close that worked.
	Status models.TicketStatus
	// Labels is the ticket's labels after a label change that worked.
	Labels []string
	// Err is why the ticket was not changed; nil when it was.
	Err error
}

// CheckBulkSize refuses a list that is empty or longer than
// models.MaxBulkTickets.
func CheckBulkSize(n int) error {
	if n == 0 {
		return &InvalidFieldError{Field: "tickets", Message: "expected a list of ticket display ids or UUIDs, got none"}
	}
	if n > models.MaxBulkTickets {
		return &InvalidFieldError{Field: "tickets", Message: fmt.Sprintf(
			"at most %d tickets in one request, got %d: send them in several requests", models.MaxBulkTickets, n)}
	}
	return nil
}

// bulk resolves each reference and runs apply on the ticket it names. A
// ticket named more than once, by display id, UUID or both, is handled once,
// at its first place in the list. apply receives the index of that place.
func (s *TicketService) bulk(ctx context.Context, projectID uuid.UUID, refs []string, apply func(i int, t *models.Ticket, out *BulkOutcome) error) []BulkOutcome {
	outcomes := make([]BulkOutcome, 0, len(refs))
	seen := map[uuid.UUID]bool{}
	unknown := map[string]bool{}

	for i, ref := range refs {
		t, err := s.bulkTicket(ctx, projectID, ref)
		if err != nil {
			key := strings.ToUpper(strings.TrimSpace(ref))
			if !unknown[key] {
				unknown[key] = true
				outcomes = append(outcomes, BulkOutcome{Ref: ref, Err: err})
			}
			continue
		}
		if seen[t.ID] {
			continue
		}
		seen[t.ID] = true

		out := BulkOutcome{Ref: ref, Ticket: t}
		out.Err = apply(i, t, &out)
		outcomes = append(outcomes, out)
	}
	return outcomes
}

// bulkTicket finds the ticket a bulk request names by UUID or display id. A
// deleted ticket is returned: the operation refuses it, as it does for a
// single ticket.
func (s *TicketService) bulkTicket(ctx context.Context, projectID uuid.UUID, ref string) (*models.Ticket, error) {
	ref = strings.TrimSpace(ref)
	id, err := uuid.Parse(ref)
	if err != nil {
		id, err = s.repo.GetIDByDisplayID(ctx, projectID, strings.ToUpper(ref))
	}
	var t *models.Ticket
	if err == nil {
		t, err = s.repo.GetByID(ctx, projectID, id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownTicket
	}
	return t, err
}

// BulkTransition moves each ticket to req.Status through Transition, so the
// allowed moves, the reason a cancel needs and the finality of closed tickets
// are those of a single transition.
func (s *TicketService) BulkTransition(ctx context.Context, projectID uuid.UUID, req models.BulkTransitionRequest, actor string) []BulkOutcome {
	single := models.TransitionTicketRequest{Status: req.Status, Reason: req.Reason, AgentID: req.AgentID}
	return s.bulk(ctx, projectID, req.Tickets, func(_ int, t *models.Ticket, out *BulkOutcome) error {
		if err := s.Transition(ctx, projectID, t.ID, single, actor); err != nil {
			return err
		}
		out.Status = req.Status
		return nil
	})
}

// CheckBulkLabels cleans the add and remove lists of a bulk label request:
// labels are trimmed and repeated ones dropped. It refuses an empty label, a
// request that names none, and a label that is both added and removed.
func CheckBulkLabels(add, remove []string) (cleanAdd, cleanRemove []string, err error) {
	clean := func(field string, labels []string) ([]string, error) {
		out := []string{}
		seen := map[string]bool{}
		for i, label := range labels {
			label = strings.TrimSpace(label)
			if label == "" {
				return nil, &InvalidFieldError{Field: fmt.Sprintf("%s[%d]", field, i), Message: "expected a label, got an empty value"}
			}
			if len(label) > 255 {
				return nil, &InvalidFieldError{Field: fmt.Sprintf("%s[%d]", field, i), Message: "a label is 255 characters or fewer"}
			}
			if !seen[label] {
				seen[label] = true
				out = append(out, label)
			}
		}
		return out, nil
	}

	if cleanAdd, err = clean("add", add); err != nil {
		return nil, nil, err
	}
	if cleanRemove, err = clean("remove", remove); err != nil {
		return nil, nil, err
	}
	if len(cleanAdd) == 0 && len(cleanRemove) == 0 {
		return nil, nil, &InvalidFieldError{Field: "add", Message: "expected labels to add, labels to remove, or both: {tickets, add: [..], remove: [..]}"}
	}
	removing := map[string]bool{}
	for _, label := range cleanRemove {
		removing[label] = true
	}
	for i, label := range cleanAdd {
		if removing[label] {
			return nil, nil, &InvalidFieldError{Field: fmt.Sprintf("add[%d]", i), Message: fmt.Sprintf("%q is also in remove: a label is added or removed, not both", label)}
		}
	}
	return cleanAdd, cleanRemove, nil
}

// BulkLabel adds and removes labels on each ticket. Like PATCH, it changes a
// ticket in any status and refuses a deleted one. Unlike PATCH, which replaces
// the whole list, it edits the stored list in one statement, so labels
// written by another request at the same moment are kept.
func (s *TicketService) BulkLabel(ctx context.Context, projectID uuid.UUID, refs, add, remove []string) []BulkOutcome {
	return s.bulk(ctx, projectID, refs, func(_ int, t *models.Ticket, out *BulkOutcome) error {
		if t.DeletedAt != nil {
			return deletedTicket(t)
		}
		labels, found, err := s.repo.EditLabels(ctx, projectID, t.ID, add, remove)
		if err != nil {
			return err
		}
		if !found {
			// Deleted between the read and the write: say so.
			if _, err := s.live(ctx, projectID, t.ID); err != nil {
				return err
			}
			return ErrUnknownTicket
		}
		out.Labels = labels
		return nil
	})
}

// BulkLink links each ticket to the target through Link: every listed ticket
// becomes the source of one link of linkType to the target.
func (s *TicketService) BulkLink(ctx context.Context, projectID uuid.UUID, refs []string, targetID uuid.UUID, linkType models.TicketLinkType) []BulkOutcome {
	return s.bulk(ctx, projectID, refs, func(_ int, t *models.Ticket, _ *BulkOutcome) error {
		return s.Link(ctx, projectID, t.ID, targetID, linkType)
	})
}

// BulkLinkTarget finds the ticket that a bulk link request links to. It
// answers ErrUnknownTicket for a ticket the project does not have and a
// DeletedError for a deleted one, which no ticket can be linked to.
func (s *TicketService) BulkLinkTarget(ctx context.Context, projectID uuid.UUID, ref string) (*models.Ticket, error) {
	t, err := s.bulkTicket(ctx, projectID, ref)
	if err != nil {
		return nil, err
	}
	if t.DeletedAt != nil {
		return nil, deletedTicket(t)
	}
	return t, nil
}

// BulkClose closes each ticket with completion evidence: a ticket in progress
// or in review ends up done, carrying the commit and the pull request that
// delivered it. It is what `hadron close` does to one ticket, and it asks for
// the same evidence: a commit and a pull request URL for every ticket, and a
// summary for a ticket that has not been completed before.
//
// The server cannot read the pull request, so it does not check that it is
// merged or that it belongs to the ticket: the caller states it.
//
// Evidence for a ticket is its own entry's fields, and the request's for the
// fields its entry leaves out.
func (s *TicketService) BulkClose(ctx context.Context, projectID uuid.UUID, req models.BulkCloseRequest, actor string) []BulkOutcome {
	refs := make([]string, len(req.Tickets))
	for i, entry := range req.Tickets {
		refs[i] = entry.Ticket
	}
	return s.bulk(ctx, projectID, refs, func(i int, t *models.Ticket, out *BulkOutcome) error {
		evidence := mergeEvidence(req.Tickets[i].CompleteTicketRequest, req.CompleteTicketRequest)
		if err := s.closeWithEvidence(ctx, t, evidence, actor); err != nil {
			return err
		}
		out.Status = models.TicketStatusDone
		return nil
	})
}

// mergeEvidence fills the fields own leaves empty from shared.
func mergeEvidence(own, shared models.CompleteTicketRequest) models.CompleteTicketRequest {
	pick := func(a, b string) string {
		if strings.TrimSpace(a) != "" {
			return strings.TrimSpace(a)
		}
		return strings.TrimSpace(b)
	}
	evidence := own.Evidence
	if len(evidence) == 0 {
		evidence = shared.Evidence
	}
	return models.CompleteTicketRequest{
		Evidence:       evidence,
		Summary:        pick(own.Summary, shared.Summary),
		Branch:         pick(own.Branch, shared.Branch),
		PullRequestURL: pick(own.PullRequestURL, shared.PullRequestURL),
		CommitSHA:      pick(own.CommitSHA, shared.CommitSHA),
		Verification:   pick(own.Verification, shared.Verification),
	}
}

// closeWithEvidence takes one ticket to done by the ordinary route: Complete
// records the evidence (and moves a ticket in progress to in_review), then
// Transition moves it to done and stamps closed_by, then the close is logged.
//
// Everything that can refuse is checked before the first write, so a ticket
// that cannot be closed is left as it was. The writes are those of the
// single-ticket endpoints and are not one database transaction. If the move
// to done fails after the evidence was written, because another request
// changed the ticket in between or the database failed, the ticket is left in
// review with that evidence, the error says so, and closing it again finishes.
func (s *TicketService) closeWithEvidence(ctx context.Context, t *models.Ticket, evidence models.CompleteTicketRequest, actor string) error {
	if t.DeletedAt != nil {
		return deletedTicket(t)
	}
	name := ticketName(t)

	switch t.Status {
	case models.TicketStatusInProgress, models.TicketStatusInReview:
	case models.TicketStatusDone:
		return fmt.Errorf("%s is already done", name)
	default:
		return fmt.Errorf("%s is %s: only a ticket that is in progress or in review can be closed", name, t.Status)
	}

	var missing []string
	if evidence.CommitSHA == "" {
		missing = append(missing, "commit_sha")
	}
	if evidence.PullRequestURL == "" {
		missing = append(missing, "pr_url")
	}
	if evidence.Summary == "" && t.Status == models.TicketStatusInProgress {
		missing = append(missing, "summary")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s was not closed: %s required. A close needs the merge commit and the pull request URL as evidence, and a summary for a ticket that is still in progress",
			name, strings.Join(missing, " and "))
	}
	if !strings.HasPrefix(evidence.PullRequestURL, "https://") && !strings.HasPrefix(evidence.PullRequestURL, "http://") {
		return fmt.Errorf("%s was not closed: pr_url must be the URL of the pull request, got %q", name, evidence.PullRequestURL)
	}

	if err := evidence.CheckEvidence(); err != nil {
		return fmt.Errorf("%s was not closed: %w", name, err)
	}

	if _, err := s.Complete(ctx, t.ProjectID, t.ID, evidence); err != nil {
		return err
	}
	if err := s.transition(ctx, t.ProjectID, t.ID, models.TransitionTicketRequest{Status: models.TicketStatusDone}, actor, false); err != nil {
		return fmt.Errorf("%s is in review with the evidence recorded, but was not moved to done: %w. Close it again to finish", name, err)
	}

	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  t.ID,
		Attempt:   t.Attempts,
		EventType: "completed",
		Message:   fmt.Sprintf("Closed by %s: commit %s (%s)", actor, evidence.CommitSHA, evidence.PullRequestURL),
		Metadata: map[string]string{
			"closed_by":  actor,
			"pr_url":     evidence.PullRequestURL,
			"commit_sha": evidence.CommitSHA,
		},
	})
	return nil
}

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type TicketService struct {
	repo        *repository.TicketRepo
	projectRepo *repository.ProjectRepo
	logRepo     *repository.ExecutionLogRepo
	// waves places a new ticket in a wave; see PlaceInWaves.
	waves WavePlacer
}

// WavePlacer checks the wave a ticket being created asks for and returns what
// the create writes for it. LaneService is one.
type WavePlacer interface {
	NewTicketPlacement(ctx context.Context, projectID uuid.UUID, wave string, position *int) (*repository.NewTicketWave, error)
}

// PlaceInWaves gives the service what it needs to honour `wave` on a create.
func (s *TicketService) PlaceInWaves(waves WavePlacer) { s.waves = waves }

// wavePlacement reads the wave placement of a create request.
func (s *TicketService) wavePlacement(ctx context.Context, projectID uuid.UUID, req models.CreateTicketRequest) (*repository.NewTicketWave, error) {
	if strings.TrimSpace(req.Wave) == "" {
		if req.WavePosition != nil {
			return nil, &InvalidFieldError{Field: "wave_position", Message: "a position needs the wave it is in: send wave as well"}
		}
		return nil, nil
	}
	if s.waves == nil {
		return nil, &InvalidFieldError{Field: "wave", Message: "this server does not place tickets in waves"}
	}
	return s.waves.NewTicketPlacement(ctx, projectID, req.Wave, req.WavePosition)
}

func NewTicketService(repo *repository.TicketRepo, projectRepo *repository.ProjectRepo, logRepo *repository.ExecutionLogRepo) *TicketService {
	return &TicketService{repo: repo, projectRepo: projectRepo, logRepo: logRepo}
}

// Create makes a new ticket. The returned bool is true when a ticket was
// actually created, and false when an existing ticket was returned because
// the request carried an idempotency key that was already used.
func (s *TicketService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateTicketRequest) (*models.Ticket, bool, error) {
	if strings.TrimSpace(req.Title) == "" {
		return nil, false, fmt.Errorf("title is required")
	}
	if req.Description == "" {
		return nil, false, fmt.Errorf("description is required")
	}
	if err := checkLengths(req); err != nil {
		return nil, false, err
	}

	// Idempotent replay: return the previously created ticket for this key.
	if req.IdempotencyKey != "" {
		existing, err := s.repo.GetByIdempotencyKey(ctx, projectID, req.IdempotencyKey)
		if err == nil {
			// The key still belongs to the ticket it created. Handing back a
			// deleted ticket as if the create had worked would mislead.
			if existing.DeletedAt != nil {
				return nil, false, deletedTicket(existing)
			}
			return existing, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
	}

	if req.TicketType == "" {
		req.TicketType = models.TicketTypeFeature
	}
	if req.Priority == "" {
		req.Priority = models.PriorityMedium
	}

	switch req.Status {
	case "":
		req.Status = models.TicketStatusBacklog
	case models.TicketStatusBacklog, models.TicketStatusReady:
	default:
		return nil, false, &InvalidFieldError{Field: "status", Message: fmt.Sprintf(
			"a ticket is created in backlog or ready, got %q; claim and transition move it on from there", req.Status)}
	}

	// New work is not filed under a deleted spec.
	if req.SpecID != nil {
		deleted, err := s.repo.SpecDeleted(ctx, projectID, *req.SpecID)
		if err != nil {
			return nil, false, err
		}
		if deleted {
			return nil, false, fmt.Errorf("spec %s was deleted: a ticket cannot be added to a deleted spec", *req.SpecID)
		}
	}

	// Every ticket the request names is checked before anything is written.
	parentID, rel, err := s.createRelations(ctx, projectID, req)
	if err != nil {
		return nil, false, err
	}
	if rel.Wave, err = s.wavePlacement(ctx, projectID, req); err != nil {
		return nil, false, err
	}

	t := &models.Ticket{
		SubProjectID:       req.SubProjectID,
		SpecID:             req.SpecID,
		ParentID:           parentID,
		Title:              req.Title,
		Description:        req.Description,
		AcceptanceCriteria: req.AcceptanceCriteria,
		TicketType:         req.TicketType,
		Priority:           req.Priority,
		Effort:             req.Effort,
		Labels:             req.Labels,
		TargetBranch:       req.TargetBranch,
		Repository:         req.Repository,
		Status:             req.Status,
		IdempotencyKey:     req.IdempotencyKey,
	}

	// One transaction: a failure leaves no ticket, dependency, link or log.
	if err := s.repo.Create(ctx, projectID, t, rel); err != nil {
		// Concurrent replay of the same idempotency key: another request
		// won the insert race, so return the ticket it created.
		var pgErr *pgconn.PgError
		if req.IdempotencyKey != "" && errors.As(err, &pgErr) &&
			pgErr.Code == "23505" && pgErr.ConstraintName == "idx_tickets_idempotency_key" {
			existing, getErr := s.repo.GetByIdempotencyKey(ctx, projectID, req.IdempotencyKey)
			if getErr != nil {
				return nil, false, getErr
			}
			if existing.DeletedAt != nil {
				return nil, false, deletedTicket(existing)
			}
			return existing, false, nil
		}
		// The wave was closed between the check and the write.
		if errors.Is(err, repository.ErrWaveClosed) {
			return nil, false, &InvalidFieldError{Field: "wave", Message: "the wave was closed or cancelled while this request was being handled, and takes no new ticket"}
		}
		// As createRelations refuses it, for a dependency added since.
		var cycle *repository.DependencyCycleError
		if errors.As(err, &cycle) {
			return nil, false, &InvalidFieldError{Field: fmt.Sprintf("blocks[%d]", cycle.Index), Message: "it was made to block a ticket in blocked_by while this request was being handled: the new ticket would wait on itself"}
		}
		return nil, false, err
	}

	created, err := s.repo.GetByID(ctx, projectID, t.ID)
	if err != nil {
		return nil, false, err
	}
	return created, true, nil
}

// createRelations resolves every ticket a create request names: the parent,
// the dependencies and the links. Each must be a live ticket of the project,
// named by UUID or display id; the first that is not fails the request with an
// error that starts with its field and index.
func (s *TicketService) createRelations(ctx context.Context, projectID uuid.UUID, req models.CreateTicketRequest) (*uuid.UUID, repository.NewTicketRelations, error) {
	var rel repository.NewTicketRelations

	var parentID *uuid.UUID
	if strings.TrimSpace(req.ParentID) != "" {
		parent, err := s.ticketRef(ctx, projectID, "parent_ticket_id", req.ParentID)
		if err != nil {
			return nil, rel, err
		}
		parentID = &parent.ID
	}

	// blockers maps each blocker to its place in blocked_by.
	blockers := map[uuid.UUID]int{}
	for i, raw := range req.BlockedBy {
		blocker, err := s.ticketRef(ctx, projectID, fmt.Sprintf("blocked_by[%d]", i), raw)
		if err != nil {
			return nil, rel, err
		}
		if _, seen := blockers[blocker.ID]; !seen {
			blockers[blocker.ID] = i
		}
		rel.BlockedBy = append(rel.BlockedBy, blocker.ID)
	}
	for i, raw := range req.Blocks {
		field := fmt.Sprintf("blocks[%d]", i)
		blocked, err := s.ticketRef(ctx, projectID, field, raw)
		if err != nil {
			return nil, rel, err
		}
		// A new ticket cannot be on both sides of the same ticket.
		if j, both := blockers[blocked.ID]; both {
			return nil, rel, &InvalidFieldError{Field: field, Message: fmt.Sprintf(
				"%s is also blocked_by[%d]: a ticket cannot both block a ticket and be blocked by it", ticketName(blocked), j)}
		}
		// The same through tickets that exist: if this one already blocks a
		// ticket the new one waits on, the new ticket would close the circle.
		for j, blockerID := range rel.BlockedBy {
			cycle, err := s.repo.DependencyPathExists(ctx, blocked.ID, blockerID)
			if err != nil {
				return nil, rel, err
			}
			if cycle {
				return nil, rel, &InvalidFieldError{Field: field, Message: fmt.Sprintf(
					"%s already blocks blocked_by[%d], directly or through other tickets: the new ticket would wait on itself", ticketName(blocked), j)}
			}
		}
		rel.Blocks = append(rel.Blocks, blocked.ID)
	}

	for i, link := range req.Links {
		if !link.LinkType.Valid() {
			return nil, rel, &InvalidFieldError{Field: fmt.Sprintf("links[%d].link_type", i), Message: fmt.Sprintf(
				"expected duplicates, supersedes or related, got %q", link.LinkType)}
		}
		target, err := s.ticketRef(ctx, projectID, fmt.Sprintf("links[%d].ticket_id", i), link.TicketID)
		if err != nil {
			return nil, rel, err
		}
		rel.Links = append(rel.Links, repository.NewTicketLink{
			TargetID:   target.ID,
			Type:       link.LinkType,
			LogMessage: linkLogMessage(link.LinkType, target),
		})
	}

	return parentID, rel, nil
}

// ticketRef finds the live ticket of the project that a request names in
// field, by UUID or display id. An unknown ticket is an InvalidFieldError and
// a deleted one a DeletedError; both messages start with the field.
func (s *TicketService) ticketRef(ctx context.Context, projectID uuid.UUID, field, raw string) (*models.Ticket, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, &InvalidFieldError{Field: field, Message: "expected a ticket's UUID or display id, got an empty value"}
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		id, err = s.repo.GetIDByDisplayID(ctx, projectID, strings.ToUpper(raw))
	}
	var t *models.Ticket
	if err == nil {
		t, err = s.repo.GetByID(ctx, projectID, id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: field, Message: "no ticket " + raw}
	}
	if err != nil {
		return nil, err
	}
	if t.DeletedAt != nil {
		return nil, fmt.Errorf("%s: %w", field, deletedTicket(t))
	}
	return t, nil
}

// ticketName is how a message refers to a ticket: its display id when it has
// one, otherwise its id.
func ticketName(t *models.Ticket) string {
	if t.DisplayID != "" {
		return t.DisplayID
	}
	return t.ID.String()
}

// linkLogMessage is the log line that records a typed link to target.
func linkLogMessage(linkType models.TicketLinkType, target *models.Ticket) string {
	switch linkType {
	case models.LinkTypeDuplicates:
		return fmt.Sprintf("Marked as duplicate of %s: %s", ticketName(target), target.Title)
	case models.LinkTypeSupersedes:
		return fmt.Sprintf("Marked as superseding %s: %s", ticketName(target), target.Title)
	default:
		return fmt.Sprintf("Linked as related to %s: %s", ticketName(target), target.Title)
	}
}

// GetByID returns a ticket whether or not it has been deleted; a deleted one
// has deleted_at set.
func (s *TicketService) GetByID(ctx context.Context, projectID, ticketID uuid.UUID) (*models.Ticket, error) {
	return s.repo.GetByID(ctx, projectID, ticketID)
}

// live returns a ticket that is to be changed, and refuses with a
// DeletedError when it has been deleted.
func (s *TicketService) live(ctx context.Context, projectID, ticketID uuid.UUID) (*models.Ticket, error) {
	t, err := s.repo.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if t.DeletedAt != nil {
		return nil, deletedTicket(t)
	}
	return t, nil
}

func (s *TicketService) ResolveDisplayID(ctx context.Context, projectID uuid.UUID, displayID string) (uuid.UUID, error) {
	return s.repo.GetIDByDisplayID(ctx, projectID, displayID)
}

func (s *TicketService) List(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter, params models.PaginationParams) ([]models.Ticket, int, error) {
	return s.repo.List(ctx, projectID, filter, params)
}

// Count returns how many tickets the filter selects.
func (s *TicketService) Count(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter) (int, error) {
	return s.repo.Count(ctx, projectID, filter)
}

// Summary counts the tickets the filter selects by status and by label.
func (s *TicketService) Summary(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter) (*models.TicketSummary, error) {
	return s.repo.Summary(ctx, projectID, filter)
}

// Link creates a typed link (duplicates/supersedes/related) between two
// tickets in the same project. A link the source already has succeeds and
// changes nothing, so only a new one is logged.
func (s *TicketService) Link(ctx context.Context, projectID, sourceID, targetID uuid.UUID, linkType models.TicketLinkType) error {
	if !linkType.Valid() {
		return fmt.Errorf("invalid link_type %q: must be duplicates, supersedes, or related", linkType)
	}
	if sourceID == targetID {
		return fmt.Errorf("a ticket cannot be linked to itself")
	}
	// Both tickets must exist in this project, and neither may be deleted.
	if _, err := s.live(ctx, projectID, sourceID); err != nil {
		return err
	}
	target, err := s.live(ctx, projectID, targetID)
	if err != nil {
		return err
	}

	added, err := s.repo.AddLink(ctx, sourceID, targetID, linkType)
	if err != nil || !added {
		return err
	}

	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  sourceID,
		EventType: "progress",
		Message:   linkLogMessage(linkType, target),
	})
	return nil
}

// Unlink removes a typed link. The other end may be a deleted ticket.
func (s *TicketService) Unlink(ctx context.Context, projectID, sourceID, targetID uuid.UUID, linkType models.TicketLinkType) error {
	if !linkType.Valid() {
		return fmt.Errorf("invalid link_type %q: must be duplicates, supersedes, or related", linkType)
	}
	if _, err := s.live(ctx, projectID, sourceID); err != nil {
		return err
	}
	return s.repo.RemoveLink(ctx, sourceID, targetID, linkType)
}

// OpenBlockers returns the unfinished blockers of each of the tickets, by
// ticket; one that waits for nothing is not in the map.
func (s *TicketService) OpenBlockers(ctx context.Context, tickets []models.Ticket) (map[uuid.UUID][]string, error) {
	ids := make([]uuid.UUID, len(tickets))
	for i := range tickets {
		ids[i] = tickets[i].ID
	}
	return s.repo.OpenBlockers(ctx, ids)
}

// Search finds tickets similar to the free-text query, ranked by trigram
// similarity, so agents can detect near-duplicates before creating a ticket.
func (s *TicketService) Search(ctx context.Context, projectID uuid.UUID, query string, limit int) ([]models.TicketSearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("search query is required")
	}
	// Long pasted descriptions are legitimate dup-checks; just bound the cost.
	if len(query) > 500 {
		query = strings.ToValidUTF8(query[:500], "")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	return s.repo.Search(ctx, projectID, query, limit)
}

// Update changes the editable fields of a ticket. A spec_id moves the ticket
// to another spec of the same project, and DetachSpec takes it out of its
// spec; either is recorded in the ticket's log with the old and the new spec.
// A ticket always has a title, so a blank one is refused.
func (s *TicketService) Update(ctx context.Context, projectID, ticketID uuid.UUID, req models.UpdateTicketRequest) (*models.Ticket, error) {
	var specChange *models.ExecutionLogEntry
	updated, err := s.repo.Update(ctx, projectID, ticketID, req, func(ctx context.Context, t *models.Ticket) (err error) {
		if t.DeletedAt != nil {
			return deletedTicket(t)
		}
		if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
			return &InvalidFieldError{Field: "title", Message: "cannot be empty"}
		}
		if err := checkLengths(req); err != nil {
			return err
		}
		if req.SpecID != nil || req.DetachSpec {
			specChange, err = s.specChange(ctx, t, req.SpecID)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if specChange != nil {
		_ = s.logRepo.Append(ctx, specChange)
	}
	return updated, nil
}

// specChange checks that a ticket may be moved to the spec `to`, or out of its
// spec when `to` is nil, and returns the log entry that records the move. It
// returns no entry when the ticket is already there.
func (s *TicketService) specChange(ctx context.Context, t *models.Ticket, to *uuid.UUID) (*models.ExecutionLogEntry, error) {
	if (to == nil && t.SpecID == nil) || (to != nil && t.SpecID != nil && *to == *t.SpecID) {
		return nil, nil
	}

	// describe names a spec for the log; the old one may have been deleted.
	describe := func(id uuid.UUID, ref *repository.SpecRef) string {
		if ref == nil {
			return id.String()
		}
		return fmt.Sprintf("%q (%s)", ref.Title, id)
	}

	from, fromID := "no spec", ""
	if t.SpecID != nil {
		ref, err := s.repo.GetSpecRef(ctx, t.ProjectID, *t.SpecID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		from, fromID = describe(*t.SpecID, ref), t.SpecID.String()
	}

	dest, toID := "no spec", ""
	if to != nil {
		ref, err := s.repo.GetSpecRef(ctx, t.ProjectID, *to)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &InvalidFieldError{Field: "spec_id", Message: fmt.Sprintf("no spec %s in this project", *to)}
		}
		if err != nil {
			return nil, err
		}
		if ref.DeletedAt != nil {
			return nil, &InvalidFieldError{Field: "spec_id", Message: fmt.Sprintf(
				"spec %s was deleted on %s: a ticket cannot be moved to a deleted spec", *to, ref.DeletedAt.UTC().Format("2006-01-02"))}
		}
		dest, toID = describe(*to, ref), to.String()
	}

	return &models.ExecutionLogEntry{
		TicketID:  t.ID,
		Attempt:   t.Attempts,
		EventType: "progress",
		Message:   fmt.Sprintf("Spec changed from %s to %s", from, dest),
		Metadata: map[string]string{
			"change":       "spec",
			"from_spec_id": fromID,
			"to_spec_id":   toID,
		},
	}, nil
}

// Transition moves a ticket to another status. actor is who asked for it; it
// is recorded as closed_by when the move closes the ticket.
//
// Cancelling is allowed from every open status and needs a reason, which is
// kept in the ticket's log. Done and cancelled are final, and each writes an
// entry to the ticket's log saying who closed it.
func (s *TicketService) Transition(ctx context.Context, projectID, ticketID uuid.UUID, req models.TransitionTicketRequest, actor string) error {
	return s.transition(ctx, projectID, ticketID, req, actor, true)
}

// transition is Transition. With logDone false a move to done writes no log
// entry: the caller writes its own, with the evidence.
func (s *TicketService) transition(ctx context.Context, projectID, ticketID uuid.UUID, req models.TransitionTicketRequest, actor string, logDone bool) error {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return err
	}

	valid := models.ValidTicketTransitions[t.Status]
	allowed := false
	for _, v := range valid {
		if v == req.Status {
			allowed = true
			break
		}
	}
	if !allowed {
		if t.Status.IsClosed() {
			return fmt.Errorf("invalid transition from %s to %s: a %s ticket is closed; only POST /tickets/{id}/reopen with an owner key opens it again", t.Status, req.Status, t.Status)
		}
		return fmt.Errorf("invalid transition from %s to %s; from %s a ticket can move to %s",
			t.Status, req.Status, t.Status, joinValues(valid))
	}

	// Moving to in_progress starts the work, by whatever route: a ticket with
	// unfinished blockers cannot be started.
	if req.Status == models.TicketStatusInProgress {
		if err := s.startable(ctx, ticketID); err != nil {
			return err
		}
	}

	reason := strings.TrimSpace(req.Reason)
	if req.Status == models.TicketStatusCancelled && reason == "" {
		return fmt.Errorf("reason is required to cancel a ticket: say why the work will not be done")
	}
	if err := firstError(checkLengths(req), CheckActor(actor)); err != nil {
		return err
	}

	moved, err := s.repo.UpdateStatus(ctx, projectID, ticketID, t.Status, req.Status, actor)
	if err != nil {
		return err
	}
	if !moved {
		if _, err := s.live(ctx, projectID, ticketID); err != nil {
			return err
		}
		return fmt.Errorf("ticket is no longer %s: another request changed it; read it again and retry", t.Status)
	}

	// A ticket closed by hand says so in its log, as one closed by complete
	// or by a merged event does.
	if req.Status == models.TicketStatusDone && logDone {
		message := "Marked done by " + actor
		if actor == "" {
			message = "Marked done"
		}
		metadata := map[string]string{"closed_by": actor, "from_status": string(t.Status)}
		if reason != "" {
			message += ": " + reason
			metadata["reason"] = reason
		}
		_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
			TicketID:  ticketID,
			Attempt:   t.Attempts,
			EventType: "completed",
			Message:   message,
			Metadata:  metadata,
		})
	}

	if req.Status == models.TicketStatusCancelled {
		_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
			TicketID:  ticketID,
			Attempt:   t.Attempts,
			EventType: "cancelled",
			Message:   fmt.Sprintf("Cancelled by %s: %s", actor, reason),
			Metadata: map[string]string{
				"reason":      reason,
				"closed_by":   actor,
				"from_status": string(t.Status),
			},
		})
	}
	return nil
}

// ClaimConflictError reports that a ticket cannot be claimed because another
// agent already holds it. Handlers map it to 409.
type ClaimConflictError struct {
	Holder string
	Status models.TicketStatus
}

func (e *ClaimConflictError) Error() string {
	if e.Holder == "" {
		return fmt.Sprintf("ticket was claimed by another request (current status: %s)", e.Status)
	}
	return fmt.Sprintf("ticket is already claimed by %s (current status: %s)", e.Holder, e.Status)
}

// claimable returns nil when the ticket's status allows a claim. A ticket that
// is already in progress is a conflict naming its holder; any other status is
// a plain refusal.
func claimable(t *models.Ticket) error {
	switch t.Status {
	case models.TicketStatusReady, models.TicketStatusAssigned, models.TicketStatusChangesRequested:
		return nil
	case models.TicketStatusInProgress:
		return &ClaimConflictError{Holder: t.AssignedTo, Status: t.Status}
	default:
		return fmt.Errorf("ticket must be in ready, assigned, or changes_requested status to claim (current: %s)", t.Status)
	}
}

func (s *TicketService) Claim(ctx context.Context, projectID, ticketID uuid.UUID, req models.ClaimTicketRequest) (*models.Ticket, error) {
	if err := checkLengths(req); err != nil {
		return nil, err
	}
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	if err := claimable(t); err != nil {
		return nil, err
	}

	// A ticket with unfinished blockers cannot be worked on yet.
	if err := s.startable(ctx, ticketID); err != nil {
		return nil, err
	}

	claimed, err := s.repo.Claim(ctx, projectID, ticketID, req.AgentID, req.AgentProvider)
	if err != nil {
		return nil, err
	}
	if !claimed {
		// Another request changed the ticket between the check above and the
		// UPDATE. Report what it is now.
		current, err := s.live(ctx, projectID, ticketID)
		if err != nil {
			return nil, err
		}
		return nil, &ClaimConflictError{Holder: current.AssignedTo, Status: current.Status}
	}

	// Log the claim
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts + 1,
		EventType: "started",
		Message:   claimMessage(req),
	})

	return s.repo.GetByID(ctx, projectID, ticketID)
}

// claimMessage is the log line of a claim. The provider is optional.
func claimMessage(req models.ClaimTicketRequest) string {
	if req.AgentProvider == "" {
		return fmt.Sprintf("Agent %s claimed ticket", req.AgentID)
	}
	return fmt.Sprintf("Agent %s (%s) claimed ticket", req.AgentID, req.AgentProvider)
}

// Complete records what was done on a ticket in progress and moves it to
// in_review.
//
// Called again on a ticket that is already in_review it updates the completion
// evidence and nothing else: the fields sent replace the stored ones, the
// fields left out are kept, and the status and completed_at stay as they are.
// That is how a ticket completed when its pull request was opened gets the
// merge commit once the pull request is merged.
func (s *TicketService) Complete(ctx context.Context, projectID, ticketID uuid.UUID, req models.CompleteTicketRequest) (*models.Ticket, error) {
	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	if err := firstError(req.CheckEvidence(), checkLengths(req)); err != nil {
		return nil, err
	}

	if t.Status == models.TicketStatusInReview {
		return s.updateEvidence(ctx, t, req)
	}
	if t.Status != models.TicketStatusInProgress {
		return nil, notCompletable(t)
	}

	// Completing a ticket is an explicit claim: it must say what was done.
	if req.Summary == "" {
		return nil, fmt.Errorf("summary is required: describe what was done and how it was verified")
	}

	completed, err := s.repo.Complete(ctx, projectID, ticketID, req)
	if err != nil {
		return nil, err
	}
	if !completed {
		// The ticket left in_progress between the read and the update.
		current, err := s.live(ctx, projectID, ticketID)
		if err != nil {
			return nil, err
		}
		return nil, notCompletable(current)
	}

	msg := "Agent completed ticket: " + req.Summary
	if req.CommitSHA != "" {
		msg += fmt.Sprintf(" (commit %s)", req.CommitSHA)
	}
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts,
		EventType: "completed",
		Message:   msg,
		Metadata: map[string]string{
			"summary":      req.Summary,
			"commit_sha":   req.CommitSHA,
			"verification": req.Verification,
			"branch":       req.Branch,
			"pr_url":       req.PullRequestURL,
		},
	})

	return s.repo.GetByID(ctx, projectID, ticketID)
}

// notCompletable refuses a completion because of the status the ticket is in.
func notCompletable(t *models.Ticket) error {
	return fmt.Errorf("ticket must be in_progress to complete, or in_review to update its evidence (current: %s)", t.Status)
}

// updateEvidence replaces the completion evidence of a ticket in review with
// the fields of req that are set.
func (s *TicketService) updateEvidence(ctx context.Context, t *models.Ticket, req models.CompleteTicketRequest) (*models.Ticket, error) {
	if req.IsEmpty() {
		return nil, fmt.Errorf("ticket is already in_review: send the evidence to update (summary, branch, pr_url, commit_sha, verification or evidence)")
	}

	updated, err := s.repo.UpdateEvidence(ctx, t.ProjectID, t.ID, req)
	if err != nil {
		return nil, err
	}
	if !updated {
		// The ticket left in_review between the read and the update.
		current, err := s.live(ctx, t.ProjectID, t.ID)
		if err != nil {
			return nil, err
		}
		return nil, notCompletable(current)
	}

	msg := "Completion evidence updated"
	if req.CommitSHA != "" {
		msg += fmt.Sprintf(" (commit %s)", req.CommitSHA)
	}
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  t.ID,
		Attempt:   t.Attempts,
		EventType: "progress",
		Message:   msg,
		Metadata: map[string]string{
			"summary":      req.Summary,
			"commit_sha":   req.CommitSHA,
			"verification": req.Verification,
			"branch":       req.Branch,
			"pr_url":       req.PullRequestURL,
		},
	})

	return s.repo.GetByID(ctx, t.ProjectID, t.ID)
}

// ReportCost records one cost report and returns the ticket's new total.
//
// This is the one place that decides what a report does to a ticket's cost.
// The rule (Hadron v0.2, R9) is that a report adds to the total of a ticket
// without agent runs. Agent runs do not exist yet, so today that is every
// ticket. When they arrive, a ticket that has runs takes its cost from the sum
// of them, and that branch belongs here.
func (s *TicketService) ReportCost(ctx context.Context, projectID, ticketID uuid.UUID, req models.ReportCostRequest) (*models.AgentCost, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	// A deleted ticket takes no cost, like every other write to it.
	if _, err := s.live(ctx, projectID, ticketID); err != nil {
		return nil, err
	}
	return s.repo.AddCost(ctx, projectID, ticketID, req)
}

func (s *TicketService) ReportCriterion(ctx context.Context, projectID, ticketID uuid.UUID, criterionID string, req models.ReportCriterionRequest) error {
	if _, err := s.live(ctx, projectID, ticketID); err != nil {
		return err
	}
	result := models.CriterionResult{
		CriterionID: criterionID,
		Passed:      req.Passed,
		Notes:       req.Notes,
	}
	return s.repo.UpdateCriterion(ctx, projectID, ticketID, result)
}

func (s *TicketService) PostNotes(ctx context.Context, projectID, ticketID uuid.UUID, notes string) error {
	if _, err := s.live(ctx, projectID, ticketID); err != nil {
		return err
	}
	return s.repo.UpdateNotes(ctx, projectID, ticketID, notes)
}

func (s *TicketService) GetNext(ctx context.Context, projectID uuid.UUID, ticketType *models.TicketType, priority *models.Priority) (*models.Ticket, error) {
	return s.repo.GetNextReady(ctx, projectID, ticketType, priority)
}

func (s *TicketService) ListBySpec(ctx context.Context, projectID, specID uuid.UUID) ([]models.Ticket, error) {
	return s.repo.ListBySpec(ctx, projectID, specID)
}

// Delete soft-deletes a ticket: it is hidden from lists, search, the queue and
// the counts, and stays readable by id with its display id, log and relations.
// actor is who asked for it. Deleting a deleted ticket does nothing.
func (s *TicketService) Delete(ctx context.Context, projectID, ticketID uuid.UUID, actor string) error {
	if err := CheckActor(actor); err != nil {
		return err
	}
	deleted, err := s.repo.Delete(ctx, projectID, ticketID, actor)
	if err != nil {
		return err
	}
	if deleted {
		_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
			TicketID:  ticketID,
			EventType: "deleted",
			Message:   fmt.Sprintf("Deleted by %s", actor),
			Metadata:  map[string]string{"deleted_by": actor},
		})
	}
	return nil
}

func (s *TicketService) AppendLog(ctx context.Context, projectID, ticketID uuid.UUID, req models.AppendLogRequest) (*models.ExecutionLogEntry, error) {
	return s.AppendLogAs(ctx, projectID, ticketID, req, func(sent string) string { return sent })
}

// AppendLogAs is AppendLog for an entry a caller wrote. author is given the
// name in the entry's metadata.agent, empty for none, and says what to keep.
func (s *TicketService) AppendLogAs(ctx context.Context, projectID, ticketID uuid.UUID, req models.AppendLogRequest, author func(string) string) (*models.ExecutionLogEntry, error) {
	kind, err := models.ParseLogKind(req.Kind)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Message) == "" && emptyMetadata(req.Metadata) {
		return nil, ErrEmptyLogEntry
	}
	if err := checkLengths(req); err != nil {
		return nil, err
	}

	fields, isObject := req.Metadata.(map[string]any)
	if isObject || req.Metadata == nil {
		sent, _ := fields["agent"].(string)
		if name := author(sent); name != sent {
			if fields == nil {
				fields = map[string]any{}
			}
			fields["agent"] = name
			req.Metadata = fields
		}
	}

	t, err := s.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	entry := &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts,
		EventType: req.EventType,
		Kind:      kind,
		Message:   req.Message,
		Metadata:  req.Metadata,
	}

	if err := s.logRepo.Append(ctx, entry); err != nil {
		return nil, err
	}

	return entry, nil
}

// ErrEmptyLogEntry is returned for a log entry that says nothing: no message
// and no metadata. Handlers answer it with 400.
var ErrEmptyLogEntry = errors.New("message is required: a log entry needs at least one of message and metadata, and this one has neither")

// emptyMetadata reports whether a log entry's metadata carries nothing: it
// was left out, or is null, an empty object, an empty list or an empty string.
func emptyMetadata(metadata any) bool {
	switch v := metadata.(type) {
	case nil:
		return true
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	case string:
		return strings.TrimSpace(v) == ""
	}
	return false
}

// GetLog returns a ticket's log, newest first. kinds narrows it to entries of
// those kinds; none means every entry.
func (s *TicketService) GetLog(ctx context.Context, ticketID uuid.UUID, kinds []models.LogKind, params models.PaginationParams) ([]models.ExecutionLogEntry, int, error) {
	return s.logRepo.ListByTicket(ctx, ticketID, kinds, params)
}

// joinValues lists the values of an enum for a message.
func joinValues[T ~string](values []T) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return strings.Join(out, ", ")
}

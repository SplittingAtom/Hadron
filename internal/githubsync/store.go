package githubsync

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

// NoteMark is the key in a log entry's metadata that holds the mark of a
// note the sync wrote, so that it writes each note once.
const NoteMark = "github_sync_note"

// NoteEventType is the event_type of the log entries the sync writes.
const NoteEventType = "github_sync"

// dbStore is the Store on a database, through the same services the API
// uses.
type dbStore struct {
	projects *repository.ProjectRepo
	tickets  *service.TicketService
	events   *service.TicketEventService
	eventLog *repository.TicketEventRepo
	log      *repository.ExecutionLogRepo
}

// NewStore wires the services the sync needs onto pool, as api.BuildRouter
// does for the server.
func NewStore(pool *pgxpool.Pool) Store {
	projects := repository.NewProjectRepo(pool)
	log := repository.NewExecutionLogRepo(pool)
	tickets := service.NewTicketService(repository.NewTicketRepo(pool), projects, log)
	eventRepo := repository.NewTicketEventRepo(pool)
	return &dbStore{
		projects: projects,
		tickets:  tickets,
		events:   service.NewTicketEventService(tickets, eventRepo, repository.NewAgentRunRepo(pool), repository.NewLaneRepo(pool)),
		eventLog: eventRepo,
		log:      log,
	}
}

func (s *dbStore) Projects(ctx context.Context) ([]models.Project, error) {
	var syncing []models.Project
	for page := 1; ; page++ {
		params := models.PaginationParams{Page: page, PerPage: 100}
		batch, total, err := s.projects.List(ctx, params, repository.ProjectFilter{})
		if err != nil {
			return nil, err
		}
		for _, p := range batch {
			if p.Settings.SyncsGitHub() {
				syncing = append(syncing, p)
			}
		}
		if len(batch) == 0 || page*params.PerPage >= total {
			return syncing, nil
		}
	}
}

func (s *dbStore) Ticket(ctx context.Context, projectID uuid.UUID, displayID string) (*models.Ticket, error) {
	id, err := s.tickets.ResolveDisplayID(ctx, projectID, displayID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ticket, err := s.tickets.GetByID(ctx, projectID, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && ticket.DeletedAt != nil) {
		return nil, nil
	}
	return ticket, err
}

func (s *dbStore) Events(ctx context.Context, ticketID uuid.UUID) ([]models.TicketEvent, error) {
	return s.eventLog.ListByTicket(ctx, ticketID)
}

func (s *dbStore) Record(ctx context.Context, projectID, ticketID uuid.UUID, req models.CreateTicketEventRequest, queueOrdinal int) (*models.TicketEvent, bool, error) {
	return s.events.RecordFromGitHub(ctx, projectID, ticketID, req, queueOrdinal)
}

func (s *dbStore) Note(ctx context.Context, ticket *models.Ticket, mark, message string, metadata map[string]any) (bool, error) {
	meta := map[string]any{NoteMark: mark}
	for key, value := range metadata {
		meta[key] = value
	}
	return s.log.AppendOnce(ctx, &models.ExecutionLogEntry{
		TicketID:  ticket.ID,
		Attempt:   ticket.Attempts,
		EventType: NoteEventType,
		Kind:      models.LogKindInfo,
		Message:   message,
		Metadata:  meta,
	}, NoteMark, mark)
}

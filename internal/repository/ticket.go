package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type TicketRepo struct {
	pool db
}

func NewTicketRepo(pool *pgxpool.Pool) *TicketRepo {
	return &TicketRepo{pool: db{pool}}
}

const ticketColumns = `id, display_id, project_id, sub_project_id, spec_id, parent_ticket_id,
	title, description, acceptance_criteria, ticket_type, priority, effort, labels,
	branch, pull_request_url, target_branch, repository,
	status, assigned_to, agent_provider, started_at, completed_at, agent_notes, attempts, cost,
	criteria_results, reviewer, review_notes,
	created_at, updated_at, idempotency_key, completion_summary, commit_sha, verification,
	closed_at, closed_by, deleted_at, deleted_by, evidence`

func scanTicket(row pgx.Row) (*models.Ticket, error) {
	t := &models.Ticket{}
	var acJSON, labelsJSON, costJSON, criteriaJSON []byte
	var effort *string
	var displayID *string
	var branch, prURL, targetBranch, repository *string
	var assignedTo, agentProvider, agentNotes *string
	var reviewer, reviewNotes *string
	var idempotencyKey *string
	var completionSummary, commitSHA, verification, closedBy, deletedBy *string

	err := row.Scan(
		&t.ID, &displayID, &t.ProjectID, &t.SubProjectID, &t.SpecID, &t.ParentID,
		&t.Title, &t.Description, &acJSON, &t.TicketType, &t.Priority, &effort, &labelsJSON,
		&branch, &prURL, &targetBranch, &repository,
		&t.Status, &assignedTo, &agentProvider, &t.StartedAt, &t.CompletedAt, &agentNotes, &t.Attempts, &costJSON,
		&criteriaJSON, &reviewer, &reviewNotes,
		&t.CreatedAt, &t.UpdatedAt, &idempotencyKey, &completionSummary, &commitSHA, &verification,
		&t.ClosedAt, &closedBy, &t.DeletedAt, &deletedBy, &t.Evidence,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal(acJSON, &t.AcceptanceCriteria)
	_ = json.Unmarshal(labelsJSON, &t.Labels)
	_ = json.Unmarshal(criteriaJSON, &t.CriteriaResults)
	if len(costJSON) > 0 && string(costJSON) != "null" {
		t.Cost = &models.AgentCost{}
		_ = json.Unmarshal(costJSON, t.Cost)
	}
	if effort != nil {
		t.Effort = models.Effort(*effort)
	}

	// Assign nullable strings
	if branch != nil {
		t.Branch = *branch
	}
	if prURL != nil {
		t.PullRequestURL = *prURL
	}
	if targetBranch != nil {
		t.TargetBranch = *targetBranch
	}
	if repository != nil {
		t.Repository = *repository
	}
	if assignedTo != nil {
		t.AssignedTo = *assignedTo
	}
	if agentProvider != nil {
		t.AgentProvider = *agentProvider
	}
	if agentNotes != nil {
		t.AgentNotes = *agentNotes
	}
	if reviewer != nil {
		t.Reviewer = *reviewer
	}
	if reviewNotes != nil {
		t.ReviewNotes = *reviewNotes
	}
	if displayID != nil {
		t.DisplayID = *displayID
	}
	if idempotencyKey != nil {
		t.IdempotencyKey = *idempotencyKey
	}
	if completionSummary != nil {
		t.CompletionSummary = *completionSummary
	}
	if commitSHA != nil {
		t.CommitSHA = *commitSHA
	}
	if verification != nil {
		t.Verification = *verification
	}
	if closedBy != nil {
		t.ClosedBy = *closedBy
	}
	if deletedBy != nil {
		t.DeletedBy = *deletedBy
	}

	return t, nil
}

func scanTicketRows(rows pgx.Rows) ([]models.Ticket, error) {
	var tickets []models.Ticket
	for rows.Next() {
		var acJSON, labelsJSON, costJSON, criteriaJSON []byte
		var effort *string
		var displayID *string
		var branch, prURL, targetBranch, repository *string
		var assignedTo, agentProvider, agentNotes *string
		var reviewer, reviewNotes *string
		var idempotencyKey *string
		var completionSummary, commitSHA, verification, closedBy, deletedBy *string
		t := models.Ticket{}
		if err := rows.Scan(
			&t.ID, &displayID, &t.ProjectID, &t.SubProjectID, &t.SpecID, &t.ParentID,
			&t.Title, &t.Description, &acJSON, &t.TicketType, &t.Priority, &effort, &labelsJSON,
			&branch, &prURL, &targetBranch, &repository,
			&t.Status, &assignedTo, &agentProvider, &t.StartedAt, &t.CompletedAt, &agentNotes, &t.Attempts, &costJSON,
			&criteriaJSON, &reviewer, &reviewNotes,
			&t.CreatedAt, &t.UpdatedAt, &idempotencyKey, &completionSummary, &commitSHA, &verification,
			&t.ClosedAt, &closedBy, &t.DeletedAt, &deletedBy, &t.Evidence,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(acJSON, &t.AcceptanceCriteria)
		_ = json.Unmarshal(labelsJSON, &t.Labels)
		_ = json.Unmarshal(criteriaJSON, &t.CriteriaResults)
		if len(costJSON) > 0 && string(costJSON) != "null" {
			t.Cost = &models.AgentCost{}
			_ = json.Unmarshal(costJSON, t.Cost)
		}
		if effort != nil {
			t.Effort = models.Effort(*effort)
		}
		if branch != nil {
			t.Branch = *branch
		}
		if prURL != nil {
			t.PullRequestURL = *prURL
		}
		if targetBranch != nil {
			t.TargetBranch = *targetBranch
		}
		if repository != nil {
			t.Repository = *repository
		}
		if assignedTo != nil {
			t.AssignedTo = *assignedTo
		}
		if agentProvider != nil {
			t.AgentProvider = *agentProvider
		}
		if agentNotes != nil {
			t.AgentNotes = *agentNotes
		}
		if reviewer != nil {
			t.Reviewer = *reviewer
		}
		if reviewNotes != nil {
			t.ReviewNotes = *reviewNotes
		}
		if displayID != nil {
			t.DisplayID = *displayID
		}
		if idempotencyKey != nil {
			t.IdempotencyKey = *idempotencyKey
		}
		if completionSummary != nil {
			t.CompletionSummary = *completionSummary
		}
		if commitSHA != nil {
			t.CommitSHA = *commitSHA
		}
		if verification != nil {
			t.Verification = *verification
		}
		if closedBy != nil {
			t.ClosedBy = *closedBy
		}
		if deletedBy != nil {
			t.DeletedBy = *deletedBy
		}
		tickets = append(tickets, t)
	}
	return tickets, nil
}

// NewTicketLink is a typed link from a ticket being created to an existing
// one, with the line that records it in the new ticket's log.
type NewTicketLink struct {
	TargetID   uuid.UUID
	Type       models.TicketLinkType
	LogMessage string
}

// NewTicketRelations are the dependencies and links written with a new ticket.
type NewTicketRelations struct {
	Blocks    []uuid.UUID // tickets the new one blocks
	BlockedBy []uuid.UUID // tickets that block the new one
	Links     []NewTicketLink
	// Wave, when set, is the wave the new ticket is placed in.
	Wave *NewTicketWave
}

// Create writes a new ticket with its dependencies, its links and their log
// entries in one transaction: all of it is written, or none of it is.
//
// The display id (such as "CAT-1", when the project has a code) is numbered
// from a counter on the project that only goes up, so a number is never given
// out twice, whatever happens to the ticket that had it. The counter moves in
// the same transaction, so a create that fails does not use a number up.
func (r *TicketRepo) Create(ctx context.Context, projectID uuid.UUID, t *models.Ticket, rel NewTicketRelations) error {
	t.ProjectID = projectID
	acJSON, _ := json.Marshal(t.AcceptanceCriteria)
	labelsJSON, _ := json.Marshal(t.Labels)

	var effortPtr *string
	if t.Effort != "" {
		s := string(t.Effort)
		effortPtr = &s
	}

	var idempotencyKey *string
	if t.IdempotencyKey != "" {
		idempotencyKey = &t.IdempotencyKey
	}

	status := t.Status
	if status == "" {
		status = models.TicketStatusBacklog
	}

	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var seq int
		var code *string
		if err := tx.QueryRow(ctx,
			`UPDATE projects SET ticket_seq = ticket_seq + 1 WHERE id = $1 RETURNING ticket_seq, code`,
			projectID,
		).Scan(&seq, &code); err != nil {
			return fmt.Errorf("allocate ticket number: %w", err)
		}
		var displayID *string
		if code != nil && *code != "" {
			id := fmt.Sprintf("%s-%d", *code, seq)
			displayID = &id
		}

		if err := tx.QueryRow(ctx,
			`INSERT INTO tickets (project_id, sub_project_id, spec_id, parent_ticket_id,
				title, description, acceptance_criteria, ticket_type, priority, effort, labels,
				target_branch, repository, display_id, idempotency_key, status)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
			 RETURNING id, COALESCE(display_id, ''), status, attempts, created_at, updated_at`,
			projectID, t.SubProjectID, t.SpecID, t.ParentID,
			t.Title, t.Description, acJSON, string(t.TicketType), string(t.Priority), effortPtr, labelsJSON,
			t.TargetBranch, t.Repository, displayID, idempotencyKey, string(status),
		).Scan(&t.ID, &t.DisplayID, &t.Status, &t.Attempts, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return err
		}

		const addDependency = `INSERT INTO ticket_dependencies (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`
		for _, blockerID := range rel.BlockedBy {
			if _, err := tx.Exec(ctx, addDependency, blockerID, t.ID); err != nil {
				return err
			}
		}
		// Only a ticket with both can close a cycle.
		cycles := len(rel.BlockedBy) > 0 && len(rel.Blocks) > 0
		if cycles {
			if err := lockDependencies(ctx, tx, projectID); err != nil {
				return err
			}
		}
		for i, blockedID := range rel.Blocks {
			if cycles {
				var cycle bool
				if err := tx.QueryRow(ctx, dependencyPathQuery, blockedID, t.ID).Scan(&cycle); err != nil {
					return err
				}
				if cycle {
					return &DependencyCycleError{Index: i}
				}
			}
			if _, err := tx.Exec(ctx, addDependency, t.ID, blockedID); err != nil {
				return err
			}
		}
		for _, link := range rel.Links {
			tag, err := tx.Exec(ctx,
				`INSERT INTO ticket_links (source_id, target_id, link_type) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				t.ID, link.TargetID, string(link.Type),
			)
			if err != nil {
				return err
			}
			// The same link named twice is written, and logged, once.
			if tag.RowsAffected() == 0 {
				continue
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO execution_log (ticket_id, attempt, event_type, message, metadata, person_id)
				 VALUES ($1, 0, 'progress', $2, 'null', $3)`,
				t.ID, link.LogMessage, models.PersonID(ctx),
			); err != nil {
				return err
			}
		}
		if rel.Wave != nil {
			return placeNewTicketTx(ctx, tx, t, rel.Wave)
		}
		return nil
	})
	return err
}

// GetByIdempotencyKey returns the ticket previously created with the given
// idempotency key, or pgx.ErrNoRows if none exists.
func (r *TicketRepo) GetByIdempotencyKey(ctx context.Context, projectID uuid.UUID, key string) (*models.Ticket, error) {
	row := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM tickets WHERE project_id = $1 AND idempotency_key = $2`, ticketColumns),
		projectID, key,
	)
	t, err := scanTicket(row)
	if err != nil {
		return nil, err
	}

	t.Blocks, _ = r.getBlocks(ctx, t.ID)
	t.BlockedBy, _ = r.getBlockedBy(ctx, t.ID)
	t.Dependencies, _ = r.getDependencies(ctx, t.ID)
	t.Links, _ = r.getLinks(ctx, t.ID)

	return t, r.fillStages(ctx, t)
}

func (r *TicketRepo) GetByID(ctx context.Context, projectID, ticketID uuid.UUID) (*models.Ticket, error) {
	row := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM tickets WHERE id = $1 AND project_id = $2`, ticketColumns),
		ticketID, projectID,
	)
	t, err := scanTicket(row)
	if err != nil {
		return nil, err
	}

	// Load dependencies and typed links
	t.Blocks, _ = r.getBlocks(ctx, ticketID)
	t.BlockedBy, _ = r.getBlockedBy(ctx, ticketID)
	t.Dependencies, _ = r.getDependencies(ctx, ticketID)
	t.Links, _ = r.getLinks(ctx, ticketID)
	if err := r.fillStages(ctx, t); err != nil {
		return nil, err
	}

	return t, nil
}

func (r *TicketRepo) GetIDByDisplayID(ctx context.Context, projectID uuid.UUID, displayID string) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT id FROM tickets WHERE display_id = $1 AND project_id = $2`,
		displayID, projectID,
	).Scan(&id)
	return id, err
}

// ticketWhere builds the WHERE clause for a filter, with its arguments. The
// list, the count and the summary all use it, so a filter selects the same
// tickets everywhere. Deleted tickets are never selected.
func ticketWhere(projectID uuid.UUID, filter models.TicketFilter) (string, []any) {
	where := []string{"project_id = $1", "deleted_at IS NULL"}
	args := []any{projectID}

	// arg records a value and returns its placeholder.
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	in := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		placeholders := make([]string, len(values))
		for i, v := range values {
			placeholders[i] = arg(v)
		}
		where = append(where, fmt.Sprintf("%s IN (%s)", column, strings.Join(placeholders, ",")))
	}
	bound := func(column, op string, t *time.Time) {
		if t != nil {
			where = append(where, fmt.Sprintf("%s %s %s", column, op, arg(*t)))
		}
	}

	in("status", toStrings(filter.Status))
	in("ticket_type", toStrings(filter.TicketType))
	in("priority", toStrings(filter.Priority))
	if filter.SpecID != nil {
		where = append(where, "spec_id = "+arg(*filter.SpecID))
	}
	if filter.SubProjectID != nil {
		where = append(where, "sub_project_id = "+arg(*filter.SubProjectID))
	}
	if filter.AssignedTo != nil {
		// An agent is found by its own name, whoever it worked for.
		name := arg(*filter.AssignedTo)
		where = append(where, "(assigned_to = "+name+" OR (assigned_to_id IS NOT NULL AND starts_with(assigned_to, "+name+" || ' for ')))")
	}
	if len(filter.Labels) > 0 {
		// labels is a JSONB array; @> holds when it contains every label asked for.
		labels, _ := json.Marshal(filter.Labels)
		where = append(where, fmt.Sprintf("labels @> %s::jsonb", arg(string(labels))))
	}
	if filter.Search != "" {
		p := arg("%" + filter.Search + "%")
		where = append(where, fmt.Sprintf("(title ILIKE %s OR display_id ILIKE %s OR description ILIKE %s)", p, p, p))
	}
	if filter.Query != "" {
		where = append(where, ticketSearchMatch(arg(filter.Query)))
	}
	bound("created_at", ">=", filter.CreatedAfter)
	bound("created_at", "<", filter.CreatedBefore)
	bound("closed_at", ">=", filter.ClosedAfter)
	bound("closed_at", "<", filter.ClosedBefore)
	bound("updated_at", ">=", filter.UpdatedAfter)
	// The stage is not a column: it is derived per ticket, here in SQL.
	in(ticketStageSQL, toStrings(filter.Stage))

	// A ticket is in a lane when any of the lane's waves holds it, and in a
	// wave when that wave holds it, whatever the wave's status.
	const inWave = `EXISTS (SELECT 1 FROM wave_tickets wt
		JOIN waves w ON w.id = wt.wave_id JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		WHERE wt.ticket_id = tickets.id AND l.project_id = $1 AND %s)`
	if ref := filter.Lane; ref != nil {
		if ref.ID != nil {
			where = append(where, fmt.Sprintf(inWave, "l.id = "+arg(*ref.ID)))
		} else {
			where = append(where, fmt.Sprintf(inWave, fmt.Sprintf("p.code = %s AND l.number = %s", arg(ref.Code), arg(ref.Number))))
		}
	}
	if ref := filter.Wave; ref != nil {
		if ref.ID != nil {
			where = append(where, fmt.Sprintf(inWave, "w.id = "+arg(*ref.ID)))
		} else {
			where = append(where, fmt.Sprintf(inWave, fmt.Sprintf("p.code = %s AND l.number = %s AND w.seq = %s",
				arg(ref.Code), arg(ref.LaneNumber), arg(ref.Seq))))
		}
	}

	return strings.Join(where, " AND "), args
}

func toStrings[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// Count returns how many tickets the filter selects.
func (r *TicketRepo) Count(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter) (int, error) {
	whereClause, args := ticketWhere(projectID, filter)
	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM tickets WHERE `+whereClause, args...).Scan(&total)
	return total, err
}

// Summary counts the tickets the filter selects by status, by label, by lane
// and by wave, in one statement so every grouping describes the same set of
// tickets.
func (r *TicketRepo) Summary(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter) (*models.TicketSummary, error) {
	whereClause, args := ticketWhere(projectID, filter)
	// A ticket created without labels can hold a JSON null rather than an
	// empty array, which jsonb_array_elements_text refuses, hence the CASE.
	rows, err := r.pool.Query(ctx, `
		WITH selected AS (SELECT id, status, labels FROM tickets WHERE `+whereClause+`)
		SELECT 'status', status::text, COUNT(*) FROM selected GROUP BY status
		UNION ALL
		SELECT 'label', label, COUNT(DISTINCT id)
		  FROM selected,
		       jsonb_array_elements_text(CASE WHEN jsonb_typeof(labels) = 'array' THEN labels ELSE '[]'::jsonb END) AS label
		 GROUP BY label
		UNION ALL
		SELECT 'wave', COALESCE(p.code, '') || '-L' || l.number || '-W' || w.seq, COUNT(*)
		  FROM selected s JOIN wave_tickets wt ON wt.ticket_id = s.id
		  JOIN waves w ON w.id = wt.wave_id JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		 GROUP BY p.code, l.number, w.seq
		UNION ALL
		SELECT 'lane', COALESCE(p.code, '') || '-L' || l.number, COUNT(DISTINCT s.id)
		  FROM selected s JOIN wave_tickets wt ON wt.ticket_id = s.id
		  JOIN waves w ON w.id = wt.wave_id JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		 GROUP BY p.code, l.number`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	summary := &models.TicketSummary{
		ByStatus: map[models.TicketStatus]int{},
		ByLabel:  map[string]int{},
		ByLane:   map[string]int{},
		ByWave:   map[string]int{},
	}
	for _, status := range models.TicketStatuses {
		summary.ByStatus[status] = 0
	}
	for rows.Next() {
		var group, key string
		var count int
		if err := rows.Scan(&group, &key, &count); err != nil {
			return nil, err
		}
		switch group {
		case "status":
			summary.ByStatus[models.TicketStatus(key)] = count
			summary.Total += count
		case "label":
			summary.ByLabel[key] = count
		case "lane":
			summary.ByLane[key] = count
		case "wave":
			summary.ByWave[key] = count
		}
	}
	return summary, rows.Err()
}

func (r *TicketRepo) List(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter, params models.PaginationParams) ([]models.Ticket, int, error) {
	total, err := r.Count(ctx, projectID, filter)
	if err != nil {
		return nil, 0, err
	}
	whereClause, args := ticketWhere(projectID, filter)

	orderBy := "created_at"
	nullable, known := models.TicketSortColumns[filter.Sort]
	if known {
		orderBy = filter.Sort
	}
	order := "DESC"
	if filter.Order == "asc" {
		order = "ASC"
	}
	if nullable {
		// A ticket with no value, such as an open one sorted by closed_at,
		// sorts after the tickets that have one, in either direction.
		order += " NULLS LAST"
	}
	if filter.Sort == models.TicketSortMatch && filter.Query != "" {
		args = append(args, filter.Query)
		p := fmt.Sprintf("$%d", len(args))
		// The words in a title count for more than the same words in a
		// description, which the score alone does not say.
		orderBy, order = `GREATEST(word_similarity(`+p+`, title), `+ticketSearchScore(p)+`)`, "DESC, created_at DESC"
	}

	// id breaks ties, so pages do not overlap when the sort column repeats.
	limit, offset := len(args)+1, len(args)+2
	args = append(args, params.PerPage, params.Offset())
	query := fmt.Sprintf(`SELECT %s FROM tickets WHERE %s ORDER BY %s %s, id LIMIT $%d OFFSET $%d`,
		ticketColumns, whereClause, orderBy, order, limit, offset)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	tickets, err := scanTicketRows(rows)
	if err != nil {
		return nil, 0, err
	}
	if err := r.fillStagesOf(ctx, tickets); err != nil {
		return nil, 0, err
	}

	return tickets, total, nil
}

// ticketSearchMatch is the condition that decides whether a ticket matches a
// free-text query held in the given placeholder: trigram similarity on the
// title, word similarity on the description, a substring of the title, or the
// start of the display id. GET /tickets/search and the q filter both use it.
// Built by concatenation (not Sprintf) because it contains literal % operators.
func ticketSearchMatch(p string) string {
	return `(title % ` + p + `
		OR ` + p + ` <% description
		OR title ILIKE '%' || ` + p + ` || '%'
		OR display_id ILIKE ` + p + ` || '%')`
}

// ticketSearchScore is how well a ticket matches the free-text query held in
// the given placeholder, from 0 to 1.
func ticketSearchScore(p string) string {
	return `GREATEST(
		similarity(title, ` + p + `),
		word_similarity(` + p + `, description) * 0.85,
		CASE
			WHEN display_id IS NOT NULL AND upper(display_id) = upper(` + p + `) THEN 1.0
			WHEN title ILIKE '%' || ` + p + ` || '%' THEN 0.5
			ELSE 0.0
		END
	)`
}

// ticketSearchQuery ranks tickets by trigram similarity against the query.
// Built by concatenation (not Sprintf) because it contains literal % operators.
var ticketSearchQuery = `SELECT ` + ticketColumns + `,
	` + ticketSearchScore("$2") + ` AS score
	FROM tickets
	WHERE project_id = $1
	  AND deleted_at IS NULL
	  AND ` + ticketSearchMatch("$2") + `
	ORDER BY score DESC, created_at DESC
	LIMIT $3`

// Search returns tickets similar to the free-text query, ranked by score.
func (r *TicketRepo) Search(ctx context.Context, projectID uuid.UUID, query string, limit int) ([]models.TicketSearchResult, error) {
	rows, err := r.pool.Query(ctx, ticketSearchQuery, projectID, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []models.TicketSearchResult
	for rows.Next() {
		var acJSON, labelsJSON, costJSON, criteriaJSON []byte
		var effort *string
		var displayID *string
		var branch, prURL, targetBranch, repository *string
		var assignedTo, agentProvider, agentNotes *string
		var reviewer, reviewNotes *string
		var idempotencyKey *string
		var completionSummary, commitSHA, verification, closedBy, deletedBy *string
		res := models.TicketSearchResult{}
		t := &res.Ticket
		if err := rows.Scan(
			&t.ID, &displayID, &t.ProjectID, &t.SubProjectID, &t.SpecID, &t.ParentID,
			&t.Title, &t.Description, &acJSON, &t.TicketType, &t.Priority, &effort, &labelsJSON,
			&branch, &prURL, &targetBranch, &repository,
			&t.Status, &assignedTo, &agentProvider, &t.StartedAt, &t.CompletedAt, &agentNotes, &t.Attempts, &costJSON,
			&criteriaJSON, &reviewer, &reviewNotes,
			&t.CreatedAt, &t.UpdatedAt, &idempotencyKey, &completionSummary, &commitSHA, &verification,
			&t.ClosedAt, &closedBy, &t.DeletedAt, &deletedBy, &t.Evidence,
			&res.Score,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(acJSON, &t.AcceptanceCriteria)
		_ = json.Unmarshal(labelsJSON, &t.Labels)
		_ = json.Unmarshal(criteriaJSON, &t.CriteriaResults)
		if len(costJSON) > 0 && string(costJSON) != "null" {
			t.Cost = &models.AgentCost{}
			_ = json.Unmarshal(costJSON, t.Cost)
		}
		if effort != nil {
			t.Effort = models.Effort(*effort)
		}
		if branch != nil {
			t.Branch = *branch
		}
		if prURL != nil {
			t.PullRequestURL = *prURL
		}
		if targetBranch != nil {
			t.TargetBranch = *targetBranch
		}
		if repository != nil {
			t.Repository = *repository
		}
		if assignedTo != nil {
			t.AssignedTo = *assignedTo
		}
		if agentProvider != nil {
			t.AgentProvider = *agentProvider
		}
		if agentNotes != nil {
			t.AgentNotes = *agentNotes
		}
		if reviewer != nil {
			t.Reviewer = *reviewer
		}
		if reviewNotes != nil {
			t.ReviewNotes = *reviewNotes
		}
		if displayID != nil {
			t.DisplayID = *displayID
		}
		if idempotencyKey != nil {
			t.IdempotencyKey = *idempotencyKey
		}
		if completionSummary != nil {
			t.CompletionSummary = *completionSummary
		}
		if commitSHA != nil {
			t.CommitSHA = *commitSHA
		}
		if verification != nil {
			t.Verification = *verification
		}
		if closedBy != nil {
			t.ClosedBy = *closedBy
		}
		if deletedBy != nil {
			t.DeletedBy = *deletedBy
		}
		results = append(results, res)
	}
	return results, rows.Err()
}

// Update changes the fields the request has. The row is locked while the
// ticket is read and written back, so changes that arrive together are all
// kept. check is given the ticket as it then is, without its relations and
// stage, and an error from it refuses the change.
func (r *TicketRepo) Update(ctx context.Context, projectID, ticketID uuid.UUID, req models.UpdateTicketRequest,
	check func(context.Context, *models.Ticket) error) (*models.Ticket, error) {
	err := (&Transactor{db: r.pool}).InTx(ctx, func(ctx context.Context) error {
		t, err := scanTicket(r.pool.QueryRow(ctx,
			`SELECT `+ticketColumns+` FROM tickets WHERE id = $1 AND project_id = $2 FOR NO KEY UPDATE`, ticketID, projectID))
		if err != nil {
			return err
		}
		if err := check(ctx, t); err != nil {
			return err
		}
		return r.update(ctx, t, req)
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, ticketID)
}

func (r *TicketRepo) update(ctx context.Context, t *models.Ticket, req models.UpdateTicketRequest) error {
	if req.SubProjectID != nil {
		t.SubProjectID = req.SubProjectID
	} else if req.DetachSubProject {
		t.SubProjectID = nil
	}
	if req.SpecID != nil {
		t.SpecID = req.SpecID
	} else if req.DetachSpec {
		t.SpecID = nil
	}
	if req.Title != nil {
		t.Title = *req.Title
	}
	if req.Description != nil {
		t.Description = *req.Description
	}
	if req.AcceptanceCriteria != nil {
		t.AcceptanceCriteria = req.AcceptanceCriteria
	}
	if req.TicketType != nil {
		t.TicketType = *req.TicketType
	}
	if req.Priority != nil {
		t.Priority = *req.Priority
	}
	if req.Effort != nil {
		t.Effort = *req.Effort
	}
	if req.Labels != nil {
		t.Labels = req.Labels
	}
	if req.TargetBranch != nil {
		t.TargetBranch = *req.TargetBranch
	}
	if req.Repository != nil {
		t.Repository = *req.Repository
	}
	if req.Reviewer != nil {
		t.Reviewer = *req.Reviewer
	}
	if req.ReviewNotes != nil {
		t.ReviewNotes = *req.ReviewNotes
	}

	acJSON, _ := json.Marshal(t.AcceptanceCriteria)
	labelsJSON, _ := json.Marshal(t.Labels)
	var effortPtr *string
	if t.Effort != "" {
		s := string(t.Effort)
		effortPtr = &s
	}

	_, err := r.pool.Exec(ctx,
		`UPDATE tickets SET sub_project_id=$1, title=$2, description=$3, acceptance_criteria=$4,
		 ticket_type=$5, priority=$6, effort=$7, labels=$8, target_branch=$9, repository=$10,
		 reviewer=$11, review_notes=$12, spec_id=$15
		 WHERE id=$13 AND project_id=$14`,
		t.SubProjectID, t.Title, t.Description, acJSON,
		string(t.TicketType), string(t.Priority), effortPtr, labelsJSON, t.TargetBranch, t.Repository,
		t.Reviewer, t.ReviewNotes,
		t.ID, t.ProjectID, t.SpecID,
	)
	return err
}

// UpdateStatus moves a ticket from one status to another. The status it is
// expected to be in is part of the UPDATE, so a ticket that changed, or was
// deleted, since the caller read it is left alone; the result says whether
// this call moved it.
//
// Entering a closed status (done or cancelled) stamps closed_at and closed_by.
// No other statement writes those columns, so later edits cannot change them.
func (r *TicketRepo) UpdateStatus(ctx context.Context, projectID, ticketID uuid.UUID, from, to models.TicketStatus, closedBy string) (bool, error) {
	query := `UPDATE tickets SET status=$1 WHERE id=$2 AND project_id=$3 AND status=$4 AND deleted_at IS NULL`
	args := []any{string(to), ticketID, projectID, string(from)}
	if to.IsClosed() {
		query = `UPDATE tickets SET status=$1, closed_at=NOW(), closed_by=NULLIF($5, ''), closed_by_id=$6
			 WHERE id=$2 AND project_id=$3 AND status=$4 AND deleted_at IS NULL`
		args = append(args, closedBy, models.PersonID(ctx))
	}
	tag, err := r.pool.Exec(ctx, query, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Reopen returns a closed ticket to ready and reports whether this call did
// it. The status it is expected to be in is part of the UPDATE, as in
// UpdateStatus. It clears what said the ticket was closed and who held it:
// closed_at, closed_by, completed_at and the assignment. It is the only
// statement that clears closed_at and closed_by. The evidence, the criteria
// results, the cost, the notes and the attempt count are kept.
func (r *TicketRepo) Reopen(ctx context.Context, projectID, ticketID uuid.UUID, from models.TicketStatus) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE tickets SET status='ready', closed_at=NULL, closed_by=NULL, closed_by_id=NULL, completed_at=NULL,
			assigned_to=NULL, assigned_to_id=NULL, agent_provider=NULL
		 WHERE id=$1 AND project_id=$2 AND status=$3 AND status IN ('done', 'cancelled') AND deleted_at IS NULL`,
		ticketID, projectID, string(from),
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Claim moves a claimable ticket to in_progress for the given agent. The
// expected status is part of the UPDATE, so of several simultaneous claims
// exactly one changes the row. It reports whether this call was that one.
func (r *TicketRepo) Claim(ctx context.Context, projectID, ticketID uuid.UUID, assignedTo, agentProvider string) (bool, error) {
	now := time.Now()
	tag, err := r.pool.Exec(ctx,
		`UPDATE tickets SET status='in_progress', assigned_to=$1, assigned_to_id=$6, agent_provider=$2, started_at=$3, attempts=attempts+1
		 WHERE id=$4 AND project_id=$5 AND status IN ('ready', 'assigned', 'changes_requested') AND deleted_at IS NULL`,
		assignedTo, agentProvider, now, ticketID, projectID, models.PersonID(ctx),
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Complete moves a ticket in progress to in_review with its evidence. It
// reports false, changing nothing, when the ticket is not in progress.
func (r *TicketRepo) Complete(ctx context.Context, projectID, ticketID uuid.UUID, req models.CompleteTicketRequest) (bool, error) {
	now := time.Now()
	tag, err := r.pool.Exec(ctx,
		`UPDATE tickets SET status='in_review', completed_at=$1, completion_summary=$2,
			commit_sha=$3, verification=$4, branch=$5, pull_request_url=$6, evidence=$9
		 WHERE id=$7 AND project_id=$8 AND status='in_progress' AND deleted_at IS NULL`,
		now, req.Summary, req.CommitSHA, req.Verification, req.Branch, req.PullRequestURL, ticketID, projectID, evidenceItems(req.Evidence),
	)
	return tag.RowsAffected() == 1, err
}

// UpdateEvidence replaces the completion evidence of a ticket in review with
// the fields of req that are set; an empty field keeps the stored value. It
// reports false, changing nothing, when the ticket is not in review.
func (r *TicketRepo) UpdateEvidence(ctx context.Context, projectID, ticketID uuid.UUID, req models.CompleteTicketRequest) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE tickets SET
			completion_summary = COALESCE(NULLIF($1, ''), completion_summary),
			commit_sha         = COALESCE(NULLIF($2, ''), commit_sha),
			verification       = COALESCE(NULLIF($3, ''), verification),
			branch             = COALESCE(NULLIF($4, ''), branch),
			pull_request_url   = COALESCE(NULLIF($5, ''), pull_request_url),
			evidence           = CASE WHEN $8::jsonb = '[]' THEN evidence ELSE $8::jsonb END
		 WHERE id=$6 AND project_id=$7 AND status='in_review' AND deleted_at IS NULL`,
		req.Summary, req.CommitSHA, req.Verification, req.Branch, req.PullRequestURL, ticketID, projectID, evidenceItems(req.Evidence),
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// evidenceItems is a list of evidence as it is stored; none is an empty list.
func evidenceItems(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// Lock holds the ticket's row until the caller's transaction ends, so that
// what is read of the ticket stays true while it is changed. Other tickets
// can still be linked to it meanwhile, so two tickets that are changed at once
// and name each other do not wait on each other. It gives pgx.ErrNoRows when
// the project has no such ticket.
func (r *TicketRepo) Lock(ctx context.Context, projectID, ticketID uuid.UUID) error {
	var one int
	return r.pool.QueryRow(ctx,
		`SELECT 1 FROM tickets WHERE id = $1 AND project_id = $2 FOR NO KEY UPDATE`, ticketID, projectID).Scan(&one)
}

// UpdateCriterion stores the result of one criterion, in place of an earlier
// result of the same one. The row is locked while the list is read and
// written, so results that arrive together are all kept.
func (r *TicketRepo) UpdateCriterion(ctx context.Context, projectID, ticketID uuid.UUID, result models.CriterionResult) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var stored []byte
		if err := tx.QueryRow(ctx,
			`SELECT criteria_results FROM tickets WHERE id = $1 AND project_id = $2 FOR UPDATE`,
			ticketID, projectID).Scan(&stored); err != nil {
			return err
		}
		var results []models.CriterionResult
		if len(stored) > 0 {
			if err := json.Unmarshal(stored, &results); err != nil {
				return fmt.Errorf("stored criteria results: %w", err)
			}
		}
		at := slices.IndexFunc(results, func(r models.CriterionResult) bool { return r.CriterionID == result.CriterionID })
		if at < 0 {
			results = append(results, result)
		} else {
			results[at] = result
		}
		encoded, err := json.Marshal(results)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE tickets SET criteria_results = $1 WHERE id = $2 AND project_id = $3`, encoded, ticketID, projectID)
		return err
	})
}

func (r *TicketRepo) UpdateNotes(ctx context.Context, projectID, ticketID uuid.UUID, notes string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE tickets SET agent_notes=$1 WHERE id=$2 AND project_id=$3`,
		notes, ticketID, projectID,
	)
	return err
}

// openBlocker is the one rule for whether a ticket, joined as "blocker",
// still holds up the tickets that depend on it: it is not closed (done or
// cancelled) and it has not been deleted. Every check of a dependency uses it.
const openBlocker = `blocker.status NOT IN ('done', 'cancelled') AND blocker.deleted_at IS NULL`

// noOpenBlockersClause excludes tickets that depend on unfinished work.
const noOpenBlockersClause = `NOT EXISTS (
		SELECT 1 FROM ticket_dependencies d
		JOIN tickets blocker ON blocker.id = d.blocker_id
		WHERE d.blocked_id = tickets.id AND ` + openBlocker + `
	)`

// activeWaveJoin gives each ticket its place in the active wave that holds
// it: the lane's number, the wave's seq and the ticket's position. A ticket
// is in at most one wave that is not closed, so there is at most one row; a
// ticket in no active wave gets nulls.
const activeWaveJoin = `LEFT JOIN LATERAL (
		SELECT l.number AS lane_number, w.seq AS wave_seq, wt.position AS wave_position
		  FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id JOIN lanes l ON l.id = w.lane_id
		 WHERE wt.ticket_id = tickets.id AND w.status = 'active'
		 LIMIT 1
	) active_wave ON TRUE`

// readyOrder is the order ready tickets are offered in (R4): the tickets of
// an active wave first, by their position in it, then by priority, then by
// age. A project without lanes has no active wave, and its order is priority
// and age, as it was before lanes.
const readyOrder = `active_wave.lane_number NULLS LAST, active_wave.wave_seq, active_wave.wave_position,
		CASE priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 END,
		created_at ASC`

func (r *TicketRepo) GetNextReady(ctx context.Context, projectID uuid.UUID, ticketType *models.TicketType, priority *models.Priority) (*models.Ticket, error) {
	where := []string{"project_id = $1", "deleted_at IS NULL", "status = 'ready'", noOpenBlockersClause}
	args := []any{projectID}
	argIdx := 2

	if ticketType != nil {
		where = append(where, fmt.Sprintf("ticket_type = $%d", argIdx))
		args = append(args, string(*ticketType))
		argIdx++
	}
	if priority != nil {
		where = append(where, fmt.Sprintf("priority = $%d", argIdx))
		args = append(args, string(*priority))
		argIdx++
	}

	whereClause := strings.Join(where, " AND ")
	query := fmt.Sprintf(`SELECT %s FROM tickets %s WHERE %s ORDER BY %s LIMIT 1`,
		ticketColumns, activeWaveJoin, whereClause, readyOrder)

	row := r.pool.QueryRow(ctx, query, args...)
	t, err := scanTicket(row)
	if err != nil {
		return nil, err
	}
	return t, r.fillStages(ctx, t)
}

// LockNextReady returns the ticket GetNextReady would and holds its row until
// the caller's transaction ends. A ticket that another transaction holds is
// passed over. It gives pgx.ErrNoRows when there is none.
func (r *TicketRepo) LockNextReady(ctx context.Context, projectID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT id FROM tickets `+activeWaveJoin+`
		  WHERE project_id = $1 AND deleted_at IS NULL AND status = 'ready' AND `+noOpenBlockersClause+`
		  ORDER BY `+readyOrder+` LIMIT 1 FOR UPDATE OF tickets SKIP LOCKED`, projectID).Scan(&id)
	return id, err
}

func (r *TicketRepo) ListBySpec(ctx context.Context, projectID, specID uuid.UUID) ([]models.Ticket, error) {
	rows, err := r.pool.Query(ctx,
		fmt.Sprintf(`SELECT %s FROM tickets WHERE project_id = $1 AND spec_id = $2 AND deleted_at IS NULL ORDER BY created_at ASC`, ticketColumns),
		projectID, specID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets, err := scanTicketRows(rows)
	if err != nil {
		return nil, err
	}
	return tickets, r.fillStagesOf(ctx, tickets)
}

// Delete marks a ticket as deleted and reports whether this call did it. The
// row stays, with its display id, its log and its relations, so the number is
// never given out again and the ticket can still be read by id. Deleting a
// ticket that is already deleted changes nothing and reports false.
func (r *TicketRepo) Delete(ctx context.Context, projectID, ticketID uuid.UUID, deletedBy string) (bool, error) {
	ct, err := r.pool.Exec(ctx,
		`UPDATE tickets SET deleted_at = NOW(), deleted_by = NULLIF($3, ''), deleted_by_id = $4
		 WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL`,
		ticketID, projectID, deletedBy, models.PersonID(ctx),
	)
	if err != nil {
		return false, err
	}
	if ct.RowsAffected() == 1 {
		return true, nil
	}
	var exists bool
	if err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tickets WHERE id = $1 AND project_id = $2)`, ticketID, projectID,
	).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return false, pgx.ErrNoRows
	}
	return false, nil
}

// SpecDeleted reports whether the spec exists in the project and is deleted.
func (r *TicketRepo) SpecDeleted(ctx context.Context, projectID, specID uuid.UUID) (bool, error) {
	var deleted bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM specs WHERE id = $1 AND project_id = $2 AND deleted_at IS NOT NULL)`,
		specID, projectID,
	).Scan(&deleted)
	return deleted, err
}

// SpecRef is what a ticket needs to know about a spec it is filed under.
type SpecRef struct {
	Title     string
	DeletedAt *time.Time
}

// GetSpecRef returns the title and the delete marker of a spec of the
// project, or pgx.ErrNoRows when the project has no such spec.
func (r *TicketRepo) GetSpecRef(ctx context.Context, projectID, specID uuid.UUID) (*SpecRef, error) {
	ref := &SpecRef{}
	err := r.pool.QueryRow(ctx,
		`SELECT title, deleted_at FROM specs WHERE id = $1 AND project_id = $2`,
		specID, projectID,
	).Scan(&ref.Title, &ref.DeletedAt)
	if err != nil {
		return nil, err
	}
	return ref, nil
}

// Dependency management

// dependencyPathQuery reports whether $2 is reachable from $1 by following
// dependencies from blocker to blocked.
const dependencyPathQuery = `WITH RECURSIVE reach(id) AS (
		SELECT blocked_id FROM ticket_dependencies WHERE blocker_id = $1
		UNION
		SELECT d.blocked_id FROM ticket_dependencies d JOIN reach ON d.blocker_id = reach.id
	 )
	 SELECT EXISTS (SELECT 1 FROM reach WHERE id = $2)`

// DependencyPathExists reports whether toID is reachable from fromID by
// following dependencies from blocker to blocked: whether fromID blocks toID,
// directly or through other tickets. Every dependency counts, whatever the
// state of the tickets on the way.
func (r *TicketRepo) DependencyPathExists(ctx context.Context, fromID, toID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, dependencyPathQuery, fromID, toID).Scan(&exists)
	return exists, err
}

// DependencyChange is one dependency to add or remove, with the lines that
// record the change in the log of each ticket when it happens.
type DependencyChange struct {
	BlockerID, BlockedID   uuid.UUID
	BlockerLog, BlockedLog string
	Metadata               map[string]string
}

// DependencyCycleError reports that the change at Index was refused because
// its blocker already waits, directly or through other tickets, on the ticket
// it was to block.
type DependencyCycleError struct {
	Index int
}

func (e *DependencyCycleError) Error() string {
	return fmt.Sprintf("dependency %d would close a cycle", e.Index)
}

// logDependencyChange records a change in the log of both tickets.
func logDependencyChange(ctx context.Context, tx pgx.Tx, c DependencyChange) error {
	metadata, _ := json.Marshal(c.Metadata)
	const insert = `INSERT INTO execution_log (ticket_id, attempt, event_type, message, metadata, person_id)
		 VALUES ($1, (SELECT attempts FROM tickets WHERE id = $1), 'progress', $2, $3, $4)`
	if _, err := tx.Exec(ctx, insert, c.BlockerID, c.BlockerLog, metadata, models.PersonID(ctx)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, insert, c.BlockedID, c.BlockedLog, metadata, models.PersonID(ctx))
	return err
}

// lockDependencies makes the transactions that could close a cycle of
// dependencies in the project run one after another: each then sees what the
// ones before it added. A caller may hold the project's row or a ticket's row.
// So once it has this lock, a transaction waits for neither: it must have the
// project's row already if it needs it, and may still reference other tickets,
// which Lock allows.
func lockDependencies(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('hadron:dependencies:' || $1::text, 0))`, projectID.String())
	return err
}

// AddDependencies adds the dependencies in one transaction: all of them, with
// their log entries, or none. Each is checked for a cycle against the graph as
// the ones before it left it, and the first that would close one fails the
// whole call with a DependencyCycleError. A dependency that is already there
// is left alone and not logged.
func (r *TicketRepo) AddDependencies(ctx context.Context, projectID uuid.UUID, changes []DependencyChange) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockDependencies(ctx, tx, projectID); err != nil {
			return err
		}
		for i, c := range changes {
			var cycle bool
			if err := tx.QueryRow(ctx, dependencyPathQuery, c.BlockedID, c.BlockerID).Scan(&cycle); err != nil {
				return err
			}
			if cycle {
				return &DependencyCycleError{Index: i}
			}
			tag, err := tx.Exec(ctx,
				`INSERT INTO ticket_dependencies (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
				c.BlockerID, c.BlockedID,
			)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if err := logDependencyChange(ctx, tx, c); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// RemoveDependencies removes the dependencies in one transaction, with their
// log entries. One that is not there is passed over and not logged.
func (r *TicketRepo) RemoveDependencies(ctx context.Context, changes []DependencyChange) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		for _, c := range changes {
			tag, err := tx.Exec(ctx,
				`DELETE FROM ticket_dependencies WHERE blocker_id = $1 AND blocked_id = $2`,
				c.BlockerID, c.BlockedID,
			)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if err := logDependencyChange(ctx, tx, c); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// OpenBlocker identifies an unfinished ticket that blocks another.
type OpenBlocker struct {
	ID        uuid.UUID
	DisplayID string
	Status    string
}

// GetOpenBlockers returns the blockers of a ticket that are still open. A
// deleted blocker is not one of them.
func (r *TicketRepo) GetOpenBlockers(ctx context.Context, ticketID uuid.UUID) ([]OpenBlocker, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT blocker.id, COALESCE(blocker.display_id, ''), blocker.status
		 FROM ticket_dependencies d
		 JOIN tickets blocker ON blocker.id = d.blocker_id
		 WHERE d.blocked_id = $1 AND `+openBlocker+`
		 ORDER BY blocker.created_at, blocker.id`,
		ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var blockers []OpenBlocker
	for rows.Next() {
		var b OpenBlocker
		if err := rows.Scan(&b.ID, &b.DisplayID, &b.Status); err != nil {
			return nil, err
		}
		blockers = append(blockers, b)
	}
	return blockers, rows.Err()
}

// getDependencies returns a ticket's dependencies in both directions, each
// described from the ticket's side. A dependency on a deleted ticket is kept
// and marked as such.
func (r *TicketRepo) getDependencies(ctx context.Context, ticketID uuid.UUID) ([]models.TicketDependency, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT 'blocked_by' AS direction, blocker.id, COALESCE(blocker.display_id, ''), blocker.title, blocker.status,
			(`+openBlocker+`) AS blocking, blocker.deleted_at IS NOT NULL, blocker.created_at
		 FROM ticket_dependencies d JOIN tickets blocker ON blocker.id = d.blocker_id
		 WHERE d.blocked_id = $1
		 UNION ALL
		 SELECT 'blocks', other.id, COALESCE(other.display_id, ''), other.title, other.status,
			(`+openBlocker+`), other.deleted_at IS NOT NULL, other.created_at
		 FROM ticket_dependencies d
		 JOIN tickets blocker ON blocker.id = d.blocker_id
		 JOIN tickets other ON other.id = d.blocked_id
		 WHERE d.blocker_id = $1
		 ORDER BY 1, 8, 2`,
		ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deps []models.TicketDependency
	for rows.Next() {
		var d models.TicketDependency
		var createdAt time.Time
		if err := rows.Scan(&d.Direction, &d.TicketID, &d.DisplayID, &d.Title, &d.Status, &d.Blocking, &d.Deleted, &createdAt); err != nil {
			return nil, err
		}
		deps = append(deps, d)
	}
	return deps, rows.Err()
}

// Typed links (duplicates, supersedes, related)

// AddLink writes a link and reports whether it is new: false when the source
// already had it, which changes nothing.
func (r *TicketRepo) AddLink(ctx context.Context, sourceID, targetID uuid.UUID, linkType models.TicketLinkType) (bool, error) {
	ct, err := r.pool.Exec(ctx,
		`INSERT INTO ticket_links (source_id, target_id, link_type) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		sourceID, targetID, string(linkType),
	)
	return ct.RowsAffected() > 0, err
}

func (r *TicketRepo) RemoveLink(ctx context.Context, sourceID, targetID uuid.UUID, linkType models.TicketLinkType) error {
	ct, err := r.pool.Exec(ctx,
		`DELETE FROM ticket_links WHERE source_id = $1 AND target_id = $2 AND link_type = $3`,
		sourceID, targetID, string(linkType),
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// getLinks returns links in both directions from the ticket's perspective. A
// link to a deleted ticket is kept and marked as such.
func (r *TicketRepo) getLinks(ctx context.Context, ticketID uuid.UUID) ([]models.TicketLink, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT l.link_type, 'out' AS direction, t.id, COALESCE(t.display_id, ''), t.title, t.status, t.deleted_at IS NOT NULL
		 FROM ticket_links l JOIN tickets t ON t.id = l.target_id
		 WHERE l.source_id = $1
		 UNION ALL
		 SELECT l.link_type, 'in', t.id, COALESCE(t.display_id, ''), t.title, t.status, t.deleted_at IS NOT NULL
		 FROM ticket_links l JOIN tickets t ON t.id = l.source_id
		 WHERE l.target_id = $1
		 ORDER BY 1, 2`,
		ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var links []models.TicketLink
	for rows.Next() {
		var l models.TicketLink
		if err := rows.Scan(&l.Type, &l.Direction, &l.TicketID, &l.DisplayID, &l.Title, &l.Status, &l.Deleted); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

func (r *TicketRepo) getBlocks(ctx context.Context, ticketID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT blocked_id FROM ticket_dependencies WHERE blocker_id = $1`, ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (r *TicketRepo) getBlockedBy(ctx context.Context, ticketID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT blocker_id FROM ticket_dependencies WHERE blocked_id = $1`, ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

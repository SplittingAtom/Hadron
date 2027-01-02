package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// ErrDecisionKeyTaken reports that a current decision of the project already
// has the key. ErrDecisionSuperseded reports that the record to replace has
// been replaced already.
var (
	ErrDecisionKeyTaken   = errors.New("a current decision of the project already has this key")
	ErrDecisionSuperseded = errors.New("the decision has already been superseded")
)

// DecisionRepo stores decision records. Nothing here deletes or rewrites a
// record: an answer fills in an open one, once, and every other change is a
// new record. The exception is Reword.
type DecisionRepo struct {
	pool db
}

func NewDecisionRepo(pool *pgxpool.Pool) *DecisionRepo {
	return &DecisionRepo{pool: db{pool}}
}

// decisionSelect reads a decision with what it takes to show it: the display
// ids of its ticket, its lane and its benchmark, the title of its spec, and the record that
// replaced it.
const decisionSelect = `SELECT d.id, d.project_id, d.key, d.question, d.options,
		COALESCE(d.chosen, ''), COALESCE(d.note, ''), COALESCE(d.decided_by, ''), d.decided_at,
		d.asked_by, COALESCE(d.recorded_by, ''),
		d.ticket_id, COALESCE(t.display_id, ''), d.spec_id, COALESCE(sp.title, ''),
		CASE WHEN sp.id IS NULL THEN '' ELSE COALESCE(NULLIF(p.code, '') || '-', '') || 'S' || sp.number END,
		d.lane_id, CASE WHEN l.id IS NULL THEN '' ELSE COALESCE(p.code, '') || '-L' || l.number END,
		d.benchmark_id, CASE WHEN benchmarks.id IS NULL THEN '' ELSE ` + benchmarkRef + ` END, COALESCE(d.benchmark_environment, ''),
		d.benchmark_flag_id, d.benchmark_proposal, COALESCE(ft.display_id, ''),
		d.supersedes_id, n.id, d.superseded_at, d.created_at, d.updated_at
	 FROM decisions d
	 JOIN projects p ON p.id = d.project_id
	 LEFT JOIN tickets t ON t.id = d.ticket_id
	 LEFT JOIN specs sp ON sp.id = d.spec_id
	 LEFT JOIN lanes l ON l.id = d.lane_id
	 LEFT JOIN benchmarks ON benchmarks.id = d.benchmark_id
	 LEFT JOIN benchmark_flags f ON f.id = d.benchmark_flag_id
	 LEFT JOIN tickets ft ON ft.id = f.ticket_id
	 LEFT JOIN decisions n ON n.supersedes_id = d.id `

func scanDecision(row pgx.Row) (*models.Decision, error) {
	d := &models.Decision{}
	var options []byte
	err := row.Scan(&d.ID, &d.ProjectID, &d.Key, &d.Question, &options,
		&d.Chosen, &d.Note, &d.DecidedBy, &d.DecidedAt,
		&d.AskedBy, &d.RecordedBy,
		&d.TicketID, &d.TicketDisplayID, &d.SpecID, &d.SpecTitle, &d.SpecDisplayID,
		&d.LaneID, &d.LaneDisplayID,
		&d.BenchmarkID, &d.BenchmarkDisplayID, &d.BenchmarkEnvironment, &d.BenchmarkFlagID, &d.BenchmarkProposal, &d.BenchmarkTicket,
		&d.SupersedesID, &d.SupersededByID, &d.SupersededAt, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(options, &d.Options)
	if d.Options == nil {
		d.Options = []string{}
	}
	switch {
	case d.SupersededAt != nil:
		d.Status = models.DecisionStatusSuperseded
	case d.DecidedAt != nil:
		d.Status = models.DecisionStatusDecided
	default:
		d.Status = models.DecisionStatusOpen
	}
	return d, nil
}

func (r *DecisionRepo) query(ctx context.Context, sql string, args ...any) ([]models.Decision, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []models.Decision{}
	for rows.Next() {
		d, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// Create stores d, which carries an answer when d.DecidedAt is set. With
// d.SupersedesID it also marks that record superseded, in the same
// transaction; ErrDecisionSuperseded says another record got there first.
// ErrDecisionKeyTaken says another current record has the key.
//
// laneEntry, when not nil, is written to the lane log in the same
// transaction, naming the new record, and sets that lane's heartbeat: a
// decision about a lane and the lane's record of it are stored together or
// not at all.
func (r *DecisionRepo) Create(ctx context.Context, d *models.Decision, laneEntry *models.LaneLogEntry) (*models.Decision, error) {
	options, _ := json.Marshal(d.Options)
	if d.Options == nil {
		options = []byte("[]")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// A lane does not close over an open decision about it or its tickets.
	// The lanes this record bears on are locked first, so the record is
	// stored either before a lane's close reads its decisions or after the
	// close has committed.
	if d.LaneID != nil || d.TicketID != nil {
		if _, err := tx.Exec(ctx,
			`SELECT id FROM lanes
			  WHERE id = $1 OR id IN (
			        SELECT w.lane_id FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id
			         WHERE wt.ticket_id = $2 AND w.status <> 'cancelled')
			  ORDER BY id FOR NO KEY UPDATE`, d.LaneID, d.TicketID); err != nil {
			return nil, err
		}
	}

	if d.SupersedesID != nil {
		tag, err := tx.Exec(ctx,
			`UPDATE decisions SET superseded_at = NOW()
			 WHERE id = $1 AND project_id = $2 AND superseded_at IS NULL`,
			*d.SupersedesID, d.ProjectID)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, ErrDecisionSuperseded
		}
	}

	var id uuid.UUID
	who := models.PersonID(ctx)
	recorder, decider := answeredBy(ctx, d.DecidedBy, d.RecordedBy)
	err = tx.QueryRow(ctx,
		`INSERT INTO decisions (project_id, key, question, options, chosen, note, decided_by, decided_at,
		                        asked_by, recorded_by, ticket_id, spec_id, lane_id, supersedes_id,
		                        asked_by_id, recorded_by_id, decided_by_id,
		                        benchmark_id, benchmark_environment, benchmark_flag_id, benchmark_proposal)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
		         CASE WHEN $16 THEN (SELECT asked_by_id FROM decisions WHERE id = $14) ELSE $15::uuid END, $17, $18,
		         $19, $20, $21, $22)
		 RETURNING id`,
		d.ProjectID, d.Key, d.Question, options, nullable(d.Chosen), nullable(d.Note), nullable(d.DecidedBy), d.DecidedAt,
		d.AskedBy, nullable(d.RecordedBy), d.TicketID, d.SpecID, d.LaneID, d.SupersedesID, who, d.KeepsAsker, recorder, decider,
		d.BenchmarkID, nullable(d.BenchmarkEnvironment), d.BenchmarkFlagID, d.BenchmarkProposal,
	).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "idx_decisions_supersedes" {
				return nil, ErrDecisionSuperseded
			}
			return nil, ErrDecisionKeyTaken
		}
		return nil, err
	}
	if err := logDecisionTx(ctx, tx, id, laneEntry); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.GetByID(ctx, d.ProjectID, id)
}

// answeredBy is the ids that go with an answer's names. Who decided is known by
// id only when they recorded it themselves; otherwise it is a name somebody gave.
func answeredBy(ctx context.Context, decidedBy, recordedBy string) (recorder, decider *uuid.UUID) {
	if recordedBy != "" {
		recorder = models.PersonID(ctx)
	}
	if decidedBy == recordedBy {
		decider = recorder
	}
	return recorder, decider
}

func nullable[S ~string](s S) *string {
	if s == "" {
		return nil
	}
	text := string(s)
	return &text
}

// logDecisionTx writes a lane log entry about the decision with the given id
// and sets the lane's heartbeat. A nil entry writes nothing.
func logDecisionTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, entry *models.LaneLogEntry) error {
	if entry == nil {
		return nil
	}
	entry.DecisionID = &id
	if err := appendLaneLogTx(ctx, tx, entry); err != nil {
		return err
	}
	return touchLaneTx(ctx, tx, entry.LaneID)
}

// Answer fills in the answer of an open, current decision. It reports false,
// and changes nothing, when the record is answered or superseded already, so
// two answers sent at once cannot both land. laneEntry is as for Create, and
// is written only when the answer is.
func (r *DecisionRepo) Answer(ctx context.Context, projectID, id uuid.UUID, chosen, note, decidedBy string, decidedAt time.Time, recordedBy string, laneEntry *models.LaneLogEntry) (bool, error) {
	answered := false
	recorder, decider := answeredBy(ctx, decidedBy, recordedBy)
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// The lane before the decision: the order Create takes them in.
		if laneEntry != nil {
			if err := lockLanesTx(ctx, tx, []uuid.UUID{laneEntry.LaneID}); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx,
			`UPDATE decisions
			 SET chosen = $3, note = $4, decided_by = $5, decided_at = $6, recorded_by = $7,
			     recorded_by_id = $8, decided_by_id = $9
			 WHERE id = $1 AND project_id = $2 AND chosen IS NULL AND superseded_at IS NULL`,
			id, projectID, chosen, nullable(note), decidedBy, decidedAt, recordedBy, recorder, decider)
		if err != nil {
			return err
		}
		if answered = tag.RowsAffected() == 1; !answered {
			return nil
		}
		return logDecisionTx(ctx, tx, id, laneEntry)
	})
	if err != nil {
		return false, err
	}
	return answered, nil
}

// Reword replaces the question and options of an open decision that Hadron asks
// about a flag, for later results. Nothing else rewrites a question.
func (r *DecisionRepo) Reword(ctx context.Context, id uuid.UUID, question string, options []string) error {
	encoded, _ := json.Marshal(options)
	_, err := r.pool.Exec(ctx,
		`UPDATE decisions SET question = $2, options = $3
		  WHERE id = $1 AND benchmark_flag_id IS NOT NULL AND chosen IS NULL AND superseded_at IS NULL AND (question, options) IS DISTINCT FROM ($2, $3::jsonb)`,
		id, question, encoded)
	return err
}

// Offer replaces the options of a flag's current decision, answered or not: they
// name the newest result, and the answer can be changed.
func (r *DecisionRepo) Offer(ctx context.Context, flagID uuid.UUID, options []string) error {
	encoded, _ := json.Marshal(options)
	_, err := r.pool.Exec(ctx, `UPDATE decisions SET options = $2 WHERE benchmark_flag_id = $1 AND superseded_at IS NULL AND options IS DISTINCT FROM $2::jsonb`, flagID, encoded)
	return err
}

// GetByID returns one decision of the project, superseded or not, or
// pgx.ErrNoRows.
func (r *DecisionRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.Decision, error) {
	return scanDecision(r.pool.QueryRow(ctx, decisionSelect+`WHERE d.id = $1 AND d.project_id = $2`, id, projectID))
}

// GetCurrentByKey returns the project's current record of a key, whatever
// the case it is written in, or pgx.ErrNoRows.
func (r *DecisionRepo) GetCurrentByKey(ctx context.Context, projectID uuid.UUID, key string) (*models.Decision, error) {
	return scanDecision(r.pool.QueryRow(ctx,
		decisionSelect+`WHERE d.project_id = $1 AND lower(d.key) = lower($2) AND d.superseded_at IS NULL`,
		projectID, key))
}

// History returns the records a decision replaced, the most recent first:
// the one it superseded, the one that one superseded, and so on.
func (r *DecisionRepo) History(ctx context.Context, projectID, id uuid.UUID) ([]models.Decision, error) {
	return r.query(ctx,
		`WITH RECURSIVE chain(id, supersedes_id, depth) AS (
			SELECT o.id, o.supersedes_id, 1 FROM decisions o
			 WHERE o.id = (SELECT supersedes_id FROM decisions WHERE id = $1 AND project_id = $2)
			UNION ALL
			SELECT o.id, o.supersedes_id, chain.depth + 1 FROM decisions o JOIN chain ON o.id = chain.supersedes_id
		 ) `+decisionSelect+`JOIN chain ON chain.id = d.id
		 WHERE d.project_id = $2
		 ORDER BY chain.depth`,
		id, projectID)
}

func decisionWhere(projectID uuid.UUID, filter models.DecisionFilter) (string, []any) {
	where := []string{"d.project_id = $1"}
	args := []any{projectID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	switch {
	case filter.Status == nil:
		where = append(where, "d.superseded_at IS NULL")
	case *filter.Status == models.DecisionStatusSuperseded:
		where = append(where, "d.superseded_at IS NOT NULL")
	case *filter.Status == models.DecisionStatusDecided:
		where = append(where, "d.superseded_at IS NULL AND d.chosen IS NOT NULL")
	default:
		where = append(where, "d.superseded_at IS NULL AND d.chosen IS NULL")
	}
	if filter.Key != "" {
		where = append(where, "lower(d.key) = lower("+arg(filter.Key)+")")
	}
	if filter.TicketID != nil {
		where = append(where, "d.ticket_id = "+arg(*filter.TicketID))
	}
	if filter.SpecID != nil {
		where = append(where, "d.spec_id = "+arg(*filter.SpecID))
	}
	if filter.LaneID != nil {
		where = append(where, "d.lane_id = "+arg(*filter.LaneID))
	}
	if filter.BenchmarkID != nil {
		where = append(where, "d.benchmark_id = "+arg(*filter.BenchmarkID))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		// The text is matched as written: % and _ are not wildcards.
		p := arg("%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%")
		where = append(where, fmt.Sprintf(
			"(d.key ILIKE %s OR d.question ILIKE %s OR d.chosen ILIKE %s OR d.note ILIKE %s OR d.options::text ILIKE %s)",
			p, p, p, p, p))
	}
	if len(filter.Words) > 0 {
		where = append(where, hasWords(arg(wordPatterns(filter.Words)), "d.key", "d.question", "d.chosen", "d.note", "d.options::text"))
	}
	return "WHERE " + strings.Join(where, " AND "), args
}

// List returns the decisions a filter selects, newest first, and how many
// there are in all.
func (r *DecisionRepo) List(ctx context.Context, projectID uuid.UUID, filter models.DecisionFilter, params models.PaginationParams) ([]models.Decision, int, error) {
	where, args := decisionWhere(projectID, filter)

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM decisions d `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, params.PerPage, params.Offset())
	items, err := r.query(ctx,
		decisionSelect+where+fmt.Sprintf(` ORDER BY d.created_at DESC, d.id LIMIT $%d OFFSET $%d`, len(args)-1, len(args)),
		args...)
	return items, total, err
}

// ListOpen returns every open question of the project, oldest first: the
// current records nobody has answered.
func (r *DecisionRepo) ListOpen(ctx context.Context, projectID uuid.UUID) ([]models.Decision, error) {
	return r.query(ctx,
		decisionSelect+`WHERE d.project_id = $1 AND d.superseded_at IS NULL AND d.chosen IS NULL
		 ORDER BY d.created_at, d.id`,
		projectID)
}

// ListDecidedSince returns the project's current decisions whose answer was
// recorded after since, newest first. It goes by when the answer was
// recorded (updated_at), not by decided_at, which can be an earlier time the
// owner decided at. Ignite shows the ones that bear on an active lane.
func (r *DecisionRepo) ListDecidedSince(ctx context.Context, projectID uuid.UUID, since time.Time) ([]models.Decision, error) {
	return r.query(ctx,
		decisionSelect+`WHERE d.project_id = $1 AND d.superseded_at IS NULL AND d.chosen IS NOT NULL AND d.updated_at > $2
		 ORDER BY d.updated_at DESC, d.id`,
		projectID, since)
}

// CountOpen is how many open questions the project has.
func (r *DecisionRepo) CountOpen(ctx context.Context, projectID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM decisions WHERE project_id = $1 AND superseded_at IS NULL AND chosen IS NULL`,
		projectID).Scan(&n)
	return n, err
}

// ListForTicket returns the current decisions, open and decided, that bear on
// a ticket, oldest first: the ones about the ticket itself, about its spec,
// and about a lane that has the ticket in one of its waves. A cancelled wave
// does not count: the ticket was planned there and not worked there.
func (r *DecisionRepo) ListForTicket(ctx context.Context, projectID, ticketID uuid.UUID) ([]models.Decision, error) {
	return r.query(ctx,
		decisionSelect+`WHERE d.project_id = $1 AND d.superseded_at IS NULL AND (
			d.ticket_id = $2
			OR d.spec_id = (SELECT spec_id FROM tickets WHERE id = $2 AND project_id = $1)
			OR d.lane_id IN (SELECT w.lane_id FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id
			                  WHERE wt.ticket_id = $2 AND w.status <> 'cancelled')
		 )
		 ORDER BY d.created_at, d.id`,
		projectID, ticketID)
}

// LaneID finds a lane of the project by its UUID or its display id
// (<CODE>-L<n>, in any case), or returns pgx.ErrNoRows.
func (r *DecisionRepo) LaneID(ctx context.Context, projectID uuid.UUID, ref string) (uuid.UUID, error) {
	var id uuid.UUID
	if parsed, err := uuid.Parse(ref); err == nil {
		err = r.pool.QueryRow(ctx, `SELECT id FROM lanes WHERE id = $1 AND project_id = $2`, parsed, projectID).Scan(&id)
		return id, err
	}
	err := r.pool.QueryRow(ctx,
		`SELECT l.id FROM lanes l JOIN projects p ON p.id = l.project_id
		 WHERE l.project_id = $1 AND upper(p.code || '-L' || l.number) = upper($2)`,
		projectID, ref).Scan(&id)
	return id, err
}

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// ErrProjectCodeRequired is returned when a lane is created in a project that
// has no code. Lane and wave display ids are built from the code.
var ErrProjectCodeRequired = errors.New("the project has no code, and lane display ids are built from it")

// ErrTicketInOpenWave is returned when a ticket is added to a wave while it is
// in another wave that is neither closed nor cancelled.
var ErrTicketInOpenWave = errors.New("the ticket is already in a wave that is not closed")

// ErrTicketAlreadyInWave is returned when a ticket is added to a wave it is
// already in.
var ErrTicketAlreadyInWave = errors.New("the ticket is already in this wave")

// LaneRepo reads and writes lanes.
type LaneRepo struct {
	pool *pgxpool.Pool
}

func NewLaneRepo(pool *pgxpool.Pool) *LaneRepo {
	return &LaneRepo{pool: pool}
}

// laneSelect reads a lane with its project's code, which its display id is
// built from.
const laneSelect = `SELECT l.id, l.project_id, l.number, COALESCE(p.code, ''), l.name, l.goal, l.spec_id,
		l.status, l.agent_cap, l.next, l.next_updated_at, l.coordinator, l.last_heartbeat_at,
		l.requires_gate_id, l.started_at, l.closed_at, l.created_at, l.updated_at
	FROM lanes l JOIN projects p ON p.id = l.project_id `

func scanLane(row pgx.Row) (*models.Lane, error) {
	l := &models.Lane{}
	var code string
	if err := row.Scan(&l.ID, &l.ProjectID, &l.Number, &code, &l.Name, &l.Goal, &l.SpecID,
		&l.Status, &l.AgentCap, &l.Next, &l.NextUpdatedAt, &l.Coordinator, &l.LastHeartbeatAt,
		&l.RequiresGateID, &l.StartedAt, &l.ClosedAt, &l.CreatedAt, &l.UpdatedAt); err != nil {
		return nil, err
	}
	l.DisplayID = models.LaneDisplayID(code, l.Number)
	return l, nil
}

// Create stores a new lane and gives it the project's next lane number. It
// reads name, goal, spec, status, agent cap, coordinator and the required
// gate from l, and fills in the rest. An empty status is planned and an agent
// cap of zero is the default cap.
//
// The number comes from the project's lane counter, incremented in the same
// transaction as the insert: the update locks the project's row, so two lanes
// created at once get different numbers and a failed insert gives its number
// back.
func (r *LaneRepo) Create(ctx context.Context, projectID uuid.UUID, l *models.Lane) error {
	status := l.Status
	if status == "" {
		status = models.LaneStatusPlanned
	}
	agentCap := l.AgentCap
	if agentCap == 0 {
		agentCap = models.DefaultAgentCap
	}

	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var number int
		var code *string
		if err := tx.QueryRow(ctx,
			`UPDATE projects SET lane_seq = lane_seq + 1 WHERE id = $1 RETURNING lane_seq, code`,
			projectID,
		).Scan(&number, &code); err != nil {
			return fmt.Errorf("allocate lane number: %w", err)
		}
		if code == nil || *code == "" {
			return ErrProjectCodeRequired
		}

		if err := tx.QueryRow(ctx,
			`INSERT INTO lanes (project_id, number, name, goal, spec_id, status, agent_cap, coordinator, requires_gate_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			 RETURNING id, status, agent_cap, created_at, updated_at`,
			projectID, number, l.Name, l.Goal, l.SpecID, string(status), agentCap, l.Coordinator, l.RequiresGateID,
		).Scan(&l.ID, &l.Status, &l.AgentCap, &l.CreatedAt, &l.UpdatedAt); err != nil {
			return err
		}
		l.ProjectID = projectID
		l.Number = number
		l.DisplayID = models.LaneDisplayID(*code, number)
		return nil
	})
}

// GetByID returns one of the project's lanes, or pgx.ErrNoRows.
func (r *LaneRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.Lane, error) {
	return scanLane(r.pool.QueryRow(ctx, laneSelect+`WHERE l.project_id = $1 AND l.id = $2`, projectID, id))
}

// GetByNumber returns the project's lane with that number, the n of its
// display id CODE-Ln, or pgx.ErrNoRows.
func (r *LaneRepo) GetByNumber(ctx context.Context, projectID uuid.UUID, number int) (*models.Lane, error) {
	return scanLane(r.pool.QueryRow(ctx, laneSelect+`WHERE l.project_id = $1 AND l.number = $2`, projectID, number))
}

// List returns the project's lanes in number order. With statuses it returns
// only the lanes in one of them.
func (r *LaneRepo) List(ctx context.Context, projectID uuid.UUID, statuses []models.LaneStatus) ([]models.Lane, error) {
	filter := make([]string, len(statuses))
	for i, s := range statuses {
		filter[i] = string(s)
	}
	rows, err := r.pool.Query(ctx,
		laneSelect+`WHERE l.project_id = $1 AND (cardinality($2::text[]) = 0 OR l.status = ANY($2::text[]))
		 ORDER BY l.number`,
		projectID, filter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	lanes := []models.Lane{}
	for rows.Next() {
		l, err := scanLane(rows)
		if err != nil {
			return nil, err
		}
		lanes = append(lanes, *l)
	}
	return lanes, rows.Err()
}

// SetStatus moves a lane from one status to another and stamps the time: the
// first move to active sets started_at, and a move to closed or abandoned
// sets closed_at. It changes nothing and returns pgx.ErrNoRows when the lane
// is not in from, so two callers moving the same lane cannot both succeed.
// Whether the move is allowed is the caller's to decide
// (models.ValidLaneTransitions).
func (r *LaneRepo) SetStatus(ctx context.Context, projectID, id uuid.UUID, from, to models.LaneStatus) (*models.Lane, error) {
	var updated uuid.UUID
	if err := r.pool.QueryRow(ctx,
		`UPDATE lanes
		    SET status = $4::text,
		        started_at = CASE WHEN $4::text = 'active' THEN COALESCE(started_at, NOW()) ELSE started_at END,
		        closed_at = CASE WHEN $4::text IN ('closed', 'abandoned') THEN COALESCE(closed_at, NOW()) ELSE closed_at END
		  WHERE project_id = $1 AND id = $2 AND status = $3::text
		  RETURNING id`,
		projectID, id, string(from), string(to),
	).Scan(&updated); err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// Touch records a heartbeat for one of the project's lanes: something
// authenticated just wrote to it. A lane that does not exist is not an error.
func (r *LaneRepo) Touch(ctx context.Context, projectID, laneID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE lanes SET last_heartbeat_at = now() WHERE project_id = $1 AND id = $2`, projectID, laneID)
	return err
}

// WaveRepo reads and writes waves and the tickets they hold.
type WaveRepo struct {
	pool *pgxpool.Pool
}

func NewWaveRepo(pool *pgxpool.Pool) *WaveRepo {
	return &WaveRepo{pool: pool}
}

// waveSelect reads a wave with its lane's number and its project's code,
// which its display id is built from.
const waveSelect = `SELECT w.id, w.lane_id, w.seq, l.number, COALESCE(p.code, ''), w.name, w.status,
		w.started_at, w.merged_at, w.deployed_at, w.closed_at, w.created_at, w.updated_at
	FROM waves w JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id `

func scanWave(row pgx.Row) (*models.Wave, error) {
	w := &models.Wave{}
	var laneNumber int
	var code string
	if err := row.Scan(&w.ID, &w.LaneID, &w.Seq, &laneNumber, &code, &w.Name, &w.Status,
		&w.StartedAt, &w.MergedAt, &w.DeployedAt, &w.ClosedAt, &w.CreatedAt, &w.UpdatedAt); err != nil {
		return nil, err
	}
	w.DisplayID = models.WaveDisplayID(code, laneNumber, w.Seq)
	return w, nil
}

// Create stores a new wave at the end of the lane and gives it the lane's
// next seq. It reads name and status from w and fills in the rest. An empty
// status is planned. An unknown lane gives pgx.ErrNoRows.
//
// The seq comes from the lane's wave counter, incremented in the same
// transaction as the insert, as a lane's number does from its project.
func (r *WaveRepo) Create(ctx context.Context, laneID uuid.UUID, w *models.Wave) error {
	status := w.Status
	if status == "" {
		status = models.WaveStatusPlanned
	}

	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var seq, laneNumber int
		var code string
		if err := tx.QueryRow(ctx,
			`UPDATE lanes l SET wave_seq = l.wave_seq + 1
			   FROM projects p
			  WHERE l.id = $1 AND p.id = l.project_id
			  RETURNING l.wave_seq, l.number, COALESCE(p.code, '')`,
			laneID,
		).Scan(&seq, &laneNumber, &code); err != nil {
			return fmt.Errorf("allocate wave seq: %w", err)
		}

		if err := tx.QueryRow(ctx,
			`INSERT INTO waves (lane_id, seq, name, status) VALUES ($1, $2, $3, $4)
			 RETURNING id, status, created_at, updated_at`,
			laneID, seq, w.Name, string(status),
		).Scan(&w.ID, &w.Status, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return err
		}
		w.LaneID = laneID
		w.Seq = seq
		w.DisplayID = models.WaveDisplayID(code, laneNumber, seq)
		return nil
	})
}

// GetByID returns one of the project's waves, or pgx.ErrNoRows.
func (r *WaveRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.Wave, error) {
	return scanWave(r.pool.QueryRow(ctx, waveSelect+`WHERE l.project_id = $1 AND w.id = $2`, projectID, id))
}

// GetBySeq returns the lane's wave with that seq, the m of its display id
// CODE-Ln-Wm, or pgx.ErrNoRows.
func (r *WaveRepo) GetBySeq(ctx context.Context, laneID uuid.UUID, seq int) (*models.Wave, error) {
	return scanWave(r.pool.QueryRow(ctx, waveSelect+`WHERE w.lane_id = $1 AND w.seq = $2`, laneID, seq))
}

// ListByLane returns the lane's waves in seq order.
func (r *WaveRepo) ListByLane(ctx context.Context, laneID uuid.UUID) ([]models.Wave, error) {
	rows, err := r.pool.Query(ctx, waveSelect+`WHERE w.lane_id = $1 ORDER BY w.seq`, laneID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	waves := []models.Wave{}
	for rows.Next() {
		w, err := scanWave(rows)
		if err != nil {
			return nil, err
		}
		waves = append(waves, *w)
	}
	return waves, rows.Err()
}

// SetStatus moves a wave from one status to another and stamps the time of
// the status it enters: started_at, merged_at, deployed_at, or closed_at for
// closed and cancelled. A time already set is kept. It changes nothing and
// returns pgx.ErrNoRows when the wave is not in from. Whether the move is
// allowed is the caller's to decide (models.ValidWaveTransitions).
//
// Closing or cancelling a wave frees its tickets to join another wave: a
// trigger keeps wave_tickets in step.
func (r *WaveRepo) SetStatus(ctx context.Context, projectID, id uuid.UUID, from, to models.WaveStatus) (*models.Wave, error) {
	var updated uuid.UUID
	if err := r.pool.QueryRow(ctx,
		`UPDATE waves w
		    SET status = $4::text,
		        started_at = CASE WHEN $4::text = 'active' THEN COALESCE(w.started_at, NOW()) ELSE w.started_at END,
		        merged_at = CASE WHEN $4::text = 'merged' THEN COALESCE(w.merged_at, NOW()) ELSE w.merged_at END,
		        deployed_at = CASE WHEN $4::text = 'deployed' THEN COALESCE(w.deployed_at, NOW()) ELSE w.deployed_at END,
		        closed_at = CASE WHEN $4::text IN ('closed', 'cancelled') THEN COALESCE(w.closed_at, NOW()) ELSE w.closed_at END
		   FROM lanes l
		  WHERE l.id = w.lane_id AND l.project_id = $1 AND w.id = $2 AND w.status = $3::text
		  RETURNING w.id`,
		projectID, id, string(from), string(to),
	).Scan(&updated); err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// AddTicket places a ticket in a wave at a position. The database refuses a
// ticket that is in another open wave (ErrTicketInOpenWave) or already in
// this one (ErrTicketAlreadyInWave). It does not check that the ticket and
// the wave belong to the same project; the caller does.
func (r *WaveRepo) AddTicket(ctx context.Context, waveID, ticketID uuid.UUID, position int) (*models.WaveTicket, error) {
	wt := &models.WaveTicket{}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO wave_tickets (wave_id, ticket_id, position) VALUES ($1, $2, $3)
		 RETURNING wave_id, ticket_id, position, added_at`,
		waveID, ticketID, position,
	).Scan(&wt.WaveID, &wt.TicketID, &wt.Position, &wt.AddedAt)
	switch {
	case isUniqueViolation(err, "idx_wave_tickets_one_open_wave"):
		return nil, ErrTicketInOpenWave
	case isUniqueViolation(err, "wave_tickets_pkey"):
		return nil, ErrTicketAlreadyInWave
	case err != nil:
		return nil, err
	}
	return wt, nil
}

// ListTickets returns the wave's tickets in rank order: by position, then by
// when they were added.
func (r *WaveRepo) ListTickets(ctx context.Context, waveID uuid.UUID) ([]models.WaveTicket, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT wave_id, ticket_id, position, added_at FROM wave_tickets
		  WHERE wave_id = $1 ORDER BY position, added_at, ticket_id`, waveID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.WaveTicket, error) {
		var wt models.WaveTicket
		err := row.Scan(&wt.WaveID, &wt.TicketID, &wt.Position, &wt.AddedAt)
		return wt, err
	})
}

// LaneLogRepo reads and writes lane log entries.
type LaneLogRepo struct {
	pool *pgxpool.Pool
}

func NewLaneLogRepo(pool *pgxpool.Pool) *LaneLogRepo {
	return &LaneLogRepo{pool: pool}
}

// Append writes an entry and fills in its id and time. An entry that names no
// kind is a note.
func (r *LaneLogRepo) Append(ctx context.Context, e *models.LaneLogEntry) error {
	if e.Kind == "" {
		e.Kind = models.LaneLogKindNote
	}
	metadata := []byte(`{}`)
	if e.Metadata != nil {
		encoded, err := json.Marshal(e.Metadata)
		if err != nil {
			return fmt.Errorf("marshal metadata: %w", err)
		}
		metadata = encoded
	}
	return r.pool.QueryRow(ctx,
		`INSERT INTO lane_log (lane_id, wave_id, kind, message, reason, decision_id, metadata)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, at`,
		e.LaneID, e.WaveID, string(e.Kind), e.Message, e.Reason, e.DecisionID, metadata,
	).Scan(&e.ID, &e.At)
}

// ListByLane returns a lane's entries, newest first. With kinds it returns
// only the entries of those kinds, and the total counts only those.
func (r *LaneLogRepo) ListByLane(ctx context.Context, laneID uuid.UUID, kinds []models.LaneLogKind, params models.PaginationParams) ([]models.LaneLogEntry, int, error) {
	filter := make([]string, len(kinds))
	for i, k := range kinds {
		filter[i] = string(k)
	}
	const where = `WHERE lane_id = $1 AND (cardinality($2::text[]) = 0 OR kind = ANY($2::text[]))`

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM lane_log `+where, laneID, filter).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, lane_id, wave_id, at, kind, message, reason, decision_id, metadata
		   FROM lane_log `+where+` ORDER BY at DESC, id LIMIT $3 OFFSET $4`,
		laneID, filter, params.PerPage, params.Offset())
	if err != nil {
		return nil, 0, err
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.LaneLogEntry, error) {
		var e models.LaneLogEntry
		var metadata []byte
		if err := row.Scan(&e.ID, &e.LaneID, &e.WaveID, &e.At, &e.Kind, &e.Message, &e.Reason, &e.DecisionID, &metadata); err != nil {
			return e, err
		}
		// An empty object is what an entry without metadata holds.
		if len(metadata) > 0 && string(metadata) != `{}` {
			if err := json.Unmarshal(metadata, &e.Metadata); err != nil {
				return e, fmt.Errorf("unmarshal metadata: %w", err)
			}
		}
		return e, nil
	})
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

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
	pool db
}

func NewLaneRepo(pool *pgxpool.Pool) *LaneRepo {
	return &LaneRepo{pool: db{pool}}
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
// cap of zero is the default cap. A required gate that does not exist, or is
// not a gate of another lane of the same project, gives ErrRequiredGateInvalid.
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
		if l.RequiresGateID != nil {
			if err := lockRequirementTx(ctx, tx, projectID, nil, *l.RequiresGateID); err != nil {
				return err
			}
		}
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
			return requiredGateError(err)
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
	pool db
}

func NewWaveRepo(pool *pgxpool.Pool) *WaveRepo {
	return &WaveRepo{pool: db{pool}}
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
//
// A closed or abandoned lane takes no new wave (ErrLaneClosed), and neither
// does a lane whose gate is submitted (a GateSubmittedError): the owner is
// deciding on the lane as it stands.
func (r *WaveRepo) Create(ctx context.Context, laneID uuid.UUID, w *models.Wave) error {
	status := w.Status
	if status == "" {
		status = models.WaveStatusPlanned
	}

	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var seq, laneNumber int
		var code string
		var laneStatus models.LaneStatus
		if err := tx.QueryRow(ctx,
			`UPDATE lanes l SET wave_seq = l.wave_seq + 1
			   FROM projects p
			  WHERE l.id = $1 AND p.id = l.project_id
			  RETURNING l.wave_seq, l.number, COALESCE(p.code, ''), l.status`,
			laneID,
		).Scan(&seq, &laneNumber, &code, &laneStatus); err != nil {
			return fmt.Errorf("allocate wave seq: %w", err)
		}
		// The update holds the lane's row lock: the lane is not closed, and
		// its gate is not submitted, between these checks and the commit.
		if laneStatus.IsClosed() {
			return ErrLaneClosed
		}
		if err := refuseSubmittedGateTx(ctx, tx, laneID); err != nil {
			return err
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

// ListByLanes returns the waves of each of the lanes, in seq order, in one
// query. A lane without waves is absent from the map.
func (r *WaveRepo) ListByLanes(ctx context.Context, laneIDs []uuid.UUID) (map[uuid.UUID][]models.Wave, error) {
	out := map[uuid.UUID][]models.Wave{}
	if len(laneIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, waveSelect+`WHERE w.lane_id = ANY($1) ORDER BY w.lane_id, w.seq`, laneIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scanWave(rows)
		if err != nil {
			return nil, err
		}
		out[w.LaneID] = append(out[w.LaneID], *w)
	}
	return out, rows.Err()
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
	pool db
}

func NewLaneLogRepo(pool *pgxpool.Pool) *LaneLogRepo {
	return &LaneLogRepo{pool: db{pool}}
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
		`INSERT INTO lane_log (lane_id, wave_id, kind, message, reason, decision_id, metadata, person_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, at`,
		e.LaneID, e.WaveID, string(e.Kind), e.Message, e.Reason, e.DecisionID, metadata, models.PersonID(ctx),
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
		   FROM lane_log `+where+` ORDER BY at DESC, seq DESC LIMIT $3 OFFSET $4`,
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

// What follows serves the lane and wave endpoints (HDN-12): the updates, and
// the writes that change a lane or a wave together with the lane log entry
// that records the change. Each sets the lane's heartbeat, as Touch does, in
// its own statement or transaction.

// ErrWaveClosed is returned when a ticket is placed in, or the tickets are
// replaced of, a wave that is closed or cancelled.
var ErrWaveClosed = errors.New("the wave is closed")

// touchLaneTx sets a lane's heartbeat inside a transaction.
func touchLaneTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE lanes SET last_heartbeat_at = NOW() WHERE id = $1`, laneID)
	return err
}

// appendLaneLogTx writes a lane log entry inside a transaction and fills in
// its id and time. A nil entry writes nothing.
func appendLaneLogTx(ctx context.Context, tx pgx.Tx, e *models.LaneLogEntry) error {
	if e == nil {
		return nil
	}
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
	return tx.QueryRow(ctx,
		`INSERT INTO lane_log (lane_id, wave_id, kind, message, reason, decision_id, metadata, person_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, at`,
		e.LaneID, e.WaveID, string(e.Kind), e.Message, e.Reason, e.DecisionID, metadata, models.PersonID(ctx),
	).Scan(&e.ID, &e.At)
}

// ListPage returns one page of the project's lanes in number order, and how
// many there are in all. With statuses it returns only the lanes in one of
// them, and with words only those that have each word in the name or goal.
func (r *LaneRepo) ListPage(ctx context.Context, projectID uuid.UUID, statuses []models.LaneStatus, words []string, params models.PaginationParams) ([]models.Lane, int, error) {
	filter := make([]string, len(statuses))
	for i, s := range statuses {
		filter[i] = string(s)
	}
	where := `WHERE l.project_id = $1 AND (cardinality($2::text[]) = 0 OR l.status = ANY($2::text[])) AND ` + hasWords("$3", "l.name", "l.goal")

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM lanes l `+where, projectID, filter, wordPatterns(words)).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, laneSelect+where+` ORDER BY l.number LIMIT $4 OFFSET $5`,
		projectID, filter, wordPatterns(words), params.PerPage, params.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	lanes := []models.Lane{}
	for rows.Next() {
		l, err := scanLane(rows)
		if err != nil {
			return nil, 0, err
		}
		lanes = append(lanes, *l)
	}
	return lanes, total, rows.Err()
}

// LaneUpdate holds the fields of a lane to change. A nil field is left as it
// is. ClearSpec takes the lane out of its spec.
type LaneUpdate struct {
	Name        *string
	Goal        *string
	SpecID      *uuid.UUID
	ClearSpec   bool
	AgentCap    *int
	Coordinator *string
	// Entries, when set, is given the lane as it was, under its row lock, and
	// returns the entries written to the lane's log with the change, all or
	// nothing.
	Entries func(before *models.Lane) []*models.LaneLogEntry
}

// Update changes a lane's fields and sets its heartbeat. An unknown lane
// gives pgx.ErrNoRows.
func (r *LaneRepo) Update(ctx context.Context, projectID, id uuid.UUID, u LaneUpdate) (*models.Lane, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		before, err := scanLane(tx.QueryRow(ctx, laneSelect+`WHERE l.project_id = $1 AND l.id = $2 FOR NO KEY UPDATE OF l`, projectID, id))
		if err != nil {
			return err
		}
		if err := updateLaneTx(ctx, tx, projectID, id, u); err != nil || u.Entries == nil {
			return err
		}
		for _, entry := range u.Entries(before) {
			if err := appendLaneLogTx(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

func updateLaneTx(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID, u LaneUpdate) error {
	var updated uuid.UUID
	return tx.QueryRow(ctx,
		`UPDATE lanes
		    SET name = COALESCE($3, name),
		        goal = COALESCE($4, goal),
		        spec_id = CASE WHEN $5::boolean THEN NULL ELSE COALESCE($6, spec_id) END,
		        agent_cap = COALESCE($7, agent_cap),
		        coordinator = COALESCE($8, coordinator),
		        last_heartbeat_at = NOW()
		  WHERE project_id = $1 AND id = $2
		  RETURNING id`,
		projectID, id, u.Name, u.Goal, u.ClearSpec, u.SpecID, u.AgentCap, u.Coordinator,
	).Scan(&updated)
}

// SetNext replaces a lane's next, stamps next_updated_at and the heartbeat,
// and writes entry to the lane's log, all or nothing. An unknown lane, or one
// that is closed or abandoned, gives pgx.ErrNoRows.
func (r *LaneRepo) SetNext(ctx context.Context, projectID, id uuid.UUID, next string, entry *models.LaneLogEntry) (*models.Lane, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var updated uuid.UUID
		if err := tx.QueryRow(ctx,
			`UPDATE lanes SET next = $3, next_updated_at = NOW(), last_heartbeat_at = NOW()
			  WHERE project_id = $1 AND id = $2 AND status NOT IN ('closed', 'abandoned') RETURNING id`,
			projectID, id, next,
		).Scan(&updated); err != nil {
			return err
		}
		return appendLaneLogTx(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// Transition is SetStatus with the lane log entry that records the move and
// the heartbeat, all or nothing. It returns pgx.ErrNoRows when the lane is
// not in from, and a GateSubmittedError when the lane has a submitted gate:
// only the owner's decision, or withdrawing the gate, moves such a lane.
//
// The move is checked against the lane's work under the lane's row lock
// (checkLaneMoveTx): an UnfinishedError, a GateOpenError, a GateRequiredError
// or a RequiredGateError refuses it. entry builds the log entry from what a
// lane that ends leaves behind.
func (r *LaneRepo) Transition(ctx context.Context, projectID, id uuid.UUID, from, to models.LaneStatus, entry func(LaneLeft) *models.LaneLogEntry) (*models.Lane, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var updated uuid.UUID
		if err := tx.QueryRow(ctx,
			`UPDATE lanes
			    SET status = $4::text,
			        started_at = CASE WHEN $4::text = 'active' THEN COALESCE(started_at, NOW()) ELSE started_at END,
			        closed_at = CASE WHEN $4::text IN ('closed', 'abandoned') THEN COALESCE(closed_at, NOW()) ELSE closed_at END,
			        last_heartbeat_at = NOW()
			  WHERE project_id = $1 AND id = $2 AND status = $3::text
			  RETURNING id`,
			projectID, id, string(from), string(to),
		).Scan(&updated); err != nil {
			return err
		}
		// The update holds the lane's row lock, so these read the gate and
		// the work as they will be when the move commits.
		if err := refuseSubmittedGateTx(ctx, tx, id); err != nil {
			return err
		}
		left, err := checkLaneMoveTx(ctx, tx, id, from, to)
		if err != nil {
			return err
		}
		if entry == nil {
			return nil
		}
		return appendLaneLogTx(ctx, tx, entry(left))
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// AppendTouching writes an entry to a lane's log and sets the lane's
// heartbeat, all or nothing.
func (r *LaneLogRepo) AppendTouching(ctx context.Context, e *models.LaneLogEntry) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := appendLaneLogTx(ctx, tx, e); err != nil {
			return err
		}
		return touchLaneTx(ctx, tx, e.LaneID)
	})
}

// UpdateName renames a wave and sets its lane's heartbeat. An unknown wave
// gives pgx.ErrNoRows.
func (r *WaveRepo) UpdateName(ctx context.Context, projectID, id uuid.UUID, name string) (*models.Wave, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, _, err := lockLaneOfWaveTx(ctx, tx, projectID, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE waves SET name = $2 WHERE id = $1`, id, name)
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// Transition is SetStatus with the lane log entry that records the move and
// the lane's heartbeat, all or nothing. It returns pgx.ErrNoRows when the
// wave is not in from.
//
// The move is checked against the wave's work under the lane's row lock
// (checkWaveMoveTx): a LaneStatusError, an UnfinishedError or a
// DeployNotSucceededError refuses it.
func (r *WaveRepo) Transition(ctx context.Context, projectID, id uuid.UUID, from, to models.WaveStatus, entry *models.LaneLogEntry) (*models.Wave, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		laneID, laneStatus, err := lockLaneOfWaveTx(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		var updated uuid.UUID
		if err := tx.QueryRow(ctx,
			`UPDATE waves w
			    SET status = $3::text,
			        started_at = CASE WHEN $3::text = 'active' THEN COALESCE(w.started_at, NOW()) ELSE w.started_at END,
			        merged_at = CASE WHEN $3::text = 'merged' THEN COALESCE(w.merged_at, NOW()) ELSE w.merged_at END,
			        deployed_at = CASE WHEN $3::text = 'deployed' THEN COALESCE(w.deployed_at, NOW()) ELSE w.deployed_at END,
			        closed_at = CASE WHEN $3::text IN ('closed', 'cancelled') THEN COALESCE(w.closed_at, NOW()) ELSE w.closed_at END
			  WHERE w.id = $1 AND w.status = $2::text
			  RETURNING w.id`,
			id, string(from), string(to),
		).Scan(&updated); err != nil {
			return err
		}
		if err := checkWaveMoveTx(ctx, tx, laneID, id, laneStatus, to); err != nil {
			return err
		}
		return appendLaneLogTx(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// ListTicketRefs returns the tickets of each of the waves, in rank order,
// with their positions numbered from 1. Deleted tickets are left out, as they
// are from every list.
func (r *WaveRepo) ListTicketRefs(ctx context.Context, waveIDs []uuid.UUID) (map[uuid.UUID][]models.WaveTicketRef, error) {
	out := make(map[uuid.UUID][]models.WaveTicketRef, len(waveIDs))
	for _, id := range waveIDs {
		out[id] = []models.WaveTicketRef{}
	}
	if len(waveIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT wt.wave_id, t.id, COALESCE(t.display_id, ''), t.title, t.status, t.priority, wt.added_at
		   FROM wave_tickets wt JOIN tickets t ON t.id = wt.ticket_id
		  WHERE wt.wave_id = ANY($1) AND t.deleted_at IS NULL
		  ORDER BY wt.wave_id, wt.position, wt.added_at, t.id`, waveIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var waveID uuid.UUID
		var ref models.WaveTicketRef
		if err := rows.Scan(&waveID, &ref.TicketID, &ref.DisplayID, &ref.Title, &ref.Status, &ref.Priority, &ref.AddedAt); err != nil {
			return nil, err
		}
		ref.Position = len(out[waveID]) + 1
		out[waveID] = append(out[waveID], ref)
	}
	return out, rows.Err()
}

// WaveMember is a ticket a wave holds.
type WaveMember struct {
	TicketID  uuid.UUID
	DisplayID string
}

// Name is how a log message refers to the ticket.
func (m WaveMember) Name() string {
	if m.DisplayID != "" {
		return m.DisplayID
	}
	return m.TicketID.String()
}

// MembershipChange is what replacing a wave's tickets found: the tickets the
// wave held before, in rank order, and the open wave each incoming ticket was
// taken out of.
type MembershipChange struct {
	Before    []WaveMember
	MovedFrom map[uuid.UUID]models.Wave
}

// lockOpenWave locks a wave's lane and then the wave for the rest of the
// transaction, sets the lane's heartbeat and returns the lane. A closed or cancelled wave gives ErrWaveClosed, and a wave the
// project does not have pgx.ErrNoRows.
func lockOpenWave(ctx context.Context, tx pgx.Tx, projectID, waveID uuid.UUID) (uuid.UUID, error) {
	// The lane first, then the wave: the order of every lane write.
	laneID, _, err := lockLaneOfWaveTx(ctx, tx, projectID, waveID)
	if err != nil {
		return uuid.Nil, err
	}
	var status models.WaveStatus
	if err := tx.QueryRow(ctx, `SELECT status FROM waves WHERE id = $1 FOR UPDATE`, waveID).Scan(&status); err != nil {
		return uuid.Nil, err
	}
	if status.IsClosed() {
		return uuid.Nil, ErrWaveClosed
	}
	return laneID, nil
}

// waveMembersTx returns the wave's tickets in rank order, deleted ones
// included: they hold a place until the wave's tickets are replaced.
func waveMembersTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID) ([]WaveMember, error) {
	rows, err := tx.Query(ctx,
		`SELECT t.id, COALESCE(t.display_id, '') FROM wave_tickets wt JOIN tickets t ON t.id = wt.ticket_id
		  WHERE wt.wave_id = $1 ORDER BY wt.position, wt.added_at, t.id`, waveID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaveMember, error) {
		var m WaveMember
		err := row.Scan(&m.TicketID, &m.DisplayID)
		return m, err
	})
}

// setWaveOrderTx makes ticketIDs the wave's tickets, in that order, numbered
// from 1. A ticket the wave already holds keeps the time it was added. The
// caller has taken the incoming tickets out of any other open wave.
func setWaveOrderTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID, ticketIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx,
		`DELETE FROM wave_tickets WHERE wave_id = $1 AND NOT (ticket_id = ANY($2))`, waveID, ticketIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO wave_tickets (wave_id, ticket_id, position)
		 SELECT $1, t.id, t.ord FROM unnest($2::uuid[]) WITH ORDINALITY AS t(id, ord)
		 ON CONFLICT (wave_id, ticket_id) DO UPDATE SET position = EXCLUDED.position`,
		waveID, ticketIDs)
	if isUniqueViolation(err, "idx_wave_tickets_one_open_wave") {
		return ErrTicketInOpenWave
	}
	return err
}

// ReplaceTickets makes ticketIDs the wave's tickets, in that order. A ticket
// that is in another open wave is taken out of it: it moves, and is never in
// two. log is given what changed and returns the lane log entries that record
// it; they are written, and the heartbeat of the wave's lane is set, in the
// same transaction as the change.
//
// A closed or cancelled wave gives ErrWaveClosed and a wave the project does
// not have pgx.ErrNoRows. The caller has checked that the tickets belong to
// the project.
func (r *WaveRepo) ReplaceTickets(ctx context.Context, projectID, waveID uuid.UUID, ticketIDs []uuid.UUID, log func(MembershipChange) []*models.LaneLogEntry) error {
	if ticketIDs == nil {
		ticketIDs = []uuid.UUID{}
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := lockOpenWave(ctx, tx, projectID, waveID); err != nil {
			return err
		}
		var err error
		change := MembershipChange{MovedFrom: map[uuid.UUID]models.Wave{}}
		if change.Before, err = waveMembersTx(ctx, tx, waveID); err != nil {
			return err
		}

		// Take the incoming tickets out of the other open waves they are in.
		rows, err := tx.Query(ctx,
			`DELETE FROM wave_tickets WHERE ticket_id = ANY($2) AND wave_id <> $1 AND wave_open
			 RETURNING ticket_id, wave_id`, waveID, ticketIDs)
		if err != nil {
			return err
		}
		type taken struct{ ticketID, waveID uuid.UUID }
		moved, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (taken, error) {
			var m taken
			err := row.Scan(&m.ticketID, &m.waveID)
			return m, err
		})
		if err != nil {
			return err
		}
		sources := map[uuid.UUID]models.Wave{}
		for _, m := range moved {
			source, known := sources[m.waveID]
			if !known {
				w, err := scanWave(tx.QueryRow(ctx, waveSelect+`WHERE w.id = $1`, m.waveID))
				if err != nil {
					return err
				}
				source = *w
				sources[m.waveID] = source
			}
			change.MovedFrom[m.ticketID] = source
		}

		if err := setWaveOrderTx(ctx, tx, waveID, ticketIDs); err != nil {
			return err
		}
		for _, entry := range log(change) {
			if err := appendLaneLogTx(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
}

// NewTicketWave places a ticket being created in a wave. Position is the
// ticket's rank from 1; nil, or a rank past the end, puts it last. LogEntry
// is given the ticket and the rank it got and returns the lane log entry that
// records the placement.
type NewTicketWave struct {
	WaveID   uuid.UUID
	Position *int
	LogEntry func(t *models.Ticket, position int) *models.LaneLogEntry
}

// placeNewTicketTx puts a ticket that was created in this transaction into a
// wave, writes the lane log entry and sets the lane's heartbeat.
func placeNewTicketTx(ctx context.Context, tx pgx.Tx, t *models.Ticket, place *NewTicketWave) error {
	if _, err := lockOpenWave(ctx, tx, t.ProjectID, place.WaveID); err != nil {
		return err
	}
	members, err := waveMembersTx(ctx, tx, place.WaveID)
	if err != nil {
		return err
	}
	index := len(members)
	if place.Position != nil && *place.Position >= 1 && *place.Position <= len(members) {
		index = *place.Position - 1
	}
	order := make([]uuid.UUID, 0, len(members)+1)
	for i, m := range members {
		if i == index {
			order = append(order, t.ID)
		}
		order = append(order, m.TicketID)
	}
	if index == len(members) {
		order = append(order, t.ID)
	}
	if err := setWaveOrderTx(ctx, tx, place.WaveID, order); err != nil {
		return err
	}
	if place.LogEntry != nil {
		return appendLaneLogTx(ctx, tx, place.LogEntry(t, index+1))
	}
	return nil
}

// ticketWave returns the wave a ticket belongs to, and that wave's lane: the
// one wave it is in that is not closed or cancelled (open is then true), and
// failing that the closed wave it was put in last, by wave_tickets.added_at.
// A ticket joins a wave only when it is in no other open one, so the wave it
// was put in last is also the last of its waves to have been open. A
// cancelled wave is passed over: its work was called off. All are nil for a
// ticket that is in no open wave and was in none that closed.
func ticketWave(ctx context.Context, q querier, ticketID uuid.UUID) (laneID, waveID *uuid.UUID, open bool, err error) {
	err = q.QueryRow(ctx,
		`SELECT w.lane_id, w.id, wt.wave_open FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id
		  WHERE wt.ticket_id = $1 AND (wt.wave_open OR w.status = 'closed')
		  ORDER BY wt.wave_open DESC, wt.added_at DESC, w.closed_at DESC, w.id
		  LIMIT 1`, ticketID).Scan(&laneID, &waveID, &open)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, false, nil
	}
	return laneID, waveID, open, err
}

// OpenWaveOf returns the id of the wave the ticket is in now: the one wave of
// the ticket that is not closed or cancelled. It is nil for a ticket in no
// open wave.
func (r *WaveRepo) OpenWaveOf(ctx context.Context, ticketID uuid.UUID) (*uuid.UUID, error) {
	_, waveID, open, err := ticketWave(ctx, r.pool, ticketID)
	if err != nil || !open {
		return nil, err
	}
	return waveID, nil
}

// OpenPlaceOf returns the wave the ticket is in now and its rank there, from
// 1. The wave is nil for a ticket in no open wave.
func (r *WaveRepo) OpenPlaceOf(ctx context.Context, projectID, ticketID uuid.UUID) (*models.Wave, int, error) {
	waveID, err := r.OpenWaveOf(ctx, ticketID)
	if err != nil || waveID == nil {
		return nil, 0, err
	}
	wave, err := r.GetByID(ctx, projectID, *waveID)
	if err != nil {
		return nil, 0, err
	}
	var rank int
	err = r.pool.QueryRow(ctx,
		`SELECT position FROM wave_tickets WHERE wave_id = $1 AND ticket_id = $2`, *waveID, ticketID).Scan(&rank)
	return wave, rank, err
}

// HasTicket reports whether the ticket is one of the wave's tickets, or was
// when the wave was closed or cancelled.
func (r *WaveRepo) HasTicket(ctx context.Context, waveID, ticketID uuid.UUID) (bool, error) {
	var has bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM wave_tickets WHERE wave_id = $1 AND ticket_id = $2)`,
		waveID, ticketID).Scan(&has)
	return has, err
}

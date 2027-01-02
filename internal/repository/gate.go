package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// What a gate write refuses. A gate or an item the project does not have is
// pgx.ErrNoRows, as everywhere else.
var (
	// ErrLaneClosed: a gate is opened on a lane that is closed or abandoned.
	ErrLaneClosed = errors.New("the lane is closed or abandoned")
	// ErrLaneHasGate: a gate is opened on a lane that has one already.
	ErrLaneHasGate = errors.New("the lane already has a gate that is not approved")
	// ErrGateNotEditable: an item is added or changed, or the gate is
	// submitted, while the gate is submitted or approved.
	ErrGateNotEditable = errors.New("the gate is submitted or approved")
	// ErrGateItemsOpen: the gate is submitted while an item is neither done
	// nor waived.
	ErrGateItemsOpen = errors.New("the gate has open items")
	// ErrLaneNotActive: the gate is submitted while its lane is neither
	// active nor at its gate already.
	ErrLaneNotActive = errors.New("the gate's lane is not active")
	// ErrGateNotSubmitted: the gate is decided while it is not submitted.
	ErrGateNotSubmitted = errors.New("the gate is not submitted")
	// ErrLaneNotAtGate: the gate is decided while its lane is not at_gate.
	ErrLaneNotAtGate = errors.New("the gate's lane is not at its gate")
	// ErrGateItemSourceTicket: an item names a source ticket the project does
	// not have.
	ErrGateItemSourceTicket = errors.New("the item's source ticket is not a ticket of the project")
	// ErrGateItemStateChanged: an item was not in the state the caller said
	// it was in.
	ErrGateItemStateChanged = errors.New("the item is no longer in that state")
	// ErrWaiveNoteRequired: an item is waived without saying why.
	ErrWaiveNoteRequired = errors.New("a waived item needs a note")
	// ErrRequiredGateInvalid: a lane is told to require a gate that does not
	// exist, is its own, or belongs to another project.
	ErrRequiredGateInvalid = errors.New("the required gate must be a gate of another lane of the same project")
)

// GateRepo reads and writes gates and their checklist items.
//
// Every write to a gate or its items takes the row lock of the gate's lane
// first and of the gate second, so writes to one gate run one after another
// and a state read under the lock is the state the write changes.
type GateRepo struct {
	pool db
}

func NewGateRepo(pool *pgxpool.Pool) *GateRepo {
	return &GateRepo{pool: db{pool}}
}

// gateSelect reads a gate with its lane's number and its project's code,
// which its display id is built from, and the count of its open items.
const gateSelect = `SELECT g.id, g.project_id, g.lane_id, g.seq, l.number, COALESCE(p.code, ''), g.title, g.status,
		g.evidence, g.round, g.submission, g.created_by, COALESCE(g.submitted_by, ''), g.submitted_at,
		COALESCE(g.decided_by, ''), g.decided_at, g.decision_notes,
		COALESCE(g.version, ''), COALESCE(g.approved_without_results, ''),
		(SELECT COUNT(*) FROM gate_items i WHERE i.gate_id = g.id AND i.state = 'open'),
		g.created_at, g.updated_at
	FROM gates g JOIN lanes l ON l.id = g.lane_id JOIN projects p ON p.id = l.project_id `

func scanGate(row pgx.Row) (*models.Gate, error) {
	g := &models.Gate{}
	var laneNumber int
	var code string
	if err := row.Scan(&g.ID, &g.ProjectID, &g.LaneID, &g.Seq, &laneNumber, &code, &g.Title, &g.Status,
		&g.Evidence, &g.Round, &g.Submission, &g.CreatedBy, &g.SubmittedBy, &g.SubmittedAt,
		&g.DecidedBy, &g.DecidedAt, &g.DecisionNotes,
		&g.Version, &g.ApprovedWithoutResults, &g.OpenItems,
		&g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, err
	}
	g.DisplayID = models.GateDisplayID(code, laneNumber, g.Seq)
	g.LaneDisplayID = models.LaneDisplayID(code, laneNumber)
	return g, nil
}

func (r *GateRepo) queryGates(ctx context.Context, sql string, args ...any) ([]models.Gate, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	gates := []models.Gate{}
	for rows.Next() {
		g, err := scanGate(rows)
		if err != nil {
			return nil, err
		}
		gates = append(gates, *g)
	}
	return gates, rows.Err()
}

// Create opens a gate on one of the project's lanes and gives it the lane's
// next seq. It reads title and created-by from g and fills in the rest. The
// gate starts open, with no items. It sets the lane's heartbeat.
//
// An unknown lane gives pgx.ErrNoRows, a closed or abandoned one
// ErrLaneClosed, and a lane that already has a gate ErrLaneHasGate.
func (r *GateRepo) Create(ctx context.Context, projectID, laneID uuid.UUID, g *models.Gate) error {
	var id uuid.UUID
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var status models.LaneStatus
		if err := tx.QueryRow(ctx,
			`UPDATE lanes SET last_heartbeat_at = NOW() WHERE project_id = $1 AND id = $2 RETURNING status`,
			projectID, laneID,
		).Scan(&status); err != nil {
			return err
		}
		if status.IsClosed() {
			return ErrLaneClosed
		}
		// The lane's row is locked, so no other gate of the lane is being
		// numbered at the same time.
		err := tx.QueryRow(ctx,
			`INSERT INTO gates (project_id, lane_id, seq, title, created_by, created_by_id)
			 VALUES ($1, $2, (SELECT COALESCE(MAX(seq), 0) + 1 FROM gates WHERE lane_id = $2), $3, $4, $5)
			 RETURNING id`,
			projectID, laneID, g.Title, g.CreatedBy, models.PersonID(ctx),
		).Scan(&id)
		if isUniqueViolation(err, "idx_gates_one_unapproved_per_lane") {
			return ErrLaneHasGate
		}
		return err
	})
	if err != nil {
		return err
	}
	created, err := r.GetByID(ctx, projectID, id)
	if err != nil {
		return err
	}
	*g = *created
	return nil
}

// GetByID returns one of the project's gates, or pgx.ErrNoRows.
func (r *GateRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.Gate, error) {
	return scanGate(r.pool.QueryRow(ctx, gateSelect+`WHERE g.project_id = $1 AND g.id = $2`, projectID, id))
}

// GetBySeq returns the lane's gate with that seq, the m of its display id
// CODE-Ln-Gm, or pgx.ErrNoRows.
func (r *GateRepo) GetBySeq(ctx context.Context, laneID uuid.UUID, seq int) (*models.Gate, error) {
	return scanGate(r.pool.QueryRow(ctx, gateSelect+`WHERE g.lane_id = $1 AND g.seq = $2`, laneID, seq))
}

// ListByLane returns the lane's gates in seq order.
func (r *GateRepo) ListByLane(ctx context.Context, laneID uuid.UUID) ([]models.Gate, error) {
	return r.queryGates(ctx, gateSelect+`WHERE g.lane_id = $1 ORDER BY g.seq`, laneID)
}

// ListByLanes returns the gates of each of the lanes, in seq order, in one
// query. A lane without gates is absent from the map.
func (r *GateRepo) ListByLanes(ctx context.Context, laneIDs []uuid.UUID) (map[uuid.UUID][]models.Gate, error) {
	out := map[uuid.UUID][]models.Gate{}
	if len(laneIDs) == 0 {
		return out, nil
	}
	gates, err := r.queryGates(ctx, gateSelect+`WHERE g.lane_id = ANY($1) ORDER BY g.lane_id, g.seq`, laneIDs)
	if err != nil {
		return nil, err
	}
	for _, g := range gates {
		out[g.LaneID] = append(out[g.LaneID], g)
	}
	return out, nil
}

// List returns the project's gates, oldest first. With statuses it returns
// only the gates in one of them.
func (r *GateRepo) List(ctx context.Context, projectID uuid.UUID, statuses []models.GateStatus) ([]models.Gate, error) {
	filter := make([]string, len(statuses))
	for i, s := range statuses {
		filter[i] = string(s)
	}
	return r.queryGates(ctx,
		gateSelect+`WHERE g.project_id = $1 AND (cardinality($2::text[]) = 0 OR g.status = ANY($2::text[]))
		 ORDER BY g.created_at, g.id`,
		projectID, filter)
}

// ListAwaitingOwner returns the project's submitted gates, the one that has
// waited longest first.
func (r *GateRepo) ListAwaitingOwner(ctx context.Context, projectID uuid.UUID) ([]models.Gate, error) {
	return r.queryGates(ctx,
		gateSelect+`WHERE g.project_id = $1 AND g.status = 'submitted' ORDER BY g.submitted_at, g.id`, projectID)
}

// lockedGate is what a gate write knows about the gate once it holds the
// locks.
type lockedGate struct {
	laneID     uuid.UUID
	status     models.GateStatus
	round      int
	submission int
	displayID  string
	laneStatus models.LaneStatus
	laneName   string // the lane's display id
}

// lockGateTx locks the gate's lane and then the gate for the rest of the
// transaction, and sets the lane's heartbeat. Every gate write starts here,
// in this order, so two of them cannot wait on each other. A gate the project
// does not have gives pgx.ErrNoRows.
func lockGateTx(ctx context.Context, tx pgx.Tx, projectID, gateID uuid.UUID) (*lockedGate, error) {
	g := &lockedGate{}
	// A gate never changes lane, so this needs no lock.
	if err := tx.QueryRow(ctx,
		`SELECT lane_id FROM gates WHERE id = $1 AND project_id = $2`, gateID, projectID,
	).Scan(&g.laneID); err != nil {
		return nil, err
	}
	var laneNumber int
	var code string
	if err := tx.QueryRow(ctx,
		`UPDATE lanes l SET last_heartbeat_at = NOW() FROM projects p
		  WHERE l.id = $1 AND p.id = l.project_id
		  RETURNING l.status, l.number, COALESCE(p.code, '')`,
		g.laneID,
	).Scan(&g.laneStatus, &laneNumber, &code); err != nil {
		return nil, err
	}
	var seq int
	if err := tx.QueryRow(ctx,
		`SELECT status, round, submission, seq FROM gates WHERE id = $1 FOR UPDATE`, gateID,
	).Scan(&g.status, &g.round, &g.submission, &seq); err != nil {
		return nil, err
	}
	g.displayID = models.GateDisplayID(code, laneNumber, seq)
	g.laneName = models.LaneDisplayID(code, laneNumber)
	return g, nil
}

// gateLogEntry is the lane log entry the repository writes for a submission
// or a decision. The lane log is the history of a gate's rounds, so the entry
// is written here, with the write it records, and not left to the caller.
func gateLogEntry(g *lockedGate, gateID uuid.UUID, event, actor, notes string, round int, to models.LaneStatus) *models.LaneLogEntry {
	metadata := map[string]any{
		"event":   "gate_" + event,
		"gate":    g.displayID,
		"gate_id": gateID.String(),
		"round":   round,
		"from":    string(g.laneStatus),
		"to":      string(to),
	}
	if actor != "" {
		metadata["actor"] = actor
	}
	message := fmt.Sprintf("Gate %s %s (round %d)", g.displayID, event, round)
	if g.laneStatus != to {
		message += fmt.Sprintf(": lane %s %s -> %s", g.laneName, g.laneStatus, to)
	}
	return &models.LaneLogEntry{
		LaneID:   g.laneID,
		Kind:     models.LaneLogKindStatus,
		Message:  message,
		Reason:   notes,
		Metadata: metadata,
	}
}

// Submit asks the owner to decide: an open or a rejected gate becomes
// submitted with this evidence and version, its round goes up by one, and its lane moves
// to at_gate. A `status` entry in the lane log records it. All or nothing.
//
// A submitted or approved gate gives ErrGateNotEditable, so of two
// submissions sent at once one is refused. A gate with an item that is
// neither done nor waived gives ErrGateItemsOpen, and a gate whose lane is
// not active (or at_gate already) ErrLaneNotActive.
func (r *GateRepo) Submit(ctx context.Context, projectID, id uuid.UUID, evidence, version, submittedBy string) (*models.Gate, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if !g.status.Editable() {
			return ErrGateNotEditable
		}
		if g.laneStatus != models.LaneStatusActive && g.laneStatus != models.LaneStatusAtGate {
			return ErrLaneNotActive
		}
		// Approving closes the lane, so the owner is not asked while the
		// lane has work going on. The lane's lock holds it so until commit.
		if err := refuseUnfinishedLaneTx(ctx, tx, g.laneID); err != nil {
			return err
		}
		// Items change only under the gate's lock, which this transaction
		// holds, so the count cannot go stale before the update.
		var open int
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM gate_items WHERE gate_id = $1 AND state = 'open'`, id).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return ErrGateItemsOpen
		}
		if _, err := tx.Exec(ctx,
			`UPDATE gates SET status = 'submitted', evidence = $2, submitted_by = $3, submitted_by_id = $4, submitted_at = NOW(), round = round + 1, submission = submission + 1, version = $5
			  WHERE id = $1 AND status IN ('open', 'rejected')`,
			id, evidence, submittedBy, models.PersonID(ctx), nullable(version)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lanes SET status = 'at_gate' WHERE id = $1`, g.laneID); err != nil {
			return err
		}
		return appendLaneLogTx(ctx, tx, gateLogEntry(g, id, "submitted", submittedBy, "", g.round+1, models.LaneStatusAtGate))
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// Decide records the owner's decision on a submitted gate. Approving closes
// the gate's lane; rejecting returns it to active, and the gate can be
// reworked and submitted again. A `status` entry in the lane log records the
// decision, with the notes as its reason. All or nothing.
//
// A gate that is not submitted gives ErrGateNotSubmitted, so of two decisions
// sent at once one is refused, and a gate whose lane is not at_gate
// ErrLaneNotAtGate. Whether the caller may decide is the caller's to check:
// only an owner key may.
func (r *GateRepo) Decide(ctx context.Context, projectID, id uuid.UUID, approve bool, decidedBy, notes string) (*models.Gate, error) {
	status, laneStatus, event := models.GateStatusRejected, models.LaneStatusActive, "rejected"
	if approve {
		status, laneStatus, event = models.GateStatusApproved, models.LaneStatusClosed, "approved"
	}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if g.status != models.GateStatusSubmitted {
			return ErrGateNotSubmitted
		}
		if g.laneStatus != models.LaneStatusAtGate {
			return ErrLaneNotAtGate
		}
		// What was true at the submission is checked again at the approval,
		// in its transaction: a deploy or a run may have started since.
		if approve {
			if err := refuseUnfinishedLaneTx(ctx, tx, g.laneID); err != nil {
				return err
			}
		}
		acceptance, err := acceptanceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if approve && !acceptance.Complete {
			return &AcceptanceIncompleteError{Acceptance: acceptance}
		}
		if _, err := tx.Exec(ctx,
			`UPDATE gates SET status = $2, decided_by = $3, decided_by_id = $5, decided_at = NOW(), decision_notes = $4
			  WHERE id = $1 AND status = 'submitted'`,
			id, string(status), decidedBy, notes, models.PersonID(ctx)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE lanes
			    SET status = $2::text,
			        closed_at = CASE WHEN $2::text = 'closed' THEN COALESCE(closed_at, NOW()) ELSE closed_at END
			  WHERE id = $1`,
			g.laneID, string(laneStatus)); err != nil {
			return err
		}
		return appendLaneLogTx(ctx, tx, logAcceptance(gateLogEntry(g, id, event, decidedBy, notes, g.round, laneStatus), acceptance))
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// KeepApproval records on an approved gate which version was approved, and why
// without a result of every benchmark, when some were missing.
func (r *GateRepo) KeepApproval(ctx context.Context, id uuid.UUID, version, withoutResults string) error {
	_, err := r.pool.Exec(ctx, `UPDATE gates SET version = $2, approved_without_results = $3 WHERE id = $1`, id, nullable(version), nullable(withoutResults))
	return err
}

// itemSelect reads a checklist item with the display id of its source ticket.
const itemSelect = `SELECT i.id, i.gate_id, i.text, i.source_ticket_id, COALESCE(t.display_id, ''), i.kind, i.state,
		i.waive_note, i.created_by, COALESCE(i.resolved_by, ''), i.resolved_at, i.created_at, i.updated_at
	FROM gate_items i JOIN gates g ON g.id = i.gate_id LEFT JOIN tickets t ON t.id = i.source_ticket_id `

func scanGateItem(row pgx.Row) (*models.GateItem, error) {
	i := &models.GateItem{}
	if err := row.Scan(&i.ID, &i.GateID, &i.Text, &i.SourceTicketID, &i.SourceTicketDisplayID, &i.Kind, &i.State,
		&i.WaiveNote, &i.CreatedBy, &i.ResolvedBy, &i.ResolvedAt, &i.CreatedAt, &i.UpdatedAt); err != nil {
		return nil, err
	}
	return i, nil
}

// AddItem adds an open checklist item to an open or rejected gate. It reads
// text, source ticket, kind and created-by from item and fills in the rest.
// An item that names no kind is a check.
//
// A submitted or approved gate gives ErrGateNotEditable: a gate the owner is
// looking at, or has approved, does not grow. A source ticket that is not the
// project's gives ErrGateItemSourceTicket.
func (r *GateRepo) AddItem(ctx context.Context, projectID, gateID uuid.UUID, item *models.GateItem) error {
	kind := item.Kind
	if kind == "" {
		kind = models.GateItemKindCheck
	}
	var id uuid.UUID
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, gateID)
		if err != nil {
			return err
		}
		if !g.status.Editable() {
			return ErrGateNotEditable
		}
		err = tx.QueryRow(ctx,
			`INSERT INTO gate_items (gate_id, text, source_ticket_id, kind, created_by, created_by_id)
			 SELECT $1, $2, $3, $4, $5, $7::uuid
			  WHERE $3::uuid IS NULL OR EXISTS (SELECT 1 FROM tickets WHERE id = $3 AND project_id = $6)
			 RETURNING id`,
			gateID, item.Text, item.SourceTicketID, string(kind), item.CreatedBy, projectID, models.PersonID(ctx),
		).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGateItemSourceTicket
		}
		return err
	})
	if err != nil {
		return err
	}
	created, err := r.GetItem(ctx, projectID, id)
	if err != nil {
		return err
	}
	*item = *created
	return nil
}

// GetItem returns one checklist item of one of the project's gates, or
// pgx.ErrNoRows.
func (r *GateRepo) GetItem(ctx context.Context, projectID, itemID uuid.UUID) (*models.GateItem, error) {
	return scanGateItem(r.pool.QueryRow(ctx, itemSelect+`WHERE g.project_id = $1 AND i.id = $2`, projectID, itemID))
}

func (r *GateRepo) queryItems(ctx context.Context, sql string, args ...any) ([]models.GateItem, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []models.GateItem{}
	for rows.Next() {
		i, err := scanGateItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *i)
	}
	return items, rows.Err()
}

// ListItems returns the gate's checklist in the order the items were added.
func (r *GateRepo) ListItems(ctx context.Context, gateID uuid.UUID) ([]models.GateItem, error) {
	return r.queryItems(ctx, itemSelect+`WHERE i.gate_id = $1 ORDER BY i.created_at, i.seq`, gateID)
}

// ListItemsByGates returns the checklist of each of the gates, in the order
// the items were added, in one query. Every gate asked for is in the map.
func (r *GateRepo) ListItemsByGates(ctx context.Context, gateIDs []uuid.UUID) (map[uuid.UUID][]models.GateItem, error) {
	out := make(map[uuid.UUID][]models.GateItem, len(gateIDs))
	for _, id := range gateIDs {
		out[id] = []models.GateItem{}
	}
	if len(gateIDs) == 0 {
		return out, nil
	}
	items, err := r.queryItems(ctx, itemSelect+`WHERE i.gate_id = ANY($1) ORDER BY i.gate_id, i.created_at, i.seq`, gateIDs)
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		out[i.GateID] = append(out[i.GateID], i)
	}
	return out, nil
}

// GateItemUpdate holds the fields of a checklist item to change. A nil field
// is left as it is.
type GateItemUpdate struct {
	Text *string
	Kind *models.GateItemKind
	// State moves the item. Moving it to done or waived records ResolvedBy and
	// the time; moving it to open clears them. WaiveNote is stored when the
	// new state is waived, and cleared for any other new state.
	State      *models.GateItemState
	WaiveNote  string
	ResolvedBy string
	// IfState, when set, makes the update conditional: it is refused with
	// ErrGateItemStateChanged unless the item is in this state.
	IfState *models.GateItemState
}

// UpdateItem changes a checklist item of an open or rejected gate.
//
// A submitted or approved gate gives ErrGateNotEditable, so an item cannot be
// reopened under a gate the owner is deciding. Waiving without a note gives
// ErrWaiveNoteRequired, and an item that is not in u.IfState
// ErrGateItemStateChanged.
func (r *GateRepo) UpdateItem(ctx context.Context, projectID, itemID uuid.UUID, u GateItemUpdate) (*models.GateItem, error) {
	var kind, state, ifState *string
	if u.Kind != nil {
		s := string(*u.Kind)
		kind = &s
	}
	if u.State != nil {
		s := string(*u.State)
		state = &s
	}
	if u.IfState != nil {
		s := string(*u.IfState)
		ifState = &s
	}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var gateID uuid.UUID
		// An item never changes gate, so this needs no lock.
		if err := tx.QueryRow(ctx,
			`SELECT i.gate_id FROM gate_items i JOIN gates g ON g.id = i.gate_id WHERE i.id = $1 AND g.project_id = $2`,
			itemID, projectID,
		).Scan(&gateID); err != nil {
			return err
		}
		g, err := lockGateTx(ctx, tx, projectID, gateID)
		if err != nil {
			return err
		}
		if !g.status.Editable() {
			return ErrGateNotEditable
		}
		tag, err := tx.Exec(ctx,
			`UPDATE gate_items
			    SET text = COALESCE($2, text),
			        kind = COALESCE($3, kind),
			        state = COALESCE($4, state),
			        waive_note = CASE WHEN $4::text IS NULL THEN waive_note WHEN $4::text = 'waived' THEN $5 ELSE '' END,
			        resolved_by = CASE WHEN $4::text IS NULL THEN resolved_by WHEN $4::text = 'open' THEN NULL ELSE $6 END,
			        resolved_by_id = CASE WHEN $4::text IS NULL THEN resolved_by_id WHEN $4::text = 'open' THEN NULL ELSE $8::uuid END,
			        resolved_at = CASE WHEN $4::text IS NULL THEN resolved_at WHEN $4::text = 'open' THEN NULL ELSE NOW() END
			  WHERE id = $1 AND ($7::text IS NULL OR state = $7::text)`,
			itemID, u.Text, kind, state, u.WaiveNote, u.ResolvedBy, ifState, models.PersonID(ctx))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == "gate_items_waive_note_check" {
			return ErrWaiveNoteRequired
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrGateItemStateChanged
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetItem(ctx, projectID, itemID)
}

// requiredGateError turns the database's refusal of a lane's required gate
// into ErrRequiredGateInvalid: the foreign key for a gate that does not
// exist, the trigger for the lane's own gate or another project's.
func requiredGateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "lanes_requires_gate_id_fkey", "lanes_requires_gate_check":
			return ErrRequiredGateInvalid
		}
	}
	return err
}

// SetRequiredGate says which gate must be approved before a planned lane may
// start, or with a nil gate that none must. It sets the lane's heartbeat.
//
// A lane that is not planned, or that the project does not have, gives
// pgx.ErrNoRows: the requirement is about starting, and a lane that has
// started is past it. A gate that does not exist, belongs to this lane or to
// another project gives ErrRequiredGateInvalid, one whose lane waits on this
// lane ErrRequiredGateCycle, and one that is not approved in an abandoned lane
// ErrRequiredGateAbandoned. The last two are checked in the transaction of
// the write, with the project's requirement writes held one after another, so
// two lanes told at once to require each other's gates cannot both be.
func (r *LaneRepo) SetRequiredGate(ctx context.Context, projectID, id uuid.UUID, gateID *uuid.UUID) (*models.Lane, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if gateID != nil {
			if err := lockRequirementTx(ctx, tx, projectID, &id, *gateID); err != nil {
				return err
			}
		}
		var updated uuid.UUID
		return requiredGateError(tx.QueryRow(ctx,
			`UPDATE lanes SET requires_gate_id = $3, last_heartbeat_at = NOW()
			  WHERE project_id = $1 AND id = $2 AND status = 'planned'
			  RETURNING id`,
			projectID, id, gateID,
		).Scan(&updated))
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}

// lockRequirementTx prepares the write of a required gate: it makes the
// project's requirement writes run one after another, locks the lane that is
// changing and the gate's lane, and refuses a gate the lane cannot wait on
// (checkRequirementTx). laneID is nil for a lane that is being created.
func lockRequirementTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, laneID *uuid.UUID, gateID uuid.UUID) error {
	if err := lockRequirementsTx(ctx, tx, projectID); err != nil {
		return err
	}
	gateLane, err := gateLaneTx(ctx, tx, gateID)
	if err != nil {
		return err
	}
	locks := []uuid.UUID{}
	if gateLane != uuid.Nil {
		locks = append(locks, gateLane)
	}
	if laneID != nil {
		locks = append(locks, *laneID)
	}
	if err := lockLanesTx(ctx, tx, locks); err != nil {
		return err
	}
	return checkRequirementTx(ctx, tx, laneID, gateID)
}

// ListRequiring returns the lanes that wait on a gate, in number order: the
// lanes approving it lets start.
func (r *LaneRepo) ListRequiring(ctx context.Context, gateID uuid.UUID) ([]models.Lane, error) {
	rows, err := r.pool.Query(ctx, laneSelect+`WHERE l.requires_gate_id = $1 ORDER BY l.number`, gateID)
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

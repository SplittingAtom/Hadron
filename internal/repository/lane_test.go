package repository_test

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func TestLaneCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewLaneRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	var specID uuid.UUID
	if err := pool(t).QueryRow(ctx,
		`INSERT INTO specs (project_id, title, description, author) VALUES ($1, 'S', 'd', 'a') RETURNING id`,
		project.ID).Scan(&specID); err != nil {
		t.Fatal(err)
	}
	gate := uuid.New() // gates do not exist yet; the column takes any id

	first := &models.Lane{Name: "Schema", Goal: "Land the schema", SpecID: &specID, Coordinator: "coord", RequiresGateID: &gate}
	if err := repo.Create(ctx, project.ID, first); err != nil {
		t.Fatal(err)
	}
	if first.Number != 1 || first.DisplayID != project.Code+"-L1" {
		t.Errorf("first lane is %d %q, want 1 %s-L1", first.Number, first.DisplayID, project.Code)
	}
	if first.Status != models.LaneStatusPlanned || first.AgentCap != models.DefaultAgentCap {
		t.Errorf("defaults: status %q cap %d", first.Status, first.AgentCap)
	}
	if first.ID == uuid.Nil || first.ProjectID != project.ID || first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() {
		t.Errorf("create did not fill the lane in: %+v", first)
	}

	second := &models.Lane{Name: "API", Status: models.LaneStatusActive, AgentCap: 5}
	if err := repo.Create(ctx, project.ID, second); err != nil {
		t.Fatal(err)
	}
	if second.Number != 2 || second.Status != models.LaneStatusActive || second.AgentCap != 5 {
		t.Errorf("second lane = %+v", second)
	}

	// Numbers are per project.
	if elsewhere := newLane(t, other.ID); elsewhere.Number != 1 || elsewhere.DisplayID != other.Code+"-L1" {
		t.Errorf("another project's first lane is %d %q", elsewhere.Number, elsewhere.DisplayID)
	}

	got, err := repo.GetByID(ctx, project.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Schema" || got.Goal != "Land the schema" || got.SpecID == nil || *got.SpecID != specID ||
		got.Coordinator != "coord" || got.RequiresGateID == nil || *got.RequiresGateID != gate ||
		got.DisplayID != first.DisplayID || got.Number != 1 || got.Next != "" ||
		got.NextUpdatedAt != nil || got.LastHeartbeatAt != nil || got.StartedAt != nil || got.ClosedAt != nil {
		t.Errorf("read back %+v", got)
	}
	if byNumber, err := repo.GetByNumber(ctx, project.ID, 2); err != nil || byNumber.ID != second.ID {
		t.Errorf("GetByNumber(2) = %+v, %v", byNumber, err)
	}

	// A lane is read only through its own project.
	if _, err := repo.GetByID(ctx, other.ID, first.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the lane: %v", err)
	}
	if _, err := repo.GetByNumber(ctx, project.ID, 99); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetByNumber(99) err = %v", err)
	}

	all, err := repo.List(ctx, project.ID, nil)
	if err != nil || len(all) != 2 || all[0].Number != 1 || all[1].Number != 2 {
		t.Errorf("List = %+v, %v", all, err)
	}
	active, err := repo.List(ctx, project.ID, []models.LaneStatus{models.LaneStatusActive, models.LaneStatusAtGate})
	if err != nil || len(active) != 1 || active[0].ID != second.ID {
		t.Errorf("List(active, at_gate) = %+v, %v", active, err)
	}
	if none, err := repo.List(ctx, uuid.New(), nil); err != nil || none == nil || len(none) != 0 {
		t.Errorf("List for an unknown project = %v, %v; want an empty list", none, err)
	}
}

func TestLaneCreateRefusals(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewLaneRepo(pool(t))

	// A project with no code cannot have lanes, and the refused attempt does
	// not use up a number.
	uncoded := newProject(t, false)
	if err := repo.Create(ctx, uncoded.ID, &models.Lane{Name: "L"}); !errors.Is(err, repository.ErrProjectCodeRequired) {
		t.Errorf("err = %v, want ErrProjectCodeRequired", err)
	}
	if n := count(t, `SELECT lane_seq FROM projects WHERE id = $1`, uncoded.ID); n != 0 {
		t.Errorf("the refused lane left lane_seq at %d", n)
	}

	if err := repo.Create(ctx, uuid.New(), &models.Lane{Name: "L"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("unknown project: err = %v", err)
	}

	// A failed insert gives its number back.
	project := newProject(t, true)
	if err := repo.Create(ctx, project.ID, &models.Lane{Name: "L", Status: "paused"}); pgCode(err) != "23514" {
		t.Errorf("unknown status: err = %v, want a check violation", err)
	}
	if err := repo.Create(ctx, project.ID, &models.Lane{Name: "L", AgentCap: -1}); pgCode(err) != "23514" {
		t.Errorf("negative cap: err = %v, want a check violation", err)
	}
	if l := newLane(t, project.ID); l.Number != 1 {
		t.Errorf("the lane after two failed creates is number %d, want 1", l.Number)
	}
}

func TestLaneSetStatus(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewLaneRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)

	if _, err := repo.SetStatus(ctx, project.ID, lane.ID, models.LaneStatusActive, models.LaneStatusAtGate); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("moved a planned lane as if it were active: %v", err)
	}
	active, err := repo.SetStatus(ctx, project.ID, lane.ID, models.LaneStatusPlanned, models.LaneStatusActive)
	if err != nil {
		t.Fatal(err)
	}
	if active.Status != models.LaneStatusActive || active.StartedAt == nil || active.ClosedAt != nil {
		t.Errorf("active lane = %+v", active)
	}
	atGate, err := repo.SetStatus(ctx, project.ID, lane.ID, models.LaneStatusActive, models.LaneStatusAtGate)
	if err != nil {
		t.Fatal(err)
	}
	// Rejected at the gate: back to active, and the first start time stands.
	again, err := repo.SetStatus(ctx, project.ID, lane.ID, models.LaneStatusAtGate, models.LaneStatusActive)
	if err != nil {
		t.Fatal(err)
	}
	if atGate.ClosedAt != nil || !again.StartedAt.Equal(*active.StartedAt) {
		t.Errorf("at gate %+v, active again %+v", atGate, again)
	}
	closed, err := repo.SetStatus(ctx, project.ID, lane.ID, models.LaneStatusActive, models.LaneStatusClosed)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != models.LaneStatusClosed || closed.ClosedAt == nil || !closed.UpdatedAt.After(lane.UpdatedAt) {
		t.Errorf("closed lane = %+v", closed)
	}

	abandoned := newLane(t, project.ID)
	got, err := repo.SetStatus(ctx, project.ID, abandoned.ID, models.LaneStatusPlanned, models.LaneStatusAbandoned)
	if err != nil || got.ClosedAt == nil || got.StartedAt != nil {
		t.Errorf("abandoned lane = %+v, %v", got, err)
	}
	// Another project cannot move it.
	if _, err := repo.SetStatus(ctx, newProject(t, true).ID, lane.ID, models.LaneStatusClosed, models.LaneStatusActive); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project moved the lane: %v", err)
	}
}

// TestNumbersAreAllocatedRaceFree is ac-3: lanes created at once in one
// project, and waves created at once in one lane, get the numbers 1..n with
// no gap and no repeat.
func TestNumbersAreAllocatedRaceFree(t *testing.T) {
	ctx := context.Background()
	const n = 40
	project := newProject(t, true)
	lanes, waves := repository.NewLaneRepo(pool(t)), repository.NewWaveRepo(pool(t))

	consecutive := func(what string, numbers []int) {
		t.Helper()
		sort.Ints(numbers)
		for i, got := range numbers {
			if got != i+1 {
				t.Fatalf("%s numbers = %v, want 1..%d", what, numbers, n)
			}
		}
	}
	together := func(create func() (int, error)) []int {
		t.Helper()
		numbers, errs := make([]int, n), make([]error, n)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				numbers[i], errs[i] = create()
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		return numbers
	}

	displayIDs := sync.Map{}
	consecutive("lane", together(func() (int, error) {
		l := &models.Lane{Name: "L"}
		err := lanes.Create(ctx, project.ID, l)
		displayIDs.Store(l.DisplayID, true)
		return l.Number, err
	}))
	if got := count(t, `SELECT count(DISTINCT number) FROM lanes WHERE project_id = $1`, project.ID); got != n {
		t.Errorf("%d distinct lane numbers stored, want %d", got, n)
	}
	if got := count(t, `SELECT lane_seq FROM projects WHERE id = $1`, project.ID); got != n {
		t.Errorf("lane_seq = %d, want %d", got, n)
	}
	distinct := 0
	displayIDs.Range(func(_, _ any) bool { distinct++; return true })
	if distinct != n {
		t.Errorf("%d distinct lane display ids, want %d", distinct, n)
	}

	lane := newLane(t, project.ID)
	consecutive("wave", together(func() (int, error) {
		w := &models.Wave{}
		err := waves.Create(ctx, lane.ID, w)
		return w.Seq, err
	}))
	if got := count(t, `SELECT count(DISTINCT seq) FROM waves WHERE lane_id = $1`, lane.ID); got != n {
		t.Errorf("%d distinct wave seqs stored, want %d", got, n)
	}

	// The database itself refuses a repeat, whatever the code does.
	if _, err := pool(t).Exec(ctx, `INSERT INTO lanes (project_id, number, name) VALUES ($1, 1, 'again')`, project.ID); pgCode(err) != "23505" {
		t.Errorf("a second lane numbered 1: err = %v, want a unique violation", err)
	}
	if _, err := pool(t).Exec(ctx, `INSERT INTO waves (lane_id, seq) VALUES ($1, 1)`, lane.ID); pgCode(err) != "23505" {
		t.Errorf("a second wave with seq 1: err = %v, want a unique violation", err)
	}
}

func TestWaveCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewWaveRepo(pool(t))
	project := newProject(t, true)
	newLane(t, project.ID)
	lane := newLane(t, project.ID) // L2

	first := &models.Wave{Name: "Foundations"}
	if err := repo.Create(ctx, lane.ID, first); err != nil {
		t.Fatal(err)
	}
	if first.Seq != 1 || first.DisplayID != project.Code+"-L2-W1" || first.Status != models.WaveStatusPlanned ||
		first.LaneID != lane.ID || first.ID == uuid.Nil || first.CreatedAt.IsZero() {
		t.Errorf("first wave = %+v", first)
	}
	second := &models.Wave{Status: models.WaveStatusActive}
	if err := repo.Create(ctx, lane.ID, second); err != nil {
		t.Fatal(err)
	}
	if second.Seq != 2 || second.DisplayID != project.Code+"-L2-W2" || second.Status != models.WaveStatusActive {
		t.Errorf("second wave = %+v", second)
	}
	// Seqs are per lane.
	if w := newWave(t, newLane(t, project.ID).ID); w.Seq != 1 || w.DisplayID != project.Code+"-L3-W1" {
		t.Errorf("another lane's first wave = %+v", w)
	}

	got, err := repo.GetByID(ctx, project.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Foundations" || got.DisplayID != first.DisplayID || got.Seq != 1 || got.StartedAt != nil ||
		got.MergedAt != nil || got.DeployedAt != nil || got.ClosedAt != nil {
		t.Errorf("read back %+v", got)
	}
	if bySeq, err := repo.GetBySeq(ctx, lane.ID, 2); err != nil || bySeq.ID != second.ID {
		t.Errorf("GetBySeq(2) = %+v, %v", bySeq, err)
	}
	if _, err := repo.GetByID(ctx, newProject(t, true).ID, first.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the wave: %v", err)
	}
	if _, err := repo.GetBySeq(ctx, lane.ID, 9); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetBySeq(9) err = %v", err)
	}
	list, err := repo.ListByLane(ctx, lane.ID)
	if err != nil || len(list) != 2 || list[0].Seq != 1 || list[1].Seq != 2 {
		t.Errorf("ListByLane = %+v, %v", list, err)
	}
	if none, err := repo.ListByLane(ctx, uuid.New()); err != nil || none == nil || len(none) != 0 {
		t.Errorf("ListByLane for an unknown lane = %v, %v", none, err)
	}

	if err := repo.Create(ctx, uuid.New(), &models.Wave{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("unknown lane: err = %v", err)
	}
	if err := repo.Create(ctx, lane.ID, &models.Wave{Status: "paused"}); pgCode(err) != "23514" {
		t.Errorf("unknown status: err = %v, want a check violation", err)
	}
	if w := newWave(t, lane.ID); w.Seq != 3 {
		t.Errorf("the wave after a failed create has seq %d, want 3", w.Seq)
	}
}

func TestWaveSetStatus(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewWaveRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)

	if _, err := repo.SetStatus(ctx, project.ID, wave.ID, models.WaveStatusActive, models.WaveStatusMerged); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("moved a planned wave as if it were active: %v", err)
	}
	if _, err := repo.SetStatus(ctx, newProject(t, true).ID, wave.ID, models.WaveStatusPlanned, models.WaveStatusActive); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("another project moved the wave: %v", err)
	}
	steps := []struct {
		from, to models.WaveStatus
		stamped  func(*models.Wave) bool
	}{
		{models.WaveStatusPlanned, models.WaveStatusActive, func(w *models.Wave) bool { return w.StartedAt != nil && w.MergedAt == nil }},
		{models.WaveStatusActive, models.WaveStatusMerged, func(w *models.Wave) bool { return w.MergedAt != nil && w.DeployedAt == nil }},
		{models.WaveStatusMerged, models.WaveStatusDeployed, func(w *models.Wave) bool { return w.DeployedAt != nil && w.ClosedAt == nil }},
		{models.WaveStatusDeployed, models.WaveStatusClosed, func(w *models.Wave) bool { return w.ClosedAt != nil && w.StartedAt != nil }},
	}
	for _, step := range steps {
		got, err := repo.SetStatus(ctx, project.ID, wave.ID, step.from, step.to)
		if err != nil {
			t.Fatalf("%s to %s: %v", step.from, step.to, err)
		}
		if got.Status != step.to || !step.stamped(got) {
			t.Errorf("%s to %s left %+v", step.from, step.to, got)
		}
	}

	cancelled := newWave(t, lane.ID)
	got, err := repo.SetStatus(ctx, project.ID, cancelled.ID, models.WaveStatusPlanned, models.WaveStatusCancelled)
	if err != nil || got.ClosedAt == nil || got.StartedAt != nil {
		t.Errorf("cancelled wave = %+v, %v", got, err)
	}
}

func TestWaveTickets(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewWaveRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	first, second := newWave(t, lane.ID), newWave(t, lane.ID)
	a, b, c := newTicket(t, project.ID), newTicket(t, project.ID), newTicket(t, project.ID)

	added, err := repo.AddTicket(ctx, first.ID, a, 2)
	if err != nil {
		t.Fatal(err)
	}
	if added.WaveID != first.ID || added.TicketID != a || added.Position != 2 || added.AddedAt.IsZero() {
		t.Errorf("added = %+v", added)
	}
	for ticket, position := range map[uuid.UUID]int{b: 1, c: 3} {
		if _, err := repo.AddTicket(ctx, first.ID, ticket, position); err != nil {
			t.Fatal(err)
		}
	}
	list, err := repo.ListTickets(ctx, first.ID)
	if err != nil || len(list) != 3 || list[0].TicketID != b || list[1].TicketID != a || list[2].TicketID != c {
		t.Errorf("ListTickets = %+v, %v; want b, a, c by position", list, err)
	}
	if empty, err := repo.ListTickets(ctx, second.ID); err != nil || len(empty) != 0 {
		t.Errorf("an empty wave lists %v, %v", empty, err)
	}

	if _, err := repo.AddTicket(ctx, first.ID, a, 9); !errors.Is(err, repository.ErrTicketAlreadyInWave) {
		t.Errorf("the same ticket twice in one wave: err = %v", err)
	}
	if _, err := repo.AddTicket(ctx, second.ID, a, 1); !errors.Is(err, repository.ErrTicketInOpenWave) {
		t.Errorf("a ticket in two open waves: err = %v", err)
	}
	// A wave in another lane is no different.
	elsewhere := newWave(t, newLane(t, project.ID).ID)
	if _, err := repo.AddTicket(ctx, elsewhere.ID, a, 1); !errors.Is(err, repository.ErrTicketInOpenWave) {
		t.Errorf("a ticket in open waves of two lanes: err = %v", err)
	}
	if _, err := repo.AddTicket(ctx, uuid.New(), newTicket(t, project.ID), 1); pgCode(err) != "23503" {
		t.Errorf("unknown wave: err = %v, want a foreign key violation", err)
	}
	if _, err := repo.AddTicket(ctx, second.ID, uuid.New(), 1); pgCode(err) != "23503" {
		t.Errorf("unknown ticket: err = %v, want a foreign key violation", err)
	}

	// The statement cannot talk its way past the rule: wave_open is taken
	// from the wave, whatever is supplied.
	if _, err := pool(t).Exec(ctx,
		`INSERT INTO wave_tickets (wave_id, ticket_id, wave_open) VALUES ($1, $2, FALSE)`, second.ID, a); pgCode(err) != "23505" {
		t.Errorf("an insert claiming the wave is closed: err = %v, want a unique violation", err)
	}
	if _, err := pool(t).Exec(ctx,
		`UPDATE wave_tickets SET wave_open = FALSE WHERE wave_id = $1 AND ticket_id = $2`, first.ID, a); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddTicket(ctx, second.ID, a, 1); !errors.Is(err, repository.ErrTicketInOpenWave) {
		t.Errorf("after an update claiming the wave is closed: err = %v", err)
	}

	// Once its wave is cancelled or closed the ticket is free, and the old
	// membership stays as history.
	if _, err := repo.SetStatus(ctx, project.ID, first.ID, models.WaveStatusPlanned, models.WaveStatusCancelled); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddTicket(ctx, second.ID, a, 1); err != nil {
		t.Fatalf("a ticket whose wave was cancelled could not join another: %v", err)
	}
	if n := count(t, `SELECT count(*) FROM wave_tickets WHERE ticket_id = $1`, a); n != 2 {
		t.Errorf("ticket a has %d memberships, want the old one and the new one", n)
	}
	// A status that is not closed keeps the ticket held.
	if _, err := repo.SetStatus(ctx, project.ID, second.ID, models.WaveStatusPlanned, models.WaveStatusActive); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddTicket(ctx, elsewhere.ID, a, 1); !errors.Is(err, repository.ErrTicketInOpenWave) {
		t.Errorf("a ticket in an active wave joined another: %v", err)
	}
	// Bringing the cancelled wave back would put the ticket in two open
	// waves, so the database refuses that too.
	if _, err := pool(t).Exec(ctx, `UPDATE waves SET status = 'planned' WHERE id = $1`, first.ID); pgCode(err) != "23505" {
		t.Errorf("reopening a wave whose ticket has moved on: err = %v, want a unique violation", err)
	}
}

// TestOneOpenWavePerTicketUnderConcurrency adds one ticket to many open waves
// at once: the database lets exactly one through.
func TestOneOpenWavePerTicketUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	const n = 20
	repo := repository.NewWaveRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	ticket := newTicket(t, project.ID)
	waves := make([]*models.Wave, n)
	for i := range waves {
		waves[i] = newWave(t, lane.ID)
	}

	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = repo.AddTicket(ctx, waves[i].ID, ticket, 1)
		}()
	}
	close(start)
	wg.Wait()

	added := 0
	for _, err := range errs {
		switch {
		case err == nil:
			added++
		case !errors.Is(err, repository.ErrTicketInOpenWave):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if added != 1 {
		t.Errorf("%d waves took the ticket, want 1", added)
	}
	if got := count(t, `SELECT count(*) FROM wave_tickets WHERE ticket_id = $1`, ticket); got != 1 {
		t.Errorf("%d memberships stored, want 1", got)
	}
}

func TestLaneLog(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewLaneLogRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)

	note := &models.LaneLogEntry{LaneID: lane.ID, Message: "Started"}
	if err := repo.Append(ctx, note); err != nil {
		t.Fatal(err)
	}
	if note.ID == uuid.Nil || note.At.IsZero() || note.Kind != models.LaneLogKindNote {
		t.Errorf("appended note = %+v", note)
	}
	// decision_id names a decision record: migration 016 added the foreign key.
	asked, err := repository.NewDecisionRepo(pool(t)).Create(ctx, &models.Decision{
		ProjectID: project.ID, Key: "LL-1", Question: "Asked the owner?", AskedBy: "test", LaneID: &lane.ID}, nil)
	if err != nil {
		t.Fatalf("create the decision the log entry names: %v", err)
	}
	decision := asked.ID
	for _, e := range []*models.LaneLogEntry{
		{LaneID: lane.ID, WaveID: &wave.ID, Kind: models.LaneLogKindPlanChange, Message: "Moved P1-3 to wave 2",
			Reason: "blocked by review", Metadata: map[string]any{"moved": []any{"P1-3"}, "to": float64(2)}},
		{LaneID: lane.ID, Kind: models.LaneLogKindNext, Message: "Merge wave 1"},
		{LaneID: lane.ID, Kind: models.LaneLogKindStatus, Message: "planned to active"},
		{LaneID: lane.ID, Kind: models.LaneLogKindDecision, Message: "Asked the owner", DecisionID: &decision},
		{LaneID: lane.ID, Kind: models.LaneLogKindCapExceeded, Message: "3 running, cap 2"},
	} {
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append %s: %v", e.Kind, err)
		}
	}
	// Give the entries distinct times, in the order they were written.
	exec(t, `UPDATE lane_log SET at = TIMESTAMPTZ '2026-01-01 00:00:00+00' + ordinal * INTERVAL '1 minute'
	           FROM (SELECT id, row_number() OVER (ORDER BY
	                   array_position(ARRAY['note','plan_change','next','status','decision','cap_exceeded']::varchar[], kind)) AS ordinal
	                   FROM lane_log WHERE lane_id = $1) o
	          WHERE lane_log.id = o.id`, lane.ID)

	all, total, err := repo.ListByLane(ctx, lane.ID, nil, models.DefaultPagination())
	if err != nil || total != 6 || len(all) != 6 {
		t.Fatalf("ListByLane = %d entries, total %d, %v", len(all), total, err)
	}
	if all[0].Kind != models.LaneLogKindCapExceeded || all[5].Kind != models.LaneLogKindNote {
		t.Errorf("order: first %s, last %s; want newest first", all[0].Kind, all[5].Kind)
	}
	if all[5].Metadata != nil || all[5].WaveID != nil || all[5].DecisionID != nil || all[5].Reason != "" {
		t.Errorf("the bare note read back as %+v", all[5])
	}

	some, total, err := repo.ListByLane(ctx, lane.ID,
		[]models.LaneLogKind{models.LaneLogKindPlanChange, models.LaneLogKindDecision}, models.DefaultPagination())
	if err != nil || total != 2 || len(some) != 2 {
		t.Fatalf("filtered = %d entries, total %d, %v", len(some), total, err)
	}
	if d := some[0]; d.Kind != models.LaneLogKindDecision || d.DecisionID == nil || *d.DecisionID != decision {
		t.Errorf("decision entry = %+v", d)
	}
	change := some[1]
	metadata, _ := change.Metadata.(map[string]any)
	if change.Reason != "blocked by review" || change.WaveID == nil || *change.WaveID != wave.ID ||
		metadata["to"] != float64(2) || len(metadata["moved"].([]any)) != 1 {
		t.Errorf("plan change entry = %+v", change)
	}

	page, total, err := repo.ListByLane(ctx, lane.ID, nil, models.PaginationParams{Page: 2, PerPage: 4})
	if err != nil || total != 6 || len(page) != 2 || page[1].Kind != models.LaneLogKindNote {
		t.Errorf("page 2 of 4 = %d entries, total %d, %v", len(page), total, err)
	}

	if err := repo.Append(ctx, &models.LaneLogEntry{LaneID: lane.ID, Kind: "rumour"}); pgCode(err) != "23514" {
		t.Errorf("unknown kind: err = %v, want a check violation", err)
	}
	if err := repo.Append(ctx, &models.LaneLogEntry{LaneID: uuid.New()}); pgCode(err) != "23503" {
		t.Errorf("unknown lane: err = %v, want a foreign key violation", err)
	}
	if err := repo.Append(ctx, &models.LaneLogEntry{LaneID: lane.ID, Metadata: make(chan int)}); err == nil {
		t.Error("metadata that is not JSON was accepted")
	}
}

// TestLaneRepositoriesReportDatabaseFailures checks that a failed query comes
// back as an error from every function, and never as an empty result.
func TestLaneRepositoriesReportDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	down := closedPool(t)
	lanes, waves, log := repository.NewLaneRepo(down), repository.NewWaveRepo(down), repository.NewLaneLogRepo(down)
	id := uuid.New()

	calls := map[string]func() error{
		"lane create":     func() error { return lanes.Create(ctx, id, &models.Lane{}) },
		"lane get":        func() error { _, err := lanes.GetByID(ctx, id, id); return err },
		"lane by number":  func() error { _, err := lanes.GetByNumber(ctx, id, 1); return err },
		"lane list":       func() error { _, err := lanes.List(ctx, id, nil); return err },
		"lane set status": func() error { _, err := lanes.SetStatus(ctx, id, id, "planned", "active"); return err },
		"wave create":     func() error { return waves.Create(ctx, id, &models.Wave{}) },
		"wave get":        func() error { _, err := waves.GetByID(ctx, id, id); return err },
		"wave by seq":     func() error { _, err := waves.GetBySeq(ctx, id, 1); return err },
		"wave list":       func() error { _, err := waves.ListByLane(ctx, id); return err },
		"wave set status": func() error { _, err := waves.SetStatus(ctx, id, id, "planned", "active"); return err },
		"wave add ticket": func() error { _, err := waves.AddTicket(ctx, id, id, 1); return err },
		"wave tickets":    func() error { _, err := waves.ListTickets(ctx, id); return err },
		"log append":      func() error { return log.Append(ctx, &models.LaneLogEntry{}) },
		"log list": func() error {
			_, _, err := log.ListByLane(ctx, id, nil, models.DefaultPagination())
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err == nil || errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s on a closed pool: err = %v", name, err)
		}
	}
}

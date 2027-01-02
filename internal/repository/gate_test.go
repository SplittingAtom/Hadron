package repository_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func newGate(t *testing.T, projectID, laneID uuid.UUID) *models.Gate {
	t.Helper()
	g := &models.Gate{Title: "A gate", CreatedBy: "coord"}
	if err := repository.NewGateRepo(pool(t)).Create(context.Background(), projectID, laneID, g); err != nil {
		t.Fatalf("create gate: %v", err)
	}
	return g
}

// activeLane is a lane that has been started.
func activeLane(t *testing.T, projectID uuid.UUID) *models.Lane {
	t.Helper()
	l := &models.Lane{Name: "An active lane", Status: models.LaneStatusActive}
	if err := repository.NewLaneRepo(pool(t)).Create(context.Background(), projectID, l); err != nil {
		t.Fatalf("create lane: %v", err)
	}
	return l
}

func laneStatus(t *testing.T, laneID uuid.UUID) (status string) {
	t.Helper()
	if err := pool(t).QueryRow(context.Background(), `SELECT status FROM lanes WHERE id = $1`, laneID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func ptr[T any](v T) *T { return &v }

func TestGateCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane, second := newLane(t, project.ID), newLane(t, project.ID)

	gate := &models.Gate{Title: "Phase 3", CreatedBy: "coord"}
	if err := repo.Create(ctx, project.ID, lane.ID, gate); err != nil {
		t.Fatal(err)
	}
	if gate.Seq != 1 || gate.DisplayID != lane.DisplayID+"-G1" || gate.LaneDisplayID != lane.DisplayID {
		t.Errorf("gate is %d %q of %q, want 1 %s-G1", gate.Seq, gate.DisplayID, gate.LaneDisplayID, lane.DisplayID)
	}
	if gate.Status != models.GateStatusOpen || gate.Round != 0 || gate.OpenItems != 0 ||
		gate.SubmittedAt != nil || gate.DecidedAt != nil || gate.SubmittedBy != "" || gate.DecidedBy != "" {
		t.Errorf("a new gate is not a blank open gate: %+v", gate)
	}
	if gate.ID == uuid.Nil || gate.ProjectID != project.ID || gate.LaneID != lane.ID || gate.CreatedBy != "coord" ||
		gate.CreatedAt.IsZero() || gate.UpdatedAt.IsZero() {
		t.Errorf("create did not fill the gate in: %+v", gate)
	}
	// Opening a gate is a write to the lane.
	if n := count(t, `SELECT count(*) FROM lanes WHERE id = $1 AND last_heartbeat_at IS NOT NULL`, lane.ID); n != 1 {
		t.Error("opening a gate did not set the lane's heartbeat")
	}

	// A lane has one gate at a time.
	if err := repo.Create(ctx, project.ID, lane.ID, &models.Gate{Title: "Again"}); !errors.Is(err, repository.ErrLaneHasGate) {
		t.Errorf("a second gate on the lane: %v", err)
	}
	// Seqs are per lane.
	if g := newGate(t, project.ID, second.ID); g.Seq != 1 || g.DisplayID != second.DisplayID+"-G1" {
		t.Errorf("another lane's first gate is %d %q", g.Seq, g.DisplayID)
	}

	got, err := repo.GetByID(ctx, project.ID, gate.ID)
	if err != nil || got.Title != "Phase 3" || got.DisplayID != gate.DisplayID {
		t.Errorf("GetByID = %+v, %v", got, err)
	}
	if bySeq, err := repo.GetBySeq(ctx, lane.ID, 1); err != nil || bySeq.ID != gate.ID {
		t.Errorf("GetBySeq(1) = %+v, %v", bySeq, err)
	}
	if _, err := repo.GetBySeq(ctx, lane.ID, 2); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetBySeq(2) = %v, want no rows", err)
	}
	// A gate is read and written only through its own project.
	if _, err := repo.GetByID(ctx, other.ID, gate.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the gate: %v", err)
	}
	if err := repo.Create(ctx, other.ID, lane.ID, &models.Gate{Title: "x"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project opened a gate on the lane: %v", err)
	}
	if err := repo.Create(ctx, project.ID, uuid.New(), &models.Gate{Title: "x"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a gate on an unknown lane: %v", err)
	}

	// A lane that has ended takes no gate.
	ended := newLane(t, project.ID)
	exec(t, `UPDATE lanes SET status = 'abandoned', closed_at = NOW() WHERE id = $1`, ended.ID)
	if err := repo.Create(ctx, project.ID, ended.ID, &models.Gate{Title: "x"}); !errors.Is(err, repository.ErrLaneClosed) {
		t.Errorf("a gate on an abandoned lane: %v", err)
	}
	if n := count(t, `SELECT count(*) FROM gates WHERE lane_id = $1`, ended.ID); n != 0 {
		t.Errorf("%d gates were left on the abandoned lane", n)
	}
}

func TestGateLists(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	first, second, third := activeLane(t, project.ID), activeLane(t, project.ID), newLane(t, project.ID)
	a, b := newGate(t, project.ID, first.ID), newGate(t, project.ID, second.ID)
	newGate(t, other.ID, newLane(t, other.ID).ID)

	if _, err := repo.Submit(ctx, project.ID, b.ID, "b first", "", "coord"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Submit(ctx, project.ID, a.ID, "a second", "", "coord"); err != nil {
		t.Fatal(err)
	}

	all, err := repo.List(ctx, project.ID, nil)
	if err != nil || len(all) != 2 || all[0].ID != a.ID || all[1].ID != b.ID {
		t.Errorf("List = %+v, %v; want the project's two gates, oldest first", all, err)
	}
	if open, err := repo.List(ctx, project.ID, []models.GateStatus{models.GateStatusOpen, models.GateStatusRejected}); err != nil || len(open) != 0 {
		t.Errorf("List(open, rejected) = %+v, %v", open, err)
	}
	// The gate that has waited longest comes first.
	waiting, err := repo.ListAwaitingOwner(ctx, project.ID)
	if err != nil || len(waiting) != 2 || waiting[0].ID != b.ID || waiting[1].ID != a.ID {
		t.Errorf("ListAwaitingOwner = %+v, %v", waiting, err)
	}
	if _, err := repo.Decide(ctx, project.ID, b.ID, true, "owner", ""); err != nil {
		t.Fatal(err)
	}
	if waiting, _ := repo.ListAwaitingOwner(ctx, project.ID); len(waiting) != 1 || waiting[0].ID != a.ID {
		t.Errorf("after one approval ListAwaitingOwner = %+v", waiting)
	}

	if byLane, err := repo.ListByLane(ctx, first.ID); err != nil || len(byLane) != 1 || byLane[0].ID != a.ID {
		t.Errorf("ListByLane = %+v, %v", byLane, err)
	}
	byLanes, err := repo.ListByLanes(ctx, []uuid.UUID{first.ID, second.ID, third.ID})
	if err != nil || len(byLanes) != 2 || byLanes[first.ID][0].ID != a.ID || byLanes[second.ID][0].ID != b.ID {
		t.Errorf("ListByLanes = %+v, %v", byLanes, err)
	}
	if none, err := repo.ListByLanes(ctx, nil); err != nil || len(none) != 0 {
		t.Errorf("ListByLanes(nil) = %+v, %v", none, err)
	}
}

func TestGateItems(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane := activeLane(t, project.ID)
	gate := newGate(t, project.ID, lane.ID)
	ticket, foreign := newTicket(t, project.ID), newTicket(t, other.ID)
	exec(t, `UPDATE tickets SET display_id = 'SRC-1' WHERE id = $1`, ticket)

	check := &models.GateItem{Text: "Tests pass", SourceTicketID: &ticket, CreatedBy: "agent-1"}
	if err := repo.AddItem(ctx, project.ID, gate.ID, check); err != nil {
		t.Fatal(err)
	}
	if check.ID == uuid.Nil || check.GateID != gate.ID || check.Kind != models.GateItemKindCheck ||
		check.State != models.GateItemStateOpen || check.SourceTicketDisplayID != "SRC-1" || check.CreatedBy != "agent-1" ||
		check.ResolvedAt != nil || check.ResolvedBy != "" || check.WaiveNote != "" || check.CreatedAt.IsZero() {
		t.Errorf("a new item: %+v", check)
	}
	step := &models.GateItem{Text: "Apply migration 017", Kind: models.GateItemKindDeployStep}
	if err := repo.AddItem(ctx, project.ID, gate.ID, step); err != nil {
		t.Fatal(err)
	}
	question := &models.GateItem{Text: "Keep the old column?", Kind: models.GateItemKindDecision}
	if err := repo.AddItem(ctx, project.ID, gate.ID, question); err != nil {
		t.Fatal(err)
	}

	// What an item may not be.
	if err := repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "x", SourceTicketID: &foreign}); !errors.Is(err, repository.ErrGateItemSourceTicket) {
		t.Errorf("an item from another project's ticket: %v", err)
	}
	if err := repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "  "}); pgCode(err) != "23514" {
		t.Errorf("an item with no text: %v", err)
	}
	if err := repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "x", Kind: "chore"}); pgCode(err) != "23514" {
		t.Errorf("an item of an unknown kind: %v", err)
	}
	if err := repo.AddItem(ctx, other.ID, gate.ID, &models.GateItem{Text: "x"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project added an item: %v", err)
	}

	items, err := repo.ListItems(ctx, gate.ID)
	if err != nil || len(items) != 3 || items[0].ID != check.ID || items[1].ID != step.ID || items[2].ID != question.ID {
		t.Fatalf("ListItems = %+v, %v; want the three items in the order they were added", items, err)
	}
	if g, _ := repo.GetByID(ctx, project.ID, gate.ID); g.OpenItems != 3 {
		t.Errorf("the gate counts %d open items, want 3", g.OpenItems)
	}
	empty := newGate(t, project.ID, newLane(t, project.ID).ID)
	byGates, err := repo.ListItemsByGates(ctx, []uuid.UUID{gate.ID, empty.ID})
	if err != nil || len(byGates[gate.ID]) != 3 || byGates[empty.ID] == nil || len(byGates[empty.ID]) != 0 {
		t.Errorf("ListItemsByGates = %+v, %v", byGates, err)
	}
	if none, err := repo.ListItemsByGates(ctx, nil); err != nil || len(none) != 0 {
		t.Errorf("ListItemsByGates(nil) = %+v, %v", none, err)
	}
	if _, err := repo.GetItem(ctx, other.ID, check.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the item: %v", err)
	}

	// A gate with an open item cannot be submitted.
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "coord"); !errors.Is(err, repository.ErrGateItemsOpen) {
		t.Fatalf("submit with open items: %v", err)
	}
	if laneStatus(t, lane.ID) != "active" {
		t.Error("a refused submission moved the lane")
	}

	// Done records who and when.
	done, err := repo.UpdateItem(ctx, project.ID, check.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateDone), ResolvedBy: "agent-1", WaiveNote: "ignored for done"})
	if err != nil || done.State != models.GateItemStateDone || done.ResolvedBy != "agent-1" || done.ResolvedAt == nil || done.WaiveNote != "" {
		t.Fatalf("done: %+v, %v", done, err)
	}
	// Waiving says why.
	if _, err := repo.UpdateItem(ctx, project.ID, step.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateWaived), WaiveNote: " ", ResolvedBy: "coord"}); !errors.Is(err, repository.ErrWaiveNoteRequired) {
		t.Errorf("waive without a note: %v", err)
	}
	waived, err := repo.UpdateItem(ctx, project.ID, step.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateWaived), WaiveNote: "no schema change in this lane", ResolvedBy: "coord"})
	if err != nil || waived.State != models.GateItemStateWaived || waived.WaiveNote != "no schema change in this lane" || waived.ResolvedBy != "coord" {
		t.Fatalf("waive: %+v, %v", waived, err)
	}
	// Text and kind change without touching the state.
	edited, err := repo.UpdateItem(ctx, project.ID, step.ID, repository.GateItemUpdate{
		Text: ptr("Apply the migration"), Kind: ptr(models.GateItemKindCheck)})
	if err != nil || edited.Text != "Apply the migration" || edited.Kind != models.GateItemKindCheck ||
		edited.State != models.GateItemStateWaived || edited.WaiveNote != waived.WaiveNote || edited.ResolvedAt == nil {
		t.Errorf("edit: %+v, %v", edited, err)
	}
	// Reopening clears the resolution and the note.
	reopened, err := repo.UpdateItem(ctx, project.ID, step.ID, repository.GateItemUpdate{State: ptr(models.GateItemStateOpen)})
	if err != nil || reopened.State != models.GateItemStateOpen || reopened.WaiveNote != "" || reopened.ResolvedBy != "" || reopened.ResolvedAt != nil {
		t.Errorf("reopen: %+v, %v", reopened, err)
	}
	// A conditional update is refused when the item has moved on.
	if _, err := repo.UpdateItem(ctx, project.ID, check.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateWaived), WaiveNote: "n", ResolvedBy: "x", IfState: ptr(models.GateItemStateOpen)}); !errors.Is(err, repository.ErrGateItemStateChanged) {
		t.Errorf("a conditional update of an item in another state: %v", err)
	}
	if _, err := repo.UpdateItem(ctx, project.ID, step.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateDone), ResolvedBy: "coord", IfState: ptr(models.GateItemStateOpen)}); err != nil {
		t.Errorf("a conditional update of an item in that state: %v", err)
	}
	if _, err := repo.UpdateItem(ctx, other.ID, check.ID, repository.GateItemUpdate{Text: ptr("x")}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project changed the item: %v", err)
	}
	if _, err := repo.UpdateItem(ctx, project.ID, uuid.New(), repository.GateItemUpdate{Text: ptr("x")}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("an unknown item: %v", err)
	}

	// The last open item is waived, and the gate can be submitted.
	if _, err := repo.UpdateItem(ctx, project.ID, question.ID, repository.GateItemUpdate{
		State: ptr(models.GateItemStateWaived), WaiveNote: "decided in SD-3", ResolvedBy: "coord"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "coord"); err != nil {
		t.Fatalf("submit with every item resolved: %v", err)
	}
	// A gate the owner is looking at does not change under them.
	if err := repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "late"}); !errors.Is(err, repository.ErrGateNotEditable) {
		t.Errorf("an item added to a submitted gate: %v", err)
	}
	if _, err := repo.UpdateItem(ctx, project.ID, check.ID, repository.GateItemUpdate{State: ptr(models.GateItemStateOpen)}); !errors.Is(err, repository.ErrGateNotEditable) {
		t.Errorf("an item reopened under a submitted gate: %v", err)
	}
	// A rejected gate is reworked.
	if _, err := repo.Decide(ctx, project.ID, gate.ID, false, "owner", "one more thing"); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "The one more thing"}); err != nil {
		t.Errorf("an item added to a rejected gate: %v", err)
	}

	// The item outlives its source ticket, and goes with its gate.
	exec(t, `DELETE FROM tickets WHERE id = $1`, ticket)
	if got, err := repo.GetItem(ctx, project.ID, check.ID); err != nil || got.SourceTicketID != nil || got.SourceTicketDisplayID != "" {
		t.Errorf("after its source ticket was deleted: %+v, %v", got, err)
	}
	exec(t, `DELETE FROM lanes WHERE id = $1`, lane.ID)
	if n := count(t, `SELECT count(*) FROM gate_items WHERE gate_id = $1`, gate.ID); n != 0 {
		t.Errorf("%d items outlived their gate's lane", n)
	}
}

func TestGateSubmitAndDecide(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane := newLane(t, project.ID)
	gate := newGate(t, project.ID, lane.ID)
	logCount := func() int { return count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, lane.ID) }

	// Only a lane that is being worked reaches its gate.
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "coord"); !errors.Is(err, repository.ErrLaneNotActive) {
		t.Fatalf("submit the gate of a planned lane: %v", err)
	}
	// A gate that was not submitted is not decided.
	if _, err := repo.Decide(ctx, project.ID, gate.ID, true, "owner", ""); !errors.Is(err, repository.ErrGateNotSubmitted) {
		t.Fatalf("decide an open gate: %v", err)
	}
	if logCount() != 0 {
		t.Error("a refused write left a lane log entry")
	}
	exec(t, `UPDATE lanes SET status = 'active', started_at = NOW() WHERE id = $1`, lane.ID)
	if _, err := repo.Submit(ctx, other.ID, gate.ID, "e", "", "x"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project submitted the gate: %v", err)
	}
	if _, err := repo.Decide(ctx, other.ID, gate.ID, true, "x", ""); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project decided the gate: %v", err)
	}

	submitted, err := repo.Submit(ctx, project.ID, gate.ID, "## Evidence\n\nAll green.", "", "coord")
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Status != models.GateStatusSubmitted || submitted.Round != 1 || submitted.Evidence != "## Evidence\n\nAll green." ||
		submitted.SubmittedBy != "coord" || submitted.SubmittedAt == nil || submitted.DecidedAt != nil {
		t.Errorf("submitted: %+v", submitted)
	}
	if laneStatus(t, lane.ID) != "at_gate" {
		t.Errorf("the lane is %s after its gate was submitted, want at_gate", laneStatus(t, lane.ID))
	}
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "again", "", "coord"); !errors.Is(err, repository.ErrGateNotEditable) {
		t.Errorf("a second submission: %v", err)
	}

	// Rejecting returns the lane to active and keeps the decision on the gate.
	rejected, err := repo.Decide(ctx, project.ID, gate.ID, false, "owner", "the suite is red")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != models.GateStatusRejected || rejected.DecidedBy != "owner" || rejected.DecidedAt == nil ||
		rejected.DecisionNotes != "the suite is red" || rejected.Round != 1 {
		t.Errorf("rejected: %+v", rejected)
	}
	if laneStatus(t, lane.ID) != "active" {
		t.Errorf("the lane is %s after its gate was rejected, want active", laneStatus(t, lane.ID))
	}
	if _, err := repo.Decide(ctx, project.ID, gate.ID, true, "owner", ""); !errors.Is(err, repository.ErrGateNotSubmitted) {
		t.Errorf("a second decision: %v", err)
	}

	// The same gate is submitted again. It still says how the last round ended.
	again, err := repo.Submit(ctx, project.ID, gate.ID, "Fixed.", "", "coord-2")
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != gate.ID || again.Status != models.GateStatusSubmitted || again.Round != 2 || again.Evidence != "Fixed." ||
		again.SubmittedBy != "coord-2" || again.DecisionNotes != "the suite is red" || again.DecidedBy != "owner" {
		t.Errorf("submitted again: %+v", again)
	}
	if !again.SubmittedAt.After(*again.DecidedAt) && !again.SubmittedAt.Equal(*again.DecidedAt) {
		t.Errorf("the second submission (%v) is before the rejection (%v)", again.SubmittedAt, again.DecidedAt)
	}

	// A lane taken out of at_gate by hand is not closed by a late decision.
	exec(t, `UPDATE lanes SET status = 'active' WHERE id = $1`, lane.ID)
	if _, err := repo.Decide(ctx, project.ID, gate.ID, true, "owner", ""); !errors.Is(err, repository.ErrLaneNotAtGate) {
		t.Errorf("decide while the lane is not at its gate: %v", err)
	}
	exec(t, `UPDATE lanes SET status = 'at_gate' WHERE id = $1`, lane.ID)

	entries := logCount()
	approved, err := repo.Decide(ctx, project.ID, gate.ID, true, "owner", "good")
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != models.GateStatusApproved || approved.DecisionNotes != "good" || approved.Round != 2 {
		t.Errorf("approved: %+v", approved)
	}
	if n := count(t, `SELECT count(*) FROM lanes WHERE id = $1 AND status = 'closed' AND closed_at IS NOT NULL`, lane.ID); n != 1 {
		t.Errorf("the lane is %s after its gate was approved, want closed with closed_at", laneStatus(t, lane.ID))
	}
	// Approved is final.
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "coord"); !errors.Is(err, repository.ErrGateNotEditable) {
		t.Errorf("submit an approved gate: %v", err)
	}
	if _, err := repo.Decide(ctx, project.ID, gate.ID, false, "owner", ""); !errors.Is(err, repository.ErrGateNotSubmitted) {
		t.Errorf("decide an approved gate: %v", err)
	}

	// The lane log holds every round: two submissions, a rejection, an approval.
	if logCount() != entries+1 {
		t.Errorf("the approval wrote %d lane log entries, want 1", logCount()-entries)
	}
	log, _, err := repository.NewLaneLogRepo(pool(t)).ListByLane(ctx, lane.ID, []models.LaneLogKind{models.LaneLogKindStatus},
		models.PaginationParams{Page: 1, PerPage: 20})
	if err != nil || len(log) != 4 {
		t.Fatalf("the lane log has %d status entries, want 4: %v", len(log), err)
	}
	var events []string
	for i := len(log) - 1; i >= 0; i-- {
		metadata := log[i].Metadata.(map[string]any)
		events = append(events, metadata["event"].(string))
		if metadata["gate"] != gate.DisplayID || metadata["gate_id"] != gate.ID.String() {
			t.Errorf("entry %q names gate %v %v", log[i].Message, metadata["gate"], metadata["gate_id"])
		}
	}
	if strings.Join(events, ",") != "gate_submitted,gate_rejected,gate_submitted,gate_approved" {
		t.Errorf("the lane log's gate events are %v", events)
	}
	rejection := log[2]
	if rejection.Reason != "the suite is red" || rejection.Message != "Gate "+gate.DisplayID+" rejected (round 1): lane "+lane.DisplayID+" at_gate -> active" {
		t.Errorf("the rejection's entry: %q, reason %q", rejection.Message, rejection.Reason)
	}
	if metadata := rejection.Metadata.(map[string]any); metadata["actor"] != "owner" || metadata["round"] != float64(1) ||
		metadata["from"] != "at_gate" || metadata["to"] != "active" {
		t.Errorf("the rejection's metadata: %v", metadata)
	}

	// Once the gate is approved the lane may open another; it gets the next seq.
	exec(t, `UPDATE lanes SET status = 'active', closed_at = NULL WHERE id = $1`, lane.ID)
	if next := newGate(t, project.ID, lane.ID); next.Seq != 2 || next.DisplayID != lane.DisplayID+"-G2" {
		t.Errorf("the lane's second gate is %d %q", next.Seq, next.DisplayID)
	}
}

// TestGateSubmitAtGate submits the gate of a lane that was moved to at_gate
// by hand, before it had a gate: the lane stays where it is.
func TestGateSubmitAtGate(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project := newProject(t, true)
	lane := activeLane(t, project.ID)
	exec(t, `UPDATE lanes SET status = 'at_gate' WHERE id = $1`, lane.ID)
	gate := newGate(t, project.ID, lane.ID)
	if _, err := repo.Submit(ctx, project.ID, gate.ID, "", "", ""); err != nil {
		t.Fatal(err)
	}
	var message string
	var actor *string
	if err := pool(t).QueryRow(ctx,
		`SELECT message, metadata->>'actor' FROM lane_log WHERE lane_id = $1`, lane.ID).Scan(&message, &actor); err != nil {
		t.Fatal(err)
	}
	if message != "Gate "+gate.DisplayID+" submitted (round 1)" || actor != nil {
		t.Errorf("the entry is %q with actor %v", message, actor)
	}
}

// TestGateConcurrentWrites sends the same write many times at once: one wins.
func TestGateConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGateRepo(pool(t))
	project := newProject(t, true)
	const callers = 8

	race := func(call func(i int) error) (won int, refusals []error) {
		var wg sync.WaitGroup
		errs := make([]error, callers)
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errs[i] = call(i)
			}(i)
		}
		wg.Wait()
		for _, err := range errs {
			if err == nil {
				won++
			} else {
				refusals = append(refusals, err)
			}
		}
		return won, refusals
	}
	allAre := func(refusals []error, want error) bool {
		for _, err := range refusals {
			if !errors.Is(err, want) {
				return false
			}
		}
		return true
	}

	lane := activeLane(t, project.ID)
	won, refusals := race(func(int) error { return repo.Create(ctx, project.ID, lane.ID, &models.Gate{Title: "g"}) })
	if won != 1 || !allAre(refusals, repository.ErrLaneHasGate) {
		t.Fatalf("%d gates were opened on the lane at once: %v", won, refusals)
	}
	gates, _ := repo.ListByLane(ctx, lane.ID)
	gate := gates[0]

	won, refusals = race(func(int) error { _, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "c"); return err })
	if won != 1 || !allAre(refusals, repository.ErrGateNotEditable) {
		t.Fatalf("%d submissions won: %v", won, refusals)
	}
	won, refusals = race(func(i int) error { _, err := repo.Decide(ctx, project.ID, gate.ID, i%2 == 0, "owner", "n"); return err })
	if won != 1 || !allAre(refusals, repository.ErrGateNotSubmitted) {
		t.Fatalf("%d decisions won: %v", won, refusals)
	}
	if g, _ := repo.GetByID(ctx, project.ID, gate.ID); g.Round != 1 {
		t.Errorf("round = %d after one submission", g.Round)
	}
	if n := count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, lane.ID); n != 2 {
		t.Errorf("%d lane log entries for one submission and one decision", n)
	}

	// An item added while the gate is being submitted either lands before the
	// submission, which is then refused, or is refused itself: a submitted
	// gate never has an open item.
	for round := 0; round < 5; round++ {
		lane := activeLane(t, project.ID)
		gate := newGate(t, project.ID, lane.ID)
		race(func(i int) error {
			if i%2 == 0 {
				return repo.AddItem(ctx, project.ID, gate.ID, &models.GateItem{Text: "late"})
			}
			_, err := repo.Submit(ctx, project.ID, gate.ID, "e", "", "c")
			return err
		})
		if n := count(t, `SELECT count(*) FROM gates g WHERE g.id = $1 AND g.status = 'submitted'
			AND EXISTS (SELECT 1 FROM gate_items i WHERE i.gate_id = g.id AND i.state = 'open')`, gate.ID); n != 0 {
			t.Fatal("a gate was submitted with an open item")
		}
	}
}

// TestGateConstraints writes rows the repository never would, to see that
// the database refuses them.
func TestGateConstraints(t *testing.T) {
	ctx := context.Background()
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	gate := newGate(t, project.ID, lane.ID)
	item := &models.GateItem{Text: "x"}
	if err := repository.NewGateRepo(pool(t)).AddItem(ctx, project.ID, gate.ID, item); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		sql  string
		arg  uuid.UUID
		code string
	}{
		"an unknown gate status":           {`UPDATE gates SET status = 'withdrawn' WHERE id = $1`, gate.ID, "23514"},
		"submitted without a submission":   {`UPDATE gates SET status = 'submitted' WHERE id = $1`, gate.ID, "23514"},
		"submitted with round 0":           {`UPDATE gates SET status = 'submitted', submitted_by = 'c', submitted_at = NOW() WHERE id = $1`, gate.ID, "23514"},
		"open with a round":                {`UPDATE gates SET round = 1 WHERE id = $1`, gate.ID, "23514"},
		"approved without a decision":      {`UPDATE gates SET status = 'approved', round = 1, submitted_by = 'c', submitted_at = NOW() WHERE id = $1`, gate.ID, "23514"},
		"a decision without who":           {`UPDATE gates SET status = 'rejected', round = 1, submitted_by = 'c', submitted_at = NOW(), decided_at = NOW() WHERE id = $1`, gate.ID, "23514"},
		"open with a decision":             {`UPDATE gates SET decided_by = 'o', decided_at = NOW() WHERE id = $1`, gate.ID, "23514"},
		"two gates with one seq":           {`INSERT INTO gates (project_id, lane_id, seq, title, status, round, submitted_by, submitted_at, decided_by, decided_at) SELECT project_id, lane_id, seq, 't', 'approved', 1, 'c', NOW(), 'o', NOW() FROM gates WHERE id = $1`, gate.ID, "23505"},
		"two unapproved gates on a lane":   {`INSERT INTO gates (project_id, lane_id, seq, title) SELECT project_id, lane_id, 2, 't' FROM gates WHERE id = $1`, gate.ID, "23505"},
		"a gate on no lane":                {`INSERT INTO gates (project_id, lane_id, seq, title) SELECT project_id, gen_random_uuid(), 1, 't' FROM gates WHERE id = $1`, gate.ID, "23503"},
		"an unknown item state":            {`UPDATE gate_items SET state = 'skipped' WHERE id = $1`, item.ID, "23514"},
		"done without who":                 {`UPDATE gate_items SET state = 'done' WHERE id = $1`, item.ID, "23514"},
		"waived without a note":            {`UPDATE gate_items SET state = 'waived', resolved_by = 'c', resolved_at = NOW() WHERE id = $1`, item.ID, "23514"},
		"a note on an item not waived":     {`UPDATE gate_items SET waive_note = 'n' WHERE id = $1`, item.ID, "23514"},
		"open with a resolution":           {`UPDATE gate_items SET resolved_by = 'c', resolved_at = NOW() WHERE id = $1`, item.ID, "23514"},
		"an item on no gate":               {`INSERT INTO gate_items (gate_id, text) SELECT gen_random_uuid(), 't' FROM gate_items WHERE id = $1`, item.ID, "23503"},
		"an item from a ticket not there":  {`UPDATE gate_items SET source_ticket_id = gen_random_uuid() WHERE id = $1`, item.ID, "23503"},
		"a lane requiring its own gate":    {`UPDATE lanes SET requires_gate_id = $1 WHERE id = (SELECT lane_id FROM gates WHERE id = $1)`, gate.ID, "23514"},
		"a gate deleted from under a lane": {`WITH waiting AS (INSERT INTO lanes (project_id, number, name, requires_gate_id) SELECT project_id, 99, 'w', id FROM gates WHERE id = $1) DELETE FROM gates WHERE id = $1`, gate.ID, "23503"},
	} {
		if _, err := pool(t).Exec(ctx, c.sql, c.arg); pgCode(err) != c.code {
			t.Errorf("%s: %v, want SQLSTATE %s", name, err, c.code)
		}
	}
}

func TestLaneRequiredGate(t *testing.T) {
	ctx := context.Background()
	lanes, gates := repository.NewLaneRepo(pool(t)), repository.NewGateRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	first := activeLane(t, project.ID)
	gate := newGate(t, project.ID, first.ID)
	foreign := newGate(t, other.ID, newLane(t, other.ID).ID)

	// A lane is created requiring the gate of another lane of its project.
	second := &models.Lane{Name: "Phase 4", RequiresGateID: &gate.ID}
	if err := lanes.Create(ctx, project.ID, second); err != nil {
		t.Fatal(err)
	}
	if got, _ := lanes.GetByID(ctx, project.ID, second.ID); got.RequiresGateID == nil || *got.RequiresGateID != gate.ID {
		t.Errorf("the lane requires %v, want %s", got.RequiresGateID, gate.ID)
	}
	for name, id := range map[string]uuid.UUID{"a gate that does not exist": uuid.New(), "another project's gate": foreign.ID} {
		err := lanes.Create(ctx, project.ID, &models.Lane{Name: "x", RequiresGateID: &id})
		if !errors.Is(err, repository.ErrRequiredGateInvalid) {
			t.Errorf("a lane created requiring %s: %v", name, err)
		}
		if _, err := lanes.SetRequiredGate(ctx, project.ID, second.ID, &id); !errors.Is(err, repository.ErrRequiredGateInvalid) {
			t.Errorf("a lane told to require %s: %v", name, err)
		}
	}
	// A refused lane gave its number back.
	if next := newLane(t, project.ID); next.Number != 3 {
		t.Errorf("the lane after two refused ones is number %d, want 3", next.Number)
	}

	// The requirement is set, changed and lifted while the lane is planned.
	third := newLane(t, project.ID)
	ownGate := newGate(t, project.ID, third.ID)
	if _, err := lanes.SetRequiredGate(ctx, project.ID, third.ID, &ownGate.ID); !errors.Is(err, repository.ErrRequiredGateInvalid) {
		t.Errorf("a lane told to require its own gate: %v", err)
	}
	set, err := lanes.SetRequiredGate(ctx, project.ID, third.ID, &gate.ID)
	if err != nil || set.RequiresGateID == nil || *set.RequiresGateID != gate.ID || set.LastHeartbeatAt == nil {
		t.Fatalf("SetRequiredGate = %+v, %v", set, err)
	}
	waiting, err := lanes.ListRequiring(ctx, gate.ID)
	if err != nil || len(waiting) != 2 || waiting[0].ID != second.ID || waiting[1].ID != third.ID {
		t.Errorf("ListRequiring = %+v, %v; want the two waiting lanes in number order", waiting, err)
	}
	if lifted, err := lanes.SetRequiredGate(ctx, project.ID, third.ID, nil); err != nil || lifted.RequiresGateID != nil {
		t.Errorf("lifting the requirement: %+v, %v", lifted, err)
	}
	// Not once it has started, and not through another project.
	if _, err := lanes.SetRequiredGate(ctx, project.ID, first.ID, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("an active lane's requirement was changed: %v", err)
	}
	if _, err := lanes.SetRequiredGate(ctx, other.ID, second.ID, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project changed the requirement: %v", err)
	}

	// What the service reads before starting a lane: the required gate's status.
	required, err := gates.GetByID(ctx, project.ID, *second.RequiresGateID)
	if err != nil || required.Status == models.GateStatusApproved {
		t.Fatalf("the required gate: %+v, %v", required, err)
	}
	if _, err := gates.Submit(ctx, project.ID, gate.ID, "e", "", "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := gates.Decide(ctx, project.ID, gate.ID, true, "owner", ""); err != nil {
		t.Fatal(err)
	}
	if required, _ := gates.GetByID(ctx, project.ID, gate.ID); required.Status != models.GateStatusApproved {
		t.Errorf("the required gate is %s after approval", required.Status)
	}

	// A gate a lane waits on cannot be deleted from under it; the whole
	// project can still go.
	if _, err := pool(t).Exec(ctx, `DELETE FROM lanes WHERE id = $1`, first.ID); pgCode(err) != "23503" {
		t.Errorf("the lane whose gate another lane requires was deleted: %v", err)
	}
	exec(t, `DELETE FROM projects WHERE id = $1`, project.ID)
	if n := count(t, `SELECT count(*) FROM gates WHERE project_id = $1`, project.ID); n != 0 {
		t.Errorf("%d gates outlived their project", n)
	}
}

func TestGateDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	gates, lanes := repository.NewGateRepo(closedPool(t)), repository.NewLaneRepo(closedPool(t))
	id := uuid.New()
	for name, err := range map[string]error{
		"Create":      gates.Create(ctx, id, id, &models.Gate{}),
		"AddItem":     gates.AddItem(ctx, id, id, &models.GateItem{}),
		"GetByID":     errOf(gates.GetByID(ctx, id, id)),
		"GetBySeq":    errOf(gates.GetBySeq(ctx, id, 1)),
		"ListByLane":  errOf(gates.ListByLane(ctx, id)),
		"ListByLanes": errOf(gates.ListByLanes(ctx, []uuid.UUID{id})),
		"List":        errOf(gates.List(ctx, id, nil)),
		"Awaiting":    errOf(gates.ListAwaitingOwner(ctx, id)),
		"Submit":      errOf(gates.Submit(ctx, id, id, "", "", "")),
		"Decide":      errOf(gates.Decide(ctx, id, id, true, "", "")),
		"GetItem":     errOf(gates.GetItem(ctx, id, id)),
		"ListItems":   errOf(gates.ListItems(ctx, id)),
		"ItemsByGate": errOf(gates.ListItemsByGates(ctx, []uuid.UUID{id})),
		"UpdateItem":  errOf(gates.UpdateItem(ctx, id, id, repository.GateItemUpdate{})),
		"SetRequired": errOf(lanes.SetRequiredGate(ctx, id, id, nil)),
		"Requiring":   errOf(lanes.ListRequiring(ctx, id)),
	} {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s on a closed pool: %v", name, err)
		}
	}
}

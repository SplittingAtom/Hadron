package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// GateService holds the rules of lane gates: what a gate and its checklist
// take, when a gate may be submitted, and what the owner's decision needs.
//
// A gate is where a lane ends. Agents open it, fill its checklist and submit
// it with evidence; the owner approves it, which closes the lane, or rejects
// it, which returns the lane to active. Whether a caller is the owner is not
// decided here: the decide route is mounted behind the owner-key guard.
//
// The repository writes the lane log entry of a submission, a withdrawal and
// a decision in the transaction of the change. This service writes the
// entries for the rest (a gate opened, an item added, waived or reopened),
// and every gate write sets the lane's heartbeat.
type GateService struct {
	lanes *LaneService
	gates *repository.GateRepo
	waves *repository.WaveRepo
	runs  *repository.AgentRunRepo
	log   *repository.LaneLogRepo

	tx         *repository.Transactor
	benchmarks *BenchmarkService
}

func NewGateService(lanes *LaneService, gates *repository.GateRepo, waves *repository.WaveRepo, runs *repository.AgentRunRepo, log *repository.LaneLogRepo) *GateService {
	return &GateService{lanes: lanes, gates: gates, waves: waves, runs: runs, log: log}
}

// WithBenchmarks makes gates look at the project's benchmarks.
func (s *GateService) WithBenchmarks(tx *repository.Transactor, benchmarks *BenchmarkService) *GateService {
	s.tx, s.benchmarks, s.lanes.benchmarks = tx, benchmarks, benchmarks
	return s
}

// Why a gate refuses a write because of the state it is in. Handlers answer
// 409 with the code.
const (
	GateRefusalLaneHasGate  = "LANE_HAS_GATE"
	GateRefusalNotEditable  = "GATE_NOT_EDITABLE"
	GateRefusalNotSubmitted = "GATE_NOT_SUBMITTED"
	// GateRefusalSubmissionChanged: a mark is for an earlier submission.
	GateRefusalSubmissionChanged = "SUBMISSION_CHANGED"
	// GateRefusalAcceptance: an approval while the user acceptance list is
	// not complete.
	GateRefusalAcceptance = "ACCEPTANCE_INCOMPLETE"
	// GateRefusalBenchmarkFlagged: an approval while a benchmark is worse or
	// over target and not accepted. GateRefusalBenchmarksMissing: one while a
	// benchmark has no result for the version, and no reason is given.
	GateRefusalBenchmarkFlagged  = "BENCHMARK_FLAGGED"
	GateRefusalBenchmarksMissing = "BENCHMARK_RESULTS_MISSING"
)

// GateStateError reports that a gate, or its lane, is not in a state that
// allows the request: the lane has a gate already, the gate is with the owner
// or approved and takes no change, or it is not submitted and cannot be
// decided or withdrawn. Of two requests that race, the one that loses gets
// one of these.
type GateStateError struct {
	// Refusal is one of the GateRefusal constants.
	Refusal string
	Message string
}

func (e *GateStateError) Error() string { return e.Message }

// ResolveGate finds a gate of the project by its UUID or its display id, or
// gives pgx.ErrNoRows.
func (s *GateService) ResolveGate(ctx context.Context, projectID uuid.UUID, raw string) (*models.Gate, error) {
	return s.lanes.ResolveGate(ctx, projectID, raw)
}

// Detail returns a gate with its checklist and the lanes that wait on it.
func (s *GateService) Detail(ctx context.Context, gate *models.Gate) (*models.GateDetail, error) {
	details, err := s.lanes.gateDetails(ctx, []models.Gate{*gate})
	if err != nil {
		return nil, err
	}
	return &details[0], nil
}

// read returns the gate as it is now, with its checklist.
func (s *GateService) read(ctx context.Context, projectID, gateID uuid.UUID) (*models.GateDetail, error) {
	gate, err := s.gates.GetByID(ctx, projectID, gateID)
	if err != nil {
		return nil, err
	}
	return s.Detail(ctx, gate)
}

// LaneGates returns a lane's gates in seq order, each with its checklist.
func (s *GateService) LaneGates(ctx context.Context, lane *models.Lane) ([]models.GateDetail, error) {
	gates, err := s.gates.ListByLane(ctx, lane.ID)
	if err != nil {
		return nil, err
	}
	return s.lanes.gateDetails(ctx, gates)
}

// note writes a server-made entry about a gate to its lane's log.
func (s *GateService) note(ctx context.Context, gate *models.Gate, event, message, reason, actor string, fields map[string]any) error {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["event"] = event
	fields["gate"] = gate.DisplayID
	fields["gate_id"] = gate.ID.String()
	return s.log.AppendTouching(ctx, &models.LaneLogEntry{
		LaneID:   gate.LaneID,
		Kind:     models.LaneLogKindNote,
		Message:  message,
		Reason:   reason,
		Metadata: withActor(actor, fields),
	})
}

// notEditable words the refusal of a change to a gate that is with the owner
// or approved.
func notEditable(gate *models.Gate, what string) error {
	why := "it is with the owner: the checklist and the evidence are what the owner is deciding on. Withdraw it with POST /gates/{id}/withdraw to change it"
	if gate.Status == models.GateStatusApproved {
		why = "an approved gate is final"
	}
	return &GateStateError{Refusal: GateRefusalNotEditable,
		Message: fmt.Sprintf("gate %s is %s and %s: %s", gate.DisplayID, gate.Status, what, why)}
}

// Create opens a gate on a lane. A lane has one gate at a time, and a closed
// or abandoned lane takes none.
func (s *GateService) Create(ctx context.Context, lane *models.Lane, req models.CreateGateRequest, actor string) (*models.GateDetail, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, &InvalidFieldError{Field: "title", Message: "a gate needs a title: what the owner is asked to approve"}
	}
	req.Title = title
	if err := firstError(checkLengths(req), CheckActor(actor)); err != nil {
		return nil, err
	}

	gate := &models.Gate{Title: title, CreatedBy: actor}
	err := s.gates.Create(ctx, lane.ProjectID, lane.ID, gate)
	switch {
	case errors.Is(err, repository.ErrLaneClosed):
		return nil, fmt.Errorf("lane %s is closed or abandoned: a finished lane takes no gate", lane.DisplayID)
	case errors.Is(err, repository.ErrLaneHasGate):
		message := fmt.Sprintf("lane %s already has a gate", lane.DisplayID)
		if existing, listErr := s.gates.ListByLane(ctx, lane.ID); listErr == nil {
			for _, g := range existing {
				if g.Status != models.GateStatusApproved {
					message = fmt.Sprintf("lane %s already has gate %s (%s): a lane has one gate at a time; add items to that one", lane.DisplayID, g.DisplayID, g.Status)
				}
			}
		}
		return nil, &GateStateError{Refusal: GateRefusalLaneHasGate, Message: message}
	case err != nil:
		return nil, err
	}
	if err := s.note(ctx, gate, "gate_created", fmt.Sprintf("Gate %s opened: %s", gate.DisplayID, gate.Title), "", actor, nil); err != nil {
		return nil, err
	}
	return s.Detail(ctx, gate)
}

// AddItem adds an open item to the checklist of an open or rejected gate.
// Any agent may: an item says what a ticket found that the gate must not
// pass without.
func (s *GateService) AddItem(ctx context.Context, gate *models.Gate, req models.AddGateItemRequest, actor string) (*models.GateItem, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, &InvalidFieldError{Field: "text", Message: "an item needs a text: what has to be true, done or decided"}
	}
	if err := CheckActor(actor); err != nil {
		return nil, err
	}
	item := &models.GateItem{Text: text, Kind: req.Kind, CreatedBy: actor}
	if strings.TrimSpace(req.SourceTicket) != "" {
		ticket, err := s.lanes.ticketRef(ctx, gate.ProjectID, "source_ticket", req.SourceTicket)
		if err != nil {
			return nil, err
		}
		item.SourceTicketID = &ticket.ID
	}

	err := s.gates.AddItem(ctx, gate.ProjectID, gate.ID, item)
	switch {
	case errors.Is(err, repository.ErrGateNotEditable):
		return nil, notEditable(s.current(ctx, gate), "takes no new item")
	case errors.Is(err, repository.ErrGateItemSourceTicket):
		return nil, &InvalidFieldError{Field: "source_ticket", Message: "no ticket " + strings.TrimSpace(req.SourceTicket)}
	case err != nil:
		return nil, err
	}

	fields := map[string]any{"item_id": item.ID.String(), "kind": string(item.Kind)}
	if item.SourceTicketDisplayID != "" {
		fields["ticket"] = item.SourceTicketDisplayID
	}
	message := fmt.Sprintf("Gate %s: item added (%s): %s", gate.DisplayID, item.Kind, item.Text)
	if err := s.note(ctx, gate, "gate_item_added", message, "", actor, fields); err != nil {
		return nil, err
	}
	return item, nil
}

// current reads the gate again, for a refusal that names the status a racing
// request left it in. The gate as the caller had it is the fallback.
func (s *GateService) current(ctx context.Context, gate *models.Gate) *models.Gate {
	if now, err := s.gates.GetByID(ctx, gate.ProjectID, gate.ID); err == nil {
		return now
	}
	return gate
}

// UpdateItem changes a checklist item: marks it done, waives it with a note,
// reopens it, or corrects its text or kind. An item of a submitted or
// approved gate does not change.
func (s *GateService) UpdateItem(ctx context.Context, projectID, itemID uuid.UUID, req models.UpdateGateItemRequest, actor string) (*models.GateItem, error) {
	item, err := s.gates.GetItem(ctx, projectID, itemID)
	if err != nil {
		return nil, err
	}
	gate, err := s.gates.GetByID(ctx, projectID, item.GateID)
	if err != nil {
		return nil, err
	}

	if req.State == nil && req.Text == nil && req.Kind == nil {
		return nil, fmt.Errorf("nothing to change: send state (done, waived or open), text or kind")
	}
	update := repository.GateItemUpdate{State: req.State, Kind: req.Kind, ResolvedBy: actor}
	if req.Text != nil {
		text := strings.TrimSpace(*req.Text)
		if text == "" {
			return nil, &InvalidFieldError{Field: "text", Message: "an item needs a text"}
		}
		update.Text = &text
	}
	note := strings.TrimSpace(req.WaiveNote)
	waiving := req.State != nil && *req.State == models.GateItemStateWaived
	switch {
	case waiving && note == "":
		return nil, &InvalidFieldError{Field: "waive_note", Message: "a waived item needs a note: say why the gate may pass without it"}
	case !waiving && note != "":
		return nil, &InvalidFieldError{Field: "waive_note", Message: "a note goes with state waived, and this request does not waive the item"}
	}
	update.WaiveNote = note
	if err := CheckActor(actor); err != nil {
		return nil, err
	}

	updated, err := s.gates.UpdateItem(ctx, projectID, itemID, update)
	switch {
	case errors.Is(err, repository.ErrGateNotEditable):
		return nil, notEditable(s.current(ctx, gate), "its items do not change")
	case errors.Is(err, repository.ErrWaiveNoteRequired):
		return nil, &InvalidFieldError{Field: "waive_note", Message: "a waived item needs a note: say why the gate may pass without it"}
	case err != nil:
		return nil, err
	}

	// The log keeps the changes a reader of the lane has to know about: an
	// item the gate passed without, and one that was resolved and is open
	// again. Done is on the item itself.
	fields := map[string]any{"item_id": updated.ID.String(), "kind": string(updated.Kind)}
	switch {
	case waiving:
		err = s.note(ctx, gate, "gate_item_waived", fmt.Sprintf("Gate %s: item waived: %s", gate.DisplayID, updated.Text), note, actor, fields)
	case req.State != nil && *req.State == models.GateItemStateOpen && item.State != models.GateItemStateOpen:
		fields["from"] = string(item.State)
		err = s.note(ctx, gate, "gate_item_reopened", fmt.Sprintf("Gate %s: item reopened (was %s): %s", gate.DisplayID, item.State, updated.Text), "", actor, fields)
	}
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// openItems lists the gate's items that are neither done nor waived, each
// with its place in the checklist and its id.
func (s *GateService) openItems(ctx context.Context, gate *models.Gate) ([]string, error) {
	items, err := s.gates.ListItems(ctx, gate.ID)
	if err != nil {
		return nil, err
	}
	var open []string
	for i, item := range items {
		if item.State == models.GateItemStateOpen {
			open = append(open, fmt.Sprintf("%d. %q (%s, id %s)", i+1, item.Text, item.Kind, item.ID))
		}
	}
	return open, nil
}

func itemsOpenError(gate *models.Gate, open []string) error {
	noun := "items"
	if len(open) == 1 {
		noun = "item"
	}
	return fmt.Errorf("gate %s has %d open %s: %s; mark each done or waive it with a note (PATCH /gate-items/{id}) before submitting",
		gate.DisplayID, len(open), noun, strings.Join(open, "; "))
}

// unfinishedRefusal words the repository's refusal of a submission or an
// approval over work the lane still has going on. Approving a gate closes
// its lane, so both follow the rules of closing a lane.
func unfinishedRefusal(gate *models.Gate, verb, after string, u repository.Unfinished) error {
	what, do := describeUnfinished(u, "", "")
	return fmt.Errorf("gate %s cannot be %s while lane %s has %s; approving the gate closes the lane, so %s first%s",
		gate.DisplayID, verb, gate.LaneDisplayID, what, do, after)
}

// Submit asks the owner to decide. The gate needs evidence, a checklist with
// no open item, and a lane with nothing left going on: approving closes the
// lane, so the owner is not asked while a wave is open, a run or a deploy is
// running, or a decision about the lane or its tickets is open. The lane
// moves to at_gate.
func (s *GateService) Submit(ctx context.Context, gate *models.Gate, req models.SubmitGateRequest, actor string) (*models.GateDetail, error) {
	evidence, version := strings.TrimSpace(req.Evidence), strings.TrimSpace(req.Version)
	if evidence == "" {
		return nil, &InvalidFieldError{Field: "evidence", Message: "a gate is submitted with evidence: Markdown that says what the owner should look at to decide"}
	}
	if err := firstError(checkNUL("evidence", evidence), checkLengths(models.SubmitGateRequest{Version: version}), CheckActor(actor)); err != nil {
		return nil, err
	}
	if !gate.Status.Editable() {
		return nil, notEditable(gate, "cannot be submitted")
	}
	open, err := s.openItems(ctx, gate)
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		return nil, itemsOpenError(gate, open)
	}

	// What the lane still has going on is read by the repository, in the
	// transaction of the submission.
	var unfinished *repository.UnfinishedError
	_, err = s.gates.Submit(ctx, gate.ProjectID, gate.ID, evidence, version, actor)
	switch {
	case errors.As(err, &unfinished):
		return nil, unfinishedRefusal(gate, "submitted", "", unfinished.Unfinished)
	case errors.Is(err, repository.ErrGateNotEditable):
		return nil, notEditable(s.current(ctx, gate), "cannot be submitted")
	case errors.Is(err, repository.ErrGateItemsOpen):
		// An item was added while this request was being handled.
		if open, err = s.openItems(ctx, gate); err != nil {
			return nil, err
		}
		return nil, itemsOpenError(gate, open)
	case errors.Is(err, repository.ErrLaneNotActive):
		return nil, fmt.Errorf("gate %s cannot be submitted: its lane %s is not active; a gate is submitted from an active lane (start a planned lane with POST /lanes/{id}/transition)",
			gate.DisplayID, gate.LaneDisplayID)
	case err != nil:
		return nil, err
	}
	return s.read(ctx, gate.ProjectID, gate.ID)
}

// notSubmitted words the refusal of a decision or a withdrawal of a gate
// that is not with the owner.
func notSubmitted(gate *models.Gate, what string) error {
	return &GateStateError{Refusal: GateRefusalNotSubmitted,
		Message: fmt.Sprintf("gate %s is %s: only a submitted gate is %s", gate.DisplayID, gate.Status, what)}
}

// Withdraw takes a submission back before the owner has decided, so that the
// checklist or the evidence can be changed. The gate returns to open, or to
// rejected if it was rejected before, and the lane to active.
func (s *GateService) Withdraw(ctx context.Context, gate *models.Gate, req models.WithdrawGateRequest, actor string) (*models.GateDetail, error) {
	if err := CheckActor(actor); err != nil {
		return nil, err
	}
	_, err := s.gates.Withdraw(ctx, gate.ProjectID, gate.ID, actor, strings.TrimSpace(req.Reason))
	switch {
	case errors.Is(err, repository.ErrGateNotSubmitted):
		return nil, notSubmitted(s.current(ctx, gate), "withdrawn")
	case err != nil:
		return nil, err
	}
	return s.read(ctx, gate.ProjectID, gate.ID)
}

// Decide records the owner's decision on a submitted gate. The caller must
// already have established that the request carries an owner key; decidedBy
// is that key.
//
// Approving closes the gate's lane, and is refused while the lane has work
// that started after the gate was submitted: a deploy that is running, a
// decision that was opened. It is refused too while an item of the user
// acceptance list is not marked or failed. Rejecting returns the lane to
// active and needs notes: they are what the coordinator reads to know what
// to change, and the reason of the lane log entry.
func (s *GateService) Decide(ctx context.Context, gate *models.Gate, req models.DecideGateRequest, decidedBy string) (*models.GateDetail, error) {
	approve := req.Decision == models.GateDecisionApprove
	notes, withoutResults := strings.TrimSpace(req.Notes), strings.TrimSpace(req.WithoutResults)
	if err := firstError(checkNUL("notes", notes), checkLengths(models.DecideGateRequest{WithoutResults: withoutResults})); err != nil {
		return nil, err
	}
	switch {
	case req.Decision == "":
		return nil, &InvalidFieldError{Field: "decision", Message: models.EnumMessage(req.Decision, "")}
	case !approve && notes == "":
		return nil, &InvalidFieldError{Field: "notes", Message: "a rejection needs notes: say what has to change before the gate is submitted again"}
	case !approve && withoutResults != "":
		return nil, &InvalidFieldError{Field: "without_results", Message: "goes with approve"}
	case gate.Status != models.GateStatusSubmitted:
		return nil, notSubmitted(gate, "decided")
	}

	// An approval is checked against the lane's work by the repository, in
	// the transaction of the decision.
	var unfinished *repository.UnfinishedError
	var incomplete *repository.AcceptanceIncompleteError
	err := s.decide(ctx, gate, approve, decidedBy, notes, withoutResults)
	switch {
	case errors.As(err, &unfinished):
		return nil, unfinishedRefusal(gate, "approved", ", or reject the gate with notes", unfinished.Unfinished)
	case errors.As(err, &incomplete):
		return nil, acceptanceIncomplete(gate, incomplete.Acceptance)
	case errors.Is(err, repository.ErrGateNotSubmitted):
		return nil, notSubmitted(s.current(ctx, gate), "decided")
	case errors.Is(err, repository.ErrLaneNotAtGate):
		return nil, fmt.Errorf("gate %s cannot be decided: its lane %s is not at its gate", gate.DisplayID, gate.LaneDisplayID)
	case err != nil:
		return nil, err
	}
	return s.read(ctx, gate.ProjectID, gate.ID)
}

// decide stores the decision. In a project with active benchmarks an approval
// also needs what BenchmarkService.ForGate says, read under the lock that runs
// and changes to benchmarks are stored under.
func (s *GateService) decide(ctx context.Context, gate *models.Gate, approve bool, decidedBy, notes, withoutResults string) error {
	plain := func(ctx context.Context) error {
		_, err := s.gates.Decide(ctx, gate.ProjectID, gate.ID, approve, decidedBy, notes)
		return err
	}
	if !approve {
		return plain(ctx)
	}
	need, err := s.benchmarks.ForGate(ctx, gate.ProjectID, gate.LaneID, gate.Version)
	if err != nil {
		return err
	}
	if need == nil {
		return plain(ctx)
	}
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.benchmarks.repo.LockProject(ctx, gate.ProjectID); err != nil {
			return err
		}
		// What refuses any gate comes first.
		if err := plain(ctx); err != nil {
			return err
		}
		now, err := s.gates.GetByID(ctx, gate.ProjectID, gate.ID)
		if err != nil {
			return err
		}
		need, err := s.benchmarks.ForGate(ctx, gate.ProjectID, gate.LaneID, now.Version)
		if err != nil || need == nil {
			return err
		}
		if len(need.Flagged) > 0 {
			return benchmarksFlagged(gate, need)
		}
		if len(need.Missing) == 0 {
			return s.gates.KeepApproval(ctx, gate.ID, need.Version, "")
		}
		if withoutResults == "" {
			return benchmarksMissing(gate, need)
		}
		if err := s.gates.KeepApproval(ctx, gate.ID, need.Version, withoutResults); err != nil {
			return err
		}
		return s.note(ctx, gate, "gate_approved_without_results",
			fmt.Sprintf("Gate %s was approved without benchmark results%s: %s", gate.DisplayID, ofVersion(need), missingNames(need)),
			withoutResults, decidedBy, nil)
	})
}

func ofVersion(need *models.GateBenchmarks) string {
	if need.Version == "" {
		return ""
	}
	return " of version " + need.Version
}

func missingNames(need *models.GateBenchmarks) string {
	names := make([]string, len(need.Missing))
	for i, m := range need.Missing {
		names[i] = fmt.Sprintf("%s (%s)", m.DisplayID, m.Name)
		if m.Error != "" {
			names[i] += " failed: " + clipRunes(m.Error, 200)
		}
	}
	return strings.Join(names, ", ")
}

func benchmarksMissing(gate *models.Gate, need *models.GateBenchmarks) error {
	why := fmt.Sprintf("version %s has no result in %s of %s", need.Version, need.Environment, missingNames(need))
	if need.Version == "" {
		why = fmt.Sprintf("nothing names the version being approved: no succeeded deploy of lane %s to %s is recorded with one, and none was given when the gate was submitted. Results are missing of %s",
			gate.LaneDisplayID, need.Environment, missingNames(need))
	}
	return &GateStateError{Refusal: GateRefusalBenchmarksMissing, Message: fmt.Sprintf(
		"gate %s cannot be approved yet: %s. Send the results, or approve with without_results, the reason to go without them", gate.DisplayID, why)}
}

func benchmarksFlagged(gate *models.Gate, need *models.GateBenchmarks) error {
	names := make([]string, len(need.Flagged))
	for i, f := range need.Flagged {
		names[i] = fmt.Sprintf("%s (%s) is %s in %s", f.DisplayID, f.Name, badness(models.BenchmarkVerdict{State: map[bool]models.BenchmarkState{true: models.BenchmarkWorse}[f.Worse], OverTarget: f.OverTarget}), f.Environment)
		if f.DecisionKey != "" {
			names[i] += ", decision " + f.DecisionKey
		} else {
			names[i] += ", and nobody was asked yet: the next run there, or a change to the benchmark, asks"
		}
		if f.TicketDisplayID != "" {
			names[i] += ", ticket " + f.TicketDisplayID
		}
	}
	return &GateStateError{Refusal: GateRefusalBenchmarkFlagged, Message: fmt.Sprintf(
		"gate %s cannot be approved while a benchmark is worse or over target and not accepted: %s. Each has to recover, or be accepted or given another number by answering its decision",
		gate.DisplayID, strings.Join(names, "; "))}
}

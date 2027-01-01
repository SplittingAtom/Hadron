package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// LaneService holds the rules of lanes and waves: the status flows, what a
// closed lane or wave refuses, and what each change writes to the lane log.
//
// Every write on a lane or one of its waves sets the lane's heartbeat. The
// repository does it in the statement or the transaction of the write.
type LaneService struct {
	lanes     *repository.LaneRepo
	waves     *repository.WaveRepo
	log       *repository.LaneLogRepo
	tickets   *repository.TicketRepo
	decisions *repository.DecisionRepo
	// gates is set by WithGates; see lane_gates.go.
	gates   *repository.GateRepo
	deploys *repository.DeployRepo
	// events is set by WithEvents: the milestone events a lane's detail
	// reads each ticket's stage from.
	events *repository.TicketEventRepo
}

// WithEvents gives a lane's detail each ticket's stage, latest milestone
// event and pull request.
func (s *LaneService) WithEvents(events *repository.TicketEventRepo) *LaneService {
	s.events = events
	return s
}

// WithDeploys gives a lane's detail its deploy history.
func (s *LaneService) WithDeploys(deploys *repository.DeployRepo) *LaneService {
	s.deploys = deploys
	return s
}

func NewLaneService(lanes *repository.LaneRepo, waves *repository.WaveRepo, log *repository.LaneLogRepo, tickets *repository.TicketRepo, decisions *repository.DecisionRepo) *LaneService {
	return &LaneService{lanes: lanes, waves: waves, log: log, tickets: tickets, decisions: decisions}
}

const maxLaneName = 255

// ResolveLane finds a lane of the project by its UUID or its display id. A
// lane the project does not have, and a text that is neither, give
// pgx.ErrNoRows.
func (s *LaneService) ResolveLane(ctx context.Context, projectID uuid.UUID, raw string) (*models.Lane, error) {
	ref, ok := models.ParseLaneRef(raw)
	if !ok {
		return nil, pgx.ErrNoRows
	}
	if ref.ID != nil {
		return s.lanes.GetByID(ctx, projectID, *ref.ID)
	}
	lane, err := s.lanes.GetByNumber(ctx, projectID, ref.Number)
	if err != nil {
		return nil, err
	}
	// The number is the project's; the code in the display id must be too.
	if lane.DisplayID != models.LaneDisplayID(ref.Code, ref.Number) {
		return nil, pgx.ErrNoRows
	}
	return lane, nil
}

// ResolveWave finds a wave of the project by its UUID or its display id, or
// gives pgx.ErrNoRows.
func (s *LaneService) ResolveWave(ctx context.Context, projectID uuid.UUID, raw string) (*models.Wave, error) {
	ref, ok := models.ParseWaveRef(raw)
	if !ok {
		return nil, pgx.ErrNoRows
	}
	if ref.ID != nil {
		return s.waves.GetByID(ctx, projectID, *ref.ID)
	}
	lane, err := s.lanes.GetByNumber(ctx, projectID, ref.LaneNumber)
	if err != nil {
		return nil, err
	}
	wave, err := s.waves.GetBySeq(ctx, lane.ID, ref.Seq)
	if err != nil {
		return nil, err
	}
	if wave.DisplayID != models.WaveDisplayID(ref.Code, ref.LaneNumber, ref.Seq) {
		return nil, pgx.ErrNoRows
	}
	return wave, nil
}

func checkLaneName(name string) error {
	if name == "" {
		return &InvalidFieldError{Field: "name", Message: "a lane needs a name"}
	}
	if len(name) > maxLaneName {
		return &InvalidFieldError{Field: "name", Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxLaneName, len(name))}
	}
	return nil
}

func checkCoordinator(coordinator string) error {
	if len(coordinator) > maxLaneName {
		return &InvalidFieldError{Field: "coordinator", Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxLaneName, len(coordinator))}
	}
	return nil
}

// checkSpec refuses a spec the project does not have, and a deleted one.
func (s *LaneService) checkSpec(ctx context.Context, projectID uuid.UUID, specID *uuid.UUID) error {
	if specID == nil {
		return nil
	}
	ref, err := s.tickets.GetSpecRef(ctx, projectID, *specID)
	if errors.Is(err, pgx.ErrNoRows) {
		return &InvalidFieldError{Field: "spec_id", Message: fmt.Sprintf("no spec %s in this project", *specID)}
	}
	if err != nil {
		return err
	}
	if ref.DeletedAt != nil {
		return &InvalidFieldError{Field: "spec_id", Message: fmt.Sprintf("spec %s was deleted", *specID)}
	}
	return nil
}

// CreateLane makes a planned lane. Its number is the project's next, and its
// agent cap the project's default_agent_cap unless an owner key names
// another (newLaneAgentCap).
func (s *LaneService) CreateLane(ctx context.Context, project *models.Project, req models.CreateLaneRequest, caller LaneCaller) (*models.Lane, error) {
	projectID := project.ID
	name := strings.TrimSpace(req.Name)
	if err := checkLaneName(name); err != nil {
		return nil, err
	}
	agentCap, err := newLaneAgentCap(project, req.AgentCap, caller)
	if err != nil {
		return nil, err
	}
	coordinator := strings.TrimSpace(req.Coordinator)
	if err := checkCoordinator(coordinator); err != nil {
		return nil, err
	}
	if err := s.checkSpec(ctx, projectID, req.SpecID); err != nil {
		return nil, err
	}

	lane := &models.Lane{Name: name, Goal: req.Goal, SpecID: req.SpecID, Coordinator: coordinator, AgentCap: agentCap}
	if strings.TrimSpace(req.RequiresGateID) != "" {
		gate, err := s.requiredGate(ctx, projectID, nil, req.RequiresGateID)
		if err != nil {
			return nil, err
		}
		lane.RequiresGateID = &gate.ID
	}
	if err := s.lanes.Create(ctx, projectID, lane); err != nil {
		if errors.Is(err, repository.ErrProjectCodeRequired) {
			return nil, fmt.Errorf("this project has no code, and lane display ids are built from it: set one with PATCH on the project first")
		}
		return nil, requiredGateRefusal(err)
	}
	if err := s.lanes.Touch(ctx, projectID, lane.ID); err != nil {
		return nil, err
	}
	return s.lanes.GetByID(ctx, projectID, lane.ID)
}

// ListLanes returns a page of the project's lanes, without their waves. With
// words it returns the lanes that have each of them in the name or goal.
func (s *LaneService) ListLanes(ctx context.Context, projectID uuid.UUID, statuses []models.LaneStatus, words []string, params models.PaginationParams) ([]models.Lane, int, error) {
	return s.lanes.ListPage(ctx, projectID, statuses, words, params)
}

// LaneDetail returns a lane with its waves in order, each with its tickets in
// rank order, and the deploys of its waves, newest first.
func (s *LaneService) LaneDetail(ctx context.Context, lane *models.Lane) (*models.LaneDetail, error) {
	waves, err := s.waves.ListByLane(ctx, lane.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(waves))
	for i, w := range waves {
		ids[i] = w.ID
	}
	tickets, err := s.waves.ListTicketRefs(ctx, ids)
	if err != nil {
		return nil, err
	}
	detail := &models.LaneDetail{Lane: *lane, Waves: make([]models.WaveDetail, len(waves)), Deploys: []models.Deploy{}}
	if err := s.fillPipeline(ctx, lane.ProjectID, tickets); err != nil {
		return nil, err
	}
	for i, w := range waves {
		detail.Waves[i] = models.WaveDetail{Wave: w, Tickets: tickets[w.ID]}
	}
	if s.deploys != nil {
		if detail.Deploys, err = s.deploys.ListByLane(ctx, lane.ID); err != nil {
			return nil, err
		}
	}
	if err := s.laneGates(ctx, lane, detail); err != nil {
		return nil, err
	}
	return detail, nil
}

// fillPipeline sets, on each ticket of the waves, its stage, the milestone
// event the stage is read from and its pull request. The stage is derived as
// a ticket read derives it (models.DeriveStage), from three queries however
// many tickets there are.
func (s *LaneService) fillPipeline(ctx context.Context, projectID uuid.UUID, byWave map[uuid.UUID][]models.WaveTicketRef) error {
	if s.events == nil {
		return nil
	}
	var ids []uuid.UUID
	for _, refs := range byWave {
		for _, t := range refs {
			ids = append(ids, t.TicketID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	latest, err := s.events.LatestByTickets(ctx, ids, models.StageNeutralEventTypes...)
	if err != nil {
		return err
	}
	opened, err := s.events.LatestOfTypeByTickets(ctx, ids, models.EventTypePROpened)
	if err != nil {
		return err
	}
	open, err := s.decisions.ListOpen(ctx, projectID)
	if err != nil {
		return err
	}
	waiting := map[uuid.UUID]bool{}
	for _, d := range open {
		if d.TicketID != nil {
			waiting[*d.TicketID] = true
		}
	}
	for _, refs := range byWave {
		for i := range refs {
			t := &refs[i]
			var event *models.TicketEvent
			if e, ok := latest[t.TicketID]; ok {
				event = &e
				t.LastEvent = &models.WaveTicketEvent{Type: e.Type, OccurredAt: e.OccurredAt, Data: e.Data}
			}
			t.Stage = models.DeriveStage(t.Status, event, waiting[t.TicketID])
			if e, ok := opened[t.TicketID]; ok {
				number, _ := e.Data["pr_number"].(float64)
				url, _ := e.Data["pr_url"].(string)
				if number > 0 {
					t.PullRequest = &models.WaveTicketPullRef{Number: int(number), URL: url}
				}
			}
		}
	}
	return nil
}

// WaveDetail returns a wave with its tickets in rank order.
func (s *LaneService) WaveDetail(ctx context.Context, wave *models.Wave) (*models.WaveDetail, error) {
	tickets, err := s.waves.ListTicketRefs(ctx, []uuid.UUID{wave.ID})
	if err != nil {
		return nil, err
	}
	return &models.WaveDetail{Wave: *wave, Tickets: tickets[wave.ID]}, nil
}

// WaveDetailWithStages is WaveDetail with each ticket's stage, latest
// milestone and pull request, as a lane's detail has them.
func (s *LaneService) WaveDetailWithStages(ctx context.Context, projectID uuid.UUID, wave *models.Wave) (*models.WaveDetail, error) {
	detail, err := s.WaveDetail(ctx, wave)
	if err != nil {
		return nil, err
	}
	return detail, s.fillPipeline(ctx, projectID, map[uuid.UUID][]models.WaveTicketRef{wave.ID: detail.Tickets})
}

// UpdateLane changes the fields the request carries. Anyone who may write to
// the project changes them, except the agent cap: a new cap takes an owner
// key and is written to the lane log (agentCapChange).
func (s *LaneService) UpdateLane(ctx context.Context, lane *models.Lane, req models.UpdateLaneRequest, caller LaneCaller) (*models.Lane, error) {
	agentCap, err := agentCapChange(lane, req.AgentCap, caller)
	if err != nil {
		return nil, err
	}
	update := repository.LaneUpdate{Goal: req.Goal, SpecID: req.SpecID, ClearSpec: req.DetachSpec, AgentCap: agentCap}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if err := checkLaneName(name); err != nil {
			return nil, err
		}
		update.Name = &name
	}
	if req.Coordinator != nil {
		coordinator := strings.TrimSpace(*req.Coordinator)
		if err := checkCoordinator(coordinator); err != nil {
			return nil, err
		}
		update.Coordinator = &coordinator
	}
	update.Entries = func(before *models.Lane) (entries []*models.LaneLogEntry) {
		if agentCap != nil && *agentCap != before.AgentCap {
			entries = append(entries, agentCapEntry(before, *agentCap, caller))
		}
		if update.Coordinator != nil && *update.Coordinator != before.Coordinator {
			entries = append(entries, coordinatorEntry(before, *update.Coordinator, caller.Actor))
		}
		return entries
	}
	if err := s.checkSpec(ctx, lane.ProjectID, req.SpecID); err != nil {
		return nil, err
	}
	// The required gate is checked before anything is written, and set after
	// the other fields.
	var required *models.Gate
	if req.RequiresGateID != nil || req.ClearRequiredGate {
		if err := checkRequiredGateChange(lane); err != nil {
			return nil, err
		}
	}
	if req.RequiresGateID != nil {
		gate, err := s.requiredGate(ctx, lane.ProjectID, lane, *req.RequiresGateID)
		if err != nil {
			return nil, err
		}
		required = gate
	}
	updated, err := s.lanes.Update(ctx, lane.ProjectID, lane.ID, update)
	if err != nil || (required == nil && !req.ClearRequiredGate) {
		return updated, err
	}
	return s.setRequiredGate(ctx, lane, required)
}

// coordinatorEntry is the lane log entry of a change of coordinator: a lane
// taken over, handed on, or left with nobody named. It is a status entry
// with metadata.event coordinator_changed, which the activity feed shows.
func coordinatorEntry(lane *models.Lane, to, actor string) *models.LaneLogEntry {
	name := func(who string) string {
		if who == "" {
			return "nobody"
		}
		return who
	}
	return &models.LaneLogEntry{
		LaneID:  lane.ID,
		Kind:    models.LaneLogKindStatus,
		Message: fmt.Sprintf("Coordinator of lane %s changed from %s to %s", lane.DisplayID, name(lane.Coordinator), name(to)),
		Metadata: withActor(actor, map[string]any{
			"event": models.LaneEventCoordinatorChanged, "from": lane.Coordinator, "to": to,
		}),
	}
}

// withActor returns the metadata of a server-written log entry: the fields
// given, and who made the change.
func withActor(actor string, fields map[string]any) map[string]any {
	if fields == nil {
		fields = map[string]any{}
	}
	if actor != "" {
		fields["actor"] = actor
	}
	return fields
}

// TransitionLane moves a lane along its status flow (planned, active,
// at_gate, closed; abandoned from any of the first three) and records the
// move in the lane log. A lane is closed or abandoned only when its work
// bears that out, and abandoned only with a reason: the rules are in
// transition_rules.go.
func (s *LaneService) TransitionLane(ctx context.Context, lane *models.Lane, req models.TransitionLaneRequest, actor string) (*models.Lane, error) {
	valid := models.ValidLaneTransitions[lane.Status]
	if !contains(valid, req.Status) {
		if lane.Status.IsClosed() {
			return nil, fmt.Errorf("invalid transition from %s to %s: a lane that is %s is final and allows no transition", lane.Status, req.Status, lane.Status)
		}
		return nil, fmt.Errorf("invalid transition from %s to %s; from %s a lane can move to %s",
			lane.Status, req.Status, lane.Status, joinValues(valid))
	}

	// Abandoning says why, as cancelling a wave or a ticket does.
	reason := strings.TrimSpace(req.Reason)
	if req.Status == models.LaneStatusAbandoned && reason == "" {
		return nil, &InvalidFieldError{Field: "reason", Message: "a lane is abandoned with a reason: say why it will not be finished"}
	}

	// Whether the lane's work bears the move out is checked by the
	// repository, in the transaction of the move (see transition_rules.go).
	entry := func(left repository.LaneLeft) *models.LaneLogEntry {
		message := fmt.Sprintf("Lane %s: %s -> %s", lane.DisplayID, lane.Status, req.Status)
		fields := map[string]any{"from": string(lane.Status), "to": string(req.Status)}
		if left.Gate != "" {
			message += fmt.Sprintf("; gate %s left %s", left.Gate, left.GateStatus)
			fields["gate"], fields["gate_status"] = left.Gate, string(left.GateStatus)
		}
		if len(left.Decisions) > 0 {
			message += "; open decisions left: " + strings.Join(left.Decisions, ", ")
			fields["open_decisions"] = left.Decisions
		}
		return &models.LaneLogEntry{
			LaneID:   lane.ID,
			Kind:     models.LaneLogKindStatus,
			Message:  message,
			Reason:   reason,
			Metadata: withActor(actor, fields),
		}
	}
	moved, err := s.lanes.Transition(ctx, lane.ProjectID, lane.ID, lane.Status, req.Status, entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lane %s left %s while this request was being handled; read it and try again", lane.DisplayID, lane.Status)
	}
	if err != nil {
		return nil, laneMoveRefusal(lane, req.Status, err)
	}
	return moved, nil
}

// SetNext replaces what the coordinator will do next. The value also goes to
// the lane log as an entry of kind next, which is where the earlier values
// stay. A closed or abandoned lane has no next.
func (s *LaneService) SetNext(ctx context.Context, lane *models.Lane, req models.SetLaneNextRequest, actor string) (*models.Lane, error) {
	next := strings.TrimSpace(req.Next)
	if next == "" {
		return nil, &InvalidFieldError{Field: "next", Message: "say what the coordinator will do next"}
	}
	finished := func(lane *models.Lane) error {
		return fmt.Errorf("lane %s is %s: a finished lane has no next", lane.DisplayID, lane.Status)
	}
	if lane.Status.IsClosed() {
		return nil, finished(lane)
	}
	entry := &models.LaneLogEntry{
		LaneID:   lane.ID,
		Kind:     models.LaneLogKindNext,
		Message:  next,
		Metadata: withActor(actor, nil),
	}
	updated, err := s.lanes.SetNext(ctx, lane.ProjectID, lane.ID, next, entry)
	if errors.Is(err, pgx.ErrNoRows) {
		// The lane was finished between the read and the write.
		if lane, err = s.lanes.GetByID(ctx, lane.ProjectID, lane.ID); err == nil {
			err = finished(lane)
		}
	}
	return updated, err
}

// Heartbeat says the lane's coordinator is alive, for a wait in which nothing
// else is written.
func (s *LaneService) Heartbeat(ctx context.Context, lane *models.Lane) (*models.Lane, error) {
	if err := s.lanes.Touch(ctx, lane.ProjectID, lane.ID); err != nil {
		return nil, err
	}
	return s.lanes.GetByID(ctx, lane.ProjectID, lane.ID)
}

// clientLaneLogKinds are the kinds a client may write. The others record
// something the server did (a new next, a status change, a run started past
// the agent cap), and an entry of one of them written by hand would say it
// happened when it did not.
var clientLaneLogKinds = []models.LaneLogKind{models.LaneLogKindNote, models.LaneLogKindPlanChange, models.LaneLogKindDecision}

// AppendLog writes a note, a plan change or a decision to the lane's log.
func (s *LaneService) AppendLog(ctx context.Context, lane *models.Lane, req models.AppendLaneLogRequest, actor string) (*models.LaneLogEntry, error) {
	kind := req.Kind
	if kind == "" {
		kind = models.LaneLogKindNote
	}
	if !contains(clientLaneLogKinds, kind) {
		if models.ValidEnum(kind, string(kind)) {
			return nil, &InvalidFieldError{Field: "kind", Message: fmt.Sprintf(
				"the server writes %s entries itself; an entry posted here is one of %s", kind, joinValues(clientLaneLogKinds))}
		}
		return nil, &InvalidFieldError{Field: "kind", Message: fmt.Sprintf(
			"%q is not a lane log kind that can be posted; valid values are %s", kind, joinValues(clientLaneLogKinds))}
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		return nil, &InvalidFieldError{Field: "message", Message: "a log entry needs a message"}
	}
	reason := strings.TrimSpace(req.Reason)
	if kind == models.LaneLogKindPlanChange && reason == "" {
		return nil, &InvalidFieldError{Field: "reason", Message: "a plan_change entry needs a reason: say why the plan changed"}
	}

	entry := &models.LaneLogEntry{LaneID: lane.ID, Kind: kind, Message: message, Reason: reason, Metadata: req.Metadata}
	if raw := strings.TrimSpace(req.Wave); raw != "" {
		wave, err := s.ResolveWave(ctx, lane.ProjectID, raw)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && wave.LaneID != lane.ID) {
			return nil, &InvalidFieldError{Field: "wave", Message: fmt.Sprintf("no wave %s in lane %s", raw, lane.DisplayID)}
		}
		if err != nil {
			return nil, err
		}
		entry.WaveID = &wave.ID
	}

	decisionID, err := s.decisionRef(ctx, lane, kind, req.DecisionID)
	if err != nil {
		return nil, err
	}
	entry.DecisionID = decisionID

	// The log has no column for who wrote an entry, so it goes in the
	// metadata, unless the caller's metadata is not an object or says it. What
	// it says does not count when a person is known to be behind it.
	switch metadata := entry.Metadata.(type) {
	case nil:
		entry.Metadata = withActor(actor, nil)
	case map[string]any:
		if _, said := metadata["actor"]; !said || models.PersonID(ctx) != nil {
			entry.Metadata = withActor(actor, metadata)
		}
	}

	if err := s.log.AppendTouching(ctx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// decisionRef finds the decision record a log entry names, by UUID or by key.
// An entry of kind decision is about a decision record and needs one; no
// other kind takes one.
func (s *LaneService) decisionRef(ctx context.Context, lane *models.Lane, kind models.LaneLogKind, raw string) (*uuid.UUID, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case kind != models.LaneLogKindDecision && raw != "":
		return nil, &InvalidFieldError{Field: "decision_id", Message: fmt.Sprintf("a decision record goes with an entry of kind decision, and this one is a %s", kind)}
	case kind != models.LaneLogKindDecision:
		return nil, nil
	case raw == "":
		return nil, &InvalidFieldError{Field: "decision_id", Message: "a decision entry names the decision record it is about, by UUID or key; create one with POST /decisions"}
	}
	var decision *models.Decision
	var err error
	if id, parseErr := uuid.Parse(raw); parseErr == nil {
		decision, err = s.decisions.GetByID(ctx, lane.ProjectID, id)
	} else {
		decision, err = s.decisions.GetCurrentByKey(ctx, lane.ProjectID, raw)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: "decision_id", Message: "no decision " + raw}
	}
	if err != nil {
		return nil, err
	}
	return &decision.ID, nil
}

// ListLog returns a page of the lane's log, newest first.
func (s *LaneService) ListLog(ctx context.Context, lane *models.Lane, kinds []models.LaneLogKind, params models.PaginationParams) ([]models.LaneLogEntry, int, error) {
	return s.log.ListByLane(ctx, lane.ID, kinds, params)
}

// CreateWave adds a planned, empty wave at the end of a lane. A closed or
// abandoned lane takes no new wave, and neither does a lane whose gate is
// submitted.
func (s *LaneService) CreateWave(ctx context.Context, lane *models.Lane, req models.CreateWaveRequest) (*models.Wave, error) {
	if lane.Status.IsClosed() {
		return nil, fmt.Errorf("lane %s is %s: a finished lane takes no new wave", lane.DisplayID, lane.Status)
	}
	name := strings.TrimSpace(req.Name)
	if len(name) > maxLaneName {
		return nil, &InvalidFieldError{Field: "name", Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxLaneName, len(name))}
	}
	wave := &models.Wave{Name: name}
	if err := s.waves.Create(ctx, lane.ID, wave); err != nil {
		return nil, waveCreateRefusal(lane, err)
	}
	if err := s.lanes.Touch(ctx, lane.ProjectID, lane.ID); err != nil {
		return nil, err
	}
	return wave, nil
}

// UpdateWave renames a wave.
func (s *LaneService) UpdateWave(ctx context.Context, projectID uuid.UUID, wave *models.Wave, req models.UpdateWaveRequest) (*models.Wave, error) {
	if req.Name == nil {
		// Nothing to change is still a write on the lane.
		if err := s.lanes.Touch(ctx, projectID, wave.LaneID); err != nil {
			return nil, err
		}
		return wave, nil
	}
	name := strings.TrimSpace(*req.Name)
	if len(name) > maxLaneName {
		return nil, &InvalidFieldError{Field: "name", Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxLaneName, len(name))}
	}
	return s.waves.UpdateName(ctx, projectID, wave.ID, name)
}

// TransitionWave moves a wave along its status flow (planned, active, merged,
// deployed, closed; cancelled from planned or active) and records the move in
// the lane log. A wave moves only when its work bears the move out, and is
// cancelled only with a reason: the rules are in transition_rules.go.
func (s *LaneService) TransitionWave(ctx context.Context, projectID uuid.UUID, wave *models.Wave, req models.TransitionWaveRequest, actor string) (*models.Wave, error) {
	valid := models.ValidWaveTransitions[wave.Status]
	if !contains(valid, req.Status) {
		if wave.Status.IsClosed() {
			return nil, fmt.Errorf("invalid transition from %s to %s: a wave that is %s is final and allows no transition", wave.Status, req.Status, wave.Status)
		}
		return nil, fmt.Errorf("invalid transition from %s to %s; from %s a wave can move to %s",
			wave.Status, req.Status, wave.Status, joinValues(valid))
	}
	reason := strings.TrimSpace(req.Reason)
	if req.Status == models.WaveStatusCancelled && reason == "" {
		return nil, &InvalidFieldError{Field: "reason", Message: "a wave is cancelled with a reason: say why its work will not be done"}
	}
	entry := &models.LaneLogEntry{
		LaneID:   wave.LaneID,
		WaveID:   &wave.ID,
		Kind:     models.LaneLogKindStatus,
		Message:  fmt.Sprintf("Wave %s: %s -> %s", wave.DisplayID, wave.Status, req.Status),
		Reason:   reason,
		Metadata: withActor(actor, map[string]any{"wave": wave.DisplayID, "from": string(wave.Status), "to": string(req.Status)}),
	}
	moved, err := s.waves.Transition(ctx, projectID, wave.ID, wave.Status, req.Status, entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("wave %s left %s while this request was being handled; read it and try again", wave.DisplayID, wave.Status)
	}
	if err != nil {
		return nil, waveMoveRefusal(wave, req.Status, err)
	}
	return moved, nil
}

// PlannedTicket is one ticket of a plan change, as the lane log's metadata
// lists it under added, removed or moved.
type PlannedTicket struct {
	Ticket string `json:"ticket"`
	// Position is the ticket's rank in the wave after the change.
	Position int `json:"position,omitempty"`
	// FromPosition is the rank a ticket that stayed in the wave had before.
	FromPosition int `json:"from_position,omitempty"`
	// FromWave is the open wave a ticket was taken out of, and ToWave the
	// wave a ticket left for.
	FromWave string `json:"from_wave,omitempty"`
	ToWave   string `json:"to_wave,omitempty"`
}

// SetWaveTickets replaces a wave's tickets and their order, and writes what
// changed to the lane log as a plan_change entry with the reason: the tickets
// added, removed and moved. A ticket that is in another open wave moves here
// and leaves that wave, whose lane gets an entry of its own. A request that
// changes nothing writes no entry.
func (s *LaneService) SetWaveTickets(ctx context.Context, projectID uuid.UUID, wave *models.Wave, req models.SetWaveTicketsRequest, actor string) (*models.WaveDetail, error) {
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, &InvalidFieldError{Field: "reason", Message: "say why the plan changed; the reason is kept in the lane log"}
	}
	if wave.Status.IsClosed() {
		return nil, waveClosedError(wave)
	}
	if len(req.Tickets) > models.MaxWaveTickets {
		return nil, &InvalidFieldError{Field: "tickets", Message: fmt.Sprintf("a wave holds at most %d tickets, got %d", models.MaxWaveTickets, len(req.Tickets))}
	}

	ids := make([]uuid.UUID, 0, len(req.Tickets))
	names := map[uuid.UUID]string{}
	seen := map[uuid.UUID]int{}
	for i, raw := range req.Tickets {
		field := fmt.Sprintf("tickets[%d]", i)
		t, err := s.ticketRef(ctx, projectID, field, raw)
		if err != nil {
			return nil, err
		}
		if j, twice := seen[t.ID]; twice {
			return nil, &InvalidFieldError{Field: field, Message: fmt.Sprintf("%s is also tickets[%d]: a ticket has one place in a wave", ticketName(t), j)}
		}
		seen[t.ID] = i
		ids = append(ids, t.ID)
		names[t.ID] = ticketName(t)
	}

	err := s.waves.ReplaceTickets(ctx, projectID, wave.ID, ids, func(change repository.MembershipChange) []*models.LaneLogEntry {
		return planChangeEntries(wave, ids, names, change, reason, actor)
	})
	switch {
	case errors.Is(err, repository.ErrWaveClosed):
		return nil, waveClosedError(wave)
	case errors.Is(err, repository.ErrTicketInOpenWave):
		return nil, fmt.Errorf("one of the tickets was placed in another wave while this request was being handled; try again")
	case err != nil:
		return nil, err
	}
	return s.WaveDetail(ctx, wave)
}

func waveClosedError(wave *models.Wave) error {
	return fmt.Errorf("wave %s is closed or cancelled: its tickets are the record of what it held and cannot be changed", wave.DisplayID)
}

// planChangeEntries builds the lane log entries for a replaced membership:
// one for the wave, and one for each wave a ticket was taken out of.
func planChangeEntries(wave *models.Wave, ids []uuid.UUID, names map[uuid.UUID]string, change repository.MembershipChange, reason, actor string) []*models.LaneLogEntry {
	before := map[uuid.UUID]int{}
	for i, m := range change.Before {
		before[m.TicketID] = i
	}
	after := map[uuid.UUID]bool{}
	for _, id := range ids {
		after[id] = true
	}

	// Of the tickets that stay, the ones that keep their order relative to
	// each other have not moved: only the rest are reported, so putting one
	// ticket first is one move, not a move of every ticket behind it.
	var stayed []uuid.UUID
	var oldRanks []int
	for _, id := range ids {
		if rank, was := before[id]; was {
			stayed = append(stayed, id)
			oldRanks = append(oldRanks, rank)
		}
	}
	unmoved := map[uuid.UUID]bool{}
	for _, i := range longestIncreasing(oldRanks) {
		unmoved[stayed[i]] = true
	}

	added, removed, moved := []PlannedTicket{}, []PlannedTicket{}, []PlannedTicket{}
	leaving := map[uuid.UUID][]PlannedTicket{}
	sources := map[uuid.UUID]models.Wave{}
	for i, id := range ids {
		position := i + 1
		rank, was := before[id]
		source, taken := change.MovedFrom[id]
		switch {
		case was && !unmoved[id]:
			moved = append(moved, PlannedTicket{Ticket: names[id], FromPosition: rank + 1, Position: position})
		case was:
		case taken:
			moved = append(moved, PlannedTicket{Ticket: names[id], FromWave: source.DisplayID, Position: position})
			leaving[source.ID] = append(leaving[source.ID], PlannedTicket{Ticket: names[id], ToWave: wave.DisplayID})
			sources[source.ID] = source
		default:
			added = append(added, PlannedTicket{Ticket: names[id], Position: position})
		}
	}
	for _, m := range change.Before {
		if !after[m.TicketID] {
			removed = append(removed, PlannedTicket{Ticket: m.Name()})
		}
	}
	if len(added)+len(removed)+len(moved) == 0 {
		return nil
	}

	var parts []string
	for _, group := range []struct {
		verb    string
		tickets []PlannedTicket
	}{{"added", added}, {"removed", removed}, {"moved", moved}} {
		if len(group.tickets) == 0 {
			continue
		}
		listed := make([]string, len(group.tickets))
		for i, t := range group.tickets {
			listed[i] = t.Ticket
			if t.FromWave != "" {
				listed[i] += " (from " + t.FromWave + ")"
			}
		}
		parts = append(parts, group.verb+" "+strings.Join(listed, ", "))
	}
	entries := []*models.LaneLogEntry{{
		LaneID:  wave.LaneID,
		WaveID:  &wave.ID,
		Kind:    models.LaneLogKindPlanChange,
		Message: fmt.Sprintf("%s: %s", wave.DisplayID, strings.Join(parts, "; ")),
		Reason:  reason,
		Metadata: withActor(actor, map[string]any{
			"wave": wave.DisplayID, "added": added, "removed": removed, "moved": moved,
		}),
	}}

	// The waves the tickets came from, in the order their tickets are listed.
	reported := map[uuid.UUID]bool{}
	for _, id := range ids {
		source, taken := change.MovedFrom[id]
		if !taken || reported[source.ID] {
			continue
		}
		reported[source.ID] = true
		left := leaving[source.ID]
		listed := make([]string, len(left))
		for i, t := range left {
			listed[i] = t.Ticket
		}
		sourceID := source.ID
		entries = append(entries, &models.LaneLogEntry{
			LaneID:  source.LaneID,
			WaveID:  &sourceID,
			Kind:    models.LaneLogKindPlanChange,
			Message: fmt.Sprintf("%s: %s moved to %s", source.DisplayID, strings.Join(listed, ", "), wave.DisplayID),
			Reason:  reason,
			Metadata: withActor(actor, map[string]any{
				"wave": source.DisplayID, "added": []PlannedTicket{}, "removed": left, "moved": []PlannedTicket{},
			}),
		})
	}
	return entries
}

// longestIncreasing returns the indexes of a longest strictly increasing
// subsequence of values, in order.
func longestIncreasing(values []int) []int {
	if len(values) == 0 {
		return nil
	}
	length := make([]int, len(values))
	previous := make([]int, len(values))
	best := 0
	for i := range values {
		length[i], previous[i] = 1, -1
		for j := 0; j < i; j++ {
			if values[j] < values[i] && length[j]+1 > length[i] {
				length[i], previous[i] = length[j]+1, j
			}
		}
		if length[i] > length[best] {
			best = i
		}
	}
	out := make([]int, length[best])
	for i, at := len(out)-1, best; at >= 0; i, at = i-1, previous[at] {
		out[i] = at
	}
	return out
}

// ticketRef finds the live ticket of the project that a request names in
// field, by UUID or display id.
func (s *LaneService) ticketRef(ctx context.Context, projectID uuid.UUID, field, raw string) (*models.Ticket, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, &InvalidFieldError{Field: field, Message: "expected a ticket's UUID or display id, got an empty value"}
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		id, err = s.tickets.GetIDByDisplayID(ctx, projectID, strings.ToUpper(raw))
	}
	var t *models.Ticket
	if err == nil {
		t, err = s.tickets.GetByID(ctx, projectID, id)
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

// NewTicketPlacement checks the wave a ticket being created asks to be placed
// in, and returns what the create writes with the ticket: the membership, the
// plan_change entry in the lane log and the lane's heartbeat.
func (s *LaneService) NewTicketPlacement(ctx context.Context, projectID uuid.UUID, raw string, position *int) (*repository.NewTicketWave, error) {
	if position != nil && *position < 1 {
		return nil, &InvalidFieldError{Field: "wave_position", Message: fmt.Sprintf("expected 1 or more (1 is first), got %d", *position)}
	}
	wave, err := s.ResolveWave(ctx, projectID, raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: "wave", Message: fmt.Sprintf(
			"no wave %s in this project: expected a wave's display id, such as HDN-L3-W2, or its UUID", strings.TrimSpace(raw))}
	}
	if err != nil {
		return nil, err
	}
	if wave.Status.IsClosed() {
		return nil, &InvalidFieldError{Field: "wave", Message: fmt.Sprintf("wave %s is %s and takes no new ticket", wave.DisplayID, wave.Status)}
	}
	const reason = "placed when the ticket was created"
	return &repository.NewTicketWave{
		WaveID:   wave.ID,
		Position: position,
		LogEntry: func(t *models.Ticket, position int) *models.LaneLogEntry {
			return &models.LaneLogEntry{
				LaneID:  wave.LaneID,
				WaveID:  &wave.ID,
				Kind:    models.LaneLogKindPlanChange,
				Message: fmt.Sprintf("%s: added %s", wave.DisplayID, ticketName(t)),
				Reason:  reason,
				Metadata: map[string]any{
					"wave":    wave.DisplayID,
					"added":   []PlannedTicket{{Ticket: ticketName(t), Position: position}},
					"removed": []PlannedTicket{}, "moved": []PlannedTicket{},
				},
			}
		},
	}, nil
}

func contains[T comparable](values []T, v T) bool {
	for _, candidate := range values {
		if candidate == v {
			return true
		}
	}
	return false
}

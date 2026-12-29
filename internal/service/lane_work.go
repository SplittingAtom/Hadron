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

// LaneWorkService is the work of a coordinator as whole steps, as
// AgentWorkService is an agent's. Every part of a step is the call the REST
// API makes for it, in one transaction, so the rules are theirs and a step
// happens whole or not at all.
type LaneWorkService struct {
	tx      *repository.Transactor
	lanes   *LaneService
	deploys *DeployService
	runs    *AgentRunService
	gates   *GateService
}

func NewLaneWorkService(tx *repository.Transactor, lanes *LaneService, deploys *DeployService, runs *AgentRunService, gates *GateService) *LaneWorkService {
	return &LaneWorkService{tx: tx, lanes: lanes, deploys: deploys, runs: runs, gates: gates}
}

// WavePlan is one wave of a plan: a new one, or a change to the one that
// Wave names. What is nil stays as it is.
type WavePlan struct {
	Wave    string
	Name    *string
	Tickets []string // nil leaves the tickets, an empty list takes them out
}

// LanePlan is what Save changes. What is nil or empty stays as it is.
type LanePlan struct {
	Name        *string
	Goal        *string
	SpecID      *uuid.UUID
	Coordinator *string
	// Waves are in order. A new one goes after those the lane has.
	Waves []WavePlan
	// Reason says why the plan changed, or why the lane is abandoned.
	Reason string
	Next   string
	Note   string
	// Status is applied last, so the rest is judged as the lane was.
	Status models.LaneStatus
}

func (p *LanePlan) empty() bool {
	return p.Name == nil && p.Goal == nil && p.SpecID == nil && p.Coordinator == nil && len(p.Waves) == 0 &&
		p.Next == "" && p.Note == "" && p.Status == ""
}

// firstPlan is the reason in the lane log for the tickets a lane is created
// with, when the caller gives none: there was no plan to change.
const firstPlan = "planned with the lane"

// Save creates a lane from the plan, or changes the lane it is given.
func (s *LaneWorkService) Save(ctx context.Context, project *models.Project, lane *models.Lane, plan LanePlan, caller LaneCaller) (*models.Lane, error) {
	if lane != nil && plan.empty() {
		return nil, errors.New("nothing to change: send at least one of name, goal, spec, coordinator, waves, next, note and status")
	}
	reason := strings.TrimSpace(plan.Reason)
	if lane == nil && reason == "" {
		reason = firstPlan
	}
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		if lane, err = s.fields(ctx, project, lane, plan, caller); err != nil {
			return err
		}
		for i, wave := range plan.Waves {
			if err := s.wave(ctx, lane, wave, reason, caller.Actor); err != nil {
				return fmt.Errorf("waves[%d]: %w", i, err)
			}
		}
		if plan.Note != "" {
			if _, err := s.lanes.AppendLog(ctx, lane, models.AppendLaneLogRequest{Message: plan.Note}, caller.Actor); err != nil {
				return err
			}
		}
		if plan.Next != "" {
			if lane, err = s.lanes.SetNext(ctx, lane, models.SetLaneNextRequest{Next: plan.Next}, caller.Actor); err != nil {
				return err
			}
		}
		if plan.Status != "" {
			lane, err = s.lanes.TransitionLane(ctx, lane, models.TransitionLaneRequest{Status: plan.Status, Reason: strings.TrimSpace(plan.Reason)}, caller.Actor)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return lane, nil
}

func (s *LaneWorkService) fields(ctx context.Context, project *models.Project, lane *models.Lane, plan LanePlan, caller LaneCaller) (*models.Lane, error) {
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	if lane == nil {
		return s.lanes.CreateLane(ctx, project, models.CreateLaneRequest{
			Name: value(plan.Name), Goal: value(plan.Goal), SpecID: plan.SpecID, Coordinator: value(plan.Coordinator)}, caller)
	}
	if plan.Name == nil && plan.Goal == nil && plan.SpecID == nil && plan.Coordinator == nil {
		return lane, nil
	}
	return s.lanes.UpdateLane(ctx, lane, models.UpdateLaneRequest{
		Name: plan.Name, Goal: plan.Goal, SpecID: plan.SpecID, Coordinator: plan.Coordinator}, caller)
}

// wave makes or changes one wave of the plan. A new wave without tickets is a
// change of the plan too, so it is logged with the reason as one.
func (s *LaneWorkService) wave(ctx context.Context, lane *models.Lane, plan WavePlan, reason, actor string) error {
	var wave *models.Wave
	var err error
	if ref := strings.TrimSpace(plan.Wave); ref != "" {
		wave, err = s.lanes.ResolveWave(ctx, lane.ProjectID, ref)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && wave.LaneID != lane.ID) {
			return &InvalidFieldError{Field: "wave", Message: fmt.Sprintf("no wave %s in lane %s; leave wave out to add a new one", ref, lane.DisplayID)}
		}
		if err != nil {
			return err
		}
		if plan.Name != nil {
			if wave, err = s.lanes.UpdateWave(ctx, lane.ProjectID, wave, models.UpdateWaveRequest{Name: plan.Name}); err != nil {
				return err
			}
		}
		if plan.Tickets == nil {
			return nil
		}
	} else {
		req := models.CreateWaveRequest{}
		if plan.Name != nil {
			req.Name = *plan.Name
		}
		if wave, err = s.lanes.CreateWave(ctx, lane, req); err != nil {
			return err
		}
		if len(plan.Tickets) == 0 {
			_, err = s.lanes.AppendLog(ctx, lane, models.AppendLaneLogRequest{
				Kind: models.LaneLogKindPlanChange, Message: wave.DisplayID + ": added, without tickets", Reason: reason, Wave: wave.DisplayID}, actor)
			return err
		}
	}
	_, err = s.lanes.SetWaveTickets(ctx, lane.ProjectID, wave, models.SetWaveTicketsRequest{Tickets: plan.Tickets, Reason: reason}, actor)
	return err
}

// WaveStep is what MoveWave does to a wave: a move, the start of a deploy, or
// the end of one. A deploy that ends is recorded before the move and one that
// starts after it, so that merging and starting to deploy, or deploying and
// closing, are one step.
type WaveStep struct {
	Status       models.WaveStatus
	Reason       string
	StartDeploy  *models.StartDeployRequest
	FinishDeploy *models.FinishDeployRequest
}

// MoveWave carries out a step and returns the wave as it then is, with the
// deploy the step was about.
func (s *LaneWorkService) MoveWave(ctx context.Context, projectID uuid.UUID, wave *models.Wave, step WaveStep, actor string) (*models.WaveDetail, *models.DeployDetail, error) {
	if step.Status == "" && step.StartDeploy == nil && step.FinishDeploy == nil {
		return nil, nil, errors.New("nothing to change: send status, deploy or both")
	}
	var out *models.WaveDetail
	var deploy *models.DeployDetail
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		if step.FinishDeploy != nil {
			ref, err := s.deployToFinish(ctx, wave, step.FinishDeploy)
			if err != nil {
				return err
			}
			deploy, err = s.deploys.Finish(ctx, projectID, ref, *step.FinishDeploy, actor)
			var conflict *DeployConflictError
			if errors.As(err, &conflict) && conflict.Code == DeployCodeNotRunning {
				where := ""
				if step.FinishDeploy.Environment != "" {
					where = " to " + step.FinishDeploy.Environment
				}
				return fmt.Errorf("wave %s has no running deploy%s to end; start one first with the same call without the deploy's status", wave.DisplayID, where)
			}
			if err != nil {
				return err
			}
			if wave, err = s.lanes.waves.GetByID(ctx, projectID, wave.ID); err != nil {
				return err
			}
		}
		if step.Status != "" {
			if wave, err = s.lanes.TransitionWave(ctx, projectID, wave, models.TransitionWaveRequest{Status: step.Status, Reason: step.Reason}, actor); err != nil {
				return err
			}
		}
		if step.StartDeploy != nil {
			if deploy, err = s.deploys.Start(ctx, projectID, wave, *step.StartDeploy, actor); err != nil {
				return err
			}
		}
		out, err = s.lanes.WaveDetail(ctx, wave)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return out, deploy, nil
}

// deployToFinish names the deploy of the wave that a finish is about: the
// running one, which the wave's name finds, or for a rollback with none
// running the last one that succeeded.
func (s *LaneWorkService) deployToFinish(ctx context.Context, wave *models.Wave, req *models.FinishDeployRequest) (string, error) {
	if req.Status != models.DeployStatusRolledBack {
		return wave.DisplayID, nil
	}
	deploys, err := s.deploys.ListByWave(ctx, wave, nil)
	if err != nil {
		return "", err
	}
	environment := strings.TrimSpace(req.Environment)
	succeeded := ""
	for _, d := range deploys {
		if environment != "" && d.Environment != environment {
			continue
		}
		switch {
		case d.Status == models.DeployStatusRunning:
			return wave.DisplayID, nil
		case d.Status == models.DeployStatusSucceeded && succeeded == "":
			succeeded = d.ID.String()
		}
	}
	if succeeded == "" {
		return wave.DisplayID, nil
	}
	return succeeded, nil
}

// RunRecord is what RecordRun records of an agent run. Task, Wave, Lane and
// Role are those of a run that starts; Status ends it.
type RunRecord struct {
	Task, Wave, Lane string
	Role             models.RunRole
	Change           models.UpdateRunRequest
	Status           models.RunStatus
	Outcome          string
}

// RecordRun starts a run, or changes the one named by id: its description,
// its usage so far, its end. A run that is over already is recorded with its
// start, usage and end in one step.
func (s *LaneWorkService) RecordRun(ctx context.Context, project *models.Project, id *uuid.UUID, r RunRecord) (*models.AgentRunView, error) {
	if id != nil && (r.Task != "" || r.Wave != "" || r.Lane != "" || r.Role != "") {
		return nil, errors.New("task, wave, lane and role are set when a run starts and do not change; leave them out, or leave run out to start another")
	}
	if r.Status == "" && strings.TrimSpace(r.Outcome) != "" {
		return nil, &InvalidFieldError{Field: "outcome", Message: "goes with the status that ends the run: succeeded, failed or abandoned"}
	}
	changes := r.Change != models.UpdateRunRequest{}
	if id != nil && !changes && r.Status == "" {
		return nil, errors.New("nothing to change: send usage, label, model, branch or worktree, or the status that ends the run")
	}
	var run *models.AgentRunView
	warning := ""
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		if id == nil {
			if run, err = s.runs.Start(ctx, project, models.StartRunRequest{Ticket: r.Task, Wave: r.Wave, Lane: r.Lane, Role: r.Role}); err != nil {
				return err
			}
			id, warning = &run.ID, run.Warning
		}
		if changes {
			if run, err = s.runs.Update(ctx, project.ID, *id, r.Change); err != nil {
				return err
			}
		}
		if r.Status != "" {
			run, err = s.runs.End(ctx, project.ID, *id, models.EndRunRequest{Status: r.Status, Outcome: strings.TrimSpace(r.Outcome)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	run.Warning = warning
	return run, nil
}

// Waived is an item of a gate that is waived, by its number, and why.
type Waived struct {
	Item int
	Note string
}

// GateStep is what WorkGate does to a lane's gate, in this order: take a
// submission back, open the gate, add items, resolve items, submit.
type GateStep struct {
	// Gate is the gate meant; nil means the one the lane is working on.
	Gate     *models.Gate
	Withdraw string // why
	Title    string // opens a gate
	Add      []models.AddGateItemRequest
	Done     []int // item numbers in the gate, from 1, the added ones included
	Waive    []Waived
	Untry    []int // numbers in the user acceptance list as it was, before Try
	Try      []models.AddAcceptanceItemRequest
	Evidence string // submits it
}

// WorkGate carries out a step on a lane's gate and returns the gate as it
// then is. It never decides one.
func (s *LaneWorkService) WorkGate(ctx context.Context, lane *models.Lane, step GateStep, actor string) (*models.GateDetail, error) {
	if step.Withdraw == "" && step.Title == "" && step.Evidence == "" && len(step.Add)+len(step.Done)+len(step.Waive)+len(step.Try)+len(step.Untry) == 0 {
		return nil, errors.New("nothing to change: send title, add, done, waive, try, untry, submit or withdraw")
	}
	var out *models.GateDetail
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		gate := step.Gate
		var err error
		if gate == nil && step.Title == "" {
			if gate, err = s.currentGate(ctx, lane); err != nil {
				return err
			}
		}
		if step.Title != "" {
			opened, err := s.gates.Create(ctx, lane, models.CreateGateRequest{Title: step.Title}, actor)
			if err != nil {
				return err
			}
			gate = &opened.Gate
		}
		if step.Withdraw != "" {
			taken, err := s.gates.Withdraw(ctx, gate, models.WithdrawGateRequest{Reason: step.Withdraw}, actor)
			if err != nil {
				return err
			}
			gate = &taken.Gate
		}
		for i, item := range step.Add {
			if _, err := s.gates.AddItem(ctx, gate, item, actor); err != nil {
				return fmt.Errorf("add[%d]: %w", i, err)
			}
		}
		if err := s.resolveItems(ctx, gate, step, actor); err != nil {
			return err
		}
		if err := s.editAcceptance(ctx, gate, step, actor); err != nil {
			return err
		}
		if step.Evidence != "" {
			out, err = s.gates.Submit(ctx, gate, models.SubmitGateRequest{Evidence: step.Evidence}, actor)
			return err
		}
		out, err = s.gates.read(ctx, gate.ProjectID, gate.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// editAcceptance takes items off the gate's user acceptance list and adds
// others. It marks none: only people do.
func (s *LaneWorkService) editAcceptance(ctx context.Context, gate *models.Gate, step GateStep, actor string) error {
	if len(step.Untry) > 0 {
		detail, err := s.gates.Detail(ctx, gate)
		if err != nil {
			return err
		}
		listed := detail.Acceptance.Items
		gone := map[int]bool{}
		for _, number := range step.Untry {
			if number < 1 || number > len(listed) {
				return &InvalidFieldError{Field: "untry", Message: fmt.Sprintf("gate %s has %d items to try, and no number %d", gate.DisplayID, len(listed), number)}
			}
			if gone[number] {
				continue
			}
			gone[number] = true
			if err := s.gates.DeleteAcceptance(ctx, gate.ProjectID, listed[number-1].ID, actor); err != nil {
				return fmt.Errorf("untry, item %d: %w", number, err)
			}
		}
	}
	for i, item := range step.Try {
		if _, err := s.gates.AddAcceptance(ctx, gate, item, actor); err != nil {
			return fmt.Errorf("try[%d]: %w", i, err)
		}
	}
	return nil
}

// currentGate is the gate a lane is working on: the one that is not approved,
// of which a lane has one at most.
func (s *LaneWorkService) currentGate(ctx context.Context, lane *models.Lane) (*models.Gate, error) {
	gates, err := s.gates.LaneGates(ctx, lane)
	if err != nil {
		return nil, err
	}
	for i := range gates {
		if gates[i].Status != models.GateStatusApproved {
			return &gates[i].Gate, nil
		}
	}
	return nil, fmt.Errorf("lane %s has no gate that is open; send title to open one", lane.DisplayID)
}

func (s *LaneWorkService) resolveItems(ctx context.Context, gate *models.Gate, step GateStep, actor string) error {
	if len(step.Done)+len(step.Waive) == 0 {
		return nil
	}
	detail, err := s.gates.Detail(ctx, gate)
	if err != nil {
		return err
	}
	resolve := func(field string, number int, state models.GateItemState, note string) error {
		if number < 1 || number > len(detail.Items) {
			return &InvalidFieldError{Field: field, Message: fmt.Sprintf("gate %s has no item %d; its items are numbered 1 to %d", gate.DisplayID, number, len(detail.Items))}
		}
		if _, err := s.gates.UpdateItem(ctx, gate.ProjectID, detail.Items[number-1].ID, models.UpdateGateItemRequest{State: &state, WaiveNote: note}, actor); err != nil {
			return fmt.Errorf("%s, item %d: %w", field, number, err)
		}
		return nil
	}
	for _, number := range step.Done {
		if err := resolve("done", number, models.GateItemStateDone, ""); err != nil {
			return err
		}
	}
	for _, w := range step.Waive {
		if err := resolve("waive", w.Item, models.GateItemStateWaived, w.Note); err != nil {
			return err
		}
	}
	return nil
}

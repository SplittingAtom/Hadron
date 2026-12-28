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
}

func NewLaneWorkService(tx *repository.Transactor, lanes *LaneService, deploys *DeployService, runs *AgentRunService) *LaneWorkService {
	return &LaneWorkService{tx: tx, lanes: lanes, deploys: deploys, runs: runs}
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
			if deploy, err = s.deploys.Finish(ctx, projectID, ref, *step.FinishDeploy, actor); err != nil {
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

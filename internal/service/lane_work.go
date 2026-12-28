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
	tx    *repository.Transactor
	lanes *LaneService
}

func NewLaneWorkService(tx *repository.Transactor, lanes *LaneService) *LaneWorkService {
	return &LaneWorkService{tx: tx, lanes: lanes}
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

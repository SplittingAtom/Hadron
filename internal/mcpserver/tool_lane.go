package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type waveArg struct {
	Wave  string   `json:"wave"`
	Name  *string  `json:"name"`
	Tasks []string `json:"tasks"`
}

// laneMove is a status a lane can be moved to.
type laneMove string

func (laneMove) EnumName() string     { return "lane status" }
func (laneMove) EnumValues() []string { return []string{"active", "at_gate", "closed", "abandoned"} }

type laneArgs struct {
	Lane        string    `json:"lane" doc:"Leave out to create one"`
	Name        *string   `json:"name"`
	Goal        *string   `json:"goal"`
	Spec        string    `json:"spec"`
	Coordinator *string   `json:"coordinator"`
	Waves       []waveArg `json:"waves" schema:"names" doc:"in order. Without wave it is a new one; tasks replaces its list"`
	Reason      string    `json:"reason" doc:"Why the plan changes"`
	Status      laneMove  `json:"status"`
	Next        string    `json:"next"`
	Note        string    `json:"note" doc:"For its log"`
}

// lane creates a lane from a plan, or changes one.
func (t *tools) lane(ctx context.Context, c *caller, a laneArgs) (string, error) {
	plan := service.LanePlan{Name: a.Name, Goal: a.Goal, Coordinator: a.Coordinator, Reason: a.Reason, Status: models.LaneStatus(a.Status),
		Next: strings.TrimSpace(a.Next), Note: strings.TrimSpace(a.Note)}
	for _, w := range a.Waves {
		plan.Waves = append(plan.Waves, service.WavePlan{Wave: w.Wave, Name: w.Name, Tickets: w.Tasks})
	}
	if strings.TrimSpace(a.Spec) != "" {
		var err error
		if plan.SpecID, err = t.findSpec(ctx, c, a.Spec); err != nil {
			return "", err
		}
	}
	var lane *models.Lane
	if strings.TrimSpace(a.Lane) != "" {
		var err error
		if lane, err = t.findLane(ctx, c, a.Lane); err != nil {
			return "", err
		}
	} else if plan.Coordinator == nil {
		plan.Coordinator = &c.agent
	}
	if plan.Coordinator != nil {
		if name := strings.TrimSpace(*plan.Coordinator); name != "" && (lane == nil || name != lane.Coordinator) {
			name = c.key.ActorFor(name)
			plan.Coordinator = &name
		}
	}
	saved, err := t.LaneWork.Save(ctx, c.project, lane, plan, c.lane())
	if err != nil {
		return "", err
	}
	detail, err := t.Lanes.LaneDetail(ctx, saved)
	if err != nil {
		return "", err
	}
	return laneLines(detail), nil
}

// findSpec finds the spec an argument names.
func (t *tools) findSpec(ctx context.Context, c *caller, ref string) (*uuid.UUID, error) {
	found, err := t.Lookup.Find(ctx, c.project, ref)
	if err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if found.Spec == nil {
		return nil, fmt.Errorf("spec: %s is not a spec", clip(ref, 80))
	}
	return &found.Spec.ID, nil
}

// findLane finds the lane an argument names.
func (t *tools) findLane(ctx context.Context, c *caller, ref string) (*models.Lane, error) {
	found, err := t.Lookup.Find(ctx, c.project, ref)
	if err != nil {
		return nil, fmt.Errorf("lane: %w", err)
	}
	if found.Lane == nil {
		return nil, fmt.Errorf("lane: %s is not a lane", clip(ref, 80))
	}
	return found.Lane, nil
}

// lane is the caller as the lane rules see it.
func (c *caller) lane() service.LaneCaller {
	return service.LaneCaller{Actor: c.agent, Owner: service.IsOwnerKey(c.key, c.project.ID)}
}

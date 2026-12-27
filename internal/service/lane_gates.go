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

// What the lane service knows about gates: the gate a lane requires before
// it may start, and what a submitted gate stops. The gates' own rules are in
// GateService.

// WithGates gives the lane service the gates, which it reads for a lane's
// required gate and for the lane's detail.
func (s *LaneService) WithGates(gates *repository.GateRepo) *LaneService {
	s.gates = gates
	return s
}

// ResolveGate finds a gate of the project by its UUID or its display id, or
// gives pgx.ErrNoRows.
func (s *LaneService) ResolveGate(ctx context.Context, projectID uuid.UUID, raw string) (*models.Gate, error) {
	ref, ok := models.ParseGateRef(raw)
	if !ok {
		return nil, pgx.ErrNoRows
	}
	if ref.ID != nil {
		return s.gates.GetByID(ctx, projectID, *ref.ID)
	}
	lane, err := s.lanes.GetByNumber(ctx, projectID, ref.LaneNumber)
	if err != nil {
		return nil, err
	}
	gate, err := s.gates.GetBySeq(ctx, lane.ID, ref.Seq)
	if err != nil {
		return nil, err
	}
	// The numbers are the project's; the code in the display id must be too.
	if gate.DisplayID != models.GateDisplayID(ref.Code, ref.LaneNumber, ref.Seq) {
		return nil, pgx.ErrNoRows
	}
	return gate, nil
}

const requiredGateField = "requires_gate_id"

// requiredGate finds the gate a lane is told to require, and refuses one the
// lane cannot wait on: a gate the project does not have, the lane's own, the
// gate of an abandoned lane, and a gate whose lane waits, directly or through
// other lanes, on this lane. laneID is nil for a lane that is being created:
// it has no gate yet, so nothing can wait on it.
func (s *LaneService) requiredGate(ctx context.Context, projectID uuid.UUID, lane *models.Lane, raw string) (*models.Gate, error) {
	raw = strings.TrimSpace(raw)
	gate, err := s.ResolveGate(ctx, projectID, raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: requiredGateField, Message: fmt.Sprintf(
			"no gate %s in this project: expected a gate's display id, such as HDN-L2-G1, or its UUID", raw)}
	}
	if err != nil {
		return nil, err
	}
	if lane != nil && gate.LaneID == lane.ID {
		return nil, &InvalidFieldError{Field: requiredGateField, Message: fmt.Sprintf(
			"gate %s is this lane's own gate: a lane requires the gate of another lane", gate.DisplayID)}
	}

	// Follow the requirements from the gate's lane. Reaching this lane means
	// the two would wait on each other and neither could start.
	waits := []string{}
	seen := map[uuid.UUID]bool{}
	for at := gate; ; {
		owner, err := s.lanes.GetByID(ctx, projectID, at.LaneID)
		if err != nil {
			return nil, err
		}
		if at == gate && owner.Status == models.LaneStatusAbandoned && gate.Status != models.GateStatusApproved {
			return nil, &InvalidFieldError{Field: requiredGateField, Message: fmt.Sprintf(
				"gate %s belongs to lane %s, which is abandoned: the gate will never be approved", gate.DisplayID, owner.DisplayID)}
		}
		waits = append(waits, owner.DisplayID)
		if owner.RequiresGateID == nil || seen[owner.ID] {
			return gate, nil
		}
		seen[owner.ID] = true
		next, err := s.gates.GetByID(ctx, projectID, *owner.RequiresGateID)
		if err != nil {
			return nil, err
		}
		if lane != nil && next.LaneID == lane.ID {
			return nil, &InvalidFieldError{Field: requiredGateField, Message: fmt.Sprintf(
				"gate %s cannot be required: its lane already waits on this lane's gate %s (%s -> %s), so neither lane could start",
				gate.DisplayID, next.DisplayID, strings.Join(waits, " -> "), lane.DisplayID)}
		}
		at = next
	}
}

// setRequiredGate changes or lifts the gate a planned lane requires. The
// requirement is about starting, so a lane that has started is refused.
func (s *LaneService) setRequiredGate(ctx context.Context, lane *models.Lane, gate *models.Gate) (*models.Lane, error) {
	var gateID *uuid.UUID
	if gate != nil {
		gateID = &gate.ID
	}
	updated, err := s.lanes.SetRequiredGate(ctx, lane.ProjectID, lane.ID, gateID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("lane %s left planned while this request was being handled; read it and try again", lane.DisplayID)
	case errors.Is(err, repository.ErrRequiredGateInvalid):
		return nil, &InvalidFieldError{Field: requiredGateField, Message: "expected a gate of another lane of this project"}
	}
	return updated, err
}

// checkRequiredGateChange refuses a change to the required gate of a lane
// that is not planned.
func checkRequiredGateChange(lane *models.Lane) error {
	if lane.Status != models.LaneStatusPlanned {
		return &InvalidFieldError{Field: requiredGateField, Message: fmt.Sprintf(
			"lane %s is %s: the required gate says when a lane may start, and changes only while the lane is planned", lane.DisplayID, lane.Status)}
	}
	return nil
}

// checkRequiredGateApproved refuses to start a lane whose required gate the
// owner has not approved. Approved is final, so a gate found approved stays
// so.
func (s *LaneService) checkRequiredGateApproved(ctx context.Context, lane *models.Lane) error {
	if lane.RequiresGateID == nil {
		return nil
	}
	gate, err := s.gates.GetByID(ctx, lane.ProjectID, *lane.RequiresGateID)
	if err != nil {
		return err
	}
	if gate.Status == models.GateStatusApproved {
		return nil
	}
	return fmt.Errorf("lane %s requires gate %s (%s), which is %s, not approved: the lane starts once the owner has approved that gate, "+
		"or once the requirement is lifted with PATCH /lanes/{id} and \"requires_gate_id\": null",
		lane.DisplayID, gate.DisplayID, gate.Title, gate.Status)
}

// gateSubmittedRefusal words the refusal of a move by hand of a lane whose
// gate awaits the owner.
func gateSubmittedRefusal(lane *models.Lane, gate string) error {
	return fmt.Errorf("lane %s cannot be moved by hand while its gate %s is submitted: the owner's decision moves it "+
		"(approving closes the lane, rejecting returns it to active); to take the submission back, POST /gates/%s/withdraw",
		lane.DisplayID, gate, gate)
}

// gateDetails returns gates with their checklists and the lanes each one
// unblocks.
func (s *LaneService) gateDetails(ctx context.Context, gates []models.Gate) ([]models.GateDetail, error) {
	ids := make([]uuid.UUID, len(gates))
	for i, g := range gates {
		ids[i] = g.ID
	}
	items, err := s.gates.ListItemsByGates(ctx, ids)
	if err != nil {
		return nil, err
	}
	details := make([]models.GateDetail, len(gates))
	for i, g := range gates {
		waiting, err := s.lanes.ListRequiring(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		unblocks := make([]models.LaneSummary, len(waiting))
		for j, l := range waiting {
			unblocks[j] = models.LaneSummary{ID: l.ID, DisplayID: l.DisplayID, Name: l.Name, Status: l.Status}
		}
		details[i] = models.GateDetail{Gate: g, Items: items[g.ID], Unblocks: unblocks}
	}
	return details, nil
}

// laneGates fills in the gate part of a lane's detail: its gates with their
// checklists, and the gate it requires.
func (s *LaneService) laneGates(ctx context.Context, lane *models.Lane, detail *models.LaneDetail) error {
	gates, err := s.gates.ListByLane(ctx, lane.ID)
	if err != nil {
		return err
	}
	if detail.Gates, err = s.gateDetails(ctx, gates); err != nil {
		return err
	}
	if lane.RequiresGateID != nil {
		required, err := s.gates.GetByID(ctx, lane.ProjectID, *lane.RequiresGateID)
		if err != nil {
			return err
		}
		detail.RequiresGate = required.Summary()
	}
	return nil
}

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// RunEndedError reports that a run that has ended was asked to end again.
// Handlers map it to 409.
type RunEndedError struct {
	Status models.RunStatus
	At     *time.Time
}

func (e *RunEndedError) Error() string {
	when := ""
	if e.At != nil {
		when = " at " + e.At.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("the run has already ended (%s%s): a run ends once; correct its figures with PATCH /runs/{id}", e.Status, when)
}

// AgentRunService starts, updates, ends and lists agent runs.
//
// A run's figures reach its ticket when the run ends: the ticket's cost is
// then recomputed as what was reported to it plus the sum of its ended runs
// (see models.AgentCost). Starting, updating or ending a run in a lane is a
// heartbeat of the lane.
type AgentRunService struct {
	runs    *repository.AgentRunRepo
	lanes   *repository.LaneRepo
	waves   *repository.WaveRepo
	laneLog *repository.LaneLogRepo
	tickets *repository.TicketRepo
}

func NewAgentRunService(runs *repository.AgentRunRepo, lanes *repository.LaneRepo, waves *repository.WaveRepo,
	laneLog *repository.LaneLogRepo, tickets *repository.TicketRepo) *AgentRunService {
	return &AgentRunService{runs: runs, lanes: lanes, waves: waves, laneLog: laneLog, tickets: tickets}
}

// RunFilter narrows GET /runs. Lane, Wave and Ticket are references as the
// caller wrote them: a display id or a UUID.
type RunFilter struct {
	Status models.RunStatus
	Lane   string
	Wave   string
	Ticket string
}

// runView is a run as the API returns it, with its duration at now.
func runView(run *models.AgentRun, now time.Time) *models.AgentRunView {
	end := now
	if run.EndedAt != nil {
		end = *run.EndedAt
	}
	seconds := int64(end.Sub(run.StartedAt) / time.Second)
	if seconds < 0 {
		seconds = 0
	}
	return &models.AgentRunView{AgentRun: *run, DurationSeconds: seconds}
}

// runNames fills in the display ids of the lanes, waves and tickets that runs
// name. It reads each record once, so a page of runs in one lane costs one
// read of that lane.
type runNames struct {
	svc       *AgentRunService
	projectID uuid.UUID
	lanes     map[uuid.UUID]string
	waves     map[uuid.UUID]string
	tickets   map[uuid.UUID]string
}

func (s *AgentRunService) names(projectID uuid.UUID) *runNames {
	return &runNames{svc: s, projectID: projectID,
		lanes: map[uuid.UUID]string{}, waves: map[uuid.UUID]string{}, tickets: map[uuid.UUID]string{}}
}

// name returns the display id of the record with the given id, reading it
// with read the first time. A record that cannot be read has no name: the
// run is still answered, with the UUID alone.
func runName(known map[uuid.UUID]string, id *uuid.UUID, read func(uuid.UUID) (string, error)) string {
	if id == nil {
		return ""
	}
	name, ok := known[*id]
	if !ok {
		name, _ = read(*id)
		known[*id] = name
	}
	return name
}

// fill sets the display ids on a run's view.
func (n *runNames) fill(ctx context.Context, view *models.AgentRunView) *models.AgentRunView {
	view.LaneDisplayID = runName(n.lanes, view.LaneID, func(id uuid.UUID) (string, error) {
		lane, err := n.svc.lanes.GetByID(ctx, n.projectID, id)
		if err != nil {
			return "", err
		}
		return lane.DisplayID, nil
	})
	view.WaveDisplayID = runName(n.waves, view.WaveID, func(id uuid.UUID) (string, error) {
		wave, err := n.svc.waves.GetByID(ctx, n.projectID, id)
		if err != nil {
			return "", err
		}
		return wave.DisplayID, nil
	})
	view.TicketDisplayID = runName(n.tickets, view.TicketID, func(id uuid.UUID) (string, error) {
		ticket, err := n.svc.tickets.GetByID(ctx, n.projectID, id)
		if err != nil {
			return "", err
		}
		return ticket.DisplayID, nil
	})
	return view
}

// missingRef turns "no such record" into a refusal of the field that named it;
// any other error is passed on.
func missingRef(err error, field, kind, ref string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf("no %s %s in this project", kind, ref)}
	}
	return err
}

// resolveLane finds the project's lane named by a display id or a UUID.
func (s *AgentRunService) resolveLane(ctx context.Context, project *models.Project, field, ref string) (*models.Lane, error) {
	if id, err := uuid.Parse(ref); err == nil {
		lane, err := s.lanes.GetByID(ctx, project.ID, id)
		return lane, missingRef(err, field, "lane", ref)
	}
	code, number, ok := models.ParseLaneDisplayID(strings.ToUpper(ref))
	if !ok {
		return nil, &InvalidFieldError{Field: field, Message: fmt.Sprintf("expected a lane's display id (such as HDN-L3) or UUID, got %q", ref)}
	}
	if code != project.Code {
		return nil, missingRef(pgx.ErrNoRows, field, "lane", ref)
	}
	lane, err := s.lanes.GetByNumber(ctx, project.ID, number)
	return lane, missingRef(err, field, "lane", ref)
}

// resolveWave finds the project's wave named by a display id or a UUID.
func (s *AgentRunService) resolveWave(ctx context.Context, project *models.Project, field, ref string) (*models.Wave, error) {
	if id, err := uuid.Parse(ref); err == nil {
		wave, err := s.waves.GetByID(ctx, project.ID, id)
		return wave, missingRef(err, field, "wave", ref)
	}
	code, laneNumber, seq, ok := models.ParseWaveDisplayID(strings.ToUpper(ref))
	if !ok {
		return nil, &InvalidFieldError{Field: field, Message: fmt.Sprintf("expected a wave's display id (such as HDN-L3-W2) or UUID, got %q", ref)}
	}
	if code != project.Code {
		return nil, missingRef(pgx.ErrNoRows, field, "wave", ref)
	}
	lane, err := s.lanes.GetByNumber(ctx, project.ID, laneNumber)
	if err != nil {
		return nil, missingRef(err, field, "wave", ref)
	}
	wave, err := s.waves.GetBySeq(ctx, lane.ID, seq)
	return wave, missingRef(err, field, "wave", ref)
}

// resolveTicket finds the project's ticket named by a display id or a UUID.
// A deleted ticket is found too: the caller decides what that means.
func (s *AgentRunService) resolveTicket(ctx context.Context, project *models.Project, field, ref string) (*models.Ticket, error) {
	id, err := uuid.Parse(ref)
	if err != nil {
		id, err = s.tickets.GetIDByDisplayID(ctx, project.ID, strings.ToUpper(ref))
		if err != nil {
			return nil, missingRef(err, field, "ticket", ref)
		}
	}
	ticket, err := s.tickets.GetByID(ctx, project.ID, id)
	return ticket, missingRef(err, field, "ticket", ref)
}

// Start records the launch of a sub-agent. The lane, wave, ticket and the
// runs it names must be the project's, and must agree with one another
// (placeRun). A run started in a lane that already has as many running runs
// as its agent cap is still started: the answer carries a warning and the
// lane's log gets a cap_exceeded entry.
func (s *AgentRunService) Start(ctx context.Context, project *models.Project, req models.StartRunRequest) (*models.AgentRunView, error) {
	if err := checkLengths(req); err != nil {
		return nil, err
	}
	run := &models.AgentRun{
		Role: req.Role, Model: req.Model, Label: req.Label, Worktree: req.Worktree, Branch: req.Branch,
		ResumedFrom: req.ResumedFrom, ParentRunID: req.ParentRunID,
		// As with a cost report, figures are measured only when the request
		// says so.
		Estimated: req.Estimated == nil || *req.Estimated,
	}

	lane, err := s.placeRun(ctx, project, req, run)
	if err != nil {
		return nil, err
	}
	for _, other := range []struct {
		field string
		id    *uuid.UUID
	}{{"resumed_from", req.ResumedFrom}, {"parent_run_id", req.ParentRunID}} {
		if other.id == nil {
			continue
		}
		if _, err := s.runs.GetByID(ctx, project.ID, *other.id); err != nil {
			return nil, missingRef(err, other.field, "run", other.id.String())
		}
	}

	// A run in a lane is counted and stored under the lane's lock, and
	// refused while the lane's gate is with the owner.
	running, err := s.runs.CreateInLane(ctx, project.ID, run)
	var submitted *repository.GateSubmittedError
	if errors.As(err, &submitted) {
		return nil, &LaneGateSubmittedError{Message: fmt.Sprintf(
			"lane %s takes no new run while its gate %s is submitted: the owner is deciding on the lane as it stands. "+
				"Take the submission back with POST /gates/%s/withdraw, or start the run outside the lane", lane.DisplayID, submitted.Gate, submitted.Gate)}
	}
	if err != nil {
		return nil, err
	}
	out := s.names(project.ID).fill(ctx, runView(run, time.Now()))
	if lane == nil {
		return out, nil
	}

	if running >= lane.AgentCap {
		out.Warning = overCapWarning(lane, running+1)
		_ = s.laneLog.Append(ctx, &models.LaneLogEntry{
			LaneID:  lane.ID,
			WaveID:  run.WaveID,
			Kind:    models.LaneLogKindCapExceeded,
			Message: fmt.Sprintf("Run started %s: the lane already had %d running", out.Warning, running),
			Metadata: map[string]any{
				"run_id": run.ID, "running": running + 1, "agent_cap": lane.AgentCap, "role": run.Role, "label": run.Label,
			},
		})
	}
	return out, nil
}

// placeRun sets the lane, wave and ticket of a run that is starting and
// returns its lane, or nil for a run outside any lane.
//
//   - A wave puts the run in the wave's lane; a lane named with it must be
//     that lane.
//   - A ticket without a wave puts the run in the ticket's open wave, as an
//     event on the ticket would be. A lane named with it must be that wave's
//     lane. A ticket in no open wave leaves the run where the request put
//     it: in the lane named, or in none.
//   - A ticket with a wave must be one of that wave's tickets. The wave may
//     be closed: a review after the merge is still a run of the wave, and so
//     it has to be named.
func (s *AgentRunService) placeRun(ctx context.Context, project *models.Project, req models.StartRunRequest, run *models.AgentRun) (*models.Lane, error) {
	var lane *models.Lane
	var wave *models.Wave
	var ticket *models.Ticket
	var err error
	if req.Lane != "" {
		if lane, err = s.resolveLane(ctx, project, "lane", req.Lane); err != nil {
			return nil, err
		}
	}
	if req.Wave != "" {
		if wave, err = s.resolveWave(ctx, project, "wave", req.Wave); err != nil {
			return nil, err
		}
		if lane != nil && wave.LaneID != lane.ID {
			return nil, &InvalidFieldError{Field: "wave", Message: fmt.Sprintf("%s is not a wave of lane %s", wave.DisplayID, lane.DisplayID)}
		}
	}
	if req.Ticket != "" {
		if ticket, err = s.resolveTicket(ctx, project, "ticket", req.Ticket); err != nil {
			return nil, err
		}
		if ticket.DeletedAt != nil {
			return nil, deletedTicket(ticket)
		}
		run.TicketID = &ticket.ID

		var open *models.Wave
		openID, err := s.waves.OpenWaveOf(ctx, ticket.ID)
		if err != nil {
			return nil, err
		}
		if openID != nil {
			if open, err = s.waves.GetByID(ctx, project.ID, *openID); err != nil {
				return nil, err
			}
		}
		switch {
		case wave != nil:
			in, err := s.waves.HasTicket(ctx, wave.ID, ticket.ID)
			if err != nil {
				return nil, err
			}
			if !in {
				where := "it is in no open wave: leave wave out for a run outside a wave, or put the ticket in the wave first with PUT /waves/{id}/tickets"
				if open != nil {
					where = fmt.Sprintf("it is in %s: name that wave, or leave wave out and the run goes there", open.DisplayID)
				}
				return nil, &InvalidFieldError{Field: "wave", Message: fmt.Sprintf(
					"%s is not a ticket of wave %s; %s", ticketName(ticket), wave.DisplayID, where)}
			}
		case open != nil:
			if lane != nil && open.LaneID != lane.ID {
				return nil, &InvalidFieldError{Field: "lane", Message: fmt.Sprintf(
					"%s is in wave %s, which is not a wave of lane %s: leave lane out and the run goes to the ticket's wave, or name the wave the run is for",
					ticketName(ticket), open.DisplayID, lane.DisplayID)}
			}
			wave = open
		}
	}
	if wave != nil {
		run.WaveID = &wave.ID
		if lane == nil {
			if lane, err = s.lanes.GetByID(ctx, project.ID, wave.LaneID); err != nil {
				return nil, err
			}
		}
	}
	if lane != nil {
		run.LaneID = &lane.ID
	}
	return lane, nil
}

// touch records a heartbeat on the run's lane, when it has one. A heartbeat
// that fails does not fail the write it follows.
func (s *AgentRunService) touch(ctx context.Context, run *models.AgentRun) {
	if run.LaneID != nil {
		_ = s.lanes.Touch(ctx, run.ProjectID, *run.LaneID)
	}
}

func runChange(model, label, worktree, branch *string, usage models.RunUsageFields) repository.AgentRunChange {
	return repository.AgentRunChange{
		Model: model, Label: label, Worktree: worktree, Branch: branch,
		TokensIn: usage.TokensIn, TokensOut: usage.TokensOut, Dollars: usage.Dollars, Estimated: usage.Estimated,
	}
}

// Update changes the fields of a run that the request sends. The figures are
// the run's totals so far and replace what it held. A run that has ended can
// still be corrected, and its ticket's cost follows.
func (s *AgentRunService) Update(ctx context.Context, projectID, id uuid.UUID, req models.UpdateRunRequest) (*models.AgentRunView, error) {
	if err := firstError(req.RunUsageFields.Validate(), checkLengths(req)); err != nil {
		return nil, err
	}
	run, err := s.runs.Update(ctx, projectID, id, runChange(req.Model, req.Label, req.Worktree, req.Branch, req.RunUsageFields))
	if err != nil {
		return nil, err
	}
	s.touch(ctx, run)
	return s.names(projectID).fill(ctx, runView(run, time.Now())), nil
}

// End ends a running run with a status, an outcome and its final figures;
// figures the request leaves out stay as the run held them. When the run has
// a ticket, the ticket's cost is recomputed. Ending a run that has ended is a
// RunEndedError.
func (s *AgentRunService) End(ctx context.Context, projectID, id uuid.UUID, req models.EndRunRequest) (*models.AgentRunView, error) {
	switch {
	case req.Status == "":
		return nil, &InvalidFieldError{Field: "status", Message: "required: how the run ended, one of succeeded, failed, abandoned"}
	case !req.Status.IsEnded():
		return nil, &InvalidFieldError{Field: "status", Message: "a run ends as succeeded, failed or abandoned, not as running"}
	}
	if err := firstError(req.RunUsageFields.Validate(), checkLengths(req)); err != nil {
		return nil, err
	}

	run, err := s.runs.End(ctx, projectID, id, req.Status, req.Outcome, runChange(req.Model, nil, nil, nil, req.RunUsageFields))
	if errors.Is(err, pgx.ErrNoRows) {
		// No running run of that id: it does not exist, or it has ended.
		existing, getErr := s.runs.GetByID(ctx, projectID, id)
		if getErr != nil {
			return nil, getErr
		}
		return nil, &RunEndedError{Status: existing.Status, At: existing.EndedAt}
	}
	if err != nil {
		return nil, err
	}
	s.touch(ctx, run)
	return s.names(projectID).fill(ctx, runView(run, time.Now())), nil
}

// List returns the project's runs that match the filter, newest first, and
// how many match in all. A run that is running carries how long it has been.
func (s *AgentRunService) List(ctx context.Context, project *models.Project, filter RunFilter, params models.PaginationParams) ([]models.AgentRunView, int, error) {
	f := repository.AgentRunFilter{Status: filter.Status}
	if filter.Lane != "" {
		lane, err := s.resolveLane(ctx, project, "lane", filter.Lane)
		if err != nil {
			return nil, 0, err
		}
		f.LaneID = &lane.ID
	}
	if filter.Wave != "" {
		wave, err := s.resolveWave(ctx, project, "wave", filter.Wave)
		if err != nil {
			return nil, 0, err
		}
		f.WaveID = &wave.ID
	}
	if filter.Ticket != "" {
		ticket, err := s.resolveTicket(ctx, project, "ticket", filter.Ticket)
		if err != nil {
			return nil, 0, err
		}
		f.TicketID = &ticket.ID
	}

	runs, total, err := s.runs.List(ctx, project.ID, f, params)
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	names := s.names(project.ID)
	out := make([]models.AgentRunView, len(runs))
	for i := range runs {
		out[i] = *names.fill(ctx, runView(&runs[i], now))
	}
	return out, total, nil
}

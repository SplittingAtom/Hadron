package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// Codes of the refusals a deploy write answers with 409.
const (
	DeployCodeWaveNotMerged = "WAVE_NOT_MERGED"
	DeployCodeRunning       = "DEPLOY_RUNNING"
	DeployCodeNotRunning    = "DEPLOY_NOT_RUNNING"
	DeployCodeFinished      = "DEPLOY_FINISHED"
)

// DeployConflictError reports a deploy write that the state of the wave or of
// the deploy does not allow. Handlers map it to 409 with its code.
type DeployConflictError struct {
	Code    string
	Message string
}

func (e *DeployConflictError) Error() string { return e.Message }

// DeployService holds the rules of deploy records.
//
// A deploy is started on a wave that is merged, or already deployed (a
// redeploy, or a deploy to another environment), and on no other: a wave
// that is planned or active has work that is not on the main branch yet, and
// a closed or cancelled one is finished with. A wave has one running deploy
// for each environment at most.
//
// A running deploy is finished once, as succeeded, failed or rolled_back. A
// succeeded deploy moves a merged wave to deployed and writes a deployed
// event on each merged ticket of the wave; a failed or rolled_back one
// changes neither. A succeeded deploy can later be marked rolled_back: that
// corrects the record of the deploy and is written to the lane log, and
// nothing else follows from it. The wave stays deployed and the tickets keep
// their deployed events, which say what happened; the coordinator starts
// another deploy for whatever replaces the one rolled back.
//
// Finishing a deploy again with the status it already has changes nothing and
// answers with the record as it is, so a finish whose answer was lost can be
// sent again. Any other status on a finished deploy is refused.
//
// Every write is one transaction in the repository: the deploy, the wave,
// the tickets' events with their log mirrors, the lane log entry (kind
// status, with metadata.event deploy_started, deploy_succeeded, deploy_failed
// or deploy_rolled_back) and the lane's heartbeat.
type DeployService struct {
	deploys *repository.DeployRepo
	waves   *repository.WaveRepo
	lanes   *LaneService
}

func NewDeployService(deploys *repository.DeployRepo, waves *repository.WaveRepo, lanes *LaneService) *DeployService {
	return &DeployService{deploys: deploys, waves: waves, lanes: lanes}
}

// checkDeployText trims a text field of a deploy and refuses one too long for
// its column.
func checkDeployText(field, value string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if n := len(value); n > limit {
		return "", &InvalidFieldError{Field: field, Message: fmt.Sprintf("expected %d characters or fewer, got %d", limit, n)}
	}
	return value, nil
}

// deployName is a deploy in the words of a message: its wave, its
// environment and what was deployed.
func deployName(d *models.Deploy) string {
	name := fmt.Sprintf("Deploy of %s to %s", d.WaveDisplayID, d.Environment)
	var what []string
	if d.Version != "" {
		what = append(what, d.Version)
	}
	if d.CommitSHA != "" {
		what = append(what, shortSHA(d.CommitSHA))
	}
	if len(what) > 0 {
		name += " (" + strings.Join(what, ", ") + ")"
	}
	return name
}

// shortSHA is a commit as people write it: its first twelve characters.
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// deployMetadata is the metadata of a deploy's lane log entry.
func deployMetadata(event string, d *models.Deploy, actor string, extra map[string]any) map[string]any {
	fields := map[string]any{
		"event": event, "deploy_id": d.ID.String(), "wave": d.WaveDisplayID,
		"environment": d.Environment, "status": string(d.Status),
	}
	if d.Version != "" {
		fields["version"] = d.Version
	}
	if d.CommitSHA != "" {
		fields["commit_sha"] = d.CommitSHA
	}
	for k, v := range extra {
		fields[k] = v
	}
	return withActor(actor, fields)
}

func deployEntry(d *models.Deploy, message string, metadata map[string]any) *models.LaneLogEntry {
	return &models.LaneLogEntry{
		LaneID: d.LaneID, WaveID: &d.WaveID, Kind: models.LaneLogKindStatus,
		Message: message, Metadata: metadata,
	}
}

// detail is a deploy with its wave's status and the tickets that hold a
// deployed event for it.
func (s *DeployService) detail(ctx context.Context, projectID uuid.UUID, d *models.Deploy) (*models.DeployDetail, error) {
	wave, err := s.waves.GetByID(ctx, projectID, d.WaveID)
	if err != nil {
		return nil, err
	}
	tickets, err := s.deploys.DeployedTickets(ctx, d)
	if err != nil {
		return nil, err
	}
	return &models.DeployDetail{Deploy: *d, WaveStatus: wave.Status, DeployedTickets: tickets}, nil
}

// Start records that a deploy of the wave has begun.
func (s *DeployService) Start(ctx context.Context, projectID uuid.UUID, wave *models.Wave, req models.StartDeployRequest, actor string) (*models.DeployDetail, error) {
	environment, err := checkDeployText("environment", req.Environment, models.MaxDeployEnvironment)
	if err != nil {
		return nil, err
	}
	if environment == "" {
		return nil, &InvalidFieldError{Field: "environment", Message: "say where the wave is being deployed, such as production or staging"}
	}
	version, err := checkDeployText("version", req.Version, models.MaxDeployVersion)
	if err != nil {
		return nil, err
	}
	commit, err := checkDeployText("commit_sha", req.CommitSHA, models.MaxDeployCommitSHA)
	if err != nil {
		return nil, err
	}
	if wave.Status != models.WaveStatusMerged && wave.Status != models.WaveStatusDeployed {
		return nil, &DeployConflictError{Code: DeployCodeWaveNotMerged, Message: fmt.Sprintf(
			"wave %s is %s: a deploy is started on a wave that is merged, or deployed already for a redeploy; move the wave to merged first with POST /waves/%s/transition",
			wave.DisplayID, wave.Status, wave.DisplayID)}
	}

	d := &models.Deploy{Environment: environment, Version: version, CommitSHA: commit, Notes: req.Notes, StartedBy: actor}
	err = s.deploys.CreateLogged(ctx, projectID, wave.ID, d, func(created *models.Deploy) *models.LaneLogEntry {
		return deployEntry(created, deployName(created)+" started", deployMetadata("deploy_started", created, actor, nil))
	})
	if errors.Is(err, repository.ErrDeployWaveNotMerged) {
		// The wave moved while this request was being handled.
		status := "no longer merged or deployed"
		if now, getErr := s.waves.GetByID(ctx, projectID, wave.ID); getErr == nil {
			status = string(now.Status)
		}
		return nil, &DeployConflictError{Code: DeployCodeWaveNotMerged, Message: fmt.Sprintf(
			"wave %s is %s: a deploy is started on a wave that is merged, or deployed already for a redeploy", wave.DisplayID, status)}
	}
	if errors.Is(err, repository.ErrDeployRunning) {
		message := fmt.Sprintf("a deploy of wave %s to %s is already running", wave.DisplayID, environment)
		if running, runErr := s.deploys.Running(ctx, wave.ID, environment); runErr == nil {
			message = fmt.Sprintf("deploy %s of wave %s to %s has been running since %s", running.ID, wave.DisplayID, environment,
				running.StartedAt.UTC().Format(time.RFC3339))
			if running.StartedBy != "" {
				message += ", started by " + running.StartedBy
			}
		}
		return nil, &DeployConflictError{Code: DeployCodeRunning, Message: message + fmt.Sprintf(
			": a wave has one running deploy for each environment; finish it first with POST /deploys/%s/finish", wave.DisplayID)}
	}
	if err != nil {
		return nil, err
	}
	return &models.DeployDetail{Deploy: *d, WaveStatus: wave.Status, DeployedTickets: []string{}}, nil
}

// Get returns one deploy of the project, or pgx.ErrNoRows.
func (s *DeployService) Get(ctx context.Context, projectID, id uuid.UUID) (*models.DeployDetail, error) {
	d, err := s.deploys.GetByID(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, projectID, d)
}

// ListByWave returns a wave's deploys, newest first: all of them, or those
// in one of statuses.
func (s *DeployService) ListByWave(ctx context.Context, wave *models.Wave, statuses []models.DeployStatus) ([]models.Deploy, error) {
	deploys, err := s.deploys.ListByWave(ctx, wave.ID)
	return inStatus(deploys, statuses), err
}

// ListByLane returns the deploys of a lane's waves, newest first: all of
// them, or those in one of statuses.
func (s *DeployService) ListByLane(ctx context.Context, lane *models.Lane, statuses []models.DeployStatus) ([]models.Deploy, error) {
	deploys, err := s.deploys.ListByLane(ctx, lane.ID)
	return inStatus(deploys, statuses), err
}

func inStatus(deploys []models.Deploy, statuses []models.DeployStatus) []models.Deploy {
	if len(statuses) == 0 {
		return deploys
	}
	out := []models.Deploy{}
	for _, d := range deploys {
		if contains(statuses, d.Status) {
			out = append(out, d)
		}
	}
	return out
}

// resolve finds the deploy a finish names: a deploy by its UUID, or the one
// running deploy of a wave named by its display id. A wave with running
// deploys to several environments needs the environment said.
func (s *DeployService) resolve(ctx context.Context, projectID uuid.UUID, ref, environment string) (*models.Deploy, error) {
	ref = strings.TrimSpace(ref)
	if id, err := uuid.Parse(ref); err == nil {
		return s.deploys.GetByID(ctx, projectID, id)
	}
	wave, err := s.lanes.ResolveWave(ctx, projectID, ref)
	if err != nil {
		return nil, err
	}
	all, err := s.deploys.ListByWave(ctx, wave.ID)
	if err != nil {
		return nil, err
	}
	environment = strings.TrimSpace(environment)
	var running []models.Deploy
	var environments []string
	for _, d := range all {
		if d.Status != models.DeployStatusRunning {
			continue
		}
		environments = append(environments, d.Environment)
		if environment == "" || d.Environment == environment {
			running = append(running, d)
		}
	}
	switch {
	case len(running) == 1:
		return &running[0], nil
	case len(running) > 1:
		return nil, &InvalidFieldError{Field: "environment", Message: fmt.Sprintf(
			"wave %s has running deploys to %s: say which to finish, or name the deploy by its UUID", wave.DisplayID, strings.Join(environments, ", "))}
	}
	where := ""
	if environment != "" {
		where = " to " + environment
	}
	message := fmt.Sprintf("wave %s has no running deploy%s", wave.DisplayID, where)
	switch {
	case len(environments) > 0:
		message += "; it has one to " + strings.Join(environments, ", ")
	case len(all) > 0:
		message += fmt.Sprintf("; its last deploy, %s to %s, is %s, and a finished deploy is named by its UUID", all[0].ID, all[0].Environment, all[0].Status)
	default:
		message += fmt.Sprintf("; start one with POST /waves/%s/deploys", wave.DisplayID)
	}
	return nil, &DeployConflictError{Code: DeployCodeNotRunning, Message: message}
}

// Finish ends the deploy that ref names with the result the request gives:
// see DeployService for what each result does.
func (s *DeployService) Finish(ctx context.Context, projectID uuid.UUID, ref string, req models.FinishDeployRequest, actor string) (*models.DeployDetail, error) {
	switch {
	case req.Status == "":
		return nil, &InvalidFieldError{Field: "status", Message: "required: how the deploy ended, one of succeeded, failed, rolled_back"}
	case !req.Status.IsFinished():
		return nil, &InvalidFieldError{Field: "status", Message: "a deploy is finished as succeeded, failed or rolled_back, not as running"}
	}
	for _, count := range []struct {
		field string
		value *int
	}{{"browser_passed", req.BrowserPassed}, {"browser_failed", req.BrowserFailed}} {
		if count.value != nil && *count.value < 0 {
			return nil, &InvalidFieldError{Field: count.field, Message: fmt.Sprintf("expected 0 or more, got %d", *count.value)}
		}
	}
	for _, text := range []struct {
		field string
		value *string
		limit int
	}{{"version", req.Version, models.MaxDeployVersion}, {"commit_sha", req.CommitSHA, models.MaxDeployCommitSHA}} {
		if text.value == nil {
			continue
		}
		trimmed, err := checkDeployText(text.field, *text.value, text.limit)
		if err != nil {
			return nil, err
		}
		*text.value = trimmed
	}

	d, err := s.resolve(ctx, projectID, ref, req.Environment)
	if err != nil {
		return nil, err
	}
	if d.Status == models.DeployStatusRunning {
		out, err := s.deploys.FinishLogged(ctx, projectID, d.ID, repository.DeployFinish{
			Status: req.Status, BrowserPassed: req.BrowserPassed, BrowserFailed: req.BrowserFailed,
			Notes: req.Notes, Version: req.Version, CommitSHA: req.CommitSHA,
			Mirror: deployedMirror,
			Entry:  func(out *repository.DeployOutcome) *models.LaneLogEntry { return finishEntry(out, actor) },
		})
		if err == nil {
			return s.detail(ctx, projectID, out.Deploy)
		}
		if !errors.Is(err, repository.ErrDeployNotRunning) {
			return nil, err
		}
		// Another request finished it first: answer as for a finished deploy.
		if d, err = s.deploys.GetByID(ctx, projectID, d.ID); err != nil {
			return nil, err
		}
	}
	return s.finished(ctx, projectID, d, req, actor)
}

// finished answers a finish of a deploy that is not running: the record as
// it is when it already has the status asked for, a rollback for a succeeded
// deploy, and a refusal otherwise.
func (s *DeployService) finished(ctx context.Context, projectID uuid.UUID, d *models.Deploy, req models.FinishDeployRequest, actor string) (*models.DeployDetail, error) {
	if d.Status == req.Status {
		return s.detail(ctx, projectID, d)
	}
	if d.Status != models.DeployStatusSucceeded || req.Status != models.DeployStatusRolledBack {
		when := ""
		if d.FinishedAt != nil {
			when = " at " + d.FinishedAt.UTC().Format(time.RFC3339)
		}
		return nil, &DeployConflictError{Code: DeployCodeFinished, Message: fmt.Sprintf(
			"deploy %s of wave %s to %s is already %s (finished%s): a deploy is finished once, and only a succeeded one can still be marked rolled_back; start another with POST /waves/%s/deploys",
			d.ID, d.WaveDisplayID, d.Environment, d.Status, when, d.WaveDisplayID)}
	}
	for _, extra := range []struct {
		field string
		sent  bool
	}{{"browser_passed", req.BrowserPassed != nil}, {"browser_failed", req.BrowserFailed != nil},
		{"version", req.Version != nil}, {"commit_sha", req.CommitSHA != nil}} {
		if extra.sent {
			return nil, &InvalidFieldError{Field: extra.field, Message: fmt.Sprintf(
				"deploy %s has succeeded and is being marked rolled_back: that takes notes only, and the record of what was deployed stays", d.ID)}
		}
	}
	rolled, err := s.deploys.RollBackLogged(ctx, projectID, d.ID, req.Notes, func(rolled *models.Deploy) *models.LaneLogEntry {
		entry := deployEntry(rolled,
			fmt.Sprintf("%s rolled back after it succeeded: wave %s and its tickets' deployed events stay as they are", deployName(rolled), rolled.WaveDisplayID),
			deployMetadata("deploy_rolled_back", rolled, actor, nil))
		if req.Notes != nil {
			entry.Reason = strings.TrimSpace(*req.Notes)
		}
		return entry
	})
	if errors.Is(err, repository.ErrDeployNotSucceeded) {
		// Another request rolled it back first.
		if rolled, err = s.deploys.GetByID(ctx, projectID, d.ID); err == nil && rolled.Status != req.Status {
			err = &DeployConflictError{Code: DeployCodeFinished, Message: fmt.Sprintf("deploy %s is %s", rolled.ID, rolled.Status)}
		}
	}
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, projectID, rolled)
}

// finishEntry is the lane log entry of a finished deploy: how it ended, what
// that did to the wave and which tickets got a deployed event. The deploy's
// notes are its reason when it did not succeed.
func finishEntry(out *repository.DeployOutcome, actor string) *models.LaneLogEntry {
	d := out.Deploy
	extra := map[string]any{"browser_passed": d.BrowserPassed, "browser_failed": d.BrowserFailed}
	message := fmt.Sprintf("%s %s", deployName(d), d.Status)
	switch {
	case out.WaveDeployed:
		message += fmt.Sprintf(": wave %s merged -> deployed", d.WaveDisplayID)
		extra["from"], extra["to"] = string(models.WaveStatusMerged), string(models.WaveStatusDeployed)
	default:
		message += fmt.Sprintf(": wave %s stays %s", d.WaveDisplayID, out.WaveStatus)
	}
	if d.Status == models.DeployStatusSucceeded {
		tickets := out.Tickets
		if tickets == nil {
			tickets = []string{}
		}
		extra["tickets"] = tickets
		if len(tickets) > 0 {
			message += "; deployed event on " + strings.Join(tickets, ", ")
		} else {
			message += "; no merged ticket took a deployed event"
		}
	}
	entry := deployEntry(d, message, deployMetadata("deploy_"+string(d.Status), d, actor, extra))
	if d.Status != models.DeployStatusSucceeded {
		entry.Reason = strings.TrimSpace(d.Notes)
	}
	return entry
}

// deployedMirror is the execution log entry that mirrors a deployed event a
// deploy wrote, as TicketEventService.Record mirrors a reported one.
func deployedMirror(event *models.TicketEvent, attempt int) *models.ExecutionLogEntry {
	return &models.ExecutionLogEntry{
		Attempt:   attempt,
		EventType: models.MilestoneLogEventType,
		Kind:      models.EventLogKind(event.Type),
		Message:   milestoneMessage(event),
		Metadata:  map[string]any{"event": event},
	}
}

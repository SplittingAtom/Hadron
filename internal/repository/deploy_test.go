package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func waveStatus(t *testing.T, waveID uuid.UUID) (status string) {
	t.Helper()
	if err := pool(t).QueryRow(context.Background(), `SELECT status FROM waves WHERE id = $1`, waveID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestDeployCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewDeployRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane := newLane(t, project.ID)
	wave, second := newWave(t, lane.ID), newWave(t, lane.ID)

	d := &models.Deploy{Environment: "staging", Version: "v0.2.0", CommitSHA: "0123456789abcdef0123456789abcdef01234567",
		Notes: "first", StartedBy: "coord"}
	if err := repo.Create(ctx, project.ID, wave.ID, d); err != nil {
		t.Fatal(err)
	}
	if d.ID == uuid.Nil || d.ProjectID != project.ID || d.WaveID != wave.ID || d.LaneID != lane.ID ||
		d.WaveDisplayID != wave.DisplayID || d.Status != models.DeployStatusRunning ||
		d.StartedAt.IsZero() || d.FinishedAt != nil || d.CreatedAt.IsZero() {
		t.Errorf("create did not fill the deploy in: %+v", d)
	}
	if d.Environment != "staging" || d.Version != "v0.2.0" || d.CommitSHA != "0123456789abcdef0123456789abcdef01234567" ||
		d.Notes != "first" || d.StartedBy != "coord" || d.BrowserPassed != 0 || d.BrowserFailed != 0 {
		t.Errorf("the deploy does not hold what it was given: %+v", d)
	}
	if n := count(t, `SELECT count(*) FROM lanes WHERE id = $1 AND last_heartbeat_at IS NOT NULL`, lane.ID); n != 1 {
		t.Error("starting a deploy did not set the lane's heartbeat")
	}

	// One deploy of a wave to an environment runs at a time.
	if err := repo.Create(ctx, project.ID, wave.ID, &models.Deploy{Environment: "staging"}); !errors.Is(err, repository.ErrDeployRunning) {
		t.Errorf("a second running deploy to staging: %v", err)
	}
	production := &models.Deploy{Environment: "production", StartedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	if err := repo.Create(ctx, project.ID, wave.ID, production); err != nil {
		t.Fatalf("a deploy to another environment: %v", err)
	}
	if !production.StartedAt.Equal(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("a given start time was not kept: %v", production.StartedAt)
	}
	elsewhere := &models.Deploy{Environment: "staging"}
	if err := repo.Create(ctx, project.ID, second.ID, elsewhere); err != nil {
		t.Fatalf("a deploy of another wave: %v", err)
	}

	// Through the project only.
	if err := repo.Create(ctx, other.ID, wave.ID, &models.Deploy{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project deployed the wave: %v", err)
	}
	if err := repo.Create(ctx, project.ID, uuid.New(), &models.Deploy{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a deploy of an unknown wave: %v", err)
	}
	if _, err := repo.GetByID(ctx, other.ID, d.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the deploy: %v", err)
	}
	if got, err := repo.GetByID(ctx, project.ID, d.ID); err != nil || got.ID != d.ID || got.Version != "v0.2.0" {
		t.Errorf("GetByID = %+v, %v", got, err)
	}

	if running, err := repo.Running(ctx, wave.ID, "staging"); err != nil || running.ID != d.ID {
		t.Errorf("Running(staging) = %+v, %v", running, err)
	}
	if _, err := repo.Running(ctx, wave.ID, "qa"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("Running(qa) = %v, want no rows", err)
	}
	// Newest first: the production deploy was started in the past.
	byWave, err := repo.ListByWave(ctx, wave.ID)
	if err != nil || len(byWave) != 2 || byWave[0].ID != d.ID || byWave[1].ID != production.ID {
		t.Errorf("ListByWave = %+v, %v", byWave, err)
	}
	byLane, err := repo.ListByLane(ctx, lane.ID)
	if err != nil || len(byLane) != 3 || byLane[0].ID != elsewhere.ID || byLane[2].ID != production.ID {
		t.Errorf("ListByLane = %+v, %v; want the lane's three deploys, newest first", byLane, err)
	}
	if none, err := repo.ListByWave(ctx, uuid.New()); err != nil || len(none) != 0 {
		t.Errorf("ListByWave(unknown) = %+v, %v", none, err)
	}

	// A deploy goes with its wave.
	exec(t, `DELETE FROM waves WHERE id = $1`, second.ID)
	if _, err := repo.GetByID(ctx, project.ID, elsewhere.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a deploy outlived its wave: %v", err)
	}
}

func TestDeployFinish(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewDeployRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane := activeLane(t, project.ID)
	wave := newWave(t, lane.ID)
	exec(t, `UPDATE waves SET status = 'merged', merged_at = NOW() WHERE id = $1`, wave.ID)
	start := func(environment string) *models.Deploy {
		t.Helper()
		d := &models.Deploy{Environment: environment, Version: "v1", Notes: "started"}
		if err := repo.Create(ctx, project.ID, wave.ID, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	entry := func() *models.LaneLogEntry {
		return &models.LaneLogEntry{LaneID: lane.ID, WaveID: &wave.ID, Kind: models.LaneLogKindStatus, Message: "Wave deployed"}
	}
	logged := func() int { return count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, lane.ID) }

	// A result that is not one.
	d := start("staging")
	for _, status := range []models.DeployStatus{models.DeployStatusRunning, "", "exploded"} {
		if _, _, err := repo.Finish(ctx, project.ID, d.ID, repository.DeployFinish{Status: status}); err == nil {
			t.Errorf("a deploy was finished as %q", status)
		}
	}
	if _, _, err := repo.Finish(ctx, other.ID, d.ID, repository.DeployFinish{Status: models.DeployStatusFailed}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project finished the deploy: %v", err)
	}
	if _, _, err := repo.Finish(ctx, project.ID, uuid.New(), repository.DeployFinish{Status: models.DeployStatusFailed}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("an unknown deploy was finished: %v", err)
	}

	// A failed deploy leaves the wave merged and writes nothing to the log.
	failed, moved, err := repo.Finish(ctx, project.ID, d.ID, repository.DeployFinish{
		Status: models.DeployStatusFailed, BrowserPassed: ptr(7), BrowserFailed: ptr(2), Notes: ptr("login page broken"), WaveEntry: entry()})
	if err != nil {
		t.Fatal(err)
	}
	if moved || waveStatus(t, wave.ID) != "merged" || logged() != 0 {
		t.Errorf("a failed deploy moved the wave (%v, %s) or logged (%d)", moved, waveStatus(t, wave.ID), logged())
	}
	if failed.Status != models.DeployStatusFailed || failed.FinishedAt == nil || failed.BrowserPassed != 7 || failed.BrowserFailed != 2 ||
		failed.Notes != "login page broken" || failed.Version != "v1" {
		t.Errorf("failed: %+v", failed)
	}
	if _, _, err := repo.Finish(ctx, project.ID, d.ID, repository.DeployFinish{Status: models.DeployStatusSucceeded}); !errors.Is(err, repository.ErrDeployNotRunning) {
		t.Errorf("a finished deploy was finished again: %v", err)
	}
	if _, err := repo.RollBack(ctx, project.ID, d.ID, nil); !errors.Is(err, repository.ErrDeployNotSucceeded) {
		t.Errorf("a failed deploy was rolled back: %v", err)
	}

	// The environment is free again, and a deploy that is rolled back while
	// running also leaves the wave.
	d = start("staging")
	if rolled, moved, err := repo.Finish(ctx, project.ID, d.ID, repository.DeployFinish{Status: models.DeployStatusRolledBack}); err != nil ||
		moved || rolled.Status != models.DeployStatusRolledBack || rolled.FinishedAt == nil || rolled.Notes != "started" {
		t.Errorf("rolled back while running: %+v, %v, %v", rolled, moved, err)
	}

	// A succeeded deploy moves the merged wave to deployed, with its entry.
	d = start("staging")
	exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, lane.ID)
	succeeded, moved, err := repo.Finish(ctx, project.ID, d.ID, repository.DeployFinish{
		Status: models.DeployStatusSucceeded, Version: ptr("v1.0.1"), CommitSHA: ptr("abc123"), WaveEntry: entry()})
	if err != nil {
		t.Fatal(err)
	}
	if !moved || succeeded.Status != models.DeployStatusSucceeded || succeeded.Version != "v1.0.1" || succeeded.CommitSHA != "abc123" {
		t.Errorf("succeeded: %+v, wave moved %v", succeeded, moved)
	}
	if n := count(t, `SELECT count(*) FROM waves WHERE id = $1 AND status = 'deployed' AND deployed_at IS NOT NULL`, wave.ID); n != 1 {
		t.Errorf("the wave is %s after a succeeded deploy, want deployed with deployed_at", waveStatus(t, wave.ID))
	}
	if logged() != 1 {
		t.Errorf("%d lane log entries for the wave's move, want 1", logged())
	}
	if n := count(t, `SELECT count(*) FROM lanes WHERE id = $1 AND last_heartbeat_at IS NOT NULL`, lane.ID); n != 1 {
		t.Error("finishing a deploy did not set the lane's heartbeat")
	}

	// A second succeeded deploy (another environment) finds the wave deployed
	// already: it finishes, moves nothing and logs nothing.
	production := start("production")
	if _, moved, err := repo.Finish(ctx, project.ID, production.ID, repository.DeployFinish{
		Status: models.DeployStatusSucceeded, WaveEntry: entry()}); err != nil || moved || logged() != 1 {
		t.Errorf("a deploy of a deployed wave: moved %v, %d log entries, %v", moved, logged(), err)
	}

	// Rolled back afterwards: the time it finished is kept, the wave stays.
	if _, err := repo.RollBack(ctx, other.ID, d.ID, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project rolled the deploy back: %v", err)
	}
	rolled, err := repo.RollBack(ctx, project.ID, d.ID, ptr("reverted: errors in production"))
	if err != nil || rolled.Status != models.DeployStatusRolledBack || rolled.Notes != "reverted: errors in production" ||
		!rolled.FinishedAt.Equal(*succeeded.FinishedAt) {
		t.Errorf("rolled back: %+v, %v", rolled, err)
	}
	if waveStatus(t, wave.ID) != "deployed" {
		t.Errorf("a rollback moved the wave to %s", waveStatus(t, wave.ID))
	}
	if _, err := repo.RollBack(ctx, project.ID, d.ID, nil); !errors.Is(err, repository.ErrDeployNotSucceeded) {
		t.Errorf("a second rollback: %v", err)
	}
	if kept, err := repo.RollBack(ctx, project.ID, production.ID, nil); err != nil || kept.Notes != "started" {
		t.Errorf("a rollback without notes: %+v, %v", kept, err)
	}
}

// TestDeployConcurrentWrites starts and finishes the same deploy many times
// at once: one caller wins each.
func TestDeployConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewDeployRepo(pool(t))
	project := newProject(t, true)
	wave := newWave(t, activeLane(t, project.ID).ID)
	exec(t, `UPDATE waves SET status = 'merged' WHERE id = $1`, wave.ID)
	const callers = 8

	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = repo.Create(ctx, project.ID, wave.ID, &models.Deploy{Environment: "production"})
		}(i)
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, repository.ErrDeployRunning) {
			t.Errorf("a refused start: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d deploys of the wave were started at once", won)
	}
	running, err := repo.Running(ctx, wave.ID, "production")
	if err != nil {
		t.Fatal(err)
	}

	moves := make([]bool, callers)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status := models.DeployStatusSucceeded
			if i%2 == 1 {
				status = models.DeployStatusFailed
			}
			_, moves[i], errs[i] = repo.Finish(ctx, project.ID, running.ID, repository.DeployFinish{Status: status})
		}(i)
	}
	wg.Wait()
	won = 0
	for i, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, repository.ErrDeployNotRunning) || moves[i] {
			t.Errorf("a refused finish: %v (wave moved: %v)", err, moves[i])
		}
	}
	if won != 1 {
		t.Fatalf("%d finishes of the deploy won", won)
	}
	// The wave followed the result that won, and no other.
	final, _ := repo.GetByID(ctx, project.ID, running.ID)
	want := map[models.DeployStatus]string{models.DeployStatusSucceeded: "deployed", models.DeployStatusFailed: "merged"}[final.Status]
	if got := waveStatus(t, wave.ID); got != want {
		t.Errorf("the deploy %s and the wave is %s, want %s", final.Status, got, want)
	}
}

func TestDeployConstraints(t *testing.T) {
	ctx := context.Background()
	project := newProject(t, true)
	wave := newWave(t, newLane(t, project.ID).ID)
	d := &models.Deploy{}
	if err := repository.NewDeployRepo(pool(t)).Create(ctx, project.ID, wave.ID, d); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ sql, code string }{
		"an unknown status":              {`UPDATE deploys SET status = 'paused' WHERE id = $1`, "23514"},
		"finished without a time":        {`UPDATE deploys SET status = 'succeeded' WHERE id = $1`, "23514"},
		"running with a finish time":     {`UPDATE deploys SET finished_at = NOW() WHERE id = $1`, "23514"},
		"a negative browser count":       {`UPDATE deploys SET browser_failed = -1 WHERE id = $1`, "23514"},
		"two running in one environment": {`INSERT INTO deploys (project_id, wave_id) SELECT project_id, wave_id FROM deploys WHERE id = $1`, "23505"},
		"a deploy of no wave":            {`INSERT INTO deploys (project_id, wave_id) SELECT project_id, gen_random_uuid() FROM deploys WHERE id = $1`, "23503"},
	} {
		if _, err := pool(t).Exec(ctx, c.sql, d.ID); pgCode(err) != c.code {
			t.Errorf("%s: %v, want SQLSTATE %s", name, err, c.code)
		}
	}
}

func TestDeployDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewDeployRepo(closedPool(t))
	id := uuid.New()
	_, _, finishErr := repo.Finish(ctx, id, id, repository.DeployFinish{Status: models.DeployStatusFailed})
	for name, err := range map[string]error{
		"Create":     repo.Create(ctx, id, id, &models.Deploy{}),
		"GetByID":    errOf(repo.GetByID(ctx, id, id)),
		"Running":    errOf(repo.Running(ctx, id, "")),
		"ListByWave": errOf(repo.ListByWave(ctx, id)),
		"ListByLane": errOf(repo.ListByLane(ctx, id)),
		"Finish":     finishErr,
		"RollBack":   errOf(repo.RollBack(ctx, id, id, nil)),
	} {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s on a closed pool: %v", name, err)
		}
	}
}

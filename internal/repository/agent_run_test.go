package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func TestAgentRunCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAgentRunRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	ticket := newTicket(t, project.ID)

	// A run that names nothing: every reference is optional.
	bare := &models.AgentRun{}
	if err := repo.Create(ctx, project.ID, bare); err != nil {
		t.Fatal(err)
	}
	if bare.ID == uuid.Nil || bare.ProjectID != project.ID || bare.Role != models.RunRoleImplementer ||
		bare.Status != models.RunStatusRunning || bare.StartedAt.IsZero() || bare.CreatedAt.IsZero() {
		t.Errorf("bare run = %+v", bare)
	}
	got, err := repo.GetByID(ctx, project.ID, bare.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LaneID != nil || got.WaveID != nil || got.TicketID != nil || got.ParentRunID != nil || got.ResumedFrom != nil ||
		got.EndedAt != nil || got.TokensIn != 0 || got.Dollars != 0 || got.Estimated || got.Model != "" {
		t.Errorf("bare run read back as %+v", got)
	}

	started := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	ended := started.Add(42 * time.Minute)
	full := &models.AgentRun{
		LaneID: &lane.ID, WaveID: &wave.ID, TicketID: &ticket, Role: models.RunRoleReviewer, Model: "model-x",
		Label: "review of P1-3", ParentRunID: &bare.ID, Worktree: "/work/trees/p1-3", Branch: "p1-3-schema",
		Status: models.RunStatusSucceeded, Outcome: "approved with two follow-ups", ResumedFrom: &bare.ID,
		StartedAt: started, EndedAt: &ended, TokensIn: 5_000_000_000, TokensOut: 1234, Dollars: 12.345678, Estimated: true,
	}
	if err := repo.Create(ctx, project.ID, full); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetByID(ctx, project.ID, full.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *got.LaneID != lane.ID || *got.WaveID != wave.ID || *got.TicketID != ticket || got.Role != models.RunRoleReviewer ||
		got.Model != "model-x" || got.Label != "review of P1-3" || *got.ParentRunID != bare.ID ||
		got.Worktree != "/work/trees/p1-3" || got.Branch != "p1-3-schema" || got.Status != models.RunStatusSucceeded ||
		got.Outcome != "approved with two follow-ups" || *got.ResumedFrom != bare.ID || !got.StartedAt.Equal(started) ||
		!got.EndedAt.Equal(ended) || got.TokensIn != 5_000_000_000 || got.TokensOut != 1234 ||
		got.Dollars != 12.345678 || !got.Estimated {
		t.Errorf("full run read back as %+v", got)
	}

	if _, err := repo.GetByID(ctx, newProject(t, true).ID, full.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("another project read the run: %v", err)
	}

	for name, run := range map[string]*models.AgentRun{
		"unknown role":    {Role: "manager"},
		"unknown status":  {Status: "paused"},
		"negative tokens": {TokensIn: -1},
		"negative output": {TokensOut: -1},
		"negative cost":   {Dollars: -0.01},
	} {
		if err := repo.Create(ctx, project.ID, run); pgCode(err) != "23514" {
			t.Errorf("%s: err = %v, want a check violation", name, err)
		}
	}
	missing := uuid.New()
	for name, run := range map[string]*models.AgentRun{
		"unknown lane":   {LaneID: &missing},
		"unknown wave":   {WaveID: &missing},
		"unknown ticket": {TicketID: &missing},
		"unknown parent": {ParentRunID: &missing},
		"unknown resume": {ResumedFrom: &missing},
	} {
		if err := repo.Create(ctx, project.ID, run); pgCode(err) != "23503" {
			t.Errorf("%s: err = %v, want a foreign key violation", name, err)
		}
	}
	if err := repo.Create(ctx, missing, &models.AgentRun{}); pgCode(err) != "23503" {
		t.Errorf("unknown project: err = %v, want a foreign key violation", err)
	}
}

func TestAgentRunList(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAgentRunRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	ticket := newTicket(t, project.ID)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	create := func(minute int, run models.AgentRun) uuid.UUID {
		t.Helper()
		run.StartedAt = base.Add(time.Duration(minute) * time.Minute)
		if err := repo.Create(ctx, project.ID, &run); err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	oldest := create(1, models.AgentRun{LaneID: &lane.ID, WaveID: &wave.ID, TicketID: &ticket, Status: models.RunStatusSucceeded})
	middle := create(2, models.AgentRun{LaneID: &lane.ID, WaveID: &wave.ID, TicketID: &ticket})
	newest := create(3, models.AgentRun{LaneID: &lane.ID})
	create(4, models.AgentRun{})
	// Another project's run never appears.
	if err := repo.Create(ctx, newProject(t, true).ID, &models.AgentRun{}); err != nil {
		t.Fatal(err)
	}

	ids := func(f repository.AgentRunFilter, params models.PaginationParams) ([]uuid.UUID, int) {
		t.Helper()
		runs, total, err := repo.List(ctx, project.ID, f, params)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]uuid.UUID, len(runs))
		for i, run := range runs {
			out[i] = run.ID
		}
		return out, total
	}
	same := func(got []uuid.UUID, want ...uuid.UUID) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	page := models.DefaultPagination()

	if got, total := ids(repository.AgentRunFilter{}, page); total != 4 || len(got) != 4 || got[1] != newest {
		t.Errorf("no filter: %d runs, total %d; want 4, newest first", len(got), total)
	}
	if got, total := ids(repository.AgentRunFilter{LaneID: &lane.ID}, page); total != 3 || !same(got, newest, middle, oldest) {
		t.Errorf("by lane: %v, total %d", got, total)
	}
	if got, _ := ids(repository.AgentRunFilter{WaveID: &wave.ID}, page); !same(got, middle, oldest) {
		t.Errorf("by wave: %v", got)
	}
	if got, _ := ids(repository.AgentRunFilter{TicketID: &ticket, Status: models.RunStatusRunning}, page); !same(got, middle) {
		t.Errorf("by ticket and status: %v", got)
	}
	if got, total := ids(repository.AgentRunFilter{LaneID: &lane.ID}, models.PaginationParams{Page: 2, PerPage: 2}); total != 3 || !same(got, oldest) {
		t.Errorf("page 2 of 2 by lane: %v, total %d", got, total)
	}
	if got, total := ids(repository.AgentRunFilter{Status: models.RunStatusFailed}, page); total != 0 || got == nil || len(got) != 0 {
		t.Errorf("no match: %v, total %d; want an empty list", got, total)
	}
}

func TestAgentRunRepoReportsDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAgentRunRepo(closedPool(t))
	id := uuid.New()
	if err := repo.Create(ctx, id, &models.AgentRun{}); err == nil {
		t.Error("create on a closed pool succeeded")
	}
	if _, err := repo.GetByID(ctx, id, id); err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("get on a closed pool: err = %v", err)
	}
	if _, _, err := repo.List(ctx, id, repository.AgentRunFilter{}, models.DefaultPagination()); err == nil {
		t.Error("list on a closed pool succeeded")
	}
}

package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// runEnd is a status a run ends with.
type runEnd string

func (runEnd) EnumName() string { return "run status" }
func (runEnd) EnumValues() []string {
	return []string{string(models.RunStatusSucceeded), string(models.RunStatusFailed), string(models.RunStatusAbandoned)}
}

type runArgs struct {
	Run       string         `json:"run" doc:"Leave out to start one"`
	Task      string         `json:"task"`
	Wave      string         `json:"wave"`
	Lane      string         `json:"lane"`
	Role      models.RunRole `json:"role"`
	Label     *string        `json:"label"`
	Model     *string        `json:"model"`
	Branch    *string        `json:"branch"`
	Worktree  *string        `json:"worktree"`
	TokensIn  *int64         `json:"tokens_in" doc:"Total so far"`
	TokensOut *int64         `json:"tokens_out"`
	Dollars   *float64       `json:"dollars"`
	Measured  bool           `json:"measured"`
	Status    runEnd         `json:"status" doc:"Ends it"`
	Outcome   string         `json:"outcome"`
}

// agentRun records a sub-agent: its launch, its usage, its end.
func (t *tools) agentRun(ctx context.Context, c *caller, a runArgs) (string, error) {
	estimated := !a.Measured
	usage := models.RunUsageFields{TokensIn: a.TokensIn, TokensOut: a.TokensOut, Dollars: a.Dollars}
	if a.TokensIn != nil || a.TokensOut != nil || a.Dollars != nil || a.Measured {
		usage.Estimated = &estimated
	}
	record := service.RunRecord{Task: a.Task, Wave: a.Wave, Lane: a.Lane, Role: a.Role,
		Change: models.UpdateRunRequest{Label: a.Label, Model: a.Model, Branch: a.Branch, Worktree: a.Worktree, RunUsageFields: usage},
		Status: models.RunStatus(a.Status), Outcome: a.Outcome}
	var id *uuid.UUID
	if a.Run != "" {
		run, err := t.run(ctx, c, a.Run)
		if err != nil {
			return "", err
		}
		id = &run.ID
	}
	run, err := t.LaneWork.RecordRun(ctx, c.project, id, record)
	if err != nil {
		return "", err
	}
	run.SetHealth(c.project.Settings, time.Now())
	return joined("; WARNING ", runRow(run), run.Warning), nil
}

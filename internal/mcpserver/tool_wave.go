package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// waveMove is a status a wave can be moved to.
type waveMove string

func (waveMove) EnumName() string { return "wave status" }
func (waveMove) EnumValues() []string {
	return []string{"active", "merged", "deployed", "closed", "cancelled"}
}

type deployArg struct {
	Environment  string              `json:"environment"`
	Version      *string             `json:"version"`
	CommitSHA    *string             `json:"commit_sha"`
	Notes        *string             `json:"notes"`
	Status       models.DeployStatus `json:"status"`
	ChecksPassed *int                `json:"checks_passed"`
	ChecksFailed *int                `json:"checks_failed"`
}

type waveArgs struct {
	Wave   string     `json:"wave" openapi:"required"`
	Status waveMove   `json:"status"`
	Reason string     `json:"reason" doc:"To cancel"`
	Deploy *deployArg `json:"deploy" schema:"names" doc:"starts one; a status (succeeded, failed, rolled_back) ends it"`
}

// wave moves a wave and records its deploys.
func (t *tools) wave(ctx context.Context, c *caller, a waveArgs) (string, error) {
	found, err := t.Lookup.Find(ctx, c.project, a.Wave)
	if err != nil {
		return "", fmt.Errorf("wave: %w", err)
	}
	if found.Wave == nil {
		return "", fmt.Errorf("wave: %s is not a wave", clip(a.Wave, 80))
	}
	step := service.WaveStep{Status: models.WaveStatus(a.Status), Reason: a.Reason}
	if d := a.Deploy; d != nil {
		if d.Status == "" {
			if d.ChecksPassed != nil || d.ChecksFailed != nil {
				return "", errors.New("deploy: checks_passed and checks_failed go with the status that ends a deploy")
			}
			step.StartDeploy = &models.StartDeployRequest{Environment: d.Environment, Version: value(d.Version), CommitSHA: value(d.CommitSHA), Notes: value(d.Notes)}
		} else {
			step.FinishDeploy = &models.FinishDeployRequest{Environment: d.Environment, Status: d.Status, Version: d.Version, CommitSHA: d.CommitSHA,
				Notes: d.Notes, BrowserPassed: d.ChecksPassed, BrowserFailed: d.ChecksFailed}
		}
	}
	wave, deploy, err := t.LaneWork.MoveWave(ctx, c.project.ID, found.Wave, step, c.agent)
	if err != nil {
		return "", err
	}
	text := waveHead(wave)
	if deploy != nil {
		text += "; deploy " + deployRow(&deploy.Deploy, time.Now())
		if deploy.Status != models.DeployStatusRunning && len(deploy.DeployedTickets) > 0 {
			text += "; marked deployed: " + strings.Join(deploy.DeployedTickets, ", ")
		}
	}
	return text, nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// WithDeploys gives the Lanes section its line of last deploys.
func (s *IgniteService) WithDeploys(deploys *repository.DeployRepo) *IgniteService {
	s.deployRepo = deploys
	return s
}

// lastDeploys reads the deploy each of the waves started last, in one query.
func (s *IgniteService) lastDeploys(ctx context.Context, waveIDs []uuid.UUID) (map[uuid.UUID]models.Deploy, error) {
	if s.deployRepo == nil {
		return nil, nil
	}
	return s.deployRepo.LatestByWaves(ctx, waveIDs)
}

// igniteClosedWaveDeploys is how long after a wave closed its last deploy is
// still on the Last deploys line: a wave closed a moment ago is what a fresh
// session is most likely to be asked about.
const igniteClosedWaveDeploys = 24 * time.Hour

// deployLine is the last deploy of each open wave of a lane, and of each wave
// closed within igniteClosedWaveDeploys, on one line, with its status and
// age: "" when none of those waves was ever deployed. A closed wave says when
// it closed. A deploy that failed or was rolled back is written in capitals
// with the wave's status, since the wave did not move, and with the start of
// its notes.
func (lb *laneBriefing) deployLine(waves []models.Wave, now time.Time) string {
	var parts []string
	for _, w := range waves {
		d, ok := lb.lastDeploy[w.ID]
		if !ok {
			continue
		}
		what := w.DisplayID
		switch {
		case waveOpen(w.Status):
		case w.Status == models.WaveStatusClosed && w.ClosedAt != nil && now.Sub(*w.ClosedAt) <= igniteClosedWaveDeploys:
			what += fmt.Sprintf(" (closed %s ago)", waited(now, *w.ClosedAt))
		default:
			continue
		}
		if d.Version != "" {
			what += " " + oneLine(d.Version, igniteTitleLength)
		}
		what += " to " + oneLine(d.Environment, igniteTitleLength)
		ended := d.StartedAt
		if d.FinishedAt != nil {
			ended = *d.FinishedAt
		}
		switch d.Status {
		case models.DeployStatusRunning:
			what += fmt.Sprintf(" running for %s", waited(now, d.StartedAt))
		case models.DeployStatusSucceeded:
			what += fmt.Sprintf(" succeeded %s ago", waited(now, ended))
		default:
			what += fmt.Sprintf(" %s %s ago (wave still %s)",
				strings.ToUpper(strings.ReplaceAll(string(d.Status), "_", " ")), waited(now, ended), w.Status)
			if d.Notes != "" {
				what += ": " + oneLine(d.Notes, igniteTitleLength)
			}
		}
		parts = append(parts, what)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Last deploys (open waves, and waves closed in the last 24h): " + strings.Join(parts, "; ")
}

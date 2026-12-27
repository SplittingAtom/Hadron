package repository_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/repository"
)

// The reads the briefing makes for a lane's last write, its runs' signs of
// life and the blocked tickets ask the database nothing when there is nothing
// to ask about, and hand a database failure on. What they return for a real
// lane is held by the briefing's own tests, in internal/api.
func TestBriefingReads(t *testing.T) {
	ctx := context.Background()
	lanes, runs := repository.NewLaneRepo(closedPool(t)), repository.NewAgentRunRepo(closedPool(t))

	if entries, err := lanes.LatestLogEntries(ctx, nil); err != nil || len(entries) != 0 {
		t.Errorf("the latest log entries of no lanes: %v, %v", entries, err)
	}
	if signs, err := runs.LastSigns(ctx, nil); err != nil || len(signs) != 0 {
		t.Errorf("the last signs of no runs: %v, %v", signs, err)
	}

	ids := []uuid.UUID{uuid.New()}
	if _, err := lanes.LatestLogEntries(ctx, ids); err == nil {
		t.Error("the latest log entries were read from a closed pool")
	}
	if _, err := runs.LastSigns(ctx, ids); err == nil {
		t.Error("the last signs were read from a closed pool")
	}
	if _, _, err := repository.NewTicketRepo(closedPool(t)).ListBlockedReady(ctx, ids[0], 5); err == nil {
		t.Error("the blocked tickets were read from a closed pool")
	}
}

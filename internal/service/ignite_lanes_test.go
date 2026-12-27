package service

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// TestBriefingPullRequest covers a pr_opened event that carries less than the
// API asks for today, as an imported one may: the briefing shows what there
// is and nothing when there is nothing.
func TestBriefingPullRequest(t *testing.T) {
	full, number, url, bare, none := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	lb := &laneBriefing{opened: map[uuid.UUID]models.TicketEvent{
		full:   {Data: map[string]any{"pr_number": float64(42), "pr_url": "https://example.com/pr/42"}},
		number: {Data: map[string]any{"pr_number": float64(42)}},
		url:    {Data: map[string]any{"pr_url": "https://example.com/pr/42"}},
		bare:   {Data: map[string]any{}},
	}}
	for _, c := range []struct {
		ticket  uuid.UUID
		withURL bool
		want    string
	}{
		{full, true, "PR #42 https://example.com/pr/42"},
		{full, false, "PR #42"},
		{number, true, "PR #42"},
		{url, false, "PR https://example.com/pr/42"},
		{bare, true, ""},
		{none, true, ""},
	} {
		if got := lb.pullRequest(c.ticket, c.withURL); got != c.want {
			t.Errorf("pullRequest(%v) = %q, want %q", c.withURL, got, c.want)
		}
	}
}

// TestBriefingWithoutDecisions: a briefing built without the decision
// repository reads no decisions and lists none.
func TestBriefingWithoutDecisions(t *testing.T) {
	said := time.Now()
	lb := &laneBriefing{lanes: []models.Lane{{ID: uuid.New(), NextUpdatedAt: &said}}, decided: map[uuid.UUID][]models.Decision{}}
	if err := (&IgniteService{}).loadDecided(t.Context(), &models.Project{}, lb); err != nil || len(lb.decided) != 0 {
		t.Errorf("loadDecided without a repository: %v, %v", err, lb.decided)
	}
}

// TestDescribeDeployedEvent: a deployed event the server wrote for a deploy
// record says what went where, not the record's UUID; one posted by hand
// with only a deploy_id says that.
func TestDescribeDeployedEvent(t *testing.T) {
	id := uuid.NewString()
	for want, data := range map[string]map[string]any{
		"deployed v1.4.0 to production": {"deploy_id": id, "version": "v1.4.0", "environment": "production"},
		"deployed to production":        {"deploy_id": id, "environment": "production"},
		"deployed v1.4.0":               {"deploy_id": id, "version": "v1.4.0"},
		"deployed rev-10":               {"deploy_id": "rev-10"},
		"deployed":                      {},
	} {
		if got := describeEvent(models.TicketEvent{Type: models.EventTypeDeployed, Data: data}); got != want {
			t.Errorf("describeEvent(%v) = %q, want %q", data, got, want)
		}
	}
}

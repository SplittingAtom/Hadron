package repository_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// A read whose rows stop coming is an error, not a shorter list.
func TestRowsThatStopAreAnError(t *testing.T) {
	ctx := context.Background()
	pool(t) // skips without a database
	project := newProject(t, true)
	// One connection, which has each statement prepared by the first call: in
	// the second the timeout then comes while the rows are read.
	config := testPool.Config()
	config.MaxConns = 1
	config.ConnConfig.RuntimeParams["statement_timeout"] = "150"
	slow, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	analytics, tickets := repository.NewAnalyticsRepo(slow), repository.NewTicketRepo(slow)
	for name, read := range map[string]func() error{
		"overview":      func() error { _, err := analytics.GetOverview(ctx, project.ID); return err },
		"velocity":      func() error { _, err := analytics.GetVelocity(ctx, project.ID, 7); return err },
		"cost by type":  func() error { _, err := analytics.GetCostByType(ctx, project.ID); return err },
		"cost by agent": func() error { _, err := analytics.GetCostByAgent(ctx, project.ID); return err },
		"agents":        func() error { _, err := analytics.GetAgentStats(ctx, project.ID); return err },
		"spec progress": func() error { _, err := analytics.GetSpecProgress(ctx, project.ID); return err },
		"export":        func() error { _, err := analytics.ExportTicketsCSV(ctx, project.ID); return err },
		"search":        func() error { _, err := tickets.Search(ctx, project.ID, "words", 5); return err },
		"titles":        func() error { _, err := tickets.TitleMatches(ctx, project.ID, "words", 0.5, 5); return err },
		"by spec":       func() error { _, err := tickets.ListBySpec(ctx, project.ID, project.ID); return err },
		"queued": func() error {
			_, err := repository.NewTicketEventRepo(slow).QueuedPullRequestAt(ctx, &models.TicketEvent{TicketID: project.ID})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := read(); err != nil {
				t.Fatal(err)
			}
			tx, err := testPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `LOCK TABLE tickets, ticket_events IN ACCESS EXCLUSIVE MODE`); err != nil {
				t.Fatal(err)
			}
			if err := read(); err == nil {
				t.Error("no error")
			}
		})
	}
}

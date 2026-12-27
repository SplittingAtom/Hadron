package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type AnalyticsRepo struct {
	pool *pgxpool.Pool
}

// Sums of ticket cost in dollars: the total, and the measured and estimated
// shares that add up to it.
const (
	sumDollars   = `COALESCE(SUM((cost->>'dollars')::numeric), 0)`
	sumMeasured  = `COALESCE(SUM((cost->'measured'->>'dollars')::numeric), 0)`
	sumEstimated = `COALESCE(SUM((cost->'estimated'->>'dollars')::numeric), 0)`
)

func NewAnalyticsRepo(pool *pgxpool.Pool) *AnalyticsRepo {
	return &AnalyticsRepo{pool: pool}
}

func (r *AnalyticsRepo) GetOverview(ctx context.Context, projectID uuid.UUID) (*models.AnalyticsOverview, error) {
	o := &models.AnalyticsOverview{}

	// Ticket counts
	err := r.pool.QueryRow(ctx,
		`SELECT
			COUNT(*) FILTER (WHERE status NOT IN ('done', 'cancelled')),
			COUNT(*) FILTER (WHERE status = 'done'),
			COUNT(*) FILTER (WHERE status = 'cancelled'),
			COUNT(*)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL`, projectID,
	).Scan(&o.TicketsOpen, &o.TicketsDone, &o.TicketsCancelled, &o.TicketsTotal)
	if err != nil {
		return nil, err
	}

	// Spec counts
	err = r.pool.QueryRow(ctx,
		`SELECT
			COUNT(*) FILTER (WHERE status IN ('approved', 'in_progress')),
			COUNT(*) FILTER (WHERE status = 'draft'),
			COUNT(*)
		 FROM specs WHERE project_id = $1 AND deleted_at IS NULL`, projectID,
	).Scan(&o.SpecsActive, &o.SpecsDraft, &o.SpecsTotal)
	if err != nil {
		return nil, err
	}

	// Active agents
	err = r.pool.QueryRow(ctx,
		`SELECT COUNT(DISTINCT assigned_to)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL AND status IN ('assigned', 'in_progress') AND assigned_to IS NOT NULL`,
		projectID,
	).Scan(&o.ActiveAgents)
	if err != nil {
		return nil, err
	}

	// Total cost
	err = r.pool.QueryRow(ctx,
		`SELECT `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL AND cost IS NOT NULL`,
		projectID,
	).Scan(&o.TotalCost, &o.TotalCostSplit.Measured, &o.TotalCostSplit.Estimated)
	if err != nil {
		return nil, err
	}

	// Weekly cost (last 7 days)
	weekAgo := time.Now().AddDate(0, 0, -7)
	err = r.pool.QueryRow(ctx,
		`SELECT `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL AND cost IS NOT NULL AND updated_at >= $2`,
		projectID, weekAgo,
	).Scan(&o.WeeklyCost, &o.WeeklyCostSplit.Measured, &o.WeeklyCostSplit.Estimated)
	if err != nil {
		return nil, err
	}

	// Tickets by status
	statusRows, err := r.pool.Query(ctx,
		`SELECT status::text, COUNT(*) FROM tickets WHERE project_id = $1 AND deleted_at IS NULL GROUP BY status ORDER BY status`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer statusRows.Close()
	for statusRows.Next() {
		var sc models.StatusCount
		if err := statusRows.Scan(&sc.Status, &sc.Count); err != nil {
			return nil, err
		}
		o.TicketsByStatus = append(o.TicketsByStatus, sc)
	}

	// Total cost by ticket type
	totalCostRows, err := r.pool.Query(ctx,
		`SELECT ticket_type::text, `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`, COUNT(*)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL
		 GROUP BY ticket_type ORDER BY ticket_type`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer totalCostRows.Close()
	for totalCostRows.Next() {
		var b models.CostBreakdown
		if err := totalCostRows.Scan(&b.Label, &b.Dollars, &b.Measured, &b.Estimated, &b.Count); err != nil {
			return nil, err
		}
		o.TotalCostByType = append(o.TotalCostByType, b)
	}

	// Weekly cost by ticket type
	weeklyCostRows, err := r.pool.Query(ctx,
		`SELECT ticket_type::text, `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`, COUNT(*)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL AND cost IS NOT NULL AND updated_at >= $2
		 GROUP BY ticket_type ORDER BY ticket_type`,
		projectID, weekAgo,
	)
	if err != nil {
		return nil, err
	}
	defer weeklyCostRows.Close()
	for weeklyCostRows.Next() {
		var b models.CostBreakdown
		if err := weeklyCostRows.Scan(&b.Label, &b.Dollars, &b.Measured, &b.Estimated, &b.Count); err != nil {
			return nil, err
		}
		o.WeeklyCostByType = append(o.WeeklyCostByType, b)
	}

	// Weekly cost by calendar day — a dense 7-point series (today-6 .. today)
	// with zero-spend days filled, for the This Week heatmap.
	now := time.Now()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	dayRows, err := r.pool.Query(ctx,
		`SELECT updated_at::date AS day, COALESCE(SUM((cost->>'dollars')::numeric), 0)
		 FROM tickets
		 WHERE project_id = $1 AND deleted_at IS NULL AND cost IS NOT NULL AND updated_at >= $2
		 GROUP BY day`,
		projectID, startDay,
	)
	if err != nil {
		return nil, err
	}
	defer dayRows.Close()
	byDay := make(map[string]float64)
	for dayRows.Next() {
		var day time.Time
		var dollars float64
		if err := dayRows.Scan(&day, &dollars); err != nil {
			return nil, err
		}
		byDay[day.Format("2006-01-02")] = dollars
	}
	if err := dayRows.Err(); err != nil {
		return nil, err
	}
	for i := 0; i < 7; i++ {
		d := startDay.AddDate(0, 0, i).Format("2006-01-02")
		o.WeeklyCostByDay = append(o.WeeklyCostByDay, models.DailyCostPoint{Date: d, Dollars: byDay[d]})
	}

	return o, nil
}

func (r *AnalyticsRepo) GetVelocity(ctx context.Context, projectID uuid.UUID, days int) ([]models.VelocityPoint, error) {
	if days <= 0 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days)

	rows, err := r.pool.Query(ctx,
		`SELECT completed_at::date AS day, COUNT(*) AS cnt
		 FROM tickets
		 WHERE project_id = $1 AND deleted_at IS NULL AND status = 'done' AND completed_at >= $2
		 GROUP BY day ORDER BY day`,
		projectID, since,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []models.VelocityPoint
	for rows.Next() {
		var day time.Time
		var count int
		if err := rows.Scan(&day, &count); err != nil {
			return nil, err
		}
		points = append(points, models.VelocityPoint{
			Date:  day.Format("2006-01-02"),
			Count: count,
		})
	}
	return points, nil
}

func (r *AnalyticsRepo) GetCostByType(ctx context.Context, projectID uuid.UUID) ([]models.CostBreakdown, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT ticket_type::text, `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`, COUNT(*)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL
		 GROUP BY ticket_type ORDER BY SUM((cost->>'dollars')::numeric) DESC NULLS LAST`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.CostBreakdown
	for rows.Next() {
		var b models.CostBreakdown
		if err := rows.Scan(&b.Label, &b.Dollars, &b.Measured, &b.Estimated, &b.Count); err != nil {
			return nil, err
		}
		result = append(result, b)
	}
	return result, nil
}

func (r *AnalyticsRepo) GetCostByAgent(ctx context.Context, projectID uuid.UUID) ([]models.CostBreakdown, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT COALESCE(assigned_to, 'unassigned'), `+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`, COUNT(*)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL
		 GROUP BY assigned_to ORDER BY SUM((cost->>'dollars')::numeric) DESC NULLS LAST`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.CostBreakdown
	for rows.Next() {
		var b models.CostBreakdown
		if err := rows.Scan(&b.Label, &b.Dollars, &b.Measured, &b.Estimated, &b.Count); err != nil {
			return nil, err
		}
		result = append(result, b)
	}
	return result, nil
}

func (r *AnalyticsRepo) GetAgentStats(ctx context.Context, projectID uuid.UUID) ([]models.AgentStats, error) {
	// A cancelled ticket is work that was called off, not work the agent
	// failed at, so it is left out of the total the success rate is taken from.
	rows, err := r.pool.Query(ctx,
		`SELECT
			assigned_to,
			COUNT(*) FILTER (WHERE status != 'cancelled'),
			COUNT(*) FILTER (WHERE status = 'done'),
			`+sumDollars+`, `+sumMeasured+`, `+sumEstimated+`,
			MIN(completed_at) FILTER (WHERE status = 'done'),
			MAX(completed_at) FILTER (WHERE status = 'done')
		 FROM tickets
		 WHERE project_id = $1 AND deleted_at IS NULL AND assigned_to IS NOT NULL
		 GROUP BY assigned_to ORDER BY COUNT(*) FILTER (WHERE status != 'cancelled') DESC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.AgentStats
	for rows.Next() {
		var a models.AgentStats
		if err := rows.Scan(&a.Agent, &a.Total, &a.Done, &a.TotalCost, &a.CostSplit.Measured, &a.CostSplit.Estimated, &a.FirstDone, &a.LastDone); err != nil {
			return nil, err
		}
		if a.Total > 0 {
			a.SuccessRate = float64(a.Done) / float64(a.Total) * 100
		}
		if a.Done > 0 {
			a.AvgCost = a.TotalCost / float64(a.Done)
		}
		result = append(result, a)
	}
	return result, nil
}

func (r *AnalyticsRepo) GetSpecProgress(ctx context.Context, projectID uuid.UUID) ([]models.SpecProgress, error) {
	// Progress is done tickets out of those that are to be done: a cancelled
	// ticket is not, so a spec can reach 100% with some of its tickets cancelled.
	rows, err := r.pool.Query(ctx,
		`SELECT s.id, s.title, s.status::text,
			COUNT(t.id) FILTER (WHERE t.status != 'cancelled'),
			COUNT(t.id) FILTER (WHERE t.status = 'done')
		 FROM specs s
		 LEFT JOIN tickets t ON t.spec_id = s.id AND t.deleted_at IS NULL
		 WHERE s.project_id = $1 AND s.deleted_at IS NULL AND s.status IN ('approved', 'in_progress')
		 GROUP BY s.id, s.title, s.status
		 ORDER BY s.updated_at DESC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.SpecProgress
	for rows.Next() {
		var sp models.SpecProgress
		if err := rows.Scan(&sp.SpecID, &sp.Title, &sp.Status, &sp.Total, &sp.Done); err != nil {
			return nil, err
		}
		if sp.Total > 0 {
			sp.Progress = float64(sp.Done) / float64(sp.Total) * 100
		}
		result = append(result, sp)
	}
	return result, nil
}

func (r *AnalyticsRepo) GetAcceptanceRate(ctx context.Context, projectID uuid.UUID) (totalDone, firstAttempt int, rate float64, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT
			COUNT(*) FILTER (WHERE status = 'done'),
			COUNT(*) FILTER (WHERE status = 'done' AND attempts <= 1)
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL`,
		projectID,
	).Scan(&totalDone, &firstAttempt)
	if err != nil {
		return
	}
	if totalDone > 0 {
		rate = float64(firstAttempt) / float64(totalDone) * 100
	}
	return
}

func (r *AnalyticsRepo) ExportTicketsCSV(ctx context.Context, projectID uuid.UUID) ([][]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, COALESCE(display_id, ''), title, ticket_type::text, priority::text, COALESCE(effort::text, ''),
			status::text, COALESCE(assigned_to, ''), COALESCE(agent_provider, ''),
			attempts, COALESCE((cost->>'dollars')::text, '0'),
			COALESCE((cost->>'tokens_in')::text, '0'), COALESCE((cost->>'tokens_out')::text, '0'),
			COALESCE(branch, ''), COALESCE(pull_request_url, ''),
			COALESCE(review_status::text, 'pending'),
			created_at, updated_at, COALESCE(started_at::text, ''), COALESCE(completed_at::text, ''),
			COALESCE(closed_at::text, ''), COALESCE(closed_by, ''),
			COALESCE((cost->'measured'->>'dollars')::text, '0'), COALESCE((cost->'estimated'->>'dollars')::text, '0')
		 FROM tickets WHERE project_id = $1 AND deleted_at IS NULL ORDER BY created_at`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := [][]string{
		{"id", "display_id", "title", "type", "priority", "effort", "status", "assigned_to", "agent_provider",
			"attempts", "cost_dollars", "tokens_in", "tokens_out", "branch", "pull_request_url",
			"review_status", "created_at", "updated_at", "started_at", "completed_at", "closed_at", "closed_by",
			// The measured and estimated shares of cost_dollars. New columns go
			// last so that a reader that takes columns by position is not moved.
			"cost_dollars_measured", "cost_dollars_estimated"},
	}

	for rows.Next() {
		var id uuid.UUID
		var displayID string
		var title, ticketType, priority, effort, status, assignedTo, agentProvider string
		var attempts int
		var costDollars, tokensIn, tokensOut, branch, prURL, reviewStatus string
		var createdAt, updatedAt time.Time
		var startedAt, completedAt, closedAt, closedBy string
		var costMeasured, costEstimated string

		if err := rows.Scan(&id, &displayID, &title, &ticketType, &priority, &effort,
			&status, &assignedTo, &agentProvider, &attempts,
			&costDollars, &tokensIn, &tokensOut, &branch, &prURL, &reviewStatus,
			&createdAt, &updatedAt, &startedAt, &completedAt, &closedAt, &closedBy,
			&costMeasured, &costEstimated); err != nil {
			return nil, err
		}

		row := []string{
			id.String(), displayID, title, ticketType, priority, effort, status, assignedTo, agentProvider,
			fmt.Sprintf("%d", attempts), costDollars, tokensIn, tokensOut, branch, prURL,
			reviewStatus, createdAt.Format(time.RFC3339), updatedAt.Format(time.RFC3339),
			startedAt, completedAt, closedAt, closedBy,
			costMeasured, costEstimated,
		}
		result = append(result, row)
	}
	return result, nil
}

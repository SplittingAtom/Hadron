package models

import "time"

// StatusCount is a ticket count for a single status.
type StatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// AnalyticsOverview is the summary for a project dashboard.
type AnalyticsOverview struct {
	TicketsOpen      int              `json:"tickets_open"`
	TicketsDone      int              `json:"tickets_done"`
	TicketsCancelled int              `json:"tickets_cancelled"`
	TicketsTotal     int              `json:"tickets_total"`
	TicketsByStatus  []StatusCount    `json:"tickets_by_status"`
	SpecsActive      int              `json:"specs_active"`
	SpecsDraft       int              `json:"specs_draft"`
	SpecsTotal       int              `json:"specs_total"`
	ActiveAgents     int              `json:"active_agents"`
	TotalCost        float64          `json:"total_cost"`
	TotalCostByType  []CostBreakdown  `json:"total_cost_by_type"`
	WeeklyCost       float64          `json:"weekly_cost"`
	WeeklyCostByType []CostBreakdown  `json:"weekly_cost_by_type"`
	WeeklyCostByDay  []DailyCostPoint `json:"weekly_cost_by_day"`
}

// DailyCostPoint is one calendar day of spend, used for the This Week heatmap.
type DailyCostPoint struct {
	Date    string  `json:"date"`
	Dollars float64 `json:"dollars"`
}

// VelocityPoint is a single day in the velocity chart.
type VelocityPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// CostBreakdown shows cost grouped by a dimension.
type CostBreakdown struct {
	Label   string  `json:"label"`
	Dollars float64 `json:"dollars"`
	Count   int     `json:"count"`
}

// AgentStats shows performance metrics for a single agent.
type AgentStats struct {
	Agent       string     `json:"agent"`
	Total       int        `json:"total"`
	Done        int        `json:"done"`
	SuccessRate float64    `json:"success_rate"`
	TotalCost   float64    `json:"total_cost"`
	AvgCost     float64    `json:"avg_cost"`
	FirstDone   *time.Time `json:"first_done,omitempty"`
	LastDone    *time.Time `json:"last_done,omitempty"`
}

// SpecProgress shows ticket completion for a spec.
type SpecProgress struct {
	SpecID   string  `json:"spec_id"`
	Title    string  `json:"title"`
	Status   string  `json:"status"`
	Total    int     `json:"total"`
	Done     int     `json:"done"`
	Progress float64 `json:"progress"`
}

// AnalyticsSummary is the full analytics response.
type AnalyticsSummary struct {
	Overview       AnalyticsOverview `json:"overview"`
	Velocity       []VelocityPoint   `json:"velocity"`
	CostByType     []CostBreakdown   `json:"cost_by_type"`
	CostByAgent    []CostBreakdown   `json:"cost_by_agent"`
	Agents         []AgentStats      `json:"agents"`
	SpecProgress   []SpecProgress    `json:"spec_progress"`
	AcceptanceRate float64           `json:"acceptance_rate"`
	TotalDone      int               `json:"total_done"`
	FirstAttempt   int               `json:"first_attempt_done"`
}

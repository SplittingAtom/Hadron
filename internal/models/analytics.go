package models

import "time"

// StatusCount is a ticket count for a single status.
type StatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// AnalyticsOverview is the summary for a project dashboard.
type AnalyticsOverview struct {
	TicketsOpen       int              `json:"tickets_open"`
	TicketsDone       int              `json:"tickets_done"`
	TicketsCancelled  int              `json:"tickets_cancelled"`
	TicketsTotal      int              `json:"tickets_total"`
	TicketsByStatus   []StatusCount    `json:"tickets_by_status"`
	SpecsActive       int              `json:"specs_active"`
	SpecsDraft        int              `json:"specs_draft"`
	SpecsTotal        int              `json:"specs_total"`
	ActiveAgents      int              `json:"active_agents"`
	TotalCost         float64          `json:"total_cost"`
	TotalCostSplit    CostSplit        `json:"total_cost_split"`
	TotalCostByType   []CostBreakdown  `json:"total_cost_by_type"`
	TotalTokens       int64            `json:"total_tokens"`
	TotalTokensSplit  TokenSplit       `json:"total_tokens_split"`
	WeeklyCost        float64          `json:"weekly_cost"`
	WeeklyCostSplit   CostSplit        `json:"weekly_cost_split"`
	WeeklyCostByType  []CostBreakdown  `json:"weekly_cost_by_type"`
	WeeklyCostByDay   []DailyCostPoint `json:"weekly_cost_by_day"`
	WeeklyTokens      int64            `json:"weekly_tokens"`
	WeeklyTokensSplit TokenSplit       `json:"weekly_tokens_split"`
}

// TokenSplit says how many of a token total were measured and how many were
// estimated. The two add up to the total it sits beside. A token total is
// tokens in plus tokens out.
type TokenSplit struct {
	Measured  int64 `json:"measured"`
	Estimated int64 `json:"estimated"`
}

// CostSplit says how much of a dollar total was measured and how much was
// estimated. The two add up to the total it sits beside.
type CostSplit struct {
	Measured  float64 `json:"measured"`
	Estimated float64 `json:"estimated"`
}

// DailyCostPoint is one calendar day of spend, used for the This Week heatmap.
type DailyCostPoint struct {
	Date    string  `json:"date"`
	Dollars float64 `json:"dollars"`
	Tokens  int64   `json:"tokens"`
}

// VelocityPoint is a single day in the velocity chart.
type VelocityPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// CostBreakdown shows cost grouped by a dimension: dollars and tokens (in
// plus out), each with its measured and estimated shares.
type CostBreakdown struct {
	Label           string  `json:"label"`
	Dollars         float64 `json:"dollars"`
	Measured        float64 `json:"measured_dollars"`
	Estimated       float64 `json:"estimated_dollars"`
	Count           int     `json:"count"`
	Tokens          int64   `json:"tokens"`
	MeasuredTokens  int64   `json:"measured_tokens"`
	EstimatedTokens int64   `json:"estimated_tokens"`
}

// AgentStats shows performance metrics for a single agent.
type AgentStats struct {
	Agent       string     `json:"agent"`
	Total       int        `json:"total"`
	Done        int        `json:"done"`
	SuccessRate float64    `json:"success_rate"`
	TotalCost   float64    `json:"total_cost"`
	CostSplit   CostSplit  `json:"total_cost_split"`
	AvgCost     float64    `json:"avg_cost"`
	TotalTokens int64      `json:"total_tokens"`
	TokensSplit TokenSplit `json:"total_tokens_split"`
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

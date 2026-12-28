package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// HDN-94 ac-2: analytics return token totals overall, by type and by agent,
// each split into measured and estimated, beside the dollar figures. The costs
// here are tokens only (dollars 0), which is what read as $0.00 everywhere.
// The week's days are UTC days whatever zone the server's process runs in. Of
// these two zones at least one is always on another date than UTC.
func TestAnalyticsTokenTotalsInAnyZone(t *testing.T) {
	for _, zone := range []*time.Location{time.FixedZone("UTC-12", -12*60*60), time.FixedZone("UTC+14", 14*60*60)} {
		t.Run(zone.String(), func(t *testing.T) {
			saved := time.Local
			time.Local = zone
			t.Cleanup(func() { time.Local = saved })
			TestAnalyticsTokenTotals(t)
		})
	}
}

func TestAnalyticsTokenTotals(t *testing.T) {
	l := newLifecycle(t)
	root := "/api/v1/projects/" + l.project.Slug

	// agent-1's ticket: 1,200 measured tokens and 300,000 estimated.
	claimed := l.ticketIn(t, "in_progress")
	l.post(t, claimed, "cost", map[string]any{"tokens_in": 1000, "tokens_out": 200, "estimated": false}).expectStatus(t, http.StatusOK)
	l.post(t, claimed, "cost", map[string]any{"tokens_in": 300000, "estimated": true}).expectStatus(t, http.StatusOK)
	// A ticket nobody claimed: 55 estimated tokens.
	unclaimed := l.ticketIn(t, "ready")
	l.post(t, unclaimed, "cost", map[string]any{"tokens_in": 50, "tokens_out": 5}).expectStatus(t, http.StatusOK)
	// A ticket claimed without an agent id before HDN-92, when such a claim
	// left assigned_to empty (it is now the key's label or name): 7 measured
	// tokens. Rows like it remain, so the row is written as it was then.
	unnamed := l.ticketIn(t, "ready")
	l.post(t, unnamed, "claim", map[string]any{"agent_provider": "test"}).expectStatus(t, http.StatusOK)
	if _, err := testPool.Exec(context.Background(), `UPDATE tickets SET assigned_to = '' WHERE id = $1`, unnamed); err != nil {
		t.Fatal(err)
	}
	l.post(t, unnamed, "cost", map[string]any{"tokens_out": 7, "estimated": false}).expectStatus(t, http.StatusOK)
	// A ticket with no cost adds nothing.
	l.ticketIn(t, "ready")

	type split struct {
		Measured  int64 `json:"measured"`
		Estimated int64 `json:"estimated"`
	}
	type breakdown struct {
		Label     string  `json:"label"`
		Dollars   float64 `json:"dollars"`
		Count     int     `json:"count"`
		Tokens    int64   `json:"tokens"`
		Measured  int64   `json:"measured_tokens"`
		Estimated int64   `json:"estimated_tokens"`
	}
	var summary struct {
		Overview struct {
			TotalCost    float64     `json:"total_cost"`
			TotalTokens  int64       `json:"total_tokens"`
			TotalSplit   split       `json:"total_tokens_split"`
			TotalByType  []breakdown `json:"total_cost_by_type"`
			WeeklyTokens int64       `json:"weekly_tokens"`
			WeeklySplit  split       `json:"weekly_tokens_split"`
			WeeklyByType []breakdown `json:"weekly_cost_by_type"`
			WeeklyByDay  []struct {
				Dollars float64 `json:"dollars"`
				Tokens  int64   `json:"tokens"`
			} `json:"weekly_cost_by_day"`
		} `json:"overview"`
		CostByType  []breakdown `json:"cost_by_type"`
		CostByAgent []breakdown `json:"cost_by_agent"`
		Agents      []struct {
			Agent       string `json:"agent"`
			TotalTokens int64  `json:"total_tokens"`
			Split       split  `json:"total_tokens_split"`
		} `json:"agents"`
	}
	l.ts.do(http.MethodGet, root+"/analytics", l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)

	const total, measured, estimated = 301262, 1207, 300055
	o := summary.Overview
	if o.TotalCost != 0 {
		t.Errorf("total_cost = %v, want 0: no dollars were reported", o.TotalCost)
	}
	if o.TotalTokens != total || o.TotalSplit != (split{Measured: measured, Estimated: estimated}) {
		t.Errorf("total tokens: %d split %+v, want %d = %d measured + %d estimated", o.TotalTokens, o.TotalSplit, total, measured, estimated)
	}
	if o.WeeklyTokens != total || o.WeeklySplit != (split{Measured: measured, Estimated: estimated}) {
		t.Errorf("weekly tokens: %d split %+v", o.WeeklyTokens, o.WeeklySplit)
	}
	for name, rows := range map[string][]breakdown{
		"total_cost_by_type": o.TotalByType, "weekly_cost_by_type": o.WeeklyByType, "cost_by_type": summary.CostByType,
	} {
		if len(rows) != 1 || rows[0].Tokens != total || rows[0].Measured != measured || rows[0].Estimated != estimated {
			t.Errorf("%s = %+v", name, rows)
		}
	}
	if n := len(o.WeeklyByDay); n != 7 || o.WeeklyByDay[n-1].Tokens != total || o.WeeklyByDay[0].Tokens != 0 {
		t.Errorf("weekly_cost_by_day = %+v, want today's %d tokens last", o.WeeklyByDay, total)
	}

	// By agent. A ticket nobody claimed is under "unassigned"; one whose
	// assigned_to is empty is under the empty label, as it was before.
	want := []breakdown{
		{Label: "agent-1", Count: 1, Tokens: 301200, Measured: 1200, Estimated: 300000},
		{Label: "unassigned", Count: 2, Tokens: 55, Measured: 0, Estimated: 55},
		{Label: "", Count: 1, Tokens: 7, Measured: 7, Estimated: 0},
	}
	if len(summary.CostByAgent) != len(want) {
		t.Fatalf("cost_by_agent = %+v", summary.CostByAgent)
	}
	// With no dollars anywhere the rows are in order of tokens.
	for i, w := range want {
		if summary.CostByAgent[i] != w {
			t.Errorf("cost_by_agent[%d] = %+v, want %+v", i, summary.CostByAgent[i], w)
		}
	}

	agents := map[string]split{}
	totals := map[string]int64{}
	for _, a := range summary.Agents {
		agents[a.Agent] = a.Split
		totals[a.Agent] = a.TotalTokens
	}
	if len(summary.Agents) != 2 || totals["agent-1"] != 301200 || agents["agent-1"] != (split{Measured: 1200, Estimated: 300000}) ||
		totals[""] != 7 || agents[""] != (split{Measured: 7}) {
		t.Errorf("agents = %+v", summary.Agents)
	}

	t.Run("the activity feed carries a ticket's tokens", func(t *testing.T) {
		var feed struct {
			Tickets []struct {
				ID   string      `json:"id"`
				Cost *ticketCost `json:"cost"`
			} `json:"tickets"`
		}
		l.ts.do(http.MethodGet, "/api/v1/activity?projects="+l.project.Slug, l.project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &feed)
		for _, ticket := range feed.Tickets {
			if ticket.ID != claimed {
				continue
			}
			c := ticket.Cost
			if c == nil || c.TokensIn != 301000 || c.TokensOut != 200 || c.Dollars != 0 ||
				c.Measured != (costPart{TokensIn: 1000, TokensOut: 200}) || c.Estimated != (costPart{TokensIn: 300000}) {
				t.Errorf("cost in the feed = %+v", c)
			}
			return
		}
		t.Errorf("the ticket is not in the feed: %+v", feed.Tickets)
	})
}

// Dollars still decide the order of a cost breakdown; tokens only order rows
// whose dollars are the same.
func TestCostByAgentOrder(t *testing.T) {
	l := newLifecycle(t)
	manyTokens := l.ticketIn(t, "ready")
	l.post(t, manyTokens, "cost", map[string]any{"tokens_in": 900000}).expectStatus(t, http.StatusOK)
	someDollars := l.ticketIn(t, "in_progress")
	l.post(t, someDollars, "cost", map[string]any{"tokens_in": 10, "dollars": 0.25}).expectStatus(t, http.StatusOK)

	var summary struct {
		CostByAgent []struct {
			Label string `json:"label"`
		} `json:"cost_by_agent"`
	}
	l.ts.do(http.MethodGet, "/api/v1/projects/"+l.project.Slug+"/analytics", l.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &summary)
	if len(summary.CostByAgent) != 2 || summary.CostByAgent[0].Label != "agent-1" || summary.CostByAgent[1].Label != "unassigned" {
		t.Errorf("cost_by_agent = %+v, want agent-1 (dollars) before unassigned (tokens only)", summary.CostByAgent)
	}
}

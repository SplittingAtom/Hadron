package api_test

import (
	"encoding/csv"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type costPart struct {
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Dollars   float64 `json:"dollars"`
}

type ticketCost struct {
	TokensIn  int64    `json:"tokens_in"`
	TokensOut int64    `json:"tokens_out"`
	Dollars   float64  `json:"dollars"`
	Model     string   `json:"model"`
	Measured  costPart `json:"measured"`
	Estimated costPart `json:"estimated"`
}

func (l *lifecycle) cost(t *testing.T, id string) *ticketCost {
	t.Helper()
	var out struct {
		Cost *ticketCost `json:"cost"`
	}
	l.ts.do(http.MethodGet, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out.Cost
}

// R9: cost reports on one ticket add up, and each lands on the measured or
// the estimated side.
func TestCostReportsAdd(t *testing.T) {
	l := newLifecycle(t)
	id := l.ticketIn(t, "in_progress")

	if c := l.cost(t, id); c != nil {
		t.Fatalf("a new ticket has a cost: %+v", c)
	}

	// The first report. The response keeps "status" and adds the new total.
	var first struct {
		Status string     `json:"status"`
		Cost   ticketCost `json:"cost"`
	}
	l.post(t, id, "cost", map[string]any{"tokens_in": 1000, "tokens_out": 100, "dollars": 0.1, "model": "model-a", "estimated": false}).
		expectStatus(t, http.StatusOK).decodeData(t, &first)
	if first.Status != "ok" || first.Cost.Dollars != 0.1 || first.Cost.Measured.Dollars != 0.1 {
		t.Errorf("first report: %+v", first)
	}

	// A second measured report and an estimated one.
	l.post(t, id, "cost", map[string]any{"tokens_in": 2000, "tokens_out": 200, "dollars": 0.2, "estimated": false}).expectStatus(t, http.StatusOK)
	l.post(t, id, "cost", map[string]any{"tokens_in": 500, "tokens_out": 50, "dollars": 1.5, "estimated": true, "model": "model-b"}).
		expectStatus(t, http.StatusOK)

	want := ticketCost{
		TokensIn: 3500, TokensOut: 350, Dollars: 1.8, Model: "model-b",
		Measured:  costPart{TokensIn: 3000, TokensOut: 300, Dollars: 0.3},
		Estimated: costPart{TokensIn: 500, TokensOut: 50, Dollars: 1.5},
	}
	if got := l.cost(t, id); got == nil || *got != want {
		t.Errorf("ticket cost = %+v\nwant          %+v", got, want)
	}

	t.Run("a report that does not say is an estimate", func(t *testing.T) {
		other := l.ticketIn(t, "ready")
		l.post(t, other, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 2}).
			expectStatus(t, http.StatusOK)
		if c := l.cost(t, other); c == nil || c.Estimated.Dollars != 2 || c.Measured.Dollars != 0 || c.Dollars != 2 {
			t.Errorf("cost = %+v, want it all on the estimated side", c)
		}
	})

	t.Run("estimated: false is a measured report", func(t *testing.T) {
		other := l.ticketIn(t, "ready")
		l.post(t, other, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 2, "estimated": false}).
			expectStatus(t, http.StatusOK)
		if c := l.cost(t, other); c == nil || c.Measured.Dollars != 2 || c.Estimated.Dollars != 0 || c.Dollars != 2 {
			t.Errorf("cost = %+v", c)
		}
	})

	t.Run("a negative amount is refused and changes nothing", func(t *testing.T) {
		for _, field := range []string{"tokens_in", "tokens_out", "dollars"} {
			body := map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 1}
			body[field] = -1
			resp := l.post(t, id, "cost", body).expectStatus(t, http.StatusBadRequest)
			if !strings.Contains(string(resp.Body), field+": expected a number that is zero or more") {
				t.Errorf("%s: refusal does not name the field: %s", field, resp.Body)
			}
		}
		if got := l.cost(t, id); got == nil || *got != want {
			t.Errorf("ticket cost changed to %+v", got)
		}
	})

	t.Run("an unknown ticket is not found", func(t *testing.T) {
		l.post(t, "00000000-0000-0000-0000-000000000000", "cost", map[string]any{"dollars": 1, "estimated": false}).
			expectStatus(t, http.StatusNotFound)
	})

	t.Run("reports that arrive together are all counted", func(t *testing.T) {
		busy := l.ticketIn(t, "ready")
		const reports = 20
		var wg sync.WaitGroup
		statuses := make([]int, reports)
		for i := 0; i < reports; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				statuses[i] = l.post(t, busy, "cost", map[string]any{
					"tokens_in": 10, "tokens_out": 1, "dollars": 0.01, "estimated": i%2 == 0,
				}).Status
			}(i)
		}
		wg.Wait()
		for i, s := range statuses {
			if s != http.StatusOK {
				t.Fatalf("report %d: status %d", i, s)
			}
		}
		c := l.cost(t, busy)
		if c == nil || c.TokensIn != 200 || c.TokensOut != 20 || c.Dollars != 0.2 ||
			c.Measured.Dollars != 0.1 || c.Estimated.Dollars != 0.1 {
			t.Errorf("cost after %d reports = %+v", reports, c)
		}
	})
}

// R9: analytics show every cost total split into measured and estimated.
func TestAnalyticsSplitCost(t *testing.T) {
	l := newLifecycle(t)
	root := "/api/v1/projects/" + l.project.Slug

	// One agent's ticket with both kinds of figure, and an unclaimed ticket
	// with an estimate only.
	claimed := l.ticketIn(t, "in_progress")
	l.post(t, claimed, "cost", map[string]any{"tokens_in": 100, "tokens_out": 10, "dollars": 3, "estimated": false}).expectStatus(t, http.StatusOK)
	l.post(t, claimed, "cost", map[string]any{"tokens_in": 100, "tokens_out": 10, "dollars": 1, "estimated": true}).expectStatus(t, http.StatusOK)
	unclaimed := l.ticketIn(t, "ready")
	l.post(t, unclaimed, "cost", map[string]any{"tokens_in": 5, "tokens_out": 5, "dollars": 0.5, "estimated": true}).expectStatus(t, http.StatusOK)
	// A ticket with no cost at all adds nothing to either side.
	l.ticketIn(t, "ready")

	type split struct {
		Measured  float64 `json:"measured"`
		Estimated float64 `json:"estimated"`
	}
	type breakdown struct {
		Label     string  `json:"label"`
		Dollars   float64 `json:"dollars"`
		Measured  float64 `json:"measured_dollars"`
		Estimated float64 `json:"estimated_dollars"`
		Count     int     `json:"count"`
	}
	var summary struct {
		Overview struct {
			TotalCost       float64     `json:"total_cost"`
			TotalSplit      split       `json:"total_cost_split"`
			TotalByType     []breakdown `json:"total_cost_by_type"`
			WeeklyCost      float64     `json:"weekly_cost"`
			WeeklySplit     split       `json:"weekly_cost_split"`
			WeeklyCostByTyp []breakdown `json:"weekly_cost_by_type"`
		} `json:"overview"`
		CostByType  []breakdown `json:"cost_by_type"`
		CostByAgent []breakdown `json:"cost_by_agent"`
		Agents      []struct {
			Agent     string  `json:"agent"`
			TotalCost float64 `json:"total_cost"`
			Split     split   `json:"total_cost_split"`
		} `json:"agents"`
	}
	l.ts.do(http.MethodGet, root+"/analytics", l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)

	o := summary.Overview
	if o.TotalCost != 4.5 || o.TotalSplit != (split{Measured: 3, Estimated: 1.5}) {
		t.Errorf("total: %v split %+v, want 4.5 = 3 measured + 1.5 estimated", o.TotalCost, o.TotalSplit)
	}
	if o.WeeklyCost != 4.5 || o.WeeklySplit != (split{Measured: 3, Estimated: 1.5}) {
		t.Errorf("weekly: %v split %+v", o.WeeklyCost, o.WeeklySplit)
	}
	for name, rows := range map[string][]breakdown{
		"total_cost_by_type": o.TotalByType, "weekly_cost_by_type": o.WeeklyCostByTyp, "cost_by_type": summary.CostByType,
	} {
		if len(rows) != 1 || rows[0].Dollars != 4.5 || rows[0].Measured != 3 || rows[0].Estimated != 1.5 {
			t.Errorf("%s = %+v", name, rows)
		}
	}

	byAgent := map[string]breakdown{}
	for _, b := range summary.CostByAgent {
		byAgent[b.Label] = b
	}
	var agent breakdown
	for label, b := range byAgent {
		if label != "unassigned" {
			agent = b
		}
	}
	if agent.Dollars != 4 || agent.Measured != 3 || agent.Estimated != 1 {
		t.Errorf("the agent's cost = %+v, want 4 = 3 + 1", agent)
	}
	if u := byAgent["unassigned"]; u.Dollars != 0.5 || u.Measured != 0 || u.Estimated != 0.5 {
		t.Errorf("unassigned cost = %+v, want 0.5, all estimated", u)
	}
	if len(summary.Agents) != 1 || summary.Agents[0].TotalCost != 4 ||
		summary.Agents[0].Split != (split{Measured: 3, Estimated: 1}) {
		t.Errorf("agent stats = %+v", summary.Agents)
	}

	t.Run("the CSV export has the split beside the total", func(t *testing.T) {
		resp := l.ts.do(http.MethodGet, root+"/analytics/export", l.project.APIKey, nil).expectStatus(t, http.StatusOK)
		records, err := csv.NewReader(strings.NewReader(string(resp.Body))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		col := map[string]int{}
		for i, name := range records[0] {
			col[name] = i
		}
		for _, name := range []string{"cost_dollars", "cost_dollars_measured", "cost_dollars_estimated"} {
			if _, has := col[name]; !has {
				t.Fatalf("no %s column in %v", name, records[0])
			}
		}
		// The new columns are last, so the ones that were there keep their place.
		if n := len(records[0]); col["cost_dollars_measured"] != n-2 || col["cost_dollars_estimated"] != n-1 {
			t.Errorf("header = %v", records[0])
		}
		got := map[string]int{}
		for _, r := range records[1:] {
			got[r[col["cost_dollars"]]+"="+r[col["cost_dollars_measured"]]+"+"+r[col["cost_dollars_estimated"]]]++
		}
		if got["4=3+1"] != 1 || got["0.5=0+0.5"] != 1 || got["0=0+0"] != 1 {
			t.Errorf("cost columns = %v", got)
		}
	})
}

// A deleted ticket takes no further cost, and what it had already cost is
// left out of every total, the split included.
func TestCostOfADeletedTicket(t *testing.T) {
	s := newSoftDelete(t)
	root := "/api/v1/projects/" + s.project.Slug
	kept := s.create(t, "Kept", nil)
	gone := s.create(t, "Gone", nil)
	s.post(kept.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 2, "estimated": false}).expectStatus(t, http.StatusOK)
	s.post(gone.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 5, "estimated": false}).expectStatus(t, http.StatusOK)
	s.post(gone.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 7, "estimated": true}).expectStatus(t, http.StatusOK)
	s.delete(t, gone.ID)

	resp := s.post(gone.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 1, "estimated": false})
	if resp.Status != http.StatusConflict || resp.errorCode(t) != "DELETED" {
		t.Errorf("status %d, code %q; want 409 DELETED; body: %s", resp.Status, resp.errorCode(t), resp.Body)
	}
	var after struct {
		Cost *ticketCost `json:"cost"`
	}
	s.ts.do(http.MethodGet, s.base+"/"+gone.ID, s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &after)
	if after.Cost == nil || after.Cost.Dollars != 12 {
		t.Errorf("the refused report changed the cost: %+v", after.Cost)
	}

	var summary struct {
		Overview struct {
			TotalCost float64 `json:"total_cost"`
			Split     struct {
				Measured  float64 `json:"measured"`
				Estimated float64 `json:"estimated"`
			} `json:"total_cost_split"`
		} `json:"overview"`
		CostByType []struct {
			Dollars   float64 `json:"dollars"`
			Measured  float64 `json:"measured_dollars"`
			Estimated float64 `json:"estimated_dollars"`
		} `json:"cost_by_type"`
	}
	s.ts.do(http.MethodGet, root+"/analytics", s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)
	if o := summary.Overview; o.TotalCost != 2 || o.Split.Measured != 2 || o.Split.Estimated != 0 {
		t.Errorf("overview = %+v, want only the kept ticket's 2 measured", o)
	}
	if len(summary.CostByType) != 1 || summary.CostByType[0].Dollars != 2 || summary.CostByType[0].Measured != 2 ||
		summary.CostByType[0].Estimated != 0 {
		t.Errorf("cost_by_type = %+v", summary.CostByType)
	}

	export := s.ts.do(http.MethodGet, root+"/analytics/export", s.project.APIKey, nil).expectStatus(t, http.StatusOK)
	if strings.Contains(string(export.Body), "Gone") {
		t.Errorf("the deleted ticket is in the export: %s", export.Body)
	}
}

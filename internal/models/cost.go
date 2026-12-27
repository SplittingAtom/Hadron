package models

import (
	"fmt"
	"math"
)

// CostPart is the share of a ticket's cost that came from one source:
// measured figures or estimated ones.
type CostPart struct {
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Dollars   float64 `json:"dollars"`
}

func (p CostPart) isZero() bool {
	return p == CostPart{}
}

// InvalidCostError is the refusal of a cost report that cannot be added.
type InvalidCostError struct {
	Field string
}

func (e *InvalidCostError) Error() string {
	return fmt.Sprintf("%s: expected a number that is zero or more; a cost report adds to the ticket's total and cannot reduce it", e.Field)
}

// Validate refuses a report with a negative amount. Reports add up, so a
// negative one would take away from what earlier reports recorded.
func (r ReportCostRequest) Validate() error {
	switch {
	case r.TokensIn < 0:
		return &InvalidCostError{Field: "tokens_in"}
	case r.TokensOut < 0:
		return &InvalidCostError{Field: "tokens_out"}
	case r.Dollars < 0:
		return &InvalidCostError{Field: "dollars"}
	}
	return nil
}

// plus returns the sum of two parts.
func (p CostPart) plus(q CostPart) CostPart {
	return CostPart{
		TokensIn:  p.TokensIn + q.TokensIn,
		TokensOut: p.TokensOut + q.TokensOut,
		Dollars:   roundDollars(p.Dollars + q.Dollars),
	}
}

// CostSides is a cost split into measured and estimated figures.
type CostSides struct {
	Measured  CostPart `json:"measured"`
	Estimated CostPart `json:"estimated"`
}

// ModelCost is what the ended runs of one model cost a ticket. Model is empty
// for runs that named none.
type ModelCost struct {
	Model     string   `json:"model"`
	Runs      int      `json:"runs"`
	TokensIn  int64    `json:"tokens_in"`
	TokensOut int64    `json:"tokens_out"`
	Dollars   float64  `json:"dollars"`
	Measured  CostPart `json:"measured"`
	Estimated CostPart `json:"estimated"`
}

// RunCost is the sum of a ticket's ended agent runs: how many there are, the
// measured and estimated sides, and the figures of each model.
type RunCost struct {
	Count     int         `json:"count"`
	Measured  CostPart    `json:"measured"`
	Estimated CostPart    `json:"estimated"`
	ByModel   []ModelCost `json:"by_model"`
}

// RunUsage is the usage of one group of ended runs, as the database sums it:
// the runs of one model on one side (measured or estimated).
type RunUsage struct {
	Model     string
	Estimated bool
	Runs      int
	TokensIn  int64
	TokensOut int64
	Dollars   float64
}

// NewRunCost adds groups of ended runs up into a RunCost. The models come out
// in the order they first appear in usage.
func NewRunCost(usage []RunUsage) RunCost {
	cost := RunCost{ByModel: []ModelCost{}}
	at := map[string]int{}
	for _, u := range usage {
		i, seen := at[u.Model]
		if !seen {
			i = len(cost.ByModel)
			at[u.Model] = i
			cost.ByModel = append(cost.ByModel, ModelCost{Model: u.Model})
		}
		part := CostPart{TokensIn: u.TokensIn, TokensOut: u.TokensOut, Dollars: roundDollars(u.Dollars)}
		m := &cost.ByModel[i]
		m.Runs += u.Runs
		cost.Count += u.Runs
		if u.Estimated {
			m.Estimated = m.Estimated.plus(part)
			cost.Estimated = cost.Estimated.plus(part)
		} else {
			m.Measured = m.Measured.plus(part)
			cost.Measured = cost.Measured.plus(part)
		}
		total := m.Measured.plus(m.Estimated)
		m.TokensIn, m.TokensOut, m.Dollars = total.TokensIn, total.TokensOut, total.Dollars
	}
	return cost
}

// reported returns the part of the cost that came from cost reports. On a
// ticket without runs that is all of it.
func (c *AgentCost) reported() CostSides {
	if c.Reported != nil {
		return *c.Reported
	}
	// A cost written before the split existed has totals and no sides.
	// Nothing says where those figures came from, so they count as estimated,
	// which is what migration 014 does to the rows it finds.
	if c.Measured.isZero() && c.Estimated.isZero() {
		return CostSides{Estimated: CostPart{TokensIn: c.TokensIn, TokensOut: c.TokensOut, Dollars: c.Dollars}}
	}
	return CostSides{Measured: c.Measured, Estimated: c.Estimated}
}

// settle writes the sides and the totals as the sum of the reports and the
// runs. It is the one place they are computed, so they always add up.
func (c *AgentCost) settle(reported CostSides) {
	c.Measured, c.Estimated = reported.Measured, reported.Estimated
	if c.Runs != nil {
		c.Reported = &reported
		c.Measured = c.Measured.plus(c.Runs.Measured)
		c.Estimated = c.Estimated.plus(c.Runs.Estimated)
	}
	total := c.Measured.plus(c.Estimated)
	c.TokensIn, c.TokensOut, c.Dollars = total.TokensIn, total.TokensOut, total.Dollars
}

// Add adds one cost report to the running total, on the measured or the
// estimated side as the report says. The totals are always the sum of the two
// sides. The model is that of the latest report that named one. On a ticket
// with agent runs the report adds to what was reported and leaves what the
// runs cost alone.
func (c *AgentCost) Add(r ReportCostRequest) {
	reported := c.reported()
	part := &reported.Estimated
	if !r.IsEstimated() {
		part = &reported.Measured
	}
	*part = part.plus(CostPart{TokensIn: r.TokensIn, TokensOut: r.TokensOut, Dollars: r.Dollars})
	c.settle(reported)
	if r.Model != "" {
		c.Model = r.Model
	}
}

// SetRuns replaces the part of the cost that came from agent runs with runs,
// the sum of the ticket's ended runs, and leaves what was reported alone. It
// does not add: setting the same sum twice changes nothing. model is the
// model of the run that ended last, and is kept when it is not empty.
func (c *AgentCost) SetRuns(runs RunCost, model string) {
	reported := c.reported()
	c.Runs = &runs
	c.settle(reported)
	if model != "" {
		c.Model = model
	}
}

// roundDollars keeps a sum to a millionth of a dollar, so that adding reports
// does not leave binary floating point noise (0.1 + 0.2) in the total.
func roundDollars(d float64) float64 {
	return math.Round(d*1e6) / 1e6
}

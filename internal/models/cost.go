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

// Add adds one cost report to the running total, on the measured or the
// estimated side as the report says. The totals are always the sum of the two
// sides. The model is that of the latest report that named one.
func (c *AgentCost) Add(r ReportCostRequest) {
	// A cost written before the split existed has totals and no sides.
	// Nothing says where those figures came from, so they count as estimated,
	// which is what migration 014 does to the rows it finds.
	if c.Measured.isZero() && c.Estimated.isZero() {
		c.Estimated = CostPart{TokensIn: c.TokensIn, TokensOut: c.TokensOut, Dollars: c.Dollars}
	}

	part := &c.Estimated
	if !r.IsEstimated() {
		part = &c.Measured
	}
	part.TokensIn += r.TokensIn
	part.TokensOut += r.TokensOut
	part.Dollars = roundDollars(part.Dollars + r.Dollars)

	c.TokensIn = c.Measured.TokensIn + c.Estimated.TokensIn
	c.TokensOut = c.Measured.TokensOut + c.Estimated.TokensOut
	c.Dollars = roundDollars(c.Measured.Dollars + c.Estimated.Dollars)
	if r.Model != "" {
		c.Model = r.Model
	}
}

// roundDollars keeps a sum to a millionth of a dollar, so that adding reports
// does not leave binary floating point noise (0.1 + 0.2) in the total.
func roundDollars(d float64) float64 {
	return math.Round(d*1e6) / 1e6
}

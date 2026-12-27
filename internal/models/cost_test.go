package models

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestAgentCostAdd(t *testing.T) {
	yes, no := true, false
	var c AgentCost
	c.Add(ReportCostRequest{TokensIn: 100, TokensOut: 10, Dollars: 0.1, Model: "m1", Estimated: &no})
	c.Add(ReportCostRequest{TokensIn: 200, TokensOut: 20, Dollars: 0.2, Estimated: &no})
	c.Add(ReportCostRequest{TokensIn: 30, TokensOut: 3, Dollars: 0.03, Estimated: &yes})
	// A report that does not say counts as an estimate.
	c.Add(ReportCostRequest{TokensIn: 20, TokensOut: 2, Dollars: 0.02, Model: "m2"})

	want := AgentCost{
		TokensIn: 350, TokensOut: 35, Dollars: 0.35, Model: "m2",
		Measured:  CostPart{TokensIn: 300, TokensOut: 30, Dollars: 0.3}, // not 0.30000000000000004
		Estimated: CostPart{TokensIn: 50, TokensOut: 5, Dollars: 0.05},
	}
	if c != want {
		t.Errorf("cost = %+v\nwant   %+v", c, want)
	}

	// The split is always in the JSON, also when one side is zero.
	raw, _ := json.Marshal(AgentCost{})
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for _, f := range []string{"tokens_in", "tokens_out", "dollars", "measured", "estimated"} {
		if _, has := fields[f]; !has {
			t.Errorf("%s is missing from %s", f, raw)
		}
	}
}

// A cost stored before the split existed has totals only. They count as
// estimated when the next report arrives.
func TestAgentCostAddToACostWithoutASplit(t *testing.T) {
	c := AgentCost{TokensIn: 1000, TokensOut: 100, Dollars: 2, Model: "old"}
	measured := false
	c.Add(ReportCostRequest{TokensIn: 1, TokensOut: 1, Dollars: 0.5, Estimated: &measured})

	want := AgentCost{
		TokensIn: 1001, TokensOut: 101, Dollars: 2.5, Model: "old",
		Measured:  CostPart{TokensIn: 1, TokensOut: 1, Dollars: 0.5},
		Estimated: CostPart{TokensIn: 1000, TokensOut: 100, Dollars: 2},
	}
	if c != want {
		t.Errorf("cost = %+v\nwant   %+v", c, want)
	}
}

func TestReportCostRequestValidate(t *testing.T) {
	if err := (ReportCostRequest{}).Validate(); err != nil {
		t.Errorf("a zero report was refused: %v", err)
	}
	for field, req := range map[string]ReportCostRequest{
		"tokens_in":  {TokensIn: -1},
		"tokens_out": {TokensOut: -1},
		"dollars":    {Dollars: -0.01},
	} {
		err := req.Validate()
		var invalid *InvalidCostError
		if !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
}

package models

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNewRunCostGroupsByModel(t *testing.T) {
	got := NewRunCost([]RunUsage{
		{Model: "m1", Estimated: false, Runs: 2, TokensIn: 100, TokensOut: 10, Dollars: 0.1},
		{Model: "m2", Estimated: true, Runs: 1, TokensIn: 20, TokensOut: 2, Dollars: 0.2},
		{Model: "m1", Estimated: true, Runs: 1, TokensIn: 3, TokensOut: 1, Dollars: 0.2},
	})
	want := RunCost{
		Count:     4,
		Measured:  CostPart{TokensIn: 100, TokensOut: 10, Dollars: 0.1},
		Estimated: CostPart{TokensIn: 23, TokensOut: 3, Dollars: 0.4},
		ByModel: []ModelCost{
			{Model: "m1", Runs: 3, TokensIn: 103, TokensOut: 11, Dollars: 0.3, // not 0.30000000000000004
				Measured: CostPart{TokensIn: 100, TokensOut: 10, Dollars: 0.1}, Estimated: CostPart{TokensIn: 3, TokensOut: 1, Dollars: 0.2}},
			{Model: "m2", Runs: 1, TokensIn: 20, TokensOut: 2, Dollars: 0.2, Estimated: CostPart{TokensIn: 20, TokensOut: 2, Dollars: 0.2}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("run cost = %+v\nwant       %+v", got, want)
	}

	// No runs is an empty list of models, not null.
	raw, _ := json.Marshal(NewRunCost(nil))
	if string(raw) != `{"count":0,"measured":{"tokens_in":0,"tokens_out":0,"dollars":0},"estimated":{"tokens_in":0,"tokens_out":0,"dollars":0},"by_model":[]}` {
		t.Errorf("no runs = %s", raw)
	}
}

// Reports and runs are kept apart, both count, and setting the runs is not
// an addition.
func TestAgentCostSetRuns(t *testing.T) {
	no := false
	runs := NewRunCost([]RunUsage{{Model: "m1", Runs: 1, TokensIn: 100, TokensOut: 10, Dollars: 1}})

	var c AgentCost
	c.Add(ReportCostRequest{TokensIn: 5, TokensOut: 5, Dollars: 0.5, Model: "reported"})
	c.SetRuns(runs, "m1")
	c.SetRuns(runs, "") // again, and without a model: nothing changes
	c.Add(ReportCostRequest{TokensIn: 1, TokensOut: 1, Dollars: 0.25, Estimated: &no})

	want := AgentCost{
		TokensIn: 106, TokensOut: 16, Dollars: 1.75, Model: "m1",
		Measured:  CostPart{TokensIn: 101, TokensOut: 11, Dollars: 1.25},
		Estimated: CostPart{TokensIn: 5, TokensOut: 5, Dollars: 0.5},
		Reported: &CostSides{
			Measured:  CostPart{TokensIn: 1, TokensOut: 1, Dollars: 0.25},
			Estimated: CostPart{TokensIn: 5, TokensOut: 5, Dollars: 0.5},
		},
		Runs: &runs,
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("cost = %s\nwant   %s", costJSON(c), costJSON(want))
	}

	// A later sum replaces the earlier one and leaves the reports alone.
	fewer := NewRunCost(nil)
	c.SetRuns(fewer, "")
	if c.Dollars != 0.75 || *c.Reported != *want.Reported || c.Runs.Count != 0 || c.Measured.Dollars != 0.25 {
		t.Errorf("after the runs were recomputed: %s", costJSON(c))
	}

	// A cost stored before the split existed is reported and estimated.
	old := AgentCost{TokensIn: 70, TokensOut: 7, Dollars: 0.7}
	old.SetRuns(runs, "")
	if old.Reported.Estimated != (CostPart{TokensIn: 70, TokensOut: 7, Dollars: 0.7}) || !old.Reported.Measured.isZero() ||
		old.Dollars != 1.7 || old.Measured.Dollars != 1 || old.Estimated.Dollars != 0.7 {
		t.Errorf("an old cost with runs: %s", costJSON(old))
	}

	// A ticket without runs is written without either part.
	var plain AgentCost
	plain.Add(ReportCostRequest{TokensIn: 1})
	if raw := costJSON(plain); raw != `{"tokens_in":1,"tokens_out":0,"dollars":0,"measured":{"tokens_in":0,"tokens_out":0,"dollars":0},"estimated":{"tokens_in":1,"tokens_out":0,"dollars":0}}` {
		t.Errorf("a cost without runs = %s", raw)
	}
}

func costJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestRunUsageFieldsValidate(t *testing.T) {
	neg, negDollars, zero := int64(-1), -0.5, int64(0)
	for field, usage := range map[string]RunUsageFields{
		"tokens_in":  {TokensIn: &neg},
		"tokens_out": {TokensOut: &neg},
		"dollars":    {Dollars: &negDollars},
	} {
		err := usage.Validate()
		if err == nil || err.Error() != field+": expected a number that is zero or more" {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	tooMuch := 1e9
	if err := (RunUsageFields{Dollars: &tooMuch}).Validate(); err == nil || err.Error() != "dollars: expected at most 99999999" {
		t.Errorf("too many dollars: err = %v", err)
	}
	if err := (RunUsageFields{TokensIn: &zero}).Validate(); err != nil {
		t.Errorf("zero tokens refused: %v", err)
	}
	if err := (RunUsageFields{}).Validate(); err != nil {
		t.Errorf("no figures refused: %v", err)
	}
}

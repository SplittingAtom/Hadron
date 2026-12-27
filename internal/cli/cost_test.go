package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCostBody(t *testing.T) {
	got := costBody([]string{"--tokens-in=1000", "--tokens-out=50", "--dollars=0.25", "--model=m"})
	want := map[string]any{"tokens_in": int64(1000), "tokens_out": int64(50), "dollars": 0.25, "model": "m"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v (no estimated field unless asked for)", got, want)
	}
	if b := costBody([]string{"--dollars=1", "--estimated"}); b["estimated"] != true {
		t.Errorf("--estimated: body = %v", b)
	}
	if b := costBody([]string{"--estimated=true"}); b["estimated"] != true {
		t.Errorf("--estimated=true: body = %v", b)
	}
	if b := costBody([]string{"--estimated=false"}); b["estimated"] != false {
		t.Errorf("--estimated=false: body = %v", b)
	}
	if b := costBody([]string{"--dollars=1", "--measured"}); b["estimated"] != false {
		t.Errorf("--measured: body = %v", b)
	}
}

// hadron cost adds to the ticket's total each time it is run, on the measured
// or the estimated side.
func TestCostCommandAdds(t *testing.T) {
	in := newInstance(t)
	ticket := in.newTicket("in_progress")

	for _, args := range [][]string{
		{ticket.DisplayID, "--tokens-in=100", "--tokens-out=10", "--dollars=1.25", "--measured"},
		{ticket.DisplayID, "--tokens-in=100", "--tokens-out=10", "--dollars=0.75", "--measured"},
		// Without --measured a report is an estimate.
		{ticket.DisplayID, "--tokens-in=5", "--tokens-out=5", "--dollars=0.5"},
	} {
		if err := cmdCost(in.client, in.base, args); err != nil {
			t.Fatal(err)
		}
	}

	data, err := in.client.Get(in.base + "/tickets/" + ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Cost *ticketCost `json:"cost"`
	}
	if err := json.Unmarshal(data, &got); err != nil || got.Cost == nil {
		t.Fatalf("decode: %v; %s", err, data)
	}
	if s := got.Cost.String(); s != "$2.50 ($2.00 measured, $0.50 estimated)" {
		t.Errorf("cost = %s", s)
	}

	// hadron ticket prints the same split.
	if err := cmdTicket(in.client, in.base, []string{ticket.DisplayID}); err != nil {
		t.Fatal(err)
	}

	if err := cmdCost(in.client, in.base, nil); err == nil || !strings.Contains(err.Error(), "--measured") {
		t.Errorf("usage = %v", err)
	}
	if err := cmdCost(in.client, in.base, []string{ticket.DisplayID, "--dollars=-1"}); err == nil ||
		!strings.Contains(err.Error(), "zero or more") {
		t.Errorf("a negative report: err = %v", err)
	}
}

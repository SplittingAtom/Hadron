package cli

import (
	"strings"
	"testing"
)

func TestGateAccept(t *testing.T) {
	in := newInstance(t)
	lane := in.newLane("Accepted")
	gate := lane + "-G1"
	in.ok(cmdGate, "new", lane, "Ready")
	if out := in.ok(cmdGate, "show", gate); strings.Contains(out, "user acceptance") {
		t.Errorf("a gate with no list shows one:\n%s", out)
	}
	for _, args := range [][]string{{"accept"}, {"accept", "add", gate, "No result"}, {"accept", "remove", gate}, {"accept", "nonsense"}} {
		if err := in.refused(cmdGate, args...); !strings.Contains(err, "usage: hadron gate accept add") {
			t.Errorf("%v: %s", args, err)
		}
	}
	if err := in.refused(cmdGate, "accept", "pass", gate, "1"); !strings.Contains(err, "a person marks") {
		t.Errorf("marking from the command line: %s", err)
	}
	in.refused(cmdGate, "accept", "add", gate, "--nope=1", "x")
	in.refused(cmdGate, "accept", "add", lane+"-G9", "--expect=x", "y")
	in.refused(cmdGate, "accept", "remove", lane+"-G9", "1")

	out := in.ok(cmdGate, "accept", "add", gate, "--expect=The list", "--url=https://example.com", "Open", "the", "page")
	if !strings.Contains(out, "Open the page -> The list") {
		t.Errorf("add said %s", out)
	}
	in.ok(cmdGate, "accept", "add", gate, "--expect=Gone", "Delete it")
	out = in.ok(cmdGate, "show", gate)
	for _, want := range []string{"user acceptance: 0 of 2 passed, 0 failed, 0 skipped, 2 not marked", "   1  Open the page -> The list <https://example.com>\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("show has no %q:\n%s", want, out)
		}
	}
	if err := in.refused(cmdGate, "accept", "remove", gate, "3"); !strings.Contains(err, "it has 2") {
		t.Errorf("removing what is not there: %s", err)
	}
	if out = in.ok(cmdGate, "accept", "remove", gate, "2"); !strings.Contains(out, "Delete it") {
		t.Errorf("remove said %s", out)
	}
}

func TestPrintAcceptance(t *testing.T) {
	failed := &acceptanceMarkView{Result: "failed", Note: "Blank", MarkedBy: "Ada"}
	gate := &gateView{DisplayID: "HDN-L1-G1", Acceptance: acceptanceView{Total: 2, Failed: 1, Unmarked: 1, Items: []acceptanceItemView{
		{ID: "4b9a4c1e-0000-4000-8000-000000000001", Step: "a", Expect: "b", Mark: failed}, {ID: "4b9a4c1e-0000-4000-8000-000000000002", Step: "c", Expect: "d", Previous: failed}}}}
	var out strings.Builder
	printAcceptance(&out, gate)
	for _, want := range []string{"a -> b (failed by Ada: Blank)", "c -> d (not marked; before: failed by Ada: Blank)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if item, err := findAcceptance(gate, "4B9A4C1E-0000-4000-8000-000000000002"); err != nil || item.Step != "c" {
		t.Errorf("by UUID: %+v %v", item, err)
	}
}

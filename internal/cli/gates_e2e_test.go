package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var gateOpened = regexp.MustCompile(`^gate (\S+-L\d+-G\d+) opened`)

// asOwner makes the project's key an owner key, which deciding a gate takes.
// The CLI has no command to decide, so the tests decide through the API.
func (in *instance) asOwner() {
	in.t.Helper()
	if _, err := testPool.Exec(context.Background(),
		`UPDATE project_api_keys SET role = 'owner' WHERE project_id = (SELECT id FROM projects WHERE slug = $1)`, in.slug); err != nil {
		in.t.Fatalf("make the key an owner key: %v", err)
	}
}

func TestGateCommands(t *testing.T) {
	in := newInstance(t)
	lane := in.newLane("Gated lane")
	in.post("/tickets", map[string]any{"title": "Found it", "description": "d"})
	var project struct {
		Code string `json:"code"`
	}
	in.get("", &project)
	ticket := project.Code + "-1"

	// Usage, for a command that is not whole.
	for _, args := range [][]string{{}, {"new"}, {"new", lane}, {"show"}, {"item"}, {"item", "add", lane}, {"item", "done", "x"},
		{"item", "waive", "g", "1"}, {"submit"}, {"submit", "g"},
		{"submit", "g", "--evidence=a", "--evidence-file=b"}, {"withdraw"}} {
		if err := cmdGate(in.client, in.base, args, os.Stdout); err == nil || !strings.Contains(err.Error(), "usage: hadron gate") {
			t.Errorf("gate %v: err = %v, want usage", args, err)
		}
	}
	contains(t, in.refused(cmdGate, "nope"), "unknown gate command: nope", "usage: hadron gate")
	contains(t, in.refused(cmdGate, "item", "nope"), "unknown gate item command: nope")
	contains(t, in.refused(cmdGate, "item", "done", "g", "1", "--note=n"), "--note goes with 'gate item waive'")
	contains(t, in.refused(cmdGate, "item", "done", "--nope"), "unknown flag --nope")
	contains(t, in.refused(cmdGate, "item", "add", "--nope"), "unknown flag --nope")
	contains(t, in.refused(cmdGate, "submit", "--nope"), "unknown flag --nope")
	contains(t, in.refused(cmdGate, "withdraw", "--nope"), "unknown flag --nope")
	// The usage says who decides, and there is no command for it.
	contains(t, gateUsage, "needs an owner key", "done by\nthe owner")
	for _, verb := range []string{"decide", "approve", "reject"} {
		contains(t, in.refused(cmdGate, verb, "g"), "needs an owner key and is done by the owner", "there is no command for it")
	}

	out := in.ok(cmdGate, "new", strings.ToLower(lane), "Ready", "to ship")
	m := gateOpened.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("gate new printed %q", out)
	}
	gate := m[1]
	want(t, out, "gate "+gate+" opened (open) on lane "+lane+": Ready to ship\n")
	if gate != lane+"-G1" {
		t.Errorf("gate = %s, want %s-G1", gate, lane)
	}
	contains(t, in.refused(cmdGate, "new", lane, "Another"), "LANE_HAS_GATE", gate)
	contains(t, in.refused(cmdGate, "new", project.Code+"-L99", "Nowhere"), "lane not found")
	contains(t, in.refused(cmdGate, "show", project.Code+"-L99-G1"), "gate not found")

	want(t, in.ok(cmdGate, "show", gate), "gate "+gate+" open (lane "+lane+", round 0, no items): Ready to ship\n")

	want(t, in.ok(cmdGate, "item", "add", gate, "Load", "test passes"), "gate "+gate+" item 1 added (check, open): Load test passes\n")
	want(t, in.ok(cmdGate, "item", "add", strings.ToLower(gate), "--kind=deploy_step", "--ticket="+ticket, "Run migration 12"),
		"gate "+gate+" item 2 added (deploy_step, open): Run migration 12\n")
	contains(t, in.refused(cmdGate, "item", "add", gate, "--kind=wish", "x"), "valid values are check, decision, deploy_step")
	contains(t, in.refused(cmdGate, "item", "add", project.Code+"-L99-G1", "x"), "gate not found")
	want(t, in.ok(cmdGate, "show", gate),
		"gate "+gate+" open (lane "+lane+", round 0, 2 of 2 items open): Ready to ship\n"+
			"   1  open   check       Load test passes\n"+
			"   2  open   deploy_step Run migration 12 ["+ticket+"]\n")

	// An item is named by its number or its UUID.
	var read gateView
	in.get("/gates/"+gate, &read)
	contains(t, in.refused(cmdGate, "item", "done", gate, "3"), "gate "+gate+" has no item 3: it has 2")
	contains(t, in.refused(cmdGate, "item", "done", gate, "0"), "has no item 0")
	contains(t, in.refused(cmdGate, "item", "done", gate, "first"), `"first" is not an item`)
	contains(t, in.refused(cmdGate, "item", "done", gate, "00000000-0000-4000-8000-000000000000"), "has no item 00000000-0000-4000-8000-000000000000")
	contains(t, in.refused(cmdGate, "item", "done", project.Code+"-L99-G1", "1"), "gate not found")

	// Submitting is refused while an item is open, and says which.
	contains(t, in.refused(cmdGate, "submit", gate, "--evidence=all merged"), "has 2 open items", `1. "Load test passes"`, `2. "Run migration 12"`)

	want(t, in.ok(cmdGate, "item", "done", gate, "1"), "gate "+gate+" item 1 done: Load test passes\n")
	want(t, in.ok(cmdGate, "item", "waive", gate, read.Items[1].ID, "--note=No schema change"),
		"gate "+gate+" item 2 waived: Run migration 12 (note: No schema change)\n")
	want(t, in.ok(cmdGate, "item", "reopen", gate, "1"), "gate "+gate+" item 1 open: Load test passes\n")
	want(t, in.ok(cmdGate, "item", "done", gate, strings.ToUpper(read.Items[0].ID)), "gate "+gate+" item 1 done: Load test passes\n")

	// The lane has to be active.
	contains(t, in.refused(cmdGate, "submit", gate, "--evidence=all merged"), "is not active")
	in.ok(cmdLane, "start", lane)
	contains(t, in.refused(cmdGate, "submit", gate, "--evidence-file="+filepath.Join(t.TempDir(), "missing.md")), "read the evidence")
	evidence := filepath.Join(t.TempDir(), "evidence.md")
	if err := os.WriteFile(evidence, []byte("## Evidence\n- pull requests 41 and 42 merged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want(t, in.ok(cmdGate, "submit", gate, "--evidence-file="+evidence),
		"gate "+gate+" submitted (round 1): lane "+lane+" is at its gate, awaiting the owner\n")
	contains(t, in.refused(cmdGate, "item", "reopen", gate, "1"), "GATE_NOT_EDITABLE")
	contains(t, in.refused(cmdLane, "close", lane), "cannot be moved by hand while its gate "+gate+" is submitted")

	show := in.ok(cmdGate, "show", gate)
	contains(t, show,
		"gate "+gate+" submitted (lane "+lane+", round 1, 0 of 2 items open): Ready to ship\n",
		"submitted: ", " by ",
		"   2  waived deploy_step Run migration 12 ["+ticket+"] (waived: No schema change)\n",
		"evidence:\n## Evidence\n- pull requests 41 and 42 merged\n")
	contains(t, in.ok(cmdLane, "show", lane), "gate "+gate+" submitted (round 1, 0 of 2 items open): Ready to ship\n")

	want(t, in.ok(cmdGate, "withdraw", gate, "--reason=one more check"), "gate "+gate+" withdrawn: open again, lane "+lane+" is active\n")
	contains(t, in.refused(cmdGate, "withdraw", gate), "GATE_NOT_SUBMITTED")
	want(t, in.ok(cmdGate, "submit", gate, "--evidence=all merged"),
		"gate "+gate+" submitted (round 1): lane "+lane+" is at its gate, awaiting the owner\n")

	// A lane that waits on the gate.
	waiting := in.newLane("Next lane", "--requires="+gate)
	contains(t, in.ok(cmdLane, "show", waiting), "requires: gate "+gate+" (submitted): Ready to ship\n")
	contains(t, in.ok(cmdGate, "show", gate), "unblocks: lane "+waiting+" (planned)\n")
	contains(t, in.refused(cmdLane, "start", waiting), "requires gate "+gate, "which is submitted, not approved")
	want(t, in.ok(cmdLane, "edit", waiting, "--requires=none"), "lane "+waiting+" updated (planned, cap 2): Next lane\n")
	if strings.Contains(in.ok(cmdLane, "show", waiting), "requires:") {
		t.Error("lane show still prints the requirement after --requires=none")
	}
	in.ok(cmdLane, "edit", waiting, "--requires="+gate)

	// The owner rejects, through the API: the CLI shows the decision.
	in.asOwner()
	in.post("/gates/"+gate+"/decide", map[string]any{"decision": "reject", "notes": "The load test\nmissed checkout"})
	contains(t, in.ok(cmdGate, "show", gate),
		"gate "+gate+" rejected (lane "+lane+", round 1, 0 of 2 items open)", "decision: rejected ", ": The load test missed checkout\n")
	want(t, in.ok(cmdGate, "submit", gate, "--evidence=checkout covered"),
		"gate "+gate+" submitted (round 2): lane "+lane+" is at its gate, awaiting the owner\n")
	contains(t, in.ok(cmdGate, "show", gate), "gate "+gate+" submitted", "decision: rejected ")
	want(t, in.ok(cmdGate, "withdraw", gate), "gate "+gate+" withdrawn: rejected again, lane "+lane+" is active\n")
	in.ok(cmdGate, "submit", gate, "--evidence=checkout covered")
	in.post("/gates/"+gate+"/decide", map[string]any{"decision": "approve"})
	contains(t, in.ok(cmdGate, "show", gate), "gate "+gate+" approved", "decision: approved ")
	contains(t, in.ok(cmdLane, "show", lane), "lane "+lane+" closed")
	want(t, in.ok(cmdLane, "start", waiting), "lane "+waiting+" active\n")

	// One item, for the count's wording.
	single := in.newLane("One item")
	in.ok(cmdGate, "new", single, "Small")
	in.ok(cmdGate, "item", "add", single+"-G1", "--kind=decision", "Only one")
	contains(t, in.ok(cmdGate, "show", single+"-G1"), "1 of 1 item open")
}

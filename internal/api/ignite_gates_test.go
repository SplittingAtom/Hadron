package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestIgniteGates is HDN-22 ac-4: ignite shows gates in "submitted" state as
// awaiting the owner, with the lane, the gate and how long it has waited. A
// gate the owner rejected shows the owner's notes under its lane, and an open
// gate how much of its checklist is left.
func TestIgniteGates(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "owner")
	const heading = "Gates awaiting the owner"

	// A lane with an open gate: no gate awaits the owner.
	open := f.activeLane(t, "Still building")
	openGate := f.gate(t, open.ID, "Search is ready")
	f.item(t, openGate.ID, map[string]any{"text": "Index rebuilt"})
	f.patchItem(t, f.item(t, openGate.ID, map[string]any{"text": "Docs"}).ID, map[string]any{"state": "done"})
	briefing := f.briefing(t)
	if got := section(briefing, heading); got != "" {
		t.Errorf("with no submitted gate the briefing has:\n%s", got)
	}
	gateAddr := f.base + "/gates/" + openGate.DisplayID
	wantLines(t, section(briefing, "Lanes"),
		"Gate "+openGate.DisplayID+" is open, 1 open item: Search is ready. Read it with GET "+gateAddr+" (hadron gate show "+openGate.DisplayID+"); submit it for the owner when the lane's work is done.")

	// Two submitted gates: listed longest wait first, each with its lane.
	first := f.activeLane(t, "First to the gate")
	firstGate := f.gate(t, first.ID, "Rate limits\nare ready to ship")
	f.do(http.MethodPost, "/gates/"+firstGate.ID+"/submit", map[string]any{"evidence": "e", "agent_id": "coord-1"}).expectStatus(t, http.StatusOK)
	second := f.activeLane(t, "Second to the gate")
	secondGate := f.gate(t, second.ID, "Session expiry is ready")
	f.do(http.MethodPost, "/gates/"+secondGate.ID+"/submit", map[string]any{"evidence": "e", "agent_id": "coord-2"}).expectStatus(t, http.StatusOK)
	f.exec(t, `UPDATE gates SET submitted_at = $1 WHERE id = $2`, time.Now().Add(-3*time.Hour-10*time.Minute), firstGate.ID)
	f.exec(t, `UPDATE gates SET submitted_at = $1 WHERE id = $2`, time.Now().Add(-12*time.Minute-20*time.Second), secondGate.ID)

	briefing = f.briefing(t)
	awaiting := section(briefing, heading)
	want := "## " + heading + " (2)\n" +
		"- " + firstGate.DisplayID + " (lane " + first.DisplayID + "): Rate limits are ready to ship. Submitted by coord-1, round 1, waiting 3h.\n" +
		"- " + secondGate.DisplayID + " (lane " + second.DisplayID + "): Session expiry is ready. Submitted by coord-2, round 1, waiting 12 min.\n" +
		"(Only the owner decides a gate, with an owner key: an agent does not approve or reject one, its own least of all. " +
		"The lane is at_gate: it is not moved by hand and takes no new wave or run while it waits. Read a gate with GET " + f.base + "/gates/<gate> (hadron gate show <gate>); " +
		"to change one that is submitted, take it back first with POST " + f.base + "/gates/<gate>/withdraw (hadron gate withdraw <gate>).)"
	if awaiting != want {
		t.Errorf("the section is:\n%s\nwant:\n%s", awaiting, want)
	}
	// The section follows Lanes and comes before the work lists.
	if lanes, gates, ready := strings.Index(briefing, "\n## Lanes"), strings.Index(briefing, "\n## "+heading), strings.Index(briefing, "\n## Ready now"); lanes < 0 || gates < lanes || (ready >= 0 && ready < gates) {
		t.Errorf("sections out of order: Lanes at %d, gates at %d, Ready now at %d", lanes, gates, ready)
	}
	// A lane at its gate is in Lanes as one that waits, not as an active
	// lane (TestIgniteLaneAtItsGate has its lines), and the open gate is not
	// awaiting anyone.
	lanes := section(briefing, "Lanes")
	wantLines(t, lanes, "## Lanes (1 active, 2 at the gate)", "### "+first.DisplayID+" First to the gate (at_gate)")
	if strings.Contains(lanes, first.DisplayID+" First to the gate (active") || strings.Contains(awaiting, openGate.DisplayID) {
		t.Errorf("a lane at its gate is an active lane, or an open gate awaits the owner:\n%s\n%s", lanes, awaiting)
	}

	// Rejected: no longer awaiting the owner, and the notes are under the
	// lane, which is active again.
	f.decide(owner, firstGate.ID, map[string]any{"decision": "reject", "notes": "The limit is per key.\nIt has to be per account."}).
		expectStatus(t, http.StatusOK)
	f.exec(t, `UPDATE gates SET decided_at = $1 WHERE id = $2`, time.Now().Add(-7*time.Minute-20*time.Second), firstGate.ID)
	briefing = f.briefing(t)
	awaiting = section(briefing, heading)
	if !strings.HasPrefix(awaiting, "## "+heading+" (1)\n- "+secondGate.DisplayID+" ") || strings.Contains(awaiting, firstGate.DisplayID) {
		t.Errorf("after the rejection the section is:\n%s", awaiting)
	}
	rejectedAddr := f.base + "/gates/" + firstGate.DisplayID
	wantLines(t, section(briefing, "Lanes"),
		"### "+first.DisplayID+" First to the gate (active, gate REJECTED)",
		"GATE REJECTED: "+firstGate.DisplayID+", by owner 7 min ago (round 1). The owner asks: The limit is per key. It has to be per account.",
		"Do what the notes ask, then submit the same gate again: GET "+rejectedAddr+" (hadron gate show "+firstGate.DisplayID+"); POST "+rejectedAddr+
			`/submit {"evidence":"..."} (hadron gate submit `+firstGate.DisplayID+` --evidence="...").`)

	// Submitted again it awaits the owner again, in round 2; approved, it is
	// gone from the briefing with its lane.
	f.submit(t, firstGate.ID, "per account now")
	if got := section(f.briefing(t), heading); !strings.Contains(got, "("+"2"+")") || !strings.Contains(got, firstGate.DisplayID+" (lane "+first.DisplayID+"): Rate limits are ready to ship. Submitted by ") ||
		!strings.Contains(got, ", round 2, waiting 0 min.") {
		t.Errorf("after the second submission the section is:\n%s", got)
	}
	f.decide(owner, firstGate.ID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK)
	f.decide(owner, secondGate.ID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK)
	briefing = f.briefing(t)
	if got := section(briefing, heading); got != "" {
		t.Errorf("with every gate decided the briefing still has:\n%s", got)
	}
	if strings.Contains(briefing, firstGate.DisplayID) || strings.Contains(briefing, secondGate.DisplayID) {
		t.Errorf("an approved gate is still in the briefing:\n%s", briefing)
	}

	// More gates than the section lists.
	for i := 0; i < 11; i++ {
		lane := f.activeLane(t, "Many")
		f.submit(t, f.gate(t, lane.ID, "One of many").ID, "e")
	}
	many := section(f.briefing(t), heading)
	if !strings.HasPrefix(many, "## "+heading+" (11)\n") || strings.Count(many, "\n- ") != 10 || !strings.Contains(many, "\n(1 more)\n") {
		t.Errorf("with eleven submitted gates the section is:\n%s", many)
	}
}

package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestIgniteOpenDecisions is HDN-77 ac-1: ignite lists the project's open
// decisions with what each is about, its options and how long it has
// waited, and lists no decided or superseded one.
func TestIgniteOpenDecisions(t *testing.T) {
	f := newLaneFixture(t)
	ts, p := f.ts, f.project

	if got := f.briefing(t); strings.Contains(got, "decisions") {
		t.Fatalf("a project without decisions has them in its briefing:\n%s", got)
	}

	ticket := f.ticket(t, "A ticket with a question", nil)
	specID := ts.newSpec(p)
	lane := f.lane(t, "A lane with a question")

	onTicket := ts.ask(p, map[string]any{"key": "CR-1", "question": "Keep the v1\nexport format?", "options": []string{"keep", "drop"},
		"ticket_id": ticket.DisplayID, "agent_id": "asker"})
	ts.ask(p, map[string]any{"key": "CR-2", "question": "Which storage?", "spec_id": specID})
	ts.ask(p, map[string]any{"key": "CR-3", "question": "Run the lane this week?", "options": []string{"yes", "no"}, "lane_id": lane.DisplayID})
	ts.ask(p, map[string]any{"key": "CR-4", "question": "Already settled?", "ticket_id": ticket.DisplayID, "chosen": "yes", "decided_by": "owner"})
	f.exec(t, `UPDATE decisions SET created_at = NOW() - INTERVAL '3 days' WHERE id = $1`, onTicket.ID)
	f.exec(t, `UPDATE decisions SET created_at = NOW() - INTERVAL '5 hours' WHERE key = 'CR-2' AND project_id = $1`, p.ID)

	got := section(f.briefing(t), "Open decisions")
	want := strings.Join([]string{
		"## Open decisions (3, waiting for an answer)",
		"- CR-1 (ticket " + ticket.DisplayID + "): Keep the v1 export format? Options: keep | drop. Asked by asker, waiting 3d.",
		`- CR-2 (spec "A spec"): Which storage? Asked by ` + onTicketAsker(ts, p, "CR-2") + ", waiting 5h.",
		"- CR-3 (lane " + lane.DisplayID + "): Run the lane this week? Options: yes | no. Asked by " + onTicketAsker(ts, p, "CR-3") + ", waiting 0 min.",
		"(An open question is not decided: do not act on a guess. Record the owner's answer with POST " + f.base + `/decisions/<key>/answer or hadron decision answer <key> "chosen" --by=WHO.)`,
	}, "\n")
	if got != want {
		t.Errorf("Open decisions section:\n%s\n\nwant:\n%s", got, want)
	}

	// The lane is not active, so the open decision about it is listed without
	// a Lanes section, and before the work.
	briefing := f.briefing(t)
	if section(briefing, "Lanes") != "" {
		t.Errorf("a planned lane is in the briefing:\n%s", briefing)
	}
	if strings.Index(briefing, "## Open decisions") > strings.Index(briefing, "## Ready now") {
		t.Errorf("the open decisions come after the ready queue:\n%s", briefing)
	}

	// An answered decision leaves the list; when none is open the section goes.
	for _, key := range []string{"CR-1", "CR-2"} {
		ts.do(http.MethodPost, decisionsPath(p)+"/"+key+"/answer", p.APIKey, map[string]any{"chosen": "keep", "decided_by": "owner"}).
			expectStatus(t, http.StatusOK)
	}
	if got := section(f.briefing(t), "Open decisions"); !strings.HasPrefix(got, "## Open decisions (1, ") || strings.Contains(got, "CR-1") {
		t.Errorf("after two answers:\n%s", got)
	}
	// Superseding the answer with a new one leaves nothing open either.
	ts.do(http.MethodPost, decisionsPath(p)+"/CR-1/answer", p.APIKey, map[string]any{"chosen": "drop", "decided_by": "owner", "supersede": true}).
		expectStatus(t, http.StatusCreated)
	ts.do(http.MethodPost, decisionsPath(p)+"/CR-3/answer", p.APIKey, map[string]any{"chosen": "yes", "decided_by": "owner"}).
		expectStatus(t, http.StatusOK)
	if got := f.briefing(t); strings.Contains(got, "decisions") {
		t.Errorf("no decision is open, and the briefing still has the section:\n%s", got)
	}

	// More than the section shows.
	for n := 0; n < 12; n++ {
		ts.ask(p, map[string]any{"key": fmt.Sprintf("M-%d", n), "question": strings.Repeat("A long question ", 40), "ticket_id": ticket.DisplayID})
	}
	got = section(f.briefing(t), "Open decisions")
	wantLines(t, got, "## Open decisions (12, waiting for an answer)", "(2 more: GET "+f.base+"/decisions?status=open)")
	if n := len(strings.Split(got, "\n")); n != 13 {
		t.Errorf("the section has %d lines, want 13:\n%s", n, got)
	}
	for _, line := range strings.Split(got, "\n") {
		if len(line) > 420 {
			t.Errorf("a line of %d characters: %s", len(line), line)
		}
	}
}

// onTicketAsker reads who asked a decision: the key's own name, which the
// test does not choose.
func onTicketAsker(ts *testServer, p testProject, key string) string {
	ts.t.Helper()
	var d decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/"+key, p.APIKey, nil).expectStatus(ts.t, http.StatusOK).decodeData(ts.t, &d)
	return d.AskedBy
}

// ticketBrief is the part of GET /tickets/{id} the brief tests read.
type ticketBrief struct {
	DisplayID string `json:"display_id"`
	Decisions []struct {
		decisionView
		About     string `json:"about"`
		SpecTitle string `json:"spec_title"`
	} `json:"decisions"`
}

func (b ticketBrief) keys() string {
	parts := make([]string, len(b.Decisions))
	for i, d := range b.Decisions {
		parts[i] = d.Key + ":" + d.About + ":" + d.Status
	}
	return strings.Join(parts, ",")
}

// TestTicketBriefCarriesDecisions is HDN-77 ac-2 and the brief half of the
// spec's ac-16: reading a ticket returns every current decision about the
// ticket, its spec and its lane, open and decided, and no other.
func TestTicketBriefCarriesDecisions(t *testing.T) {
	f := newLaneFixture(t)
	ts, p := f.ts, f.project

	specID := ts.newSpec(p)
	ticket := f.ticket(t, "In a spec and a lane", map[string]any{"spec_id": specID})
	other := f.ticket(t, "Unrelated", nil)
	lane := f.lane(t, "Its lane")
	wave := f.wave(t, lane.DisplayID, "")
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	otherLane := f.lane(t, "Another lane")

	read := func(id string) ticketBrief {
		t.Helper()
		var out ticketBrief
		f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
		return out
	}
	if got := read(ticket.DisplayID); len(got.Decisions) != 0 {
		t.Fatalf("a ticket without decisions has %d", len(got.Decisions))
	}

	ts.ask(p, map[string]any{"key": "T-1", "question": "About the ticket?", "ticket_id": ticket.DisplayID})
	ts.ask(p, map[string]any{"key": "S-1", "question": "About its spec?", "spec_id": specID, "chosen": "yes", "decided_by": "owner", "note": "why"})
	ts.ask(p, map[string]any{"key": "L-1", "question": "About its lane?", "lane_id": lane.DisplayID})
	ts.ask(p, map[string]any{"key": "L-2", "question": "About another lane?", "lane_id": otherLane.DisplayID})
	ts.ask(p, map[string]any{"key": "U-1", "question": "About another ticket?", "ticket_id": other.DisplayID})

	// By display id and by UUID, with what each decision is about.
	for _, id := range []string{ticket.DisplayID, ticket.ID} {
		got := read(id)
		if got.keys() != "T-1:ticket:open,S-1:spec:decided,L-1:lane:open" {
			t.Fatalf("decisions in the brief of %s = %q", id, got.keys())
		}
		onSpec, onLane := got.Decisions[1], got.Decisions[2]
		if onSpec.Chosen != "yes" || onSpec.Note != "why" || onSpec.DecidedBy != "owner" || onSpec.SpecTitle != "A spec" || onSpec.SpecID != specID {
			t.Errorf("the spec's decision = %+v", onSpec)
		}
		if onLane.LaneDisplayID != lane.DisplayID || got.Decisions[0].TicketDisplayID != ticket.DisplayID {
			t.Errorf("targets: lane %q, ticket %q", onLane.LaneDisplayID, got.Decisions[0].TicketDisplayID)
		}
	}
	if got := read(other.DisplayID); got.keys() != "U-1:ticket:open" {
		t.Errorf("decisions in the brief of the unrelated ticket = %q", got.keys())
	}

	// A new answer replaces the old record in the brief; the old one is history.
	ts.do(http.MethodPost, decisionsPath(p)+"/S-1/answer", p.APIKey, map[string]any{"chosen": "no", "decided_by": "owner", "supersede": true}).
		expectStatus(t, http.StatusCreated)
	got := read(ticket.DisplayID)
	if got.keys() != "T-1:ticket:open,L-1:lane:open,S-1:spec:decided" || got.Decisions[2].Chosen != "no" {
		t.Errorf("after superseding S-1: %q, chosen %q", got.keys(), got.Decisions[2].Chosen)
	}

	// The lists of tickets do not carry decisions: the read of one does.
	var listed []ticketBrief
	f.do(http.MethodGet, "/tickets", nil).expectStatus(t, http.StatusOK).decodeItems(t, &listed)
	for _, item := range listed {
		if len(item.Decisions) != 0 {
			t.Errorf("%s has decisions in the list", item.DisplayID)
		}
	}

	// The field is in the OpenAPI document, with the values of about.
	schemas := apiDocument().Components.Schemas
	entry, _ := json.Marshal(schemas["TicketDecision"])
	about, _ := json.Marshal(schemas["DecisionAbout"])
	if !strings.Contains(string(entry), `"about"`) || !strings.Contains(string(entry), `"spec_title"`) {
		t.Errorf("TicketDecision in the OpenAPI document: %s", entry)
	}
	if string(about) != `{"type":"string","enum":["ticket","spec","lane"]}` {
		t.Errorf("DecisionAbout in the OpenAPI document: %s", about)
	}
}

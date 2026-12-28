package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests are round 3 of HDN-101: what a third fresh session still could
// not do from the briefing. It had every read address and no write call, so
// the briefing now prints the coordinator's write calls, and the first test
// here runs each of them as printed.

// printedCall is a write call as the briefing prints it: a method, an
// address, and the body that follows it, if one does.
type printedCall struct {
	method, address, body string
}

var writeAddress = regexp.MustCompile(`\b(POST|PATCH|PUT|DELETE) (/api/v1/[^\s)]+)`)

// printedWriteCalls reads the write calls out of a text, in the order they
// are printed. A call is "METHOD /api/v1/... {body}"; an address that is
// followed by several bodies before the next address ("POST ... with:
// {...} | ...; {...} | ...") is one call for each body, and an address
// followed by none is a call without a body.
func printedWriteCalls(t *testing.T, text string) []printedCall {
	t.Helper()
	var calls []printedCall
	for _, line := range strings.Split(text, "\n") {
		found := writeAddress.FindAllStringSubmatchIndex(line, -1)
		for i, m := range found {
			method, address := line[m[2]:m[3]], strings.TrimRight(line[m[4]:m[5]], ".,;:")
			end := len(line)
			if i+1 < len(found) {
				end = found[i+1][0]
			}
			rest, bodies := line[m[1]:end], 0
			for {
				at := strings.Index(rest, `{"`)
				if at < 0 {
					break
				}
				dec := json.NewDecoder(strings.NewReader(rest[at:]))
				var body json.RawMessage
				if err := dec.Decode(&body); err != nil {
					t.Fatalf("the body printed after %s %s is not JSON (%v): %s", method, address, err, rest[at:])
				}
				calls = append(calls, printedCall{method, address, string(body)})
				bodies++
				rest = rest[at+int(dec.InputOffset()):]
			}
			if bodies == 0 {
				calls = append(calls, printedCall{method: method, address: address})
			}
		}
	}
	return calls
}

// send issues a printed call with its placeholders filled in, and returns
// the answer's data.
func (f *laneFixture) send(t *testing.T, call printedCall, fill *strings.Replacer) map[string]any {
	t.Helper()
	var body any
	if call.body != "" {
		body = json.RawMessage(fill.Replace(call.body))
	}
	resp := f.ts.do(call.method, fill.Replace(call.address), f.project.APIKey, body)
	if resp.Status != http.StatusOK && resp.Status != http.StatusCreated {
		t.Fatalf("the briefing prints %s %s %s, which answers %d: %s", call.method, call.address, call.body, resp.Status, resp.Body)
	}
	var data map[string]any
	resp.decodeData(t, &data)
	return data
}

// TestIgniteWriteCallsRun is round 3, finding 3: every write call the Lanes
// section prints is sent to the server as printed, with its placeholders
// filled in and its example values left as they are, and is accepted. So the
// briefing cannot print a path, a body field or a value the API refuses. The
// commands beside the calls are run by TestBriefingCommandsRun, in the CLI's
// package.
func TestIgniteWriteCallsRun(t *testing.T) {
	f := newLiveLane(t)
	// Nobody has written to the lane for an hour, so taking over is offered.
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, f.lane.ID)
	// A wave for each move the briefing prints, in the status the move
	// starts from. A move is refused when the work does not bear it out
	// (HDN-98), so these hold no tickets: one to start, one to mark merged
	// and deploy, one to close and one to cancel. The lane says of the one
	// to close that it should be closed, with the call filled in, and that
	// call closes it; the call with {wave} gets a wave made when it is
	// reached, so the lane's line is not about that one.
	toStart, toMerge := f.wave(t, f.lane.DisplayID, "To start"), f.wave(t, f.lane.DisplayID, "To merge")
	toClose, spare := f.wave(t, f.lane.DisplayID, "To close"), f.wave(t, f.lane.DisplayID, "Spare")
	f.moveWave(t, toMerge.DisplayID, "active")
	f.moveWave(t, toClose.DisplayID, "active")
	f.moveWave(t, toClose.DisplayID, "merged")

	lanes := section(f.briefingFor(t, "fresh-2"), "Lanes")
	calls := printedWriteCalls(t, lanes)

	doc := apiDocument()
	var ran []string
	deploy := ""
	var closedLate waveView
	planned := ""
	for _, call := range calls {
		var body struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		}
		if call.body != "" {
			if err := json.Unmarshal([]byte(call.body), &body); err != nil {
				t.Fatalf("%s: %v", call.body, err)
			}
		}
		// What a coordinator would fill in for each call: a ticket and a run
		// the call fits, and for a wave one in the status the move starts
		// from.
		ticket, run, wave := f.deploys.DisplayID, f.runs[1], ""
		switch {
		case strings.HasSuffix(call.address, "/runs"):
			ticket = f.settings.DisplayID
		case strings.HasSuffix(call.address, "/end"):
			run = f.runs[0]
		case strings.HasSuffix(call.address, "/bulk/close"):
			ticket = f.ignite.DisplayID
		case strings.HasSuffix(call.address, "/waves/{wave}/tickets"):
			// The wave the call before added, and a ticket in no wave yet.
			wave, ticket = planned, f.outside.DisplayID
		case strings.HasSuffix(call.address, "/deploys"):
			wave = toMerge.DisplayID // merged by the call before
		case strings.HasSuffix(call.address, "/transition"):
			wave = map[string]string{"active": toStart.DisplayID, "merged": toMerge.DisplayID, "cancelled": spare.DisplayID}[body.Status]
			if body.Status == "closed" && strings.Contains(call.address, "{wave}") {
				closedLate = f.wave(t, f.lane.DisplayID, "Closed late")
				f.moveWave(t, closedLate.DisplayID, "active")
				f.moveWave(t, closedLate.DisplayID, "merged")
				wave = closedLate.DisplayID
			}
		}
		fill := strings.NewReplacer("{ticket}", ticket, "{run}", run, "{wave}", wave, "{lane}", f.lane.DisplayID, "{deploy}", deploy, "<your id>", "fresh-2")
		data := f.send(t, call, fill)
		if strings.HasSuffix(call.address, "/lanes/{lane}/waves") {
			planned, _ = data["display_id"].(string)
		}
		if strings.HasSuffix(call.address, "/deploys") {
			deploy, _ = data["id"].(string)
		}

		path, _, _ := strings.Cut(call.address, "?")
		template, op := doc.Find(call.method, path)
		if op == nil {
			t.Fatalf("the briefing prints %s %s, which is not an operation of the API", call.method, call.address)
		}
		name := call.method + " " + strings.TrimPrefix(template, "/api/v1/projects/{slug}")
		if body.Status != "" {
			name += " " + body.Status
		}
		ran = append(ran, name)
	}
	want := []string{
		// The lane's own lines: take it over, close the wave that waits for
		// it, say what comes next, heartbeat.
		"PATCH /lanes/{laneID}", "POST /waves/{waveID}/transition closed", "POST /lanes/{laneID}/next", "POST /lanes/{laneID}/heartbeat",
		// The write calls, once for the section.
		"POST /tickets/{ticketID}/events", "POST /tickets/{ticketID}/log",
		"POST /lanes/{laneID}/waves", "PUT /waves/{waveID}/tickets",
		"POST /runs", "POST /runs/{runID}/end succeeded",
		"POST /waves/{waveID}/transition active", "POST /waves/{waveID}/transition merged",
		"POST /waves/{waveID}/transition closed", "POST /waves/{waveID}/transition cancelled",
		"POST /waves/{waveID}/deploys", "POST /deploys/{deployID}/finish succeeded",
		"POST /tickets/bulk/close",
	}
	if got := strings.Join(ran, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the write calls the Lanes section prints, in order:\n%s\n\nwant:\n%s\n\n%s", got, strings.Join(want, "\n"), lanes)
	}

	// Each call did what its line says.
	var lane laneView
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	// The wave the Plan line added holds the ticket its second call put there,
	// and the log call left its entry on the ticket.
	var added waveView
	for _, w := range lane.Waves {
		if w.DisplayID == planned {
			added = w
		}
	}
	if planned == "" || added.Name != "..." || added.order() != f.outside.DisplayID {
		t.Errorf("the wave the briefing's calls planned (%q): %+v", planned, added)
	}
	var logged []struct {
		EventType string `json:"event_type"`
		Message   string `json:"message"`
	}
	f.do(http.MethodGet, "/tickets/"+f.deploys.DisplayID+"/log", nil).expectStatus(t, http.StatusOK).decodeItems(t, &logged)
	found := false
	for _, e := range logged {
		found = found || (e.EventType == "progress" && e.Message == "...")
	}
	if !found {
		t.Errorf("the ticket has no log entry from the briefing's call: %+v", logged)
	}
	if lane.Coordinator != "fresh-2" || lane.Next != "..." {
		t.Errorf("after the lane's calls: coordinator %q, next %q", lane.Coordinator, lane.Next)
	}
	var runs []struct {
		Status    string  `json:"status"`
		TokensIn  int64   `json:"tokens_in"`
		TokensOut int64   `json:"tokens_out"`
		Dollars   float64 `json:"dollars"`
	}
	f.do(http.MethodGet, "/runs?ticket="+f.backups.DisplayID, nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].TokensIn != 310000 || runs[0].TokensOut != 21000 || runs[0].Dollars != 1.42 {
		t.Errorf("the run the briefing's call ended: %+v", runs)
	}
	for _, moved := range []struct {
		wave   waveView
		status string
	}{{toStart, "active"}, {toMerge, "deployed"}, {toClose, "closed"}, {closedLate, "closed"}, {spare, "cancelled"}} {
		if got := f.getWave(t, moved.wave).Status; got != moved.status {
			t.Errorf("%s is %s after the briefing's calls, want %s", moved.wave.DisplayID, got, moved.status)
		}
	}
	var events []struct {
		Type  string `json:"type"`
		RunID string `json:"run_id"`
	}
	f.do(http.MethodGet, "/tickets/"+f.deploys.DisplayID+"/events", nil).expectStatus(t, http.StatusOK).decodeItems(t, &events)
	if len(events) == 0 || events[0].Type != "merged" || events[0].RunID != f.runs[1] {
		t.Errorf("the events of the ticket the briefing's call reported as merged: %+v", events)
	}
	var closed struct {
		Status    string `json:"status"`
		CommitSHA string `json:"commit_sha"`
	}
	f.do(http.MethodGet, "/tickets/"+f.ignite.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &closed)
	if closed.Status != "done" || closed.CommitSHA != "abc1234" {
		t.Errorf("the ticket the briefing's call closed: %+v", closed)
	}
}

// TestIgniteEventFieldsAreTheAPIs is the other half of finding 3: the
// milestone event line names every event type with its data fields, and an
// event built from the fields it marks as required is accepted for each.
func TestIgniteEventFieldsAreTheAPIs(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Events")
	_, line, found := strings.Cut(section(f.briefing(t), "Lanes"), "types and data, * required: ")
	line, _, closed := strings.Cut(line, "; a deploy record writes deployed itself)")
	if !found || !closed {
		t.Fatalf("the briefing of %s has no list of event types", lane.DisplayID)
	}
	// A value for each field the list can mark as required.
	values := map[string]any{
		"pr_number": 7, "pr_url": "https://example.com/pr/7", "result": "pass", "verdict": "approved", "round": 1,
		"reason": "flaky", "commit_sha": "abc1234", "test": "TestSometimes", "deploy_id": "d-1",
	}
	types := strings.Split(line, "; ")
	if len(types) != 9 {
		t.Fatalf("%d event types listed, want 9: %s", len(types), line)
	}
	for _, listed := range types {
		words := strings.Fields(listed)
		ticket := f.ticket(t, "Ticket "+words[0], nil)
		data, all := map[string]any{}, map[string]any{}
		for _, word := range words[1:] {
			name, required := strings.CutSuffix(word, "*")
			all[name] = true
			if required {
				value, ok := values[name]
				if !ok {
					t.Fatalf("%s marks %s as required and the test has no value for it", words[0], name)
				}
				data[name] = value
			}
		}
		f.event(t, ticket.DisplayID, words[0], data)
		// And a field the list does not name is one the API does not take.
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/events", map[string]any{"type": words[0], "data": map[string]any{"no_such_field": 1}}).
			expectStatus(t, http.StatusBadRequest)
		for name := range all {
			if _, has := values[name]; !has && !map[string]bool{"branch": true, "minutes": true, "attempt": true, "run_id": true, "fix_now": true,
				"follow_up": true, "dropped": true, "ticket": true, "environment": true, "version": true, "head_sha": true}[name] {
				t.Errorf("%s lists a field %q the test does not know", words[0], name)
			}
		}
	}
}

// TestIgniteLastSign is round 3, finding 2: each running run says the newest
// sign of life the server has of it, and how old it is.
func TestIgniteLastSign(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Signs")
	wave := f.wave(t, lane.DisplayID, "only")
	ticket := f.ticket(t, "Work", map[string]any{"status": "ready"})
	other := f.ticket(t, "Other work", map[string]any{"status": "ready"})
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID, other.DisplayID)
	f.moveWave(t, wave.DisplayID, "active")
	// A log entry older than the run is not a sign of it.
	f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/log", map[string]any{"event_type": "progress", "message": "Before the run"}).expectStatus(t, http.StatusCreated)
	f.exec(t, `UPDATE execution_log SET timestamp = NOW() - INTERVAL '2 hours' WHERE ticket_id = $1`, ticket.ID)
	run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "label": "impl-1"})
	f.ageRun(t, run.ID, 50)

	sign := func() string {
		t.Helper()
		for _, line := range strings.Split(section(f.briefing(t), "Lanes"), "\n") {
			if strings.HasSuffix(line, ", run "+run.ID) {
				_, rest, _ := strings.Cut(line, "(impl-1), ")
				return strings.TrimSuffix(rest, ", run "+run.ID)
			}
		}
		t.Fatal("the run has no line")
		return ""
	}
	check := func(want string) {
		t.Helper()
		if got := sign(); got != want {
			t.Errorf("the run's sign of life is %q, want %q", got, want)
		}
	}
	check("no sign since it started")

	// An entry in its ticket's log since it started.
	f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/claim", map[string]any{"agent_id": "impl-1"}).expectStatus(t, http.StatusOK)
	f.exec(t, `UPDATE execution_log SET timestamp = NOW() - INTERVAL '40 minutes' WHERE ticket_id = $1 AND event_type = 'started'`, ticket.ID)
	check("last sign 40 min ago: ticket log entry (started)")

	// An event that carries the run, on whatever ticket: it is told from the
	// time the server stored it, not the time it says it happened.
	withRun := func(ticket, eventType string, data map[string]any) {
		t.Helper()
		f.do(http.MethodPost, "/tickets/"+ticket+"/events", map[string]any{"type": eventType, "data": data, "run_id": run.ID}).expectStatus(t, http.StatusCreated)
	}
	withRun(other.DisplayID, "pr_opened", map[string]any{"pr_number": 9, "pr_url": "https://example.com/pr/9"})
	f.exec(t, `UPDATE ticket_events SET created_at = NOW() - INTERVAL '30 minutes', occurred_at = NOW() - INTERVAL '3 hours' WHERE run_id = $1`, run.ID)
	check("last sign 30 min ago: pr_opened #9")
	// On the run's own ticket the event is also mirrored into the log, at the
	// same moment: it reads as the event.
	withRun(ticket.DisplayID, "ci", map[string]any{"result": "pass", "attempt": 1})
	check("last sign 0 min ago: ci pass")
	then := time.Now().Add(-20 * time.Minute)
	f.exec(t, `UPDATE ticket_events SET created_at = $2 WHERE run_id = $1 AND type = 'ci'`, run.ID, then)
	f.exec(t, `UPDATE execution_log SET timestamp = $2 WHERE ticket_id = $1 AND event_type = 'milestone'`, ticket.ID, then)
	check("last sign 20 min ago: ci pass")

	// An event on the ticket that does not carry the run is a log entry of
	// the ticket like any other.
	f.event(t, ticket.DisplayID, "fix_round", map[string]any{"round": 1})
	f.exec(t, `UPDATE execution_log SET timestamp = NOW() - INTERVAL '10 minutes' WHERE ticket_id = $1 AND timestamp > NOW() - INTERVAL '1 minute'`, ticket.ID)
	check("last sign 10 min ago: ticket log entry (milestone)")

	// An update of the run itself.
	f.do(http.MethodPatch, "/runs/"+run.ID, map[string]any{"tokens_in": 1000}).expectStatus(t, http.StatusOK)
	check("last sign 0 min ago: run updated")
}

// TestIgniteBlockedSaysWhatItLeavesOut is round 3, finding 6: with a lane
// active the Blocked section lists the lanes' blocked tickets first, then
// five of the others, and counts the rest with where to read them.
func TestIgniteBlockedSaysWhatItLeavesOut(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Blocked")
	wave := f.wave(t, lane.DisplayID, "only")
	ready := map[string]any{"status": "ready"}
	blocker := f.ticket(t, "The blocker", ready)
	blocked := func(title string) createdTicket {
		ticket := f.ticket(t, title, ready)
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/dependencies", map[string]any{"blocked_by": []string{blocker.DisplayID}}).expectStatus(t, http.StatusOK)
		return ticket
	}
	// Seven outside the lane, filed first, then fourteen in its wave.
	var outside, inLane []string
	for i := 0; i < 7; i++ {
		outside = append(outside, blocked("Outside").DisplayID)
	}
	for i := 0; i < 14; i++ {
		inLane = append(inLane, blocked("In the lane").DisplayID)
	}
	f.setTickets(t, wave.DisplayID, "plan", inLane...)

	got := section(f.briefing(t), "Blocked")
	lines := strings.Split(got, "\n")
	if len(lines) != 1+12+5+1 {
		t.Fatalf("Blocked has %d lines, want the heading, 12 of the lane, 5 others and the count of the rest:\n%s", len(lines), got)
	}
	mark := " (lane " + lane.DisplayID + ", wave " + wave.DisplayID + ")"
	for i, ticket := range inLane[:12] {
		if want := "- " + ticket + " In the lane — blocked by " + blocker.DisplayID + mark; lines[1+i] != want {
			t.Errorf("line %d: %s\nwant: %s", 1+i, lines[1+i], want)
		}
	}
	for i, ticket := range outside[:5] {
		if want := "- " + ticket + " Outside — blocked by " + blocker.DisplayID; lines[13+i] != want {
			t.Errorf("line %d: %s\nwant: %s", 13+i, lines[13+i], want)
		}
	}
	if want := "(and 4 more blocked: GET " + f.base + "/tickets?status=ready lists the ready tickets, and GET " + f.base +
		"/tickets/{id} names a ticket's blockers in blocked_by)"; lines[18] != want {
		t.Errorf("the last line: %s\nwant: %s", lines[18], want)
	}
	// The two the list left out of the lane are still in the Lanes section:
	// every unfinished ticket of the lane is, with what blocks it.
	lanes := section(f.briefing(t), "Lanes")
	if !strings.Contains(lanes, "(2 more: GET "+f.base+"/lanes/"+lane.DisplayID+")") {
		t.Errorf("the wave's list does not point to its other tickets:\n%s", lanes)
	}
	wantLines(t, lanes, "- "+inLane[0]+" [status ready] In the lane: no milestone yet; blocked by "+blocker.DisplayID)

	// The address the line gives names the blockers.
	var ticket struct {
		BlockedBy []string `json:"blocked_by"`
	}
	f.do(http.MethodGet, "/tickets/"+outside[6], nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	if len(ticket.BlockedBy) != 1 {
		t.Errorf("GET /tickets/{id} gives blocked_by %v, want the one blocker", ticket.BlockedBy)
	}
}

// TestIgniteClosesOnMerge: in a project with merged_means_done on, the line
// that closes a ticket says a merged event has done it already.
func TestIgniteClosesOnMerge(t *testing.T) {
	f := newLaneFixture(t)
	f.activeLane(t, "Closes on merge")
	f.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"merged_means_done": true}}).expectStatus(t, http.StatusOK)
	wantLines(t, section(f.briefing(t), "Lanes"), f.writeCalls(true)...)
}

// TestIgniteAsText is round 3, finding 5: ?format=text answers with the
// briefing alone, as the reference documents do when not asked for JSON, and
// json, no format or any other format with the envelope. It used to be 400:
// format was a parameter the route did not have.
func TestIgniteAsText(t *testing.T) {
	f := newLaneFixture(t)
	f.activeLane(t, "As text")
	want := f.briefing(t)

	get := func(query string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, f.ts.URL+f.base+"/ignite"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-API-Key", f.project.APIKey)
		resp, err := f.ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, string(raw)
	}
	resp, body := get("?agent=tester&format=text")
	if resp.StatusCode != http.StatusOK || body != want {
		t.Errorf("format=text: %d\n%s\n\nwant the briefing alone:\n%s", resp.StatusCode, body, want)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/markdown; charset=utf-8" {
		t.Errorf("format=text is served as %q", got)
	}
	// Through the helper too, which holds the answer to the API document.
	f.do(http.MethodGet, "/ignite?format=text", nil).expectStatus(t, http.StatusOK)

	var doc struct {
		Content string `json:"content"`
	}
	f.do(http.MethodGet, "/ignite?agent=tester&format=json", nil).expectStatus(t, http.StatusOK).decodeData(t, &doc)
	if doc.Content != want {
		t.Errorf("format=json:\n%s\n\nwant:\n%s", doc.Content, want)
	}
	// markdown is text by its other name; and, as on the reference
	// documents, a format the server does not know gets the default.
	if _, body := get("?agent=tester&format=markdown"); body != want {
		t.Errorf("format=markdown:\n%s\n\nwant the briefing alone:\n%s", body, want)
	}
	f.do(http.MethodGet, "/ignite?agent=tester&format=yaml", nil).expectStatus(t, http.StatusOK).decodeData(t, &doc)
	if doc.Content != want {
		t.Errorf("format=yaml:\n%s\n\nwant the envelope:\n%s", doc.Content, want)
	}
	// What was refused before is still refused: a parameter nobody declared.
	f.do(http.MethodGet, "/ignite?layout=text", nil).expectStatus(t, http.StatusBadRequest)
}

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests run the lane, wave, run, event, heartbeat and decision
// commands against the real router and database, as close_test.go does.

type command func(*Client, string, []string, io.Writer) error

// ok runs a command that must succeed and returns what it printed.
func (in *instance) ok(cmd command, args ...string) string {
	in.t.Helper()
	var out bytes.Buffer
	if err := cmd(in.client, in.base, args, &out); err != nil {
		in.t.Fatalf("hadron %q: %v", args, err)
	}
	return out.String()
}

// refused runs a command that the API must refuse, and returns the error. A
// refused command prints nothing: the error is what the user sees, and
// main exits non-zero with it.
func (in *instance) refused(cmd command, args ...string) string {
	in.t.Helper()
	var out bytes.Buffer
	err := cmd(in.client, in.base, args, &out)
	if err == nil {
		in.t.Fatalf("hadron %q was not refused; it printed %q", args, out.String())
	}
	if out.Len() > 0 {
		in.t.Errorf("hadron %q printed %q before failing", args, out.String())
	}
	return err.Error()
}

// get reads a path of the project into a value.
func (in *instance) get(path string, into any) {
	in.t.Helper()
	data, err := in.client.Get(in.base + path)
	if err != nil {
		in.t.Fatalf("GET %s: %v", path, err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		in.t.Fatalf("decode %s: %v", path, err)
	}
}

func want(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("printed:\n%s\nwant:\n%s", got, want)
	}
}

func contains(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("%q does not contain %q", got, part)
		}
	}
}

var laneCreated = regexp.MustCompile(`^lane (\S+-L\d+) created`)

// newLane makes a lane through the CLI and returns its display id.
func (in *instance) newLane(args ...string) string {
	in.t.Helper()
	m := laneCreated.FindStringSubmatch(in.ok(cmdLane, append([]string{"new"}, args...)...))
	if m == nil {
		in.t.Fatal("lane new did not print the lane's id")
	}
	return m[1]
}

func TestLaneCommands(t *testing.T) {
	in := newInstance(t)

	want(t, in.ok(cmdLane, "ls"), "No lanes.\n")
	out := in.ok(cmdLane, "new", "Phase", "2", "API", "--goal=Lanes recorded in Hadron", "--cap=3", "--coordinator=claude-main")
	m := laneCreated.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("lane new printed %q", out)
	}
	lane := m[1]
	want(t, out, "lane "+lane+" created (planned, cap 3): Phase 2 API\n")

	// A second lane, with the defaults.
	other := in.newLane("Later")
	want(t, in.ok(cmdLane, "ls"),
		laneLine(laneView{DisplayID: lane, Status: "planned", AgentCap: 3, Name: "Phase 2 API"})+"\n"+
			laneLine(laneView{DisplayID: other, Status: "planned", AgentCap: 3, Name: "Later"})+"\n")

	// The commands take the display id in any case.
	want(t, in.ok(cmdLane, "start", strings.ToLower(lane), "--reason=wave 1 is planned"), "lane "+lane+" active\n")
	want(t, in.ok(cmdLane, "ls", "--status=active"),
		laneLine(laneView{DisplayID: lane, Status: "active", AgentCap: 3, Name: "Phase 2 API"})+"\n")

	want(t, in.ok(cmdLane, "next", lane, "merge", "wave 1, then plan wave 2"), "lane "+lane+" next: merge wave 1, then plan wave 2\n")
	want(t, in.ok(cmdLane, "edit", lane, "--name=Phase 2", "--goal=Lanes and waves", "--coordinator=claude-b", "--spec=none"),
		"lane "+lane+" updated (active, cap 3): Phase 2\n")

	// The cap is the owner's: the project's first key is an agent key, and
	// is refused until it is an owner key.
	contains(t, in.refused(cmdLane, "edit", lane, "--cap=4"), "OWNER_KEY_REQUIRED", "the owner sets agent caps", "from 3 to 4")
	contains(t, in.refused(cmdLane, "new", "Wide", "--cap=9"), "OWNER_KEY_REQUIRED", "default_agent_cap, which is 3")
	in.asOwner()
	want(t, in.ok(cmdLane, "edit", lane, "--cap=4"), "lane "+lane+" updated (active, cap 4): Phase 2\n")
	contains(t, in.ok(cmdLane, "log", lane, "--kind=plan_change"), "Agent cap of lane "+lane+" changed from 3 to 4")
	in.ok(cmdLane, "edit", lane, "--cap=3")

	// The heartbeat prints when the lane was last heard from.
	hb := in.ok(cmdHeartbeat, lane)
	if !regexp.MustCompile(`^lane ` + lane + ` heartbeat \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\n$`).MatchString(hb) {
		t.Errorf("hb printed %q", hb)
	}

	// The log: empty of notes, then a note and a plan change, read back
	// newest first with the entries the server wrote.
	want(t, in.ok(cmdLane, "log", lane, "--kind=note"), "No log entries.\n")
	want(t, in.ok(cmdLane, "log", lane, "CI", "is slow today"), "lane "+lane+" log: note recorded\n")
	want(t, in.ok(cmdLane, "log", lane, "--kind=plan_change", "--reason=HDN-9 is blocked", "Dropped HDN-9 from wave 1"),
		"lane "+lane+" log: plan_change recorded\n")
	log := strings.Split(strings.TrimSpace(in.ok(cmdLane, "log", lane)), "\n")
	if len(log) < 4 {
		t.Fatalf("the log has %d lines: %q", len(log), log)
	}
	contains(t, log[0], "plan_change", "Dropped HDN-9 from wave 1 (reason: HDN-9 is blocked)")
	contains(t, log[1], "note", "CI is slow today")
	contains(t, strings.Join(log, "\n"), "next", "status")
	notes := in.ok(cmdLane, "log", lane, "--kind=note")
	if strings.Count(notes, "\n") != 1 || !strings.Contains(notes, "CI is slow today") {
		t.Errorf("log --kind=note printed %q", notes)
	}

	show := in.ok(cmdLane, "show", lane)
	contains(t, show,
		"lane "+lane+" active (cap 3, coordinator claude-b): Phase 2\n",
		"goal: Lanes and waves\n", "next: merge wave 1, then plan wave 2\n", "heartbeat: ", "no waves\n")

	// The telemetry on one line: no tickets, no runs, a cap of 3, and a
	// heartbeat a moment ago.
	want(t, in.ok(cmdLane, "telemetry", lane),
		"lane "+lane+" active: 0/0 done (0%), lead time p50 -, cost $0.00 over 0 runs, running 0/3, not stale\n")
	contains(t, in.refused(cmdLane, "telemetry", "NOPE-L99"), "NOT_FOUND", "lane not found")

	// ac-3: the API's own message comes back as the error.
	contains(t, in.refused(cmdLane, "show", "NOPE-L99"), "NOT_FOUND", "lane not found")
	contains(t, in.refused(cmdLane, "start", lane), "BAD_REQUEST", "active")
	contains(t, in.refused(cmdLane, "log", lane, "--kind=plan_change", "no reason given"), "reason")
	contains(t, in.refused(cmdLane, "log", lane, "--kind=status", "not a client's kind"), "kind")
	contains(t, in.refused(cmdLane, "ls", "--status=sleeping"), "BAD_REQUEST", "sleeping")
	contains(t, in.refused(cmdLane, "new", "x", "--spec=not-a-uuid"), "spec_id")
	contains(t, in.refused(cmdLane, "edit", lane, "--cap=0"), "agent_cap")
	contains(t, in.refused(cmdLane, "next", "NOPE-L99", "x"), "lane not found")
	contains(t, in.refused(cmdHeartbeat, "NOPE-L99"), "lane not found")

	// Closing: refused while a wave is open, then closed; a planned lane is
	// abandoned.
	in.ok(cmdWave, "plan", lane)
	contains(t, in.refused(cmdLane, "close", lane), "BAD_REQUEST", "wave")
	in.ok(cmdWave, "cancel", lane+"-W1", "--reason=not needed")
	want(t, in.ok(cmdLane, "close", lane, "--reason=gate passed"), "lane "+lane+" closed\n")
	want(t, in.ok(cmdLane, "close", other, "--abandon", "--reason=superseded"), "lane "+other+" abandoned\n")
	var closed laneView
	in.get("/lanes/"+lane, &closed)
	if closed.Status != "closed" {
		t.Errorf("the lane is %s", closed.Status)
	}
}

func TestWaveCommands(t *testing.T) {
	in := newInstance(t)
	lane := in.newLane("Waves")
	a, b, c := in.newTicket("ready"), in.newTicket("ready"), in.newTicket("ready")

	// Planned empty, then set.
	w1 := lane + "-W1"
	want(t, in.ok(cmdWave, "plan", lane, "schema", "and", "REST"), "wave "+w1+" planned \"schema and REST\": 0 tickets\n")
	want(t, in.ok(cmdWave, "set", w1, a.DisplayID, strings.ToLower(b.DisplayID), "--reason=first plan"),
		"wave "+w1+" set: 2 tickets ("+a.DisplayID+", "+b.DisplayID+")\n")
	// The whole wave again, reordered, with one more: comma-separated works too.
	want(t, in.ok(cmdWave, "set", w1, c.DisplayID+","+a.DisplayID, b.DisplayID, "--reason", "HDN-16 first"),
		"wave "+w1+" set: 3 tickets ("+c.DisplayID+", "+a.DisplayID+", "+b.DisplayID+")\n")

	// Planned with its tickets in one command: a ticket in another open wave moves.
	w2 := lane + "-W2"
	want(t, in.ok(cmdWave, "plan", lane, "--tickets="+b.DisplayID, "--reason=split the wave"),
		"wave "+w2+" planned: 1 ticket ("+b.DisplayID+")\n")
	want(t, in.ok(cmdWave, "rename", w2, "the", "CLI"), "wave "+w2+" renamed \"the CLI\"\n")

	show := in.ok(cmdLane, "show", lane)
	contains(t, show,
		"wave "+w1+" planned \"schema and REST\": 2 tickets\n",
		"   1  "+c.DisplayID, "   2  "+a.DisplayID,
		"wave "+w2+" planned \"the CLI\": 1 ticket\n", "   1  "+b.DisplayID, "ready", "Close me")

	// The membership changes are in the lane log, with their reasons.
	log := in.ok(cmdLane, "log", lane, "--kind=plan_change")
	contains(t, log, "(reason: first plan)", "(reason: HDN-16 first)", "(reason: split the wave)")

	// The status flow: start, merged, close. `wave merged` is the transition
	// to merged, and a merged wave closes without a deploy. Each step is the
	// API's to refuse, in its words, while the work is not there (HDN-98).
	contains(t, in.refused(cmdWave, "start", w1), "cannot start while its lane "+lane+" is planned", "hadron lane start "+lane)
	in.ok(cmdLane, "start", lane)
	want(t, in.ok(cmdWave, "start", w1), "wave "+w1+" active\n")
	contains(t, in.refused(cmdWave, "merged", w1), "have no merged event: "+c.DisplayID+" (ready), "+a.DisplayID+" (ready)")
	for _, ticket := range []string{c.DisplayID, a.DisplayID} {
		in.ok(cmdEvent, ticket, "merged", "pr_number=41", "commit_sha=abc1234")
	}
	want(t, in.ok(cmdWave, "merged", w1, "--reason=both pull requests merged"), "wave "+w1+" merged\n")
	contains(t, in.refused(cmdWave, "close", w1), "neither done nor cancelled: "+c.DisplayID+" (ready), "+a.DisplayID+" (ready)")
	for _, ticket := range []string{c.DisplayID, a.DisplayID} {
		in.post("/tickets/"+ticket+"/claim", map[string]string{"agent_id": "impl", "agent_provider": "claude-code"})
	}
	in.post("/tickets/bulk/close", map[string]any{
		"tickets": []string{c.DisplayID, a.DisplayID}, "summary": "Merged",
		"pr_url": "https://github.com/example/app/pull/41", "commit_sha": "abc1234",
	})
	want(t, in.ok(cmdWave, "close", w1), "wave "+w1+" closed\n")
	want(t, in.ok(cmdWave, "set", w2, "--empty", "--reason=replanning"), "wave "+w2+" set: 0 tickets\n")
	contains(t, in.refused(cmdWave, "cancel", w2), "reason")
	want(t, in.ok(cmdWave, "cancel", w2, "--reason=not needed"), "wave "+w2+" cancelled\n")

	// ac-3.
	contains(t, in.refused(cmdWave, "merged", w2), "BAD_REQUEST")
	contains(t, in.refused(cmdWave, "start", lane+"-W9"), "NOT_FOUND")
	contains(t, in.refused(cmdWave, "plan", "NOPE-L99"), "lane not found")
	contains(t, in.refused(cmdWave, "rename", lane+"-W9", "x"), "NOT_FOUND")

	// A missing reason is the API's to refuse, in its words.
	w3 := lane + "-W3"
	in.ok(cmdWave, "plan", lane)
	contains(t, in.refused(cmdWave, "set", w3, a.DisplayID), "reason")
	contains(t, in.refused(cmdWave, "set", w3, "NOPE-999", "--reason=x"), "NOPE-999")

	// A wave planned with tickets that cannot be set exists, empty, and the
	// error says so.
	msg := in.refused(cmdWave, "plan", lane, "--tickets=NOPE-999")
	contains(t, msg, "wave "+lane+"-W4 is planned, but its tickets were not set", "NOPE-999")
}

var runStarted = regexp.MustCompile(`^run ([0-9a-f-]{36}) started`)

func TestRunCommands(t *testing.T) {
	in := newInstance(t)
	// A cap other than the project's default takes an owner key.
	in.asOwner()
	lane := in.newLane("Runs", "--cap=1")
	in.ok(cmdLane, "start", lane)
	ticket := in.newTicket("in_progress")
	wave := lane + "-W1"
	in.ok(cmdWave, "plan", lane, "--tickets="+ticket.DisplayID)

	want(t, in.ok(cmdRun, "ls"), "No runs.\n")

	// The first run fills the lane's cap of one.
	out := in.ok(cmdRun, "start", ticket.DisplayID, "--wave="+wave, "--role=implementer", "--model=fable", "--label=the CLI", "--branch=hdn-16-cli")
	m := runStarted.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("run start printed %q", out)
	}
	first := m[1]
	want(t, out, "run "+first+" started ("+ticket.DisplayID+", implementer, fable): lane "+lane+" 1/1 agent\n")

	// The second goes over it: started all the same, with the server's warning.
	// The warning is on the run start line, which stays one line.
	out = in.ok(cmdRun, "start", "--ticket="+ticket.DisplayID, "--lane="+lane, "--role=reviewer")
	second := runStarted.FindStringSubmatch(out)[1]
	want(t, out, "run "+second+" started ("+ticket.DisplayID+", reviewer): lane "+lane+" 2/1 agent; warning: over agent cap 2/1 in lane "+lane+"\n")
	contains(t, in.ok(cmdLane, "log", lane, "--kind=cap_exceeded"), "cap_exceeded", "Run started over agent cap 2/1 in lane "+lane)

	// A run with no lane has no lane count.
	out = in.ok(cmdRun, "start", "--role=chore", "--label=tidy up", "--measured")
	loose := runStarted.FindStringSubmatch(out)[1]
	want(t, out, "run "+loose+" started (chore)\n")

	want(t, in.ok(cmdRun, "update", first, "--tokens-in=1200", "--tokens-out=300", "--dollars=0.42"),
		"run "+first+" updated ("+ticket.DisplayID+", implementer, fable), running: 1200 tokens in, 300 out, $0.42 estimated\n")

	// The list names lane, wave and ticket by display id.
	list := in.ok(cmdRun, "ls")
	if strings.Count(list, "\n") != 3 {
		t.Errorf("run ls printed %q", list)
	}
	for _, line := range strings.Split(list, "\n") {
		switch {
		case strings.HasPrefix(line, first):
			contains(t, line, "running", "implementer", "fable", ticket.DisplayID, wave, "$0.42", "the CLI")
		case strings.HasPrefix(line, second):
			// Started with the ticket and the lane: the ticket's open wave places it.
			contains(t, line, "running", "reviewer", ticket.DisplayID, wave)
		case strings.HasPrefix(line, loose):
			contains(t, line, "chore", "tidy up")
		}
	}
	if strings.Contains(list, ticket.ID) {
		t.Errorf("run ls shows the ticket's UUID: %q", list)
	}
	filtered := in.ok(cmdRun, "ls", "--wave="+wave, "--status=running", "--ticket="+ticket.DisplayID, "--lane="+lane)
	if strings.Count(filtered, "\n") != 2 || !strings.Contains(filtered, first) || !strings.Contains(filtered, second) {
		t.Errorf("run ls with every filter printed %q", filtered)
	}

	// Ending: with figures, and with the status as a flag.
	out = in.ok(cmdRun, "end", first, "succeeded", "--outcome=pull request 50", "--tokens-in=5000", "--tokens-out=900", "--dollars=1.5", "--model=fable-5", "--measured")
	// The runs took a moment: how many seconds depends on the machine.
	took := regexp.MustCompile(`after \d+s:`)
	want(t, took.ReplaceAllString(out, "after Ns:"), "run "+first+" succeeded ("+ticket.DisplayID+", implementer, fable-5) after Ns: 5000 tokens in, 900 out, $1.50 measured\n")
	out = in.ok(cmdRun, "end", second, "--status=abandoned")
	want(t, took.ReplaceAllString(out, "after Ns:"), "run "+second+" abandoned ("+ticket.DisplayID+", reviewer) after Ns: 0 tokens in, 0 out, $0.00 estimated\n")
	want(t, in.ok(cmdRun, "ls", "--status=failed"), "No runs.\n")

	// The ticket's cost followed the ended run.
	var withCost struct {
		Cost *ticketCost `json:"cost"`
	}
	in.get("/tickets/"+ticket.ID, &withCost)
	if withCost.Cost == nil || withCost.Cost.Dollars != 1.5 {
		t.Errorf("ticket cost = %+v, want $1.50", withCost.Cost)
	}

	// ac-3.
	contains(t, in.refused(cmdRun, "end", first, "failed"), "RUN_ENDED", "already ended")
	contains(t, in.refused(cmdRun, "end", loose, "finished"), "finished")
	contains(t, in.refused(cmdRun, "end", "not-a-uuid", "failed"), "NOT_FOUND", "expected a run's display id (such as HDN-R12) or UUID")
	contains(t, in.refused(cmdRun, "start", "NOPE-999"), "BAD_REQUEST", "NOPE-999")
	contains(t, in.refused(cmdRun, "start", "--role=boss"), "boss")
	contains(t, in.refused(cmdRun, "start", "--parent=not-a-uuid"), "parent_run_id")
	contains(t, in.refused(cmdRun, "update", loose, "--dollars=-1"), "dollars")
	contains(t, in.refused(cmdRun, "ls", "--lane=NOPE-L99"), "NOPE-L99")
}

func TestEventCommand(t *testing.T) {
	in := newInstance(t)
	ticket := in.newTicket("in_progress")
	id := ticket.DisplayID

	want(t, in.ok(cmdEvent, id), "No events.\n")

	// A URL with = and & in it, and a branch.
	const url = "https://example.com/pulls/41?diff=split&w=1"
	want(t, in.ok(cmdEvent, strings.ToLower(id), "pr_opened", "pr_number=41", "pr_url="+url, "branch=hdn-16-cli"),
		id+" pr_opened recorded: pr_number=41 pr_url="+url+" branch=hdn-16-cli\n")
	// The same pull request again: the server keeps the first and says so.
	again := in.ok(cmdEvent, id, "pr_opened", "pr_number=41", "pr_url=https://example.com/other")
	contains(t, again, id+" pr_opened already recorded at ", "nothing stored: pr_number=41 pr_url="+url)

	want(t, in.ok(cmdEvent, id, "ci", "result=pass", "minutes=4.5", "attempt=1", "--source=github_sync"),
		id+" ci recorded: result=pass minutes=4.5 attempt=1 pr_number=41\n")
	want(t, in.ok(cmdEvent, id, "review", "verdict=changes_requested", "fix_now=2", "follow_up=1"),
		id+" review recorded: verdict=changes_requested fix_now=2 follow_up=1 dropped=0\n")
	want(t, in.ok(cmdEvent, id, "fix_round", "round=1", "reason=two findings: a=b"),
		id+" fix_round recorded: round=1 reason=two findings: a=b pr_number=41\n")
	want(t, in.ok(cmdEvent, id, "merge_queued", "pr_number=41"), id+" merge_queued recorded: pr_number=41\n")
	want(t, in.ok(cmdEvent, id, "merge_dropped", "reason=flaky"), id+" merge_dropped recorded: reason=flaky pr_number=41\n")
	want(t, in.ok(cmdEvent, id, "flaky_test", "test=TestRunList"), id+" flaky_test recorded: test=TestRunList\n")
	// A commit sha that is all digits is a string to the server, which
	// would refuse a number here.
	want(t, in.ok(cmdEvent, id, "merged", "pr_number=41", "commit_sha=1234567", "--at=2026-01-02T03:04:05Z"),
		id+" merged recorded: pr_number=41 commit_sha=1234567\n")
	want(t, in.ok(cmdEvent, id, "deployed", "deploy_id=20261227"), id+" deployed recorded: deploy_id=20261227\n")

	// What was stored has the types the server wants.
	var events page[struct {
		Type       string         `json:"type"`
		Source     string         `json:"source"`
		OccurredAt time.Time      `json:"occurred_at"`
		Data       map[string]any `json:"data"`
	}]
	in.get("/tickets/"+id+"/events", &events)
	if len(events.Items) != 9 {
		t.Fatalf("%d events stored, want 9", len(events.Items))
	}
	byType := map[string]map[string]any{}
	for _, e := range events.Items {
		byType[e.Type] = e.Data
		if e.Type == "ci" && e.Source != "github_sync" {
			t.Errorf("ci source = %s", e.Source)
		}
		if e.Type == "merged" && clock(e.OccurredAt) != "2026-01-02T03:04:05Z" {
			t.Errorf("merged occurred_at = %s", e.OccurredAt)
		}
	}
	if got := byType["merged"]["commit_sha"]; got != "1234567" {
		t.Errorf("commit_sha stored as %#v", got)
	}
	if got := byType["merged"]["pr_number"]; got != float64(41) {
		t.Errorf("pr_number stored as %#v", got)
	}
	if got := byType["pr_opened"]["pr_url"]; got != url {
		t.Errorf("pr_url stored as %#v", got)
	}
	if got := byType["ci"]["minutes"]; got != 4.5 {
		t.Errorf("minutes stored as %#v", got)
	}

	// The list: oldest first, one line each; and one type.
	list := strings.Split(strings.TrimSpace(in.ok(cmdEvent, id)), "\n")
	if len(list) != 9 {
		t.Fatalf("event list has %d lines: %q", len(list), list)
	}
	contains(t, list[0], "2026-01-02T03:04:05Z", "merged", "coordinator", "pr_number=41 commit_sha=1234567")
	contains(t, list[1], "pr_opened", "pr_url="+url)
	only := in.ok(cmdEvent, id, "--type=ci")
	if strings.Count(only, "\n") != 1 || !strings.Contains(only, "github_sync") || !strings.Contains(only, "result=pass minutes=4.5 attempt=1") {
		t.Errorf("event --type=ci printed %q", only)
	}

	// An event tied to a run.
	runID := runStarted.FindStringSubmatch(in.ok(cmdRun, "start", id, "--role=reviewer"))[1]
	in.ok(cmdEvent, id, "review", "verdict=approved", "run_id="+runID, "--run="+runID)

	// ac-3: the server's refusal names the field.
	contains(t, in.refused(cmdEvent, id, "merge_queued", "pr_number=forty"), "BAD_REQUEST", "data.pr_number: expected an integer")
	contains(t, in.refused(cmdEvent, id, "merge_queued", "pr_number=4.5"), "data.pr_number")
	contains(t, in.refused(cmdEvent, id, "merged", "pr_number=41"), "data.commit_sha: is required")
	contains(t, in.refused(cmdEvent, id, "merged", "pr_number=41", "commit_sha=abc", "colour=red"), "data.colour: unknown field")
	contains(t, in.refused(cmdEvent, id, "launched", "pr_number=41"), "launched")
	contains(t, in.refused(cmdEvent, id, "ci", "result=maybe"), "maybe")
	contains(t, in.refused(cmdEvent, "NOPE-999", "deployed", "deploy_id=d1"), "NOT_FOUND")
	contains(t, in.refused(cmdEvent, "NOPE-999"), "NOT_FOUND")
	contains(t, in.refused(cmdEvent, id, "deployed", "deploy_id=d1", "--at=tomorrow"), "occurred_at")

	// The same run on the ticket's second pull request is its own event, and
	// a repeat of it is not (HDN-103). The first went without pr_number: the
	// server took the ticket's latest pull request.
	want(t, in.ok(cmdEvent, id, "ci", "result=pass", "minutes=4.5", "attempt=1", "pr_number=65", "--source=github_sync"),
		id+" ci recorded: result=pass minutes=4.5 attempt=1 pr_number=65\n")
	contains(t, in.ok(cmdEvent, id, "ci", "result=pass", "minutes=4.5", "attempt=1", "pr_number=65"),
		id+" ci already recorded at ", "nothing stored: result=pass minutes=4.5 attempt=1 pr_number=65")
}

func TestDecisionCommands(t *testing.T) {
	in := newInstance(t)
	ticket := in.newTicket("ready")
	lane := in.newLane("Decisions")

	want(t, in.ok(cmdDecision, "ls"), "No decisions.\n")
	want(t, in.ok(cmdDecision, "ask", "CR-4", "Keep the v1", "export format?", "--ticket="+ticket.DisplayID, "--option=keep", "--option=drop"),
		"decision CR-4 asked ("+ticket.DisplayID+"): Keep the v1 export format? [keep | drop]\n")
	want(t, in.ok(cmdDecision, "ask", "CR-5", "Ship wave 2 on Friday?", "--lane="+lane),
		"decision CR-5 asked ("+lane+"): Ship wave 2 on Friday?\n")
	// Asked with its answer: a decision already made.
	want(t, in.ok(cmdDecision, "ask", "CR-6", "Typed by schema?", "--ticket="+ticket.DisplayID, "--chosen=yes", "--by=owner", "--note=as the server checks"),
		"decision CR-6 recorded ("+ticket.DisplayID+"): Typed by schema? -> yes (by owner)\n")

	open := in.ok(cmdDecision, "ls", "--status=open")
	want(t, open,
		decisionLine(&decisionView{Key: "CR-5", Status: "open", Question: "Ship wave 2 on Friday?", LaneDisplayID: lane})+"\n"+
			decisionLine(&decisionView{Key: "CR-4", Status: "open", Question: "Keep the v1 export format?", Options: []string{"keep", "drop"}, TicketDisplayID: ticket.DisplayID})+"\n")

	want(t, in.ok(cmdDecision, "answer", "CR-4", "keep", "--by=owner", "--note=two customers still read it"),
		"decision CR-4 decided: keep (by owner)\n")
	// A second answer is refused with the first in the message, unless it supersedes.
	contains(t, in.refused(cmdDecision, "answer", "CR-4", "drop", "--by=owner"), "DECISION_ANSWERED", "keep")
	want(t, in.ok(cmdDecision, "answer", "CR-4", "drop", "--by=owner", "--supersede"),
		"decision CR-4 decided: drop (by owner), replacing the earlier answer\n")

	want(t, in.ok(cmdDecision, "ls", "--ticket="+ticket.DisplayID, "--status=decided", "--q=export"),
		decisionLine(&decisionView{Key: "CR-4", Status: "decided", Question: "Keep the v1 export format?", Options: []string{"keep", "drop"},
			TicketDisplayID: ticket.DisplayID, Chosen: "drop", DecidedBy: "owner"})+"\n")
	want(t, in.ok(cmdDecision, "ls", "--lane="+lane, "--key=CR-5"),
		decisionLine(&decisionView{Key: "CR-5", Status: "open", Question: "Ship wave 2 on Friday?", LaneDisplayID: lane})+"\n")
	contains(t, in.ok(cmdDecision, "ls", "--status=superseded"), "CR-4", "superseded", "-> keep (by owner)")

	// A decision entry in the lane log names the record.
	want(t, in.ok(cmdLane, "log", lane, "--kind=decision", "--decision=CR-5", "Waiting on the owner for CR-5"),
		"lane "+lane+" log: decision recorded\n")

	// ac-3.
	contains(t, in.refused(cmdDecision, "ask", "CR-7", "No target?"), "BAD_REQUEST")
	contains(t, in.refused(cmdDecision, "ask", "CR-4", "Again?", "--lane="+lane), "DUPLICATE_DECISION_KEY")
	contains(t, in.refused(cmdDecision, "ask", "CR-8", "Which spec?", "--spec=not-a-uuid"), "spec_id")
	contains(t, in.refused(cmdDecision, "answer", "CR-5", "yes"), "decided_by")
	contains(t, in.refused(cmdDecision, "answer", "CR-99", "yes", "--by=owner"), "NOT_FOUND")
	contains(t, in.refused(cmdDecision, "ls", "--status=maybe"), "maybe")
	contains(t, in.refused(cmdDecision, "ls", "--spec=not-a-uuid"), "spec_id")
}

// The commands work through Run, with the same HADRON_* variables as every
// other client command.
func TestLaneCommandsThroughRun(t *testing.T) {
	in := newInstance(t)
	t.Setenv("HADRON_API_URL", in.url)
	t.Setenv("HADRON_API_KEY", in.apiKey)
	t.Setenv("HADRON_PROJECT", in.slug)

	if err := Run([]string{"lane", "new", "Through Run"}); err != nil {
		t.Fatal(err)
	}
	var lanes page[laneView]
	in.get("/lanes", &lanes)
	if len(lanes.Items) != 1 || lanes.Items[0].Name != "Through Run" {
		t.Fatalf("lanes = %+v", lanes.Items)
	}
	lane := lanes.Items[0].DisplayID
	for _, args := range [][]string{
		{"hb", lane}, {"wave", "plan", lane}, {"run", "ls"}, {"decision", "ls"},
	} {
		if err := Run(args); err != nil {
			t.Errorf("hadron %q: %v", args, err)
		}
	}
	err := Run([]string{"event", "NOPE-1", "deployed", "deploy_id=d"})
	if err == nil || !strings.Contains(err.Error(), "NOT_FOUND") {
		t.Errorf("an API error through Run: %v", err)
	}
}

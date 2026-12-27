package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	a, err := parseArgs(
		[]string{"HDN-L1", "--kind=note", "--reason", "two words", "first", "--abandon", "--option=a", "--option", "b=c", "--", "--not-a-flag", "last"},
		[]string{"kind", "reason", "option"}, []string{"abandon", "empty"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"HDN-L1", "first", "--not-a-flag", "last"}; !reflect.DeepEqual(a.pos, want) {
		t.Errorf("positional = %q, want %q", a.pos, want)
	}
	if v, ok := a.value("kind"); !ok || v != "note" {
		t.Errorf("--kind = %q, %v", v, ok)
	}
	if v, _ := a.value("reason"); v != "two words" {
		t.Errorf("--reason = %q", v)
	}
	if want := []string{"a", "b=c"}; !reflect.DeepEqual(a.values["option"], want) {
		t.Errorf("--option = %q, want %q", a.values["option"], want)
	}
	if !a.bools["abandon"] || a.bools["empty"] {
		t.Errorf("bools = %v", a.bools)
	}
	if _, ok := a.value("missing"); ok {
		t.Error("a flag that was not given has a value")
	}

	a, err = parseArgs([]string{"--abandon=false", "--empty=true"}, nil, []string{"abandon", "empty"})
	if err != nil || a.bools["abandon"] || !a.bools["empty"] {
		t.Errorf("--abandon=false --empty=true: %v, %v", a, err)
	}

	for args, want := range map[string]string{
		"--nope":         "unknown flag --nope",
		"--nope=1":       "unknown flag --nope",
		"--reason":       "--reason needs a value",
		"--abandon=sure": "--abandon takes no value",
	} {
		_, err := parseArgs(strings.Fields(args), []string{"reason"}, []string{"abandon"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", args, err, want)
		}
	}
}

func TestArgSetters(t *testing.T) {
	a, _ := parseArgs([]string{"--n=12", "--f=0.25", "--s=text", "--bad=x"}, []string{"n", "f", "s", "bad", "unset"}, nil)
	body := map[string]any{}
	a.setString(body, "s", "text")
	a.setString(body, "unset", "nothing")
	if err := a.setInt(body, "n", "count"); err != nil {
		t.Fatal(err)
	}
	if err := a.setFloat(body, "f", "dollars"); err != nil {
		t.Fatal(err)
	}
	if err := a.setInt(body, "unset", "x"); err != nil {
		t.Fatal(err)
	}
	if err := a.setFloat(body, "unset", "x"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"text": "text", "count": int64(12), "dollars": 0.25}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %#v, want %#v", body, want)
	}
	if err := a.setInt(body, "bad", "x"); err == nil || !strings.Contains(err.Error(), `--bad: expected a whole number, got "x"`) {
		t.Errorf("setInt: %v", err)
	}
	if err := a.setFloat(body, "bad", "x"); err == nil || !strings.Contains(err.Error(), `--bad: expected a number, got "x"`) {
		t.Errorf("setFloat: %v", err)
	}
	if q := a.query("s", "q", "n", "page", "unset", "nothing"); q != "?page=12&q=text" {
		t.Errorf("query = %q", q)
	}
	if q := a.query("unset", "nothing"); q != "" {
		t.Errorf("empty query = %q", q)
	}
}

// ac-2: values are typed by the event type's fields, not by how they look.
func TestParseEventData(t *testing.T) {
	cases := []struct {
		name  string
		event string
		pairs []string
		want  string // the data as JSON
	}{
		{"numbers and strings by field", "pr_opened",
			[]string{"pr_number=41", "pr_url=https://example.com/pulls/41", "branch=hdn-16-cli"},
			`{"branch":"hdn-16-cli","pr_number":41,"pr_url":"https://example.com/pulls/41"}`},
		{"a commit sha that is all digits stays a string", "merged",
			[]string{"pr_number=7", "commit_sha=1234567"},
			`{"commit_sha":"1234567","pr_number":7}`},
		{"a sha that reads as a float stays a string", "merged",
			[]string{"pr_number=7", "commit_sha=12e4567"},
			`{"commit_sha":"12e4567","pr_number":7}`},
		{"only the first = separates", "pr_opened",
			[]string{"pr_number=3", "pr_url=https://example.com/pr?id=3&tab=files=all"},
			`{"pr_number":3,"pr_url":"https://example.com/pr?id=3\u0026tab=files=all"}`},
		{"a float field, from a pointer", "ci",
			[]string{"result=pass", "minutes=4.5", "attempt=2"},
			`{"attempt":2,"minutes":4.5,"result":"pass"}`},
		{"a ci run names its pull request", "ci",
			[]string{"result=pass", "minutes=7", "attempt=1", "pr_number=65"},
			`{"attempt":1,"minutes":7,"pr_number":65,"result":"pass"}`},
		{"and so does a fix round", "fix_round",
			[]string{"round=1", "pr_number=65"},
			`{"pr_number":65,"round":1}`},
		{"a whole number in a float field", "ci",
			[]string{"result=fail", "minutes=12"},
			`{"minutes":12,"result":"fail"}`},
		{"a UUID field is a string, counts are numbers", "review",
			[]string{"verdict=approved", "run_id=7f3a1c2e-0000-4000-8000-000000000001", "fix_now=0", "follow_up=2", "dropped=1"},
			`{"dropped":1,"fix_now":0,"follow_up":2,"run_id":"7f3a1c2e-0000-4000-8000-000000000001","verdict":"approved"}`},
		{"a string field that looks like a boolean or a number", "flaky_test",
			[]string{"test=true", "ticket=42"},
			`{"test":"true","ticket":"42"}`},
		{"a deploy id that is a number stays a string", "deployed",
			[]string{"deploy_id=20261227"},
			`{"deploy_id":"20261227"}`},
		{"an empty value is an empty string", "fix_round",
			[]string{"round=2", "reason="},
			`{"reason":"","round":2}`},
		{"a number that cannot be read is sent as written, for the API to refuse", "merge_queued",
			[]string{"pr_number=forty"},
			`{"pr_number":"forty"}`},
		{"a decimal in a whole-number field is sent as written", "merge_queued",
			[]string{"pr_number=4.5"},
			`{"pr_number":"4.5"}`},
		{"an unknown field is typed by its shape", "merge_dropped",
			[]string{"reason=flaky", "retries=3", "manual=true", "ratio=0.5", "note=n/a", "odd=inf"},
			`{"manual":true,"note":"n/a","odd":"inf","ratio":0.5,"reason":"flaky","retries":3}`},
		{"an unknown type is typed by shape throughout", "launched",
			[]string{"pr_number=9", "ok=false", "name=x"},
			`{"name":"x","ok":false,"pr_number":9}`},
		{"no pairs", "deployed", nil, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := parseEventData(tc.event, tc.pairs)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(data)
			if string(got) != tc.want {
				t.Errorf("data = %s\nwant   %s", got, tc.want)
			}
		})
	}

	for _, pairs := range [][]string{{"pr_number"}, {"=41"}, {"pr_number=1", "pr_number=2"}} {
		if _, err := parseEventData("merge_queued", pairs); err == nil {
			t.Errorf("%q was accepted", pairs)
		}
	}
}

// No event type has a boolean field today; one that gains one is typed too.
func TestTypeAs(t *testing.T) {
	for _, tc := range []struct {
		kind  reflect.Kind
		value string
		want  any
	}{
		{reflect.Bool, "true", true}, {reflect.Bool, "false", false}, {reflect.Bool, "yes", "yes"},
		{reflect.Int, "7", int64(7)}, {reflect.Int, "07", int64(7)}, {reflect.Int, "7.0", "7.0"},
		{reflect.Float64, "7", 7.0}, {reflect.Float64, "x", "x"},
		{reflect.String, "7", "7"}, {reflect.String, "true", "true"},
	} {
		if got := typeAs(tc.kind, tc.value); got != tc.want {
			t.Errorf("typeAs(%s, %q) = %#v, want %#v", tc.kind, tc.value, got, tc.want)
		}
	}
}

func TestEventDataLine(t *testing.T) {
	for _, tc := range []struct{ event, data, want string }{
		// The type's own field order, whatever order the JSON has.
		{"pr_opened", `{"branch":"b","pr_url":"https://example.com/p/41?a=b","pr_number":41}`, "pr_number=41 pr_url=https://example.com/p/41?a=b branch=b"},
		{"ci", `{"result":"pass","minutes":4.5,"attempt":1}`, "result=pass minutes=4.5 attempt=1"},
		// An empty optional field is left out; a zero count is not.
		{"review", `{"verdict":"approved","fix_now":0,"follow_up":2,"dropped":0,"run_id":null}`, "verdict=approved fix_now=0 follow_up=2 dropped=0"},
		{"fix_round", `{"round":1,"reason":""}`, "round=1"},
		// A large number is printed whole.
		{"merged", `{"pr_number":123456789,"commit_sha":"1234567"}`, "pr_number=123456789 commit_sha=1234567"},
		{"mystery", `{"zeta":1,"alpha":"a"}`, "alpha=a zeta=1"},
		{"deployed", `not json`, ""},
	} {
		if got := eventDataLine(tc.event, json.RawMessage(tc.data)); got != tc.want {
			t.Errorf("%s %s:\n got %q\nwant %q", tc.event, tc.data, got, tc.want)
		}
	}
}

func TestFormatting(t *testing.T) {
	for seconds, want := range map[int64]string{0: "0s", 59: "59s", 60: "1m", 725: "12m", 3600: "1h", 3659: "1h", 5400: "1h30m", 90000: "25h"} {
		if got := duration(seconds); got != want {
			t.Errorf("duration(%d) = %q, want %q", seconds, got, want)
		}
	}
	if got := refName("hdn-l3"); got != "HDN-L3" {
		t.Errorf("refName = %q", got)
	}
	const id = "7f3a1c2e-0000-4000-8000-00000000000a"
	if got := refName(id); got != id {
		t.Errorf("refName changed a UUID: %q", got)
	}
	if got := oneLine("two\n  lines\there"); got != "two lines here" {
		t.Errorf("oneLine = %q", got)
	}
	if got := splitList([]string{"HDN-1,HDN-2", " HDN-3 ", "", ","}); !reflect.DeepEqual(got, []string{"HDN-1", "HDN-2", "HDN-3"}) {
		t.Errorf("splitList = %q", got)
	}
	if got := ticketList(nil); got != "0 tickets" {
		t.Errorf("ticketList(nil) = %q", got)
	}
	if got := ticketList([]waveTicketView{{DisplayID: "HDN-1"}}); got != "1 ticket (HDN-1)" {
		t.Errorf("ticketList = %q", got)
	}
	if got := ticketList([]waveTicketView{{DisplayID: "HDN-1"}, {TicketID: "some-uuid"}}); got != "2 tickets (HDN-1, some-uuid)" {
		t.Errorf("ticketList = %q", got)
	}

	if got, want := laneLine(laneView{DisplayID: "HDN-L3", Status: "active", AgentCap: 3, Name: "Phase 2", Next: "merge\nwave 2"}),
		"HDN-L3     active    cap 3  Phase 2  | next: merge wave 2"; got != want {
		t.Errorf("laneLine:\n got %q\nwant %q", got, want)
	}
	if got, want := laneLine(laneView{DisplayID: "HDN-L12", Status: "planned", AgentCap: 2, Name: "Later"}),
		"HDN-L12    planned   cap 2  Later"; got != want {
		t.Errorf("laneLine:\n got %q\nwant %q", got, want)
	}
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.FixedZone("x", 3600))
	if got, want := laneLogLine(laneLogView{At: at, Kind: "plan_change", Message: "Moved HDN-9", Reason: "blocked"}),
		"2026-12-27T09:00:00Z  plan_change  Moved HDN-9 (reason: blocked)"; got != want {
		t.Errorf("laneLogLine:\n got %q\nwant %q", got, want)
	}

	run := &runView{ID: id, Status: "running", Role: "implementer", Model: "fable", TicketDisplayID: "HDN-12",
		LaneDisplayID: "HDN-L3", WaveDisplayID: "HDN-L3-W2", DurationSeconds: 725, Dollars: 0.5, Label: "the CLI", Estimated: true, TokensIn: 10, TokensOut: 2}
	if got, want := runLine(run), id+"  running   implementer fable      HDN-12    HDN-L3-W2      12m  $0.50  the CLI"; got != want {
		t.Errorf("runLine:\n got %q\nwant %q", got, want)
	}
	if got := run.what(); got != "(HDN-12, implementer, fable)" {
		t.Errorf("what = %q", got)
	}
	if got := run.figures(); got != "10 tokens in, 2 out, $0.50 estimated" {
		t.Errorf("figures = %q", got)
	}
	// No wave: the lane. No display id: the ticket's UUID. Nothing: dashes.
	bare := &runView{ID: id, Status: "failed", Role: "chore", LaneDisplayID: "HDN-L3", TicketID: "t-uuid"}
	if got, want := runLine(bare), id+"  failed    chore       -          t-uuid    HDN-L3          0s  $0.00"; got != want {
		t.Errorf("runLine:\n got %q\nwant %q", got, want)
	}
	if got := (&runView{Role: "other"}).what(); got != "(other)" {
		t.Errorf("what = %q", got)
	}
	if got := (&runView{}).figures(); got != "0 tokens in, 0 out, $0.00 measured" {
		t.Errorf("figures = %q", got)
	}

	open := &decisionView{Key: "CR-4", Status: "open", Question: "Keep the\nformat?", Options: []string{"keep", "drop"}, TicketDisplayID: "HDN-12"}
	if got, want := decisionLine(open), "CR-4       open       HDN-12     Keep the format? [keep | drop]"; got != want {
		t.Errorf("decisionLine:\n got %q\nwant %q", got, want)
	}
	decided := &decisionView{Key: "CR-5", Status: "decided", Question: "Ship?", Chosen: "yes", DecidedBy: "owner", LaneDisplayID: "HDN-L3"}
	if got, want := decisionLine(decided), "CR-5       decided    HDN-L3     Ship? -> yes (by owner)"; got != want {
		t.Errorf("decisionLine:\n got %q\nwant %q", got, want)
	}
	for want, d := range map[string]*decisionView{
		"t-uuid": {TicketID: "t-uuid"}, "l-uuid": {LaneID: "l-uuid"}, "spec s-uuid": {SpecID: "s-uuid"}, "": {},
	} {
		if got := d.target(); got != want {
			t.Errorf("target = %q, want %q", got, want)
		}
	}
}

func TestPrintLane(t *testing.T) {
	beat := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	printLane(&out, &laneView{
		DisplayID: "HDN-L3", Status: "active", AgentCap: 3, Coordinator: "claude-main", Name: "Phase 2",
		Goal: "Lanes recorded", Next: "merge wave 1", LastHeartbeatAt: &beat,
		Waves: []waveView{
			{DisplayID: "HDN-L3-W1", Status: "active", Name: "schema", Tickets: []waveTicketView{
				{DisplayID: "HDN-11", Status: "done", Title: "Schema", Position: 1},
				{DisplayID: "HDN-12", Status: "in_progress", Title: "REST", Position: 2},
			}},
			{DisplayID: "HDN-L3-W2", Status: "planned"},
		},
	})
	want := `lane HDN-L3 active (cap 3, coordinator claude-main): Phase 2
goal: Lanes recorded
next: merge wave 1
heartbeat: 2026-12-27T10:00:00Z
wave HDN-L3-W1 active "schema": 2 tickets
   1  HDN-11    done         Schema
   2  HDN-12    in_progress  REST
wave HDN-L3-W2 planned: 0 tickets
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	printLane(&out, &laneView{DisplayID: "HDN-L4", Status: "planned", AgentCap: 2, Name: "Empty"})
	if want := "lane HDN-L4 planned (cap 2): Empty\nno waves\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestRunStartBody(t *testing.T) {
	body, err := runStartBody([]string{"HDN-12", "--lane=HDN-L3", "--wave", "HDN-L3-W2", "--role=reviewer", "--model=fable",
		"--label=review of the CLI", "--branch=hdn-16", "--worktree=/tmp/w", "--resumed-from=r1", "--parent=r2", "--measured"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"ticket": "HDN-12", "lane": "HDN-L3", "wave": "HDN-L3-W2", "role": "reviewer", "model": "fable",
		"label": "review of the CLI", "branch": "hdn-16", "worktree": "/tmp/w", "resumed_from": "r1", "parent_run_id": "r2",
		"estimated": false,
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %#v\nwant   %#v", body, want)
	}

	// Nothing said about the figures: the server decides.
	body, err = runStartBody([]string{"--ticket=HDN-12"})
	if err != nil || !reflect.DeepEqual(body, map[string]any{"ticket": "HDN-12"}) {
		t.Errorf("body = %#v, %v", body, err)
	}
	if body, _ := runStartBody([]string{"--estimated"}); body["estimated"] != true {
		t.Errorf("--estimated: %#v", body)
	}
	for _, args := range [][]string{
		{"HDN-1", "HDN-2"}, {"HDN-1", "--ticket=HDN-2"}, {"--measured", "--estimated"}, {"--colour=red"},
	} {
		if _, err := runStartBody(args); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}

func TestDecisionAskBody(t *testing.T) {
	body, err := decisionAskBody([]string{"CR-4", "Keep", "the", "format?", "--ticket=HDN-12",
		"--option=keep, for now", "--option=drop", "--options=later,never", "--supersedes=CR-3", "--chosen=keep", "--by=owner", "--note=two customers"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"key": "CR-4", "question": "Keep the format?", "ticket_id": "HDN-12",
		"options":    []string{"keep, for now", "drop", "later", "never"},
		"supersedes": "CR-3", "chosen": "keep", "decided_by": "owner", "note": "two customers",
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %#v\nwant   %#v", body, want)
	}
	body, _ = decisionAskBody([]string{"CR-5", "Ship?", "--lane=HDN-L3"})
	if !reflect.DeepEqual(body, map[string]any{"key": "CR-5", "question": "Ship?", "lane_id": "HDN-L3"}) {
		t.Errorf("body = %#v", body)
	}
	body, _ = decisionAskBody([]string{"CR-6", "Ship?", "--spec=s-uuid"})
	if body["spec_id"] != "s-uuid" {
		t.Errorf("body = %#v", body)
	}
	for _, args := range [][]string{{"CR-4"}, {}, {"CR-4", "q", "--target=x"}} {
		if _, err := decisionAskBody(args); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}

// Every command refuses arguments it cannot use before it calls the API, and
// says how it is used.
func TestUsageErrors(t *testing.T) {
	// A client with nowhere to send: a command that got as far as a request
	// fails with "request failed", not with its usage.
	c := NewClientWithConfig("http://127.0.0.1:1", "none")
	cmds := map[string]func(*Client, string, []string, io.Writer) error{
		"lane": cmdLane, "wave": cmdWave, "run": cmdRun, "event": cmdEvent, "hb": cmdHeartbeat, "decision": cmdDecision,
	}
	for _, tc := range []struct {
		args string
		want string
	}{
		{"lane", "usage: hadron lane"},
		{"lane fly", "unknown lane command: fly"},
		{"lane new", "usage: hadron lane new"},
		{"lane new x --cap=many", "--cap: expected a whole number"},
		{"lane new x --colour=red", "unknown flag --colour"},
		{"lane ls --nope", "unknown flag --nope"},
		{"lane show", "usage: hadron lane show"},
		{"lane show a b", "usage: hadron lane show"},
		{"lane telemetry", "usage: hadron lane telemetry"},
		{"lane telemetry a b", "usage: hadron lane telemetry"},
		{"lane edit", "usage: hadron lane edit"},
		{"lane edit HDN-L1", "nothing to change"},
		{"lane edit HDN-L1 --cap=x", "--cap: expected a whole number"},
		{"lane edit HDN-L1 --nope", "unknown flag --nope"},
		{"lane start", "usage: hadron lane start"},
		{"lane start HDN-L1 --abandon", "unknown flag --abandon"},
		{"lane close", "usage: hadron lane close"},
		{"lane next HDN-L1", "usage: hadron lane next"},
		{"lane log", "usage: hadron lane log"},
		{"lane log HDN-L1 --nope", "unknown flag --nope"},
		{"wave", "usage: hadron wave"},
		{"wave fly", "unknown wave command: fly"},
		{"wave plan", "usage: hadron wave plan"},
		{"wave plan HDN-L1 --nope", "unknown flag --nope"},
		{"wave plan HDN-L1 --reason=why", "--reason goes with --tickets"},
		{"wave set", "usage: hadron wave set"},
		{"wave set HDN-L1-W1 --reason=x", "no tickets named"},
		{"wave set HDN-L1-W1 HDN-1 --empty --reason=x", "--empty and tickets together"},
		{"wave set HDN-L1-W1 --nope", "unknown flag --nope"},
		{"wave rename HDN-L1-W1", "usage: hadron wave rename"},
		{"wave start", "usage: hadron wave start"},
		{"wave merged a b", "usage: hadron wave merged"},
		{"wave close --nope", "unknown flag --nope"},
		{"wave cancel", "usage: hadron wave cancel"},
		{"run", "usage: hadron run"},
		{"run fly", "unknown run command: fly"},
		{"run start A B", "a run is on one ticket"},
		{"run end", "usage: hadron run end"},
		{"run end r1", "usage: hadron run end"},
		{"run end r1 failed --status=failed", "usage: hadron run end"},
		{"run end r1 failed --tokens-in=x", "--tokens-in: expected a whole number"},
		{"run end r1 failed --tokens-out=x", "--tokens-out: expected a whole number"},
		{"run end r1 failed --dollars=x", "--dollars: expected a number"},
		{"run end r1 failed --measured --estimated", "say one"},
		{"run end r1 failed --nope", "unknown flag --nope"},
		{"run update", "usage: hadron run update"},
		{"run update r1", "nothing to change"},
		{"run update r1 --dollars=x", "--dollars: expected a number"},
		{"run update r1 --nope", "unknown flag --nope"},
		{"run ls extra", "usage: hadron run ls"},
		{"run ls --nope", "unknown flag --nope"},
		{"event", "usage: hadron event"},
		{"event HDN-1 ci result", `"result" is not key=value`},
		{"event HDN-1 --nope", "unknown flag --nope"},
		{"hb", "usage: hadron hb"},
		{"hb a b", "usage: hadron hb"},
		{"decision", "usage: hadron decision"},
		{"decision fly", "unknown decision command: fly"},
		{"decision ask CR-1", "usage: hadron decision ask"},
		{"decision answer CR-1", "usage: hadron decision answer"},
		{"decision answer CR-1 yes --nope", "unknown flag --nope"},
		{"decision ls extra", "usage: hadron decision ls"},
		{"decision ls --nope", "unknown flag --nope"},
	} {
		words := strings.Fields(tc.args)
		var out bytes.Buffer
		err := cmds[words[0]](c, "/api/v1/projects/p", words[1:], &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("hadron %s: error %v, want %q", tc.args, err, tc.want)
		}
		if out.Len() > 0 {
			t.Errorf("hadron %s printed %q with its error", tc.args, out.String())
		}
	}
}

// Run dispatches the new command groups. Each is called with no further
// arguments, which is a usage error and makes no request.
func TestRunDispatchesLaneCommands(t *testing.T) {
	t.Setenv("HADRON_API_URL", "http://127.0.0.1:1")
	t.Setenv("HADRON_API_KEY", "none")
	t.Setenv("HADRON_PROJECT", "p")
	for _, cmd := range []string{"lane", "wave", "run", "event", "hb", "decision"} {
		err := Run([]string{cmd})
		if err == nil || !strings.Contains(err.Error(), "usage: hadron "+cmd) {
			t.Errorf("hadron %s: %v", cmd, err)
		}
	}
}

// canned answers requests from a table of "METHOD path" to a status and a
// body, for the answers the real API gives only in unusual states.
func canned(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":{"code":"INTERNAL","message":"no canned answer for `+r.Method+" "+r.URL.Path+`"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return NewClientWithConfig(srv.URL, "key")
}

// A list that has more pages says so, and an answer that cannot be read is
// an error, not a blank line.
func TestListsPagesAndUnreadableAnswers(t *testing.T) {
	c := canned(t, map[string]string{
		"GET /p/lanes": `{"data":{"items":[{"display_id":"HDN-L1","status":"active","agent_cap":2,"name":"One"}],"pagination":{"total":120,"page":2,"per_page":50,"pages":3}}}`,
		"GET /p/runs":  `{"data":"not a page"}`,
	})
	var out bytes.Buffer
	if err := cmdLane(c, "/p", []string{"ls", "--page=2"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "HDN-L1     active    cap 2  One\n(page 2 of 3; --page=3 for more)\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
	if err := cmdRun(c, "/p", []string{"ls"}, &out); err == nil || !strings.Contains(err.Error(), "read the runs") {
		t.Errorf("an unreadable answer: %v", err)
	}
}

// The run is started whatever the two reads behind "lane n/m agents" answer:
// when one fails, the line is printed without the count.
func TestRunStartWithoutLaneLoad(t *testing.T) {
	const started = `{"data":{"id":"r-1","lane_id":"l-1","lane_display_id":"HDN-L1","ticket_display_id":"HDN-12","role":"implementer","status":"running"}}`
	const lane = `{"data":{"display_id":"HDN-L1","agent_cap":2}}`
	for name, answers := range map[string]map[string]string{
		"no lane read":       {"POST /p/runs": started},
		"lane unreadable":    {"POST /p/runs": started, "GET /p/lanes/l-1": `{"data":7}`},
		"no runs read":       {"POST /p/runs": started, "GET /p/lanes/l-1": lane},
		"runs unreadable":    {"POST /p/runs": started, "GET /p/lanes/l-1": lane, "GET /p/runs": `{"data":7}`},
		"run answer is text": {"POST /p/runs": `{"data":"x"}`},
	} {
		var out bytes.Buffer
		err := cmdRun(canned(t, answers), "/p", []string{"start", "HDN-12", "--lane=HDN-L1"}, &out)
		if name == "run answer is text" {
			if err == nil {
				t.Errorf("%s: no error", name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if want := "run r-1 started (HDN-12, implementer)\n"; out.String() != want {
			t.Errorf("%s: got %q, want %q", name, out.String(), want)
		}
	}
}

package cli

import (
	"context"
	"io"
	"regexp"
	"strings"
	"testing"
)

var (
	// A command of the Lanes section ends at a ")" or a ";", or with its line.
	briefingLaneCommand = regexp.MustCompile(`(?m)hadron ((?:lane|wave|hb|run|ticket|event|decision|deploy|close) [^);\n]*)(?:[);]|$)`)
	reminderCommand     = regexp.MustCompile(`\| hadron ([a-z]+)`)
	reminderLaneWords   = regexp.MustCompile(`\(hadron ([a-z, ]+)\)`)
)

// TestBriefingCommandsRun is HDN-101, fault 7 for the CLI: every command the
// briefing's Lanes section prints runs as printed, and every command its
// reminders name is one the CLI has. Round 2 added the commands that read a
// lane's runs, a ticket, its events and its decisions. Round 3 added the
// coordinator's write calls: a milestone event, a run started and ended with
// its usage, a wave moved four ways, a deploy started and finished, and a
// ticket closed from its pull request.
func TestBriefingCommandsRun(t *testing.T) {
	in := newInstance(t)
	t.Setenv("HADRON_API_URL", in.url)
	t.Setenv("HADRON_API_KEY", in.apiKey)
	t.Setenv("HADRON_PROJECT", in.slug)

	lane := in.newLane("Briefing commands", "--coordinator=coord-1")
	in.ok(cmdLane, "start", lane)
	// Waves where the printed moves start from; a move is refused when the
	// work does not bear it out, so they hold no tickets. The first is
	// merged, so the lane says to close it, with the command filled in; the
	// second is planned, to be started, merged and deployed; the third is
	// planned, to be cancelled; and the fourth is made and merged when the
	// command that closes {wave} is reached, so the lane's line is not about
	// that one.
	first, second, third, fourth := lane+"-W1", lane+"-W2", lane+"-W3", lane+"-W4"
	for _, name := range []string{"First", "Second", "Third"} {
		in.ok(cmdWave, "plan", lane, name)
	}
	in.ok(cmdWave, "start", first)
	in.ok(cmdWave, "merged", first)
	// A ticket and a running run, for the commands that read, report on or
	// end one, and a ticket in review to close.
	ticket := in.newTicket("ready").DisplayID
	toClose := in.newTicket("in_review").DisplayID
	started := runStarted.FindStringSubmatch(in.ok(cmdRun, "start", ticket, "--lane="+lane))
	if started == nil {
		t.Fatal("run start printed no run id")
	}
	run := started[1]
	// Nobody has written to the lane for an hour, so taking over is offered.
	if _, err := testPool.Exec(context.Background(), `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '1 hour'`); err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Content string `json:"content"`
	}
	in.get("/ignite?agent=fresh-1", &doc)
	_, lanes, found := strings.Cut(doc.Content, "\n## Lanes")
	lanes, rest, _ := strings.Cut(lanes, "\n## ")
	if !found {
		t.Fatalf("the briefing has no Lanes section:\n%s", doc.Content)
	}

	var ran []string
	deploy := ""
	for _, m := range briefingLaneCommand.FindAllStringSubmatch(lanes, -1) {
		words := strings.Fields(m[1])
		name := words[0]
		if name != "hb" && name != "ticket" && name != "event" && name != "close" {
			name = strings.Join(words[:2], " ")
		}
		ran = append(ran, name)
		// The placeholders a reader fills in; "..." is sent as it is.
		fill := map[string]string{"<your id>": "fresh-1", "{id}": ticket, "{ticket}": ticket, "{run}": run, "{deploy}": deploy}
		switch name {
		case "wave start", "wave merged", "deploy start":
			fill["{wave}"] = second
		case "wave close":
			if strings.Contains(m[1], "{wave}") {
				in.ok(cmdWave, "plan", lane, "Fourth")
				in.ok(cmdWave, "start", fourth)
				in.ok(cmdWave, "merged", fourth)
			}
			fill["{wave}"] = fourth
		case "wave cancel":
			fill["{wave}"] = third
		case "close":
			fill["{ticket}"] = toClose
		}
		var pairs []string
		for from, to := range fill {
			pairs = append(pairs, from, to)
		}
		args := strings.Fields(strings.ReplaceAll(strings.NewReplacer(pairs...).Replace(m[1]), `"`, ""))
		var err error
		if name == "close" {
			// `hadron close` reads the pull request with gh, which the test
			// stands in for; everything else of the command is its own.
			err = cmdClose(in.client, in.base, args[1:], &fakePRs{pr: mergedPR(toClose)}, io.Discard)
		} else {
			err = Run(args)
		}
		if err != nil {
			t.Errorf("the briefing prints `hadron %s`, which fails: %v", m[1], err)
		}
		if name == "deploy start" {
			var deploys struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			in.get("/waves/"+second+"/deploys", &deploys)
			if len(deploys.Items) != 1 {
				t.Fatalf("`hadron %s` left %d deploys of the wave", m[1], len(deploys.Items))
			}
			deploy = deploys.Items[0].ID
		}
	}
	if got, want := strings.Join(ran, "; "), "lane edit; wave close; lane show; lane log; run ls; lane next; hb; "+
		"event; run start; run end; wave start; wave merged; wave close; wave cancel; deploy start; deploy finish; close; "+
		"ticket; event; decision ls"; got != want {
		t.Errorf("commands of the Lanes section: %s\nwant: %s\n%s", got, want, lanes)
	}
	// What the write commands left behind.
	if got := in.ticket(toClose); got.Status != "done" || got.CommitSHA != mergeSHA {
		t.Errorf("the ticket `hadron close` was run on: %+v", got)
	}
	var plan struct {
		Waves []struct {
			DisplayID string `json:"display_id"`
			Status    string `json:"status"`
		} `json:"waves"`
	}
	in.get("/lanes/"+lane, &plan)
	var statuses []string
	for _, w := range plan.Waves {
		statuses = append(statuses, w.Status)
	}
	if got := strings.Join(statuses, " "); got != "closed deployed cancelled closed" {
		t.Errorf("the waves after the printed commands: %s", got)
	}
	var runs struct {
		Items []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			TokensIn int64  `json:"tokens_in"`
		} `json:"items"`
	}
	in.get("/runs?status=succeeded", &runs)
	if len(runs.Items) != 1 || runs.Items[0].ID != run || runs.Items[0].TokensIn != 310000 {
		t.Errorf("the runs ended by the printed command: %+v", runs.Items)
	}

	_, reminders, found := strings.Cut("\n## "+rest, "\n## Workflow reminders")
	if !found {
		t.Fatalf("the briefing has no reminders:\n%s", doc.Content)
	}
	var words []string
	for _, m := range reminderCommand.FindAllStringSubmatch(reminders, -1) {
		words = append(words, m[1])
	}
	if m := reminderLaneWords.FindStringSubmatch(reminders); m != nil {
		words = append(words, strings.Split(m[1], ", ")...)
	}
	if got, want := strings.Join(words, " "), "search link claim done remember lane wave run event hb decision"; got != want {
		t.Errorf("commands of the reminders: %s\nwant: %s", got, want)
	}
	for _, word := range words {
		if err := Run([]string{word}); err != nil && strings.Contains(err.Error(), "unknown command") {
			t.Errorf("the reminders name `hadron %s`, which the CLI does not have", word)
		}
	}
}

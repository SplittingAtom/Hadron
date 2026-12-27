package cli

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

var (
	briefingLaneCommand = regexp.MustCompile(`hadron ((?:lane|wave|hb|run|ticket|event|decision) [^);]*)[);]`)
	reminderCommand     = regexp.MustCompile(`\| hadron ([a-z]+)`)
	reminderLaneWords   = regexp.MustCompile(`\(hadron ([a-z, ]+)\)`)
)

// TestBriefingCommandsRun is HDN-101, fault 7 for the CLI: every command the
// briefing's Lanes section prints runs as printed, and every command its
// reminders name is one the CLI has. Round 2 added the commands that read a
// lane's runs, a ticket, its events and its decisions, and that end a run.
func TestBriefingCommandsRun(t *testing.T) {
	in := newInstance(t)
	t.Setenv("HADRON_API_URL", in.url)
	t.Setenv("HADRON_API_KEY", in.apiKey)
	t.Setenv("HADRON_PROJECT", in.slug)

	lane := in.newLane("Briefing commands", "--coordinator=coord-1")
	in.ok(cmdLane, "start", lane)
	in.ok(cmdWave, "plan", lane, "First")
	in.ok(cmdWave, "start", lane+"-W1")
	in.ok(cmdWave, "merged", lane+"-W1")
	// A ticket and a running run, for the commands that read or end one.
	ticket := in.newTicket("ready").DisplayID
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
	for _, m := range briefingLaneCommand.FindAllStringSubmatch(lanes, -1) {
		// The placeholders a reader fills in; "..." is sent as it is.
		line := strings.NewReplacer("<your id>", "fresh-1", "{id}", ticket, "{run}", run).Replace(m[1])
		args := strings.Fields(strings.ReplaceAll(line, `"`, ""))
		name := args[0]
		if name != "hb" && name != "ticket" && name != "event" {
			name = strings.Join(args[:2], " ")
		}
		ran = append(ran, name)
		if err := Run(args); err != nil {
			t.Errorf("the briefing prints `hadron %s`, which fails: %v", m[1], err)
		}
	}
	if got, want := strings.Join(ran, "; "), "lane edit; wave close; run end; lane show; lane log; run ls; lane next; hb; ticket; event; decision ls"; got != want {
		t.Errorf("commands of the Lanes section: %s\nwant: %s\n%s", got, want, lanes)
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

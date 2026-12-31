package mcpserver

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// loggedUUID finds a UUID in a log message with what introduces it: a data
// field (", deploy_id=…"), or brackets after a name.
var loggedUUID = regexp.MustCompile(`(, )?\w+=[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}| ?\([0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\)`)

// logText is a log message as an agent reads it, without UUIDs.
func logText(message string, max int) string {
	return line(strings.ReplaceAll(loggedUUID.ReplaceAllString(message, ""), ": , ", ": "), max)
}

// logRow is one entry of a task's log.
func logRow(e *models.ExecutionLogEntry, now time.Time) string {
	kind := string(e.Kind)
	if kind == string(models.LogKindInfo) && e.EventType != "" {
		kind = e.EventType
	}
	return fmt.Sprintf("%s [%s] %s", joined(", ", age(now, e.Timestamp), saidBy(e.Metadata, "agent")), kind, logText(e.Message, 400))
}

// saidBy is who wrote a log entry, when its metadata says so under key.
func saidBy(metadata any, key string) string {
	fields, _ := metadata.(map[string]any)
	name, _ := fields[key].(string)
	return line(name, 120)
}

// laneLogRow is one entry of a lane's log.
func laneLogRow(e *models.LaneLogEntry, now time.Time) string {
	row := fmt.Sprintf("%s [%s] %s", joined(", ", age(now, e.At), saidBy(e.Metadata, "actor")), e.Kind, logText(e.Message, 300))
	if e.Reason != "" {
		row += ". Reason: " + logText(e.Reason, 200)
	}
	return row
}

// span is a duration in a few characters.
func span(seconds int64) string {
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm", seconds/60)
	case seconds < 48*3600:
		return fmt.Sprintf("%.1fh", float64(seconds)/3600)
	}
	return fmt.Sprintf("%.1fd", float64(seconds)/86400)
}

// thousands is a count of tokens in a few characters.
func thousands(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
}

func costText(tokensIn, tokensOut int64, dollars float64) string {
	parts := []string{}
	if tokensIn+tokensOut > 0 {
		parts = append(parts, thousands(tokensIn+tokensOut)+" tokens")
	}
	if dollars > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", dollars))
	}
	return strings.Join(parts, " ")
}

// runRow is one agent run in a list.
func runRow(r *models.AgentRunView) string {
	state := string(r.Status)
	if r.Overdue {
		state += " OVERDUE"
	}
	place := r.WaveDisplayID
	if place == "" {
		place = r.LaneDisplayID
	}
	cost := costText(r.TokensIn, r.TokensOut, r.Dollars)
	if cost != "" && r.Estimated {
		cost += " estimated"
	}
	row := fmt.Sprintf("%s [%s]", r.DisplayID, joined(", ", state, string(r.Role), span(r.DurationSeconds), r.TicketDisplayID, place,
		line(r.Label, 40), r.Model, cost))
	if r.Outcome != "" {
		row += " " + line(r.Outcome, 160)
	}
	return row
}

func waveTaskRef(t *models.WaveTicketRef) string {
	if t.DisplayID == "" {
		return t.TicketID.String()
	}
	return t.DisplayID
}

// waveTaskRow is one task of a wave.
func waveTaskRow(t *models.WaveTicketRef, blockers map[uuid.UUID][]string, title int) string {
	state := string(t.Status)
	if t.Stage != "" && t.Status == models.TicketStatusInProgress {
		state = string(t.Stage)
	}
	pull := ""
	if t.PullRequest != nil {
		pull = fmt.Sprintf("PR #%d", t.PullRequest.Number)
	}
	waits := ""
	if on := blockers[t.TicketID]; len(on) > 0 && !t.Status.IsClosed() {
		waits = line("blocked by "+strings.Join(on, ", "), 70)
	}
	return fmt.Sprintf("%s [%s] %s", waveTaskRef(t), joined(", ", state, pull, waits), line(t.Title, title))
}

func waveHead(w *models.WaveDetail) string {
	finished := 0
	for _, t := range w.Tickets {
		if t.Status.IsClosed() {
			finished++
		}
	}
	return fmt.Sprintf("%s [%s] %s%d/%d done", w.DisplayID, w.Status, joined("", line(w.Name, 80), " "), finished, len(w.Tickets))
}

func deployRow(d *models.Deploy, now time.Time) string {
	checks := ""
	if d.BrowserPassed+d.BrowserFailed > 0 {
		checks = fmt.Sprintf("checks %d passed %d failed", d.BrowserPassed, d.BrowserFailed)
	}
	row := fmt.Sprintf("%s [%s] %s", d.WaveDisplayID, joined(", ", string(d.Status), age(now, d.StartedAt)),
		joined(", ", d.Version, labelled("to", d.Environment), clip(d.CommitSHA, 12), checks))
	if d.Notes != "" {
		row += ". " + line(d.Notes, 200)
	}
	return row
}

// laneBriefTokens is the most a lane's brief holds: 800 tokens, less some room
// as in maxTokens.
const laneBriefTokens = 760

// laneView is a lane with what is read beside it.
type laneView struct {
	lane    *models.LaneDetail
	spec    *models.Spec
	running []models.AgentRunView
	open    []models.Decision
	// blockers is what each task waits for, and reasons why the blocked ones
	// are.
	blockers map[uuid.UUID][]string
	reasons  map[uuid.UUID]string
}

// laneSize is how much of a lane laneText writes.
type laneSize struct {
	title, text, running int
	// later writes the tasks of the waves that are not started as references.
	later bool
}

var laneSizes = []laneSize{
	{title: 90, text: 120, running: 6},
	{title: 60, text: 80, running: 5},
	{title: 60, text: 80, running: 4, later: true},
	{title: 40, text: 50, running: 2, later: true},
}

// laneText is a lane as whoever resumes it needs it: where it stands, what is
// next, its waves with the tasks of those that are open, who is working, the
// open questions and the gate. It writes as much as fits in the budget.
func laneText(v *laneView, now time.Time, budget int) string {
	text := ""
	for _, size := range laneSizes {
		text = laneTextSized(v, now, size)
		if countTokens(text) <= budget {
			return text
		}
	}
	return excerpt(text, budget-20, "read a wave by its reference")
}

func laneTextSized(v *laneView, now time.Time, size laneSize) string {
	l, running, open := v.lane, v.running, v.open
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", l.DisplayID, line(l.Name, 200))
	state := string(l.Status)
	if l.Stale {
		state += " STALE"
	}
	beat := ""
	if l.LastHeartbeatAt != nil && !l.Status.IsClosed() {
		beat = "heartbeat " + age(now, *l.LastHeartbeatAt)
	}
	specRef := ""
	if v.spec != nil {
		specRef = v.spec.DisplayID
	}
	b.WriteString(joined(", ", state, labelled("coordinator", l.Coordinator), beat,
		fmt.Sprintf("%d of %d agents", len(running), l.AgentCap), labelled("spec", specRef)) + "\n")
	if l.RequiresGate != nil {
		fmt.Fprintf(&b, "requires gate %s [%s]\n", l.RequiresGate.DisplayID, l.RequiresGate.Status)
	}
	if l.Next != "" {
		said := ""
		if l.NextUpdatedAt != nil {
			said = " (" + age(now, *l.NextUpdatedAt) + ")"
		}
		fmt.Fprintf(&b, "Next%s: %s\n", said, excerpt(l.Next, size.text, "hadron_read "+l.DisplayID+` part "log"`))
	}
	if l.Goal != "" {
		fmt.Fprintf(&b, "Goal: %s\n", excerpt(l.Goal, size.text, "hadron_read "+l.DisplayID+` part "goal"`))
	}
	for i := range l.Waves {
		w := &l.Waves[i]
		b.WriteString("\n" + waveHead(w) + "\n")
		if w.Status == models.WaveStatusClosed || w.Status == models.WaveStatusCancelled {
			continue
		}
		if size.later && w.Status == models.WaveStatusPlanned {
			b.WriteString(waveRefs(w) + "\n")
			continue
		}
		for j := range w.Tickets {
			b.WriteString(waveTaskRow(&w.Tickets[j], v.blockers, size.title) + "\n")
			if why := v.reasons[w.Tickets[j].TicketID]; why != "" {
				b.WriteString("  blocked: " + line(why, size.text) + "\n")
			}
		}
	}
	if len(running) > 0 {
		b.WriteString("\nRunning\n")
		for i := range running {
			if i == size.running {
				fmt.Fprintf(&b, "(%d more: hadron_read %s part \"runs\")\n", len(running)-i, l.DisplayID)
				break
			}
			b.WriteString(runRow(&running[i]) + "\n")
		}
	}
	if len(open) > 0 {
		b.WriteString("\nOpen decisions\n")
		for i := range open {
			fmt.Fprintf(&b, "%s [%s] %s\n", open[i].Key, decisionAbout(&open[i]), line(open[i].Question, 120))
		}
	}
	for i := range l.Gates {
		g := &l.Gates[i]
		if g.Status == models.GateStatusApproved {
			continue
		}
		fmt.Fprintf(&b, "\nGate %s [%s, %d of %d items open] %s\n", g.DisplayID, g.Status, g.OpenItems, len(g.Items), line(g.Title, 100))
	}
	return strings.TrimSpace(b.String())
}

// waveRefs is the tasks of a wave by reference, on one line.
func waveRefs(w *models.WaveDetail) string {
	refs := make([]string, len(w.Tickets))
	for i := range w.Tickets {
		refs[i] = waveTaskRef(&w.Tickets[i])
	}
	return strings.Join(refs, ", ")
}

// laneLines is a lane in a few lines: what hadron_lane answers.
func laneLines(l *models.LaneDetail) string {
	rows := []string{fmt.Sprintf("%s [%s] %s", l.DisplayID, l.Status, line(l.Name, 200))}
	for i := range l.Waves {
		w := &l.Waves[i]
		rows = append(rows, joined(": ", waveHead(w), line(waveRefs(w), 300)))
	}
	if l.Next != "" {
		rows = append(rows, "Next: "+line(l.Next, 200))
	}
	return excerpt(strings.Join(rows, "\n"), maxTokens-20, "hadron_read "+l.DisplayID)
}

// waveText is a wave with its tasks in order and its last deploys.
func waveText(w *models.WaveDetail, blockers map[uuid.UUID][]string, deploys []models.Deploy, cursor int, now time.Time) string {
	head := waveHead(w)
	for i := range deploys {
		if i == 2 {
			break
		}
		head += "\ndeploy " + deployRow(&deploys[i], now)
	}
	rows := make([]string, 0, len(w.Tickets))
	for i := range w.Tickets {
		rows = append(rows, waveTaskRow(&w.Tickets[i], blockers, 90))
	}
	return list(head, rows[min(cursor, len(rows)):], cursor, len(rows))
}

// gateText is a gate with its checklist and its user acceptance list. Items are named by their number in
// the gate.
func gateText(g *models.GateDetail, cursor int, now time.Time) string {
	when := ""
	if g.SubmittedAt != nil && g.Status == models.GateStatusSubmitted {
		when = "submitted by " + g.SubmittedBy + " " + age(now, *g.SubmittedAt)
	}
	head := fmt.Sprintf("%s [%s] %s", g.DisplayID, joined(", ", string(g.Status), when, fmt.Sprintf("%d of %d items open", g.OpenItems, len(g.Items)), tried(&g.Acceptance)), line(g.Title, 200))
	if g.DecidedBy != "" {
		head += "\nlast decision by " + g.DecidedBy + ": " + line(g.DecisionNotes, 500)
	}
	if g.Evidence != "" {
		head += "\nEvidence: " + excerpt(g.Evidence, 300, "hadron_read "+g.DisplayID+` part "evidence"`)
	}
	rows := make([]string, 0, len(g.Items))
	for i := range g.Items {
		rows = append(rows, gateItemRow(&g.Items[i], i+1))
	}
	for i := range g.Acceptance.Items {
		rows = append(rows, tryRow(&g.Acceptance.Items[i], i+1))
	}
	return list(head, rows[min(cursor, len(rows)):], cursor, len(rows))
}

func gateItemRow(item *models.GateItem, number int) string {
	row := fmt.Sprintf("%d [%s] %s", number, joined(", ", string(item.State), string(item.Kind), item.SourceTicketDisplayID), line(item.Text, 300))
	if item.WaiveNote != "" {
		row += ". Waived: " + line(item.WaiveNote, 200)
	}
	return row
}

// tried is where the user acceptance list stands, for a gate that has one.
func tried(a *models.GateAcceptance) string {
	if a.Total == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d to try passed or skipped", a.Passed+a.Skipped, a.Total)
}

// tryRow is an item people try, with what they found. Its number is what
// untry takes.
func tryRow(item *models.AcceptanceItem, number int) string {
	state, found := "not tried", item.Mark
	if found != nil {
		state = string(found.Result)
	}
	row := fmt.Sprintf("try %d [%s] %s. Expect: %s", number, joined(", ", state, item.SourceTicketDisplayID), line(item.Step, 300), line(item.Expect, 300))
	if found == nil && item.Previous != nil {
		found = item.Previous
		row += ". Last time " + string(found.Result)
	}
	if found != nil && found.Note != "" {
		row += ". Note: " + line(found.Note, 500)
	}
	return row
}

// decisionText is a decision whole, with what was answered before.
func decisionText(d *models.DecisionDetail, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s [%s] %s\n", d.Key, joined(", ", string(d.Status), decisionAbout(&d.Decision), labelled("asked by", d.AskedBy)), strings.TrimSpace(d.Question))
	for i, option := range d.Options {
		fmt.Fprintf(&b, "option %d: %s\n", i+1, option)
	}
	if d.Chosen != "" {
		when := ""
		if d.DecidedAt != nil {
			when = " (" + age(now, *d.DecidedAt) + ")"
		}
		fmt.Fprintf(&b, "Answer by %s%s: %s\n", d.DecidedBy, when, d.Chosen)
	}
	if d.Note != "" {
		fmt.Fprintf(&b, "Note: %s\n", d.Note)
	}
	for i := range d.History {
		fmt.Fprintf(&b, "before: %s -> %s\n", line(d.History[i].Question, 200), line(d.History[i].Chosen, 200))
	}
	return strings.TrimSpace(b.String())
}

// runText is one agent run.
func runText(r *models.AgentRunView) string {
	outcome := r.Outcome
	copied := *r
	copied.Outcome = ""
	return joined("\n", runRow(&copied), labelled("branch", r.Branch), labelled("worktree", r.Worktree), labelled("Outcome:", outcome))
}

// telemetryText is what a lane or the project costs and how it flows.
func telemetryText(t *models.Telemetry) string {
	var b strings.Builder
	what := "Project, last " + fmt.Sprint(t.Window.Days) + " days"
	if t.Lane != nil {
		what = t.Lane.DisplayID + " " + line(t.Lane.Name, 100)
	}
	p := t.Progress
	fmt.Fprintf(&b, "%s\n%d tasks: %d done, %d merged, %d cancelled (%.0f%% done)\n", what, p.Tickets, p.Done, p.Merged, p.Cancelled, p.PercentDone)
	fmt.Fprintf(&b, "plan: %d planned, %d added, %d removed, %d plan changes\n", t.Plan.Planned, t.Plan.Added, t.Plan.Removed, t.Plan.PlanChanges)
	var stages []string
	for _, s := range t.Stages {
		if s.P50Seconds != nil && s.P90Seconds != nil {
			stages = append(stages, fmt.Sprintf("%s %s/%s (%d)", s.Stage, span(int64(*s.P50Seconds)), span(int64(*s.P90Seconds)), s.Count))
		}
	}
	if len(stages) > 0 {
		b.WriteString("times, median/90th percentile (samples): " + strings.Join(stages, ", ") + "\n")
	}
	r := t.Rework
	fmt.Fprintf(&b, "rework: %d fix rounds on %d tasks, CI %d of %d failed, %d merge-queue drops, %d flaky tests, reviews %d (%d asked for changes)\n",
		r.FixRounds.Total, r.FixRounds.Tickets, r.CI.Failed, r.CI.Runs, r.QueueDrops.Total, r.FlakyTests.DistinctTests, r.Reviews.Total, r.Reviews.ChangesRequested)
	c := t.Cost
	cost := func(p models.CostBreakdown) string {
		return joined(" ", costText(p.Tokens, 0, p.Dollars), fmt.Sprintf("in %d runs", p.Count))
	}
	fmt.Fprintf(&b, "cost: %s\n", cost(c.Total))
	for _, split := range []struct {
		by   string
		rows []models.CostBreakdown
	}{{"wave", c.ByWave}, {"role", c.ByRole}, {"model", c.ByModel}} {
		var parts []string
		for i, row := range split.rows {
			if i == 8 {
				break
			}
			name := row.Label
			if name == "" {
				name = "none"
			}
			parts = append(parts, name+" "+cost(row))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "by %s: %s\n", split.by, strings.Join(parts, "; "))
		}
	}
	fmt.Fprintf(&b, "agents: %d running, cap %d, peak %d, %d started over the cap", t.Concurrency.Running, t.Concurrency.Cap, t.Concurrency.Peak, t.Concurrency.CapExceeded)
	if h := t.Health; h.OverdueRuns > 0 || h.StaleLanes > 0 {
		fmt.Fprintf(&b, "\nneeds attention: %d overdue runs, %d stale lanes", h.OverdueRuns, h.StaleLanes)
	}
	return b.String()
}

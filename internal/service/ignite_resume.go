package service

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// This file holds what the third fresh-session resume test (HDN-101) found
// missing from the Lanes section: what a lane's heartbeat really says, a
// sign of life for each running run, and the coordinator's write calls.

// lastWrite says what the lane's last write was, as far as the server can
// tell at read time. A lane has one timestamp, last_heartbeat_at, and every
// write to the lane sets it. Setting next stamps next_updated_at in the same
// statement, and a write that leaves a lane-log entry writes it in the same
// transaction, so either carries exactly the heartbeat's time. Anything else
// was a heartbeat call or a write that leaves no entry: a run starting,
// changing or ending, a ticket's event, a wave renamed.
func (lb *laneBriefing) lastWrite(l *models.Lane) string {
	beat := *l.LastHeartbeatAt
	if l.NextUpdatedAt != nil && l.NextUpdatedAt.Equal(beat) {
		return "it set Next"
	}
	if e, ok := lb.lastLog[l.ID]; ok && e.At.Equal(beat) {
		return fmt.Sprintf("a %s entry in the lane log", e.Kind)
	}
	return "a heartbeat call, or a run or ticket-event write"
}

// coordinatorLine says who coordinates the lane, when the lane was last
// written to and by what kind of write, and whether the session asking would
// be carrying the lane on, walking in on someone, or taking it over. The
// last write is all the server has: any write sets the heartbeat, so a
// coordinator that wrote its handoff and stopped looks the same as one that
// is still there, and the line says so instead of calling it live.
//
// Taking over is PATCH /lanes/{id} with the new coordinator. A heartbeat has
// no body and names nobody, so it never changes who coordinates.
//
// A stale lane (models.Lane.Stale: active, and not written to within the
// project's lane_stale_minutes, or never) says STALE, and what to do about
// it: whoever is not its coordinator confirms with the owner and then takes
// it over, and its own coordinator is told that any write clears it. A lane
// that is not stale has none of that wording.
func (lb *laneBriefing) coordinatorLine(l *models.Lane, now time.Time) string {
	who := "Coordinator: none named"
	if l.Coordinator != "" {
		who = "Coordinator: " + l.Coordinator
	}
	asking := "you gave no ?agent="
	if lb.agent != "" {
		asking = "you asked as " + lb.agent
	}
	mine := l.Coordinator != "" && l.Coordinator == lb.agent
	limit := int(lb.recent.Minutes())
	takeOver := fmt.Sprintf("PATCH %s/lanes/%s {\"coordinator\":\"<your id>\"} (hadron lane edit %s --coordinator=<your id>); "+
		"a heartbeat names nobody and never changes the coordinator.", lb.base, l.DisplayID, l.DisplayID)
	switch {
	case l.LastHeartbeatAt == nil && mine:
		return who + " (you), no write to the lane yet. STALE until its first write, which any write to the lane is. This lane is yours to carry on."
	case l.LastHeartbeatAt == nil:
		return fmt.Sprintf("%s, no write to the lane yet; %s. STALE: the lane is active and nobody has written to it. "+
			"Confirm with the owner, then take it over: %s", who, asking, takeOver)
	}
	wrote := fmt.Sprintf("last write to the lane %s ago (%s)", waited(now, *l.LastHeartbeatAt), lb.lastWrite(l))
	switch {
	case mine && l.Stale:
		return fmt.Sprintf("%s (you), %s. STALE: no write for over %d min, so the lane shows as stale to everyone else until its next write, which any write to it is. "+
			"This lane is yours to carry on.", who, wrote, limit)
	case mine:
		return fmt.Sprintf("%s (you), %s. This lane is yours to carry on.", who, wrote)
	case !l.Stale:
		return fmt.Sprintf("%s, %s; %s. Any write to a lane is its heartbeat, so a coordinator was here within %d min and may be gone: "+
			"confirm with the owner before writing to this lane, then take it over: %s", who, wrote, asking, limit, takeOver)
	}
	return fmt.Sprintf("%s, %s; %s. STALE: no write for over %d min (the project's lane_stale_minutes), so no coordinator counts as live. "+
		"Confirm with the owner, then take it over: %s", who, wrote, asking, limit, takeOver)
}

// overdueBy is how long a running run has run past what the project allows
// its role (run_overdue_minutes), and 0 for a run that is not overdue. It is
// models.AgentRun.IsOverdue with the amount.
func (lb *laneBriefing) overdueBy(r *models.AgentRun, now time.Time) time.Duration {
	after, set := lb.overdue[r.Role]
	if !set {
		return 0
	}
	if late := now.Sub(r.StartedAt) - after; late > 0 {
		return late
	}
	return 0
}

// overdueIn counts the overdue runs among a lane's running runs.
func (lb *laneBriefing) overdueIn(runs []repository.LaneRun, now time.Time) int {
	n := 0
	for i := range runs {
		if lb.overdueBy(&runs[i].AgentRun, now) > 0 {
			n++
		}
	}
	return n
}

// overdueLegend follows lastSignLegend when a lane has an overdue run, and
// says what to do about one.
const overdueLegend = "An OVERDUE run has run longer than the project allows its role (run_overdue_minutes): " +
	"its last sign says whether it is still at work, and one whose agent is gone is ended as abandoned (End a run, below)."

// lastSignLegend follows the count of a lane's running runs and says what
// "last sign" on each run's line is made of.
const lastSignLegend = "Last sign is the newest the server has of a run: an event carrying its id, an entry in its ticket's log since it started (anyone's), or an update of the run."

// lastSign is the newest sign of life the server has of a running run, with
// its age: "last sign 3 min ago: ci pass". The server keeps no last-activity
// time for a run, so this is read off what was written: an event that
// carries the run's id, an entry in its ticket's log since the run started,
// or an update of the run itself. An event wins a tie with the log entry
// that mirrors it.
func (lb *laneBriefing) lastSign(r repository.LaneRun, now time.Time) string {
	s := lb.signs[r.ID]
	var at *time.Time
	what := ""
	if s.LogAt != nil {
		at, what = s.LogAt, fmt.Sprintf("ticket log entry (%s)", oneLine(s.LogType, igniteTitleLength))
	}
	if s.UpdatedAt != nil && (at == nil || s.UpdatedAt.After(*at)) {
		at, what = s.UpdatedAt, "run updated"
	}
	if s.Event != nil && s.EventAt != nil && (at == nil || !s.EventAt.Before(*at)) {
		at, what = s.EventAt, describeEvent(*s.Event)
	}
	if at == nil {
		return "no sign since it started"
	}
	return fmt.Sprintf("last sign %s ago: %s", waited(now, *at), what)
}

// eventDataFields lists every milestone event type with the fields of its
// data, a required one marked *: "pr_opened pr_number* pr_url* branch; ...".
// It is read off the structs the request check uses, so it cannot name a
// field the API does not take.
var eventDataFields = func() string {
	types := make([]string, len(models.EventTypes))
	for i, eventType := range models.EventTypes {
		t := reflect.TypeOf(models.EventDataTypes[eventType])
		parts := []string{string(eventType)}
		for f := 0; f < t.NumField(); f++ {
			name, _, _ := strings.Cut(t.Field(f).Tag.Get("json"), ",")
			if strings.Contains(t.Field(f).Tag.Get("openapi"), "required") {
				name += "*"
			}
			parts = append(parts, name)
		}
		types[i] = strings.Join(parts, " ")
	}
	return strings.Join(types, "; ")
}()

// writeCalls writes the coordinator's write calls, once for the whole Lanes
// section: a line for each thing a lane's Next line asks for, with the REST
// call and its body beside the CLI command. Each call is `METHOD address
// body | hadron command`, calls on a line are parted by "; ", and whatever
// explains a line stands before its first call, so that a test can run
// every call as printed (and does: TestIgniteWriteCallsRun, and
// TestBriefingCommandsRun for the commands).
func (lb *laneBriefing) writeCalls(b *strings.Builder) {
	base := lb.base
	b.WriteString("Write calls (REST | CLI); {ticket}, {wave} and {lane} are display ids, {run} a run's id from its line, {deploy} the id a deploy's start answers with, or its wave; other values are examples:\n")
	fmt.Fprintf(b, "- Milestone event (run_id optional; types and data, * required: %s; a deploy record writes deployed itself): "+
		"POST %s/tickets/{ticket}/events {\"type\":\"merged\",\"data\":{\"pr_number\":65,\"commit_sha\":\"abc1234\"},\"run_id\":\"{run}\"} | "+
		"hadron event {ticket} merged pr_number=65 commit_sha=abc1234 --run={run}\n", eventDataFields, base)
	fmt.Fprintf(b, "- Ticket log entry (event_type is any word; what a sub-agent reports, or a note on the ticket): "+
		"POST %s/tickets/{ticket}/log {\"event_type\":\"progress\",\"message\":\"...\"} | hadron log {ticket} \"...\"\n", base)
	fmt.Fprintf(b, "- Plan (a new wave goes to the end of the lane; a wave's tickets are set all at once, in rank order, so send the ones it keeps too, and a ticket is in one open wave at a time): "+
		"POST %s/lanes/{lane}/waves {\"name\":\"...\"} | hadron wave plan {lane} \"...\"; "+
		"PUT %s/waves/{wave}/tickets {\"tickets\":[\"{ticket}\"],\"reason\":\"...\"} | hadron wave set {wave} {ticket} --reason=...\n", base, base)
	fmt.Fprintf(b, "- Start a run (it counts against the agent cap; keep the id it answers with): "+
		"POST %s/runs {\"ticket\":\"{ticket}\",\"role\":\"implementer\",\"model\":\"...\",\"label\":\"...\"} | "+
		"hadron run start {ticket} --role=implementer --model=... --label=...\n", base)
	fmt.Fprintf(b, "- End a run, over or its agent gone (succeeded, failed or abandoned; the totals come from the agent's own usage report): "+
		"POST %s/runs/{run}/end {\"status\":\"succeeded\",\"tokens_in\":310000,\"tokens_out\":21000,\"dollars\":1.42} | "+
		"hadron run end {run} succeeded --tokens-in=310000 --tokens-out=21000 --dollars=1.42\n", base)
	fmt.Fprintf(b, "- Move a wave (planned, active, merged, closed; cancelled from planned or active; a move the work does not bear out is refused, naming what is in the way), POST %s/waves/{wave}/transition with: "+
		"{\"status\":\"active\"} | hadron wave start {wave}; "+
		"{\"status\":\"merged\"} | hadron wave merged {wave}; "+
		"{\"status\":\"closed\"} | hadron wave close {wave}; "+
		"{\"status\":\"cancelled\",\"reason\":\"...\"} | hadron wave cancel {wave} --reason=...\n", base)
	fmt.Fprintf(b, "- Deploy a merged wave (a succeeded finish moves it to deployed and writes its tickets' deployed events; failed, with notes, changes only the record): "+
		"POST %s/waves/{wave}/deploys {\"environment\":\"production\",\"version\":\"...\"} | hadron deploy start {wave} --env=production --version=...; "+
		"POST %s/deploys/{deploy}/finish {\"status\":\"succeeded\"} | hadron deploy finish {deploy} succeeded\n", base, base)
	closes := "the command reads the pull request with gh, then completes the ticket with it as evidence, transitions it to done and logs the close; the REST call completes and transitions from the evidence it is sent"
	if lb.mergedMeansDone {
		closes += "; merged_means_done is on here, so a merged event has already closed its ticket"
	}
	fmt.Fprintf(b, "- Close a ticket whose pull request is merged (%s): "+
		"POST %s/tickets/bulk/close {\"tickets\":[\"{ticket}\"],\"pr_url\":\"https://example.com/pull/65\",\"commit_sha\":\"abc1234\"} | "+
		"hadron close {ticket} --pr 65\n", closes, base)
}

// igniteLaneBlocked is how many blocked tickets of the lanes' open waves the
// Blocked section lists before it points to the rest.
const igniteLaneBlocked = 12

// writeBlockedWithLanes writes the Blocked section of a project with an
// active lane: the blocked tickets of the lanes' open waves first, in the
// order of the plan, then up to igniteListLimit of the others, and a line
// that counts whatever is left out and says where to read it. Nothing is
// dropped without a word.
func (lb *laneBriefing) writeBlockedWithLanes(b *strings.Builder, blocked []repository.BlockedTicket, total int, now time.Time) {
	if len(blocked) == 0 {
		return
	}
	var inLane, outside []repository.BlockedTicket
	for _, t := range blocked {
		if lb.inOpenWave[t.ID] > 0 {
			inLane = append(inLane, t)
		} else {
			outside = append(outside, t)
		}
	}
	sort.SliceStable(inLane, func(i, j int) bool { return lb.inOpenWave[inLane[i].ID] < lb.inOpenWave[inLane[j].ID] })
	if len(inLane) > igniteLaneBlocked {
		inLane = inLane[:igniteLaneBlocked]
	}
	if len(outside) > igniteListLimit {
		outside = outside[:igniteListLimit]
	}
	b.WriteString("\n## Blocked (finish the blockers first)\n")
	for _, t := range append(inLane, outside...) {
		ref := t.DisplayID
		if ref == "" {
			ref = t.ID.String()[:8]
		}
		line := fmt.Sprintf("%s %s — blocked by %s%s", ref, t.Title, strings.Join(t.BlockerRefs, ", "), lb.mark(t.ID))
		// Blocked, and worked on all the same: the run says by whom.
		if run := lb.runMark(t.ID, true, now); run != "" {
			line += "; " + run
		}
		fmt.Fprintf(b, "- %s\n", line)
	}
	if more := total - len(inLane) - len(outside); more > 0 {
		fmt.Fprintf(b, "(and %d more blocked: GET %s/tickets?status=ready lists the ready tickets, and GET %s/tickets/{id} names a ticket's blockers in blocked_by)\n", more, lb.base, lb.base)
	}
}

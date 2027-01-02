package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// WithLanes gives the briefing its Lanes section.
func (s *IgniteService) WithLanes(lanes *repository.LaneRepo, waves *repository.WaveRepo, runs *repository.AgentRunRepo, events *repository.TicketEventRepo) *IgniteService {
	s.laneRepo, s.waveRepo, s.runRepo, s.eventRepo = lanes, waves, runs, events
	return s
}

// WithDecisions gives the briefing its Open decisions section.
func (s *IgniteService) WithDecisions(decisions *repository.DecisionRepo) *IgniteService {
	s.decisionRepo = decisions
	return s
}

// What the Lanes and Open decisions sections show at most, so that a large
// lane cannot crowd the rest of the briefing out. Each cut says how many were
// left out and where to read them.
const (
	igniteWaveTickets   = 12
	igniteLaneRuns      = 10
	igniteOpenDecisions = 10
	// The briefing is read by a model, not on a narrow terminal: a title is
	// cut only when it is very long.
	igniteTitleLength = 160
	igniteTextLength  = 300
	// A lane's goal holds its definition of done and its next line is what a
	// fresh session acts on, so each is printed whole up to this many
	// characters; a longer one is cut at the end of a sentence.
	igniteGoalLength = 2000
	// How many decisions answered since a lane's next line was set are shown.
	igniteLaneDecided = 5
	// How many ready tickets are read to split them into the lanes' and the
	// rest when a lane is active.
	igniteReadyScan = 50
)

// heartbeatRecent is how long after a lane's last heartbeat its coordinator
// still counts as live: the project's lane_stale_minutes (30 unless set). It
// is the same threshold that makes a lane stale, so a lane is either live or
// stale and never neither.
func (s *IgniteService) heartbeatRecent(project *models.Project) time.Duration {
	return project.Settings.LaneStaleAfter()
}

// gateLabel marks a ticket that is a gate: the owner's to approve.
const gateLabel = "gate"

// finished says whether a ticket needs no more work: it is done or cancelled.
func finished(status models.TicketStatus) bool {
	return status == models.TicketStatusDone || status == models.TicketStatusCancelled
}

// waveOpen says whether a wave is still part of the plan: not closed and not
// cancelled.
func waveOpen(status models.WaveStatus) bool {
	return status != models.WaveStatusClosed && status != models.WaveStatusCancelled
}

// laneBriefing is what the briefing knows about the project's active lanes.
// It is nil-safe: a project with no active lane has an empty one.
type laneBriefing struct {
	base   string // the project's address, "/api/v1/projects/<slug>"
	agent  string
	recent time.Duration
	lanes  []models.Lane
	// atGate holds the lanes whose gate is with the owner. They are shown
	// after the active ones, compactly, and do not make the briefing a
	// lane's: active() is about the active lanes alone.
	atGate []models.Lane
	// overdue is how long a run of each role may run before it is overdue:
	// the project's run_overdue_minutes.
	overdue  map[models.RunRole]time.Duration
	waves    map[uuid.UUID][]models.Wave
	tickets  map[uuid.UUID][]models.WaveTicketRef // by wave
	latest   map[uuid.UUID]models.TicketEvent     // a ticket's latest event that moves it
	deployed map[uuid.UUID]models.TicketEvent     // a ticket's latest deployed event
	// lastDeploy is the deploy record each wave started last.
	lastDeploy map[uuid.UUID]models.Deploy
	runs       map[uuid.UUID][]repository.LaneRun
	// opened is a ticket's latest pr_opened event, for its pull request, and
	// ticketRuns the running runs that name a ticket.
	opened     map[uuid.UUID]models.TicketEvent
	ticketRuns map[uuid.UUID][]repository.LaneRun
	// laneOf is the active lane of every ticket in one of its waves that is
	// not cancelled, and decided the answers recorded since a lane's next
	// line was set, newest first, by lane.
	laneOf  map[uuid.UUID]uuid.UUID
	decided map[uuid.UUID][]models.Decision
	// marks names the lane and wave of each ticket that is in a wave of an
	// active lane: its open wave, failing that the last closed one.
	marks map[uuid.UUID]string
	// inOpenWave holds the tickets that are in an open wave of an active
	// lane, each with its place in the plan: lanes in number order, their
	// waves in order, a wave's tickets in rank order, counted from 1.
	inOpenWave map[uuid.UUID]int
	// gates holds each lane's open or rejected gate, and awaiting the
	// project's submitted gates, longest wait first; see ignite_gates.go.
	gates    map[uuid.UUID]models.Gate
	awaiting []models.Gate
	// lastLog is the newest entry of each lane's log, which says what the
	// lane's last write was when the two carry the same time; signs what the
	// server last heard of each running run; and blockedBy the unfinished
	// blockers of the ready tickets that have any. See ignite_resume.go.
	lastLog   map[uuid.UUID]models.LaneLogEntry
	signs     map[uuid.UUID]repository.RunSigns
	blockedBy map[uuid.UUID][]string
	// mergedMeansDone is the project's setting: a merged event closes its
	// ticket.
	mergedMeansDone bool
}

// active says whether the project has an active lane.
func (lb *laneBriefing) active() bool { return len(lb.lanes) > 0 }

// mark is " (lane X, wave Y)" for a ticket of an active lane, "" otherwise.
func (lb *laneBriefing) mark(ticketID uuid.UUID) string {
	if m := lb.marks[ticketID]; m != "" {
		return " (" + m + ")"
	}
	return ""
}

// loadLanes reads the active lanes with everything the briefing says about
// them. It makes eleven queries however many lanes are active: lanes, their
// waves, the waves' tickets, the waves' last deploys, those tickets' latest
// events, latest deployed events and latest pr_opened events, the running
// runs and the last signs of life of those, the newest entry of each lane's
// log, and the decisions answered since the lanes' next lines were set. A
// project with no active lane costs one, and one more when it has a lane at
// its gate. The lanes at their gate come from the same read as the active
// ones; an active lane's Stale is set here, at now.
func (s *IgniteService) loadLanes(ctx context.Context, project *models.Project, agent string, now time.Time) (*laneBriefing, error) {
	lb := &laneBriefing{base: "/api/v1/projects/" + project.Slug, agent: agent, recent: s.heartbeatRecent(project),
		mergedMeansDone: project.Settings.ClosesOnMerge(), overdue: models.HealthThresholdsOf(project).RunOverdue,
		marks: map[uuid.UUID]string{}, inOpenWave: map[uuid.UUID]int{},
		ticketRuns: map[uuid.UUID][]repository.LaneRun{}, laneOf: map[uuid.UUID]uuid.UUID{}, decided: map[uuid.UUID][]models.Decision{}}
	if s.laneRepo == nil {
		return lb, nil
	}
	open, err := s.laneRepo.List(ctx, project.ID, []models.LaneStatus{models.LaneStatusActive, models.LaneStatusAtGate})
	if err != nil {
		return nil, fmt.Errorf("list active lanes: %w", err)
	}
	var laneIDs, openIDs []uuid.UUID
	for _, l := range open {
		openIDs = append(openIDs, l.ID)
		if l.Status == models.LaneStatusAtGate {
			lb.atGate = append(lb.atGate, l)
			continue
		}
		l.SetHealth(lb.recent, now)
		lb.lanes = append(lb.lanes, l)
		laneIDs = append(laneIDs, l.ID)
	}
	if len(open) == 0 {
		return lb, nil
	}
	if lb.waves, err = s.waveRepo.ListByLanes(ctx, openIDs); err != nil {
		return nil, fmt.Errorf("list waves: %w", err)
	}
	if len(lb.lanes) == 0 {
		return lb, nil
	}
	var waveIDs []uuid.UUID
	for _, l := range lb.lanes {
		for _, w := range lb.waves[l.ID] {
			waveIDs = append(waveIDs, w.ID)
		}
	}
	if lb.tickets, err = s.waveRepo.ListTicketRefs(ctx, waveIDs); err != nil {
		return nil, fmt.Errorf("list wave tickets: %w", err)
	}
	if lb.lastDeploy, err = s.lastDeploys(ctx, waveIDs); err != nil {
		return nil, fmt.Errorf("last deploys: %w", err)
	}
	var ticketIDs []uuid.UUID
	// Closed waves first, so that the open wave a ticket is in now wins.
	for _, open := range []bool{false, true} {
		for _, l := range lb.lanes {
			for _, w := range lb.waves[l.ID] {
				if waveOpen(w.Status) != open {
					continue
				}
				for _, t := range lb.tickets[w.ID] {
					lb.marks[t.TicketID] = fmt.Sprintf("lane %s, wave %s", l.DisplayID, w.DisplayID)
					if w.Status != models.WaveStatusCancelled {
						lb.laneOf[t.TicketID] = l.ID
					}
					if open {
						lb.inOpenWave[t.TicketID] = len(lb.inOpenWave) + 1
						ticketIDs = append(ticketIDs, t.TicketID)
					}
				}
			}
		}
	}
	// The latest event that moves a ticket is both its milestone and what its
	// stage is derived from.
	if lb.latest, err = s.eventRepo.LatestByTickets(ctx, ticketIDs, models.StageNeutralEventTypes...); err != nil {
		return nil, fmt.Errorf("latest ticket events: %w", err)
	}
	if lb.deployed, err = s.eventRepo.LatestOfTypeByTickets(ctx, ticketIDs, models.EventTypeDeployed); err != nil {
		return nil, fmt.Errorf("latest deployed events: %w", err)
	}
	if lb.opened, err = s.eventRepo.LatestOfTypeByTickets(ctx, ticketIDs, models.EventTypePROpened); err != nil {
		return nil, fmt.Errorf("latest pr_opened events: %w", err)
	}
	running, err := s.runRepo.ListRunningInLanes(ctx, project.ID, laneIDs)
	if err != nil {
		return nil, fmt.Errorf("list running runs: %w", err)
	}
	lb.runs = map[uuid.UUID][]repository.LaneRun{}
	runIDs := make([]uuid.UUID, len(running))
	for i, r := range running {
		runIDs[i] = r.ID
		lb.runs[*r.LaneID] = append(lb.runs[*r.LaneID], r)
		if r.TicketID != nil {
			lb.ticketRuns[*r.TicketID] = append(lb.ticketRuns[*r.TicketID], r)
		}
	}
	if lb.signs, err = s.runRepo.LastSigns(ctx, runIDs); err != nil {
		return nil, fmt.Errorf("last signs of the running runs: %w", err)
	}
	if lb.lastLog, err = s.laneRepo.LatestLogEntries(ctx, laneIDs); err != nil {
		return nil, fmt.Errorf("latest lane log entries: %w", err)
	}
	if err := s.loadDecided(ctx, project, lb); err != nil {
		return nil, err
	}
	return lb, nil
}

// loadDecided reads the decisions answered since each lane's next line was
// set that are about the lane or a ticket in one of its waves: what the
// session that wrote next did not know yet. One query for all the lanes. A
// lane whose next was never set has none.
func (s *IgniteService) loadDecided(ctx context.Context, project *models.Project, lb *laneBriefing) error {
	if s.decisionRepo == nil {
		return nil
	}
	said := map[uuid.UUID]time.Time{}
	var earliest *time.Time
	for _, l := range lb.lanes {
		if l.NextUpdatedAt == nil {
			continue
		}
		said[l.ID] = *l.NextUpdatedAt
		if earliest == nil || l.NextUpdatedAt.Before(*earliest) {
			earliest = l.NextUpdatedAt
		}
	}
	if earliest == nil {
		return nil
	}
	decided, err := s.decisionRepo.ListDecidedSince(ctx, project.ID, *earliest)
	if err != nil {
		return fmt.Errorf("list decided decisions: %w", err)
	}
	for _, d := range decided {
		var lane uuid.UUID
		switch {
		case d.LaneID != nil:
			lane = *d.LaneID
		case d.TicketID != nil:
			lane = lb.laneOf[*d.TicketID]
		}
		if since, ok := said[lane]; ok && d.UpdatedAt.After(since) {
			lb.decided[lane] = append(lb.decided[lane], d)
		}
	}
	return nil
}

// runMark says that a ticket has a running run, whose and for how long:
// "running: implementer (impl-2), 21 min", or "" when it has none. It is what
// explains a ticket that is ready, or blocked, and being worked on all the
// same. Of several runs it names the longest running and counts the rest.
//
// A run does not claim its ticket, so a ticket can be ready and have one:
// unclaimed says the ticket is such a one, and the mark then says so itself
// ("running, ticket not claimed (a run does not claim): ..."), so that the
// status beside it does not read as a contradiction.
func (lb *laneBriefing) runMark(ticketID uuid.UUID, unclaimed bool, now time.Time) string {
	runs := lb.ticketRuns[ticketID]
	if len(runs) == 0 {
		return ""
	}
	who := string(runs[0].Role)
	if runs[0].Label != "" {
		who += fmt.Sprintf(" (%s)", oneLine(runs[0].Label, igniteTitleLength))
	}
	running := "running"
	if unclaimed {
		running = "running, ticket not claimed (a run does not claim)"
	}
	mark := fmt.Sprintf("%s: %s, %s", running, who, waited(now, runs[0].StartedAt))
	if late := lb.overdueBy(&runs[0].AgentRun, now); late > 0 {
		mark += ", OVERDUE by " + span(late)
	}
	if len(runs) > 1 {
		mark += fmt.Sprintf(", and %s", counted(len(runs)-1, "more run"))
	}
	return mark
}

// atCap says whether a lane has as many running runs as its agent cap, or
// more: another run would go over it.
func (lb *laneBriefing) atCap(l *models.Lane) bool {
	return l.AgentCap > 0 && len(lb.runs[l.ID]) >= l.AgentCap
}

// pullRequest is the pull request of a ticket's latest pr_opened event:
// "PR #42 https://...", with whichever of the two the event has, or "".
func (lb *laneBriefing) pullRequest(ticketID uuid.UUID, withURL bool) string {
	e, ok := lb.opened[ticketID]
	if !ok {
		return ""
	}
	var parts []string
	if n, ok := e.Data["pr_number"].(float64); ok {
		parts = append(parts, fmt.Sprintf("#%d", int(n)))
	}
	if url, _ := e.Data["pr_url"].(string); url != "" && (withURL || len(parts) == 0) {
		parts = append(parts, oneLine(url, igniteTextLength))
	}
	if len(parts) == 0 {
		return ""
	}
	return "PR " + strings.Join(parts, " ")
}

// writeLanes writes the Lanes section: what a coordinator with no other
// context needs to pick an active lane up. For each active lane that is who
// coordinates it and whether that coordinator is live, what it is for, where
// it is (its waves, the tickets of those being worked on with their stage,
// latest milestone, deploy, pull request and run, and every unfinished ticket
// of the others), who is
// working (the running runs, each with the last sign of life the server has
// of it), what to do next and what was decided since that was said, and the
// addresses and commands to read and write it with. The section closes with
// the coordinator's write calls, once for all the lanes.
//
// It writes nothing for a project with no active lane. A ticket's stage is
// derived here, as models.DeriveStage does for a ticket read, from what
// loadLanes and the open decisions already hold.
//
// The heading counts the lanes, and flags what needs someone: the stale
// lanes and the overdue runs, when there are any. The lanes at their gate
// follow the active ones, each in a few lines (writeLaneAtGate); with no
// active lane they are the whole section, which then has no write calls,
// since such a lane takes none.
func (lb *laneBriefing) writeLanes(b *strings.Builder, open []models.Decision, now time.Time) {
	if !lb.active() && len(lb.atGate) == 0 {
		return
	}
	heading := fmt.Sprintf("%d active", len(lb.lanes))
	if n := len(lb.atGate); n > 0 {
		heading += fmt.Sprintf(", %d at the gate", n)
	}
	var flags []string
	stale, overdue := 0, 0
	for i := range lb.lanes {
		if lb.lanes[i].Stale {
			stale++
		}
		overdue += lb.overdueIn(lb.runs[lb.lanes[i].ID], now)
	}
	if stale > 0 {
		flags = append(flags, fmt.Sprintf("%d STALE", stale))
	}
	if overdue > 0 {
		flags = append(flags, counted(overdue, "run")+" OVERDUE")
	}
	if len(flags) > 0 {
		heading += "; " + strings.Join(flags, ", ")
	}
	fmt.Fprintf(b, "\n## Lanes (%s)\n", heading)
	for i := range lb.lanes {
		lb.writeLane(b, &lb.lanes[i], open, now)
	}
	for i := range lb.atGate {
		lb.writeLaneAtGate(b, &lb.atGate[i], now)
	}
	if !lb.active() {
		return
	}
	lb.writeCalls(b)
	// What the section names and does not spell out is one read away, with
	// {id} a ticket's display id.
	fmt.Fprintf(b, "Read a ticket: GET %[1]s/tickets/{id} (hadron ticket {id}); its log: GET %[1]s/tickets/{id}/log; its milestone events: GET %[1]s/tickets/{id}/events (hadron event {id}); decisions about it: GET %[1]s/decisions?ticket_id={id} (hadron decision ls --ticket={id}).\n", lb.base)
	b.WriteString("(Addresses are paths of the API; `hadron ...` is the CLI. Every call with every field: GET /api/v1/agent-api, section \"Coordinating a lane\".)\n")
}

// unfinishedIn counts the tickets of a wave that are neither done nor
// cancelled.
func unfinishedIn(refs []models.WaveTicketRef) int {
	n := 0
	for _, t := range refs {
		if !finished(t.Status) {
			n++
		}
	}
	return n
}

// doneOf counts the tickets of a wave that are done and those that are
// cancelled.
func doneOf(refs []models.WaveTicketRef) (done, cancelled int) {
	for _, t := range refs {
		switch t.Status {
		case models.TicketStatusDone:
			done++
		case models.TicketStatusCancelled:
			cancelled++
		}
	}
	return done, cancelled
}

// waveNeeds heads a wave with its status and what it is waiting for, so that
// several open waves can be told apart: a merged wave awaits its close, an
// active one with every ticket finished awaits being moved on.
func waveNeeds(w models.Wave, refs []models.WaveTicketRef) string {
	unfinished := unfinishedIn(refs)
	switch w.Status {
	case models.WaveStatusPlanned:
		return "planned, not started"
	case models.WaveStatusActive:
		if len(refs) > 0 && unfinished == 0 {
			return "active, every ticket finished: awaiting merged"
		}
	case models.WaveStatusMerged, models.WaveStatusDeployed:
		if unfinished > 0 {
			return fmt.Sprintf("%s, awaiting close (%s not done yet)", w.Status, counted(unfinished, "ticket"))
		}
		return string(w.Status) + ", awaiting close"
	}
	return string(w.Status)
}

// currentWaves picks the waves a lane shows ticket by ticket: its active waves,
// and the earliest open wave that still holds an unfinished ticket, whatever
// its status (a ticket can be in review in a wave nobody has started).
// Failing both it is the first open wave that is merged or deployed and so
// still to be closed, and failing that the first one planned. It returns none
// for a lane whose waves are all closed or cancelled, and for one without
// waves.
func currentWaves(waves []models.Wave, tickets map[uuid.UUID][]models.WaveTicketRef) []models.Wave {
	var current []models.Wave
	var toClose, planned *models.Wave
	held := false
	for i, w := range waves {
		if !waveOpen(w.Status) {
			continue
		}
		holds := unfinishedIn(tickets[w.ID]) > 0
		if w.Status == models.WaveStatusActive || (holds && !held) {
			current = append(current, w)
		}
		held = held || holds
		switch w.Status {
		case models.WaveStatusMerged, models.WaveStatusDeployed:
			if toClose == nil {
				toClose = &waves[i]
			}
		case models.WaveStatusPlanned:
			if planned == nil {
				planned = &waves[i]
			}
		}
	}
	switch {
	case len(current) > 0:
		return current
	case toClose != nil:
		return []models.Wave{*toClose}
	case planned != nil:
		return []models.Wave{*planned}
	}
	return nil
}

// stageOf is a ticket's derived stage and the event it came from.
func (lb *laneBriefing) stageOf(t models.WaveTicketRef, waiting map[uuid.UUID]bool) (models.Stage, *models.TicketEvent) {
	var event *models.TicketEvent
	if e, ok := lb.latest[t.TicketID]; ok {
		event = &e
	}
	return models.DeriveStage(t.Status, event, waiting[t.TicketID]), event
}

// isMerged says whether a ticket's work has landed, so that asking whether it
// is deployed makes sense: it is done, or its latest milestone is a merge or
// a deploy, or it has a deployed event.
func (lb *laneBriefing) isMerged(t models.WaveTicketRef) bool {
	if _, ok := lb.deployed[t.TicketID]; ok || t.Status == models.TicketStatusDone {
		return true
	}
	if e, ok := lb.latest[t.TicketID]; ok {
		return e.Type == models.EventTypeMerged || e.Type == models.EventTypeDeployed
	}
	return false
}

// deployOf is a deployed event in a few words: its deploy id and its age.
func deployOf(e models.TicketEvent, now time.Time) string {
	return fmt.Sprintf("%s, %s ago", describeEvent(e), waited(now, e.OccurredAt))
}

// waveDeploy says how much of a wave's merged work is deployed, from the
// tickets' deployed events: "" when nothing is merged yet. It counts the
// merged tickets only and says how many tickets are not merged yet, so that
// a deploy of part of the wave does not read as a deploy of all of it. The
// merged tickets with no deploy are named, up to igniteListLimit.
//
// Every wave words the count the same way: "N of M merged tickets carry a
// deployed event". For a wave that has a deploy record, which deploy and
// when is on the Last deploys line. The count is of events, and the record
// on that line is the last deploy started, so the two can be about different
// deploys: after a redeploy that failed, or while one runs, the events are
// an earlier deploy's. The wave then says which deploy its count reflects
// and what became of the last one (deployState), and the same when the last
// deploy was rolled back, whose events stay. A wave with no record says so,
// and which event came last: nobody recorded a deploy of that wave, the
// events were posted by hand or written for another wave's deploy.
func (lb *laneBriefing) waveDeploy(waveID uuid.UUID, refs []models.WaveTicketRef, now time.Time) string {
	merged, deployed, unmerged := 0, 0, 0
	var last *models.TicketEvent
	var missing []string
	for _, t := range refs {
		if !lb.isMerged(t) {
			if !finished(t.Status) {
				unmerged++
			}
			continue
		}
		merged++
		if e, ok := lb.deployed[t.TicketID]; ok {
			deployed++
			if last == nil || e.OccurredAt.After(last.OccurredAt) {
				last = &e
			}
		} else if len(missing) < igniteListLimit {
			missing = append(missing, waveTicketName(t))
		}
	}
	if merged == 0 {
		return ""
	}
	record, recorded := lb.lastDeploy[waveID]
	// One wording on every wave line, with or without a deploy record: the
	// count is of deployed events.
	verb := "carry a deployed event"
	if merged == 1 {
		verb = "carries a deployed event"
	}
	line := fmt.Sprintf("%d of %s %s", deployed, counted(merged, "merged ticket"), verb)
	var detail []string
	if deployed > 0 && deployed < merged {
		if merged-deployed > len(missing) {
			missing = append(missing, "...")
		}
		detail = append(detail, "not "+strings.Join(missing, ", "))
	}
	if last != nil && !recorded {
		detail = append(detail, "last "+deployOf(*last, now), "the wave has no deploy record")
	}
	if recorded {
		detail = append(detail, deployState(record, last, now)...)
	}
	if len(detail) > 0 {
		line += " (" + strings.Join(detail, "; ") + ")"
	}
	if unmerged > 0 {
		line += fmt.Sprintf(", %d not merged yet", unmerged)
	}
	return line
}

// deployState says, for a wave with a deploy record, which deploy its count
// of deployed tickets reflects when that is not simply the last one: nothing
// when the last deploy succeeded and the newest deployed event is its own
// (or there is none to speak of). last is the wave's newest deployed event,
// nil when no merged ticket has one. An event the server wrote for a deploy
// carries the record's id as deploy_id.
func deployState(record models.Deploy, last *models.TicketEvent, now time.Time) []string {
	ofRecord := false
	if last != nil {
		id, _ := last.Data["deploy_id"].(string)
		ofRecord = id == record.ID.String()
	}
	became := map[models.DeployStatus]string{
		models.DeployStatusRunning:    "is still running",
		models.DeployStatusSucceeded:  "succeeded",
		models.DeployStatusFailed:     "FAILED",
		models.DeployStatusRolledBack: "was ROLLED BACK",
	}[record.Status]
	switch {
	case last == nil && record.Status == models.DeployStatusSucceeded:
		return nil
	case last == nil:
		return []string{"the last deploy " + became + ": see Last deploys"}
	case ofRecord && record.Status == models.DeployStatusSucceeded:
		return nil
	case ofRecord:
		return []string{"by the last deploy, which " + became + ": see Last deploys"}
	}
	return []string{"by an earlier deploy, last " + deployOf(*last, now), "the last deploy " + became + " and is not what this counts: see Last deploys"}
}

// goalText is a lane's goal, or its next line, on one line: whole up to
// igniteGoalLength characters, and a longer one cut after the last sentence
// that fits.
func goalText(goal string) (text string, cut bool) {
	goal = strings.Join(strings.Fields(goal), " ")
	r := []rune(goal)
	if len(r) <= igniteGoalLength {
		return goal, false
	}
	head := string(r[:igniteGoalLength])
	if i := strings.LastIndexAny(head, ".!?"); i > 0 {
		return head[:i+1], true
	}
	return head, true
}

// waveTicketName is how the briefing refers to a wave's ticket.
func waveTicketName(t models.WaveTicketRef) string {
	if t.DisplayID != "" {
		return t.DisplayID
	}
	return t.TicketID.String()[:8]
}

func (lb *laneBriefing) writeLane(b *strings.Builder, l *models.Lane, open []models.Decision, now time.Time) {
	waves := lb.waves[l.ID]
	current := currentWaves(waves, lb.tickets)
	runs := lb.runs[l.ID]
	laneAddr := lb.base + "/lanes/" + l.DisplayID

	state := string(l.Status)
	if l.Stale {
		state += ", STALE"
	}
	rejected := lb.gates[l.ID].Status == models.GateStatusRejected
	if rejected {
		state += ", gate REJECTED"
	}
	fmt.Fprintf(b, "### %s %s (%s)\n", l.DisplayID, oneLine(l.Name, igniteTitleLength), state)
	b.WriteString(lb.coordinatorLine(l, now) + "\n")
	// What the owner asked for when the gate was rejected is what the lane is
	// about now, so it stands before the goal.
	if rejected {
		lb.writeLaneGate(b, l, now)
	}
	if l.Goal != "" {
		goal, cut := goalText(l.Goal)
		fmt.Fprintf(b, "Goal: %s\n", goal)
		if cut {
			fmt.Fprintf(b, "(The goal is longer than %d characters and is cut at a sentence: the whole of it is in GET %s)\n", igniteGoalLength, laneAddr)
		}
	}

	// A ticket with an open decision about it is waiting on the owner.
	waiting := map[uuid.UUID]bool{}
	for _, d := range open {
		if d.TicketID != nil {
			waiting[*d.TicketID] = true
		}
	}

	isCurrent := map[uuid.UUID]bool{}
	for _, w := range current {
		isCurrent[w.ID] = true
	}
	if len(waves) == 0 {
		b.WriteString("Waves: none planned yet.\n")
	} else {
		parts := make([]string, len(waves))
		for i, w := range waves {
			parts[i] = fmt.Sprintf("%s %s", w.DisplayID, w.Status)
			refs := lb.tickets[w.ID]
			// A closed wave says how many tickets it holds that are done:
			// work the goal may name and that is finished.
			if w.Status == models.WaveStatusClosed && len(refs) > 0 {
				done, _ := doneOf(refs)
				parts[i] += fmt.Sprintf(", %d/%d done", done, len(refs))
			}
			if waveOpen(w.Status) && len(refs) > 0 {
				// The tickets' own status, beside the wave's: a merged wave
				// can hold a ticket that is still in review.
				done, cancelled := doneOf(refs)
				parts[i] += fmt.Sprintf(", %d/%d done", done, len(refs))
				if cancelled > 0 {
					parts[i] += fmt.Sprintf(", %d cancelled", cancelled)
				}
				if deploy := lb.waveDeploy(w.ID, refs, now); deploy != "" {
					parts[i] += ", " + deploy
				}
			}
		}
		fmt.Fprintf(b, "Waves: %s\n", strings.Join(parts, "; "))
		if line := lb.deployLine(waves, now); line != "" {
			b.WriteString(line + "\n")
		}
		if len(current) == 0 {
			b.WriteString("Every wave is closed or cancelled: plan another wave, or end the lane. A lane with a gate ends by submitting the gate; one without is closed by hand, once no run or deploy is running and no decision about it is open.\n")
		}
	}
	// A wave whose tickets are all finished stays where it is until the
	// coordinator moves it: Hadron does not move waves by itself.
	for _, w := range waves {
		refs := lb.tickets[w.ID]
		if !waveOpen(w.Status) || unfinishedIn(refs) > 0 {
			continue
		}
		waveAddr := lb.base + "/waves/" + w.DisplayID + "/transition"
		switch w.Status {
		case models.WaveStatusActive:
			if len(refs) > 0 {
				fmt.Fprintf(b, "%s is active with every ticket finished: the coordinator moves it on (POST %s {\"status\":\"merged\"}; hadron wave merged %s).\n",
					w.DisplayID, waveAddr, w.DisplayID)
			}
		case models.WaveStatusMerged, models.WaveStatusDeployed:
			fmt.Fprintf(b, "%s is %s with nothing unfinished and still open: the coordinator closes it once its deploy is checked and finished (POST %s {\"status\":\"closed\"}; hadron wave close %s).\n",
				w.DisplayID, w.Status, waveAddr, w.DisplayID)
		}
	}

	for _, w := range current {
		refs := lb.tickets[w.ID]
		name := ""
		if w.Name != "" {
			name = fmt.Sprintf(" %q", oneLine(w.Name, igniteTitleLength))
		}
		fmt.Fprintf(b, "Wave %s%s, %s. %s, in order:\n", w.DisplayID, name, waveNeeds(w, refs), counted(len(refs), "ticket"))
		for i, t := range refs {
			if i == igniteWaveTickets {
				fmt.Fprintf(b, "(%d more: GET %s)\n", len(refs)-i, laneAddr)
				break
			}
			// Status and stage share words (in_review is both), so each is
			// labelled.
			state := "status " + string(t.Status)
			milestone := "no milestone yet"
			stage, event := lb.stageOf(t, waiting)
			if event != nil {
				milestone = fmt.Sprintf("%s, %s ago", describeEvent(*event), waited(now, event.OccurredAt))
			}
			if stage != "" {
				state += ", stage " + string(stage)
			}
			// Whether merged work is deployed, from its deployed events: the
			// milestone already says so when the deploy is the latest event.
			if lb.isMerged(t) {
				if d, ok := lb.deployed[t.TicketID]; !ok {
					milestone += "; not deployed"
				} else if event == nil || event.ID != d.ID {
					milestone += "; " + deployOf(d, now)
				}
			}
			// A ticket whose work is merged, or is in review, names its newest
			// pull request by number, unless its milestone already does: the
			// number is what `hadron close --pr` and a merged event take.
			if lb.isMerged(t) || (finished(t.Status) && t.Status != models.TicketStatusCancelled) {
				if pr := lb.pullRequest(t.TicketID, false); pr != "" && !strings.Contains(milestone, strings.TrimPrefix(pr, "PR ")) {
					milestone += "; " + pr
				}
			}
			// What is in hand for a ticket still open: its pull request, and
			// a running run, which a ticket nobody claimed can have.
			if !finished(t.Status) {
				if pr := lb.pullRequest(t.TicketID, true); pr != "" && !lb.isMerged(t) {
					milestone += "; " + pr
				}
				if run := lb.runMark(t.TicketID, unclaimed(t.Status), now); run != "" {
					milestone += "; " + run
				}
				if blockers := lb.blockedBy[t.TicketID]; len(blockers) > 0 {
					milestone += "; blocked by " + strings.Join(blockers, ", ")
				}
			}
			fmt.Fprintf(b, "- %s [%s] %s: %s\n", waveTicketName(t), state, oneLine(t.Title, igniteTitleLength), milestone)
		}
	}

	// Every unfinished ticket of the lane is somewhere in the section: those
	// of the other open waves, and those a closed or cancelled wave left
	// behind that no open wave has taken.
	var others []string
	for _, w := range waves {
		if isCurrent[w.ID] {
			continue
		}
		var names []string
		more := 0
		for _, t := range lb.tickets[w.ID] {
			if finished(t.Status) || (!waveOpen(w.Status) && lb.inOpenWave[t.TicketID] > 0) {
				continue
			}
			if len(names) == igniteWaveTickets {
				more++
				continue
			}
			state := string(t.Status)
			if blockers := lb.blockedBy[t.TicketID]; len(blockers) > 0 {
				state += ", blocked by " + strings.Join(blockers, ", ")
			}
			names = append(names, fmt.Sprintf("%s [%s]", waveTicketName(t), state))
		}
		if len(names) == 0 {
			continue
		}
		line := fmt.Sprintf("- %s (%s): %s", w.DisplayID, w.Status, strings.Join(names, ", "))
		if more > 0 {
			line += fmt.Sprintf(" (%d more: GET %s)", more, laneAddr)
		}
		others = append(others, line)
	}
	if len(others) > 0 {
		fmt.Fprintf(b, "Unfinished in other waves:\n%s\n", strings.Join(others, "\n"))
	}

	switch late := lb.overdueIn(runs, now); {
	case len(runs) == 0:
		fmt.Fprintf(b, "Running: no runs (agent cap %d)\n", l.AgentCap)
	case late == 0:
		fmt.Fprintf(b, "Running: %s (agent cap %d). %s\n", counted(len(runs), "run"), l.AgentCap, lastSignLegend)
	default:
		fmt.Fprintf(b, "Running: %s, %d OVERDUE (agent cap %d). %s %s\n", counted(len(runs), "run"), late, l.AgentCap, lastSignLegend, overdueLegend)
	}
	for i, r := range runs {
		if i == igniteLaneRuns {
			fmt.Fprintf(b, "(%d more: GET %s/runs?status=running&lane=%s)\n", len(runs)-i, lb.base, l.DisplayID)
			break
		}
		model := r.Model
		if model == "" {
			model = "model not recorded"
		}
		ticket := "no ticket"
		switch {
		case r.TicketDisplayID != "":
			ticket = r.TicketDisplayID
		case r.TicketID != nil:
			ticket = r.TicketID.String()[:8]
		}
		line := fmt.Sprintf("%s, %s, %s, running %s", r.Role, model, ticket, waited(now, r.StartedAt))
		if r.Label != "" {
			line += fmt.Sprintf(" (%s)", oneLine(r.Label, igniteTitleLength))
		}
		if r.TicketID != nil {
			if pr := lb.pullRequest(*r.TicketID, false); pr != "" {
				line += ", " + pr
			}
		}
		// How long, how late, and when it was last heard of: one thought.
		if late := lb.overdueBy(&r.AgentRun, now); late > 0 {
			line += fmt.Sprintf(", OVERDUE by %s (a run of role %s is due within %s)", span(late), r.Role, span(lb.overdue[r.Role]))
		}
		fmt.Fprintf(b, "- %s, %s, run %s\n", line, lb.lastSign(r, now), r.ID)
	}

	if l.Next == "" {
		b.WriteString("Next: not set\n")
	} else {
		said := ""
		if l.NextUpdatedAt != nil {
			said = fmt.Sprintf(" (said %s ago)", waited(now, *l.NextUpdatedAt))
		}
		next, cut := goalText(l.Next)
		fmt.Fprintf(b, "Next: %s%s\n", next, said)
		if cut {
			fmt.Fprintf(b, "(Next is longer than %d characters and is cut at a sentence: the whole of it is in GET %s)\n", igniteGoalLength, laneAddr)
		}
	}
	// What was decided after next was written: its author did not know it.
	if decided := lb.decided[l.ID]; len(decided) > 0 {
		fmt.Fprintf(b, "Decided since `Next:` was said (%d, newest first):\n", len(decided))
		for i, d := range decided {
			if i == igniteLaneDecided {
				fmt.Fprintf(b, "(%d more: GET %s/decisions?status=decided)\n", len(decided)-i, lb.base)
				break
			}
			fmt.Fprintf(b, "- %s (%s): %q, by %s, recorded %s ago\n", d.Key, decisionTarget(&d), oneLine(d.Chosen, igniteTextLength), d.DecidedBy, waited(now, d.UpdatedAt))
		}
	}

	var keys []string
	for _, d := range open {
		if d.LaneID != nil && *d.LaneID == l.ID {
			keys = append(keys, d.Key)
		}
	}
	if len(keys) > 0 {
		fmt.Fprintf(b, "Waiting on open decisions: %s (below)\n", strings.Join(keys, ", "))
	}
	if !rejected {
		lb.writeLaneGate(b, l, now)
	}

	fmt.Fprintf(b, "Read the plan: GET %[1]s (hadron lane show %[2]s). Its history: GET %[1]s/log (hadron lane log %[2]s). Its running runs: GET %[3]s/runs?lane=%[2]s&status=running (hadron run ls --lane=%[2]s --status=running).\n",
		laneAddr, l.DisplayID, lb.base)
	fmt.Fprintf(b, "Say what comes next: POST %s/next {\"next\":\"...\"} (hadron lane next %s \"...\"). While waiting: POST %s/heartbeat (hadron hb %s).\n",
		laneAddr, l.DisplayID, laneAddr, l.DisplayID)
}

// writeOpenDecisions writes the project's open questions, oldest first: the
// key, what it is about, the question, the options and how long it has
// waited. It writes nothing when there are none.
func writeOpenDecisions(b *strings.Builder, base string, open []models.Decision, now time.Time) {
	if len(open) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Open decisions (%d, waiting for an answer)\n", len(open))
	for i, d := range open {
		if i == igniteOpenDecisions {
			fmt.Fprintf(b, "(%d more: GET %s/decisions?status=open)\n", len(open)-i, base)
			break
		}
		line := fmt.Sprintf("%s (%s): %s", d.Key, decisionTarget(&d), oneLine(d.Question, igniteTextLength))
		if len(d.Options) > 0 {
			line += fmt.Sprintf(" Options: %s.", oneLine(strings.Join(d.Options, " | "), igniteTextLength))
		}
		fmt.Fprintf(b, "- %s Asked by %s, waiting %s.\n", line, d.AskedBy, waited(now, d.CreatedAt))
	}
	fmt.Fprintf(b, "(An open question is not decided: do not act on a guess. Record the owner's answer with POST %s/decisions/<key>/answer or hadron decision answer <key> \"chosen\" --by=WHO.)\n", base)
}

// decisionTarget names what a decision is about.
func decisionTarget(d *models.Decision) string {
	switch {
	case d.TicketDisplayID != "":
		return "ticket " + d.TicketDisplayID
	case d.TicketID != nil:
		return "ticket " + d.TicketID.String()[:8]
	case d.LaneDisplayID != "":
		return "lane " + d.LaneDisplayID
	case d.SpecTitle != "":
		return fmt.Sprintf("spec %q", oneLine(d.SpecTitle, igniteTitleLength))
	case d.SpecDisplayID != "":
		return "spec " + d.SpecDisplayID
	case d.BenchmarkDisplayID != "":
		return "benchmark " + d.BenchmarkDisplayID
	}
	return "no target"
}

// describeEvent is a milestone event in a few words: its type and the one
// datum that says how it went.
func describeEvent(e models.TicketEvent) string {
	text := func(key string) string {
		s, _ := e.Data[key].(string)
		return s
	}
	number := func(key string) (int, bool) {
		n, ok := e.Data[key].(float64)
		return int(n), ok
	}
	detail := ""
	switch e.Type {
	case models.EventTypePROpened, models.EventTypeMergeQueued, models.EventTypeMerged:
		if n, ok := number("pr_number"); ok {
			detail = fmt.Sprintf("#%d", n)
		}
	case models.EventTypeCI:
		detail = text("result")
	case models.EventTypeReview:
		detail = text("verdict")
	case models.EventTypeFixRound:
		if n, ok := number("round"); ok {
			detail = fmt.Sprintf("%d", n)
		}
	case models.EventTypeMergeDropped:
		detail = text("reason")
	case models.EventTypeDeployed:
		// An event the server wrote for a deploy record has the record's
		// UUID as deploy_id, and says what went where: that reads better.
		version, environment := text("version"), text("environment")
		switch {
		case version != "" && environment != "":
			detail = version + " to " + environment
		case environment != "":
			detail = "to " + environment
		case version != "":
			detail = version
		default:
			detail = text("deploy_id")
		}
	}
	if detail == "" {
		return string(e.Type)
	}
	return string(e.Type) + " " + oneLine(detail, igniteTitleLength)
}

// counted is a count with what it counts: "1 run", "3 runs", "0 tickets".
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// minutesSince is the whole minutes from then to now, never negative.
func minutesSince(now, then time.Time) int {
	if d := now.Sub(then); d > 0 {
		return int(d.Minutes())
	}
	return 0
}

// waited says how long something has been waiting.
func waited(now, then time.Time) string {
	d := now.Sub(then)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", minutesSince(now, then))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// oneLine is s on one line, cut to n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// unclaimed says whether a ticket in this status has not been claimed: it is
// still in the backlog or ready.
func unclaimed(status models.TicketStatus) bool {
	return status == models.TicketStatusBacklog || status == models.TicketStatusReady
}

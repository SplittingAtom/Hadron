package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type readArgs struct {
	Ref    string `json:"ref" openapi:"required" doc:"HDN-12, HDN-S3, HDN-L1, HDN-B1, decision key"`
	Part   string `json:"part" doc:"log, runs, evidence, lane telemetry, spec section number"`
	Cursor string `json:"cursor"`
}

// read answers one record, or one part of it.
func (t *tools) read(ctx context.Context, c *caller, a readArgs) (string, error) {
	cursor, err := parseCursor(a.Cursor)
	if err != nil {
		return "", err
	}
	found, err := t.Lookup.Find(ctx, c.project, a.Ref)
	if err != nil {
		return "", err
	}
	r := reading{tools: t, c: c, part: strings.ToLower(strings.TrimSpace(a.Part)), cursor: cursor, now: time.Now()}
	switch {
	case found.TicketID != nil:
		brief, err := t.Work.Brief(ctx, c.project.ID, *found.TicketID)
		if err != nil {
			return "", err
		}
		return r.task(ctx, brief)
	case found.Spec != nil:
		return r.spec(found.Spec, a.Part)
	case found.Lane != nil:
		return r.lane(ctx, found.Lane)
	case found.Wave != nil:
		return r.wave(ctx, found.Wave)
	case found.Gate != nil:
		return r.gate(ctx, found.Gate)
	case found.Run != nil:
		found.Run.SetHealth(c.project.Settings, r.now)
		return r.whole("run", runText(found.Run))
	case found.Benchmark != nil:
		history, err := t.Benchmarks.History(ctx, c.project, found.Benchmark.DisplayID, "", benchmarkRows)
		if err != nil {
			return "", err
		}
		return r.whole("benchmark", benchmarkText(found.Benchmark, history))
	case found.Note != nil:
		return r.whole("note", noteText(found.Note))
	}
	return r.whole("decision", decisionText(found.Decision, r.now))
}

// reading is one hadron_read call.
type reading struct {
	*tools
	c      *caller
	part   string
	cursor int
	now    time.Time
}

// whole answers a record that has no parts.
func (r *reading) whole(kind, text string) (string, error) {
	if r.part != "" {
		return "", fmt.Errorf("part: a %s has no parts; leave part out", kind)
	}
	return pages("", text, r.cursor)
}

func (r *reading) noPart(kind string, parts ...string) error {
	return fmt.Errorf("part: a %s has no part %q; it has %s", kind, clip(r.part, 40), strings.Join(parts, ", "))
}

// text answers a long text under its record's reference.
func (r *reading) text(ref, name, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return fmt.Sprintf("%s has no %s.", ref, name), nil
	}
	return pages(ref+" "+name, text, r.cursor)
}

// rows answers a page of a list that is read from the database a page at a
// time, from the cursor on.
func rows[T any](cursor int, head string, fetch func(models.PaginationParams) ([]T, int, error), row func(*T) string) (string, error) {
	items, total, err := window(cursor, fetch)
	if err != nil {
		return "", err
	}
	if total == 0 {
		return head + ": none.", nil
	}
	out := make([]string, len(items))
	for i := range items {
		out[i] = row(&items[i])
	}
	return list(fmt.Sprintf("%s (%d)", head, total), out, cursor, total), nil
}

// window reads the pageRows items from offset on out of a list that is read
// in numbered pages.
func window[T any](offset int, fetch func(models.PaginationParams) ([]T, int, error)) ([]T, int, error) {
	page, skip := offset/pageRows+1, offset%pageRows
	items, total, err := fetch(models.PaginationParams{Page: page, PerPage: pageRows})
	if err != nil {
		return nil, 0, err
	}
	items = items[min(skip, len(items)):]
	if skip > 0 && page*pageRows < total {
		next, _, err := fetch(models.PaginationParams{Page: page + 1, PerPage: pageRows})
		if err != nil {
			return nil, 0, err
		}
		items = append(items, next[:min(skip, len(next))]...)
	}
	return items, total, nil
}

func (r *reading) runs(ctx context.Context, ref string, filter service.RunFilter) (string, error) {
	return rows(r.cursor, ref+" runs, newest first", func(p models.PaginationParams) ([]models.AgentRunView, int, error) {
		return r.Runs.List(ctx, r.c.project, filter, p)
	}, func(run *models.AgentRunView) string {
		run.SetHealth(r.c.project.Settings, r.now)
		return runRow(run)
	})
}

func (r *reading) task(ctx context.Context, brief *service.WorkingBrief) (string, error) {
	t := brief.Ticket
	ref := taskRef(t)
	switch r.part {
	case "":
		return workingBrief(brief), nil
	case "description":
		return r.text(ref, "description", t.Description)
	case "criteria":
		return r.text(ref, "criteria", criteriaInFull(t))
	case "notes":
		return r.text(ref, "notes", t.AgentNotes)
	case "evidence":
		return r.text(ref, "evidence", joined("\n", t.CompletionSummary, labelled("Verified:", t.Verification),
			labelled("branch", t.Branch), labelled("PR", t.PullRequestURL), labelled("commit", t.CommitSHA), strings.Join(t.Evidence, "\n")))
	case "log":
		return rows(r.cursor, ref+" log, newest first", func(p models.PaginationParams) ([]models.ExecutionLogEntry, int, error) {
			return r.Tickets.GetLog(ctx, t.ID, nil, p)
		}, func(e *models.ExecutionLogEntry) string { return logRow(e, r.now) })
	case "runs":
		return r.runs(ctx, ref, service.RunFilter{Ticket: t.ID.String()})
	}
	return "", r.noPart("task", "description", "criteria", "notes", "evidence", "log", "runs")
}

func (r *reading) spec(s *models.Spec, part string) (string, error) {
	if r.part == "" {
		return specOverview(s, r.cursor), nil
	}
	sec, err := findSection(sectionsOf(s), part)
	if err != nil {
		return "", err
	}
	return pages(fmt.Sprintf("%s section %d", s.DisplayID, sec.number), sec.text, r.cursor)
}

func (r *reading) lane(ctx context.Context, l *models.Lane) (string, error) {
	switch r.part {
	case "":
		return r.laneBrief(ctx, r.c, l, r.now, maxTokens)
	case "goal":
		return r.text(l.DisplayID, "goal", l.Goal)
	case "log":
		return rows(r.cursor, l.DisplayID+" log, newest first", func(p models.PaginationParams) ([]models.LaneLogEntry, int, error) {
			return r.Lanes.ListLog(ctx, l, nil, p)
		}, func(e *models.LaneLogEntry) string { return laneLogRow(e, r.now) })
	case "runs":
		return r.runs(ctx, l.DisplayID, service.RunFilter{Lane: l.DisplayID})
	case "deploys":
		return rows(r.cursor, l.DisplayID+" deploys, newest first", func(p models.PaginationParams) ([]models.Deploy, int, error) {
			deploys, err := r.Deploys.ListByLane(ctx, l, nil)
			from := min(p.Offset(), len(deploys))
			return deploys[from:min(from+p.PerPage, len(deploys))], len(deploys), err
		}, func(d *models.Deploy) string { return deployRow(d, r.now) })
	case "telemetry":
		telemetry, err := r.Telemetry.ForLane(ctx, r.c.project, l)
		if err != nil {
			return "", err
		}
		return telemetryText(telemetry), nil
	}
	return "", r.noPart("lane", "goal", "log", "runs", "deploys", "telemetry")
}

// laneBrief is what whoever resumes a lane needs, in at most budget tokens.
func (t *tools) laneBrief(ctx context.Context, c *caller, l *models.Lane, now time.Time, budget int) (string, error) {
	detail, err := t.Lanes.LaneDetail(ctx, l)
	if err != nil {
		return "", err
	}
	detail.SetHealth(c.project.Settings.LaneStaleAfter(), now)
	running, _, err := t.Runs.List(ctx, c.project, service.RunFilter{Lane: l.DisplayID, Status: models.RunStatusRunning},
		models.PaginationParams{Page: 1, PerPage: 100})
	if err != nil {
		return "", err
	}
	for i := range running {
		running[i].SetHealth(c.project.Settings, now)
	}
	open, err := t.Decisions.OpenInLane(ctx, detail)
	if err != nil {
		return "", err
	}
	var spec *models.Spec
	if l.SpecID != nil {
		if spec, err = t.Specs.GetByID(ctx, c.project.ID, *l.SpecID); err != nil {
			return "", err
		}
	}
	blockers, err := t.waveBlockers(ctx, detail.Waves)
	if err != nil {
		return "", err
	}
	reasons, err := t.blockedReasons(ctx, detail.Waves)
	if err != nil {
		return "", err
	}
	return laneText(&laneView{lane: detail, spec: spec, running: running, open: open, blockers: blockers, reasons: reasons}, now, budget), nil
}

// blockedReasons is why each blocked task of the open waves is, as
// hadron_report logged it.
func (t *tools) blockedReasons(ctx context.Context, waves []models.WaveDetail) (map[uuid.UUID]string, error) {
	reasons := map[uuid.UUID]string{}
	for _, w := range waves {
		if w.Status.IsClosed() {
			continue
		}
		for _, ref := range w.Tickets {
			if ref.Status != models.TicketStatusBlocked {
				continue
			}
			entries, _, err := t.Tickets.GetLog(ctx, ref.TicketID, []models.LogKind{models.LogKindWarning}, models.PaginationParams{Page: 1, PerPage: 10})
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if why, is := strings.CutPrefix(e.Message, "Blocked: "); is {
					reasons[ref.TicketID] = why
					break
				}
			}
		}
	}
	return reasons, nil
}

// waveBlockers is what each task of the waves waits for.
func (t *tools) waveBlockers(ctx context.Context, waves []models.WaveDetail) (map[uuid.UUID][]string, error) {
	var tasks []models.Ticket
	for _, w := range waves {
		for _, ref := range w.Tickets {
			tasks = append(tasks, models.Ticket{ID: ref.TicketID})
		}
	}
	return t.Tickets.OpenBlockers(ctx, tasks)
}

func (r *reading) wave(ctx context.Context, w *models.Wave) (string, error) {
	if r.part != "" {
		return "", fmt.Errorf("part: a wave has no parts; leave part out")
	}
	detail, err := r.Lanes.WaveDetailWithStages(ctx, r.c.project.ID, w)
	if err != nil {
		return "", err
	}
	deploys, err := r.Deploys.ListByWave(ctx, w, nil)
	if err != nil {
		return "", err
	}
	blockers, err := r.waveBlockers(ctx, []models.WaveDetail{*detail})
	if err != nil {
		return "", err
	}
	return waveText(detail, blockers, deploys, r.cursor, r.now), nil
}

func (r *reading) gate(ctx context.Context, g *models.Gate) (string, error) {
	switch r.part {
	case "":
		detail, err := r.Gates.Detail(ctx, g)
		if err != nil {
			return "", err
		}
		return gateText(detail, r.cursor, r.now), nil
	case "evidence":
		return r.text(g.DisplayID, "evidence", g.Evidence)
	}
	return "", r.noPart("gate", "evidence")
}

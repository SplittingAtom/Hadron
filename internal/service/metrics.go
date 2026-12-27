package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/promtext"
)

// What a read of /api/v1/metrics costs is bounded three ways.
const (
	// MetricsStageWindow is the window of hadron_stage_seconds.
	MetricsStageWindow = 7 * 24 * time.Hour
	// MetricsCacheFor is how long one read of the database answers scrapes.
	// The read takes every project's events and runs whole, and the endpoint
	// is open by default, so without this anyone who can reach it decides how
	// often the database does that work. Scrape no more often than this: a
	// scraper that reaches different replicas in turn then never sees a
	// counter go backwards.
	MetricsCacheFor = 10 * time.Second
	// MetricsTimeout bounds the read. A scrape that cannot be answered in
	// this time is refused (503) rather than left hanging; it is shorter
	// than the 10 seconds a Prometheus scrape waits by default.
	MetricsTimeout = 5 * time.Second
)

// ErrMetricsUnavailable says the figures could not be read in time, or at
// all. The cause is wrapped, for the log.
var ErrMetricsUnavailable = errors.New("the metrics could not be read")

// ScrapeReader is the one read a scrape makes; repository.TelemetryRepo is it.
type ScrapeReader interface {
	Scrape(ctx context.Context, now time.Time, stageWindow time.Duration) (*models.TelemetryScrape, error)
}

// MetricsService answers GET /api/v1/metrics: every project's figures in the
// Prometheus text format.
//
// Nothing runs between scrapes. A scrape that finds the last read younger
// than the cache time is answered from it; otherwise it reads the database,
// and scrapes that arrive while a read is under way wait for that read
// instead of starting their own, so reads never pile up however many scrapers
// there are and however slow the database is.
type MetricsService struct {
	repo     ScrapeReader
	cacheFor time.Duration
	timeout  time.Duration
	now      func() time.Time

	mu       sync.Mutex
	cached   []byte
	cachedAt time.Time
	reading  *metricsRead
}

// metricsRead is a read under way and, once done is closed, its result.
type metricsRead struct {
	done chan struct{}
	text []byte
	err  error
}

func NewMetricsService(repo ScrapeReader) *MetricsService {
	return &MetricsService{repo: repo, cacheFor: MetricsCacheFor, timeout: MetricsTimeout, now: time.Now}
}

// WithLimits sets how long a read is reused and how long one may take. A
// cache time of zero reads the database on every scrape.
func (s *MetricsService) WithLimits(cacheFor, timeout time.Duration) *MetricsService {
	s.cacheFor, s.timeout = cacheFor, timeout
	return s
}

// WithClock sets the clock, for tests.
func (s *MetricsService) WithClock(now func() time.Time) *MetricsService {
	s.now = now
	return s
}

// Text returns the exposition. The error is ErrMetricsUnavailable when the
// database did not answer in time or failed, and ctx's error when the caller
// went away first.
func (s *MetricsService) Text(ctx context.Context) ([]byte, error) {
	s.mu.Lock()
	if s.cached != nil && s.now().Sub(s.cachedAt) < s.cacheFor {
		text := s.cached
		s.mu.Unlock()
		return text, nil
	}
	read := s.reading
	if read == nil {
		read = &metricsRead{done: make(chan struct{})}
		s.reading = read
		// The read belongs to no one request: the scraper that started it
		// may give up while others still wait for it. It ends by itself, at
		// the timeout at the latest.
		go s.read(read)
	}
	s.mu.Unlock()

	select {
	case <-read.done:
		return read.text, read.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *MetricsService) read(read *metricsRead) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	now := s.now()
	scrape, err := s.repo.Scrape(ctx, now, MetricsStageWindow)
	if err != nil {
		read.err = fmt.Errorf("%w: %w", ErrMetricsUnavailable, err)
	} else {
		read.text = promtext.Encode(MetricFamilies(scrape))
	}

	s.mu.Lock()
	if read.err == nil {
		s.cached, s.cachedAt = read.text, now
	}
	s.reading = nil
	s.mu.Unlock()
	close(read.done)
}

// The names of the metrics, as Specs/Hadron-v0.2.md 3.8 lists them.
const (
	MetricLanes             = "hadron_lanes"
	MetricLaneStale         = "hadron_lane_stale"
	MetricRunsRunning       = "hadron_agent_runs_running"
	MetricRunsOverdue       = "hadron_agent_runs_overdue"
	MetricLaneAgentCap      = "hadron_lane_agent_cap"
	MetricGatesAwaiting     = "hadron_gates_awaiting_owner"
	MetricDecisionsOpen     = "hadron_decisions_open"
	MetricRunTokensTotal    = "hadron_agent_run_tokens_total"
	MetricRunDollarsTotal   = "hadron_agent_run_dollars_total"
	MetricTicketEventsTotal = "hadron_ticket_events_total"
	MetricStageSeconds      = "hadron_stage_seconds"
)

// eventResults are the results an event of each type can carry: a ci
// result, a review's verdict, a queue drop's reason. A type that is not here
// has none.
func eventResults(t models.EventType) []string {
	switch t {
	case models.EventTypeCI:
		return models.CIResult("").EnumValues()
	case models.EventTypeReview:
		return models.ReviewVerdict("").EnumValues()
	case models.EventTypeMergeDropped:
		return models.MergeDropReason("").EnumValues()
	}
	return []string{""}
}

// MetricFamilies turns one read into the metric families, always all eleven
// and always in the same order.
//
// Labels are a project's slug, a lane's display id, and values from closed
// lists (status, role, stage, event type, result, quantile). The one label
// that clients choose is model, which is what they reported as a run's
// model. No label holds a ticket id, a title, an agent's name or other free
// text.
//
// How many series there are is bounded by what is open, not by history: a
// lane has series of its own only while it is planned, active or at its
// gate, and a closed lane is left as one more in hadron_lanes.
func MetricFamilies(s *models.TelemetryScrape) []promtext.Family {
	lanes := promtext.Family{Name: MetricLanes, Type: promtext.Gauge,
		Help: "Lanes by status. Every status is present, also with no lane in it."}
	gates := promtext.Family{Name: MetricGatesAwaiting, Type: promtext.Gauge,
		Help: "Gates submitted and waiting for the owner's decision."}
	decisions := promtext.Family{Name: MetricDecisionsOpen, Type: promtext.Gauge,
		Help: "Decisions asked of the owner and not answered or superseded."}
	for _, p := range s.Projects {
		for _, status := range models.LaneStatuses {
			lanes.Add(float64(p.LanesByStatus[status]), "project", p.ProjectSlug, "status", string(status))
		}
		gates.Add(float64(p.GatesAwaitingOwner), "project", p.ProjectSlug)
		decisions.Add(float64(p.OpenDecisions), "project", p.ProjectSlug)
	}

	stale := promtext.Family{Name: MetricLaneStale, Type: promtext.Gauge,
		Help: "1 when an active lane has had no heartbeat for longer than the project's lane_stale_minutes, else 0. One series per lane that is planned, active or at its gate; only an active lane can be stale."}
	agentCap := promtext.Family{Name: MetricLaneAgentCap, Type: promtext.Gauge,
		Help: "The most agent runs the lane is meant to have running at once. One series per lane that is planned, active or at its gate."}
	// A lane that is open has a series for every role, at zero when nothing
	// runs, so that a ratio against the cap always has both sides.
	type runKey struct{ project, lane, role string }
	running := map[runKey]models.RunningCount{}
	for _, l := range s.Lanes {
		stale.Add(boolValue(l.Stale), "project", l.ProjectSlug, "lane", l.DisplayID)
		agentCap.Add(float64(l.AgentCap), "project", l.ProjectSlug, "lane", l.DisplayID)
		for _, role := range models.RunRoles {
			running[runKey{l.ProjectSlug, l.DisplayID, string(role)}] = models.RunningCount{}
		}
	}
	for _, r := range s.Runs {
		running[runKey{r.ProjectSlug, r.LaneDisplayID, string(r.Role)}] = r
	}
	runKeys := make([]runKey, 0, len(running))
	for k := range running {
		runKeys = append(runKeys, k)
	}
	sort.Slice(runKeys, func(i, j int) bool {
		a, b := runKeys[i], runKeys[j]
		if a.project != b.project {
			return a.project < b.project
		}
		if a.lane != b.lane {
			return a.lane < b.lane
		}
		return a.role < b.role
	})
	runsRunning := promtext.Family{Name: MetricRunsRunning, Type: promtext.Gauge,
		Help: "Agent runs running now, by lane and role. lane is empty for runs outside a lane. A lane that is planned, active or at its gate has a series for every role, also at 0."}
	runsOverdue := promtext.Family{Name: MetricRunsOverdue, Type: promtext.Gauge,
		Help: "Agent runs that have been running for longer than the project's run_overdue_minutes for their role. Same series as hadron_agent_runs_running."}
	for _, k := range runKeys {
		labels := []string{"project", k.project, "lane", k.lane, "role", k.role}
		runsRunning.Add(float64(running[k].Running), labels...)
		runsOverdue.Add(float64(running[k].Overdue), labels...)
	}

	// Measured and estimated runs are one series: the spec's labels are
	// project, role and model.
	type costKey struct{ project, role, model string }
	type cost struct {
		tokens  int64
		dollars float64
	}
	costs := map[costKey]cost{}
	var costKeys []costKey
	for _, t := range s.RunTotals {
		k := costKey{t.ProjectSlug, string(t.Role), t.Model}
		c, seen := costs[k]
		if !seen {
			costKeys = append(costKeys, k)
		}
		c.tokens += t.TokensIn + t.TokensOut
		c.dollars += t.Dollars
		costs[k] = c
	}
	const costCaveat = "running runs included with their figures so far, measured and estimated together. model is what clients reported, empty when they reported none. " +
		"It is a sum over the runs on record, so correcting a run's figures or its model can lower it, which a counter function reads as a reset."
	tokens := promtext.Family{Name: MetricRunTokensTotal, Type: promtext.Counter,
		Help: "Tokens of agent runs, in plus out, by role and model: " + costCaveat}
	dollars := promtext.Family{Name: MetricRunDollarsTotal, Type: promtext.Counter,
		Help: "Dollars of agent runs by role and model: " + costCaveat}
	for _, k := range costKeys {
		labels := []string{"project", k.project, "role", k.role, "model", k.model}
		tokens.Add(float64(costs[k].tokens), labels...)
		dollars.Add(costs[k].dollars, labels...)
	}

	// Every project has a series for each type and result there is, from
	// zero, so that the first event of a kind is an increase and not a
	// series appearing.
	type eventKey struct{ project, eventType, result string }
	counts := map[eventKey]int{}
	extra := map[string][]eventKey{}
	for _, e := range s.Events {
		k := eventKey{e.ProjectSlug, string(e.Type), e.Result}
		counts[k] = e.Count
		known := false
		for _, result := range eventResults(e.Type) {
			known = known || result == e.Result
		}
		if !known {
			extra[e.ProjectSlug] = append(extra[e.ProjectSlug], k)
		}
	}
	events := promtext.Family{Name: MetricTicketEventsTotal, Type: promtext.Counter,
		Help: "Milestone events reported on tickets, by type. result is a ci event's result, a review's verdict or a merge_dropped event's reason, and empty for the other types."}
	for _, p := range s.Projects {
		keys := extra[p.ProjectSlug]
		for _, t := range models.EventTypes {
			for _, result := range eventResults(t) {
				keys = append(keys, eventKey{p.ProjectSlug, string(t), result})
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].eventType != keys[j].eventType {
				return keys[i].eventType < keys[j].eventType
			}
			return keys[i].result < keys[j].result
		})
		for _, k := range keys {
			events.Add(float64(counts[k]), "project", k.project, "type", k.eventType, "result", k.result)
		}
	}

	stages := promtext.Family{Name: MetricStageSeconds, Type: promtext.Summary,
		Help: "How long tickets took in each stage, in seconds: the median and the 90th percentile over the intervals that ended in the last 7 days. " +
			"_count is the number of tickets in that window, so it falls as well as rises; there is no _sum. A stage with no interval in the window has no series."}
	for _, st := range s.Stages {
		if st.Count == 0 || st.P50Seconds == nil || st.P90Seconds == nil {
			continue
		}
		labels := []string{"project", st.ProjectSlug, "stage", string(st.Stage)}
		stages.Add(*st.P50Seconds, append(labels, "quantile", "0.5")...)
		stages.Add(*st.P90Seconds, append(labels, "quantile", "0.9")...)
		stages.AddSuffixed("_count", float64(st.Count), labels...)
	}

	return []promtext.Family{lanes, stale, runsRunning, runsOverdue, agentCap, gates, decisions, tokens, dollars, events, stages}
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/promtext"
	"github.com/splittingatom/hadron/internal/service"
)

const metricsPath = "/api/v1/metrics"

// scrapeMetrics reads /api/v1/metrics from a server of its own, so that the
// answer is a fresh read of the database and not another test's cached one.
// It holds the whole answer, every project in the database included, to the
// strict parser.
func scrapeMetrics(t *testing.T) (string, []promtext.Family) {
	t.Helper()
	return scrapeFrom(t, newTestServer(t), nil)
}

func scrapeFrom(t *testing.T, ts *testServer, headers map[string]string) (string, []promtext.Family) {
	t.Helper()
	resp := ts.doWithHeaders(http.MethodGet, metricsPath, "", nil, headers).expectStatus(t, http.StatusOK)
	families, err := promtext.Parse(resp.Body)
	if err != nil {
		t.Fatalf("the scrape is not valid exposition text: %v", err)
	}
	return string(resp.Body), families
}

// seriesOf returns one project's samples of a family as lines without the
// project label: `status="active" 1`, or `_count stage="build" 4`.
func seriesOf(families []promtext.Family, name, project string) []string {
	var out []string
	for _, f := range families {
		if f.Name != name {
			continue
		}
		for _, s := range f.Samples {
			var labels []string
			mine := false
			for _, l := range s.Labels {
				if l.Name == "project" {
					mine = l.Value == project
					continue
				}
				labels = append(labels, fmt.Sprintf("%s=%q", l.Name, l.Value))
			}
			if mine {
				out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %v", s.Suffix, strings.Join(labels, " "), s.Value)))
			}
		}
	}
	return out
}

// metricShapes is every family of the endpoint, in the order it is served:
// its type and the labels each of its series has, in order.
var metricShapes = []struct {
	name   string
	kind   promtext.Type
	labels string
}{
	{"hadron_lanes", promtext.Gauge, "project,status"},
	{"hadron_lane_stale", promtext.Gauge, "project,lane"},
	{"hadron_agent_runs_running", promtext.Gauge, "project,lane,role"},
	{"hadron_agent_runs_overdue", promtext.Gauge, "project,lane,role"},
	{"hadron_lane_agent_cap", promtext.Gauge, "project,lane"},
	{"hadron_gates_awaiting_owner", promtext.Gauge, "project"},
	{"hadron_decisions_open", promtext.Gauge, "project"},
	{"hadron_agent_run_tokens_total", promtext.Counter, "project,role,model"},
	{"hadron_agent_run_dollars_total", promtext.Counter, "project,role,model"},
	{"hadron_ticket_events_total", promtext.Counter, "project,type,result"},
	{"hadron_stage_seconds", promtext.Summary, "project,stage,quantile"},
}

// Every family of a scrape of the story's project (see seedStory), against
// figures worked out by hand.
func TestMetrics(t *testing.T) {
	f := newTelemetryFixture(t)
	a, b, c, d, e := f.seedStory()
	slug, lane := f.project.Slug, f.lane.DisplayID

	resp := newTestServer(t).do(http.MethodGet, metricsPath, "", nil).expectStatus(t, http.StatusOK)
	text := string(resp.Body)
	families, err := promtext.Parse(resp.Body)
	if err != nil {
		t.Fatalf("the scrape is not valid exposition text: %v", err)
	}

	// The eleven families of the spec, each once, with its type, a HELP
	// text and exactly its labels on every series of every project.
	if len(families) != len(metricShapes) {
		t.Fatalf("%d families, want %d", len(families), len(metricShapes))
	}
	for i, want := range metricShapes {
		got := families[i]
		if got.Name != want.name || got.Type != want.kind || len(got.Help) < 20 {
			t.Errorf("family %d = %s (%s, help %q), want %s (%s) with a HELP text", i, got.Name, got.Type, got.Help, want.name, want.kind)
		}
		for _, s := range got.Samples {
			names := make([]string, len(s.Labels))
			for j, l := range s.Labels {
				names[j] = l.Name
			}
			wantLabels := want.labels
			if s.Suffix != "" {
				wantLabels = strings.TrimSuffix(wantLabels, ",quantile")
			}
			if strings.Join(names, ",") != wantLabels {
				t.Errorf("%s%s has the labels %v, want %s", got.Name, s.Suffix, names, wantLabels)
				break
			}
		}
	}

	assertLines(t, "hadron_lanes", seriesOf(families, "hadron_lanes", slug), []string{
		`status="planned" 0`, `status="active" 1`, `status="at_gate" 0`, `status="closed" 0`, `status="abandoned" 0`,
	})
	lbl := fmt.Sprintf("lane=%q", lane)
	assertLines(t, "hadron_lane_stale", seriesOf(families, "hadron_lane_stale", slug), []string{lbl + " 0"})
	// The lane's cap was set to 2 when it started.
	assertLines(t, "hadron_lane_agent_cap", seriesOf(families, "hadron_lane_agent_cap", slug), []string{lbl + " 2"})
	// E's implementer run started at +120 minutes, eight hours ago, and is
	// still running: past the implementer's 120 minutes. The lane is open,
	// so the other roles are there at zero.
	assertLines(t, "hadron_agent_runs_running", seriesOf(families, "hadron_agent_runs_running", slug), []string{
		lbl + ` role="chore" 0`, lbl + ` role="implementer" 1`, lbl + ` role="other" 0`, lbl + ` role="reviewer" 0`,
	})
	assertLines(t, "hadron_agent_runs_overdue", seriesOf(families, "hadron_agent_runs_overdue", slug), []string{
		lbl + ` role="chore" 0`, lbl + ` role="implementer" 1`, lbl + ` role="other" 0`, lbl + ` role="reviewer" 0`,
	})
	assertLines(t, "hadron_gates_awaiting_owner", seriesOf(families, "hadron_gates_awaiting_owner", slug), []string{"0"})
	assertLines(t, "hadron_decisions_open", seriesOf(families, "hadron_decisions_open", slug), []string{"0"})
	// Runs: A implementer opus 1000+500 measured, B implementer opus
	// 2000+1000 estimated, E implementer opus running with nothing yet:
	// 4500 tokens and $9. C implementer sonnet 400+200, $1. A's reviewer
	// sonnet 300+100, $0.50.
	assertLines(t, "hadron_agent_run_tokens_total", seriesOf(families, "hadron_agent_run_tokens_total", slug), []string{
		`role="implementer" model="opus" 4500`, `role="implementer" model="sonnet" 600`, `role="reviewer" model="sonnet" 400`,
	})
	assertLines(t, "hadron_agent_run_dollars_total", seriesOf(families, "hadron_agent_run_dollars_total", slug), []string{
		`role="implementer" model="opus" 9`, `role="implementer" model="sonnet" 1`, `role="reviewer" model="sonnet" 0.5`,
	})
	// Events of the story: ci fail A, D and pass A, B, C; two deploys;
	// fix rounds A 1 and B 2; and so on. Every type and result is there.
	assertLines(t, "hadron_ticket_events_total", seriesOf(families, "hadron_ticket_events_total", slug), []string{
		`type="ci" result="fail" 2`, `type="ci" result="pass" 3`, `type="deployed" result="" 2`,
		`type="fix_round" result="" 3`, `type="flaky_test" result="" 1`,
		`type="merge_dropped" result="conflict" 0`, `type="merge_dropped" result="failure" 0`, `type="merge_dropped" result="flaky" 1`,
		`type="merge_queued" result="" 2`, `type="merged" result="" 3`, `type="pr_opened" result="" 4`,
		`type="review" result="approved" 2`, `type="review" result="changes_requested" 1`, `type="review" result="rejected" 0`,
	})
	// The stages of TestLaneTelemetry, in seconds: build 90 and 162
	// minutes over four tickets, and so on. Everything happened within the
	// last ten hours, so within the 7 days.
	assertLines(t, "hadron_stage_seconds", seriesOf(families, "hadron_stage_seconds", slug), []string{
		`stage="build" quantile="0.5" 5400`, `stage="build" quantile="0.9" 9720`, `_count stage="build" 4`,
		`stage="pr_to_ci_pass" quantile="0.5" 1200`, `stage="pr_to_ci_pass" quantile="0.9" 1680`, `_count stage="pr_to_ci_pass" 3`,
		`stage="review" quantile="0.5" 2700`, `stage="review" quantile="0.9" 3420`, `_count stage="review" 2`,
		`stage="merge_queue" quantile="0.5" 1200`, `stage="merge_queue" quantile="0.9" 1680`, `_count stage="merge_queue" 2`,
		`stage="merged_to_deployed" quantile="0.5" 5400`, `stage="merged_to_deployed" quantile="0.9" 6840`, `_count stage="merged_to_deployed" 2`,
		`stage="lead_time" quantile="0.5" 13800`, `stage="lead_time" quantile="0.9" 14280`, `_count stage="lead_time" 3`,
	})

	// No label of the project's series is a ticket's id or title, a lane's
	// or wave's name, a run's label or free text of an event (ac-2).
	f.do(http.MethodPost, "/runs", map[string]any{"role": "chore", "label": "agent-zed", "ticket": a.DisplayID}).expectStatus(t, http.StatusCreated)
	text, families = scrapeMetrics(t)
	secret := map[string]bool{"Telemetry": true, "one": true, "agent-zed": true, "lint": true, "TestFlaky": true, "abc1234": true, f.project.ID: true, f.lane.ID: true}
	for _, ticket := range []createdTicket{a, b, c, d, e} {
		secret[ticket.DisplayID], secret[ticket.ID] = true, true
	}
	for _, family := range families {
		for _, s := range family.Samples {
			for _, l := range s.Labels {
				if secret[l.Value] {
					t.Errorf("%s has the label %s=%q, which is a ticket, a name or free text", family.Name, l.Name, l.Value)
				}
			}
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, fmt.Sprintf("project=%q", slug)) && (strings.Contains(line, "agent-zed") || strings.Contains(line, a.ID)) {
			t.Errorf("a line of the project names a run's label or a ticket: %s", line)
		}
	}
	// The run is its ticket's, so it runs in the ticket's lane.
	assertLines(t, "hadron_agent_runs_running with a chore", seriesOf(families, "hadron_agent_runs_running", slug), []string{
		lbl + ` role="chore" 1`, lbl + ` role="implementer" 1`, lbl + ` role="other" 0`, lbl + ` role="reviewer" 0`,
	})

	// A decision, a submitted gate, a lane gone stale and a planned lane.
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "Q-1", "question": "Ship it?", "lane_id": f.lane.ID}).
		expectStatus(t, http.StatusCreated)
	f.exec(`INSERT INTO gates (project_id, lane_id, seq, title, status, round, submitted_by, submitted_at)
	        VALUES ($1, $2, 1, 'Ship', 'submitted', 1, 'coord', NOW())`, f.project.ID, f.lane.ID)
	f.exec(`UPDATE lanes SET last_heartbeat_at = NOW() - interval '2 hours' WHERE id = $1`, f.lane.ID)
	planned := f.laneFixture.lane(t, "Later")
	// A run outside any lane.
	f.do(http.MethodPost, "/runs", map[string]any{"role": "other"}).expectStatus(t, http.StatusCreated)

	_, families = scrapeMetrics(t)
	later := fmt.Sprintf("lane=%q", planned.DisplayID)
	assertLines(t, "hadron_lane_stale, stale", seriesOf(families, "hadron_lane_stale", slug), []string{lbl + " 1", later + " 0"})
	assertLines(t, "hadron_lanes with a planned lane", seriesOf(families, "hadron_lanes", slug)[:2], []string{`status="planned" 1`, `status="active" 1`})
	assertLines(t, "hadron_gates_awaiting_owner", seriesOf(families, "hadron_gates_awaiting_owner", slug), []string{"1"})
	assertLines(t, "hadron_decisions_open", seriesOf(families, "hadron_decisions_open", slug), []string{"1"})
	assertLines(t, "hadron_agent_runs_running outside a lane", seriesOf(families, "hadron_agent_runs_running", slug)[:1], []string{`lane="" role="other" 1`})
	if got := seriesOf(families, "hadron_agent_runs_running", slug); len(got) != 9 {
		t.Errorf("%d running series, want 9: one outside a lane and four roles for each of two open lanes: %v", len(got), got)
	}

	// A closed lane keeps no series of its own, except for a run that is
	// still running in it, and is counted by status.
	f.exec(`UPDATE lanes SET status = 'closed', closed_at = NOW() WHERE id = $1`, f.lane.ID)
	_, families = scrapeMetrics(t)
	assertLines(t, "hadron_lane_stale after closing", seriesOf(families, "hadron_lane_stale", slug), []string{later + " 0"})
	assertLines(t, "hadron_lane_agent_cap after closing", seriesOf(families, "hadron_lane_agent_cap", slug), []string{later + " 3"})
	assertLines(t, "hadron_lanes after closing", seriesOf(families, "hadron_lanes", slug), []string{
		`status="planned" 1`, `status="active" 0`, `status="at_gate" 0`, `status="closed" 1`, `status="abandoned" 0`,
	})
	assertLines(t, "hadron_agent_runs_running after closing", seriesOf(families, "hadron_agent_runs_running", slug), []string{
		`lane="" role="other" 1`, lbl + ` role="chore" 1`, lbl + ` role="implementer" 1`,
		later + ` role="chore" 0`, later + ` role="implementer" 0`, later + ` role="other" 0`, later + ` role="reviewer" 0`,
	})
}

// The answer is text in the exposition format's media type, the one success
// of the API outside the JSON envelope, and takes no query parameter.
func TestMetricsIsText(t *testing.T) {
	ts := newTestServer(t)
	resp, err := ts.client.Get(ts.URL + metricsPath)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("status %d, Content-Type %q", resp.StatusCode, got)
	}
	if !strings.HasPrefix(string(body), "# HELP hadron_lanes ") || json.Valid(body) {
		t.Errorf("the body is not exposition text: %.200s", body)
	}

	ts.do(http.MethodGet, metricsPath+"?project=x", "", nil).expectStatus(t, http.StatusBadRequest)
	ts.do(http.MethodPost, metricsPath, "", nil).expectStatus(t, http.StatusMethodNotAllowed)
}

func errorCode(t *testing.T, resp *apiResponse) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	resp.decodeJSON(t, &body)
	return body.Error.Code + ": " + body.Error.Message
}

// Open by default; with HADRON_METRICS_TOKEN set, only that bearer token
// passes (ac-3).
func TestMetricsToken(t *testing.T) {
	t.Run("without a token configured the endpoint is open", func(t *testing.T) {
		t.Setenv("HADRON_METRICS_TOKEN", "")
		ts := newTestServer(t)
		ts.do(http.MethodGet, metricsPath, "", nil).expectStatus(t, http.StatusOK)
		// A key is not needed and not looked at.
		ts.do(http.MethodGet, metricsPath, "hdn_proj_nonsense", nil).expectStatus(t, http.StatusOK)
		// An Authorization header is a credential the server does not read
		// here, as everywhere else: refused, not ignored.
		resp := ts.doWithHeaders(http.MethodGet, metricsPath, "", nil, map[string]string{"Authorization": "Bearer anything"}).
			expectStatus(t, http.StatusUnauthorized)
		if got := errorCode(t, resp); !strings.Contains(got, "Authorization header is not recognised") {
			t.Errorf("error = %s", got)
		}
	})

	t.Run("with a token configured only the token passes", func(t *testing.T) {
		t.Setenv("HADRON_METRICS_TOKEN", " scrape-s3cret\n")
		ts := newTestServer(t)
		project := ts.newProject()

		refused := map[string]map[string]string{
			"no credential":        nil,
			"a wrong token":        {"Authorization": "Bearer scrape-s3cre"},
			"a longer token":       {"Authorization": "Bearer scrape-s3cret1"},
			"an empty token":       {"Authorization": "Bearer "},
			"basic authentication": {"Authorization": "Basic scrape-s3cret"},
			"the token bare":       {"Authorization": "scrape-s3cret"},
			"a project key":        {"X-API-Key": project.APIKey},
			"another header":       {"X-Auth-Token": "scrape-s3cret"},
		}
		for name, headers := range refused {
			resp := ts.doWithHeaders(http.MethodGet, metricsPath, "", nil, headers).expectStatus(t, http.StatusUnauthorized)
			if strings.Contains(string(resp.Body), "hadron_lanes") || strings.Contains(string(resp.Body), "scrape-s3cret") {
				t.Errorf("%s: the refusal carries metrics or the token: %s", name, resp.Body)
			}
			if got := errorCode(t, resp); !strings.HasPrefix(got, "UNAUTHORIZED: ") {
				t.Errorf("%s: error = %s", name, got)
			}
		}
		resp := ts.do(http.MethodGet, metricsPath, "", nil)
		if got := errorCode(t, resp); !strings.Contains(got, "Authorization: Bearer <token>") {
			t.Errorf("the refusal does not say how to send the token: %s", got)
		}

		text, _ := scrapeFrom(t, ts, map[string]string{"Authorization": "Bearer scrape-s3cret"})
		if !strings.Contains(text, fmt.Sprintf("hadron_decisions_open{project=%q} 0", project.Slug)) {
			t.Errorf("the scrape with the token does not have the project")
		}
		// The scheme's case does not matter.
		scrapeFrom(t, ts, map[string]string{"Authorization": "bearer scrape-s3cret"})

		// The token opens nothing else: elsewhere the header is still refused.
		ts.doWithHeaders(http.MethodGet, "/api/v1/projects", "", nil, map[string]string{"Authorization": "Bearer scrape-s3cret"}).
			expectStatus(t, http.StatusUnauthorized)
	})
}

// Two scrapes of one server within the cache time are one read: the second
// does not see what changed in between. A server that has not read yet does.
func TestMetricsAreCached(t *testing.T) {
	ts := newTestServer(t)
	f := laneFixtureFor(t, ts, ts.newProject())
	line := fmt.Sprintf("hadron_decisions_open{project=%q} ", f.project.Slug)

	first, _ := scrapeFrom(t, ts, nil)
	if !strings.Contains(first, line+"0\n") {
		t.Fatalf("the first scrape does not have %s0", line)
	}
	lane := f.lane(t, "Cached")
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "Q-1", "question": "Cache it?", "lane_id": lane.ID}).expectStatus(t, http.StatusCreated)

	second, _ := scrapeFrom(t, ts, nil)
	if second != first {
		t.Errorf("the second scrape differs from the first: it read the database again")
	}
	fresh, _ := scrapeMetrics(t)
	if !strings.Contains(fresh, line+"1\n") {
		t.Errorf("a server that had not read yet does not have %s1", line)
	}
}

// When the database cannot be read the scrape is refused with 503 in the
// JSON error envelope, and the cause stays out of the answer.
func TestMetricsUnavailable(t *testing.T) {
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	pool, err := pgxpool.New(context.Background(), os.Getenv("HADRON_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	pool.Close()
	srv := httptest.NewServer(api.BuildRouter(pool, nil))
	defer srv.Close()

	began := time.Now()
	resp, err := srv.Client().Get(srv.URL + metricsPath)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Retry-After") != "10" {
		t.Fatalf("status %d, Content-Type %q, Retry-After %q; body %s", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Retry-After"), body)
	}
	if got := errorCode(t, &apiResponse{Status: resp.StatusCode, Body: body}); !strings.HasPrefix(got, "METRICS_UNAVAILABLE: ") || strings.Contains(got, "pool") {
		t.Errorf("error = %s", got)
	}
	if took := time.Since(began); took > service.MetricsTimeout+time.Second {
		t.Errorf("the refusal took %s", took)
	}
}

// A scrape of a project with three active lanes, each with 50 tickets, 650
// events and 150 runs, beside every other project the package's tests have
// left in the database, answers in under 500 ms (ac-4). Each scrape is a
// server's first, so none is answered from the cache.
func TestMetricsScrapeAnswersInTime(t *testing.T) {
	f := newTelemetryFixture(t)
	start := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	f.seedBusyLane(f.lane, f.wave, 50, start)
	for i := 0; i < 2; i++ {
		lane := f.laneFixture.lane(t, fmt.Sprintf("Other %d", i))
		f.seedBusyLane(lane, f.laneFixture.wave(t, lane.DisplayID, "one"), 50, start)
	}

	var took []time.Duration
	var text string
	for i := 0; i < 7; i++ {
		ts := newTestServer(t)
		began := time.Now()
		resp, err := ts.client.Get(ts.URL + metricsPath)
		if err != nil {
			t.Fatalf("GET: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		took = append(took, time.Since(began))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("scrape: status %d, %v", resp.StatusCode, err)
		}
		text = string(body)
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })

	if !strings.Contains(text, fmt.Sprintf("hadron_lanes{project=%q,status=\"active\"} 3\n", f.project.Slug)) ||
		!strings.Contains(text, fmt.Sprintf("hadron_ticket_events_total{project=%q,type=\"ci\",result=\"pass\"} 300\n", f.project.Slug)) {
		t.Errorf("the scrape does not have the project's three active lanes and 300 CI passes")
	}
	t.Logf("GET /api/v1/metrics, uncached, %d bytes, %d series: fastest %s, median %s, slowest %s",
		len(text), strings.Count(text, "\n")-2*len(metricShapes), took[0], took[len(took)/2], took[len(took)-1])
	if median := took[len(took)/2]; median > 500*time.Millisecond {
		t.Errorf("an uncached scrape took %s (median of 7), want under 500 ms", median)
	}
}

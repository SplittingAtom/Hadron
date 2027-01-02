package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

func (b *benches) summary() (out models.BenchmarkSummary) {
	b.t.Helper()
	b.ok(http.MethodGet, "/benchmark-summary", nil, http.StatusOK, &out)
	return out
}

func (b *benches) briefing() string {
	b.t.Helper()
	return string(b.send(http.MethodGet, "/ignite?format=text", nil).expectStatus(b.t, http.StatusOK).Body)
}

// at is a run that was measured some time ago.
func (b *benches) at(ago time.Duration, results ...fields) models.BenchmarkRunDetail {
	b.t.Helper()
	return b.store(with(b.runBody(results...), fields{"measured_at": time.Now().Add(-ago)}))
}

// Results are due without a run, after a week, and after a deployment; never
// without active benchmarks. The briefing has a line only then, or when one is
// flagged.
func TestWhenResultsAreDue(t *testing.T) {
	g := newGateBench(t)
	hour := time.Hour
	line := "Benchmarks: "
	c := g.ts.mcp(g.deployFixture.project.APIKey)
	says := func(due models.BenchmarksDueReason, want string) {
		t.Helper()
		if s := g.summary(); s.DueReason != due || s.ResultsDue != (due != "") {
			t.Errorf("due because of %q, want %q", s.DueReason, due)
		}
		for name, text := range map[string]string{"ignite": g.briefing(), "hadron_brief": c.call(t, "hadron_brief", nil)} {
			got := ""
			for row := range strings.Lines(text) {
				if strings.HasPrefix(row, line) {
					got += strings.TrimSpace(row)
				}
			}
			if got != want {
				t.Errorf("%s says %q, want %q", name, got, want)
			}
		}
	}
	const end = ". Tell the user once, now. Collect results only when asked."
	due := line + "results are due" + end
	says("", "")
	g.define("read", "timed")
	says(models.BenchmarksDueNone, due)
	g.at(8*24*hour, timed("read", 100, 100))
	says(models.BenchmarksDueWeek, due)
	g.store(with(g.runBody(timed("read", 1, 1)), fields{"environment": "heavy", "measured_at": time.Now()}))
	g.store(with(g.runBody(timed("read", 1, 1)), fields{"history": true, "measured_at": time.Now()}))
	bad := g.at(hour, timed("read", 1, 1))
	g.ok(http.MethodPost, "/benchmark-runs/"+bad.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &bad)
	says(models.BenchmarksDueWeek, due)
	g.at(6*24*hour, timed("read", 100, 100))
	says("", "")
	g.deploy("staging", "aaaaaaa")
	says("", "")
	d := g.start(t, fields{"environment": "production", "commit_sha": "bbbbbbb"})
	g.finish(t, d.ID, fields{"status": "failed"})
	says("", "") // nothing new runs there
	g.deploy("production", "bbbbbbb")
	says(models.BenchmarksDueDeployment, due)
	g.at(0, timed("read", 100, 100))
	says("", "")

	g.at(0, timed("read", 200, 200))
	if s := g.summary(); s.Flagged != 1 || s.Total != 1 || s.Active != 1 || s.Environment != "production" || s.NewestRunAt == nil {
		t.Errorf("summary %+v", s)
	}
	says("", line+"1 flagged"+end)
	flag := g.flag("read")
	g.accept(flag.DecisionKey, "")
	says("", "")
	g.exec(t, `UPDATE benchmark_flags SET accepted_until = '2020-01-01' WHERE id = $1`, flag.ID)
	says("", line+"1 flagged"+end)
	g.answer(flag.DecisionKey, "File a ticket", fields{"supersede": true}) // somebody will see to it
	says("", "")
	g.deploy("production", "ccccccc")
	g.patch("read", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	says("", "")
}

func TestSummaryOfAProjectThatNeedsNoBenchmarks(t *testing.T) {
	b := newTestServer(t).newBenches()
	if s := b.summary(); s.Total != 0 || s.NotNeeded || s.ResultsDue {
		t.Errorf("summary %+v", s)
	}
	b.send(http.MethodPatch, "", fields{"settings": fields{"benchmarks_not_needed": true}}).expectStatus(t, http.StatusOK)
	if s := b.summary(); !s.NotNeeded {
		t.Errorf("summary %+v", s)
	}
}

// waits writes what needs the owner as "key kind, key kind".
func (b *benches) waits() string {
	b.t.Helper()
	s := b.summary()
	flagged, proposed, out := 0, 0, []string{}
	for _, w := range s.Waiting {
		switch w.Kind {
		case models.BenchmarkWaitsFlagged:
			flagged++
		case models.BenchmarkWaitsProposed:
			proposed++
		}
		if !strings.HasPrefix(w.DecisionKey, w.BenchmarkDisplayID) && w.Kind == models.BenchmarkWaitsFlagged || w.Since.IsZero() {
			b.t.Errorf("waiting %+v", w)
		}
		out = append(out, w.DecisionKey+" "+string(w.Kind))
	}
	if s.Flagged != flagged || s.Proposed != proposed {
		b.t.Errorf("%d flagged and %d proposed, of %v", s.Flagged, s.Proposed, out)
	}
	return strings.Join(out, ", ")
}

// One rule says what needs the owner: what is wrong first, then proposals, then
// other questions, each the oldest first, and an acceptance that has ended too.
func TestWhatNeedsTheOwner(t *testing.T) {
	b := newTestServer(t).newBenches()
	if got := b.waits(); got != "" {
		t.Errorf("waiting without benchmarks: %s", got)
	}
	flag := b.slow("read")
	b.ok(http.MethodPost, "/decisions", fields{"key": "Q-1", "question": "Weekly?", "benchmark_id": "read"}, http.StatusCreated, &models.Decision{})
	first := b.propose("target", 120)
	second := b.propose("limit", 20)
	late := b.define("late", "exact", fields{"target": 5, "reason": "r"}).DisplayID
	for _, v := range []float64{4, 4, 4, 9} {
		b.run(once("late", v))
	}
	rest := ", " + first.Key + " proposed, " + second.Key + " proposed, " + late + "-T1 proposed, Q-1 asked"
	both := flag.DecisionKey + " flagged, " + late + "-F1 flagged"
	if got := b.waits(); got != both+rest {
		t.Errorf("waiting %s", got)
	}
	b.accept(flag.DecisionKey, "")
	b.answer(late+"-F1", "File a ticket")
	if got := b.waits(); ", "+got != rest {
		t.Errorf("waiting %s", got)
	}
	(&laneFixture{}).exec(t, `UPDATE benchmark_flags SET accepted_until = '2020-01-01' WHERE id = $1`, flag.ID)
	if got := b.waits(); got != flag.DecisionKey+" flagged"+rest {
		t.Errorf("after its last day waiting %s", got)
	}
}

// A benchmark that is switched off needs nobody, and no number is proposed for it.
func TestABenchmarkSwitchedOffNeedsNobody(t *testing.T) {
	b := newTestServer(t).newBenches()
	id := strings.TrimSuffix(b.slow("read").DecisionKey, "-F1")
	b.define("other", "exact")
	proposed := b.propose("target", 120)
	b.ok(http.MethodPost, "/decisions", fields{"key": "Q-1", "question": "Weekly?", "benchmark_id": "read"}, http.StatusCreated, &models.Decision{})
	b.patch("read", fields{"active": false, "reason": "it is gone", "approved_by": "Grace"})
	if got := b.waits(); got != "" {
		t.Errorf("waiting %s", got)
	}
	if d := b.decision(proposed.Key); d.Status != models.DecisionStatusDecided || d.Chosen != "No longer asked: the benchmark was switched off" || d.DecidedBy != "Grace" {
		t.Errorf("the agent's proposal is %+v", d)
	}
	if d := b.decision("Q-1"); d.Status != models.DecisionStatusOpen {
		t.Errorf("a question that proposes nothing was answered: %+v", d)
	}
	body := fields{"key": "P-9", "question": "q", "benchmark_id": "read", "benchmark_proposal": fields{"field": "target", "value": 120}}
	b.refused(http.MethodPost, "/decisions", body, http.StatusBadRequest, "BAD_REQUEST", id+" is switched off", "active true")
	b.refusedAnswer(proposed.Key, "Approve 120 ms", http.StatusConflict, "DECISION_SETTLED", "switched off")
	if b.get("read").Target != nil {
		t.Error("the number is in force")
	}
	b.patch("read", fields{"active": true, "reason": "r"})
	b.ok(http.MethodPost, "/decisions", body, http.StatusCreated, &models.Decision{})
}

// An acceptance covers what was wrong when it was given, and nothing else. The
// briefing, the list of what waits and the gate follow the same rule.
func TestAnAcceptanceCoversWhatWasWrong(t *testing.T) {
	for name, c := range map[string]struct {
		target           float64
		accepted, within float64
		then             float64
		says             string
	}{
		"only worse, then over target": {140, 130, 139, 145, "the result misses the target, which the accepted one met"},
		"only over target, then worse": {105, 110, 114, 120, "the result is worse than the baseline by more than the limit, which the accepted one was not"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGateBench(t)
			g.define("read", "timed", fields{"target": c.target, "reason": "r", "approved_by": "Ada"})
			for range 3 {
				g.run(timed("read", 100, 100))
			}
			g.run(timed("read", c.accepted, c.accepted))
			key := g.flag("read").DecisionKey
			g.accept(key, "")
			g.hold("v2")
			g.on("v2", timed("read", c.within, c.within))
			if !g.flag("read").Accepted || g.waits() != "" || strings.Contains(g.briefing(), "flagged") || len(g.need().Benchmarks.Flagged) != 0 {
				t.Error("it ended though nothing else is wrong")
			}
			g.on("v2", timed("read", c.then, c.then))
			if g.flag("read").Accepted || g.waits() != key+" flagged" || !strings.Contains(g.briefing(), "1 flagged") {
				t.Errorf("nobody is asked: %+v", g.flag("read"))
			}
			mustContain(t, g.decision(key).Question, "That has ended: "+c.says)
			conflict(t, g.approve(), "BENCHMARK_FLAGGED")
			// Accepted anew, it covers both.
			g.accept(key, "")
			g.on("v2", timed("read", c.then, c.then))
			if !g.flag("read").Accepted {
				t.Error("the new acceptance does not count")
			}
		})
	}
}

// The list gives each benchmark its newest values, in one environment and with
// the current method.
func TestTrendsInTheList(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("rate", "exact", fields{"better": "higher"})
	for _, v := range []float64{5, 7, 6} {
		b.run(timed("read", v+1, v), once("rate", v))
	}
	b.run(fields{"key": "read", "method": 1, "error": "no login"}, once("rate", 9))
	b.run(fields{"key": "read", "method": 1, "first": samples(3, 1), "second": samples(3, 1)})
	gone := b.run(timed("read", 99, 99))
	b.ok(http.MethodPost, "/benchmark-runs/"+gone.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &gone)
	b.store(with(b.runBody(timed("read", 50, 50)), fields{"history": true}))
	b.store(with(b.runBody(timed("read", 60, 60)), fields{"environment": "heavy"}))
	trend := func(query string) map[string]string {
		var list []models.BenchmarkStatus
		b.send(http.MethodGet, "/benchmarks"+query, nil).decodeItems(t, &list)
		out := map[string]string{}
		for _, s := range list {
			for _, p := range s.Trend {
				out[s.Key] += fmt.Sprintf("%v%s ", p.Value, map[bool]string{false: "?"}[p.Compared])
			}
		}
		return out
	}
	if got := trend("?environment=production&trend=3"); got["read"] != "7 6 3? " || got["rate"] != "7 6 9 " {
		t.Errorf("trends %v", got)
	}
	if got := trend("?environment=production&trend=100"); got["read"] != "5 7 6 3? " {
		t.Errorf("trends %v", got)
	}
	if got := trend(""); len(got) != 0 {
		t.Errorf("trends nobody asked for: %v", got)
	}
	b.refused(http.MethodGet, "/benchmarks?trend=101", nil, http.StatusBadRequest, "BAD_REQUEST", "trend")
}

// A target that nobody approved is asked about, once.
func TestAProposedTargetIsAsked(t *testing.T) {
	b := newTestServer(t).newBenches()
	id := b.define("read", "timed", fields{"target": 50, "reason": "it feels quick"}).DisplayID
	d := b.decision(id + "-T1")
	if d.Status != models.DecisionStatusOpen || d.AskedBy != "Hadron" || fmt.Sprint(d.Options) != "[Approve 50 ms Reject]" || d.BenchmarkProposal.Value != 50 {
		t.Errorf("asked as %+v", d)
	}
	mustContain(t, d.Question, "Approve a target of 50 ms for "+id, "it feels quick")
	b.patch("read", fields{"name": "Another name"})
	b.patch("read", fields{"target": 40, "reason": "quicker"})
	again := b.decision(id + "-T1")
	if again.Status != models.DecisionStatusOpen || again.BenchmarkProposal.Value != 40 || len(again.History) != 1 || b.summary().Proposed != 1 {
		t.Errorf("then asked as %+v", again)
	}
	b.refusedAnswer(id+"-T1", "Approve 50 ms", http.StatusConflict, "ANSWER_OUT_OF_DATE", "proposes 40 ms")
	b.answer(id+"-T1", "Approve 40 ms")
	if got := b.get("read"); !got.TargetApproved || *got.Target != 40 || got.TargetApprovedBy != "Ada" || b.summary().Proposed != 0 {
		t.Errorf("approved as %+v", got.Benchmark)
	}

	// Approved another way, or switched off, it is answered.
	id = b.define("other", "exact", fields{"target": 5, "reason": "r"}).DisplayID
	b.patch("other", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	if d := b.decision(id + "-T1"); d.Status != models.DecisionStatusDecided || !strings.Contains(d.Chosen, "switched off") || d.DecidedBy != "Ada" {
		t.Errorf("switched off: %+v", d)
	}
	b.patch("other", fields{"active": true, "reason": "r"})
	b.patch("other", fields{"target": 5, "reason": "fine", "approved_by": "Grace"})
	if d := b.decision(id + "-T2"); d.Chosen != "Approve 5 ms" || d.DecidedBy != "Grace" {
		t.Errorf("approved by itself: %+v", d)
	}
	b.refusedAnswer(id+"-T2", "Reject", http.StatusConflict, "DECISION_SETTLED")
	id = b.define("third", "exact", fields{"target": 5, "reason": "r"}).DisplayID
	b.patch("third", fields{"target": 6, "reason": "fine", "approved_by": "Grace"})
	if d := b.decision(id + "-T1"); !strings.Contains(d.Chosen, "a target of 6 ms was approved") {
		t.Errorf("another one approved: %+v", d)
	}
	id = b.define("fourth", "exact", fields{"target": 5, "reason": "r", "approved_by": "Ada"}).DisplayID
	b.send(http.MethodGet, "/decisions/"+id+"-T1", nil).expectStatus(t, http.StatusNotFound)
}

// hadron_read opens a benchmark by its reference, and tells its results apart.
func TestReadingABenchmarkOverMCP(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	id := b.define("read", "timed", fields{"target": 50, "reason": "quick"}).DisplayID
	c := ts.mcp(b.p.APIKey)
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": id}), id+" [new] ", "target 50 ms, proposed and not approved", "no baseline yet: 0 of 3 results", "Measured with: ")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	b.run(with(timed("read", 130, 131), fields{"data_size": fields{"count": 1151, "of": "tickets"}}))
	b.answer(id+"-T1", "Approve 50 ms")
	b.answer(b.flag("read").DecisionKey, "File a ticket")
	b.accept(b.flag("read").DecisionKey, "until 2126-01-31", fields{"supersede": true})
	b.run(fields{"key": "read", "method": 1, "first": samples(7, 1), "second": samples(7, 1)})
	bad := b.run(timed("read", 140, 140))
	b.ok(http.MethodPost, "/benchmark-runs/"+bad.ID.String()+"/void", fields{"reason": "another test ran", "approved_by": "Ada"}, http.StatusOK, &bad)
	b.store(with(b.runBody(timed("read", 5, 5)), fields{"history": true}))
	b.run(fields{"key": "read", "method": 1, "error": "no login"})
	text := c.call(t, "hadron_read", map[string]any{"ref": strings.ToLower(id)})
	mustContain(t, text, id+" [failed in production]", "baseline 100 ms", "worse in production", "over target in production", "flag in production: decision "+id+"-F1, ticket ",
		"accepted until 2126-01-31 by Ada", "failed: no login", "7 ms", "too few samples", "voided: another test ran", "history, measured differently", "130 ms, production", "1151 tickets",
		"acceptance: 2126-01-31", "approved by Ada")
	c.refuse(t, "hadron_read", map[string]any{"ref": id, "part": "log"}, "a benchmark has no parts")
	c.refuse(t, "hadron_read", map[string]any{"ref": strings.TrimSuffix(id, "1") + "99"}, "HDN-B3 (benchmark)")
	b.patch("read", fields{"method": 2, "reason": "another query", "approved_by": "Ada"})
	b.patch("read", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": id}), id+" [switched off in production]", ", method 1", "active: true to false")
	c.call(t, "hadron_decision", map[string]any{"key": "M-1", "question": "Measure it weekly?", "about": id})
	if d := b.decision("M-1"); d.BenchmarkDisplayID != id {
		t.Errorf("asked about %+v", d)
	}
}

// A question says commits short, so that a phone can show it.
func TestAQuestionSaysCommitsShort(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	commit := func(c string) string { return strings.Repeat(c, 40) }
	for i, c := range []string{"a", "b", "c", "d"} {
		v := float64(100 + 100*(i/3))
		b.store(with(b.runBody(timed("read", v, v)), fields{"version": commit(c), "measured_at": time.Now().Add(time.Duration(i-10) * time.Hour)}))
	}
	q := b.decision(b.flag("read").DecisionKey).Question
	mustContain(t, q, "version dddddddddddd on", "(cccccccccccc)", "the newest first: dddddddddddd.")
	if strings.Contains(q, commit("d")) || strings.Contains(q, commit("c")) {
		t.Errorf("a whole commit in %s", q)
	}
}

package api_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// benches is a project's benchmarks as one caller uses them.
type benches struct {
	t    *testing.T
	p    testProject
	send func(method, path string, body any) *apiResponse
	sent int
}

func (ts *testServer) newBenches() *benches {
	ts.t.Helper()
	p := ts.newProject()
	return &benches{t: ts.t, p: p, send: func(method, path string, body any) *apiResponse {
		return ts.do(method, "/api/v1/projects/"+p.Slug+path, p.APIKey, body)
	}}
}

type fields = map[string]any

// with returns body with the fields of more.
func with(body fields, more ...fields) fields {
	out := fields{}
	for _, m := range append([]fields{body}, more...) {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func (b *benches) ok(method, path string, body any, status int, into any) {
	b.t.Helper()
	b.send(method, path, body).expectStatus(b.t, status).decodeData(b.t, into)
}

func (b *benches) refused(method, path string, body any, status int, code string, says ...string) {
	b.t.Helper()
	resp := b.send(method, path, body)
	if resp.Status != status || resp.errorCode(b.t) != code {
		b.t.Errorf("%s %s %v: %d %s, want %d %s", method, path, body, resp.Status, resp.Body, status, code)
		return
	}
	for _, text := range says {
		if !strings.Contains(resp.errorMessage(b.t), text) {
			b.t.Errorf("%s %s %v says %q, want %q in it", method, path, body, resp.errorMessage(b.t), text)
		}
	}
}

func benchmarkBody(key, kind string, more ...fields) fields {
	return with(fields{"key": key, "name": "Name of " + key, "area": "API", "unit": "ms", "better": "lower", "kind": kind, "how": "bench.sh " + key}, more...)
}

func (b *benches) define(key, kind string, more ...fields) (out models.BenchmarkStatus) {
	b.t.Helper()
	b.ok(http.MethodPost, "/benchmarks", benchmarkBody(key, kind, more...), http.StatusCreated, &out)
	return out
}

func (b *benches) get(ref string) (out models.BenchmarkStatus) {
	b.t.Helper()
	b.ok(http.MethodGet, "/benchmarks/"+ref, nil, http.StatusOK, &out)
	return out
}

func (b *benches) history(ref string) (out models.BenchmarkHistory) {
	b.t.Helper()
	b.ok(http.MethodGet, "/benchmarks/"+ref+"/history", nil, http.StatusOK, &out)
	return out
}

func (b *benches) patch(ref string, body fields) (out models.BenchmarkStatus) {
	b.t.Helper()
	b.ok(http.MethodPatch, "/benchmarks/"+ref, body, http.StatusOK, &out)
	return out
}

// firstRun is when the first run of every test was measured. Each later one is
// an hour after the one before.
var firstRun = time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)

func (b *benches) runBody(results ...fields) fields {
	b.sent++
	return fields{"run_key": fmt.Sprintf("job-%d", b.sent), "environment": "production", "version": fmt.Sprintf("commit%d", b.sent),
		"measured_at": firstRun.Add(time.Duration(b.sent) * time.Hour), "results": results}
}

func (b *benches) store(body fields) (out models.BenchmarkRunDetail) {
	b.t.Helper()
	b.ok(http.MethodPost, "/benchmark-runs", body, http.StatusCreated, &out)
	return out
}

func (b *benches) run(results ...fields) models.BenchmarkRunDetail {
	b.t.Helper()
	return b.store(b.runBody(results...))
}

func samples(value float64, n int) fields { return fields{"value": value, "samples": n} }

// timed is a timed result with samples enough.
func timed(key string, first, second float64) fields {
	return fields{"key": key, "method": 1, "first": samples(first, 20), "second": samples(second, 20)}
}

func once(key string, value float64) fields {
	return fields{"key": key, "method": 1, "first": fields{"value": value}}
}

// A file of definitions may say the method, which a new benchmark starts at.
func TestDefiningWithAMethod(t *testing.T) {
	b := newTestServer(t).newBenches()
	if got := b.define("read", "timed", fields{"method": 1}); got.Method != 1 {
		t.Errorf("method %d", got.Method)
	}
	b.refused(http.MethodPost, "/benchmarks", fields{"key": "size", "name": "N", "area": "A", "unit": "kB", "better": "lower", "kind": "exact", "how": "h", "method": 2},
		http.StatusBadRequest, "BAD_REQUEST", "method: a new benchmark starts at method 1")
}

func (b *benches) expect(ref string, state models.BenchmarkState) models.BenchmarkStatus {
	b.t.Helper()
	got := b.get(ref)
	if got.State != state {
		b.t.Errorf("%s is %s, want %s (baseline %+v, latest %+v)", ref, got.State, state, got.Baseline, got.Latest)
	}
	return got
}

func TestDefineABenchmark(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	read := b.define("ticket-read", "timed")
	size := b.define("script-size", "exact", fields{"area": "Pages", "unit": "bytes"})
	seen := b.define("api-p95", "observed", fields{"target": 300, "reason": "what people notice"})
	if !strings.HasSuffix(read.DisplayID, "-B1") || !strings.HasSuffix(size.DisplayID, "-B2") || !strings.HasSuffix(seen.DisplayID, "-B3") {
		t.Errorf("references %s %s %s", read.DisplayID, size.DisplayID, seen.DisplayID)
	}
	if read.LimitPercent != 15 || size.LimitPercent != 5 || seen.LimitPercent != 15 {
		t.Errorf("limits %v %v %v, want 15, 5 and 15", read.LimitPercent, size.LimitPercent, seen.LimitPercent)
	}
	if read.Method != 1 || !read.Active || read.State != models.BenchmarkNew || read.Target != nil || read.Environment != "" {
		t.Errorf("a new benchmark is %+v", read)
	}
	if *seen.Target != 300 || seen.TargetApproved || seen.TargetReason != "what people notice" {
		t.Errorf("a proposed target is %+v", seen)
	}

	// By reference in any case, without the code, by key and by UUID.
	for _, ref := range []string{read.DisplayID, strings.ToLower(read.DisplayID), "B1", "ticket-read", read.ID.String()} {
		if got := b.get(ref); got.ID != read.ID {
			t.Errorf("%s named %s", ref, got.Key)
		}
	}
	other := ts.newBenches()
	other.define("ticket-read", "timed") // a key is the project's own
	for _, ref := range []string{"nothing", "B9", read.DisplayID, read.ID.String(), uuid.NewString()} {
		other.refused(http.MethodGet, "/benchmarks/"+ref, nil, http.StatusNotFound, "NOT_FOUND")
	}

	b.refused(http.MethodPost, "/benchmarks", benchmarkBody("ticket-read", "timed"), http.StatusConflict, "DUPLICATE_BENCHMARK_KEY", "ticket-read")
	if next := b.define("fourth", "timed"); !strings.HasSuffix(next.DisplayID, "-B4") {
		t.Errorf("a refused benchmark used up a number: %s", next.DisplayID)
	}
	for says, more := range map[string]fields{
		"key: is required":            {"key": " "},
		"key: must start":             {"key": "Ticket Read"},
		"key: must not look":          {"key": "b7"},
		"name: is required":           {"name": ""},
		"area: is required":           {"area": " "},
		"unit: is required":           {"unit": ""},
		"how: is required":            {"how": ""},
		"better: is required":         {"better": ""},
		"kind: is required":           {"kind": ""},
		"kind: \"slow\" is not a":     {"kind": "slow"},
		"limit_percent: must be from": {"limit_percent": -1},
		"limit_percent: must be fro":  {"limit_percent": 1001, "approved_by": "Ada"},
		"target: must be from 0 to 1": {"target": -1},
		"reason: is required":         {"target": 10},
		"key: must be 100":            {"key": strings.Repeat("k", 101)},
		"agent_id: must be 255":       {"agent_id": strings.Repeat("a", 256)},
	} {
		b.refused(http.MethodPost, "/benchmarks", benchmarkBody("other", "timed", more), http.StatusBadRequest, "BAD_REQUEST", says)
	}

	var list []models.BenchmarkStatus
	if total := b.send(http.MethodGet, "/benchmarks?per_page=3", nil).expectStatus(t, http.StatusOK).decodeItems(t, &list); total != 4 || len(list) != 3 {
		t.Fatalf("%d of %d benchmarks", len(list), total)
	}
	if list[0].Key != "ticket-read" || list[1].Key != "api-p95" || list[2].Key != "fourth" {
		t.Errorf("by area and number: %s %s %s", list[0].Key, list[1].Key, list[2].Key)
	}
}

// The baseline is the median of the first three runs, and stays where it is.
func TestTheBaselineIsTheMedianOfTheFirstThreeRuns(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("size", "exact")
	first := b.run(timed("read", 30, 28), once("size", 100))
	second := b.run(timed("read", 20, 50), once("size", 103))
	if got := b.expect("read", models.BenchmarkNew); got.ComparedRuns != 2 || got.Baseline != nil || *got.Latest.Value != 20 {
		t.Errorf("after two runs: %+v", got)
	}
	// Not compared, so not counted.
	b.run(fields{"key": "read", "method": 1, "error": "no answer"}, fields{"key": "size", "method": 1, "error": "no build"})
	third := b.run(timed("read", 24, 25), once("size", 101))

	// 28, 20 and 24: the better of each two.
	got := b.expect("read", models.BenchmarkSteady)
	if got.Baseline == nil || got.Baseline.Value != 24 || got.ComparedRuns != 3 || *got.ChangePercent != 0 {
		t.Fatalf("after three runs: %+v", got)
	}
	if ids := got.Baseline.RunIDs; len(ids) != 3 || ids[0] != first.ID || ids[1] != second.ID || ids[2] != third.ID {
		t.Errorf("made from %v", ids)
	}
	if size := b.expect("size", models.BenchmarkSteady); size.Baseline.Value != 101 {
		t.Errorf("an exact number's baseline is %+v", size.Baseline)
	}
	h := b.history("read")
	if len(h.Changes) != 1 || h.Changes[0].Field != "baseline" || h.Changes[0].OldValue != nil || h.Changes[0].NewValue != 24.0 ||
		h.Changes[0].Environment != "production" || h.Changes[0].ApprovedBy != "" || h.Changes[0].EnteredBy == "" {
		t.Errorf("recorded as %+v", h.Changes)
	}

	// A fourth run, one from before the first, and voiding one of the three.
	b.run(timed("read", 25, 25))
	b.store(with(b.runBody(timed("read", 90, 90)), fields{"measured_at": firstRun.Add(-time.Hour)}))
	b.ok(http.MethodPost, "/benchmark-runs/"+second.ID.String()+"/void", fields{"reason": "the cache was off", "approved_by": "Ada"}, http.StatusOK, &models.BenchmarkRunDetail{})
	if got := b.expect("read", models.BenchmarkSteady); got.Baseline.Value != 24 || *got.Latest.Value != 25 {
		t.Errorf("the baseline moved, or a run is not ordered by when it was measured: %+v %+v", got.Baseline, got.Latest)
	}
}

// Each run is 2 % slower than the one before. Compared with the last run, or
// with an average of the last few, none of them would ever be worse.
func TestASlowDeclineEndsAsWorse(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	value, turned := 100.0, 0
	for run := 1; run <= 12; run++ {
		b.run(timed("read", value, value*1.01))
		switch state := b.get("read").State; {
		case run < 3 && state != models.BenchmarkNew, run >= 3 && state != models.BenchmarkSteady && state != models.BenchmarkWorse:
			t.Fatalf("after run %d it is %s", run, state)
		case state == models.BenchmarkWorse && turned == 0:
			turned = run
		case state != models.BenchmarkWorse && turned != 0:
			t.Errorf("worse at run %d and %s at run %d", turned, state, run)
		}
		value *= 1.02
	}
	// The baseline is the second run's, 102. 1.02 to the 8th is over 1.15.
	if got := b.expect("read", models.BenchmarkWorse); turned != 10 || math.Abs(got.Baseline.Value-102) > 1e-9 {
		t.Errorf("worse from run %d, baseline %v; want run 10 and 102", turned, got.Baseline.Value)
	}
}

// A timed result is worse only when both measurements are.
func TestBothMeasurementsMustBeWorse(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("rate", "timed", fields{"better": "higher", "unit": "per second"})
	for range 3 {
		b.run(timed("read", 100, 100), timed("rate", 100, 100))
	}
	for _, c := range []struct {
		first, second float64
		read, rate    models.BenchmarkState
	}{
		{200, 110, models.BenchmarkSteady, models.BenchmarkSteady},
		{110, 200, models.BenchmarkSteady, models.BenchmarkSteady},
		{200, 116, models.BenchmarkWorse, models.BenchmarkImproved},
		{115, 115, models.BenchmarkSteady, models.BenchmarkSteady}, // at the limit, not over it
		{80, 90, models.BenchmarkSteady, models.BenchmarkSteady},
		{80, 84, models.BenchmarkImproved, models.BenchmarkWorse},
	} {
		run := b.run(timed("read", c.first, c.second), timed("rate", c.first, c.second))
		b.expect("read", c.read)
		b.expect("rate", c.rate)
		for _, res := range run.Results {
			want := min(c.first, c.second)
			if res.Key == "rate" {
				want = max(c.first, c.second)
			}
			if *res.Value != want || !res.Compared {
				t.Errorf("%s of %v and %v counts as %v", res.Key, c.first, c.second, *res.Value)
			}
		}
	}
}

// A run may hold only some of the benchmarks. It says nothing about the others:
// each stands by its own newest result, and its own first three make its
// baseline.
func TestARunOfOneBenchmarkLeavesTheOthers(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("tokens", "exact")
	full := func(read, tokens float64) { b.run(timed("read", read, read), once("tokens", tokens)) }
	full(100, 10)
	b.run(once("tokens", 20))
	full(110, 30)

	// Three results of one, two of the other.
	if got := b.expect("tokens", models.BenchmarkWorse); got.ComparedRuns != 3 || got.Baseline == nil || got.Baseline.Value != 20 {
		t.Errorf("tokens: %+v", got)
	}
	if got := b.expect("read", models.BenchmarkNew); got.ComparedRuns != 2 || got.Baseline != nil || *got.Latest.Value != 110 {
		t.Errorf("read counted a run it is not in: %+v", got)
	}
	full(120, 20)
	if got := b.expect("read", models.BenchmarkSteady); got.Baseline == nil || got.Baseline.Value != 110 {
		t.Errorf("read: %+v", got)
	}
	full(200, 20)
	b.run(once("tokens", 20))
	for _, path := range []string{"/benchmarks", "/benchmarks?environment=production"} {
		var list []models.BenchmarkStatus
		b.send(http.MethodGet, path, nil).expectStatus(t, http.StatusOK).decodeItems(t, &list)
		if read, tokens := list[0], list[1]; read.State != models.BenchmarkWorse || *read.Latest.Value != 200 || read.Environment != "production" || tokens.State != models.BenchmarkSteady {
			t.Errorf("%s after a run of tokens alone: read is %s, %+v; tokens is %s", path, read.State, read.Latest, tokens.State)
		}
	}
}

// An exact number needs one measurement, and has a limit of 5 %.
func TestAnExactNumberIsMeasuredOnce(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("size", "exact")
	for range 3 {
		b.run(once("size", 1000))
	}
	b.run(once("size", 1050))
	b.expect("size", models.BenchmarkSteady)
	b.run(once("size", 1051))
	b.expect("size", models.BenchmarkWorse)
}

// Results with too few samples are stored and not compared: the state stays
// with the last one that was.
func TestTooFewSamplesAreNotCompared(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("wait", "observed")
	b.define("read", "timed")
	events := func(value float64, n int) fields {
		return fields{"key": "wait", "method": 1, "first": samples(value, n)}
	}
	few := b.run(events(900, 4), fields{"key": "read", "method": 1, "first": samples(900, 4), "second": samples(900, 20)})
	if few.Results[0].Compared || few.Results[1].Compared || *few.Results[0].Value != 900 {
		t.Errorf("stored as %+v", few.Results)
	}
	for range 3 {
		b.run(events(100, 5), timed("read", 100, 100))
	}
	if got := b.expect("wait", models.BenchmarkSteady); got.Baseline.Value != 100 || got.Judged != nil {
		t.Errorf("four events made a baseline: %+v, judged %+v", got.Baseline, got.Judged)
	}
	b.run(events(900, 4), fields{"key": "read", "method": 1, "first": samples(900, 20), "second": samples(900, 4)})
	for _, key := range []string{"wait", "read"} {
		got := b.expect(key, models.BenchmarkSteady)
		if *got.Latest.Value != 900 || got.Latest.Compared || got.Judged == nil || *got.Judged.Value != 100 || got.ComparedRuns != 3 {
			t.Errorf("%s: latest %+v, judged %+v", key, got.Latest, got.Judged)
		}
	}
	b.run(events(900, 5))
	b.expect("wait", models.BenchmarkWorse)
	b.expect("read", models.BenchmarkSteady) // the newest run has nothing about it
}

func TestAFailedRun(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed", fields{"target": 90, "reason": "r", "approved_by": "Ada"})
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	if got := b.expect("read", models.BenchmarkSteady); !got.OverTarget {
		t.Error("over target and steady at once")
	}
	run := b.run(fields{"key": "read", "method": 1, "error": "the page did not load"})
	if run.FailedCount != 1 || run.ResultCount != 1 || run.Results[0].Value != nil {
		t.Errorf("stored as %+v", run)
	}
	if got := b.expect("read", models.BenchmarkFailed); got.Latest.Error != "the page did not load" || got.OverTarget || got.ChangePercent != nil {
		t.Errorf("failed: %+v", got)
	}
	b.run(timed("read", 100, 100))
	b.expect("read", models.BenchmarkSteady)
}

func TestARunSentTwiceIsStoredOnce(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	body := with(b.runBody(timed("read", 30, 28)), fields{"note": "after the deployment"})
	body["results"].([]fields)[0]["data_size"] = fields{"count": 1151, "of": "tickets"}
	body["results"].([]fields)[0]["first"] = fields{"value": 30, "samples": 20, "low": 24, "high": 61.2}
	first := b.store(body)
	res := first.Results[0]
	if first.RunKey != "job-1" || first.Version != "commit1" || first.Note != "after the deployment" || first.SentBy == "" ||
		!first.MeasuredAt.Equal(firstRun.Add(time.Hour)) || *res.DataSize != (models.BenchmarkDataSize{Count: 1151, Of: "tickets"}) ||
		*res.First.Low != 24 || *res.First.High != 61.2 || res.Second.Low != nil {
		t.Errorf("stored as %+v, %+v", first, res)
	}

	// Again, when the benchmark has gone on to another method, and with other content.
	b.patch("read", fields{"method": 2, "reason": "another query", "approved_by": "Ada"})
	for _, again := range []fields{body, with(body, fields{"version": "other"})} {
		var stored models.BenchmarkRunDetail
		b.ok(http.MethodPost, "/benchmark-runs", again, http.StatusOK, &stored)
		if stored.ID != first.ID || stored.Version != "commit1" || len(stored.Results) != 1 {
			t.Errorf("answered with %+v", stored)
		}
	}

	// Ten at once.
	body = with(b.runBody(timed("read", 30, 28)))
	body["results"].([]fields)[0]["method"] = 2
	var created sync.Map
	var wait sync.WaitGroup
	for i := range 10 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			created.Store(i, b.send(http.MethodPost, "/benchmark-runs", body).Status)
		}()
	}
	wait.Wait()
	count := map[any]int{}
	created.Range(func(_, status any) bool { count[status]++; return true })
	if count[http.StatusCreated] != 1 || count[http.StatusOK] != 9 {
		t.Errorf("ten at once: %v", count)
	}
	var runs []models.BenchmarkRun
	if total := b.send(http.MethodGet, "/benchmark-runs", nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs); total != 2 || runs[1].ID != first.ID {
		t.Errorf("%d runs: %+v", total, runs)
	}
}

func TestARunThatCannotBeUsedIsRefusedWhole(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("size", "exact")
	b.define("wait", "observed")
	good := timed("read", 1, 1)
	old := with(once("size", 1), fields{"method": 7})
	b.refused(http.MethodPost, "/benchmark-runs", b.runBody(good, old, once("lost", 1), once("gone", 1)), http.StatusBadRequest, "BAD_REQUEST",
		"size is at method 1 and the run has method 7", `no benchmark "lost"`, `no benchmark "gone"`)
	for says, results := range map[string][]fields{
		"results: is required":       {},
		"read is there twice":        {good, good},
		"needs both first and sec":   {{"key": "read", "method": 1, "first": samples(1, 20)}},
		"needs first, or an error":   {{"key": "read", "method": 1}},
		"is exact, and is measure":   {with(once("size", 1), fields{"second": samples(1, 1)})},
		"is observed, and needs s":   {once("wait", 1)},
		"not both":                   {with(good, fields{"error": "e"})},
		"from 0 to 1000000000000000": {once("size", -1)},
		"samples must be from":       {{"key": "wait", "method": 1, "first": samples(1, -1)}},
		"low is above high":          {{"key": "size", "method": 1, "first": fields{"value": 1, "low": 3, "high": 2}}},
		"data_size needs":            {with(good, fields{"data_size": fields{"count": 3, "of": ""}})},
		"data_size.of: must be":      {with(good, fields{"data_size": fields{"count": 3, "of": strings.Repeat("x", 101)}})},
		"error: must be 2000":        {{"key": "read", "method": 1, "error": strings.Repeat("x", 2001)}},
	} {
		b.refused(http.MethodPost, "/benchmark-runs", b.runBody(results...), http.StatusBadRequest, "BAD_REQUEST", says)
	}
	for says, more := range map[string]fields{
		"run_key: is required":     {"run_key": " "},
		"run_key: must be 255":     {"run_key": strings.Repeat("x", 256)},
		"environment: is required": {"environment": ""},
		"version: is required":     {"version": ""},
		"measured_at: is required": {"measured_at": nil},
		"measured_at: is before 2": {"measured_at": "0000-01-01T00:00:00Z"},
		"is before 2000-01-01":     {"measured_at": "1999-12-31T23:59:59Z"},
		"measured_at: is in the f": {"measured_at": time.Now().Add(time.Hour)},
	} {
		b.refused(http.MethodPost, "/benchmark-runs", with(b.runBody(good), more), http.StatusBadRequest, "BAD_REQUEST", says)
	}
	if total := b.send(http.MethodGet, "/benchmark-runs", nil).decodeItems(t, &[]models.BenchmarkRun{}); total != 0 {
		t.Errorf("%d refused runs were stored", total)
	}
}

func TestVoidingARun(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	bad := b.run(timed("read", 300, 300))
	b.expect("read", models.BenchmarkWorse)
	path := "/benchmark-runs/" + bad.ID.String()
	b.refused(http.MethodPost, path+"/void", fields{"reason": " "}, http.StatusBadRequest, "BAD_REQUEST", "reason: is required")

	var voided models.BenchmarkRunDetail
	b.ok(http.MethodPost, path+"/void", fields{"reason": "another test ran", "agent_id": "lead", "approved_by": "Ada"}, http.StatusOK, &voided)
	if voided.VoidedAt == nil || voided.VoidReason != "another test ran" || voided.VoidedBy != "lead" || voided.VoidApprovedBy != "Ada" || voided.Results[0].Compared {
		t.Errorf("voided: %+v", voided)
	}
	b.expect("read", models.BenchmarkSteady)
	b.ok(http.MethodPost, path+"/void", fields{"reason": "a second reason"}, http.StatusOK, &voided)
	if voided.VoidReason != "another test ran" {
		t.Errorf("voided twice: %+v", voided)
	}
	// It stays to be seen.
	if h := b.history("read"); len(h.Results) != 4 || h.Results[0].Run.VoidedAt == nil || h.Results[0].Compared || !h.Results[1].Compared {
		t.Errorf("history: %+v", h.Results)
	}

	other := ts.newBenches()
	for _, call := range []func(path string, status int, code string){
		func(path string, status int, code string) {
			other.refused(http.MethodGet, path, nil, status, code)
		},
		func(path string, status int, code string) {
			other.refused(http.MethodPost, path+"/void", fields{"reason": "r"}, status, code)
		},
	} {
		call(path, http.StatusNotFound, "NOT_FOUND")
		call("/benchmark-runs/first", http.StatusBadRequest, "BAD_REQUEST")
	}
}

// Older measurements are shown and never compared.
func TestHistoryIsNeverCompared(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for i := range 4 {
		old := b.store(with(b.runBody(fields{"key": "read", "method": 9, "first": fields{"value": 500}}), fields{"history": true}))
		if !old.History || old.Results[0].Compared || *old.Results[0].Value != 500 || old.Results[0].Method != 9 {
			t.Fatalf("history %d is %+v", i, old)
		}
	}
	b.refused(http.MethodPost, "/benchmark-runs", with(b.runBody(fields{"key": "read", "method": 0, "first": fields{"value": 5}}), fields{"history": true}),
		http.StatusBadRequest, "BAD_REQUEST", "read has no method")
	got := b.expect("read", models.BenchmarkNew)
	if got.Latest != nil || got.Environment != "" || len(got.Environments) != 1 {
		t.Errorf("with history alone: %+v", got)
	}
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	// Newer than every run, and with the current method.
	b.store(with(b.runBody(timed("read", 900, 900)), fields{"history": true}))
	if got := b.expect("read", models.BenchmarkSteady); got.Baseline.Value != 100 || *got.Latest.Value != 100 {
		t.Errorf("history counted: %+v", got)
	}
	old := b.history("read").Results[0].Run.ID
	b.refused(http.MethodPost, "/benchmarks/read/baseline", fields{"run_id": old, "reason": "r", "approved_by": "Ada"}, http.StatusBadRequest, "BAD_REQUEST", "run_id: the run has no result")
}

// Each environment has a baseline and a state of its own.
func TestEnvironmentsAreNotCompared(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	in := func(environment string, value float64) {
		b.store(with(b.runBody(timed("read", value, value)), fields{"environment": environment}))
	}
	for range 3 {
		in("production", 100)
	}
	in("heavy", 900)
	got := b.expect("read", models.BenchmarkNew) // in that of the newest run
	if got.Environment != "heavy" || fmt.Sprint(got.Environments) != "[heavy production]" || got.ComparedRuns != 1 {
		t.Errorf("%+v", got)
	}
	got = b.expect("read?environment=production", models.BenchmarkSteady)
	if got.Environment != "production" || got.Baseline.Value != 100 || got.ComparedRuns != 3 {
		t.Errorf("%+v", got)
	}
	b.expect("read?environment=elsewhere", models.BenchmarkNew)
	var list []models.BenchmarkStatus
	b.send(http.MethodGet, "/benchmarks?environment=production", nil).expectStatus(t, http.StatusOK).decodeItems(t, &list)
	if list[0].State != models.BenchmarkSteady {
		t.Errorf("listed as %+v", list[0])
	}
	if h := b.history("read"); len(h.Results) != 4 {
		t.Errorf("history of all environments has %d results", len(h.Results))
	}
	var h models.BenchmarkHistory
	b.ok(http.MethodGet, "/benchmarks/read/history?environment=heavy", nil, http.StatusOK, &h)
	if len(h.Results) != 1 || len(h.Baselines) != 0 || len(h.Changes) != 0 {
		t.Errorf("history of heavy: %+v", h)
	}
	b.ok(http.MethodGet, "/benchmarks/read/history?limit=2", nil, http.StatusOK, &h)
	if len(h.Results) != 2 || len(h.Baselines) != 1 || *h.Results[0].Value != 900 {
		t.Errorf("history of two: %+v", h)
	}
	var runs []models.BenchmarkRun
	if total := b.send(http.MethodGet, "/benchmark-runs?environment=production&per_page=2", nil).decodeItems(t, &runs); total != 3 || len(runs) != 2 || runs[0].RunKey != "job-3" {
		t.Errorf("%d runs in production: %+v", total, runs)
	}
}

// Anything stricter is free, anything looser needs who approved it, and both
// names are kept.
func TestLooserNeedsApproval(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("rate", "timed", fields{"better": "higher"})
	for range 3 {
		b.run(timed("read", 100, 100), timed("rate", 100, 100))
	}
	looser := func(path string, body fields, says string) {
		t.Helper()
		method := http.MethodPatch
		if strings.HasSuffix(path, "/baseline") {
			method = http.MethodPost
		}
		body = with(body, fields{"reason": "why"})
		b.refused(method, path, body, http.StatusForbidden, "APPROVAL_REQUIRED", says, "approved_by")
		b.refused(method, path, with(body, fields{"approved_by": " "}), http.StatusForbidden, "APPROVAL_REQUIRED")
		b.refused(method, path, with(body, fields{"approved_by": "Ada", "reason": ""}), http.StatusBadRequest, "BAD_REQUEST", "reason: is required")
		b.ok(method, path, with(body, fields{"approved_by": "Ada", "agent_id": "helper"}), http.StatusOK, &models.BenchmarkStatus{})
		key, _, _ := strings.Cut(strings.TrimPrefix(path, "/benchmarks/"), "/")
		if c := b.history(key).Changes[0]; c.ApprovedBy != "Ada" || c.EnteredBy != "helper" || c.Reason != "why" {
			t.Errorf("%s %v was recorded as %+v", path, body, c)
		}
	}
	stricter := func(path string, body fields) {
		t.Helper()
		method := http.MethodPatch
		if strings.HasSuffix(path, "/baseline") {
			method = http.MethodPost
		}
		b.refused(method, path, body, http.StatusBadRequest, "BAD_REQUEST", "reason: is required")
		b.ok(method, path, with(body, fields{"reason": "why"}), http.StatusOK, &models.BenchmarkStatus{})
		key, _, _ := strings.Cut(strings.TrimPrefix(path, "/benchmarks/"), "/")
		if c := b.history(key).Changes[0]; c.ApprovedBy != "" || c.EnteredBy == "" {
			t.Errorf("%s %v was recorded as %+v", path, body, c)
		}
	}

	stricter("/benchmarks/read", fields{"limit_percent": 10})
	looser("/benchmarks/read", fields{"limit_percent": 12}, "12 % in place of 10 %")
	looser("/benchmarks/read", fields{"active": false}, "switched off")
	stricter("/benchmarks/read", fields{"active": true})
	production := func(value float64) fields { return fields{"environment": "production", "value": value} }
	stricter("/benchmarks/read/baseline", production(90))
	looser("/benchmarks/read/baseline", production(95), "95 in place of 90 ms")
	stricter("/benchmarks/rate/baseline", production(110))
	looser("/benchmarks/rate/baseline", production(105), "105 in place of 110 ms")
	// Where there is none yet, the first runs make it.
	looser("/benchmarks/read/baseline", fields{"environment": "staging", "value": 50}, "no baseline in staging yet")

	// A wider limit than the kind's own, from the start.
	wide := benchmarkBody("wide", "exact", fields{"limit_percent": 6, "reason": "r"})
	b.refused(http.MethodPost, "/benchmarks", wide, http.StatusForbidden, "APPROVAL_REQUIRED", "6 % in place of 5 %")
	b.ok(http.MethodPost, "/benchmarks", with(wide, fields{"approved_by": "Ada"}), http.StatusCreated, &models.BenchmarkStatus{})
	b.define("narrow", "exact", fields{"limit_percent": 4, "reason": "it never varies"})

	// Nothing that was refused was stored, and the same value is no change.
	before := b.get("read")
	changes := len(b.history("read").Changes)
	b.patch("read", fields{"limit_percent": before.LimitPercent, "active": true, "name": "New name", "area": "Pages", "how": "bench.sh 2"})
	after := b.get("read")
	if after.Name != "New name" || after.Area != "Pages" || after.How != "bench.sh 2" || len(b.history("read").Changes) != changes {
		t.Errorf("renamed: %+v", after)
	}
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"reason": "r"}, http.StatusBadRequest, "BAD_REQUEST", "at least one of")
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"name": " "}, http.StatusBadRequest, "BAD_REQUEST", "name: is required")
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"name": strings.Repeat("x", 201)}, http.StatusBadRequest, "BAD_REQUEST", "name: must be 200")
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"limit_percent": -1}, http.StatusBadRequest, "BAD_REQUEST", "limit_percent")
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"target": -1}, http.StatusBadRequest, "BAD_REQUEST", "target")
	b.refused(http.MethodPatch, "/benchmarks/lost", fields{"name": "x"}, http.StatusNotFound, "NOT_FOUND")
}

// A target is a proposal until it is approved, and a proposal is not missed.
func TestATargetCountsOnceApproved(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.run(timed("read", 100, 120))
	target := func(value float64, more ...fields) models.BenchmarkStatus {
		t.Helper()
		return b.patch("read", with(fields{"target": value, "reason": "why"}, more...))
	}
	ada := fields{"approved_by": "Ada"}

	if got := target(90); got.TargetApproved || got.OverTarget || *got.Target != 90 {
		t.Errorf("proposed: %+v", got)
	}
	// A proposal may be changed to an easier one: nothing counted.
	if got := target(95); got.TargetApproved || got.OverTarget {
		t.Errorf("proposed again: %+v", got)
	}
	if got := target(95, ada); !got.TargetApproved || !got.OverTarget || got.TargetApprovedBy != "Ada" || got.TargetApprovedAt == nil || got.State != models.BenchmarkNew {
		t.Errorf("approved: %+v", got)
	}
	// Were a stricter one a proposal again, it would stop being missed.
	if got := target(80); !got.TargetApproved || !got.OverTarget || got.TargetApprovedBy != "Ada" {
		t.Errorf("stricter: %+v", got)
	}
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"target": 100, "reason": "r"}, http.StatusForbidden, "APPROVAL_REQUIRED", "100 in place of 80 ms")
	if got := target(100, ada); got.OverTarget { // the better of 100 and 120
		t.Errorf("met: %+v", got)
	}
	var made []string
	for _, c := range b.history("read").Changes {
		made = append([]string{fmt.Sprint(c.OldValue, c.NewValue, c.ApprovedBy)}, made...)
	}
	if got := strings.Join(made, ", "); got != "<nil> 90, 90 95, 95 95Ada, 95 80, 80 100Ada" {
		t.Errorf("recorded as %s", got)
	}
}

// A new method starts a new baseline, which would hide a slowdown.
func TestANewMethodStartsANewBaseline(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"method": 0, "reason": "r"}, http.StatusBadRequest, "BAD_REQUEST", "only goes up")
	got := b.patch("read", fields{"method": 2, "reason": "another query"})
	if got.State != models.BenchmarkNew || got.Baseline != nil || got.Latest != nil || got.ComparedRuns != 0 || got.Method != 2 {
		t.Errorf("with a new method: %+v", got)
	}
	b.refused(http.MethodPost, "/benchmark-runs", b.runBody(timed("read", 1, 1)), http.StatusBadRequest, "BAD_REQUEST", "read is at method 2 and the run has method 1")
	second := func(value float64) fields { return with(timed("read", value, value), fields{"method": 2}) }
	for range 3 {
		b.run(second(50))
	}
	if got := b.expect("read", models.BenchmarkSteady); got.Baseline.Value != 50 || got.Baseline.Method != 2 {
		t.Errorf("baseline %+v", got.Baseline)
	}
	if h := b.history("read"); len(h.Baselines) != 2 || len(h.Results) != 6 {
		t.Errorf("%d baselines and %d results are kept", len(h.Baselines), len(h.Results))
	}

	// While it is worse, also behind a failed run and in another environment.
	b.run(second(90))
	b.run(fields{"key": "read", "method": 2, "error": "e"})
	b.store(with(b.runBody(second(1)), fields{"environment": "staging"}))
	up := fields{"method": 3, "reason": "r"}
	b.refused(http.MethodPatch, "/benchmarks/read", up, http.StatusForbidden, "APPROVAL_REQUIRED", "worse or over target in production")
	b.patch("read", with(up, fields{"approved_by": "Ada"}))
	// And while it misses its target.
	b.patch("read", fields{"target": 10, "reason": "r", "approved_by": "Ada"})
	b.run(with(timed("read", 20, 20), fields{"method": 3}))
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"method": 4, "reason": "r"}, http.StatusForbidden, "APPROVAL_REQUIRED")
}

func TestSettingABaseline(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("size", "exact")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	faster := b.run(timed("read", 60, 70))
	b.expect("read", models.BenchmarkImproved)
	var got models.BenchmarkStatus
	b.ok(http.MethodPost, "/benchmarks/read/baseline", fields{"run_id": faster.ID, "reason": "the new index"}, http.StatusOK, &got)
	if got.State != models.BenchmarkSteady || got.Baseline.Value != 60 || len(got.Baseline.RunIDs) != 1 || got.Baseline.RunIDs[0] != faster.ID {
		t.Errorf("from a run: %+v, %+v", got.State, got.Baseline)
	}
	h := b.history("read")
	if len(h.Baselines) != 2 || h.Baselines[0].ReplacedAt != nil || h.Baselines[1].ReplacedAt == nil || h.Baselines[1].Value != 100 {
		t.Errorf("baselines: %+v", h.Baselines)
	}
	if h.Changes[0].OldValue != 100.0 || h.Changes[0].NewValue != 60.0 {
		t.Errorf("change: %+v", h.Changes[0])
	}

	few := b.run(fields{"key": "read", "method": 1, "first": samples(1, 4), "second": samples(1, 4)})
	for says, body := range map[string]fields{
		"send either run_id or value":   {},
		"and not both":                  {"run_id": faster.ID, "value": 1},
		"environment: is required":      {"value": 1},
		"value: must be from 0 to 1":    {"value": -1, "environment": "production"},
		"run_id: the project has no":    {"run_id": uuid.New()},
		"run_id: the run has no result": {"run_id": few.ID},
		"environment: the run is of":    {"run_id": faster.ID, "environment": "staging"},
		"environment: must be 100":      {"value": 1, "environment": strings.Repeat("x", 101)},
	} {
		b.refused(http.MethodPost, "/benchmarks/read/baseline", with(body, fields{"reason": "r"}), http.StatusBadRequest, "BAD_REQUEST", says)
	}
	b.refused(http.MethodPost, "/benchmarks/size/baseline", fields{"run_id": faster.ID, "reason": "r"}, http.StatusBadRequest, "BAD_REQUEST", "run_id")
	b.refused(http.MethodPost, "/benchmarks/lost/baseline", fields{"run_id": faster.ID, "reason": "r"}, http.StatusNotFound, "NOT_FOUND")
}

// Somebody signed in approves in their own name, and is a Project Admin.
func TestWhoApprovesABenchmarkInTheWebUI(t *testing.T) {
	s := newSignInServer(t)
	p := s.newProject()
	contributor, _ := s.member(p, "contributor")
	admin, _ := s.member(p, "admin")
	base := "/api/v1/projects/" + p.Slug + "/benchmarks"
	contributor.send(http.MethodPost, base, benchmarkBody("read", "timed"), nil).expectStatus(t, http.StatusCreated)
	wider := fields{"limit_percent": 20, "reason": "r", "approved_by": "Grace"}
	for _, call := range []struct {
		method, path string
		body         fields
	}{
		{http.MethodPatch, "/read", wider},
		{http.MethodPost, "", with(benchmarkBody("other", "timed"), wider)},
		{http.MethodPost, "/read/baseline", fields{"value": 1, "environment": "production", "reason": "r", "approved_by": "Grace"}},
	} {
		if code := contributor.send(call.method, base+call.path, call.body, nil).expectStatus(t, http.StatusForbidden).errorCode(t); code != "ROLE_REQUIRED" {
			t.Errorf("%s %s: %s", call.method, call.path, code)
		}
	}
	// A personal key never does a Project Admin's work, whoever's it is.
	for who, mine := range map[string]string{"contributor": contributor.personalKey(p, nil).Secret, "admin": admin.personalKey(p, nil).Secret} {
		if resp := s.do(http.MethodPatch, base+"/read", mine, wider); resp.Status != http.StatusForbidden || resp.errorCode(t) != "SIGN_IN_REQUIRED" {
			t.Errorf("the %s's personal key: %d %s", who, resp.Status, resp.Body)
		}
		s.do(http.MethodPatch, base+"/read", mine, fields{"target": 5, "reason": "a proposal"}).expectStatus(t, http.StatusOK)
	}
	admin.send(http.MethodPatch, base+"/read", wider, nil).expectStatus(t, http.StatusOK)
	var h models.BenchmarkHistory
	admin.send(http.MethodGet, base+"/read/history", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &h)
	if c := h.Changes[0]; c.ApprovedBy == "Grace" || c.ApprovedBy != c.EnteredBy {
		t.Errorf("recorded as %+v", c)
	}
}

// With nobody signed in, the web UI approves as it decides a gate: with an owner
// key, which the page asks for. An agent key enters what the owner told it.
func TestApprovingWithNobodySignedIn(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug
	browser := func(key, method, path string, body fields) *apiResponse {
		return ts.doWithHeaders(method, base+path, key, body, ts.browserHeaders())
	}
	browser("", http.MethodPost, "/benchmarks", benchmarkBody("read", "timed")).expectStatus(t, http.StatusCreated)
	var run models.BenchmarkRunDetail
	browser("", http.MethodPost, "/benchmark-runs", sampleRun(timed("read", 1, 1))).expectStatus(t, http.StatusCreated).decodeData(t, &run)
	approval := fields{"reason": "r", "approved_by": "Ada"}
	calls := []struct {
		method, path string
		body         fields
		status       int
	}{
		{http.MethodPatch, "/benchmarks/read", with(approval, fields{"limit_percent": 20}), http.StatusOK},
		{http.MethodPost, "/benchmarks", with(benchmarkBody("other", "timed"), approval, fields{"target": 3}), http.StatusCreated},
		{http.MethodPost, "/benchmarks/read/baseline", with(approval, fields{"value": 1, "environment": "production"}), http.StatusOK},
		{http.MethodPost, "/benchmark-runs/" + run.ID.String() + "/void", approval, http.StatusOK},
	}
	for _, c := range calls {
		if resp := browser("", c.method, c.path, c.body); resp.Status != http.StatusForbidden || resp.errorCode(t) != "OWNER_KEY_REQUIRED" {
			t.Errorf("%s %s with nobody signed in: %d %s", c.method, c.path, resp.Status, resp.Body)
		}
	}
	owner := ts.newOwnerKey(p, "owner")
	for _, c := range calls {
		browser(owner, c.method, c.path, c.body).expectStatus(t, c.status)
	}
	ts.do(http.MethodPatch, base+"/benchmarks/read", p.APIKey, with(approval, fields{"limit_percent": 30})).expectStatus(t, http.StatusOK)
}

// Voiding must not do what raising the method or the baseline is refused.
func TestVoidingWhatLooksBadNeedsApproval(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	void := func(run models.BenchmarkRunDetail) string { return "/benchmark-runs/" + run.ID.String() + "/void" }
	why := fields{"reason": "r"}
	free := func(run models.BenchmarkRunDetail) {
		t.Helper()
		b.ok(http.MethodPost, void(run), why, http.StatusOK, &models.BenchmarkRunDetail{})
	}
	refused := func(run models.BenchmarkRunDetail, says string) {
		t.Helper()
		b.refused(http.MethodPost, void(run), why, http.StatusForbidden, "APPROVAL_REQUIRED", says)
		var is models.BenchmarkRunDetail
		b.ok(http.MethodGet, "/benchmark-runs/"+run.ID.String(), nil, http.StatusOK, &is)
		if is.VoidedAt != nil {
			t.Error("a refused voiding was stored")
		}
	}
	read := func(value float64) models.BenchmarkRunDetail { return b.run(timed("read", value, value)) }

	// Before there is a baseline a result counts towards it.
	first := read(100)
	refused(first, "from before there is a baseline in production")
	failed := b.run(fields{"key": "read", "method": 1, "error": "e"})
	few := b.run(fields{"key": "read", "method": 1, "first": samples(1, 1), "second": samples(1, 1)})
	old := b.store(with(b.runBody(timed("read", 1, 1)), fields{"history": true}))
	free(failed)
	free(few)
	free(old)
	read(100)
	steady := read(100)
	free(steady) // the baseline stays

	// It ends a slowdown, or eases it.
	some := read(200)
	free(read(100)) // which hid it
	most := read(300)
	refused(most, "read is worse or over target in production")
	b.run(fields{"key": "read", "method": 1, "error": "e"})
	refused(most, "read is worse") // behind a failed run too
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"method": 2, "reason": "r"}, http.StatusForbidden, "APPROVAL_REQUIRED")
	free(some) // the state does not come from it
	var voided models.BenchmarkRunDetail
	b.ok(http.MethodPost, void(most), fields{"reason": "r", "approved_by": "Ada", "agent_id": "helper"}, http.StatusOK, &voided)
	if voided.VoidApprovedBy != "Ada" || voided.VoidedBy != "helper" {
		t.Errorf("kept as %+v", voided)
	}
	var runs []models.BenchmarkRun
	b.send(http.MethodGet, "/benchmark-runs", nil).decodeItems(t, &runs)
	if !slices.ContainsFunc(runs, func(r models.BenchmarkRun) bool { return r.ID == most.ID && r.VoidApprovedBy == "Ada" }) {
		t.Error("the list of runs does not show the approval")
	}

	// A missed target counts the same, and so does any benchmark of the run.
	b.define("size", "exact")
	b.patch("read", fields{"target": 90, "reason": "r", "approved_by": "Ada"})
	read(80)
	both := b.run(timed("read", 95, 95))
	refused(both, "over target")
	// One that makes it look no better is free: the result before is as bad.
	again := read(95)
	free(again)
	b.patch("read", fields{"target": 99, "reason": "r", "approved_by": "Ada"})
	free(both)
	read(50)
	refused(b.run(timed("read", 50, 50), once("size", 1)), "size from before there is a baseline")
}

// What an earlier method ended with is what shows the decline that a new one
// hid, so taking it away takes an approval.
func TestVoidingWhatAnEarlierMethodEndedWithNeedsApproval(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	last := b.run(timed("read", 114, 114))
	b.patch("read", fields{"method": 2, "reason": "another query"})
	void := "/benchmark-runs/" + last.ID.String() + "/void"
	b.refused(http.MethodPost, void, fields{"reason": "r"}, http.StatusForbidden, "APPROVAL_REQUIRED", "read by its earlier method 1")
	if got := b.get("read"); math.Abs(*got.Earlier[0].ChangePercent-14) > 1e-6 {
		t.Errorf("the decline is %v", got.Earlier[0])
	}
	b.ok(http.MethodPost, void, fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &last)
}

// Raising the method passes over results that were to make the first baseline.
func TestANewMethodBeforeABaselineNeedsApproval(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.patch("read", fields{"method": 2, "reason": "nothing was measured yet"})
	b.run(fields{"key": "read", "method": 2, "error": "no login"})
	b.patch("read", fields{"method": 3, "reason": "nothing was compared yet"})
	b.run(with(timed("read", 100, 100), fields{"method": 3}))
	up := fields{"method": 4, "reason": "r"}
	b.refused(http.MethodPatch, "/benchmarks/read", up, http.StatusForbidden, "APPROVAL_REQUIRED", "results in production from before there is a baseline")
	b.patch("read", with(up, fields{"approved_by": "Ada"}))
}

// Of two equally bad runs one may be voided freely, because the other shows the
// same. Voided at once, one of the two requests has to see that.
func TestTwoBadRunsVoidedAtOnce(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	for round := range 8 {
		runs := []models.BenchmarkRunDetail{b.run(timed("read", 200, 200)), b.run(timed("read", 200, 200))}
		statuses := make([]int, len(runs))
		var wait sync.WaitGroup
		for i, run := range runs {
			wait.Add(1)
			go func() {
				defer wait.Done()
				statuses[i] = b.send(http.MethodPost, "/benchmark-runs/"+run.ID.String()+"/void", fields{"reason": "r"}).Status
			}()
		}
		wait.Wait()
		slices.Sort(statuses)
		if fmt.Sprint(statuses) != "[200 403]" {
			t.Fatalf("round %d: %v", round, statuses)
		}
		for _, run := range runs { // the next round begins without them
			b.send(http.MethodPost, "/benchmark-runs/"+run.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}).expectStatus(t, http.StatusOK)
		}
	}
}

// Numbers too far apart for a change in percent do not break the answer.
func TestNumbersFarApart(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("size", "exact")
	b.define("zero", "exact")
	for range 3 {
		b.run(once("size", 1e-300), once("zero", 0))
	}
	b.run(once("size", 1e15), once("zero", 1))
	var list []models.BenchmarkStatus
	b.send(http.MethodGet, "/benchmarks", nil).expectStatus(t, http.StatusOK).decodeItems(t, &list)
	if len(list) != 2 {
		t.Fatalf("listed %d benchmarks", len(list))
	}
	for _, got := range list {
		if got.State != models.BenchmarkWorse || got.ChangePercent != nil {
			t.Errorf("%s: %s, change %v", got.Key, got.State, got.ChangePercent)
		}
	}
	b.patch("size", fields{"method": 2, "reason": "r", "approved_by": "Ada"})
	if got := b.get("size"); len(got.Earlier) != 1 || got.Earlier[0].ChangePercent != nil {
		t.Errorf("earlier methods: %+v", got.Earlier)
	}
	for _, body := range []fields{{"value": 1e300}, {"value": 1, "high": 1.1e15}, {"value": 1, "low": -1}} {
		b.refused(http.MethodPost, "/benchmark-runs", b.runBody(fields{"key": "zero", "method": 1, "first": body}), http.StatusBadRequest, "BAD_REQUEST", "from 0 to")
	}
	b.refused(http.MethodPatch, "/benchmarks/zero", fields{"target": 1e300, "reason": "r"}, http.StatusBadRequest, "BAD_REQUEST", "target")
	b.refused(http.MethodPost, "/benchmarks/zero/baseline", fields{"value": 1e300, "environment": "e", "reason": "r"}, http.StatusBadRequest, "BAD_REQUEST", "value")
}

// A newer run in another environment hides no slowdown.
func TestWhereABenchmarkIsWorse(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed", fields{"target": 150, "reason": "r", "approved_by": "Ada"})
	in := func(environment string, value float64) {
		t.Helper()
		b.store(with(b.runBody(timed("read", value, value)), fields{"environment": environment}))
	}
	for range 3 {
		in("production", 100)
		in("heavy", 140)
	}
	check := func(state models.BenchmarkState, worse, over string) {
		t.Helper()
		var list []models.BenchmarkStatus
		b.send(http.MethodGet, "/benchmarks", nil).expectStatus(t, http.StatusOK).decodeItems(t, &list)
		for _, got := range []models.BenchmarkStatus{list[0], b.get("read")} {
			if got.State != state || fmt.Sprint(got.WorseIn) != worse || fmt.Sprint(got.OverTargetIn) != over {
				t.Errorf("%s in %s, worse in %v, over target in %v; want %s, %s, %s", got.State, got.Environment, got.WorseIn, got.OverTargetIn, state, worse, over)
			}
		}
	}
	check(models.BenchmarkSteady, "[]", "[]")
	in("production", 120)
	in("heavy", 155)
	check(models.BenchmarkSteady, "[production]", "[heavy]")
	in("production", 200)
	b.run(fields{"key": "read", "method": 1, "error": "e"}) // in production
	check(models.BenchmarkFailed, "[production]", "[heavy production]")
}

// An approval is of a value, and is not shown as one of another.
func TestATightenedTargetSaysWhatWasApproved(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed", fields{"target": 120, "reason": "agreed", "approved_by": "Ada"})
	got := b.patch("read", fields{"target": 80, "reason": "we can do better", "agent_id": "helper"})
	if *got.Target != 80 || !got.TargetApproved || *got.ApprovedTarget != 120 || got.TargetApprovedBy != "Ada" ||
		got.TargetTightenedBy != "helper" || got.TargetTightenedAt == nil || got.TargetReason != "we can do better" {
		t.Errorf("made stricter: %+v", got.Benchmark)
	}
	changes := len(b.history("read").Changes)
	b.patch("read", fields{"target": 80, "reason": "r"}) // no change
	got = b.patch("read", fields{"target": 80, "reason": "r", "approved_by": "Grace"})
	if *got.ApprovedTarget != 80 || got.TargetApprovedBy != "Grace" || got.TargetTightenedBy != "" || got.TargetTightenedAt != nil {
		t.Errorf("approved as it is: %+v", got.Benchmark)
	}
	b.patch("read", fields{"target": 80, "reason": "r", "approved_by": "Ada"}) // no change
	if now := len(b.history("read").Changes); now != changes+1 {
		t.Errorf("%d changes, want one more than %d", now, changes)
	}
}

// The first three are those measured first, whenever they arrive, and a voided
// one is none of them.
func TestWhichRunsMakeTheBaseline(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	at := func(hour int, value float64) models.BenchmarkRunDetail {
		t.Helper()
		return b.store(with(b.runBody(timed("read", value, value)), fields{"measured_at": firstRun.Add(time.Duration(hour) * time.Hour)}))
	}
	third := at(30, 30)
	voided := at(5, 999)
	b.ok(http.MethodPost, "/benchmark-runs/"+voided.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &models.BenchmarkRunDetail{})
	second := at(20, 20)
	if got := b.get("read"); got.Baseline != nil || got.ComparedRuns != 2 {
		t.Errorf("a voided run was counted: %+v", got)
	}
	first := at(10, 10)
	if got := b.get("read").Baseline; got == nil || got.Value != 20 || !slices.Equal(got.RunIDs, []uuid.UUID{first.ID, second.ID, third.ID}) {
		t.Errorf("baseline %+v", got)
	}

	// Four are there when the baseline is made: the service takes the first
	// measured, and not the first that arrived.
	b.define("late", "timed")
	late := func(hour int, value float64) {
		t.Helper()
		b.store(with(b.runBody(timed("late", value, value)), fields{"measured_at": firstRun.Add(time.Duration(hour) * time.Hour)}))
	}
	late(40, 40)
	late(30, 30)
	late(20, 20)
	if _, err := testPool.Exec(t.Context(), `DELETE FROM benchmark_baselines WHERE benchmark_id = $1`, b.get("late").ID); err != nil {
		t.Fatal(err)
	}
	late(10, 10)
	if got := b.get("late").Baseline; got == nil || got.Value != 20 {
		t.Errorf("of 10, 20, 30 and 40 that arrived last first, the baseline is %+v", got)
	}
}

// Different runs that arrive at once make one baseline, of all of them.
func TestRunsSentAtOnceMakeOneBaseline(t *testing.T) {
	b := newTestServer(t).newBenches()
	for round := range 5 {
		key := fmt.Sprint("read-", round)
		b.define(key, "timed")
		bodies := []fields{b.runBody(timed(key, 10, 10)), b.runBody(timed(key, 20, 20)), b.runBody(timed(key, 30, 30))}
		statuses := make([]int, len(bodies))
		var wait sync.WaitGroup
		for i, body := range bodies {
			wait.Add(1)
			go func() {
				defer wait.Done()
				statuses[i] = b.send(http.MethodPost, "/benchmark-runs", body).Status
			}()
		}
		wait.Wait()
		h := b.history(key)
		if fmt.Sprint(statuses) != "[201 201 201]" || len(h.Results) != 3 || len(h.Baselines) != 1 || h.Baselines[0].Value != 20 || len(h.Changes) != 1 {
			t.Errorf("round %d: %v, baselines %+v, %d changes", round, statuses, h.Baselines, len(h.Changes))
		}
	}
}

// A change reads the benchmark once nobody else is changing it, so that it does
// not write back what the other changed.
func TestAChangeWaitsForTheOneBefore(t *testing.T) {
	b := newTestServer(t).newBenches()
	id := b.define("read", "timed").ID
	tx, err := testPool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	for _, sql := range []string{`SELECT 1 FROM projects WHERE id = (SELECT project_id FROM benchmarks WHERE id = $1) FOR NO KEY UPDATE`,
		`UPDATE benchmarks SET limit_percent = 7 WHERE id = $1`} {
		if _, err := tx.Exec(t.Context(), sql, id); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan *apiResponse, 1)
	go func() { done <- b.send(http.MethodPatch, "/benchmarks/read", fields{"name": "Renamed"}) }()
	select {
	case resp := <-done:
		t.Errorf("it did not wait: %d %s", resp.Status, resp.Body)
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	(<-done).expectStatus(t, http.StatusOK)
	if got := b.get("read"); got.Name != "Renamed" || got.LimitPercent != 7 {
		t.Errorf("one change undid the other: %s, limit %v", got.Name, got.LimitPercent)
	}
}

// The same run_key with other content is answered with the stored run, and told
// so.
func TestARunSentAgainWithOtherContent(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("size", "exact")
	body := with(b.runBody(timed("read", 30.123456789, 28), once("size", 7)), fields{"note": " padded ", "measured_at": "2026-01-31T10:00:00.123456789+01:00"})
	first := b.store(body)
	again := func(body fields) models.BenchmarkRunDetail {
		t.Helper()
		resp := b.send(http.MethodPost, "/benchmark-runs", body).expectStatus(t, http.StatusOK)
		var stored models.BenchmarkRunDetail
		resp.decodeData(t, &stored)
		if stored.ID != first.ID || *stored.Results[0].Value != 28 {
			t.Errorf("answered with %+v", stored)
		}
		if inMeta := strings.Contains(string(resp.Body), `"warnings":[`); inMeta != (stored.Warning != "") {
			t.Errorf("meta.warnings and warning disagree: %s", resp.Body)
		}
		return stored
	}
	for name, same := range map[string]fields{"as it was": body, "in another order, by another agent": with(body, fields{"agent_id": "x", "results": []fields{once("size", 7), timed("read", 30.123456789, 28)}})} {
		if got := again(same); got.Warning != "" {
			t.Errorf("%s: %s", name, got.Warning)
		}
	}
	for name, other := range map[string]fields{
		"version": {"version": "x"}, "environment": {"environment": "x"}, "note": {"note": "x"}, "history": {"history": true},
		"time":   {"measured_at": "2026-01-31T10:00:01+01:00"},
		"value":  {"results": []fields{timed("read", 30.123456789, 28), once("size", 8)}},
		"fewer":  {"results": []fields{timed("read", 30.123456789, 28)}},
		"none":   {"results": []fields{}},
		"twice":  {"results": []fields{once("size", 7), once("size", 7)}},
		"failed": {"results": []fields{timed("read", 30.123456789, 28), {"key": "size", "method": 1, "error": "e"}}},
	} {
		if got := again(with(body, other)); !strings.Contains(got.Warning, "other content") {
			t.Errorf("another %s is not said: %q", name, got.Warning)
		}
	}
}

// What the methods before ended with stays to be seen: each new baseline hides
// what was lost under the one before.
func TestEarlierMethodsAreShown(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	value := 100.0
	for method := 1; method <= 3; method++ {
		for _, v := range []float64{value, value, value, value * 1.1} {
			b.run(with(timed("read", v, v), fields{"method": method}))
		}
		value *= 1.1
		b.patch("read", fields{"method": method + 1, "reason": "another query"})
	}
	got := b.get("read")
	if got.State != models.BenchmarkNew || got.Baseline != nil || len(got.Earlier) != 3 {
		t.Fatalf("%+v", got)
	}
	for i, m := range got.Earlier {
		start := 100 * math.Pow(1.1, float64(2-i))
		if m.Method != 3-i || math.Abs(m.Baseline.Value-start) > 1e-6 || math.Abs(*m.Last.Value-start*1.1) > 1e-6 || math.Abs(*m.ChangePercent-10) > 1e-6 {
			t.Errorf("method %d: baseline %v, ended at %v, %v %%", m.Method, m.Baseline.Value, *m.Last.Value, *m.ChangePercent)
		}
	}
	if resp := b.send(http.MethodGet, "/benchmarks", nil); strings.Contains(string(resp.Body), "earlier_methods") {
		t.Error("the list has them too")
	}
}

// The database holds no NUL character, and no text of Hadron's may hold a key.
func TestTextsOfARun(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	b.define("size", "exact")
	result := func(text string) []fields {
		return []fields{with(timed("read", 1, 1), fields{"data_size": fields{"count": 1, "of": text}}), {"key": "size", "method": 1, "error": text}}
	}
	all := func(text string) fields {
		return with(b.runBody(result("of "+text)...), fields{"run_key": "key " + text, "environment": "env " + text, "version": "v " + text, "note": "n " + text, "agent_id": "a " + text})
	}
	for field, body := range map[string]fields{
		"run_key": {"run_key": "a\x00"}, "environment": {"environment": "a\x00"}, "version": {"version": "a\x00"}, "note": {"note": "a\x00"}, "agent_id": {"agent_id": "a\x00"},
		"results[0].data_size.of": {"results": result("a\x00")}, "results[1].error": {"results": []fields{timed("read", 1, 1), {"key": "size", "method": 1, "error": "a\x00"}}},
		"results[0].key": {"results": []fields{once("a\x00", 1)}},
	} {
		b.refused(http.MethodPost, "/benchmark-runs", with(b.runBody(result("x")...), body), http.StatusBadRequest, "BAD_REQUEST", field+": must not contain a NUL")
	}
	for _, path := range []string{"/benchmarks", "/benchmarks/read", "/benchmarks/read/history", "/benchmark-runs"} {
		b.refused(http.MethodGet, path+"?environment=%ff", nil, http.StatusBadRequest, "BAD_REQUEST", "environment: is not valid UTF-8")
		b.refused(http.MethodGet, path+"?environment=a%00", nil, http.StatusBadRequest, "BAD_REQUEST", "environment: must not contain a NUL")
	}
	b.refused(http.MethodGet, "/benchmarks/read%00", nil, http.StatusNotFound, "NOT_FOUND")
	run := b.store(all(b.p.APIKey))
	void := "/benchmark-runs/" + run.ID.String() + "/void"
	b.refused(http.MethodPost, void, fields{"reason": "a\x00"}, http.StatusBadRequest, "BAD_REQUEST", "reason: must not contain a NUL")
	b.refused(http.MethodPatch, "/benchmarks/read", fields{"name": "a\x00"}, http.StatusBadRequest, "BAD_REQUEST", "name: must not contain a NUL")
	b.ok(http.MethodPost, void, fields{"reason": "r " + b.p.APIKey, "approved_by": "p " + b.p.APIKey, "agent_id": "a " + b.p.APIKey}, http.StatusOK, &run)
	for _, path := range []string{"/benchmark-runs", "/benchmark-runs/" + run.ID.String(), "/benchmarks", "/benchmarks/read/history"} {
		if resp := b.send(http.MethodGet, path, nil); strings.Contains(string(resp.Body), b.p.APIKey) {
			t.Errorf("%s has the key: %s", path, resp.Body)
		}
	}
	if !strings.Contains(run.Environment, "(removed)") || !strings.Contains(run.VoidApprovedBy, "(removed)") {
		t.Errorf("stored as %+v", run)
	}
	// The mark is longer than a short key: the length is that of what is stored.
	b.refused(http.MethodPost, "/benchmark-runs", with(b.runBody(once("size", 1)), fields{"environment": strings.Repeat("e", 90) + "hdn_proj_a"}), http.StatusBadRequest, "BAD_REQUEST", "environment: must be 100")
	// The same run again is known by its stored key.
	if got := b.send(http.MethodPost, "/benchmark-runs", with(all(b.p.APIKey), fields{"measured_at": run.MeasuredAt})); got.Status != http.StatusOK || strings.Contains(string(got.Body), "warning") {
		t.Errorf("sent again: %d %s", got.Status, got.Body)
	}
}

// Hadron's own keys are taken out of the texts.
func TestBenchmarkTextsHoldNoKey(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed", fields{"how": "curl -H 'X-API-Key: " + b.p.APIKey + "'"})
	b.run(fields{"key": "read", "method": 1, "error": "refused " + b.p.APIKey})
	b.store(with(b.runBody(timed("read", 1, 1)), fields{"note": "with " + b.p.APIKey}))
	for _, path := range []string{"/benchmarks/read", "/benchmarks/read/history"} {
		if resp := b.send(http.MethodGet, path, nil); strings.Contains(string(resp.Body), b.p.APIKey) {
			t.Errorf("%s has the key", path)
		}
	}
}

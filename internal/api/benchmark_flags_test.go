package api_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

// day is how the answers write a date.
func day(from time.Time, days int) string { return from.UTC().AddDate(0, 0, days).Format("2006-01-02") }

// slow defines a benchmark with a baseline of 100 and a last result of 130.
func (b *benches) slow(key string) models.BenchmarkFlag {
	b.t.Helper()
	b.define(key, "timed")
	for range 3 {
		b.run(timed(key, 100, 100))
	}
	b.run(with(timed(key, 130, 131), fields{"data_size": fields{"count": 1151, "of": "tickets"}}))
	return b.flag(key)
}

// flag is the benchmark's one open flag.
func (b *benches) flag(ref string) models.BenchmarkFlag {
	b.t.Helper()
	flags := b.get(ref).Flags
	if len(flags) != 1 {
		b.t.Fatalf("%s has the flags %+v, want one", ref, flags)
	}
	return flags[0]
}

func (b *benches) noFlag(ref string) {
	b.t.Helper()
	if flags := b.get(ref).Flags; len(flags) != 0 {
		b.t.Errorf("%s still has the flags %+v", ref, flags)
	}
}

func (b *benches) decision(key string) (out models.DecisionDetail) {
	b.t.Helper()
	b.ok(http.MethodGet, "/decisions/"+key, nil, http.StatusOK, &out)
	return out
}

// answer gives an answer that is taken. agent_id enters it and Ada decides.
func (b *benches) answer(key, chosen string, more ...fields) (out models.Decision) {
	b.t.Helper()
	resp := b.send(http.MethodPost, "/decisions/"+key+"/answer", with(fields{"chosen": chosen, "decided_by": "Ada", "agent_id": "helper"}, more...))
	if resp.Status != http.StatusOK && resp.Status != http.StatusCreated {
		b.t.Fatalf("%s: %d %s", chosen, resp.Status, resp.Body)
	}
	resp.decodeData(b.t, &out)
	return out
}

// offered is the answer the decision offers that starts with a word.
func (b *benches) offered(key, word string) string {
	b.t.Helper()
	options := b.decision(key).Options
	for _, option := range options {
		if strings.HasPrefix(option, word) {
			return option
		}
	}
	b.t.Fatalf("%s offers %q", key, options)
	return ""
}

// accept accepts the result that the decision names, for 90 days or a term.
func (b *benches) accept(key, term string, more ...fields) models.Decision {
	b.t.Helper()
	chosen := b.offered(key, "Accept")
	if term != "" {
		chosen = strings.Replace(chosen, "for 90 days", term, 1)
	}
	return b.answer(key, chosen, more...)
}

func (b *benches) refusedAnswer(key, chosen string, status int, code string, says ...string) {
	b.t.Helper()
	b.refused(http.MethodPost, "/decisions/"+key+"/answer", fields{"chosen": chosen, "decided_by": "Ada", "supersede": true}, status, code, says...)
}

func (b *benches) tickets() (out []models.Ticket) {
	b.t.Helper()
	b.send(http.MethodGet, "/tickets", nil).decodeItems(b.t, &out)
	return out
}

func (b *benches) ticketLog(ticket string) string {
	b.t.Helper()
	return string(b.send(http.MethodGet, "/tickets/"+ticket+"/log?per_page=100", nil).expectStatus(b.t, http.StatusOK).Body)
}

// One decision is open for each benchmark and environment. It has the figures,
// and later bad results are added to it. No ticket is filed.
func TestABadRunOpensOneDecision(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	d := b.decision(flag.DecisionKey)
	if d.Status != models.DecisionStatusOpen || d.AskedBy != "Hadron" || d.BenchmarkEnvironment != "production" ||
		d.Key != d.BenchmarkDisplayID+"-F1" || fmt.Sprint(d.Options) != "[File a ticket Accept 130 ms for 90 days Change the baseline to 130]" {
		t.Errorf("asked as %+v", d)
	}
	mustContain(t, d.Question, "is worse in production: 130 ms, measured on version commit4 on 2026-01-31 (UTC)", "Baseline: 100 ms", "30.0 % higher", "limit is 15 %",
		"Data size: 1151 tickets", "Last good result: 100 ms on 2026-01-31 UTC (commit3)", "Versions since then, the newest first: commit4.")

	b.run(fields{"key": "read", "method": 1, "error": "no login"}) // which ends nothing
	b.run(timed("read", 140, 140))
	again := b.decision(flag.DecisionKey)
	if again.ID != d.ID || again.Options[2] != "Change the baseline to 140" {
		t.Errorf("a later result gave %+v", again)
	}
	mustContain(t, again.Question, "production: 140 ms", "the newest first, by UTC date: 140 ms on 2026-01-31 (commit6), 130 ms on 2026-01-31 (commit4)", "commit6, commit5, commit4")
	b.store(with(b.runBody(timed("read", 90, 90)), fields{"environment": "load test"}))
	b.patch("read", fields{"target": 80, "reason": "quick", "approved_by": "Ada"})
	flags := b.get("read").Flags
	if len(flags) != 2 || flags[0].Environment != "load test" || flags[1].DecisionKey != flag.DecisionKey {
		t.Errorf("flags %+v", flags)
	}
	mustContain(t, b.decision(flag.DecisionKey).Question, "worse and over target in production", "Target: 80 ms")

	var about []models.Decision
	b.send(http.MethodGet, "/decisions?benchmark_id=read&status=open", nil).decodeItems(t, &about)
	if len(about) != 2 {
		t.Errorf("%d decisions are open about it", len(about))
	}
	if got := b.tickets(); len(got) != 0 {
		t.Errorf("tickets nobody asked for: %+v", got)
	}
}

// When it recovers the flag closes and its question with it.
func TestARecoveryClosesTheFlag(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	b.run(timed("read", 130, 101)) // the better of the two counts
	b.noFlag("read")
	d := b.decision(flag.DecisionKey)
	if d.Status != models.DecisionStatusDecided || d.DecidedBy != "Hadron" || !strings.Contains(d.Chosen, "101 ms, measured on version commit5") {
		t.Errorf("the question is %+v", d)
	}
	b.refusedAnswer(flag.DecisionKey, "File a ticket", http.StatusConflict, "DECISION_SETTLED", "flag it was about is closed")
	b.run(timed("read", 150, 150))
	if next := b.flag("read"); next.DecisionKey != strings.TrimSuffix(flag.DecisionKey, "1")+"2" {
		t.Errorf("the next flag asks %s", next.DecisionKey)
	}
	// A change that ends it closes it too, and says who decided.
	b.ok(http.MethodPost, "/benchmarks/read/baseline", fields{"value": 150, "environment": "production", "reason": "r", "approved_by": "Grace"}, http.StatusOK, &models.BenchmarkStatus{})
	b.noFlag("read")
	if d := b.decision(strings.TrimSuffix(flag.DecisionKey, "1") + "2"); d.DecidedBy != "Grace" || !strings.Contains(d.Chosen, "a change of its baseline") {
		t.Errorf("closed as %+v", d)
	}
	// And so do voiding the run, and switching the benchmark off.
	bad := b.run(timed("read", 300, 300))
	b.flag("read")
	b.ok(http.MethodPost, "/benchmark-runs/"+bad.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &bad)
	b.noFlag("read")
	b.run(timed("read", 300, 300))
	b.flag("read")
	b.patch("read", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	b.noFlag("read")
	b.patch("read", fields{"active": true, "reason": "r"})
	b.flag("read")
}

// Answer 1: a ticket in the backlog, high, with the figures. The flag stays open
// with it, and the recovery is noted on it.
func TestAnswerFileATicket(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	d := b.answer(flag.DecisionKey, "file a  ticket", fields{"note": "after the release"})
	got := b.tickets()
	if len(got) != 1 {
		t.Fatalf("%d tickets", len(got))
	}
	ticket := got[0]
	if d.Chosen != "File a ticket" || d.DecidedBy != "Ada" || d.RecordedBy != "helper" || d.BenchmarkTicket != ticket.DisplayID {
		t.Errorf("answered as %+v", d)
	}
	if ticket.Status != models.TicketStatusBacklog || ticket.Priority != models.PriorityHigh || len(ticket.AcceptanceCriteria) != 1 {
		t.Errorf("filed as %+v", ticket)
	}
	mustContain(t, ticket.Title, "is worse in production: 130 ms")
	mustContain(t, ticket.Description, "Baseline: 100 ms", "1151 tickets", "commit4", "Last good result: 100 ms", flag.DecisionKey)
	if flag = b.flag("read"); flag.TicketDisplayID != ticket.DisplayID || flag.Accepted {
		t.Errorf("the flag is %+v", flag)
	}
	b.refusedAnswer(flag.DecisionKey, "File a ticket", http.StatusConflict, "DECISION_SETTLED", ticket.DisplayID)
	b.run(timed("read", 135, 135))
	if d := b.decision(flag.DecisionKey); d.Status != models.DecisionStatusDecided {
		t.Errorf("it was asked again: %+v", d)
	}
	mustContain(t, b.ticketLog(ticket.DisplayID), "is still worse in production: 135 ms, measured on version commit5")
	b.run(timed("read", 100, 100))
	b.noFlag("read")
	mustContain(t, b.ticketLog(ticket.DisplayID), "no longer worse or over target in production: 100 ms, measured on version commit6")
	if got := b.tickets(); len(got) != 1 || got[0].Status != models.TicketStatusBacklog {
		t.Errorf("the ticket is %+v", got)
	}
}

// Answer 2: accepted for 90 days or to another date, until then or until the
// result is worse than the accepted one by more than the limit.
func TestAnswerAccept(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	flag := b.slow("read")
	before := time.Now()
	d := b.accept(flag.DecisionKey, "", fields{"note": "the release is near"})
	until := day(before, 90)
	if d.Chosen != "Accept 130 ms until "+until && d.Chosen != "Accept 130 ms until "+day(time.Now(), 90) {
		t.Errorf("answered as %s", d.Chosen)
	}
	if flag = b.flag("read"); !flag.Accepted || *flag.AcceptedValue != 130 || flag.AcceptedBy != "Ada" {
		t.Errorf("accepted as %+v", flag)
	}
	if c := b.history("read").Changes[0]; c.Field != models.BenchmarkFieldAcceptance || c.NewValue != flag.AcceptedUntil || c.Environment != "production" ||
		c.ApprovedBy != "Ada" || c.EnteredBy != "helper" || c.Reason != "the release is near" {
		t.Errorf("recorded as %+v", c)
	}
	// 130 and 15 % is 149.5.
	b.run(timed("read", 149, 149))
	if !b.flag("read").Accepted || b.decision(flag.DecisionKey).Status != models.DecisionStatusDecided {
		t.Error("the acceptance ended within the limit")
	}
	b.run(timed("read", 150, 150))
	if b.flag("read").Accepted {
		t.Error("it is accepted beyond the limit")
	}
	again := b.decision(flag.DecisionKey)
	if again.Status != models.DecisionStatusOpen || len(again.History) != 1 || again.History[0].DecidedBy != "Ada" {
		t.Errorf("asked again as %+v", again)
	}
	mustContain(t, again.Question, "130 ms was accepted until "+until+" by Ada. That has ended: the result is worse than the accepted one")
	b.run(timed("read", 135, 135)) // it has ended for good
	if b.flag("read").Accepted {
		t.Error("the acceptance came back")
	}

	// To another date, which passes with nobody doing anything.
	b.accept(flag.DecisionKey, "until "+day(time.Now(), 5))
	if flag = b.flag("read"); flag.AcceptedUntil != day(time.Now(), 5) || *flag.AcceptedValue != 135 {
		t.Errorf("accepted as %+v", flag)
	}
	(&laneFixture{}).exec(t, `UPDATE benchmark_flags SET accepted_until = $2 WHERE id = $1`, flag.ID, time.Now().UTC().AddDate(0, 0, -1))
	if b.flag("read").Accepted {
		t.Error("it is accepted past its last day")
	}
	b.define("other", "exact")
	b.run(once("other", 1)) // any run in the environment asks again
	if d := b.decision(flag.DecisionKey); d.Status != models.DecisionStatusOpen || !strings.Contains(d.Question, "its last day has passed") {
		t.Errorf("it is %+v", d)
	}

	// An acceptance can be undone, by anybody.
	b.refusedAnswer(flag.DecisionKey, "End the acceptance", http.StatusConflict, "DECISION_SETTLED", "no acceptance")
	b.answer(flag.DecisionKey, "Accept 135 ms")
	b.answer(flag.DecisionKey, "End the acceptance", fields{"supersede": true, "decided_by": "Grace"})
	if b.flag("read").Accepted || b.decision(flag.DecisionKey).Status != models.DecisionStatusOpen {
		t.Error("it was not undone")
	}
	if c := b.history("read").Changes[0]; c.NewValue != nil || c.OldValue != day(time.Now(), 90) || c.ApprovedBy != "Grace" {
		t.Errorf("recorded as %+v", c)
	}
	// So does asking for a ticket after all.
	b.answer(flag.DecisionKey, "Accept 135 ms")
	b.answer(flag.DecisionKey, "File a ticket", fields{"supersede": true})
	if flag = b.flag("read"); flag.Accepted || flag.TicketDisplayID == "" {
		t.Errorf("after the ticket it is %+v", flag)
	}
	b.accept(flag.DecisionKey, "", fields{"supersede": true})
	b.answer(flag.DecisionKey, "File a ticket", fields{"supersede": true})
	if n := len(b.tickets()); n != 1 || b.flag("read").Accepted {
		t.Errorf("%d tickets were filed", n)
	}
}

// Answer 3: a new baseline for a slowdown, and a new target for a miss.
func TestAnswerChangeTheNumber(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	for chosen, says := range map[string]string{
		"change the baseline to 101": "would still be worse", "change the target to 200": "not over target", "change the baseline to fast": "has to be one of",
		"change the baseline to -1": "one of", "whatever": "File a ticket", "accept 130 ms until 2020-01-01": "one of", "accept 130 until 2027-02-31": "one of", "accept 130 for 0000 years": "is in ms, not for 0000 years",
	} {
		b.refusedAnswer(flag.DecisionKey, chosen, http.StatusBadRequest, "BAD_REQUEST", says)
	}
	b.answer(flag.DecisionKey, "Change the baseline to 120")
	b.noFlag("read")
	if got := b.expect("read", models.BenchmarkSteady); got.Baseline.Value != 120 {
		t.Errorf("baseline %+v", got.Baseline)
	}
	if c := b.history("read").Changes[0]; c.ApprovedBy != "Ada" || c.EnteredBy != "helper" || !strings.Contains(c.Reason, flag.DecisionKey) {
		t.Errorf("recorded as %+v", c)
	}

	// Worse and over target: one number leaves the other question.
	b.patch("read", fields{"target": 125, "reason": "r", "approved_by": "Ada"})
	b.run(timed("read", 200, 200))
	flag = b.flag("read")
	if d := b.decision(flag.DecisionKey); len(d.Options) != 4 || d.Options[3] != "Change the target to 200" {
		t.Errorf("options %v", d.Options)
	}
	first := b.answer(flag.DecisionKey, "Change baseline to 200")
	if first.Chosen != "Change the baseline to 200" || first.Status != models.DecisionStatusSuperseded {
		t.Errorf("answered as %+v", first)
	}
	if d := b.decision(flag.DecisionKey); d.Status != models.DecisionStatusOpen || fmt.Sprint(d.Options) != "[File a ticket Accept 200 ms for 90 days Change the target to 200]" {
		t.Errorf("then it asks %+v", d)
	}
	b.refusedAnswer(flag.DecisionKey, "change the baseline to 300", http.StatusBadRequest, "BAD_REQUEST", "not worse than its baseline")
	b.answer(flag.DecisionKey, "Change the target to 200")
	b.noFlag("read")
	if got := b.get("read"); *got.Target != 200 || got.TargetApprovedBy != "Ada" {
		t.Errorf("target %v by %s", *got.Target, got.TargetApprovedBy)
	}
}

// One where higher is better is accepted and ended the other way round.
func TestAcceptingWhereHigherIsBetter(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("rate", "exact", fields{"better": "higher"})
	for _, v := range []float64{100, 100, 100, 80} {
		b.run(once("rate", v))
	}
	flag := b.flag("rate")
	mustContain(t, b.decision(flag.DecisionKey).Question, "20.0 % lower", "limit is 5 %")
	b.answer(flag.DecisionKey, "accept 80")
	b.run(once("rate", 76))
	if !b.flag("rate").Accepted {
		t.Error("5 % less is within the limit")
	}
	b.run(once("rate", 75))
	if b.flag("rate").Accepted {
		t.Error("75 is beyond it")
	}
}

// What makes a benchmark looser takes an approval by the same rule wherever it
// is answered. A ticket, and every other decision, takes none.
func TestWhoMayAnswerAboutABenchmark(t *testing.T) {
	s := newSignInServer(t)
	p := s.newProject()
	contributor, _ := s.member(p, "contributor")
	admin, _ := s.member(p, "admin")
	b := &benches{t: t, p: p, send: func(method, path string, body any) *apiResponse {
		return admin.send(method, "/api/v1/projects/"+p.Slug+path, body, nil)
	}}
	flag := b.slow("read")
	answer := "/api/v1/projects/" + p.Slug + "/decisions/" + flag.DecisionKey + "/answer"
	proposal := b.propose("target", 50)
	mine := contributor.personalKey(p, nil).Secret
	for _, chosen := range []string{"Accept 130 ms for 90 days", "Change the baseline to 130"} {
		body := fields{"chosen": chosen, "decided_by": "Grace"}
		if code := contributor.send(http.MethodPost, answer, body, nil).expectStatus(t, http.StatusForbidden).errorCode(t); code != "ROLE_REQUIRED" {
			t.Errorf("a contributor: %s", code)
		}
		if resp := s.do(http.MethodPost, answer, mine, body); resp.Status != http.StatusForbidden || resp.errorCode(t) != "SIGN_IN_REQUIRED" {
			t.Errorf("a personal key: %d %s", resp.Status, resp.Body)
		}
		s.mcp(mine).refuse(t, "hadron_decision", map[string]any{"key": flag.DecisionKey, "chosen": chosen, "decided_by": "Grace"}, "takes a Project Admin who is signed in")
	}
	approve := "/api/v1/projects/" + p.Slug + "/decisions/" + proposal.Key + "/answer"
	contributor.send(http.MethodPost, approve, fields{"chosen": "Approve 50 ms", "decided_by": "Grace"}, nil).expectStatus(t, http.StatusForbidden)
	if d := b.decision(flag.DecisionKey); d.Status != models.DecisionStatusOpen {
		t.Errorf("a refused answer was kept: %+v", d)
	}
	contributor.send(http.MethodPost, answer, fields{"chosen": "File a ticket", "decided_by": "Grace"}, nil).expectStatus(t, http.StatusOK)
	var d models.Decision
	admin.send(http.MethodPost, answer, fields{"chosen": "Accept 130 ms", "decided_by": "Grace", "supersede": true}, nil).expectStatus(t, http.StatusCreated).decodeData(t, &d)
	if f := b.flag("read"); !f.Accepted || f.AcceptedBy == "Grace" || d.DecidedBy == "Grace" {
		t.Errorf("accepted as %+v", f)
	}
	// Everybody goes on answering everything else.
	b.ok(http.MethodPost, "/decisions", fields{"key": "Q-1", "question": "Measure it weekly?", "benchmark_id": "read"}, http.StatusCreated, &d)
	contributor.send(http.MethodPost, "/api/v1/projects/"+p.Slug+"/decisions/Q-1/answer", fields{"chosen": "Accept", "decided_by": "x"}, nil).expectStatus(t, http.StatusOK)
}

func TestAnsweringWithNobodySignedIn(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	flag := b.slow("read")
	path := "/api/v1/projects/" + b.p.Slug + "/decisions/" + flag.DecisionKey + "/answer"
	accept := fields{"chosen": "Accept 130 ms", "decided_by": "Ada"}
	if resp := ts.doWithHeaders(http.MethodPost, path, "", accept, ts.browserHeaders()); resp.Status != http.StatusForbidden || resp.errorCode(t) != "OWNER_KEY_REQUIRED" {
		t.Errorf("%d %s", resp.Status, resp.Body)
	}
	ts.doWithHeaders(http.MethodPost, path, "", fields{"chosen": "File a ticket", "decided_by": "Ada"}, ts.browserHeaders()).expectStatus(t, http.StatusOK)
	ts.doWithHeaders(http.MethodPost, path, ts.newOwnerKey(b.p, "owner"), with(accept, fields{"supersede": true}), ts.browserHeaders()).expectStatus(t, http.StatusCreated)
}

// An answer over MCP is carried out like any other.
func TestAnsweringOverMCP(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	flag := b.slow("read")
	c := ts.mcp(b.p.APIKey)
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": flag.DecisionKey}), "130 ms", "File a ticket", strings.TrimSuffix(flag.DecisionKey, "-F1"))
	c.refuse(t, "hadron_decision", map[string]any{"key": flag.DecisionKey, "chosen": "no", "decided_by": "Ada"}, "has to be one of")
	text := c.call(t, "hadron_decision", map[string]any{"key": flag.DecisionKey, "chosen": "File a ticket", "decided_by": "Ada"})
	mustContain(t, text, "Hadron carried it out: File a ticket", b.tickets()[0].DisplayID)
	mustContain(t, c.call(t, "hadron_decision", map[string]any{"key": flag.DecisionKey, "chosen": "accept 130 ms until " + day(time.Now(), 3), "decided_by": "Ada", "supersede": true}),
		"answered anew", "Accept 130 ms until "+day(time.Now(), 3))
}

func (b *benches) propose(field string, value float64, more ...fields) (out models.Decision) {
	b.t.Helper()
	b.sent++
	b.ok(http.MethodPost, "/decisions", with(fields{"key": fmt.Sprint("P-", b.sent), "question": "It is harmless.", "benchmark_id": "read",
		"benchmark_proposal": fields{"field": field, "value": value}}, more...), http.StatusCreated, &out)
	return out
}

// A number can be put to the owner as a decision, which says what it is whatever
// the asker writes. Approving puts it in force.
func TestProposingANumber(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	id := b.get("read").DisplayID
	target := b.propose("target", 120)
	if !strings.HasPrefix(target.Question, "Approve a target of 120 ms for "+id) || !strings.HasSuffix(target.Question, "It is harmless.") || fmt.Sprint(target.Options) != "[Approve 120 ms Reject]" {
		t.Errorf("asked as %+v", target)
	}
	b.refusedAnswer(target.Key, "150", http.StatusBadRequest, "BAD_REQUEST", "Approve 120 ms, or Reject")
	if b.answer(target.Key, "reject").Chosen != "Reject" || b.get("read").Target != nil {
		t.Error("a rejected number is in force")
	}
	b.answer(target.Key, "approve 120", fields{"supersede": true})
	if got := b.get("read"); *got.Target != 120 || !got.TargetApproved || got.TargetApprovedBy != "Ada" {
		t.Errorf("approved as %+v", got.Benchmark)
	}
	b.refusedAnswer(target.Key, "Reject", http.StatusConflict, "DECISION_SETTLED", "approved and carried out")
	mustContain(t, b.propose("target", 130).Question, "It is 120 ms now")

	limit := b.propose("limit", 30)
	mustContain(t, limit.Question, "from 15 % to 30 %")
	b.answer(limit.Key, "Approve 30 %", fields{"note": "it varies"})
	if c := b.history("read").Changes[0]; b.get("read").LimitPercent != 30 || c.Reason != "it varies" || c.ApprovedBy != "Ada" || c.EnteredBy != "helper" {
		t.Errorf("recorded as %+v", c)
	}
	for _, value := range []float64{90, 95} {
		baseline := b.propose("baseline", value, fields{"benchmark_environment": "production"})
		b.answer(baseline.Key, b.offered(baseline.Key, "Approve"))
	}
	if got := b.history("read").Baselines; len(got) != 2 || got[0].Value != 95 {
		t.Errorf("baselines %+v", got)
	}

	ask := fields{"key": "Z-1", "question": "q", "benchmark_id": "read"}
	proposal := func(field string, value float64) fields {
		return with(ask, fields{"benchmark_proposal": fields{"field": field, "value": value}})
	}
	for says, body := range map[string]fields{
		"benchmark_environment: is required":               proposal("baseline", 1),
		"benchmark_proposal.field: takes":                  proposal("method", 2),
		"benchmark_proposal.value: must be":                proposal("limit", 2000),
		"benchmark_id: no benchmark":                       with(ask, fields{"benchmark_id": "nope"}),
		"benchmark_id: is required":                        {"key": "Z-1", "question": "q", "lane_id": "x", "benchmark_environment": "e"},
		"ticket_id: a decision is about exactly one":       {"key": "Z-1", "question": "q"},
		"lane_id: a decision is about exactly one":         with(ask, fields{"lane_id": "x"}),
		"chosen: a proposed number is asked first":         with(proposal("target", 1), fields{"chosen": "Approve", "decided_by": "me"}),
		"options: leave it out":                            with(proposal("target", 1), fields{"options": []string{"a"}}),
		"benchmark_environment: must not contain a NUL":    with(ask, fields{"benchmark_environment": "a\x00"}),
		"benchmark_environment: must be 100 characters or": with(ask, fields{"benchmark_environment": strings.Repeat("e", 101)}),
	} {
		if says == "benchmark_id: is required" {
			var ticket models.Ticket
			b.ok(http.MethodPost, "/tickets", fields{"title": "t", "description": "d"}, http.StatusCreated, &ticket)
			body = fields{"key": "Z-1", "question": "q", "ticket_id": ticket.DisplayID, "benchmark_environment": "e"}
		}
		b.refused(http.MethodPost, "/decisions", body, http.StatusBadRequest, "BAD_REQUEST", says)
	}
	b.refused(http.MethodPost, "/decisions", with(proposal("target", -1)), http.StatusBadRequest, "BAD_REQUEST", "from 0 to")
	b.refused(http.MethodGet, "/decisions?benchmark_id=nope", nil, http.StatusBadRequest, "BAD_REQUEST", "no benchmark nope")
}

// Hadron's question cannot be replaced by one of somebody else, and a key that
// is taken does not keep a run from being stored.
func TestHadronsOwnQuestion(t *testing.T) {
	b := newTestServer(t).newBenches()
	id := b.define("read", "timed").DisplayID
	b.ok(http.MethodPost, "/decisions", fields{"key": id + "-f1", "question": "q", "benchmark_id": "read"}, http.StatusCreated, &models.Decision{})
	for _, v := range []float64{100, 100, 100, 130} {
		b.run(timed("read", v, v))
	}
	flag := b.flag("read")
	if flag.DecisionKey != id+"-F2" {
		t.Errorf("asked as %s", flag.DecisionKey)
	}
	b.refused(http.MethodPost, "/decisions", fields{"key": flag.DecisionKey, "question": "Fine?", "benchmark_id": "read", "supersedes": flag.DecisionKey},
		http.StatusBadRequest, "BAD_REQUEST", "Hadron's own")
}

// gateBench is a lane at its gate, in a project with benchmarks.
type gateBench struct {
	*deployFixture
	*benches
	gate string
}

func newGateBench(t *testing.T) *gateBench {
	f, _ := newDeployFixture(t)
	g := &gateBench{deployFixture: f, benches: &benches{t: t, p: f.project, send: f.do}}
	f.merged(t)
	g.gate = f.laneFixture.gate(t, f.lane.DisplayID, "Ready").DisplayID
	return g
}

func (g *gateBench) deploy(environment, commit string) {
	g.t.Helper()
	d := g.start(g.t, fields{"environment": environment, "commit_sha": commit})
	g.finish(g.t, d.ID, fields{"status": "succeeded"})
}

func (g *gateBench) hold(version string) {
	g.t.Helper()
	g.moveWave(g.t, g.wave.DisplayID, "closed")
	g.deployFixture.do(http.MethodPost, "/gates/"+g.gate+"/submit", fields{"evidence": "e", "version": version}).expectStatus(g.t, http.StatusOK)
}

func (g *gateBench) approve(more ...fields) *apiResponse {
	g.asOwner(http.MethodGet, "/gates/"+g.gate, nil) // makes the key
	return g.deployFixture.decide(g.owner, g.gate, with(fields{"decision": "approve"}, more...))
}

func (g *gateBench) need() (out models.GateDetail) {
	g.t.Helper()
	g.ok(http.MethodGet, "/gates/"+g.gate, nil, http.StatusOK, &out)
	return out
}

func (g *gateBench) on(version string, results ...fields) {
	g.t.Helper()
	g.store(with(g.runBody(results...), fields{"version": version}))
}

// Each active benchmark needs a result of the version, from one run or several.
func TestAGateNeedsResultsOfItsVersion(t *testing.T) {
	const old, now = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	g := newGateBench(t)
	g.define("read", "timed")
	g.define("wake", "observed")
	g.define("tokens", "exact")
	off := g.define("off", "exact").DisplayID
	g.patch("off", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	g.on(old, timed("read", 1, 1))
	g.store(with(g.runBody(once("tokens", 900)), fields{"environment": "ci"})) // measured only elsewhere
	g.deploy("staging", old)
	g.deploy("production", now)
	g.hold("")

	need := g.need().Benchmarks
	if need == nil || need.Version != now || need.Environment != "production" || len(need.Missing) != 2 || len(need.Flagged) != 0 {
		t.Fatalf("the gate needs %+v", need)
	}
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING", now, need.Missing[0].DisplayID, need.Missing[1].DisplayID)
	// Partial runs: what one did not get to is an error, and another has it.
	g.on(now[:9], timed("read", 1, 1), fields{"key": "wake", "method": 1, "error": "out of time"})
	resp := g.approve()
	conflict(t, resp, "BENCHMARK_RESULTS_MISSING", "failed: out of time")
	if msg := resp.errorMessage(t); strings.Contains(msg, need.Missing[0].DisplayID) == strings.Contains(msg, need.Missing[1].DisplayID) || strings.Contains(msg, off) {
		t.Errorf("it names the wrong ones: %s", msg)
	}
	// Under another name, as history, or voided, it does not count.
	few := fields{"key": "wake", "method": 1, "first": samples(5, 3)}
	g.store(with(g.runBody(few), fields{"environment": "heavy", "version": now}))
	g.store(with(g.runBody(few), fields{"history": true, "version": now}))
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING")
	g.on(now, few) // measured, though with too few events to be compared
	if need := g.need().Benchmarks; len(need.Missing) != 0 {
		t.Errorf("still missing %+v", need.Missing)
	}
	g.approve(fields{"without_results": "not needed"}).expectStatus(t, http.StatusOK)
	if got := g.need(); got.Version != now || got.ApprovedWithoutResults != "" || got.Benchmarks != nil || got.Status != models.GateStatusApproved {
		t.Errorf("approved as %+v", got.Gate)
	}
}

// The owner goes without results by saying why, and that is kept.
func TestApprovingAGateWithoutResults(t *testing.T) {
	g := newGateBench(t)
	g.define("read", "timed")
	g.hold("")
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING", "nothing names the version", "without_results")
	g.deployFixture.decide(g.owner, g.gate, fields{"decision": "reject", "notes": "n", "without_results": "x"}).expectStatus(t, http.StatusBadRequest)
	g.approve(fields{"without_results": strings.Repeat("x", 2001)}).expectStatus(t, http.StatusBadRequest)
	g.approve(fields{"without_results": "documents only"}).expectStatus(t, http.StatusOK)
	got := g.need()
	if got.ApprovedWithoutResults != "documents only" || got.DecidedBy == "" {
		t.Errorf("kept as %+v", got.Gate)
	}
	mustContain(t, string(g.do(http.MethodGet, "/lanes/"+g.lane.DisplayID+"/log", nil).Body), "was approved without benchmark results: ", "documents only", "gate_approved_without_results")
}

func (g *gateBench) do(method, path string, body any) *apiResponse {
	return g.deployFixture.do(method, path, body)
}

// Without a recorded deployment the submission names the version. With a later
// one in the same environment, its results count: only the last of several is
// measured.
func TestWhichVersionAGateIsFor(t *testing.T) {
	g := newGateBench(t)
	g.define("read", "timed")
	g.on("v1.2", timed("read", 1, 1))
	g.hold("v1.2")
	if need := g.need().Benchmarks; need.Version != "v1.2" || len(need.Missing) != 0 {
		t.Errorf("it needs %+v", need)
	}
	g.do(http.MethodPost, "/gates/"+g.gate+"/withdraw", fields{}).expectStatus(t, http.StatusOK)
	g.exec(t, `INSERT INTO deploys (project_id, wave_id, environment, version, status, started_at, finished_at)
		SELECT l.project_id, w.id, 'production', 'v1.3', 'succeeded', NOW(), NOW() FROM waves w JOIN lanes l ON l.id = w.lane_id WHERE w.id = $1`, g.wave.ID)
	g.do(http.MethodPost, "/gates/"+g.gate+"/submit", fields{"evidence": "e", "version": "v1.2"}).expectStatus(t, http.StatusOK)
	if need := g.need().Benchmarks; need.Version != "v1.3" || len(need.Missing) != 1 {
		t.Errorf("the recorded deployment does not win: %+v", need)
	}
	other := g.wave2(t)
	// Measured before it was deployed again, it says nothing of what came with v1.3.
	g.on("v1.4", timed("read", 1, 1))
	g.exec(t, `INSERT INTO deploys (project_id, wave_id, environment, version, status, started_at, finished_at)
		SELECT l.project_id, w.id, 'production', 'v1.4', 'succeeded', NOW(), NOW() + interval '1 hour' FROM waves w JOIN lanes l ON l.id = w.lane_id WHERE w.id = $1`, other)
	if need := g.need().Benchmarks; len(need.Missing) != 1 {
		t.Errorf("a result from before the deploy counts: %+v", need)
	}
	g.store(with(g.runBody(timed("read", 1, 1)), fields{"version": "v1.4", "measured_at": time.Now()}))
	if need := g.need().Benchmarks; need.Version != "v1.3" || len(need.Missing) != 0 {
		t.Errorf("a result of a later version does not count: %+v", need)
	}
	g.approve().expectStatus(t, http.StatusOK)
}

// wave2 is a wave of another lane.
func (g *gateBench) wave2(t *testing.T) string {
	return g.deployFixture.laneFixture.wave(t, g.activeLane(t, "Another").DisplayID, "W").ID
}

// A flag has to be fixed or accepted: no reason goes round it, a ticket does not
// end it, and a failed result does not hide it.
func TestAFlagKeepsAGateFromBeingApproved(t *testing.T) {
	g := newGateBench(t)
	flag := g.slow("read")
	g.hold("v2")
	g.on("v2", fields{"key": "read", "method": 1, "error": "no login"})
	g.store(with(g.runBody(timed("read", 9, 9)), fields{"environment": "heavy", "version": "v2"}))
	why := fields{"without_results": "a reason"}
	conflict(t, g.approve(why), "BENCHMARK_FLAGGED", "is worse in production, decision "+flag.DecisionKey)
	g.answer(flag.DecisionKey, "File a ticket")
	conflict(t, g.approve(why), "BENCHMARK_FLAGGED", "ticket "+g.tickets()[0].DisplayID)
	g.accept(flag.DecisionKey, "", fields{"supersede": true})
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING", "no login")
	g.exec(t, `UPDATE benchmark_flags SET accepted_until = '2020-01-01' WHERE id = $1`, flag.ID)
	conflict(t, g.approve(why), "BENCHMARK_FLAGGED")
	g.accept(flag.DecisionKey, "until "+day(time.Now(), 1), fields{"supersede": true})
	g.on("v2", timed("read", 130, 130))
	if need := g.need().Benchmarks; len(need.Missing)+len(need.Flagged) != 0 {
		t.Errorf("it needs %+v", need)
	}
	g.approve().expectStatus(t, http.StatusOK)
}

// Which environment gates look at is the owner's to say. When everything is
// measured under another name, everything is missing.
func TestTheEnvironmentOfGates(t *testing.T) {
	g := newGateBench(t)
	g.define("read", "timed")
	g.hold("v1")
	g.store(with(g.runBody(timed("read", 1, 1)), fields{"environment": "live", "version": "v1"}))
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING", "in production")
	set := func(name string) fields { return fields{"settings": fields{"benchmark_environment": name}} }
	g.refused(http.MethodPatch, "", set("live"), http.StatusForbidden, "OWNER_KEY_REQUIRED", "benchmark_environment")
	g.refused(http.MethodPatch, "", set(" live"), http.StatusBadRequest, "BAD_REQUEST", "settings.benchmark_environment")
	g.do(http.MethodPatch, "", set("production")).expectStatus(t, http.StatusOK) // as it is
	g.asOwner(http.MethodPatch, "", set("live")).expectStatus(t, http.StatusOK)
	var p models.Project
	g.do(http.MethodPatch, "", fields{"settings": fields{"benchmarks_not_needed": true}}).expectStatus(t, http.StatusOK).decodeData(t, &p)
	if !*p.Settings.BenchmarksNotNeeded || *p.Settings.BenchmarkEnvironment != "live" {
		t.Errorf("settings %+v", p.Settings)
	}
	g.approve().expectStatus(t, http.StatusOK)
}

// A project without active benchmarks has the gates it had.
func TestGatesWithoutActiveBenchmarks(t *testing.T) {
	g := newGateBench(t)
	g.define("read", "timed")
	g.patch("read", fields{"active": false, "reason": "r", "approved_by": "Ada"})
	g.hold("")
	body := string(g.do(http.MethodGet, "/gates/"+g.gate, nil).Body)
	for _, field := range []string{"benchmarks", `"version"`, "without_results"} {
		if strings.Contains(body, field) {
			t.Errorf("the gate has %s: %s", field, body)
		}
	}
	g.approve().expectStatus(t, http.StatusOK)
	if log := string(g.do(http.MethodGet, "/lanes/"+g.lane.DisplayID+"/log", nil).Body); strings.Contains(log, "benchmark") {
		t.Errorf("the log speaks of benchmarks: %s", log)
	}
}

// Runs that arrive at once open one flag.
func TestBadRunsAtOnceOpenOneFlag(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	bodies := []fields{b.runBody(timed("read", 130, 130)), b.runBody(timed("read", 140, 140)), b.runBody(timed("read", 150, 150))}
	done := make(chan int, len(bodies))
	for _, body := range bodies {
		go func() { done <- b.send(http.MethodPost, "/benchmark-runs", body).Status }()
	}
	for range bodies {
		if status := <-done; status != http.StatusCreated {
			t.Errorf("status %d", status)
		}
	}
	mustContain(t, b.decision(b.flag("read").DecisionKey).Question, "150 ms", "140 ms", "130 ms")
	var all []models.Decision
	b.send(http.MethodGet, "/decisions", nil).decodeItems(t, &all)
	if slices.ContainsFunc(all, func(d models.Decision) bool { return d.Status != models.DecisionStatusOpen }) || len(all) != 1 {
		t.Errorf("%d decisions", len(all))
	}
}

// An answer is about the number that was read. When a run or another proposal has
// changed it, nothing is recorded, whoever sends the answer and however.
func TestAnAnswerNamesWhatWasRead(t *testing.T) {
	ts := newTestServer(t)
	b := ts.newBenches()
	flag := b.slow("read")
	read := b.offered(flag.DecisionKey, "Accept")
	b.run(timed("read", 250, 250))
	b.refusedAnswer(flag.DecisionKey, read, http.StatusConflict, "ANSWER_OUT_OF_DATE", "250 ms now, measured on version commit5", "not the 130 ms")
	ts.mcp(b.p.APIKey).refuse(t, "hadron_decision", map[string]any{"key": flag.DecisionKey, "chosen": read, "decided_by": "Ada"}, "250 ms now")
	for _, chosen := range []string{"Accept", "accept for 90 days", "accept until " + day(time.Now(), 3), "accept ms"} {
		b.refusedAnswer(flag.DecisionKey, chosen, http.StatusBadRequest, "BAD_REQUEST", "Accept 250 ms for 90 days", "names the result that was read")
	}
	b.refusedAnswer(flag.DecisionKey, "accept 250 kB", http.StatusBadRequest, "BAD_REQUEST", "in ms, not kB")
	if d := b.decision(flag.DecisionKey); b.flag("read").Accepted || d.Status != models.DecisionStatusOpen || len(d.History) != 0 {
		t.Errorf("recorded as %+v", d)
	}
	b.accept(flag.DecisionKey, "")
	if flag = b.flag("read"); *flag.AcceptedValue != 250 {
		t.Errorf("accepted %v", *flag.AcceptedValue)
	}

	ask := func(key string, value float64, more ...fields) models.Decision {
		return b.propose("target", value, append(more, fields{"key": key})...)
	}
	ask("T", 400)
	ask("T", 900, fields{"supersedes": "T"})
	b.refusedAnswer("T", "Approve 400 ms", http.StatusConflict, "ANSWER_OUT_OF_DATE", "proposes 900 ms, and not the 400 ms")
	for _, chosen := range []string{"Approve", "Approve it", "Approve 900 kB", "Approved 900"} {
		b.refusedAnswer("T", chosen, http.StatusBadRequest, "BAD_REQUEST", "Approve 900 ms, or Reject")
	}
	if b.get("read").Target != nil {
		t.Error("a target is in force")
	}
	if d := b.answer("T", "approve 900 MS"); d.Chosen != "Approve 900 ms" || *b.get("read").Target != 900 {
		t.Errorf("approved as %+v", d)
	}
}

// An acceptance lasts to its day, also over a good run. It ends before by a
// result beyond its limit, by somebody, or with the baseline or method it was for.
func TestAnAcceptanceOutlastsAGoodRun(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	key := flag.DecisionKey
	b.accept(key, "")
	again := func(value float64, accepted bool) {
		t.Helper()
		b.run(timed("read", 100, 100))
		b.noFlag("read")
		b.run(timed("read", value, value))
		if got := b.flag("read"); got.Accepted != accepted || got.DecisionKey != key || (b.decision(key).Status == models.DecisionStatusDecided) != accepted {
			t.Errorf("at %v it is %+v", value, got)
		}
	}
	again(130, true)
	if options := b.decision(key).Options; options[len(options)-1] != "End the acceptance" {
		t.Errorf("offered %q", options)
	}
	b.run(timed("read", 135, 135))
	if got := b.offered(key, "Accept"); got != "Accept 135 ms for 90 days" {
		t.Errorf("after a later result it offers %s", got)
	}
	again(150, false)
	if options := b.decision(key).Options; slices.Contains(options, "End the acceptance") {
		t.Errorf("offered %q", options)
	}

	// Ended while the benchmark is well.
	b.accept(key, "")
	b.run(timed("read", 100, 100))
	b.refusedAnswer(key, "Accept 150", http.StatusConflict, "DECISION_SETTLED", "End the acceptance")
	b.answer(key, "end the acceptance", fields{"supersede": true})
	if c := b.history("read").Changes[0]; c.Field != models.BenchmarkFieldAcceptance || c.NewValue != nil {
		t.Errorf("recorded as %+v", c)
	}
	b.run(timed("read", 130, 130))
	if flag = b.flag("read"); flag.Accepted || flag.DecisionKey == key {
		t.Errorf("after it was ended: %+v", flag)
	}

	// By another baseline, and by another method, in every environment.
	b.accept(flag.DecisionKey, "")
	b.ok(http.MethodPost, "/benchmarks/read/baseline", fields{"value": 90, "environment": "production", "reason": "r"}, http.StatusOK, &models.BenchmarkStatus{})
	if flag = b.flag("read"); flag.Accepted {
		t.Error("accepted against another baseline")
	}
	mustContain(t, b.decision(flag.DecisionKey).Question, "was accepted until", "That has ended: its baseline was changed.")
	b.accept(flag.DecisionKey, "")
	b.patch("read", fields{"method": 2, "reason": "r", "approved_by": "Ada"})
	for _, v := range []float64{100, 100, 100, 130} {
		b.run(with(timed("read", v, v), fields{"method": 2}))
	}
	if b.flag("read").Accepted {
		t.Error("accepted with another method")
	}
}

// What was accepted is gone with its run: another bad result is a new question.
func TestVoidingTheAcceptedRunEndsTheAcceptance(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	for range 3 {
		b.run(timed("read", 100, 100))
	}
	void := func(run models.BenchmarkRunDetail) {
		t.Helper()
		b.ok(http.MethodPost, "/benchmark-runs/"+run.ID.String()+"/void", fields{"reason": "r", "approved_by": "Grace"}, http.StatusOK, &run)
	}
	faulty := b.run(timed("read", 900, 900))
	key := b.flag("read").DecisionKey
	b.accept(key, "")
	void(b.run(timed("read", 900, 900))) // another than the accepted one
	if !b.flag("read").Accepted {
		t.Error("voiding another run ended the acceptance")
	}
	void(faulty)
	b.noFlag("read")
	if c := b.history("read").Changes[0]; c.Field != models.BenchmarkFieldAcceptance || c.NewValue != nil || c.ApprovedBy != "Grace" || !strings.Contains(c.Reason, "was voided") {
		t.Errorf("recorded as %+v", c)
	}
	b.run(timed("read", 800, 800))
	if flag := b.flag("read"); flag.Accepted || b.decision(flag.DecisionKey).Status != models.DecisionStatusOpen {
		t.Errorf("nobody is asked about the next: %+v", flag)
	}

	// With a bad result behind it, which the flag is then about.
	b.accept(b.flag("read").DecisionKey, "")
	last := b.run(timed("read", 850, 850))
	b.accept(b.flag("read").DecisionKey, "", fields{"supersede": true})
	void(last)
	if flag := b.flag("read"); flag.Accepted || !strings.Contains(b.decision(flag.DecisionKey).Question, "That has ended: the run it was given for was voided.") {
		t.Errorf("the one before is %+v", flag)
	}
}

// What is stricter than when a result was accepted makes another problem of it.
// What is looser does not.
func TestWhatIsStricterEndsAnAcceptance(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	approved := fields{"reason": "r", "approved_by": "Ada"}
	b.accept(flag.DecisionKey, "")
	b.run(timed("read", 100, 100))
	b.patch("read", fields{"target": 50, "reason": "only proposed"})
	b.run(timed("read", 130, 130))
	if !b.flag("read").Accepted {
		t.Error("a proposal ended the acceptance")
	}
	b.run(timed("read", 100, 100))
	b.patch("read", with(approved, fields{"target": 50}))
	if flag = b.flag("read"); flag.Accepted || b.decision(flag.DecisionKey).Status != models.DecisionStatusOpen {
		t.Errorf("the missed target is hidden: %+v", flag)
	}
	for i, c := range []struct {
		change fields
		keeps  bool
	}{
		{fields{"target": 60}, true}, {fields{"target": 55}, false}, {fields{"limit_percent": 20}, true}, {fields{"limit_percent": 10}, false}, {fields{"name": "Another"}, true},
	} {
		b.accept(b.flag("read").DecisionKey, "")
		b.patch("read", with(approved, c.change))
		if got := b.flag("read"); got.Accepted != c.keeps {
			t.Errorf("%d: after %v it is %+v", i, c.change, got)
		}
		if c.keeps {
			b.answer(b.flag("read").DecisionKey, "End the acceptance", fields{"supersede": true})
		} else {
			mustContain(t, b.decision(b.flag("read").DecisionKey).Question, "stricter.")
		}
	}

	// A miss that is accepted before there is a baseline, and is worse than that.
	b.define("size", "exact", fields{"target": 10, "reason": "r", "approved_by": "Ada"})
	b.run(once("size", 90))
	b.accept(b.flag("size").DecisionKey, "")
	b.run(once("size", 50))
	if !b.flag("size").Accepted {
		t.Error("it ended before there was a baseline")
	}
	b.run(once("size", 50))
	if flag = b.flag("size"); flag.Accepted {
		t.Error("accepted though worse than the first baseline")
	}
}

// A baseline is proposed for what the method measures.
func TestABaselineIsProposedForItsMethod(t *testing.T) {
	b := newTestServer(t).newBenches()
	b.define("read", "timed")
	d := b.propose("baseline", 50, fields{"benchmark_environment": "production"})
	if d.BenchmarkProposal.Method != 1 {
		t.Errorf("proposed as %+v", d.BenchmarkProposal)
	}
	b.patch("read", fields{"method": 2, "reason": "r"})
	b.refusedAnswer(d.Key, "Approve 50 ms", http.StatusConflict, "DECISION_SETTLED", "proposed for method 1, and the benchmark is at method 2")
	if got := b.history("read").Baselines; len(got) != 0 {
		t.Errorf("baselines %+v", got)
	}
	b.answer(d.Key, "Reject")
	b.refused(http.MethodPost, "/decisions", fields{"key": "M", "question": "q", "benchmark_id": "read", "benchmark_environment": "production",
		"benchmark_proposal": fields{"field": "baseline", "value": 1, "method": 2}}, http.StatusBadRequest, "BAD_REQUEST", "benchmark_proposal.method: leave it out")
}

// Postgres cannot store a NUL: it is the sender's mistake, and not a fault.
func TestANULInAnAnswerOrAGate(t *testing.T) {
	g := newGateBench(t)
	flag := g.slow("read")
	g.ok(http.MethodPost, "/decisions", fields{"key": "Q", "question": "q", "lane_id": g.lane.DisplayID}, http.StatusCreated, &models.Decision{})
	for _, key := range []string{flag.DecisionKey, "Q"} {
		for _, field := range []string{"chosen", "note", "decided_by", "agent_id"} {
			body := with(fields{"chosen": "File a ticket", "decided_by": "Ada"}, fields{field: "a\x00"})
			g.refused(http.MethodPost, "/decisions/"+key+"/answer", body, http.StatusBadRequest, "BAD_REQUEST", field+": must not contain a NUL")
		}
	}
	g.answer("Q", "yes")
	for _, field := range []string{"version", "evidence"} {
		g.refused(http.MethodPost, "/gates/"+g.gate+"/submit", with(fields{"evidence": "e"}, fields{field: "a\x00"}), http.StatusBadRequest, "BAD_REQUEST", field+": must not contain a NUL")
	}
	g.hold("v1")
	for _, field := range []string{"without_results", "notes"} {
		if resp := g.approve(fields{field: "a\x00"}); resp.Status != http.StatusBadRequest || !strings.Contains(resp.errorMessage(t), field+": must not contain a NUL") {
			t.Errorf("%s: %d %s", field, resp.Status, resp.Body)
		}
	}
}

// A benchmark that is never measured where gates look has its flags elsewhere,
// and those count. One that is measured there too has the others to itself.
func TestAFlagElsewhereAtAGate(t *testing.T) {
	g := newGateBench(t)
	g.define("tokens", "exact")
	g.define("read", "exact")
	ci := func(key string, value float64) {
		g.store(with(g.runBody(once(key, value)), fields{"environment": "ci"}))
	}
	for _, v := range []float64{100, 100, 100, 130} {
		ci("tokens", v)
		ci("read", v)
	}
	g.on("v1", once("read", 1))
	g.hold("v1")
	flag := g.flag("tokens")
	need := g.need().Benchmarks
	if len(need.Missing) != 0 || len(need.Flagged) != 1 || need.Flagged[0].Environment != "ci" || need.Flagged[0].DecisionKey != flag.DecisionKey {
		t.Fatalf("it needs %+v", need)
	}
	conflict(t, g.approve(), "BENCHMARK_FLAGGED", "is worse in ci, decision "+flag.DecisionKey)
	// Neither history nor a failure there is a result to hold it to.
	g.store(with(g.runBody(once("tokens", 1)), fields{"history": true}))
	g.on("v1", fields{"key": "tokens", "method": 1, "error": "no login"})
	conflict(t, g.approve(fields{"without_results": "r"}), "BENCHMARK_FLAGGED", "is worse in ci")
	g.accept(flag.DecisionKey, "")
	g.approve(fields{"without_results": "r"}).expectStatus(t, http.StatusOK)
}

// One that is bad before anybody was asked says what will ask.
func TestABadBenchmarkWithoutAFlagAtAGate(t *testing.T) {
	g := newGateBench(t)
	flag := g.slow("read")
	g.hold("commit4")
	g.exec(t, `DELETE FROM decisions WHERE benchmark_flag_id = $1`, flag.ID)
	g.exec(t, `DELETE FROM benchmark_flags WHERE id = $1`, flag.ID)
	resp := g.approve()
	conflict(t, resp, "BENCHMARK_FLAGGED", "nobody was asked yet: the next run there, or a change to the benchmark, asks")
	if strings.Contains(resp.errorMessage(t), ", decision") {
		t.Errorf("it names a decision: %s", resp.errorMessage(t))
	}
}

// What a voided run measured does not count for the version.
func TestAVoidedRunAtAGate(t *testing.T) {
	g := newGateBench(t)
	g.define("read", "timed")
	run := g.store(with(g.runBody(timed("read", 1, 1)), fields{"version": "v1"}))
	g.hold("v1")
	if need := g.need().Benchmarks; len(need.Missing) != 0 {
		t.Errorf("it needs %+v", need)
	}
	g.ok(http.MethodPost, "/benchmark-runs/"+run.ID.String()+"/void", fields{"reason": "r", "approved_by": "Ada"}, http.StatusOK, &run)
	conflict(t, g.approve(), "BENCHMARK_RESULTS_MISSING", "read")
}

// The question of an earlier flag takes no answer for a later one.
func TestAnsweringAnEarlierFlag(t *testing.T) {
	b := newTestServer(t).newBenches()
	old := b.slow("read")
	b.run(timed("read", 100, 100))
	b.run(timed("read", 130, 130))
	now := b.flag("read")
	if now.ID == old.ID {
		t.Fatal("it is the same flag")
	}
	for _, chosen := range []string{"Accept 130 ms", "File a ticket", "Change the baseline to 130"} {
		b.ok(http.MethodGet, "/decisions/"+old.DecisionKey, nil, http.StatusOK, &models.DecisionDetail{})
		b.refused(http.MethodPost, "/decisions/"+old.DecisionKey+"/answer", fields{"chosen": chosen, "decided_by": "Ada", "supersede": true},
			http.StatusConflict, "DECISION_SETTLED", "flag it was about is closed")
	}
	if got := b.flag("read"); got.Accepted || got.TicketDisplayID != "" || b.decision(now.DecisionKey).Status != models.DecisionStatusOpen {
		t.Errorf("the later flag is %+v", got)
	}
}

// holdProject keeps every other writer of the project's benchmarks waiting until
// the returned function is called, which runs sql first.
func holdProject(t *testing.T, slug string) (release func(sql string, args ...any)) {
	t.Helper()
	ctx := context.Background()
	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, `SELECT 1 FROM projects WHERE slug = $1 FOR NO KEY UPDATE`, slug); err != nil {
		t.Fatal(err)
	}
	return func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// Answers that arrive at once file one ticket.
func TestAnswersAtOnceFileOneTicket(t *testing.T) {
	b := newTestServer(t).newBenches()
	flag := b.slow("read")
	release := holdProject(t, b.p.Slug)
	done := make(chan int, 3)
	for range cap(done) {
		go func() {
			done <- b.send(http.MethodPost, "/decisions/"+flag.DecisionKey+"/answer", fields{"chosen": "File a ticket", "decided_by": "Ada", "supersede": true}).Status
		}()
	}
	time.Sleep(300 * time.Millisecond) // until all have read what there is
	release(`SELECT 1`)
	stored := 0
	for range cap(done) {
		switch status := <-done; status {
		case http.StatusOK, http.StatusCreated:
			stored++
		case http.StatusConflict:
		default:
			t.Errorf("status %d", status)
		}
	}
	if n := len(b.tickets()); n != 1 || stored != 1 {
		t.Errorf("%d tickets, %d answers", n, stored)
	}
}

// A gate is decided on what is so when it is decided: an acceptance that ends in
// the meantime counts.
func TestAGateWaitsForWhoIsChangingABenchmark(t *testing.T) {
	g := newGateBench(t)
	flag := g.slow("read")
	g.accept(flag.DecisionKey, "")
	g.hold("commit4")
	if need := g.need().Benchmarks; len(need.Missing)+len(need.Flagged) != 0 {
		t.Fatalf("it needs %+v", need)
	}
	g.asOwner(http.MethodGet, "/gates/"+g.gate, nil)
	release := holdProject(t, g.benches.p.Slug)
	done := make(chan *apiResponse, 1)
	go func() { done <- g.deployFixture.decide(g.owner, g.gate, fields{"decision": "approve"}) }()
	time.Sleep(300 * time.Millisecond)
	release(`UPDATE benchmark_flags SET accepted_until = '2020-01-01' WHERE id = $1`, flag.ID)
	conflict(t, <-done, "BENCHMARK_FLAGGED")
}

package githubsync

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/cli"
)

// The tests in this file are ac-3: an event the coordinator reported and the
// same event from the sync are stored once, whichever comes first, for every
// type the sync writes. The coordinator reports with the real CLI
// (`hadron event ...`), so what is compared is what a coordinator's call
// produces, not a body made up to match.

// hadron runs the CLI against the fixture's API with the project's agent
// key, as a coordinator does.
func (f *fixture) hadron(args ...string) {
	f.t.Helper()
	f.t.Setenv("HADRON_API_URL", f.api.URL)
	f.t.Setenv("HADRON_PROJECT", f.slug)
	f.t.Setenv("HADRON_API_KEY", f.key)
	if err := cli.Run(args); err != nil {
		f.t.Fatalf("hadron %s: %v", strings.Join(args, " "), err)
	}
}

// step is one thing that happens to a pull request: what GitHub then shows,
// and the call the coordinator makes to report it.
type step struct {
	name   string
	github func()
	report []string
	f      *fixture
}

// report0 has the coordinator report the step.
func (s step) report0() { s.f.hadron(s.report...) }

// lifecycle is a pull request that opens, passes CI, is queued, dropped,
// queued again and merged: one event of every type the sync writes, and a
// second queueing.
func lifecycle(f *fixture, ticket string) (*pullRequest, []step) {
	var pr *pullRequest
	number := func() string { return fmt.Sprint(pr.Number) }
	merge := sha("0123456789abcdef")
	steps := []step{
		{"pr_opened", func() { pr = f.gh.open(ticket+" lifecycle", "lifecycle", "", 6*time.Hour) }, nil, f},
		{"ci", func() { f.gh.ci(pr.Head.SHA, "completed", "success", 5*time.Hour, 7*time.Minute) }, nil, f},
		{"merge_queued", func() { f.gh.queueEvent(pr, "added_to_merge_queue", 4*time.Hour) }, nil, f},
		{"merge_dropped", func() { f.gh.queueEvent(pr, "removed_from_merge_queue", 3*time.Hour) }, nil, f},
		{"merge_queued again", func() { f.gh.queueEvent(pr, "added_to_merge_queue", 2*time.Hour) }, nil, f},
		{"merged", func() {
			f.gh.queueEvent(pr, "removed_from_merge_queue", time.Hour+time.Second)
			f.gh.merge(pr, merge, time.Hour)
		}, nil, f},
	}
	// The reports are written once the pull request has its number. They
	// are the calls of the agent brief: a twelve-character commit, CI by
	// result, minutes and attempt, a drop by its reason alone.
	reports := func() [][]string {
		return [][]string{
			{"event", ticket, "pr_opened", "pr_number=" + number(), "pr_url=" + pr.HTMLURL, "branch=lifecycle"},
			{"event", ticket, "ci", "result=pass", "minutes=7", "attempt=1"},
			{"event", ticket, "merge_queued", "pr_number=" + number()},
			{"event", ticket, "merge_dropped", "reason=flaky"},
			{"event", ticket, "merge_queued", "pr_number=" + number()},
			{"event", ticket, "merged", "pr_number=" + number(), "commit_sha=" + merge[:12]},
		}
	}
	steps[0].github()
	for i, report := range reports() {
		steps[i].report = report
	}
	steps[0].github = func() {}
	return pr, steps
}

const lifecycleEvents = "pr_opened=1 ci=1 merge_queued=2 merge_dropped=1 merged=1"

func TestDedupeCoordinatorAndSyncInEveryOrder(t *testing.T) {
	orders := []struct {
		name string
		// run plays the steps: github() makes GitHub show a step, report()
		// has the coordinator report it, sync() runs the job.
		run func(steps []step, sync func())
	}{
		{"the coordinator reports everything, then the sync runs", func(steps []step, sync func()) {
			for _, s := range steps {
				s.github()
			}
			for _, s := range steps {
				s.report0()
			}
			sync()
		}},
		{"the sync records everything, then the coordinator reports late", func(steps []step, sync func()) {
			for _, s := range steps {
				s.github()
			}
			sync()
			for _, s := range steps {
				s.report0()
			}
		}},
		{"step by step, the coordinator first", func(steps []step, sync func()) {
			for _, s := range steps {
				s.github()
				s.report0()
				sync()
			}
		}},
		{"step by step, the sync first", func(steps []step, sync func()) {
			for _, s := range steps {
				s.github()
				sync()
				s.report0()
			}
		}},
		{"step by step, taking turns to be first", func(steps []step, sync func()) {
			for i, s := range steps {
				s.github()
				if i%2 == 0 {
					s.report0()
					sync()
				} else {
					sync()
					s.report0()
				}
			}
		}},
		{"step by step, taking turns the other way", func(steps []step, sync func()) {
			for i, s := range steps {
				s.github()
				if i%2 == 1 {
					s.report0()
					sync()
				} else {
					sync()
					s.report0()
				}
			}
		}},
	}
	for i, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			f := newFixture(t)
			ticket := f.ticket("Lifecycle")
			pr, steps := lifecycle(f, ticket)
			for i := range steps {
				steps[i].f = f
			}
			order.run(steps, func() { f.mustSync() })
			// However it went, one more run and one more round of reports
			// change nothing.
			if got := f.counts(ticket); got != lifecycleEvents {
				t.Fatalf("events: %q, want %q", got, lifecycleEvents)
			}
			// The reports repeated are those whose repeat the coordinator's
			// own keys define: a queueing or a drop reported again after a
			// later one is, to a reporter that only has the time of the
			// report, a new queueing or drop, with or without the sync.
			f.mustSync()
			for _, i := range []int{0, 1, 5} {
				steps[i].report0()
			}
			if got := f.counts(ticket); got != lifecycleEvents {
				t.Errorf("after another run and the reports again: %q, want %q", got, lifecycleEvents)
			}

			// The one CI run is known by both names, the coordinator's
			// attempt and the sync's commit, unless the coordinator had
			// reported the merge before the sync first looked: a pull
			// request whose merge is on the ticket is not asked about.
			ci := f.events(ticket, "ci")[0]
			if fmt.Sprint(ci.Data["attempt"]) != "1" || fmt.Sprint(ci.Data["pr_number"]) != fmt.Sprint(pr.Number) ||
				(ci.Data["head_sha"] != pr.Head.SHA && !(i == 0 && ci.Data["head_sha"] == nil)) {
				t.Errorf("the ci event = %+v, want attempt 1 and the head commit", ci.Data)
			}
			// The merge commit as twelve characters and as forty is one
			// commit; whichever came first is the one stored.
			if merged := f.events(ticket, "merged")[0]; !strings.HasPrefix(sha("0123456789abcdef"), fmt.Sprint(merged.Data["commit_sha"])) {
				t.Errorf("merged commit_sha = %v", merged.Data["commit_sha"])
			}
		})
	}
}

// Each CI run is one event, also when two runs end the same way: two failures
// on two commits and then a pass are three events, whoever reports first.
func TestDedupeCIRunsWithTheSameResult(t *testing.T) {
	for _, coordinatorFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("coordinator first=%v", coordinatorFirst), func(t *testing.T) {
			f := newFixture(t)
			ticket := f.ticket("Three runs")
			pr := f.gh.open(ticket+" three runs", "three-runs", "", 6*time.Hour)
			f.mustSync()

			results := []string{"failure", "failure", "success"}
			for i, conclusion := range results {
				commit := sha(fmt.Sprintf("c%d", i+1))
				f.gh.update(func() { pr.Head.SHA, pr.UpdatedAt = commit, time.Now().UTC() })
				f.gh.ci(commit, "completed", conclusion, time.Duration(50-10*i)*time.Minute, 4*time.Minute)
				result := map[string]string{"failure": "fail", "success": "pass"}[conclusion]
				report := func() { f.hadron("event", ticket, "ci", "result="+result, "minutes=4", fmt.Sprintf("attempt=%d", i+1)) }
				if coordinatorFirst {
					report()
					f.mustSync()
				} else {
					f.mustSync()
					report()
				}
				f.mustSync()
				report()
			}
			ci := f.events(ticket, "ci")
			if len(ci) != 3 {
				t.Fatalf("%d ci events, want 3: %+v", len(ci), ci)
			}
			seen := map[string]bool{}
			for _, e := range ci {
				seen[fmt.Sprintf("%v on %v", e.Data["attempt"], e.Data["head_sha"])] = true
				if e.Data["attempt"] == nil || e.Data["head_sha"] == nil {
					t.Errorf("a ci event was not paired: %+v", e.Data)
				}
			}
			for i := range results {
				if want := fmt.Sprintf("%d on %s", i+1, sha(fmt.Sprintf("c%d", i+1))); !seen[want] {
					t.Errorf("no ci event for attempt %s: %v", want, seen)
				}
			}
		})
	}
}

// A coordinator that knows the commit sends it, and the two reports match on
// it exactly, whatever their times.
func TestDedupeCIByCommit(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("By commit")
	pr := f.gh.open(ticket+" by commit", "by-commit", "", 3*time.Hour)
	f.gh.ci(pr.Head.SHA, "completed", "success", 2*time.Hour, 6*time.Minute)
	f.mustSync()

	// Twelve characters, in capitals, name the commit the sync stored whole.
	short := strings.ToUpper(pr.Head.SHA[:12])
	if status := f.post(ticket, "ci", map[string]any{"result": "pass", "attempt": 1, "head_sha": short}); status != 200 {
		t.Errorf("a report of the same commit answered %d, want 200", status)
	}
	// The same commit failing is another event, and so is another commit.
	if status := f.post(ticket, "ci", map[string]any{"result": "fail", "attempt": 2, "head_sha": short}); status != 201 {
		t.Errorf("a different result on the commit answered %d, want 201", status)
	}
	if status := f.post(ticket, "ci", map[string]any{"result": "pass", "head_sha": sha("9999")}); status != 201 {
		t.Errorf("another commit answered %d, want 201", status)
	}
	if status := f.post(ticket, "ci", map[string]any{"result": "pass", "head_sha": sha("9999")[:12]}); status != 200 {
		t.Errorf("the other commit again answered %d, want 200", status)
	}
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1 ci=3" {
		t.Errorf("events: %q", got)
	}
	if ci := f.events(ticket, "ci")[0]; fmt.Sprint(ci.Data["attempt"]) != "1" || ci.Data["head_sha"] != pr.Head.SHA {
		t.Errorf("the sync's event did not take the attempt: %+v", ci.Data)
	}

	// A ci report with neither an attempt nor a commit has nothing to be
	// matched by, and is always stored: that rule is unchanged.
	if status := f.post(ticket, "ci", map[string]any{"result": "pass"}); status != 201 {
		t.Errorf("a bare ci report answered %d, want 201", status)
	}
	// A report made before the run began cannot be about it.
	early := f.ticket("Reported early")
	earlyPR := f.gh.open(early+" early", "early", "", 3*time.Hour)
	f.mustSync()
	f.hadron("event", early, "ci", "result=pass", "attempt=1", "--at="+time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339))
	f.gh.ci(earlyPR.Head.SHA, "completed", "success", 30*time.Minute, 5*time.Minute)
	f.mustSync()
	if got := f.counts(early); got != "pr_opened=1 ci=2" {
		t.Errorf("a report older than the run was taken for it: %q", got)
	}
}

// A drop the coordinator reported for a ticket that had no queueing on it was
// stored without a key. The sync's report of that drop takes it over.
func TestDedupeADropReportedWithoutItsQueueing(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Dropped")
	pr := f.gh.open(ticket+" dropped", "dropped", "", 5*time.Hour)
	f.gh.queueEvent(pr, "added_to_merge_queue", 4*time.Hour)
	f.gh.queueEvent(pr, "removed_from_merge_queue", 3*time.Hour)

	f.hadron("event", ticket, "merge_dropped", "reason=conflict")
	f.mustSync()
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1 merge_queued=1 merge_dropped=1" {
		t.Fatalf("events: %q, want one drop", got)
	}
	drop := f.events(ticket, "merge_dropped")[0]
	if drop.Data["reason"] != "conflict" || drop.Source != "coordinator" || fmt.Sprint(drop.Data["pr_number"]) != fmt.Sprint(pr.Number) {
		t.Errorf("the drop = %+v, want the coordinator's, with the pull request filled in", drop)
	}
	// And the coordinator saying it again is the same drop.
	f.hadron("event", ticket, "merge_dropped", "reason=conflict")
	if got := f.counts(ticket); got != "pr_opened=1 merge_queued=1 merge_dropped=1" {
		t.Errorf("after the coordinator repeated the drop: %q", got)
	}
}

// Two pull requests of one ticket each have their own events.
func TestDedupeTwoPullRequestsOfOneTicket(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Two pull requests")
	first := f.gh.open(ticket+" first", "first", "", 8*time.Hour)
	f.gh.ci(first.Head.SHA, "completed", "failure", 7*time.Hour, 3*time.Minute)
	f.gh.queueEvent(first, "added_to_merge_queue", 6*time.Hour)
	f.gh.queueEvent(first, "removed_from_merge_queue", 5*time.Hour)
	second := f.gh.open(ticket+" second", "second", "", 4*time.Hour)
	f.gh.ci(second.Head.SHA, "completed", "success", 3*time.Hour, 3*time.Minute)
	f.gh.queueEvent(second, "added_to_merge_queue", 2*time.Hour)
	f.gh.queueEvent(second, "removed_from_merge_queue", time.Hour)

	f.mustSync()
	f.mustSync()
	const want = "pr_opened=2 ci=2 merge_queued=2 merge_dropped=2"
	if got := f.counts(ticket); got != want {
		t.Fatalf("events: %q, want %q", got, want)
	}
	// The coordinator's late reports of the second pull request are the
	// events the sync stored.
	f.hadron("event", ticket, "merge_queued", fmt.Sprintf("pr_number=%d", second.Number))
	f.hadron("event", ticket, "merge_dropped", "reason=failure")
	f.hadron("event", ticket, "ci", "result=pass", "attempt=1", fmt.Sprintf("pr_number=%d", second.Number))
	f.hadron("event", ticket, "ci", "result=fail", "attempt=1", fmt.Sprintf("pr_number=%d", first.Number))
	if got := f.counts(ticket); got != want {
		t.Errorf("after the coordinator's reports: %q, want %q", got, want)
	}
}

// With merged_means_done on, the first report of a merge closes the ticket
// and the second changes nothing: closed_by stays who closed it.
func TestDedupeMergeClosesOnce(t *testing.T) {
	f := newFixture(t)
	f.setting("merged_means_done", true)
	bySync, byCoordinator := f.ticket("Closed by the sync"), f.ticket("Closed by the coordinator")
	one := f.gh.open(bySync+" one", "one", "", 2*time.Hour)
	two := f.gh.open(byCoordinator+" two", "two", "", 2*time.Hour)
	f.gh.merge(one, sha("1111"), time.Hour)
	f.gh.merge(two, sha("2222"), time.Hour)

	f.hadron("event", byCoordinator, "merged", fmt.Sprintf("pr_number=%d", two.Number), "commit_sha="+sha("2222")[:12])
	f.mustSync()
	f.hadron("event", bySync, "merged", fmt.Sprintf("pr_number=%d", one.Number), "commit_sha="+sha("1111")[:12])

	if got := f.read(bySync); got.Status != "done" || got.ClosedBy != "github_sync" || got.CommitSHA != sha("1111") {
		t.Errorf("%s = %+v, want closed by github_sync with the whole commit", bySync, got)
	}
	if got := f.read(byCoordinator); got.Status != "done" || got.ClosedBy == "github_sync" || got.ClosedBy == "" {
		t.Errorf("%s = %+v, want closed by the coordinator's key", byCoordinator, got)
	}
	// The pull request whose merge the coordinator reported first was done
	// with when the sync looked, so it asked nothing about it.
	if f.counts(bySync) != "pr_opened=1 merged=1" || f.counts(byCoordinator) != "merged=1" {
		t.Errorf("events: %q and %q", f.counts(bySync), f.counts(byCoordinator))
	}
}

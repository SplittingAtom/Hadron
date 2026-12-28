package githubsync

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ac-1: with the job on, opening and merging a pull request that names a
// ticket records the events with no agent call.
func TestSyncRecordsOpenCIAndMerge(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Fix the login")
	pr := f.gh.open(ticket+": fix the login", "fix-login", "", 2*time.Hour)

	out := f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1" {
		t.Fatalf("after the pull request opened: %q, want pr_opened=1\n%s", got, out)
	}
	opened := f.events(ticket, "pr_opened")[0]
	if opened.Source != "github_sync" || opened.Data["pr_url"] != pr.HTMLURL || opened.Data["branch"] != "fix-login" ||
		fmt.Sprint(opened.Data["pr_number"]) != fmt.Sprint(pr.Number) || !opened.At.Equal(pr.CreatedAt) {
		t.Errorf("pr_opened = %+v, want source github_sync, the pull request's URL, branch, number and creation time", opened)
	}
	if !strings.Contains(out, ticket+": recorded pr_opened for pull request #") || !strings.Contains(out, "1 events recorded") {
		t.Errorf("the run did not say what it recorded:\n%s", out)
	}
	// With merged_means_done off nothing moves.
	if got := f.read(ticket).Status; got != "ready" && got != "backlog" {
		t.Errorf("status = %s: the event moved the ticket with merged_means_done off", got)
	}

	// CI still running: nothing to report. Then it passes.
	f.gh.ci(pr.Head.SHA, "in_progress", "", 20*time.Minute, 0)
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1" {
		t.Errorf("while CI runs: %q, want no ci event", got)
	}
	f.gh.ci(pr.Head.SHA, "completed", "success", 20*time.Minute, 7*time.Minute)
	f.mustSync()
	ci := f.events(ticket, "ci")
	if len(ci) != 1 || ci[0].Data["result"] != "pass" || ci[0].Data["head_sha"] != pr.Head.SHA || ci[0].Data["minutes"] != float64(7) ||
		ci[0].Source != "github_sync" || ci[0].Data["attempt"] != nil {
		t.Fatalf("ci = %+v, want one pass on the head commit, 7 minutes, no attempt", ci)
	}

	// Merged.
	merge := sha("beef")
	f.gh.merge(pr, merge, time.Minute)
	out = f.mustSync()
	merged := f.events(ticket, "merged")
	if len(merged) != 1 || merged[0].Data["commit_sha"] != merge || merged[0].Source != "github_sync" || !merged[0].At.Equal(*pr.MergedAt) {
		t.Fatalf("merged = %+v\n%s", merged, out)
	}
	if got := f.counts(ticket); got != "pr_opened=1 ci=1 merged=1" {
		t.Errorf("events: %q", got)
	}
	if f.read(ticket).Status == "done" {
		t.Error("the merge closed the ticket with merged_means_done off")
	}

	// A pull request whose merge is recorded costs nothing more: the next
	// run reads the two lists and asks nothing about it.
	f.gh.reset()
	out = f.mustSync()
	if n := f.gh.requestCount(); n != 2 {
		t.Errorf("a run with nothing new made %d requests, want the 2 lists", n)
	}
	if !strings.Contains(out, "0 events recorded, 0 already known") || f.counts(ticket) != "pr_opened=1 ci=1 merged=1" {
		t.Errorf("a second run changed something:\n%s", out)
	}
}

// A pull request that opens, passes CI and merges between two runs is
// recorded whole by the run that first sees it, in the order it happened.
func TestSyncRecordsAPullRequestFirstSeenMerged(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Quick fix")
	pr := f.gh.open("A quick fix", strings.ToLower(ticket)+"-quick-fix", "", 30*time.Minute)
	f.gh.ci(pr.Head.SHA, "completed", "success", 25*time.Minute, 3*time.Minute)
	f.gh.merge(pr, sha("cafe"), 10*time.Minute)

	f.mustSync()
	var order []string
	for _, e := range f.events(ticket, "") {
		order = append(order, e.Type)
	}
	if got := strings.Join(order, " "); got != "pr_opened ci merged" {
		t.Errorf("events in order: %q, want pr_opened ci merged", got)
	}
}

func TestSyncCIFailThenPassOnANewCommit(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Flaky build")
	pr := f.gh.open(ticket+" build", "build", "", 3*time.Hour)
	first := pr.Head.SHA

	// A failed job while another is still running is not yet a result.
	f.gh.update(func() {
		begin := time.Now().Add(-time.Hour).UTC()
		f.gh.runs[first] = []workflowRun{
			{WorkflowID: 1, RunNumber: 1, Status: "completed", Conclusion: "failure", RunStartedAt: begin, UpdatedAt: begin.Add(4 * time.Minute)},
			{WorkflowID: 2, RunNumber: 1, Status: "queued", RunStartedAt: begin},
		}
	})
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1" {
		t.Fatalf("with one workflow pending: %q", got)
	}
	f.gh.update(func() {
		f.gh.runs[first][1].Status, f.gh.runs[first][1].Conclusion = "completed", "success"
		f.gh.runs[first][1].UpdatedAt = f.gh.runs[first][0].RunStartedAt.Add(9 * time.Minute)
	})
	f.mustSync()
	f.mustSync() // and again: the same result on the same commit is one event
	ci := f.events(ticket, "ci")
	if len(ci) != 1 || ci[0].Data["result"] != "fail" || ci[0].Data["minutes"] != float64(9) {
		t.Fatalf("ci = %+v, want one fail of 9 minutes", ci)
	}

	// A fix is pushed: a new head commit, and CI passes on it by a commit
	// status this time.
	second := sha("b2b2")
	f.gh.update(func() {
		pr.Head.SHA, pr.UpdatedAt = second, time.Now().UTC()
		at := time.Now().Add(-10 * time.Minute).UTC()
		status := &combinedStatus{State: "success", TotalCount: 1}
		status.Statuses = append(status.Statuses, struct {
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}{at, at.Add(5 * time.Minute)})
		f.gh.statuses[second] = status
	})
	f.mustSync()
	ci = f.events(ticket, "ci")
	if len(ci) != 2 || ci[1].Data["result"] != "pass" || ci[1].Data["head_sha"] != second {
		t.Fatalf("ci after the fix = %+v, want a fail and then a pass on the new commit", ci)
	}

	// A re-run on the same commit that ends differently is a new event.
	f.gh.update(func() { f.gh.statuses[second].State = "failure" })
	f.mustSync()
	if ci = f.events(ticket, "ci"); len(ci) != 3 || ci[2].Data["result"] != "fail" {
		t.Errorf("ci after the re-run failed = %+v", ci)
	}
}

// ac-2: with merged_means_done on, the merge closes the ticket with the
// merge as evidence and closed_by github_sync. With it off nothing moves.
func TestSyncMergedMeansDone(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("merged_means_done=%v", on), func(t *testing.T) {
			f := newFixture(t)
			f.setting("merged_means_done", on)
			ticket := f.ticket("Ship it")
			f.call(http.MethodPost, f.base()+"/tickets/"+ticket+"/transition", f.key, map[string]any{"status": "ready"}, http.StatusOK, nil)
			f.call(http.MethodPost, f.base()+"/tickets/"+ticket+"/claim", f.key, map[string]any{"agent_id": "impl-1"}, http.StatusOK, nil)

			pr := f.gh.open("Ship it ("+ticket+")", "ship-it", "", time.Hour)
			out := f.mustSync()
			wantStatus := map[bool]string{true: "in_review", false: "in_progress"}[on]
			if got := f.read(ticket); got.Status != wantStatus {
				t.Fatalf("after pr_opened: status %s, want %s\n%s", got.Status, wantStatus, out)
			}

			merge := sha("d00d")
			f.gh.merge(pr, merge, 2*time.Minute)
			out = f.mustSync()
			got := f.read(ticket)
			if !on {
				if got.Status != "in_progress" || got.ClosedBy != "" || got.CommitSHA != "" {
					t.Errorf("merged_means_done off, and the ticket moved: %+v", got)
				}
				if strings.Contains(out, "ticket moved from") || !strings.Contains(out, "0 tickets moved") {
					t.Errorf("the run says it moved a ticket:\n%s", out)
				}
				return
			}
			if got.Status != "done" || got.ClosedBy != "github_sync" || got.CommitSHA != merge ||
				got.PullRequestURL != pr.HTMLURL || got.Branch != "ship-it" || !strings.Contains(got.CompletionSummary, fmt.Sprintf("#%d", pr.Number)) {
				t.Errorf("the closed ticket = %+v, want done, closed_by github_sync, the merge commit, the pull request's URL and branch", got)
			}
			if !strings.Contains(out, "ticket moved from in_review to done") || !strings.Contains(out, "1 tickets moved") {
				t.Errorf("the run did not say it closed the ticket:\n%s", out)
			}
		})
	}
}

// The merge queue: each queueing, each drop, and the removal GitHub makes a
// second before it merges, which is not a drop.
func TestSyncMergeQueue(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Queued work")
	pr := f.gh.open(ticket+" queued work", "queued", "", 5*time.Hour)

	f.gh.queueEvent(pr, "labeled", 4*time.Hour)
	f.gh.queueEvent(pr, "added_to_merge_queue", 3*time.Hour)
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1 merge_queued=1" {
		t.Fatalf("after queueing: %q", got)
	}

	// Taken out a moment ago: not yet known to be a drop.
	f.gh.queueEvent(pr, "removed_from_merge_queue", 5*time.Second)
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1 merge_queued=1" {
		t.Fatalf("a removal seconds old was read as a drop: %q", got)
	}
	// The same removal, two hours old: a drop.
	f.gh.update(func() {
		f.gh.history[pr.Number][2].CreatedAt = time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	})
	f.mustSync()
	dropped := f.events(ticket, "merge_dropped")
	if len(dropped) != 1 || dropped[0].Data["reason"] != "failure" || fmt.Sprint(dropped[0].Data["pr_number"]) != fmt.Sprint(pr.Number) || dropped[0].Source != "github_sync" {
		t.Fatalf("merge_dropped = %+v", dropped)
	}

	// Queued again, and merged by the queue: GitHub removes it from the
	// queue one second before the merge.
	f.gh.queueEvent(pr, "added_to_merge_queue", time.Hour)
	f.gh.queueEvent(pr, "removed_from_merge_queue", 10*time.Minute+time.Second)
	f.gh.merge(pr, sha("f00d"), 10*time.Minute)
	f.mustSync()
	f.mustSync()
	if got := f.counts(ticket); got != "pr_opened=1 merge_queued=2 merge_dropped=1 merged=1" {
		t.Errorf("after the queue merged it: %q, want two queueings, one drop and the merge", got)
	}

	// With merge queue reading off, the history is not asked for.
	other := f.ticket("Not queued")
	second := f.gh.open(other+" not queued", "nq", "", time.Hour)
	f.gh.queueEvent(second, "added_to_merge_queue", 30*time.Minute)
	f.gh.reset()
	if code, out := f.sync(map[string]string{MergeQueueEnv: "false"}); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := f.counts(other); got != "pr_opened=1" {
		t.Errorf("with merge queue reading off: %q", got)
	}
	for _, request := range f.gh.requests {
		if strings.Contains(request, "/issues/") {
			t.Errorf("merge queue reading is off and the run asked for %s", request)
		}
	}
}

// A pull request that names a ticket as partial is logged on it and never
// moves it; several tickets each get the events; a key that names no ticket,
// or another project's, is passed over.
func TestSyncMentions(t *testing.T) {
	f := newFixture(t)
	f.setting("merged_means_done", true)
	whole, alsoWhole, part := f.ticket("Whole"), f.ticket("Also whole"), f.ticket("Part")
	other := newFixture(t) // another project, with its own code and tickets
	foreign := other.ticket("Another project's")

	body := fmt.Sprintf("Closes %s and %s.\n\nPart of %s. Also see %s-99999 and %s.", whole, alsoWhole, part, f.code, foreign)
	pr := f.gh.open("Two tickets at once", "two-at-once", body, time.Hour)
	out := f.mustSync()

	for _, ticket := range []string{whole, alsoWhole} {
		if got := f.counts(ticket); got != "pr_opened=1" {
			t.Errorf("%s: %q, want pr_opened=1", ticket, got)
		}
	}
	if got := f.counts(part); got != "" {
		t.Errorf("the ticket named as partial has events: %q", got)
	}
	notes := f.notes(part)
	if len(notes) != 1 || !strings.Contains(notes[0].Message, fmt.Sprintf("Pull request #%d names this ticket as partial", pr.Number)) ||
		!strings.Contains(notes[0].Message, pr.HTMLURL) || notes[0].Metadata["source"] != "github_sync" {
		t.Errorf("the partial ticket's log = %+v", notes)
	}
	if got := other.counts(foreign); got != "" || len(other.notes(foreign)) != 0 {
		t.Errorf("another project's ticket was touched: %q", got)
	}
	if !strings.Contains(out, "1 unknown ticket keys") || !strings.Contains(out, "1 log notes") {
		t.Errorf("the summary does not count the unknown key and the note:\n%s", out)
	}

	// The merge closes the two it names in full and leaves the partial one.
	f.gh.merge(pr, sha("abcd"), time.Minute)
	f.mustSync()
	f.mustSync()
	for _, ticket := range []string{whole, alsoWhole} {
		if got := f.read(ticket); got.Status != "done" || got.ClosedBy != "github_sync" {
			t.Errorf("%s = %+v, want done by github_sync", ticket, got)
		}
	}
	if got := f.read(part); got.Status == "done" || got.Status == "in_review" {
		t.Errorf("the partial ticket moved to %s", got.Status)
	}
	if notes = f.notes(part); len(notes) != 2 {
		t.Errorf("the partial ticket has %d notes after the merge, want 2 (named, merged), each once: %+v", len(notes), notes)
	}
	if got := f.counts(part); got != "" {
		t.Errorf("the partial ticket has events after the merge: %q", got)
	}
}

// A pull request closed without merging records no event. A ticket that had
// its pr_opened event gets a line in its log, once, and stays where it is.
func TestSyncClosedWithoutMerging(t *testing.T) {
	f := newFixture(t)
	f.setting("merged_means_done", true)
	seen, unseen := f.ticket("Seen open"), f.ticket("Never seen open")

	pr := f.gh.open(seen+" attempt one", "attempt-one", "", 2*time.Hour)
	f.mustSync()
	f.gh.update(func() { pr.State, pr.UpdatedAt = "closed", time.Now().UTC() })
	abandoned := f.gh.open(unseen+" abandoned", "abandoned", "", 2*time.Hour)
	f.gh.update(func() { abandoned.State, abandoned.UpdatedAt = "closed", time.Now().UTC() })

	f.mustSync()
	f.mustSync()
	if got := f.counts(seen); got != "pr_opened=1" {
		t.Errorf("%s: %q", seen, got)
	}
	notes := f.notes(seen)
	if len(notes) != 1 || !strings.Contains(notes[0].Message, "closed without merging") {
		t.Errorf("the log of the ticket whose pull request closed = %+v, want one line", notes)
	}
	if got := f.read(seen).Status; got == "done" || got == "cancelled" {
		t.Errorf("the ticket moved to %s", got)
	}
	if f.counts(unseen) != "" || len(f.notes(unseen)) != 0 {
		t.Errorf("a pull request never seen open left something on its ticket: %q %+v", f.counts(unseen), f.notes(unseen))
	}
}

// Closed pull requests older than the look-back are not read; open ones
// always are.
func TestSyncLookBack(t *testing.T) {
	f := newFixture(t)
	old, recent, stale := f.ticket("Merged last week"), f.ticket("Merged an hour ago"), f.ticket("Open for a month")
	f.gh.merge(f.gh.open(old+" old", "old", "", 9*24*time.Hour), sha("0a0a"), 7*24*time.Hour)
	f.gh.merge(f.gh.open(recent+" recent", "recent", "", 9*24*time.Hour), sha("0b0b"), time.Hour)
	f.gh.open(stale+" stale", "stale", "", 30*24*time.Hour)

	f.mustSync()
	if got := f.counts(old); got != "" {
		t.Errorf("a merge older than the look-back was recorded: %q", got)
	}
	if got := f.counts(recent); got != "pr_opened=1 merged=1" {
		t.Errorf("%s: %q", recent, got)
	}
	if got := f.counts(stale); got != "pr_opened=1" {
		t.Errorf("%s: %q", stale, got)
	}
	// A longer look-back for one run catches up.
	if code, out := f.sync(map[string]string{LookBackEnv: "240h"}); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := f.counts(old); got != "pr_opened=1 merged=1" {
		t.Errorf("with a 10 day look-back: %q", got)
	}
}

// --dry-run reads and decides and records nothing.
func TestSyncDryRun(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Dry")
	f.gh.merge(f.gh.open(ticket+" dry", "dry", "", time.Hour), sha("d1d1"), time.Minute)
	code, out := f.sync(nil, "--dry-run")
	if code != 0 || !strings.Contains(out, "would record merged") || !strings.Contains(out, "dry run: nothing was recorded") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if got := f.counts(ticket); got != "" {
		t.Errorf("a dry run recorded %q", got)
	}
}

// A run that names no project reads every project that has the setting on,
// and passes over one with no repository.
func TestSyncEveryProject(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Everyone")
	f.gh.open(ticket+" everyone", "everyone", "", time.Hour)
	bare := newFixture(t)
	bare.call(http.MethodPatch, bare.base(), bare.owner, map[string]any{"repository": ""}, http.StatusOK, nil)
	off := newFixture(t)
	off.setting("github_sync", false)
	offTicket := off.ticket("Not syncing")
	off.gh = f.gh
	f.gh.open(offTicket+" not syncing", "off", "", time.Hour)

	getenv := func(name string) string {
		return map[string]string{TokenEnv: testToken, APIURLEnv: f.gh.srv.URL}[name]
	}
	var out strings.Builder
	Main(t.Context(), nil, &out, &out, getenv, databaseConnect)
	if got := f.counts(ticket); got != "pr_opened=1" {
		t.Errorf("%s: %q\n%s", ticket, got, out.String())
	}
	if !strings.Contains(out.String(), "project "+bare.slug+" has github_sync on and no repository: skipped") {
		t.Errorf("the project with no repository was not passed over:\n%s", out.String())
	}
	if got := off.counts(offTicket); got != "" {
		t.Errorf("a project with github_sync off was read: %q", got)
	}
}

package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/repository"
)

// The tests in this file cover what HDN-79 (the GitHub sync) added to the
// API: the github_sync project setting, which is the owner's, and the event
// fields and rules that let the sync's reports and a coordinator's be one
// event. The sync itself is tested in internal/githubsync.

func githubSyncOf(t *testing.T, ts *testServer, p testProject) bool {
	t.Helper()
	var out struct {
		Settings struct {
			GitHubSync *bool `json:"github_sync"`
		} `json:"settings"`
	}
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	if out.Settings.GitHubSync == nil {
		t.Fatal("the project's settings do not carry github_sync")
	}
	return *out.Settings.GitHubSync
}

// github_sync is off by default and only an owner key changes it: with
// merged_means_done it lets merges on GitHub close the project's tickets.
func TestGitHubSyncSettingTakesAnOwnerKey(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	path := "/api/v1/projects/" + p.Slug
	on := map[string]any{"settings": map[string]any{"github_sync": true}}

	if githubSyncOf(t, ts, p) {
		t.Fatal("github_sync is on in a new project")
	}
	// An agent key and the web UI are refused, and nothing in the request
	// is stored.
	agent := ts.do(http.MethodPatch, path, p.APIKey, map[string]any{"settings": map[string]any{"github_sync": true, "merged_means_done": true}})
	expectOwnerKeyRequired(t, agent)
	if !strings.Contains(string(agent.Body), "settings.github_sync") || !strings.Contains(string(agent.Body), "hadron settings set github-sync on") {
		t.Errorf("the refusal does not name the setting and the owner's command: %s", agent.Body)
	}
	expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPatch, path, "", on, ts.browserHeaders()))
	var settings struct {
		Settings struct {
			MergedMeansDone bool `json:"merged_means_done"`
		} `json:"settings"`
	}
	ts.do(http.MethodGet, path, p.APIKey, nil).decodeData(t, &settings)
	if githubSyncOf(t, ts, p) || settings.Settings.MergedMeansDone {
		t.Error("a refused request changed a setting")
	}
	// Sending back the value in effect changes nothing and takes any key.
	ts.do(http.MethodPatch, path, p.APIKey, map[string]any{"settings": map[string]any{"github_sync": false, "lane_stale_minutes": 45}}).expectStatus(t, http.StatusOK)

	// A new project cannot be created with it on: nobody holds its owner key yet.
	expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "Born syncing", "slug": unique("born"), "code": uniqueCode(), "settings": map[string]any{"github_sync": true},
	}, ts.browserHeaders()))

	owner := ts.newOwnerKey(p, "the-owner")
	ts.do(http.MethodPatch, path, owner, on).expectStatus(t, http.StatusOK)
	if !githubSyncOf(t, ts, p) {
		t.Error("the owner key did not turn github_sync on")
	}
	// Once on, an agent key may send it back as it is, and may not turn it off.
	ts.do(http.MethodPatch, path, p.APIKey, on).expectStatus(t, http.StatusOK)
	expectOwnerKeyRequired(t, ts.do(http.MethodPatch, path, p.APIKey, map[string]any{"settings": map[string]any{"github_sync": false}}))
	// Another project's owner key is not this project's.
	other := ts.newProject()
	ts.do(http.MethodPatch, "/api/v1/projects/"+other.Slug, owner, on).expectStatus(t, http.StatusForbidden)
	// Another setting leaves it as it is.
	ts.do(http.MethodPatch, path, p.APIKey, map[string]any{"settings": map[string]any{"merged_means_done": true}}).expectStatus(t, http.StatusOK)
	if !githubSyncOf(t, ts, p) {
		t.Error("changing another setting turned github_sync off")
	}
	ts.do(http.MethodPatch, path, owner, map[string]any{"settings": map[string]any{"github_sync": false}}).expectStatus(t, http.StatusOK)
	if githubSyncOf(t, ts, p) {
		t.Error("the owner key did not turn github_sync off")
	}
}

// A ci event may name the commit it ran on, which is what the sync sends.
func TestCIEventHeadSHA(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	e.stored(t, ticket, "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pr/41"})

	for _, bad := range []any{"xyz", "abc12", strings.Repeat("a", 41), "abc1234 ", "0123456789ABCDEG"} {
		resp := e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "pass", "head_sha": bad}})
		if bad == "abc1234 " { // space around a commit id is trimmed
			resp.expectStatus(t, http.StatusCreated)
			continue
		}
		resp.expectStatus(t, http.StatusBadRequest)
		if !strings.Contains(string(resp.Body), "data.head_sha: expected a commit id, 7 to 40 hexadecimal characters") {
			t.Errorf("head_sha %q: %s", bad, resp.Body)
		}
	}
	e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "pass", "head_sha": 7}}).expectStatus(t, http.StatusBadRequest)

	// It is stored in lower case, and the first twelve characters are the
	// commit: the same twelve, in any case and with more after them, are
	// the same run when the result is the same.
	full := "0123456789ABCDEF0123456789abcdef01234567"
	first := e.stored(t, ticket, "ci", map[string]any{"result": "fail", "head_sha": full})
	if first.Data["head_sha"] != strings.ToLower(full) || fmt.Sprint(first.Data["pr_number"]) != "41" {
		t.Errorf("stored data = %v", first.Data)
	}
	var again eventView
	e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "fail", "head_sha": "0123456789ab"}}).
		expectStatus(t, http.StatusOK).decodeData(t, &again)
	if again.ID != first.ID {
		t.Errorf("the same commit and result is event %s, want %s", again.ID, first.ID)
	}
	// Another result, another commit, and the same commit on another pull
	// request are other events.
	e.stored(t, ticket, "ci", map[string]any{"result": "pass", "head_sha": "0123456789ab"})
	e.stored(t, ticket, "ci", map[string]any{"result": "fail", "head_sha": "0123456789ac"})
	e.stored(t, ticket, "ci", map[string]any{"result": "fail", "head_sha": "0123456789ab", "pr_number": 42})

	// On a ticket with no pull request a commit alone is no key: there is
	// nothing to pair, and the event is stored each time, as before.
	bare := e.ticketIn(t, "in_progress")
	e.stored(t, bare, "ci", map[string]any{"result": "pass", "head_sha": "0123456789ab"})
	e.stored(t, bare, "ci", map[string]any{"result": "pass", "head_sha": "0123456789ab"})
}

// A report by attempt and a report by commit of one CI run are one event,
// which then carries both; see repository.pairCIEvent.
func TestCIEventByAttemptAndByCommitIsOneEvent(t *testing.T) {
	e := newEvents(t)
	sha := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sync := func(ticket string, data map[string]any, at time.Time) *apiResponse {
		return e.report(t, ticket, map[string]any{"type": "ci", "source": "github_sync", "data": data, "occurred_at": at.UTC().Format(time.RFC3339)})
	}
	opened := func() string {
		ticket := e.ticketIn(t, "in_progress")
		e.report(t, ticket, map[string]any{"type": "pr_opened", "data": map[string]any{"pr_number": 41, "pr_url": "https://example.com/pr/41"},
			"occurred_at": time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)}).expectStatus(t, http.StatusCreated)
		return ticket
	}
	finished := time.Now().Add(-time.Hour)

	t.Run("the coordinator first", func(t *testing.T) {
		ticket := opened()
		mine := e.stored(t, ticket, "ci", map[string]any{"result": "pass", "attempt": 1})
		var paired eventView
		sync(ticket, map[string]any{"result": "pass", "minutes": 6.5, "pr_number": 41, "head_sha": sha}, finished).expectStatus(t, http.StatusOK).decodeData(t, &paired)
		if paired.ID != mine.ID || paired.Data["head_sha"] != sha || fmt.Sprint(paired.Data["attempt"]) != "1" || paired.Data["minutes"] != 6.5 || paired.Source != "coordinator" {
			t.Errorf("the paired event = %+v, want the coordinator's with the commit and the minutes it lacked", paired)
		}
		// Each side again finds it.
		sync(ticket, map[string]any{"result": "pass", "pr_number": 41, "head_sha": sha}, finished).expectStatus(t, http.StatusOK)
		e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "pass", "attempt": 1, "minutes": 9}}).expectStatus(t, http.StatusOK)
		// A second pass by attempt has no unpaired event to be: it is new.
		e.stored(t, ticket, "ci", map[string]any{"result": "pass", "attempt": 2})
		if _, total := e.list(t, ticket, "?type=ci"); total != 2 {
			t.Errorf("%d ci events, want 2", total)
		}
	})

	t.Run("the sync first", func(t *testing.T) {
		ticket := opened()
		var theirs, paired eventView
		sync(ticket, map[string]any{"result": "fail", "minutes": 4, "pr_number": 41, "head_sha": sha}, finished).expectStatus(t, http.StatusCreated).decodeData(t, &theirs)
		run := newRun(t, e.projectID)
		e.report(t, ticket, map[string]any{"type": "ci", "run_id": run, "data": map[string]any{"result": "fail", "attempt": 1, "minutes": 12}}).
			expectStatus(t, http.StatusOK).decodeData(t, &paired)
		if paired.ID != theirs.ID || fmt.Sprint(paired.Data["attempt"]) != "1" || paired.Data["head_sha"] != sha ||
			paired.Data["minutes"] != float64(4) || paired.Source != "github_sync" || paired.RunID == nil || *paired.RunID != run {
			t.Errorf("the paired event = %+v, want the sync's with the attempt and the run, and its own minutes kept", paired)
		}
		// The attempt is now its key: the same attempt again is it, and
		// the sync finds it by its commit.
		e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "fail", "attempt": 1}}).expectStatus(t, http.StatusOK)
		sync(ticket, map[string]any{"result": "fail", "pr_number": 41, "head_sha": sha}, finished).expectStatus(t, http.StatusOK)
		// A different result is never the same run.
		e.stored(t, ticket, "ci", map[string]any{"result": "pass", "attempt": 2})
		// A report by attempt dated before the run began is not about it.
		other := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		sync(ticket, map[string]any{"result": "fail", "minutes": 10, "pr_number": 41, "head_sha": other}, time.Now().Add(-20*time.Minute)).expectStatus(t, http.StatusCreated)
		e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "fail", "attempt": 3},
			"occurred_at": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)}).expectStatus(t, http.StatusCreated)
		if _, total := e.list(t, ticket, "?type=ci"); total != 4 {
			t.Errorf("%d ci events, want 4", total)
		}
	})

	t.Run("an event stored before ci carried pr_number", func(t *testing.T) {
		// The ticket's pull request is the one it had opened last when the
		// old event occurred.
		ticket := opened()
		if _, err := testPool.Exec(context.Background(),
			`INSERT INTO ticket_events (ticket_id, type, source, data, dedupe_key) VALUES ($1, 'ci', 'coordinator', '{"result":"pass","attempt":1}', 'attempt:1')`, ticket); err != nil {
			t.Fatal(err)
		}
		var paired eventView
		sync(ticket, map[string]any{"result": "pass", "pr_number": 41, "head_sha": sha}, finished).expectStatus(t, http.StatusOK).decodeData(t, &paired)
		if paired.Data["head_sha"] != sha || fmt.Sprint(paired.Data["pr_number"]) != "41" {
			t.Errorf("the older event = %+v, want it paired", paired.Data)
		}
	})
}

// A merge_dropped event gets the pull request that was queued last, and the
// sync's queue events are the record once it has recorded them.
func TestQueueEventsWithTheSync(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	at := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339) }
	sync := func(eventType string, data map[string]any, ago time.Duration) *apiResponse {
		return e.report(t, ticket, map[string]any{"type": eventType, "source": "github_sync", "data": data, "occurred_at": at(ago)})
	}

	// No queueing yet: the drop names no pull request.
	early := e.stored(t, e.ticketIn(t, "in_progress"), "merge_dropped", map[string]any{"reason": "flaky"})
	if _, has := early.Data["pr_number"]; has {
		t.Errorf("a drop with no queueing before it got a pull request: %v", early.Data)
	}
	e.stored(t, ticket, "merge_queued", map[string]any{"pr_number": 41})
	drop := e.stored(t, ticket, "merge_dropped", map[string]any{"reason": "conflict"})
	if fmt.Sprint(drop.Data["pr_number"]) != "41" {
		t.Errorf("the drop's data = %v, want pr_number 41 filled in", drop.Data)
	}
	e.report(t, ticket, map[string]any{"type": "merge_dropped", "data": map[string]any{"reason": "conflict", "pr_number": 0}}).expectStatus(t, http.StatusBadRequest)

	// Another pull request of the ticket, which the sync reports first,
	// with GitHub's times.
	sync("merge_queued", map[string]any{"pr_number": 65}, 3*time.Hour).expectStatus(t, http.StatusCreated)
	sync("merge_dropped", map[string]any{"reason": "failure", "pr_number": 65}, 2*time.Hour).expectStatus(t, http.StatusCreated)
	sync("merge_queued", map[string]any{"pr_number": 65}, time.Hour).expectStatus(t, http.StatusCreated)
	// The coordinator reports them late: each is one the sync recorded.
	var known eventView
	e.report(t, ticket, map[string]any{"type": "merge_queued", "data": map[string]any{"pr_number": 65}}).expectStatus(t, http.StatusOK).decodeData(t, &known)
	if known.Source != "github_sync" {
		t.Errorf("the late report was answered with %+v, want the sync's event", known)
	}
	e.report(t, ticket, map[string]any{"type": "merge_dropped", "data": map[string]any{"reason": "flaky", "pr_number": 65}}).expectStatus(t, http.StatusOK)
	// The other pull request's history is still the coordinator's own.
	e.report(t, ticket, map[string]any{"type": "merge_queued", "data": map[string]any{"pr_number": 41}}).expectStatus(t, http.StatusCreated)

	queued, _ := e.list(t, ticket, "?type=merge_queued")
	dropped, _ := e.list(t, ticket, "?type=merge_dropped")
	if len(queued) != 4 || len(dropped) != 2 {
		t.Errorf("%d queueings and %d drops, want 4 and 2", len(queued), len(dropped))
	}

	// A drop stored before drops carried pr_number has the old key, counted
	// over the ticket. The same drop reported now is that event.
	old := e.ticketIn(t, "in_progress")
	e.report(t, old, map[string]any{"type": "merge_queued", "data": map[string]any{"pr_number": 7}, "occurred_at": at(2 * time.Hour)}).expectStatus(t, http.StatusCreated)
	if _, err := testPool.Exec(context.Background(),
		`INSERT INTO ticket_events (ticket_id, type, source, data, dedupe_key, occurred_at)
		 VALUES ($1, 'merge_dropped', 'coordinator', '{"reason":"flaky"}', 'queue:1', NOW() - interval '1 hour')`, old); err != nil {
		t.Fatal(err)
	}
	var legacy eventView
	e.report(t, old, map[string]any{"type": "merge_dropped", "data": map[string]any{"reason": "flaky"}}).expectStatus(t, http.StatusOK).decodeData(t, &legacy)
	if fmt.Sprint(legacy.Data["pr_number"]) != "7" {
		t.Errorf("the older drop = %v, want it found and given its pull request", legacy.Data)
	}
	e.report(t, old, map[string]any{"type": "merge_dropped", "data": map[string]any{"reason": "flaky"}}).expectStatus(t, http.StatusOK)
	// And the queueing after it is the second.
	e.report(t, old, map[string]any{"type": "merge_queued", "data": map[string]any{"pr_number": 7}}).expectStatus(t, http.StatusCreated)
}

// An event from the sync is not a sign of life from the lane's coordinator.
func TestSyncEventIsNoLaneHeartbeat(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	lane, _ := e.wave(t, ticket)
	e.report(t, ticket, map[string]any{"type": "merged", "source": "github_sync", "data": map[string]any{"pr_number": 41, "commit_sha": "abc1234"}}).
		expectStatus(t, http.StatusCreated)
	l, err := repository.NewLaneRepo(testPool).GetByID(context.Background(), e.projectID, lane.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l.LastHeartbeatAt != nil {
		t.Errorf("an event from the sync set the lane's heartbeat: %s", l.LastHeartbeatAt)
	}
}

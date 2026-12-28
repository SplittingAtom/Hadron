package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// The tests in this file cover milestone events (HDN-14, requirement R3):
// POST and GET /tickets/{id}/events. Lanes, waves and runs have no routes of
// their own yet in this suite's terms, so the fixtures create them through
// the repositories.

type eventView struct {
	ID         string         `json:"id"`
	TicketID   string         `json:"ticket_id"`
	LaneID     *string        `json:"lane_id"`
	WaveID     *string        `json:"wave_id"`
	RunID      *string        `json:"run_id"`
	Type       string         `json:"type"`
	OccurredAt time.Time      `json:"occurred_at"`
	Source     string         `json:"source"`
	Data       map[string]any `json:"data"`
}

type milestoneLogEntry struct {
	EventType string `json:"event_type"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	Metadata  struct {
		Event eventView `json:"event"`
	} `json:"metadata"`
}

// events drives the event routes of one project.
type events struct {
	*lifecycle
	projectID uuid.UUID
}

func newEvents(t *testing.T) *events {
	l := newLifecycle(t)
	return &events{lifecycle: l, projectID: uuid.MustParse(l.project.ID)}
}

func (e *events) report(t *testing.T, ticket string, body map[string]any) *apiResponse {
	t.Helper()
	return e.post(t, ticket, "events", body)
}

// stored reports an event that must be new and returns it.
func (e *events) stored(t *testing.T, ticket, eventType string, data map[string]any) eventView {
	t.Helper()
	var out eventView
	e.report(t, ticket, map[string]any{"type": eventType, "data": data}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out
}

func (e *events) list(t *testing.T, ticket, query string) ([]eventView, int) {
	t.Helper()
	var out []eventView
	total := e.ts.do(http.MethodGet, e.base+"/"+ticket+"/events"+query, e.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &out)
	return out, total
}

func (e *events) log(t *testing.T, ticket, query string) []milestoneLogEntry {
	t.Helper()
	var out []milestoneLogEntry
	e.ts.do(http.MethodGet, e.base+"/"+ticket+"/log"+query, e.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &out)
	return out
}

// wave puts the ticket in a new wave of a new lane of the project.
func (e *events) wave(t *testing.T, ticket string) (*models.Lane, *models.Wave) {
	t.Helper()
	ctx := context.Background()
	lane := &models.Lane{Name: "A lane"}
	if err := repository.NewLaneRepo(testPool).Create(ctx, e.projectID, lane); err != nil {
		t.Fatalf("create lane: %v", err)
	}
	waves := repository.NewWaveRepo(testPool)
	wave := &models.Wave{}
	if err := waves.Create(ctx, lane.ID, wave); err != nil {
		t.Fatalf("create wave: %v", err)
	}
	if _, err := waves.AddTicket(ctx, wave.ID, uuid.MustParse(ticket), 1); err != nil {
		t.Fatalf("add ticket to wave: %v", err)
	}
	return lane, wave
}

func newRun(t *testing.T, projectID uuid.UUID) string {
	t.Helper()
	run := &models.AgentRun{}
	if err := repository.NewAgentRunRepo(testPool).Create(context.Background(), projectID, run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	return run.ID.String()
}

// validEventData has data the server accepts for every event type, with
// every field of the type.
func validEventData() map[string]map[string]any {
	return map[string]map[string]any{
		"pr_opened":     {"pr_number": 41, "pr_url": "https://example.com/pulls/41", "branch": "hdn-14"},
		"ci":            {"result": "fail", "minutes": 7.5, "attempt": 1},
		"review":        {"verdict": "changes_requested", "fix_now": 2, "follow_up": 1, "dropped": 3},
		"fix_round":     {"round": 1, "reason": "review findings"},
		"merge_queued":  {"pr_number": 41},
		"merge_dropped": {"reason": "flaky"},
		"merged":        {"pr_number": 41, "commit_sha": "abc1234"},
		"flaky_test":    {"test": "TestSomething"},
		"deployed":      {"deploy_id": "deploy-7"},
	}
}

// Every type is accepted with its fields, stored as sent, and listed.
func TestMilestoneEventsOfEveryType(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	before := e.get(t, ticket)
	samples := validEventData()
	if len(samples) != len(models.EventTypes) {
		t.Fatalf("%d samples for %d event types", len(samples), len(models.EventTypes))
	}

	for _, eventType := range models.EventTypes {
		name := string(eventType)
		got := e.stored(t, ticket, name, samples[name])
		if got.ID == "" || got.TicketID != ticket || got.Type != name || got.Source != "coordinator" ||
			got.LaneID != nil || got.WaveID != nil || got.RunID != nil {
			t.Errorf("%s: stored %+v", name, got)
		}
		if age := time.Since(got.OccurredAt); age < -time.Second || age > time.Minute {
			t.Errorf("%s: occurred_at = %s, want now", name, got.OccurredAt)
		}
		for field, want := range samples[name] {
			if sent, isInt := want.(int); isInt {
				want = float64(sent)
			}
			if got.Data[field] != want {
				t.Errorf("%s: data.%s = %v, want %v", name, field, got.Data[field], want)
			}
		}
	}

	t.Run("the smallest review is stored with its counts at zero", func(t *testing.T) {
		got := e.stored(t, ticket, "review", map[string]any{"verdict": "approved"})
		for _, count := range []string{"fix_now", "follow_up", "dropped"} {
			if got.Data[count] != float64(0) {
				t.Errorf("data.%s = %v, want 0", count, got.Data[count])
			}
		}
		if _, sent := got.Data["run_id"]; sent {
			t.Errorf("data = %v, want no run_id", got.Data)
		}
	})

	t.Run("the list is oldest first, paginated and filtered by type", func(t *testing.T) {
		all, total := e.list(t, ticket, "")
		if total != 10 || len(all) != 10 {
			t.Fatalf("total = %d, listed = %d, want 10", total, len(all))
		}
		for i, eventType := range models.EventTypes {
			if all[i].Type != string(eventType) {
				t.Errorf("event %d is %s, want %s", i, all[i].Type, eventType)
			}
		}
		page, total := e.list(t, ticket, "?per_page=3&page=2")
		if total != 10 || len(page) != 3 || page[0].ID != all[3].ID {
			t.Errorf("page 2 of 3: total %d, %d events, first %s", total, len(page), page[0].Type)
		}
		reviews, total := e.list(t, ticket, "?type=review")
		if total != 2 || len(reviews) != 2 || reviews[0].Type != "review" {
			t.Errorf("reviews: total %d, %+v", total, reviews)
		}
		e.ts.do(http.MethodGet, e.base+"/"+ticket+"/events?type=celebrated", e.project.APIKey, nil).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("a ticket without events lists none", func(t *testing.T) {
		listed, total := e.list(t, e.ticketIn(t, "ready"), "")
		if total != 0 || listed == nil || len(listed) != 0 {
			t.Errorf("total = %d, listed = %v", total, listed)
		}
	})

	t.Run("events do not change the ticket's status", func(t *testing.T) {
		if after := e.get(t, ticket); after.Status != before.Status || after.Status != "in_progress" {
			t.Errorf("status went from %s to %s", before.Status, after.Status)
		}
	})

	t.Run("the ticket is named by display id too", func(t *testing.T) {
		displayID := e.get(t, ticket).DisplayID
		e.report(t, strings.ToLower(displayID), map[string]any{"type": "fix_round", "data": map[string]any{"round": 2}}).
			expectStatus(t, http.StatusCreated)
		if _, total := e.list(t, displayID, "?type=fix_round"); total != 2 {
			t.Errorf("%d fix rounds by display id, want 2", total)
		}
	})
}

// ac-1: an unknown type or a bad field is 400 and the message names it.
func TestMilestoneEventValidation(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "ready")
	object := func(pairs ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i < len(pairs); i += 2 {
			out[pairs[i].(string)] = pairs[i+1]
		}
		return out
	}

	for _, tc := range []struct {
		name string
		body map[string]any
		want []string
	}{
		{"an unknown type", object("type", "celebrated", "data", object()),
			[]string{`type: "celebrated" is not a valid event type`, "pr_opened, ci, review, fix_round, merge_queued, merge_dropped, merged, flaky_test, deployed"}},
		{"no type", object("data", object("pr_number", 1)), []string{"type: is required", "merge_dropped"}},
		{"an empty type", object("type", "", "data", object()), []string{"type: is required"}},
		{"an unknown field of the body", object("type", "merged", "data", object(), "colour", "red"), []string{"colour: unknown field"}},
		{"no data", object("type", "pr_opened"), []string{"data: is required for a pr_opened event", "{pr_number, pr_url, branch?}"}},
		{"null data", object("type", "ci", "data", nil), []string{"data: is required for a ci event", "{result, minutes?, attempt?, pr_number?, head_sha?}"}},
		{"data that is not an object", object("type", "merged", "data", "pr 41"), []string{"data: expected an object, got a string"}},
		{"a number sent as text", object("type", "pr_opened", "data", object("pr_number", "41", "pr_url", "u")),
			[]string{"data.pr_number: expected an integer, got a string"}},
		{"a fraction where a whole number goes", object("type", "merge_queued", "data", object("pr_number", 4.5)),
			[]string{"data.pr_number: expected an integer, got 4.5"}},
		{"text where text does not go", object("type", "ci", "data", object("result", "pass", "minutes", "seven")),
			[]string{"data.minutes: expected a number, got a string"}},
		{"an unknown data field", object("type", "merge_queued", "data", object("pr_number", 41, "commit_sha", "abc")),
			[]string{"data.commit_sha: unknown field; accepted fields are pr_number"}},
		{"another type's field", object("type", "deployed", "data", object("deploy_id", "d", "pr_number", 41)),
			[]string{"data.pr_number: unknown field; accepted fields are deploy_id"}},
		{"a required field left out", object("type", "pr_opened", "data", object("pr_number", 41)),
			[]string{"data.pr_url: is required for a pr_opened event"}},
		{"a required field sent as null", object("type", "merged", "data", object("pr_number", 41, "commit_sha", nil)),
			[]string{"data.commit_sha: is required for a merged event"}},
		{"a required field left blank", object("type", "flaky_test", "data", object("test", "  ")),
			[]string{"data.test: is required for a flaky_test event"}},
		{"empty data", object("type", "deployed", "data", object()), []string{"data.deploy_id: is required for a deployed event"}},
		{"a pull request number of zero", object("type", "merge_queued", "data", object("pr_number", 0)),
			[]string{"data.pr_number: expected 1 or more, got 0"}},
		{"a negative count", object("type", "review", "data", object("verdict", "approved", "dropped", -1)),
			[]string{"data.dropped: expected 0 or more, got -1"}},
		{"negative minutes", object("type", "ci", "data", object("result", "pass", "minutes", -0.5)),
			[]string{"data.minutes: expected 0 or more, got -0.5"}},
		{"a round of zero", object("type", "fix_round", "data", object("round", 0)), []string{"data.round: expected 1 or more, got 0"}},
		{"a CI result that is not one", object("type", "ci", "data", object("result", "green")),
			[]string{`data.result: "green" is not a valid CI result; valid values are pass, fail`}},
		{"a verdict that is not one", object("type", "review", "data", object("verdict", "lgtm")),
			[]string{`data.verdict: "lgtm" is not a valid review verdict; valid values are approved, changes_requested, rejected`}},
		{"a drop reason that is not one", object("type", "merge_dropped", "data", object("reason", "bored")),
			[]string{`data.reason: "bored" is not a valid merge drop reason; valid values are conflict, flaky, failure`}},
		{"an empty enum value", object("type", "merge_dropped", "data", object("reason", "")),
			[]string{"data.reason: is required for a merge_dropped event"}},
		{"a reviewer run that is not a UUID", object("type", "review", "data", object("verdict", "approved", "run_id", "run-1")),
			[]string{`data.run_id: expected a run's display id (such as HDN-R12) or UUID, got "run-1"`}},
		{"a source that is not one", object("type", "merge_queued", "data", object("pr_number", 41), "source", "rumour"),
			[]string{`source: "rumour" is not a valid event source; valid values are coordinator, github_sync`}},
		{"a run that is not a UUID", object("type", "merge_queued", "data", object("pr_number", 41), "run_id", "run-1"),
			[]string{`run_id: expected a run's display id (such as HDN-R12) or UUID, got "run-1"`}},
		{"a time that is not one", object("type", "merge_queued", "data", object("pr_number", 41), "occurred_at", "yesterday"),
			[]string{"occurred_at: expected an RFC 3339 timestamp"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message := refusal(t, tc.name, e.report(t, ticket, tc.body))
			for _, want := range tc.want {
				if !strings.Contains(message, want) {
					t.Errorf("message %q does not say %q", message, want)
				}
			}
		})
	}

	if listed, total := e.list(t, ticket, ""); total != 0 {
		t.Errorf("a refused event was stored: %+v", listed)
	}
	if entries := e.log(t, ticket, ""); len(entries) != 0 {
		t.Errorf("a refused event was logged: %+v", entries)
	}
}

// ac-2: an event takes its lane and wave from the ticket's open wave, and its
// run must be one of the project's.
func TestMilestoneEventLaneWaveAndRun(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	lane, wave := e.wave(t, ticket)
	run := newRun(t, e.projectID)

	var got eventView
	e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "pass"}, "run_id": run}).
		expectStatus(t, http.StatusCreated).decodeData(t, &got)
	if got.LaneID == nil || *got.LaneID != lane.ID.String() || got.WaveID == nil || *got.WaveID != wave.ID.String() {
		t.Errorf("lane %v and wave %v, want %s and %s", got.LaneID, got.WaveID, lane.ID, wave.ID)
	}
	if got.RunID == nil || *got.RunID != run {
		t.Errorf("run_id = %v, want %s", got.RunID, run)
	}
	listed, _ := e.list(t, ticket, "")
	if len(listed) != 1 || listed[0].LaneID == nil || *listed[0].LaneID != lane.ID.String() || *listed[0].WaveID != wave.ID.String() || *listed[0].RunID != run {
		t.Errorf("listed %+v", listed)
	}

	t.Run("a reviewer run of the project is accepted in a review", func(t *testing.T) {
		got := e.stored(t, ticket, "review", map[string]any{"verdict": "approved", "run_id": run})
		if got.Data["run_id"] != run {
			t.Errorf("data.run_id = %v, want %s", got.Data["run_id"], run)
		}
	})

	t.Run("a run of another project is refused, and so is one that does not exist", func(t *testing.T) {
		foreign := newRun(t, uuid.MustParse(e.ts.newProject().ID))
		for _, id := range []string{foreign, uuid.NewString()} {
			message := refusal(t, "run_id", e.report(t, ticket, map[string]any{"type": "ci", "data": map[string]any{"result": "pass"}, "run_id": id}))
			if !strings.Contains(message, "run_id: no agent run "+id+" in this project") || strings.HasPrefix(message, "data.") {
				t.Errorf("message = %q", message)
			}
			message = refusal(t, "data.run_id", e.report(t, ticket, map[string]any{"type": "review", "data": map[string]any{"verdict": "approved", "run_id": id}}))
			if !strings.Contains(message, "data.run_id: no agent run "+id+" in this project") {
				t.Errorf("message = %q", message)
			}
		}
		if _, total := e.list(t, ticket, ""); total != 2 {
			t.Errorf("%d events stored, want the two accepted", total)
		}
	})

	t.Run("a flaky test's follow-up ticket is one of the project's", func(t *testing.T) {
		followUp := e.get(t, e.ticketIn(t, "ready")).DisplayID
		got := e.stored(t, ticket, "flaky_test", map[string]any{"test": "TestX", "ticket": followUp})
		if got.Data["ticket"] != followUp {
			t.Errorf("data.ticket = %v", got.Data["ticket"])
		}
		message := refusal(t, "data.ticket", e.report(t, ticket, map[string]any{"type": "flaky_test", "data": map[string]any{"test": "TestX", "ticket": "NOPE-999"}}))
		if !strings.Contains(message, "data.ticket: no ticket NOPE-999") {
			t.Errorf("message = %q", message)
		}
	})

	t.Run("a ticket whose only wave was cancelled has no lane or wave", func(t *testing.T) {
		other := e.ticketIn(t, "in_progress")
		_, closing := e.wave(t, other)
		if _, err := repository.NewWaveRepo(testPool).SetStatus(context.Background(), e.projectID, closing.ID,
			models.WaveStatusPlanned, models.WaveStatusCancelled); err != nil {
			t.Fatalf("cancel the wave: %v", err)
		}
		got := e.stored(t, other, "ci", map[string]any{"result": "pass"})
		if got.LaneID != nil || got.WaveID != nil {
			t.Errorf("lane %v and wave %v, want none", got.LaneID, got.WaveID)
		}
	})
}

// ac-3: each event is a milestone entry in the ticket's log and in the
// activity feed, and a client that does not know the entry can still read it.
func TestMilestoneEventsAreMirroredIntoTheLog(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "ready")

	opened := e.stored(t, ticket, "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pulls/41", "branch": "hdn-14"})
	e.stored(t, ticket, "merge_dropped", map[string]any{"reason": "conflict"})
	var flaky eventView
	e.report(t, ticket, map[string]any{"type": "flaky_test", "source": "github_sync", "data": map[string]any{"test": "TestX"}}).
		expectStatus(t, http.StatusCreated).decodeData(t, &flaky)

	entries := e.log(t, ticket, "")
	if len(entries) != 3 {
		t.Fatalf("%d log entries, want 3: %+v", len(entries), entries)
	}
	want := map[string]struct{ kind, message string }{
		"pr_opened":     {"info", "pr_opened: pr_number=41, pr_url=https://example.com/pulls/41, branch=hdn-14"},
		"merge_dropped": {"queue_drop", "merge_dropped: reason=conflict"},
		"flaky_test":    {"flake", "flaky_test: test=TestX (reported by github_sync)"},
	}
	for _, entry := range entries {
		expected := want[entry.Metadata.Event.Type]
		if entry.EventType != "milestone" || entry.Kind != expected.kind || entry.Message != expected.message {
			t.Errorf("entry %+v, want a milestone of kind %s saying %q", entry, expected.kind, expected.message)
		}
	}
	// Newest first: the pull request is the last entry.
	if got := entries[2].Metadata.Event; got.ID != opened.ID || got.Data["pr_number"] != float64(41) || got.Source != "coordinator" {
		t.Errorf("metadata.event = %+v, want the event %s", got, opened.ID)
	}

	t.Run("the kind filter finds the drop and the flake", func(t *testing.T) {
		if found := e.log(t, ticket, "?kind=queue_drop,flake"); len(found) != 2 {
			t.Errorf("%d entries, want 2: %+v", len(found), found)
		}
	})

	t.Run("the activity feed shows them", func(t *testing.T) {
		var feed struct {
			Events []struct {
				TicketID  string `json:"ticket_id"`
				EventType string `json:"event_type"`
				Message   string `json:"message"`
			} `json:"events"`
		}
		e.ts.do(http.MethodGet, "/api/v1/activity?projects="+e.project.Slug, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &feed)
		seen := 0
		for _, event := range feed.Events {
			if event.TicketID == ticket && event.EventType == "milestone" && strings.Contains(event.Message, ": ") {
				seen++
			}
		}
		if seen != 3 {
			t.Errorf("%d milestone entries in the feed, want 3: %+v", seen, feed.Events)
		}
	})

	t.Run("a duplicate report writes no second entry", func(t *testing.T) {
		e.report(t, ticket, map[string]any{"type": "pr_opened", "data": map[string]any{"pr_number": 41, "pr_url": "https://example.com/pulls/41"}}).
			expectStatus(t, http.StatusOK)
		if entries := e.log(t, ticket, ""); len(entries) != 3 {
			t.Errorf("%d log entries after a duplicate, want 3", len(entries))
		}
	})
}

// ac-4: occurred_at is now when left out, may be earlier, and is never in
// the future.
func TestMilestoneEventOccurredAt(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "ready")
	at := func(when time.Time, pr int) *apiResponse {
		return e.report(t, ticket, map[string]any{"type": "merge_queued", "occurred_at": when.Format(time.RFC3339Nano),
			"data": map[string]any{"pr_number": pr}})
	}

	earlier := time.Now().Add(-36 * time.Hour).UTC().Truncate(time.Second)
	var got eventView
	at(earlier, 1).expectStatus(t, http.StatusCreated).decodeData(t, &got)
	if !got.OccurredAt.Equal(earlier) {
		t.Errorf("occurred_at = %s, want %s", got.OccurredAt, earlier)
	}

	for _, ahead := range []time.Duration{2 * time.Minute, time.Hour, 24 * time.Hour} {
		message := refusal(t, "the future", at(time.Now().Add(ahead), 2))
		if !strings.Contains(message, "occurred_at: ") || !strings.Contains(message, "is in the future") {
			t.Errorf("%s ahead: message = %q", ahead, message)
		}
	}
	// A reporter whose clock runs a few seconds fast is not in the future.
	at(time.Now().Add(5*time.Second), 3).expectStatus(t, http.StatusCreated)

	listed, total := e.list(t, ticket, "")
	if total != 2 || !listed[0].OccurredAt.Equal(earlier) {
		t.Errorf("total = %d, first = %+v; want the earlier event first and no future one", total, listed)
	}
}

// ac-5: posting an event is a heartbeat for the ticket's lane.
func TestMilestoneEventIsALaneHeartbeat(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	lane, _ := e.wave(t, ticket)
	lanes := repository.NewLaneRepo(testPool)
	heartbeat := func() *time.Time {
		t.Helper()
		l, err := lanes.GetByID(context.Background(), e.projectID, lane.ID)
		if err != nil {
			t.Fatalf("read lane: %v", err)
		}
		return l.LastHeartbeatAt
	}
	if before := heartbeat(); before != nil {
		t.Fatalf("a new lane has a heartbeat: %s", before)
	}

	// A refused event is not a sign of life.
	e.report(t, ticket, map[string]any{"type": "merged", "data": map[string]any{}}).expectStatus(t, http.StatusBadRequest)
	if beat := heartbeat(); beat != nil {
		t.Errorf("a refused event set the heartbeat: %s", beat)
	}

	start := time.Now()
	e.stored(t, ticket, "merged", map[string]any{"pr_number": 41, "commit_sha": "abc1234"})
	first := heartbeat()
	if first == nil || first.Before(start.Add(-time.Second)) {
		t.Fatalf("heartbeat = %v, want one from this event", first)
	}

	// The same event again is still a heartbeat.
	time.Sleep(10 * time.Millisecond)
	e.report(t, ticket, map[string]any{"type": "merged", "data": map[string]any{"pr_number": 41, "commit_sha": "abc1234"}}).
		expectStatus(t, http.StatusOK)
	if second := heartbeat(); second == nil || !second.After(*first) {
		t.Errorf("heartbeat after a duplicate = %v, want later than %s", second, first)
	}
}

// Events are deduplicated across sources: a duplicate answers 200 with the
// event stored first.
func TestMilestoneEventsAreStoredOnceAcrossSources(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	from := func(source, eventType string, data map[string]any) (eventView, int) {
		t.Helper()
		resp := e.report(t, ticket, map[string]any{"type": eventType, "source": source, "data": data})
		if resp.Status != http.StatusOK && resp.Status != http.StatusCreated {
			t.Fatalf("%s from %s: %d %s", eventType, source, resp.Status, resp.Body)
		}
		var out eventView
		resp.decodeData(t, &out)
		return out, resp.Status
	}
	count := func(eventType string) int {
		t.Helper()
		_, total := e.list(t, ticket, "?type="+eventType)
		return total
	}

	t.Run("the same pull request opened, reported by both", func(t *testing.T) {
		first, status := from("coordinator", "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pulls/41", "branch": "hdn-14"})
		if status != http.StatusCreated {
			t.Fatalf("first report: %d", status)
		}
		again, status := from("github_sync", "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/other"})
		if status != http.StatusOK || again.ID != first.ID || again.Source != "coordinator" || again.Data["branch"] != "hdn-14" {
			t.Errorf("second report: %d %+v, want 200 and the event stored first", status, again)
		}
		if _, status := from("github_sync", "pr_opened", map[string]any{"pr_number": 42, "pr_url": "https://example.com/pulls/42"}); status != http.StatusCreated {
			t.Errorf("another pull request: %d, want 201", status)
		}
		if n := count("pr_opened"); n != 2 {
			t.Errorf("%d pr_opened events, want 2", n)
		}
	})

	t.Run("CI by attempt", func(t *testing.T) {
		from("coordinator", "ci", map[string]any{"result": "fail", "attempt": 1})
		if _, status := from("github_sync", "ci", map[string]any{"result": "fail", "attempt": 1, "minutes": 6}); status != http.StatusOK {
			t.Errorf("the same attempt: %d, want 200", status)
		}
		if _, status := from("github_sync", "ci", map[string]any{"result": "pass", "attempt": 2}); status != http.StatusCreated {
			t.Errorf("the next attempt: %d, want 201", status)
		}
		// Without an attempt there is nothing to tell a run by.
		for range 2 {
			if _, status := from("coordinator", "ci", map[string]any{"result": "pass"}); status != http.StatusCreated {
				t.Errorf("a run without an attempt: %d, want 201", status)
			}
		}
	})

	t.Run("queued, dropped and queued again", func(t *testing.T) {
		queued := map[string]any{"pr_number": 41}
		first, status := from("coordinator", "merge_queued", queued)
		if status != http.StatusCreated {
			t.Fatalf("queued: %d", status)
		}
		if again, status := from("github_sync", "merge_queued", queued); status != http.StatusOK || again.ID != first.ID {
			t.Errorf("queued, from the sync: %d", status)
		}

		drop, status := from("coordinator", "merge_dropped", map[string]any{"reason": "flaky"})
		if status != http.StatusCreated {
			t.Fatalf("dropped: %d", status)
		}
		if again, status := from("github_sync", "merge_dropped", map[string]any{"reason": "flaky"}); status != http.StatusOK || again.ID != drop.ID {
			t.Errorf("the same drop, from the sync: %d, want 200 and the first drop", status)
		}

		// The pull request goes back in the queue: a new event.
		second, status := from("coordinator", "merge_queued", queued)
		if status != http.StatusCreated || second.ID == first.ID {
			t.Errorf("queued again after the drop: %d, want 201 and a new event", status)
		}
		if again, status := from("github_sync", "merge_queued", queued); status != http.StatusOK || again.ID != second.ID {
			t.Errorf("the second queueing, from the sync: %d, want 200 and the second event", status)
		}
		// And is dropped again: a new drop.
		if again, status := from("coordinator", "merge_dropped", map[string]any{"reason": "conflict"}); status != http.StatusCreated || again.ID == drop.ID {
			t.Errorf("the second drop: %d, want 201", status)
		}
		if queuedCount, dropped := count("merge_queued"), count("merge_dropped"); queuedCount != 2 || dropped != 2 {
			t.Errorf("%d queued and %d dropped, want 2 and 2", queuedCount, dropped)
		}
	})

	t.Run("a late report of the first queueing is the first queueing", func(t *testing.T) {
		// The sync reports history with the times it happened at.
		other := e.ticketIn(t, "in_progress")
		post := func(eventType string, ago time.Duration, data map[string]any) (eventView, int) {
			t.Helper()
			body := map[string]any{"type": eventType, "data": data, "occurred_at": time.Now().Add(-ago).Format(time.RFC3339Nano)}
			resp := e.report(t, other, body)
			var out eventView
			resp.decodeData(t, &out)
			return out, resp.Status
		}
		first, _ := post("merge_queued", 50*time.Minute, map[string]any{"pr_number": 7})
		drop, _ := post("merge_dropped", 40*time.Minute, map[string]any{"reason": "failure"})
		second, _ := post("merge_queued", 30*time.Minute, map[string]any{"pr_number": 7})
		if second.ID == first.ID {
			t.Fatal("the second queueing was taken for the first")
		}
		if again, status := post("merge_queued", 51*time.Minute, map[string]any{"pr_number": 7}); status != http.StatusOK || again.ID != first.ID {
			t.Errorf("late report of the first queueing: %d %s, want 200 and %s", status, again.ID, first.ID)
		}
		if again, status := post("merge_dropped", 41*time.Minute, map[string]any{"reason": "failure"}); status != http.StatusOK || again.ID != drop.ID {
			t.Errorf("late report of the drop: %d, want 200 and the drop", status)
		}
		if again, status := post("merge_queued", 29*time.Minute, map[string]any{"pr_number": 7}); status != http.StatusOK || again.ID != second.ID {
			t.Errorf("late report of the second queueing: %d %s, want 200 and %s", status, again.ID, second.ID)
		}
	})

	t.Run("a drop with nothing queued is always stored", func(t *testing.T) {
		other := e.ticketIn(t, "in_progress")
		for range 2 {
			e.stored(t, other, "merge_dropped", map[string]any{"reason": "conflict"})
		}
	})

	t.Run("types with nothing to tell them apart are always stored", func(t *testing.T) {
		for _, eventType := range []string{"review", "fix_round", "flaky_test"} {
			for range 2 {
				e.stored(t, ticket, eventType, validEventData()[eventType])
			}
		}
	})

	t.Run("deployed for the same deploy is one event", func(t *testing.T) {
		first := e.stored(t, ticket, "deployed", map[string]any{"deploy_id": "deploy-7", "environment": "production"})
		var again eventView
		e.report(t, ticket, map[string]any{"type": "deployed", "source": "github_sync", "data": map[string]any{"deploy_id": "deploy-7"}}).
			expectStatus(t, http.StatusOK).decodeData(t, &again)
		if again.ID != first.ID || again.Data["environment"] != "production" {
			t.Errorf("the second report = %+v, want the event stored first", again)
		}
		e.stored(t, ticket, "deployed", map[string]any{"deploy_id": "deploy-8"})
	})

	t.Run("the same merge on two tickets is two events", func(t *testing.T) {
		merged := map[string]any{"pr_number": 41, "commit_sha": "abc1234"}
		e.stored(t, ticket, "merged", merged)
		e.stored(t, e.ticketIn(t, "in_progress"), "merged", merged)
		if _, status := from("github_sync", "merged", merged); status != http.StatusOK {
			t.Errorf("the same merge on the same ticket: %d, want 200", status)
		}
	})
}

// A deleted ticket takes no event and keeps the ones it has; a ticket that
// is not the project's does not exist.
func TestMilestoneEventsOnDeletedAndUnknownTickets(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "ready")
	body := map[string]any{"type": "merge_queued", "data": map[string]any{"pr_number": 41}}
	e.report(t, ticket, body).expectStatus(t, http.StatusCreated)
	e.ts.do(http.MethodDelete, e.base+"/"+ticket, e.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	resp := e.report(t, ticket, map[string]any{"type": "merged", "data": map[string]any{"pr_number": 41, "commit_sha": "abc"}})
	if resp.Status != http.StatusConflict || resp.errorCode(t) != "DELETED" {
		t.Errorf("status %d, code %q; want 409 DELETED; body: %s", resp.Status, resp.errorCode(t), resp.Body)
	}
	// A body that is wrong is still the first thing refused.
	e.report(t, ticket, map[string]any{"type": "merged", "data": map[string]any{}}).expectStatus(t, http.StatusBadRequest)
	if listed, total := e.list(t, ticket, ""); total != 1 || listed[0].Type != "merge_queued" {
		t.Errorf("a deleted ticket lists %+v", listed)
	}

	// Another project's ticket, by UUID, and a ticket that never existed.
	other := newEvents(t)
	foreign := other.ticketIn(t, "ready")
	for _, id := range []string{foreign, uuid.NewString(), "NOPE-1"} {
		if resp := e.report(t, id, body); resp.Status != http.StatusNotFound || resp.errorCode(t) != "NOT_FOUND" {
			t.Errorf("POST for %s: %d %s", id, resp.Status, resp.Body)
		}
		if resp := e.ts.do(http.MethodGet, e.base+"/"+id+"/events", e.project.APIKey, nil); resp.Status != http.StatusNotFound {
			t.Errorf("GET for %s: %d %s", id, resp.Status, resp.Body)
		}
	}
	if _, total := other.list(t, foreign, ""); total != 0 {
		t.Errorf("an event reached another project's ticket")
	}
}

// The OpenAPI document describes each type's data, for the request and for
// the event that comes back.
func TestOpenAPIDescribesEventData(t *testing.T) {
	doc := apiDocument()
	op := operation(t, http.MethodPost, "/api/v1/projects/{slug}/tickets/{ticketID}/events")
	schema := requestSchema(t, op)
	if strings.Join(schema.Required, ",") != "data,type" {
		t.Errorf("required = %v, want data and type", schema.Required)
	}
	data := schema.Properties["data"]
	if data == nil || len(data.AnyOf) != len(models.EventTypes) || data.Description == "" {
		t.Fatalf("data = %+v, want one alternative per event type and a description", data)
	}
	opened, ok := doc.Resolve(data.AnyOf[0])
	if !ok || strings.Join(opened.Required, ",") != "pr_number,pr_url" || opened.Properties["branch"] == nil {
		t.Errorf("the first alternative = %+v, want the data of pr_opened", opened)
	}
	for name := range validEventData() {
		sample := map[string]any{}
		for k, v := range validEventData()[name] {
			if n, isInt := v.(int); isInt {
				v = float64(n)
			}
			sample[k] = v
		}
		if problems := doc.Conforms(data, sample); len(problems) != 0 {
			t.Errorf("%s: the sample data does not fit the schema: %v", name, problems)
		}
	}
	if problems := doc.Conforms(data, map[string]any{"colour": "red"}); len(problems) == 0 {
		t.Error("data of no type fits the schema")
	}
}

package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// whileHeld runs change in a transaction that stays open until every one of
// the requests waits for it, directly or behind another, and then commits it:
// each request has read what was there before the change and writes after it.
// A request reports its answer and whether it was refused.
func whileHeld(t *testing.T, change string, args []any, requests ...func() (string, bool)) (answers []string, refused []bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Connections of its own: the requests may need all of the pool's.
	var own [2]*pgx.Conn
	for i := range own {
		conn, err := pgx.ConnectConfig(ctx, testPool.Config().ConnConfig)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		own[i] = conn
	}
	tx, err := own[0].Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(ctx, change, args...); err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("%s: %v, %d rows", change, err, tag.RowsAffected())
	}

	answers, refused = make([]string, len(requests)), make([]bool, len(requests))
	done := make(chan struct{}, len(requests))
	for i, request := range requests {
		go func() {
			defer func() { done <- struct{}{} }()
			answers[i], refused[i] = request()
		}()
	}
	for waiting := 0; waiting < len(requests); time.Sleep(5 * time.Millisecond) {
		if err := own[1].QueryRow(ctx,
			`WITH RECURSIVE behind(pid) AS (
				SELECT $1::int UNION
				SELECT a.pid FROM pg_stat_activity a JOIN behind ON behind.pid = ANY(pg_blocking_pids(a.pid)))
			 SELECT COUNT(*) - 1 FROM behind`, pid).Scan(&waiting); err != nil {
			t.Fatalf("%d requests did not come to wait for the change: %v", len(requests), err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range requests {
		<-done
	}
	return answers, refused
}

// rest is a request for whileHeld.
func (f *laneFixture) rest(method, path string, body any) func() (string, bool) {
	return func() (string, bool) {
		r := f.asOwner(method, path, body)
		return fmt.Sprintf("%d %s", r.Status, r.Body), r.Status >= 300
	}
}

// Changes of different fields of one ticket are all kept, and a move between
// specs is logged from the spec the ticket was in.
func TestTicketChangesAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	f.owner = f.project.APIKey
	ticket := f.ticket(t, "Shared", nil)
	var specs [2]struct{ ID string }
	for i := range specs {
		f.do(http.MethodPost, "/specs", map[string]any{"title": fmt.Sprintf("Spec %d", i), "description": "d", "author": "sam"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &specs[i])
	}
	answers, refused := whileHeld(t, `UPDATE tickets SET title = 'Renamed', spec_id = $2 WHERE id = $1`, []any{ticket.ID, specs[0].ID},
		f.rest(http.MethodPatch, "/tickets/"+ticket.ID, map[string]any{"priority": "high"}),
		f.rest(http.MethodPatch, "/tickets/"+ticket.ID, map[string]any{"labels": []string{"kept"}}),
		f.rest(http.MethodPatch, "/tickets/"+ticket.ID, map[string]any{"spec_id": specs[1].ID}))
	if refused[0] || refused[1] || refused[2] {
		t.Fatalf("answers: %q", answers)
	}
	var got struct {
		Title, Priority string
		SpecID          string `json:"spec_id"`
		Labels          []string
	}
	f.do(http.MethodGet, "/tickets/"+ticket.ID, nil).decodeData(t, &got)
	if got.Title != "Renamed" || got.Priority != "high" || got.SpecID != specs[1].ID || len(got.Labels) != 1 {
		t.Errorf("a change was lost: %+v", got)
	}
	if log := string(f.do(http.MethodGet, "/tickets/"+ticket.ID+"/log", nil).Body); !strings.Contains(log, `Spec changed from \"Spec 0\"`) {
		t.Errorf("the log does not say which spec the ticket left: %s", log)
	}
}

// Two requests that together would close a cycle of dependencies: one is made
// and the other refused, by whatever route each comes, and neither deadlocks.
func TestDependenciesAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	f.owner = f.project.APIKey
	planner := f.planner(t, "plan-1")
	add := func(blocked, blocker string) func() (string, bool) {
		return f.rest(http.MethodPost, "/tickets/"+blocked+"/dependencies", map[string]any{"blocked_by": []string{blocker}})
	}
	change := func(blocked, blocker string) func() (string, bool) {
		return func() (string, bool) {
			return planner.try(t, "hadron_update", map[string]any{"tasks": []string{blocked},
				"set": map[string]any{"add_labels": []string{"x"}}, "links": map[string]any{"blocked_by": []string{blocker}}})
		}
	}
	// A new ticket between the two makes blocked wait for blocker.
	create := func(blocked, blocker string) func() (string, bool) {
		return f.rest(http.MethodPost, "/tickets", map[string]any{"title": unique("between"), "description": "d",
			"blocked_by": []string{blocker}, "blocks": []string{blocked}})
	}
	file := func(blocked, blocker string) func() (string, bool) {
		return func() (string, bool) {
			return planner.try(t, "hadron_file", map[string]any{"title": unique("filed"), "description": "d", "anyway": true,
				"links": map[string]any{"blocked_by": []string{blocker}, "blocks": []string{blocked}}})
		}
	}
	type route = func(blocked, blocker string) func() (string, bool)
	for name, pair := range map[string][2]route{
		"add and add": {add, add}, "add and create": {add, create}, "add and planner": {add, change}, "planner and planner": {change, change},
		"planner and create": {change, create}, "planner and file": {change, file}, "create and create": {create, create}, "create and file": {create, file},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := f.ticket(t, "A", nil).DisplayID, f.ticket(t, "B", nil).DisplayID
			answers, refused := whileHeld(t, `SELECT id FROM tickets WHERE display_id = ANY($1) FOR UPDATE`, []any{[]string{a, b}},
				pair[0](a, b), pair[1](b, a))
			if refused[0] == refused[1] {
				t.Errorf("want one made and one refused, got %q", answers)
			}
			for i, answer := range answers {
				if refused[i] && !strings.Contains(answer, "wait on") {
					t.Errorf("refused for another reason: %s", answer)
				}
			}
		})
	}
	// Tickets that are linked to each other at once are no cycle.
	t.Run("links both ways", func(t *testing.T) {
		a, b := f.ticket(t, "A", nil).DisplayID, f.ticket(t, "B", nil).DisplayID
		link := func(from, to string) func() (string, bool) {
			return func() (string, bool) {
				return planner.try(t, "hadron_update", map[string]any{"tasks": []string{from},
					"set": map[string]any{"add_labels": []string{"x"}}, "links": map[string]any{"related": []string{to}}})
			}
		}
		if answers, refused := whileHeld(t, `SELECT id FROM tickets WHERE display_id = ANY($1) FOR UPDATE`, []any{[]string{a, b}},
			link(a, b), link(b, a)); refused[0] || refused[1] {
			t.Errorf("answers: %q", answers)
		}
	})
}

// A change of status that arrives after another one, or after the ticket was
// deleted, changes nothing and says what the ticket is now.
func TestTicketMovesAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	f.owner = f.ts.newOwnerKey(f.project, unique("owner"))
	f.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"merged_means_done": true}}).expectStatus(t, http.StatusOK)
	const (
		cancelled = `UPDATE tickets SET status = 'cancelled', closed_at = NOW() WHERE id = $1`
		deleted   = `UPDATE tickets SET deleted_at = NOW() WHERE id = $1`
	)
	evidence := map[string]any{"summary": "Built", "commit_sha": "0123abc", "pr_url": "https://example.com/pr/1"}
	type body = map[string]any
	for _, tc := range []struct {
		name, from, change, method, path string
		body                             body
		want                             string
	}{
		{"complete, cancelled", "in_progress", cancelled, "POST", "/tickets/{id}/complete", evidence, "400 *(current: cancelled)"},
		{"complete, deleted", "in_progress", deleted, "POST", "/tickets/{id}/complete", evidence, "409 *was deleted"},
		{"evidence, deleted", "in_review", deleted, "POST", "/tickets/{id}/complete", evidence, "409 *was deleted"},
		{"claim, deleted", "ready", deleted, "POST", "/tickets/{id}/claim", body{"agent_id": "a"}, "409 *was deleted"},
		{"transition, deleted", "in_progress", deleted, "POST", "/tickets/{id}/transition", body{"status": "blocked"}, "409 *was deleted"},
		{"cancel, deleted", "ready", deleted, "POST", "/tickets/{id}/transition", body{"status": "cancelled", "reason": "r"}, "409 *was deleted"},
		{"update, deleted", "ready", deleted, "PATCH", "/tickets/{id}", body{"title": "New"}, "409 *was deleted"},
		{"merged, deleted", "in_review", deleted, "POST", "/tickets/{id}/events", body{"type": "merged", "data": body{"pr_number": 1, "commit_sha": "0123abc"}}, "409 *was deleted"},
		{"reopen, deleted", "done", deleted, "POST", "/tickets/{id}/reopen", body{"reason": "r"}, "409 *was deleted"},
		{"bulk close, cancelled", "in_progress", cancelled, "POST", "/tickets/bulk/close", nil, "*(current: cancelled)"},
		{"bulk transition, deleted", "in_progress", deleted, "POST", "/tickets/bulk/transition", nil, "*was deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := f.ticket(t, tc.name, nil).ID
			if _, err := testPool.Exec(context.Background(), `UPDATE tickets SET status = $2::text::ticket_status WHERE id = $1`, id, tc.from); err != nil {
				t.Fatal(err)
			}
			if tc.name == "bulk close, cancelled" {
				tc.body = body{"tickets": []body{{"ticket": id}}, "summary": "Built", "commit_sha": "0123abc", "pr_url": "https://example.com/pr/1"}
			} else if tc.body == nil {
				tc.body = body{"tickets": []string{id}, "status": "blocked"}
			}
			state := `SELECT concat_ws(' ', status, deleted_at IS NOT NULL, title, completion_summary, commit_sha, assigned_to) FROM tickets WHERE id = $1`
			answers, _ := whileHeld(t, tc.change, []any{id}, f.rest(tc.method, strings.Replace(tc.path, "{id}", id, 1), tc.body))
			status, text, _ := strings.Cut(tc.want, "*")
			if !strings.HasPrefix(answers[0], status) || !strings.Contains(answers[0], text) {
				t.Errorf("answer %s, want %s", answers[0], tc.want)
			}
			want := tc.from + " t " + tc.name
			if tc.change == cancelled {
				want = "cancelled f " + tc.name
			}
			var got string
			if err := testPool.QueryRow(context.Background(), state, id).Scan(&got); err != nil || got != want {
				t.Errorf("the ticket is %q (%v), want %q", got, err, want)
			}
		})
	}
}

// What a lane's write says and allows follows the lane as it is when the
// write is made.
func TestLaneWritesAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	f.owner = f.ts.newOwnerKey(f.project, unique("owner"))
	lane := f.lane(t, "Shared")
	answers, refused := whileHeld(t, `UPDATE lanes SET agent_cap = 7, coordinator = 'second' WHERE id = $1`, []any{lane.ID},
		f.rest(http.MethodPatch, "/lanes/"+lane.ID, map[string]any{"agent_cap": 9, "coordinator": "third"}))
	if refused[0] {
		t.Fatal(answers[0])
	}
	log := string(f.do(http.MethodGet, "/lanes/"+lane.ID+"/log", nil).Body)
	mustContain(t, log, "changed from 7 to 9", "changed from second to third")

	answers, _ = whileHeld(t, `UPDATE lanes SET status = 'closed', closed_at = NOW() WHERE id = $1`, []any{lane.ID},
		f.rest(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{"next": "More"}))
	mustContain(t, answers[0], "400 ", "is closed: a finished lane has no next")
}

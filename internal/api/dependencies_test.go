package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type depView struct {
	Direction string `json:"direction"`
	TicketID  string `json:"ticket_id"`
	DisplayID string `json:"display_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Blocking  bool   `json:"blocking"`
	Deleted   bool   `json:"deleted"`
}

type depTicket struct {
	ID           string    `json:"id"`
	DisplayID    string    `json:"display_id"`
	Status       string    `json:"status"`
	Blocks       []string  `json:"blocks"`
	BlockedBy    []string  `json:"blocked_by"`
	Dependencies []depView `json:"dependencies"`
}

// deps works one project's tickets through dependency changes.
type deps struct {
	ts      *testServer
	project testProject
	base    string
}

func newDeps(t *testing.T) *deps {
	ts := newTestServer(t)
	project := ts.newProject()
	return &deps{ts: ts, project: project, base: "/api/v1/projects/" + project.Slug + "/tickets"}
}

func (d *deps) create(t *testing.T, title string, extra map[string]any) depTicket {
	t.Helper()
	body := map[string]any{"title": title, "description": "d"}
	for k, v := range extra {
		body[k] = v
	}
	var out depTicket
	d.ts.do(http.MethodPost, d.base, d.project.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out
}

func (d *deps) get(t *testing.T, id string) depTicket {
	t.Helper()
	var out depTicket
	d.ts.do(http.MethodGet, d.base+"/"+id, d.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (d *deps) post(id, action string, body map[string]any) *apiResponse {
	return d.ts.do(http.MethodPost, d.base+"/"+id+"/"+action, d.project.APIKey, body)
}

func (d *deps) add(id string, body map[string]any) *apiResponse {
	return d.post(id, "dependencies", body)
}

func (d *deps) remove(id string, body map[string]any) *apiResponse {
	return d.ts.do(http.MethodDelete, d.base+"/"+id+"/dependencies", d.project.APIKey, body)
}

func (d *deps) move(t *testing.T, id, status string) {
	t.Helper()
	d.post(id, "transition", map[string]any{"status": status, "reason": "test"}).expectStatus(t, http.StatusOK)
}

// logMessages returns the messages in a ticket's log.
func (d *deps) logMessages(t *testing.T, id string) []string {
	t.Helper()
	var entries []struct {
		Message string `json:"message"`
	}
	d.ts.do(http.MethodGet, d.base+"/"+id+"/log", d.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Message
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

// dependencyRows counts the dependency rows between two tickets, in that direction.
func dependencyRows(t *testing.T, blocker, blocked string) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM ticket_dependencies WHERE blocker_id = $1 AND blocked_id = $2`, blocker, blocked).Scan(&n); err != nil {
		t.Fatalf("count dependencies: %v", err)
	}
	return n
}

// TestDependencyAddAndRemove: a dependency is added after creation, by display
// id or UUID, shows on both tickets in both forms, and is removed again.
func TestDependencyAddAndRemove(t *testing.T) {
	d := newDeps(t)
	first := d.create(t, "Lay the foundation", nil)
	second := d.create(t, "Build the walls", nil)
	third := d.create(t, "Fit the roof", nil)

	// second waits on first (by display id, lower case) and holds up third (by UUID).
	var after depTicket
	d.add(second.DisplayID, map[string]any{
		"blocked_by": []string{strings.ToLower(first.DisplayID)},
		"blocks":     []string{third.ID},
	}).expectStatus(t, http.StatusOK).decodeData(t, &after)

	if len(after.BlockedBy) != 1 || after.BlockedBy[0] != first.ID || len(after.Blocks) != 1 || after.Blocks[0] != third.ID {
		t.Fatalf("response blocked_by = %v, blocks = %v; want [%s] and [%s]", after.BlockedBy, after.Blocks, first.ID, third.ID)
	}
	want := []depView{
		{Direction: "blocked_by", TicketID: first.ID, DisplayID: first.DisplayID, Title: "Lay the foundation", Status: "backlog", Blocking: true},
		{Direction: "blocks", TicketID: third.ID, DisplayID: third.DisplayID, Title: "Fit the roof", Status: "backlog", Blocking: true},
	}
	if len(after.Dependencies) != 2 || after.Dependencies[0] != want[0] || after.Dependencies[1] != want[1] {
		t.Fatalf("dependencies = %+v, want %+v", after.Dependencies, want)
	}

	// The other end of each shows it too, from its own side.
	if got := d.get(t, first.ID); len(got.Blocks) != 1 || got.Blocks[0] != second.ID ||
		len(got.Dependencies) != 1 || got.Dependencies[0].Direction != "blocks" || got.Dependencies[0].DisplayID != second.DisplayID {
		t.Errorf("the blocker shows %+v, want it to block %s", got, second.DisplayID)
	}
	if got := d.get(t, third.ID); len(got.BlockedBy) != 1 || got.BlockedBy[0] != second.ID ||
		len(got.Dependencies) != 1 || got.Dependencies[0].Direction != "blocked_by" || got.Dependencies[0].DisplayID != second.DisplayID {
		t.Errorf("the blocked ticket shows %+v, want it blocked by %s", got, second.DisplayID)
	}

	// Both tickets' logs say so.
	if n := count(d.logMessages(t, second.ID), "Now blocked by "+first.DisplayID+": Lay the foundation"); n != 1 {
		t.Errorf("the blocked ticket's log has %d entries for the new blocker, want 1", n)
	}
	if n := count(d.logMessages(t, first.ID), "Now blocks "+second.DisplayID+": Build the walls"); n != 1 {
		t.Errorf("the blocker's log has %d entries for the ticket it blocks, want 1", n)
	}

	// Adding it again changes nothing, from either end.
	d.add(second.ID, map[string]any{"blocked_by": []string{first.ID}}).expectStatus(t, http.StatusOK)
	d.add(first.ID, map[string]any{"blocks": []string{second.DisplayID}}).expectStatus(t, http.StatusOK)
	if n := dependencyRows(t, first.ID, second.ID); n != 1 {
		t.Errorf("%d dependency rows after adding it three times, want 1", n)
	}
	if n := count(d.logMessages(t, second.ID), "Now blocked by "+first.DisplayID+": Lay the foundation"); n != 1 {
		t.Errorf("repeating the add logged it again: %d entries", n)
	}

	// Once the blocker is cancelled the dependency stays but no longer holds.
	d.move(t, first.ID, "cancelled")
	if got := d.get(t, second.ID).Dependencies[0]; got.Blocking || got.Status != "cancelled" {
		t.Errorf("dependency on a cancelled ticket = %+v, want blocking false", got)
	}

	// Remove one with a body, from the blocked side, and one with a query
	// parameter, from the blocker's side.
	var one, none depTicket
	d.remove(second.ID, map[string]any{"blocked_by": []string{first.DisplayID}}).expectStatus(t, http.StatusOK).decodeData(t, &one)
	if len(one.BlockedBy) != 0 || len(one.Blocks) != 1 || len(one.Dependencies) != 1 {
		t.Fatalf("after removing the blocker: %+v", one)
	}
	d.ts.do(http.MethodDelete, d.base+"/"+second.DisplayID+"/dependencies?blocks="+third.DisplayID, d.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &none)
	if len(none.BlockedBy)+len(none.Blocks)+len(none.Dependencies) != 0 {
		t.Fatalf("after removing both: %+v", none)
	}
	for _, id := range []string{first.ID, third.ID} {
		if got := d.get(t, id); len(got.Blocks)+len(got.BlockedBy)+len(got.Dependencies) != 0 {
			t.Errorf("%s still shows a dependency: %+v", id, got)
		}
	}
	if n := count(d.logMessages(t, second.ID), "No longer blocked by "+first.DisplayID); n != 1 {
		t.Errorf("the removal is in the log %d times, want 1", n)
	}
	if n := count(d.logMessages(t, third.ID), "No longer blocked by "+second.DisplayID); n != 1 {
		t.Errorf("the removal is in the other ticket's log %d times, want 1", n)
	}

	// Removing what is not there is not an error and is not logged.
	d.remove(second.ID, map[string]any{"blocked_by": []string{first.ID}}).expectStatus(t, http.StatusOK)
	if n := count(d.logMessages(t, second.ID), "No longer blocked by "+first.DisplayID); n != 1 {
		t.Errorf("a removal that did nothing was logged: %d entries", n)
	}
}

// TestDependencyRefusals covers the dependencies that are not made.
func TestDependencyRefusals(t *testing.T) {
	d := newDeps(t)
	a := d.create(t, "A", nil)
	b := d.create(t, "B", nil)
	c := d.create(t, "C", nil)

	other := d.ts.newProject()
	foreign := d.ts.newTicket(other, "In another project")
	var foreignTicket depTicket
	d.ts.do(http.MethodGet, "/api/v1/projects/"+other.Slug+"/tickets/"+foreign, other.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &foreignTicket)

	t.Run("a ticket cannot depend on itself", func(t *testing.T) {
		resp := d.add(a.ID, map[string]any{"blocked_by": []string{a.DisplayID}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); msg != "blocked_by[0]: "+a.DisplayID+" cannot depend on itself" {
			t.Errorf("message = %q", msg)
		}
		d.add(a.ID, map[string]any{"blocks": []string{a.ID}}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("a cycle is refused, direct or through other tickets", func(t *testing.T) {
		// a blocks b, b blocks c.
		d.add(b.ID, map[string]any{"blocked_by": []string{a.ID}}).expectStatus(t, http.StatusOK)
		d.add(c.ID, map[string]any{"blocked_by": []string{b.ID}}).expectStatus(t, http.StatusOK)

		d.add(a.ID, map[string]any{"blocked_by": []string{b.ID}}).expectStatus(t, http.StatusBadRequest)
		resp := d.add(a.ID, map[string]any{"blocked_by": []string{c.DisplayID}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); !strings.HasPrefix(msg, "blocked_by[0]: "+c.DisplayID+" cannot block "+a.DisplayID) {
			t.Errorf("message %q does not name both tickets", msg)
		}
		d.add(c.ID, map[string]any{"blocks": []string{a.ID}}).expectStatus(t, http.StatusBadRequest)
		if n := dependencyRows(t, c.ID, a.ID) + dependencyRows(t, b.ID, a.ID); n != 0 {
			t.Errorf("%d refused dependencies were stored", n)
		}
	})

	t.Run("a request that closes a cycle with itself adds nothing", func(t *testing.T) {
		x := d.create(t, "X", nil)
		y := d.create(t, "Y", nil)
		z := d.create(t, "Z", nil)
		d.add(x.ID, map[string]any{"blocked_by": []string{z.ID}}).expectStatus(t, http.StatusOK)

		// The first two are fine; the third would make y wait on itself. The
		// request is one transaction, so the second is not kept, nor logged.
		resp := d.add(x.ID, map[string]any{"blocked_by": []string{z.ID, y.ID}, "blocks": []string{y.ID}}).
			expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); !strings.HasPrefix(msg, "blocks[0]: ") {
			t.Errorf("message %q does not name the field and index", msg)
		}
		for _, m := range d.logMessages(t, y.ID) {
			if strings.Contains(m, "block") {
				t.Errorf("the refused request left a log entry on the other ticket: %q", m)
			}
		}
		if got := d.get(t, x.ID); len(got.BlockedBy) != 1 || got.BlockedBy[0] != z.ID || len(got.Blocks) != 0 {
			t.Errorf("after the refused request x has blocked_by %v and blocks %v; want only the earlier %s", got.BlockedBy, got.Blocks, z.ID)
		}
	})

	t.Run("a ticket in another project is not found", func(t *testing.T) {
		// 400 naming the field and index, as at create.
		resp := d.add(a.ID, map[string]any{"blocked_by": []string{b.ID, foreignTicket.DisplayID}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); msg != "blocked_by[1]: no ticket "+foreignTicket.DisplayID {
			t.Errorf("message = %q", msg)
		}
		d.add(a.ID, map[string]any{"blocked_by": []string{foreign}}).expectStatus(t, http.StatusBadRequest)
		resp = d.add(a.ID, map[string]any{"blocks": []string{foreign}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); msg != "blocks[0]: no ticket "+foreign {
			t.Errorf("message = %q", msg)
		}
		if n := dependencyRows(t, foreign, a.ID) + dependencyRows(t, a.ID, foreign); n != 0 {
			t.Errorf("%d dependencies across projects were stored", n)
		}
	})

	t.Run("an unknown ticket in the body is 400, in the path 404", func(t *testing.T) {
		resp := d.add(a.ID, map[string]any{"blocked_by": []string{"NOPE-999"}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); msg != "blocked_by[0]: no ticket NOPE-999" {
			t.Errorf("message = %q", msg)
		}
		d.add("NOPE-999", map[string]any{"blocked_by": []string{a.ID}}).expectStatus(t, http.StatusNotFound)
		d.add("00000000-0000-4000-8000-000000000000", map[string]any{"blocked_by": []string{a.ID}}).expectStatus(t, http.StatusNotFound)
		resp = d.remove(a.ID, map[string]any{"blocks": []string{c.ID, "NOPE-999"}}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); msg != "blocks[1]: no ticket NOPE-999" {
			t.Errorf("message = %q", msg)
		}
		d.remove(a.ID, map[string]any{"blocked_by": []string{""}}).expectStatus(t, http.StatusBadRequest)
		d.remove("NOPE-999", map[string]any{"blocked_by": []string{a.ID}}).expectStatus(t, http.StatusNotFound)
	})

	t.Run("a request must name a ticket and be well formed", func(t *testing.T) {
		d.add(a.ID, map[string]any{}).expectStatus(t, http.StatusBadRequest)
		d.add(a.ID, map[string]any{"blocked_by": []string{" "}}).expectStatus(t, http.StatusBadRequest)
		d.add(a.ID, map[string]any{"blocked_by": "not-a-list"}).expectStatus(t, http.StatusBadRequest)
		d.remove(a.ID, nil).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("a deleted ticket takes no new dependency", func(t *testing.T) {
		gone := d.create(t, "Gone", nil)
		d.ts.do(http.MethodDelete, d.base+"/"+gone.ID, d.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

		for _, resp := range []*apiResponse{
			d.add(a.ID, map[string]any{"blocked_by": []string{gone.DisplayID}}),
			d.add(a.ID, map[string]any{"blocks": []string{gone.ID}}),
			d.add(gone.ID, map[string]any{"blocked_by": []string{a.ID}}),
			d.remove(gone.ID, map[string]any{"blocked_by": []string{a.ID}}),
		} {
			resp.expectStatus(t, http.StatusConflict)
			if code := resp.errorCode(t); code != "DELETED" {
				t.Errorf("error code = %q, want DELETED", code)
			}
		}
	})
}

// TestStaleDependencyCanBeRemoved: a dependency on a deleted ticket, or on a
// ticket outside the project, can be taken off the ticket that still has it.
func TestStaleDependencyCanBeRemoved(t *testing.T) {
	d := newDeps(t)
	waiting := d.create(t, "Waiting", nil)
	gone := d.create(t, "Deleted later", nil)
	d.add(waiting.ID, map[string]any{"blocked_by": []string{gone.ID}}).expectStatus(t, http.StatusOK)
	d.ts.do(http.MethodDelete, d.base+"/"+gone.ID, d.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	if got := d.get(t, waiting.ID).Dependencies; len(got) != 1 || !got[0].Deleted || got[0].Blocking {
		t.Fatalf("dependency on a deleted ticket = %+v, want it marked deleted and not blocking", got)
	}
	d.remove(waiting.ID, map[string]any{"blocked_by": []string{gone.DisplayID}}).expectStatus(t, http.StatusOK)
	if n := dependencyRows(t, gone.ID, waiting.ID); n != 0 {
		t.Errorf("the dependency on the deleted ticket is still there")
	}

	// A row from before dependencies were checked: the blocker is in another project.
	foreign := d.ts.newTicket(d.ts.newProject(), "Elsewhere")
	if _, err := testPool.Exec(context.Background(),
		`INSERT INTO ticket_dependencies (blocker_id, blocked_id) VALUES ($1, $2)`, foreign, waiting.ID); err != nil {
		t.Fatalf("insert cross-project dependency: %v", err)
	}
	var after depTicket
	d.remove(waiting.ID, map[string]any{"blocked_by": []string{foreign}}).expectStatus(t, http.StatusOK).decodeData(t, &after)
	if len(after.BlockedBy) != 0 || dependencyRows(t, foreign, waiting.ID) != 0 {
		t.Errorf("the cross-project dependency is still there: %+v", after)
	}
}

// TestBlockedTicketCannotBeStarted: while a blocker is unfinished the ticket
// cannot reach in_progress by claim, next or transition (which the board
// uses), and the refusal names the blocker. Other moves are not affected.
func TestBlockedTicketCannotBeStarted(t *testing.T) {
	d := newDeps(t)
	next := func() *apiResponse { return d.ts.do(http.MethodGet, d.base+"/next", d.project.APIKey, nil) }
	refusedNaming := func(t *testing.T, resp *apiResponse, blocker depTicket) {
		t.Helper()
		resp.expectStatus(t, http.StatusBadRequest)
		if code := resp.errorCode(t); code != "BLOCKED" {
			t.Errorf("error code = %q, want BLOCKED", code)
		}
		if msg := resp.errorMessage(t); !strings.Contains(msg, blocker.DisplayID+" (") {
			t.Errorf("message %q does not name the blocker %s", msg, blocker.DisplayID)
		}
	}
	claim := map[string]any{"agent_id": "agent-1", "agent_provider": "test"}

	blocker := d.create(t, "Must be first", nil)
	waiting := d.create(t, "Waits", nil)
	d.add(waiting.ID, map[string]any{"blocked_by": []string{blocker.DisplayID}}).expectStatus(t, http.StatusOK)

	// A blocked ticket still moves between backlog, ready and assigned.
	d.move(t, waiting.ID, "ready")
	next().expectStatus(t, http.StatusNotFound)
	refusedNaming(t, d.post(waiting.ID, "claim", claim), blocker)
	d.move(t, waiting.ID, "assigned")
	refusedNaming(t, d.post(waiting.ID, "claim", claim), blocker)
	refusedNaming(t, d.post(waiting.ID, "transition", map[string]any{"status": "in_progress"}), blocker)
	if got := d.get(t, waiting.ID); got.Status != "assigned" {
		t.Fatalf("status = %s after the refused start, want assigned", got.Status)
	}
	d.move(t, waiting.ID, "ready")

	// Removing the dependency lets it start; so does finishing the blocker.
	d.remove(waiting.ID, map[string]any{"blocked_by": []string{blocker.ID}}).expectStatus(t, http.StatusOK)
	var offered depTicket
	next().expectStatus(t, http.StatusOK).decodeData(t, &offered)
	if offered.ID != waiting.ID {
		t.Errorf("next = %s, want the ticket that is no longer blocked", offered.ID)
	}
	d.post(waiting.ID, "claim", claim).expectStatus(t, http.StatusOK)

	// A ticket that is under way and then gains a blocker keeps going, but
	// once set aside it cannot be picked up again until the blocker is closed.
	d.add(waiting.ID, map[string]any{"blocked_by": []string{blocker.ID}}).expectStatus(t, http.StatusOK)
	d.move(t, waiting.ID, "blocked")
	refusedNaming(t, d.post(waiting.ID, "transition", map[string]any{"status": "in_progress"}), blocker)

	d.move(t, blocker.ID, "cancelled")
	d.move(t, waiting.ID, "in_progress")
	d.post(waiting.ID, "complete", map[string]any{"summary": "done"}).expectStatus(t, http.StatusOK)

	// The same through review: changes_requested back to in_progress.
	second := d.create(t, "Second blocker", nil)
	d.move(t, waiting.ID, "changes_requested")
	d.add(second.ID, map[string]any{"blocks": []string{waiting.DisplayID}}).expectStatus(t, http.StatusOK)
	refusedNaming(t, d.post(waiting.ID, "transition", map[string]any{"status": "in_progress"}), second)
	refusedNaming(t, d.post(waiting.ID, "claim", claim), second)
	d.ts.do(http.MethodDelete, d.base+"/"+second.ID, d.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
	d.move(t, waiting.ID, "in_progress")
}

// TestCreateChecksDependencies: the dependencies a ticket is created with obey
// the same rules as those added later, and a refused create makes no ticket.
func TestCreateChecksDependencies(t *testing.T) {
	d := newDeps(t)
	a := d.create(t, "A", nil)
	b := d.create(t, "B", map[string]any{"blocked_by": []string{a.ID}})
	if len(b.BlockedBy) != 1 || len(b.Dependencies) != 1 || b.Dependencies[0].DisplayID != a.DisplayID {
		t.Fatalf("created ticket = %+v, want it blocked by %s", b, a.DisplayID)
	}
	foreign := d.ts.newTicket(d.ts.newProject(), "Elsewhere")
	gone := d.create(t, "Gone", nil)
	d.ts.do(http.MethodDelete, d.base+"/"+gone.ID, d.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	try := func(title string, extra map[string]any) *apiResponse {
		body := map[string]any{"title": title, "description": "d"}
		for k, v := range extra {
			body[k] = v
		}
		return d.ts.do(http.MethodPost, d.base, d.project.APIKey, body)
	}
	try("Unknown blocker", map[string]any{"blocked_by": []string{"00000000-0000-4000-8000-000000000000"}}).expectStatus(t, http.StatusBadRequest)
	try("Foreign blocker", map[string]any{"blocked_by": []string{foreign}}).expectStatus(t, http.StatusBadRequest)
	try("Foreign blocked", map[string]any{"blocks": []string{foreign}}).expectStatus(t, http.StatusBadRequest)
	try("Deleted blocker", map[string]any{"blocked_by": []string{gone.ID}}).expectStatus(t, http.StatusConflict)
	// a blocks b already: a new ticket between b and a would close the circle.
	resp := try("Closes a cycle", map[string]any{"blocked_by": []string{b.ID}, "blocks": []string{a.ID}}).expectStatus(t, http.StatusBadRequest)
	if msg := resp.errorMessage(t); !strings.HasPrefix(msg, "blocks[0]: "+a.DisplayID+" already blocks blocked_by[0]") {
		t.Errorf("message = %q, want the field, the ticket and the blocker it reaches", msg)
	}
	try("Same ticket both ways", map[string]any{"blocked_by": []string{a.ID}, "blocks": []string{a.ID}}).expectStatus(t, http.StatusBadRequest)

	var titles []struct {
		Title string `json:"title"`
	}
	d.ts.do(http.MethodGet, d.base+"?per_page=100", d.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &titles)
	if len(titles) != 2 {
		t.Errorf("the project lists %d tickets, want only A and B: %+v", len(titles), titles)
	}

	// The other way round is fine: between a and b, in their order. Made in
	// one call with a link, by display id, the ticket shows both dependencies
	// at once, and so do the tickets at the other ends.
	var between depTicket
	try("In between", map[string]any{
		"blocked_by": []string{a.DisplayID}, "blocks": []string{b.ID},
		"links": []map[string]any{{"ticket_id": a.DisplayID, "link_type": "related"}},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &between)
	want := []depView{
		{Direction: "blocked_by", TicketID: a.ID, DisplayID: a.DisplayID, Title: "A", Status: "backlog", Blocking: true},
		{Direction: "blocks", TicketID: b.ID, DisplayID: b.DisplayID, Title: "B", Status: "backlog", Blocking: true},
	}
	for name, got := range map[string]depTicket{"the create response": between, "the ticket read by id": d.get(t, between.ID)} {
		if len(got.Dependencies) != 2 || got.Dependencies[0] != want[0] || got.Dependencies[1] != want[1] {
			t.Errorf("%s: dependencies = %+v, want %+v", name, got.Dependencies, want)
		}
	}
	if got := d.get(t, a.ID).Dependencies; len(got) != 2 || got[0].Direction != "blocks" || got[1].TicketID != between.ID {
		t.Errorf("the blocker shows %+v, want it to block B and the new ticket", got)
	}

	// A replayed idempotency key answers with the dependencies too.
	keyed := map[string]any{"blocked_by": []string{a.ID}, "idempotency_key": unique("dep")}
	try("Keyed", keyed).expectStatus(t, http.StatusCreated)
	var replay depTicket
	try("Keyed", keyed).expectStatus(t, http.StatusOK).decodeData(t, &replay)
	if len(replay.Dependencies) != 1 || replay.Dependencies[0].DisplayID != a.DisplayID {
		t.Errorf("replayed create: dependencies = %+v", replay.Dependencies)
	}
}

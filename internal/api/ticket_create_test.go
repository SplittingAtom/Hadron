package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// createdTicket is what the create tests read back from a ticket.
type createdTicket struct {
	ID        string   `json:"id"`
	DisplayID string   `json:"display_id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	ParentID  string   `json:"parent_ticket_id"`
	Labels    []string `json:"labels"`
	Criteria  []struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	} `json:"acceptance_criteria"`
	Blocks    []string `json:"blocks"`
	BlockedBy []string `json:"blocked_by"`
	Links     []struct {
		Type      string `json:"type"`
		Direction string `json:"direction"`
		TicketID  string `json:"ticket_id"`
	} `json:"links"`
}

// hasLink reports whether the ticket carries the link.
func (c createdTicket) hasLink(linkType, direction, ticketID string) bool {
	for _, l := range c.Links {
		if l.Type == linkType && l.Direction == direction && l.TicketID == ticketID {
			return true
		}
	}
	return false
}

// creation drives POST /tickets for one project.
type creation struct {
	ts      *testServer
	project testProject
	base    string
}

func newCreation(t *testing.T) *creation {
	ts := newTestServer(t)
	project := ts.newProject()
	return &creation{ts: ts, project: project, base: "/api/v1/projects/" + project.Slug + "/tickets"}
}

func (c *creation) post(body map[string]any) *apiResponse {
	return c.ts.do(http.MethodPost, c.base, c.project.APIKey, body)
}

// make creates a ticket that the test then refers to.
func (c *creation) make(t *testing.T, title string) createdTicket {
	t.Helper()
	var out createdTicket
	c.post(map[string]any{"title": title, "description": "d"}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out
}

func (c *creation) get(t *testing.T, id string) createdTicket {
	t.Helper()
	var out createdTicket
	c.ts.do(http.MethodGet, c.base+"/"+id, c.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (c *creation) logMessages(t *testing.T, id string) []string {
	t.Helper()
	var entries []struct {
		Message string `json:"message"`
	}
	c.ts.do(http.MethodGet, c.base+"/"+id+"/log", c.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	messages := make([]string, len(entries))
	for i, e := range entries {
		messages[i] = e.Message
	}
	return messages
}

// written counts everything a create writes for the project: ticket rows, the
// display-id counter, dependencies, links and log entries.
type written struct {
	Tickets, Seq, Dependencies, Links, Log int
}

func (c *creation) written(t *testing.T) written {
	t.Helper()
	var w written
	err := testPool.QueryRow(context.Background(), `
		SELECT
			(SELECT COUNT(*) FROM tickets WHERE project_id = $1),
			(SELECT ticket_seq FROM projects WHERE id = $1),
			(SELECT COUNT(*) FROM ticket_dependencies d JOIN tickets t ON t.id = d.blocker_id WHERE t.project_id = $1),
			(SELECT COUNT(*) FROM ticket_links l JOIN tickets t ON t.id = l.source_id WHERE t.project_id = $1),
			(SELECT COUNT(*) FROM execution_log e JOIN tickets t ON t.id = e.ticket_id WHERE t.project_id = $1)`,
		c.project.ID,
	).Scan(&w.Tickets, &w.Seq, &w.Dependencies, &w.Links, &w.Log)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestCreateTicketInOneCall: a ticket with labels, criteria, a status, links,
// dependencies and a parent is created by one POST.
func TestCreateTicketInOneCall(t *testing.T) {
	c := newCreation(t)
	parent := c.make(t, "Parent")
	blocker := c.make(t, "Blocker")
	second := c.make(t, "Second blocker")
	blocked := c.make(t, "Blocked")
	duplicate := c.make(t, "The older report")
	related := c.make(t, "Related work")

	var got createdTicket
	c.post(map[string]any{
		"title":       "Fully set up",
		"description": "everything in one call",
		"status":      "ready",
		"labels":      []string{"v0.2", "agent-api"},
		"acceptance_criteria": []map[string]any{
			{"id": "ac-1", "description": "first"},
			{"id": "ac-2", "description": "second"},
		},
		// Tickets are named by display id, in either case, or by UUID.
		"parent_ticket_id": parent.DisplayID,
		"blocked_by":       []string{blocker.DisplayID, second.ID},
		"blocks":           []string{strings.ToLower(blocked.DisplayID)},
		"links": []map[string]any{
			{"ticket_id": duplicate.DisplayID, "link_type": "duplicates"},
			{"ticket_id": related.ID, "link_type": "related"},
		},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &got)

	check := func(where string, v createdTicket) {
		t.Helper()
		if v.Status != "ready" {
			t.Errorf("%s: status = %q, want ready", where, v.Status)
		}
		if strings.Join(v.Labels, ",") != "v0.2,agent-api" {
			t.Errorf("%s: labels = %v", where, v.Labels)
		}
		if len(v.Criteria) != 2 || v.Criteria[1].ID != "ac-2" {
			t.Errorf("%s: acceptance_criteria = %+v", where, v.Criteria)
		}
		if v.ParentID != parent.ID {
			t.Errorf("%s: parent_ticket_id = %q, want %q", where, v.ParentID, parent.ID)
		}
		if len(v.BlockedBy) != 2 || !contains(v.BlockedBy, blocker.ID) || !contains(v.BlockedBy, second.ID) {
			t.Errorf("%s: blocked_by = %v, want %s and %s", where, v.BlockedBy, blocker.ID, second.ID)
		}
		if len(v.Blocks) != 1 || v.Blocks[0] != blocked.ID {
			t.Errorf("%s: blocks = %v, want %s", where, v.Blocks, blocked.ID)
		}
		if len(v.Links) != 2 || !v.hasLink("duplicates", "out", duplicate.ID) || !v.hasLink("related", "out", related.ID) {
			t.Errorf("%s: links = %+v", where, v.Links)
		}
	}
	check("the create response", got)
	check("the ticket read back", c.get(t, got.ID))

	// The other ends see the new ticket.
	if other := c.get(t, blocked.ID); !contains(other.BlockedBy, got.ID) {
		t.Errorf("the blocked ticket's blocked_by = %v, want the new ticket", other.BlockedBy)
	}
	if other := c.get(t, duplicate.ID); !other.hasLink("duplicates", "in", got.ID) {
		t.Errorf("the duplicated ticket's links = %+v, want one in from the new ticket", other.Links)
	}

	// Each link is in the new ticket's log, as one made after creation is.
	log := strings.Join(c.logMessages(t, got.ID), "\n")
	for _, want := range []string{
		"Marked as duplicate of " + duplicate.DisplayID + ": The older report",
		"Linked as related to " + related.DisplayID + ": Related work",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log does not hold %q:\n%s", want, log)
		}
	}

	// It is ready and blocked, so it is not handed out as next.
	c.ts.do(http.MethodPost, c.base+"/"+got.ID+"/claim", c.project.APIKey, map[string]any{"agent_id": "a"}).
		expectStatus(t, http.StatusBadRequest)
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// TestCreateTicketStatus: a ticket starts in backlog or ready and nowhere else.
func TestCreateTicketStatus(t *testing.T) {
	c := newCreation(t)

	for body, want := range map[string]string{"": "backlog", "backlog": "backlog", "ready": "ready"} {
		req := map[string]any{"title": "Status " + body, "description": "d"}
		if body != "" {
			req["status"] = body
		}
		var got createdTicket
		c.post(req).expectStatus(t, http.StatusCreated).decodeData(t, &got)
		if got.Status != want {
			t.Errorf("created with status %q: status = %q, want %q", body, got.Status, want)
		}
	}

	// A ticket created ready is in the queue straight away.
	c.ts.do(http.MethodGet, c.base+"/next", c.project.APIKey, nil).expectStatus(t, http.StatusOK)

	before := c.written(t)
	for _, status := range []string{"assigned", "in_progress", "in_review", "done", "blocked", "cancelled", "nonsense"} {
		resp := c.post(map[string]any{"title": "Wrong start", "description": "d", "status": status}).
			expectStatus(t, http.StatusBadRequest)
		if !strings.Contains(string(resp.Body), "status: a ticket is created in backlog or ready") {
			t.Errorf("status %q: the error does not name the field and the choices: %s", status, resp.Body)
		}
	}
	// A body that is not an object, or whose fields have the wrong shape, is
	// refused before anything is looked at.
	for _, body := range []string{`"a string"`, `[1]`, `{"title": "T", "description": "d", "blocked_by": "HDN-1"}`} {
		c.ts.do(http.MethodPost, c.base, c.project.APIKey, json.RawMessage(body)).expectStatus(t, http.StatusBadRequest)
	}
	if after := c.written(t); after != before {
		t.Errorf("a refused create wrote something: %+v, was %+v", after, before)
	}
}

// TestCreateTicketIsAllOrNothing: a create that names one ticket it cannot use
// fails as a whole. The rest of each body is valid, so anything written would
// show: no ticket, dependency, link or log entry may remain, and the display
// id it would have had goes to the next ticket.
func TestCreateTicketIsAllOrNothing(t *testing.T) {
	c := newCreation(t)
	good := c.make(t, "A ticket to refer to")
	other := c.make(t, "Another ticket to refer to")
	gone := c.make(t, "Deleted ticket")
	c.ts.do(http.MethodDelete, c.base+"/"+gone.ID, c.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	// A ticket of another project is no ticket here, by id or by display id.
	foreignProject := c.ts.newProject()
	var foreign createdTicket
	c.ts.do(http.MethodPost, "/api/v1/projects/"+foreignProject.Slug+"/tickets", foreignProject.APIKey,
		map[string]any{"title": "Elsewhere", "description": "d"}).expectStatus(t, http.StatusCreated).decodeData(t, &foreign)

	code := strings.SplitN(good.DisplayID, "-", 2)[0]
	missing := code + "-999"
	unknown := "00000000-0000-4000-8000-000000000001"
	goodLink := map[string]any{"ticket_id": good.DisplayID, "link_type": "related"}

	cases := []struct {
		name   string
		fields map[string]any
		status int
		want   string
	}{
		{"an unknown link target",
			map[string]any{"links": []map[string]any{goodLink, {"ticket_id": missing, "link_type": "duplicates"}}},
			http.StatusBadRequest, "links[1].ticket_id: no ticket " + missing},
		{"a link to a ticket of another project",
			map[string]any{"links": []map[string]any{{"ticket_id": foreign.ID, "link_type": "related"}}},
			http.StatusBadRequest, "links[0].ticket_id: no ticket " + foreign.ID},
		{"a link to another project's display id",
			map[string]any{"links": []map[string]any{{"ticket_id": foreign.DisplayID, "link_type": "related"}}},
			http.StatusBadRequest, "links[0].ticket_id: no ticket " + foreign.DisplayID},
		{"an unknown link type",
			map[string]any{"links": []map[string]any{goodLink, {"ticket_id": other.ID, "link_type": "blocks"}}},
			http.StatusBadRequest, `links[1].link_type: \"blocks\" is not a valid link type; valid values are duplicates, supersedes, related`},
		{"a link with no target",
			map[string]any{"links": []map[string]any{{"link_type": "related"}}},
			http.StatusBadRequest, "links[0].ticket_id: expected a ticket's UUID or display id"},
		{"a link to a deleted ticket",
			map[string]any{"links": []map[string]any{goodLink, {"ticket_id": gone.DisplayID, "link_type": "related"}}},
			http.StatusConflict, "links[1].ticket_id: ticket " + gone.DisplayID + " was deleted"},
		{"an unknown blocker",
			map[string]any{"blocked_by": []string{good.ID, missing}},
			http.StatusBadRequest, "blocked_by[1]: no ticket " + missing},
		{"an unknown blocker id",
			map[string]any{"blocked_by": []string{unknown}},
			http.StatusBadRequest, "blocked_by[0]: no ticket " + unknown},
		{"a deleted blocker",
			map[string]any{"blocked_by": []string{good.ID, other.ID, gone.ID}},
			http.StatusConflict, "blocked_by[2]: ticket " + gone.DisplayID + " was deleted"},
		{"an unknown blocked ticket",
			map[string]any{"blocked_by": []string{good.ID}, "blocks": []string{other.ID, "not a ticket"}},
			http.StatusBadRequest, "blocks[1]: no ticket not a ticket"},
		{"a blocked ticket of another project",
			map[string]any{"blocks": []string{foreign.ID}},
			http.StatusBadRequest, "blocks[0]: no ticket " + foreign.ID},
		{"a deleted blocked ticket",
			map[string]any{"blocks": []string{gone.ID}},
			http.StatusConflict, "blocks[0]: ticket " + gone.DisplayID + " was deleted"},
		{"an empty dependency",
			map[string]any{"blocks": []string{""}},
			http.StatusBadRequest, "blocks[0]: expected a ticket's UUID or display id"},
		{"one ticket as blocker and blocked",
			map[string]any{"blocked_by": []string{other.ID, good.DisplayID}, "blocks": []string{good.ID}},
			http.StatusBadRequest, "blocks[0]: " + good.DisplayID + " is also blocked_by[1]"},
		{"an unknown parent",
			map[string]any{"parent_ticket_id": missing, "blocked_by": []string{good.ID}},
			http.StatusBadRequest, "parent_ticket_id: no ticket " + missing},
		{"a parent in another project",
			map[string]any{"parent_ticket_id": foreign.ID},
			http.StatusBadRequest, "parent_ticket_id: no ticket " + foreign.ID},
		{"a deleted parent",
			map[string]any{"parent_ticket_id": gone.ID},
			http.StatusConflict, "parent_ticket_id: ticket " + gone.DisplayID + " was deleted"},
		{"a status a ticket cannot start in",
			map[string]any{"status": "done"},
			http.StatusBadRequest, "status: a ticket is created in backlog or ready"},
		{"a spec that does not exist",
			map[string]any{"spec_id": unknown},
			http.StatusBadRequest, ""},
		// A wave that cannot take the ticket, and the names the wave does not
		// go by. TestCreateTicketInAWave covers the placement itself.
		{"a wave that is not one", map[string]any{"wave": "L1-W1"}, http.StatusBadRequest, "wave: no wave L1-W1 in this project"},
		{"a wave that does not exist", map[string]any{"wave": unknown}, http.StatusBadRequest, "wave: no wave " + unknown},
		{"a wave id", map[string]any{"wave_id": unknown}, http.StatusBadRequest, "wave_id: a new ticket is placed in a wave with wave"},
		{"a wave position without a wave", map[string]any{"wave_position": 2}, http.StatusBadRequest, "wave_position: a position needs the wave it is in"},
		{"a lane", map[string]any{"lane_id": unknown}, http.StatusBadRequest, "lane_id: a new ticket is placed in a wave with wave"},
	}

	before := c.written(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Around the one bad field the body is a complete, valid create.
			body := map[string]any{
				"title":               "Must not exist",
				"description":         "d",
				"status":              "ready",
				"labels":              []string{"x"},
				"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "c"}},
				"parent_ticket_id":    good.ID,
				"blocked_by":          []string{other.ID},
				"links":               []map[string]any{goodLink},
			}
			for k, v := range tc.fields {
				body[k] = v
			}
			resp := c.post(body).expectStatus(t, tc.status)
			wantCode := "BAD_REQUEST"
			if tc.status == http.StatusConflict {
				wantCode = "DELETED"
			}
			if code := resp.errorCode(t); code != wantCode {
				t.Errorf("error code = %q, want %q", code, wantCode)
			}
			if !strings.Contains(string(resp.Body), tc.want) {
				t.Errorf("the error does not say %q: %s", tc.want, resp.Body)
			}
			if after := c.written(t); after != before {
				t.Errorf("a refused create wrote something: %+v, was %+v", after, before)
			}
		})
	}

	// Nothing took a number: the next ticket follows the last one made.
	next := c.make(t, "After the failures")
	if want := code + "-" + strconv.Itoa(before.Seq+1); next.DisplayID != want {
		t.Errorf("display id after the failures = %s, want %s", next.DisplayID, want)
	}
	if titles := c.listTitles(t); titles["Must not exist"] {
		t.Error("a ticket from a refused create is listed")
	}
}

func (c *creation) listTitles(t *testing.T) map[string]bool {
	t.Helper()
	var items []createdTicket
	c.ts.do(http.MethodGet, c.base+"?per_page=200", c.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
	titles := map[string]bool{}
	for _, item := range items {
		titles[item.Title] = true
	}
	return titles
}

// TestCreateTicketRollsBack: the writes of a create are one transaction. The
// service checks every reference first, so the only way a write can fail after
// the ticket row is a ticket that vanishes in between; the repository is
// handed one that does not exist to show that the row, the number and the
// relations already written go with it.
func TestCreateTicketRollsBack(t *testing.T) {
	c := newCreation(t)
	good := c.make(t, "A ticket to refer to")
	repo := repository.NewTicketRepo(testPool)
	projectID := uuid.MustParse(c.project.ID)
	goodID := uuid.MustParse(good.ID)
	nowhere := uuid.New()

	link := func(target uuid.UUID) repository.NewTicketLink {
		return repository.NewTicketLink{TargetID: target, Type: models.LinkTypeRelated, LogMessage: "Linked"}
	}
	cases := map[string]repository.NewTicketRelations{
		"a blocker that is gone":        {Blocks: []uuid.UUID{goodID}, BlockedBy: []uuid.UUID{goodID, nowhere}},
		"a blocked ticket that is gone": {Blocks: []uuid.UUID{nowhere}, Links: []repository.NewTicketLink{link(goodID)}},
		"a link target that is gone":    {BlockedBy: []uuid.UUID{goodID}, Links: []repository.NewTicketLink{link(goodID), link(nowhere)}},
	}

	before := c.written(t)
	for name, rel := range cases {
		ticket := &models.Ticket{
			Title: "Must not exist", Description: "d",
			TicketType: models.TicketTypeFeature, Priority: models.PriorityMedium,
		}
		if err := repo.Create(context.Background(), projectID, ticket, rel); err == nil {
			t.Errorf("%s: the create succeeded", name)
		}
		if after := c.written(t); after != before {
			t.Errorf("%s: the failed create left something behind: %+v, was %+v", name, after, before)
		}
	}

	// The same call with relations that exist writes all of it.
	ticket := &models.Ticket{
		Title: "Exists", Description: "d",
		TicketType: models.TicketTypeFeature, Priority: models.PriorityMedium,
	}
	rel := repository.NewTicketRelations{BlockedBy: []uuid.UUID{goodID}, Links: []repository.NewTicketLink{link(goodID)}}
	if err := repo.Create(context.Background(), projectID, ticket, rel); err != nil {
		t.Fatal(err)
	}
	want := written{Tickets: before.Tickets + 1, Seq: before.Seq + 1, Dependencies: before.Dependencies + 1, Links: before.Links + 1, Log: before.Log + 1}
	if after := c.written(t); after != want {
		t.Errorf("a create wrote %+v, want %+v", after, want)
	}
	if ticket.Status != models.TicketStatusBacklog || ticket.DisplayID == "" {
		t.Errorf("the created ticket = %+v, want it in backlog with a display id", ticket)
	}
}

// TestCreateTicketRepeatedReferences: naming the same ticket twice writes it
// once.
func TestCreateTicketRepeatedReferences(t *testing.T) {
	c := newCreation(t)
	target := c.make(t, "Named twice")

	var got createdTicket
	c.post(map[string]any{
		"title": "Repeats", "description": "d",
		"blocked_by": []string{target.ID, target.DisplayID},
		"links": []map[string]any{
			{"ticket_id": target.ID, "link_type": "related"},
			{"ticket_id": target.DisplayID, "link_type": "related"},
			{"ticket_id": target.DisplayID, "link_type": "supersedes"},
		},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &got)

	if len(got.BlockedBy) != 1 {
		t.Errorf("blocked_by = %v, want the ticket once", got.BlockedBy)
	}
	if len(got.Links) != 2 || !got.hasLink("related", "out", target.ID) || !got.hasLink("supersedes", "out", target.ID) {
		t.Errorf("links = %+v, want one related and one supersedes", got.Links)
	}
	if log := c.logMessages(t, got.ID); len(log) != 2 {
		t.Errorf("the log holds %d entries, want one for each link: %v", len(log), log)
	}
}

// TestCreateTicketIdempotencyWithRelations: an idempotency key covers the
// whole create, and a create that failed did not use its key up.
func TestCreateTicketIdempotencyWithRelations(t *testing.T) {
	c := newCreation(t)
	blocker := c.make(t, "Blocker")
	related := c.make(t, "Related")
	code := strings.SplitN(blocker.DisplayID, "-", 2)[0]

	body := map[string]any{
		"title": "Sent twice", "description": "d",
		"status":     "ready",
		"blocked_by": []string{blocker.DisplayID},
		"links":      []map[string]any{{"ticket_id": related.DisplayID, "link_type": "related"}},
	}
	headers := map[string]string{"Idempotency-Key": unique("idem")}

	// The first try names a ticket that does not exist and writes nothing.
	before := c.written(t)
	bad := map[string]any{}
	for k, v := range body {
		bad[k] = v
	}
	bad["blocked_by"] = []string{blocker.DisplayID, code + "-999"}
	c.ts.doWithHeaders(http.MethodPost, c.base, c.project.APIKey, bad, headers).expectStatus(t, http.StatusBadRequest)
	if after := c.written(t); after != before {
		t.Fatalf("the refused create wrote something: %+v, was %+v", after, before)
	}

	// Corrected, the same key creates the ticket; sent again, it returns it.
	var first, replay createdTicket
	c.ts.doWithHeaders(http.MethodPost, c.base, c.project.APIKey, body, headers).
		expectStatus(t, http.StatusCreated).decodeData(t, &first)
	created := c.written(t)
	c.ts.doWithHeaders(http.MethodPost, c.base, c.project.APIKey, body, headers).
		expectStatus(t, http.StatusOK).decodeData(t, &replay)

	if replay.ID != first.ID {
		t.Fatalf("the replay returned %s, want the first ticket %s", replay.ID, first.ID)
	}
	if after := c.written(t); after != created {
		t.Errorf("the replay wrote something: %+v, was %+v", after, created)
	}
	want := written{Tickets: before.Tickets + 1, Seq: before.Seq + 1, Dependencies: before.Dependencies + 1, Links: before.Links + 1, Log: before.Log + 1}
	if created != want {
		t.Errorf("the create wrote %+v, want %+v", created, want)
	}
	// The replay shows the ticket as the create did.
	if replay.Status != "ready" || !contains(replay.BlockedBy, blocker.ID) || !replay.hasLink("related", "out", related.ID) {
		t.Errorf("the replay = %+v, want the status, the blocker and the link", replay)
	}
}

// TestAgentAPIShowsACompleteCreate: the create body in the agent API reference
// names every field POST /tickets takes and nothing else, and it is accepted
// as written once its tickets, spec and sub-project exist.
func TestAgentAPIShowsACompleteCreate(t *testing.T) {
	c := newCreation(t)
	root := strings.TrimSuffix(c.base, "/tickets")

	reference := string(c.ts.do(http.MethodGet, "/api/v1/agent-api", "", nil).expectStatus(t, http.StatusOK).Body)
	_, section, found := strings.Cut(reference, "## Creating a ticket")
	_, example, fenced := strings.Cut(section, "```json\n")
	example, _, closed := strings.Cut(example, "```")
	if !found || !fenced || !closed {
		t.Fatalf("the reference has no create example:\n%s", reference)
	}

	// Every field of the request is in the example, and no other.
	var shown map[string]json.RawMessage
	if err := json.Unmarshal([]byte(example), &shown); err != nil {
		t.Fatalf("the example is not JSON: %v\n%s", err, example)
	}
	fields := reflect.TypeOf(models.CreateTicketRequest{})
	accepted := map[string]bool{}
	for i := 0; i < fields.NumField(); i++ {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("json"), ",")
		accepted[name] = true
		if _, ok := shown[name]; !ok {
			t.Errorf("the example leaves out %s", name)
		}
	}
	for name := range shown {
		if !accepted[name] {
			t.Errorf("the example shows %s, which POST /tickets does not take", name)
		}
	}

	// The example's fields are also exactly the properties of the create
	// schema in the OpenAPI document, which is what a client reads.
	schema := requestSchema(t, operation(t, http.MethodPost, "/api/v1/projects/{slug}/tickets"))
	for name := range shown {
		if schema.Properties[name] == nil {
			t.Errorf("the example shows %s, which the OpenAPI create schema does not have", name)
		}
	}
	for name := range schema.Properties {
		if _, ok := shown[name]; !ok {
			t.Errorf("the OpenAPI create schema has %s, which the example leaves out", name)
		}
	}
	for _, name := range schema.Required {
		if name != "title" && name != "description" {
			t.Errorf("the reference says only title and description are required, and the schema requires %s", name)
		}
	}
	if len(schema.Required) != 2 {
		t.Errorf("the create schema requires %v, and the reference says title and description", schema.Required)
	}

	// The example names CAT-1 to CAT-4, a spec, a sub-project and the first
	// wave of the first lane.
	var lane struct {
		DisplayID string `json:"display_id"`
	}
	c.ts.do(http.MethodPost, root+"/lanes", c.project.APIKey, map[string]any{"name": "Named in the example"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	c.ts.do(http.MethodPost, root+"/lanes/"+lane.DisplayID+"/waves", c.project.APIKey, map[string]any{}).
		expectStatus(t, http.StatusCreated)
	var spec, sub struct {
		ID string `json:"id"`
	}
	c.ts.do(http.MethodPost, root+"/specs", c.project.APIKey, map[string]any{"title": "S", "description": "d", "author": "test"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	c.ts.do(http.MethodPost, root+"/sub-projects", c.project.APIKey, map[string]any{"name": "Sub", "slug": "sub"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &sub)
	var named [4]createdTicket
	for i := range named {
		named[i] = c.make(t, "Named in the example")
	}
	code := strings.SplitN(named[0].DisplayID, "-", 2)[0]
	body := strings.NewReplacer(
		"CAT-", code+"-",
		"11111111-1111-4111-8111-111111111111", spec.ID,
		"22222222-2222-4222-8222-222222222222", sub.ID,
	).Replace(example)

	var got createdTicket
	c.ts.do(http.MethodPost, c.base, c.project.APIKey, json.RawMessage(body)).
		expectStatus(t, http.StatusCreated).decodeData(t, &got)
	if got.Status != "ready" || got.ParentID != named[0].ID || !contains(got.BlockedBy, named[1].ID) ||
		!contains(got.Blocks, named[2].ID) || !got.hasLink("related", "out", named[3].ID) ||
		len(got.Labels) != 2 || len(got.Criteria) != 2 {
		t.Errorf("the example created %+v, want what it describes", got)
	}
	var placed struct {
		Waves []struct {
			Tickets []struct {
				TicketID string `json:"ticket_id"`
			} `json:"tickets"`
		} `json:"waves"`
	}
	c.ts.do(http.MethodGet, root+"/lanes/"+lane.DisplayID, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &placed)
	if len(placed.Waves) != 1 || len(placed.Waves[0].Tickets) != 1 || placed.Waves[0].Tickets[0].TicketID != got.ID {
		t.Errorf("the example's ticket is not in the wave it names: %+v", placed)
	}
}

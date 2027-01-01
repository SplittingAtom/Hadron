package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// runFixture is a project with what the run tests need around it. Lanes and
// waves are made through the repositories: their REST is another ticket's.
type runFixture struct {
	ts      *testServer
	project testProject
	base    string // /api/v1/projects/{slug}
}

func newRunFixture(t *testing.T) *runFixture {
	ts := newTestServer(t)
	p := ts.newProject()
	return &runFixture{ts: ts, project: p, base: "/api/v1/projects/" + p.Slug}
}

func (f *runFixture) lane(t *testing.T, cap int) *models.Lane {
	t.Helper()
	lane := &models.Lane{Name: unique("lane"), Status: models.LaneStatusActive, AgentCap: cap}
	if err := repository.NewLaneRepo(testPool).Create(context.Background(), uuid.MustParse(f.project.ID), lane); err != nil {
		t.Fatalf("create lane: %v", err)
	}
	return lane
}

func (f *runFixture) wave(t *testing.T, lane *models.Lane) *models.Wave {
	t.Helper()
	wave := &models.Wave{Name: unique("wave")}
	if err := repository.NewWaveRepo(testPool).Create(context.Background(), lane.ID, wave); err != nil {
		t.Fatalf("create wave: %v", err)
	}
	return wave
}

// join puts a ticket in a wave: a run that names both needs them to agree.
func (f *runFixture) join(t *testing.T, wave *models.Wave, ticket string) {
	t.Helper()
	if _, err := repository.NewWaveRepo(testPool).AddTicket(context.Background(), wave.ID, uuid.MustParse(ticket), 1); err != nil {
		t.Fatalf("add ticket to wave: %v", err)
	}
}

func (f *runFixture) heartbeat(t *testing.T, lane *models.Lane) *time.Time {
	t.Helper()
	got, err := repository.NewLaneRepo(testPool).GetByID(context.Background(), uuid.MustParse(f.project.ID), lane.ID)
	if err != nil {
		t.Fatalf("read lane: %v", err)
	}
	return got.LastHeartbeatAt
}

func (f *runFixture) post(path string, body map[string]any) *apiResponse {
	return f.ts.do(http.MethodPost, f.base+path, f.project.APIKey, body)
}

func (f *runFixture) patch(path string, body map[string]any) *apiResponse {
	return f.ts.do(http.MethodPatch, f.base+path, f.project.APIKey, body)
}

func (f *runFixture) get(path string) *apiResponse {
	return f.ts.do(http.MethodGet, f.base+path, f.project.APIKey, nil)
}

// start starts a run and returns it.
func (f *runFixture) start(t *testing.T, body map[string]any) models.AgentRunView {
	t.Helper()
	var run models.AgentRunView
	f.post("/runs", body).expectStatus(t, http.StatusCreated).decodeData(t, &run)
	return run
}

// end ends a run and returns it.
func (f *runFixture) end(t *testing.T, id uuid.UUID, body map[string]any) models.AgentRunView {
	t.Helper()
	var run models.AgentRunView
	f.post("/runs/"+id.String()+"/end", body).expectStatus(t, http.StatusOK).decodeData(t, &run)
	return run
}

func (f *runFixture) list(t *testing.T, query string) ([]models.AgentRunView, int) {
	t.Helper()
	var runs []models.AgentRunView
	total := f.get("/runs"+query).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
	return runs, total
}

// cost reads a ticket's cost as the API returns it.
func (f *runFixture) cost(t *testing.T, ticket string) *models.AgentCost {
	t.Helper()
	var out struct {
		Cost *models.AgentCost `json:"cost"`
	}
	f.get("/tickets/"+ticket).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out.Cost
}

func costPartOf(in, out int64, dollars float64) models.CostPart {
	return models.CostPart{TokensIn: in, TokensOut: out, Dollars: dollars}
}

func TestRunStart(t *testing.T) {
	f := newRunFixture(t)
	lane := f.lane(t, 2)
	wave := f.wave(t, lane)
	ticket := f.ts.newTicket(f.project, "A ticket with a run")
	f.join(t, wave, ticket)
	var shown struct {
		DisplayID string `json:"display_id"`
	}
	f.get("/tickets/"+ticket).decodeData(t, &shown)

	t.Run("a run that names nothing is a running implementer with estimated figures", func(t *testing.T) {
		run := f.start(t, map[string]any{})
		if run.ID == uuid.Nil || run.Role != models.RunRoleImplementer || run.Status != models.RunStatusRunning ||
			!run.Estimated || run.LaneID != nil || run.WaveID != nil || run.TicketID != nil || run.EndedAt != nil ||
			run.StartedAt.IsZero() || run.Warning != "" {
			t.Errorf("run = %+v", run)
		}
	})

	t.Run("every field is stored, and references work as display ids", func(t *testing.T) {
		parent := f.start(t, map[string]any{"role": "chore"})
		run := f.start(t, map[string]any{
			"role": "reviewer", "model": "model-x", "label": "review of the schema",
			"lane": lane.DisplayID, "wave": wave.DisplayID, "ticket": shown.DisplayID,
			"resumed_from": parent.ID, "parent_run_id": parent.ID,
			"worktree": "/work/trees/a", "branch": "hdn-1-a", "estimated": false,
		})
		if run.Role != models.RunRoleReviewer || run.Model != "model-x" || run.Label != "review of the schema" ||
			run.LaneID == nil || *run.LaneID != lane.ID || run.WaveID == nil || *run.WaveID != wave.ID ||
			run.TicketID == nil || run.TicketID.String() != ticket ||
			run.ResumedFrom == nil || *run.ResumedFrom != parent.ID || run.ParentRunID == nil || *run.ParentRunID != parent.ID ||
			run.Worktree != "/work/trees/a" || run.Branch != "hdn-1-a" || run.Estimated {
			t.Errorf("run = %+v", run)
		}
	})

	t.Run("references work as UUIDs, and in lower case", func(t *testing.T) {
		run := f.start(t, map[string]any{"lane": lane.ID, "wave": wave.ID, "ticket": ticket})
		if run.LaneID == nil || *run.LaneID != lane.ID || run.WaveID == nil || *run.WaveID != wave.ID || run.TicketID.String() != ticket {
			t.Errorf("run = %+v", run)
		}
		run = f.start(t, map[string]any{"lane": strings.ToLower(lane.DisplayID), "ticket": strings.ToLower(shown.DisplayID)})
		if run.LaneID == nil || *run.LaneID != lane.ID || run.TicketID.String() != ticket {
			t.Errorf("run = %+v", run)
		}
	})

	t.Run("a wave alone puts the run in the wave's lane", func(t *testing.T) {
		run := f.start(t, map[string]any{"wave": wave.DisplayID})
		if run.LaneID == nil || *run.LaneID != lane.ID || run.WaveID == nil || *run.WaveID != wave.ID {
			t.Errorf("run = %+v", run)
		}
	})

	t.Run("what the request names must be the project's", func(t *testing.T) {
		other := newRunFixture(t)
		otherLane := other.lane(t, 2)
		otherWave := other.wave(t, otherLane)
		otherTicket := other.ts.newTicket(other.project, "Another project's ticket")
		otherRun := other.start(t, map[string]any{})
		secondLane := f.lane(t, 2)
		nowhere := uuid.NewString()

		cases := []struct {
			name string
			body map[string]any
			want string
		}{
			{"another project's lane", map[string]any{"lane": otherLane.ID}, "lane: no lane "},
			{"another project's lane by display id", map[string]any{"lane": otherLane.DisplayID}, "lane: no lane "},
			{"a lane number the project does not have", map[string]any{"lane": strings.Replace(lane.DisplayID, "-L1", "-L99", 1)}, "lane: no lane "},
			{"a lane that is not a lane reference", map[string]any{"lane": "the first lane"}, "lane: expected a lane's display id"},
			{"another project's wave", map[string]any{"wave": otherWave.ID}, "wave: no wave "},
			{"another project's wave by display id", map[string]any{"wave": otherWave.DisplayID}, "wave: no wave "},
			{"a wave of a lane the project does not have", map[string]any{"wave": strings.Replace(wave.DisplayID, "-L1-", "-L99-", 1)}, "wave: no wave "},
			{"a wave seq the lane does not have", map[string]any{"wave": lane.DisplayID + "-W99"}, "wave: no wave "},
			{"a wave that is not a wave reference", map[string]any{"wave": lane.DisplayID}, "wave: expected a wave's display id"},
			{"a wave of another lane", map[string]any{"lane": secondLane.DisplayID, "wave": wave.DisplayID}, "wave: " + wave.DisplayID + " is not a wave of lane " + secondLane.DisplayID},
			{"another project's ticket", map[string]any{"ticket": otherTicket}, "ticket: no ticket "},
			{"a ticket the project does not have", map[string]any{"ticket": "ZZZ-999"}, "ticket: no ticket ZZZ-999"},
			{"a ticket UUID that matches nothing", map[string]any{"ticket": nowhere}, "ticket: no ticket "},
			{"another project's run as resumed_from", map[string]any{"resumed_from": otherRun.ID}, "resumed_from: no run "},
			{"another project's run as parent_run_id", map[string]any{"parent_run_id": otherRun.ID}, "parent_run_id: no run "},
		}
		for _, c := range cases {
			msg := refusal(t, c.name, f.post("/runs", c.body))
			if !strings.HasPrefix(msg, c.want) {
				t.Errorf("%s: message = %q, want it to start %q", c.name, msg, c.want)
			}
		}
	})

	t.Run("a run cannot start on a deleted ticket", func(t *testing.T) {
		gone := f.ts.newTicket(f.project, "A ticket to delete")
		f.ts.do(http.MethodDelete, f.base+"/tickets/"+gone, f.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		resp := f.post("/runs", map[string]any{"ticket": gone}).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("code = %q, want DELETED", code)
		}
	})
}

// ac-1: role, status and the figures are checked at the boundary.
func TestRunValidation(t *testing.T) {
	f := newRunFixture(t)
	run := f.start(t, map[string]any{})
	one := "/runs/" + run.ID.String()

	cases := []struct {
		name, method, path string
		body               map[string]any
		want               string
	}{
		{"an unknown role", http.MethodPost, "/runs", map[string]any{"role": "manager"},
			`role: "manager" is not a valid run role; valid values are implementer, reviewer, chore, other`},
		{"a role that is not a string", http.MethodPost, "/runs", map[string]any{"role": 3}, "role: expected "},
		{"a status on start", http.MethodPost, "/runs", map[string]any{"status": "succeeded"}, "status: unknown field"},
		{"figures on start", http.MethodPost, "/runs", map[string]any{"tokens_in": 5}, "tokens_in: unknown field"},
		{"a parent that is not a UUID", http.MethodPost, "/runs", map[string]any{"parent_run_id": "the-parent"}, `parent_run_id: expected a run's display id (such as HDN-R12) or UUID, got "the-parent"`},
		{"estimated that is not a boolean", http.MethodPost, "/runs", map[string]any{"estimated": "no"}, "estimated: expected "},

		{"negative tokens_in on update", http.MethodPatch, one, map[string]any{"tokens_in": -1}, "tokens_in: expected a number that is zero or more"},
		{"negative tokens_out on update", http.MethodPatch, one, map[string]any{"tokens_out": -1}, "tokens_out: expected a number that is zero or more"},
		{"negative dollars on update", http.MethodPatch, one, map[string]any{"dollars": -0.01}, "dollars: expected a number that is zero or more"},
		{"tokens as a string", http.MethodPatch, one, map[string]any{"tokens_in": "1200"}, "tokens_in: expected "},
		{"tokens with a fraction", http.MethodPatch, one, map[string]any{"tokens_out": 1.5}, "tokens_out: expected an integer, got 1.5"},
		{"dollars as a string", http.MethodPatch, one, map[string]any{"dollars": "0.45"}, "dollars: expected "},
		{"more dollars than a run holds", http.MethodPatch, one, map[string]any{"dollars": 1e9}, "dollars: expected at most 99999999"},
		{"a model too long to store", http.MethodPatch, one, map[string]any{"model": strings.Repeat("m", 101)}, "model: must be 100 characters or fewer, got 101"},
		{"a label too long to store", http.MethodPost, "/runs", map[string]any{"label": strings.Repeat("l", 256)}, "label: must be 255 characters or fewer, got 256"},
		{"a status on update", http.MethodPatch, one, map[string]any{"status": "failed"}, "status: unknown field"},

		{"an end without a status", http.MethodPost, one + "/end", map[string]any{"outcome": "done"}, "status: required"},
		{"an unknown status", http.MethodPost, one + "/end", map[string]any{"status": "finished"},
			`status: "finished" is not a valid run status; valid values are running, succeeded, failed, abandoned`},
		{"ending as running", http.MethodPost, one + "/end", map[string]any{"status": "running"}, "status: a run ends as succeeded, failed or abandoned"},
		{"negative tokens_in on end", http.MethodPost, one + "/end", map[string]any{"status": "failed", "tokens_in": -5}, "tokens_in: expected a number that is zero or more"},
		{"negative dollars on end", http.MethodPost, one + "/end", map[string]any{"status": "failed", "dollars": -5}, "dollars: expected a number that is zero or more"},
		{"dollars as a string on end", http.MethodPost, one + "/end", map[string]any{"status": "failed", "dollars": "5"}, "dollars: expected "},
	}
	for _, c := range cases {
		msg := refusal(t, c.name, f.ts.do(c.method, f.base+c.path, f.project.APIKey, c.body))
		if !strings.HasPrefix(msg, c.want) {
			t.Errorf("%s: message = %q, want it to start %q", c.name, msg, c.want)
		}
	}

	// Nothing above changed or ended the run.
	runs, _ := f.list(t, "?status=running")
	if len(runs) != 1 || runs[0].TokensIn != 0 || runs[0].Dollars != 0 {
		t.Errorf("the run after the refusals: %+v", runs)
	}

	t.Run("a status that is not one is refused in the list's query", func(t *testing.T) {
		msg := refusal(t, "status=done", f.get("/runs?status=done"))
		if !strings.Contains(msg, `"done" is not a valid run status`) {
			t.Errorf("message = %q", msg)
		}
	})

	t.Run("a run the project does not have is 404", func(t *testing.T) {
		other := newRunFixture(t)
		theirs := other.start(t, map[string]any{})
		for _, id := range []string{uuid.NewString(), theirs.ID.String(), "not-a-uuid"} {
			f.patch("/runs/"+id, map[string]any{"label": "x"}).expectStatus(t, http.StatusNotFound)
			f.post("/runs/"+id+"/end", map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)
		}
	})
}

// ac-2: ending sets ended_at, status, outcome and usage, once.
func TestRunUpdateAndEnd(t *testing.T) {
	f := newRunFixture(t)
	run := f.start(t, map[string]any{"model": "model-a", "label": "first"})
	one := "/runs/" + run.ID.String()

	t.Run("an update changes only what it sends, and figures replace", func(t *testing.T) {
		var got models.AgentRunView
		f.patch(one, map[string]any{"label": "renamed", "worktree": "/w", "branch": "b", "tokens_in": 100, "tokens_out": 10, "dollars": 0.5}).
			expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Label != "renamed" || got.Model != "model-a" || got.Worktree != "/w" || got.Branch != "b" ||
			got.TokensIn != 100 || got.TokensOut != 10 || got.Dollars != 0.5 || !got.Estimated || got.Status != models.RunStatusRunning {
			t.Errorf("after the first update: %+v", got)
		}
		f.patch(one, map[string]any{"tokens_in": 250, "model": "model-b", "estimated": false}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.TokensIn != 250 || got.TokensOut != 10 || got.Dollars != 0.5 || got.Model != "model-b" || got.Estimated || got.Label != "renamed" {
			t.Errorf("after the second update: %+v", got)
		}
		// An update that sends nothing changes nothing.
		f.patch(one, map[string]any{}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.TokensIn != 250 || got.Label != "renamed" {
			t.Errorf("after an empty update: %+v", got)
		}
	})

	t.Run("ending sets the status, the outcome, ended_at and the figures it sends", func(t *testing.T) {
		before := time.Now().Add(-time.Second)
		got := f.end(t, run.ID, map[string]any{"status": "failed", "outcome": "CI never passed", "tokens_out": 99, "dollars": 1.25, "model": "model-c"})
		if got.Status != models.RunStatusFailed || got.Outcome != "CI never passed" || got.EndedAt == nil || got.EndedAt.Before(before) ||
			got.TokensIn != 250 || got.TokensOut != 99 || got.Dollars != 1.25 || got.Model != "model-c" || got.Estimated {
			t.Errorf("ended run = %+v", got)
		}
	})

	t.Run("ending twice is 409", func(t *testing.T) {
		resp := f.post(one+"/end", map[string]any{"status": "succeeded", "tokens_in": 1}).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "RUN_ENDED" {
			t.Errorf("code = %q, want RUN_ENDED", code)
		}
		if msg := resp.errorMessage(t); !strings.Contains(msg, "already ended (failed at ") {
			t.Errorf("message = %q", msg)
		}
		runs, _ := f.list(t, "")
		if len(runs) != 1 || runs[0].Status != models.RunStatusFailed || runs[0].TokensIn != 250 {
			t.Errorf("the second end changed the run: %+v", runs)
		}
	})

	t.Run("two ends at once: one wins", func(t *testing.T) {
		racing := f.start(t, map[string]any{})
		statuses := make([]int, 6)
		var wg sync.WaitGroup
		for i := range statuses {
			wg.Add(1)
			go func() {
				defer wg.Done()
				statuses[i] = f.post("/runs/"+racing.ID.String()+"/end", map[string]any{"status": "succeeded"}).Status
			}()
		}
		wg.Wait()
		ok := 0
		for _, s := range statuses {
			switch s {
			case http.StatusOK:
				ok++
			case http.StatusConflict:
			default:
				t.Errorf("status = %d", s)
			}
		}
		if ok != 1 {
			t.Errorf("%d ends succeeded, want 1: %v", ok, statuses)
		}
	})
}

// ac-3: a ticket's cost is the sum of its ended runs, by model.
func TestRunsRollUpToTicketCost(t *testing.T) {
	f := newRunFixture(t)
	ticket := f.ts.newTicket(f.project, "A ticket built by runs")

	a := f.start(t, map[string]any{"ticket": ticket, "model": "model-a", "estimated": false})
	b := f.start(t, map[string]any{"ticket": ticket, "model": "model-b", "role": "reviewer"})
	c := f.start(t, map[string]any{"ticket": ticket, "model": "model-a"})
	elsewhere := f.start(t, map[string]any{"model": "model-a"})

	// A running run costs its ticket nothing, whatever it has reported so far.
	f.patch("/runs/"+a.ID.String(), map[string]any{"tokens_in": 500, "dollars": 0.05}).expectStatus(t, http.StatusOK)
	if cost := f.cost(t, ticket); cost != nil {
		t.Fatalf("a ticket whose runs are all running has a cost: %+v", cost)
	}

	f.end(t, a.ID, map[string]any{"status": "succeeded", "tokens_in": 1000, "tokens_out": 100, "dollars": 0.1})
	want := &models.AgentCost{
		TokensIn: 1000, TokensOut: 100, Dollars: 0.1, Model: "model-a",
		Measured: costPartOf(1000, 100, 0.1),
		Reported: &models.CostSides{},
		Runs: &models.RunCost{Count: 1, Measured: costPartOf(1000, 100, 0.1), ByModel: []models.ModelCost{
			{Model: "model-a", Runs: 1, TokensIn: 1000, TokensOut: 100, Dollars: 0.1, Measured: costPartOf(1000, 100, 0.1)},
		}},
	}
	if got := f.cost(t, ticket); !reflect.DeepEqual(got, want) {
		t.Errorf("after the first run:\n got %s\nwant %s", runJSON(got), runJSON(want))
	}

	f.end(t, b.ID, map[string]any{"status": "failed", "tokens_in": 2000, "tokens_out": 200, "dollars": 0.2})
	f.end(t, c.ID, map[string]any{"status": "abandoned", "tokens_in": 30, "tokens_out": 3, "dollars": 0.03})
	// A run without a ticket costs no ticket anything.
	f.end(t, elsewhere.ID, map[string]any{"status": "succeeded", "tokens_in": 9999, "dollars": 9})

	want = &models.AgentCost{
		TokensIn: 3030, TokensOut: 303, Dollars: 0.33, Model: "model-a",
		Measured:  costPartOf(1000, 100, 0.1),
		Estimated: costPartOf(2030, 203, 0.23),
		Reported:  &models.CostSides{},
		Runs: &models.RunCost{Count: 3, Measured: costPartOf(1000, 100, 0.1), Estimated: costPartOf(2030, 203, 0.23), ByModel: []models.ModelCost{
			{Model: "model-a", Runs: 2, TokensIn: 1030, TokensOut: 103, Dollars: 0.13, Measured: costPartOf(1000, 100, 0.1), Estimated: costPartOf(30, 3, 0.03)},
			{Model: "model-b", Runs: 1, TokensIn: 2000, TokensOut: 200, Dollars: 0.2, Estimated: costPartOf(2000, 200, 0.2)},
		}},
	}
	if got := f.cost(t, ticket); !reflect.DeepEqual(got, want) {
		t.Errorf("after three runs:\n got %s\nwant %s", runJSON(got), runJSON(want))
	}

	t.Run("correcting an ended run's figures reaches the ticket", func(t *testing.T) {
		f.patch("/runs/"+b.ID.String(), map[string]any{"dollars": 0.5, "estimated": false}).expectStatus(t, http.StatusOK)
		got := f.cost(t, ticket)
		if got.Dollars != 0.63 || got.Measured != costPartOf(3000, 300, 0.6) || got.Estimated != costPartOf(30, 3, 0.03) || got.Runs.Count != 3 {
			t.Errorf("after the correction: %s", runJSON(got))
		}
		// Sending the same correction again changes nothing: the roll-up is
		// a sum over the runs, not an addition.
		f.patch("/runs/"+b.ID.String(), map[string]any{"dollars": 0.5, "estimated": false}).expectStatus(t, http.StatusOK)
		if again := f.cost(t, ticket); !reflect.DeepEqual(again, got) {
			t.Errorf("the same correction twice:\n got %s\nwant %s", runJSON(again), runJSON(got))
		}
	})

	t.Run("runs ending at the same moment are all counted", func(t *testing.T) {
		busy := f.ts.newTicket(f.project, "A ticket with many runs")
		var wg sync.WaitGroup
		for range 8 {
			run := f.start(t, map[string]any{"ticket": busy, "model": "model-a"})
			wg.Add(1)
			go func() {
				defer wg.Done()
				f.post("/runs/"+run.ID.String()+"/end", map[string]any{"status": "succeeded", "tokens_in": 10, "tokens_out": 1, "dollars": 0.01})
			}()
		}
		wg.Wait()
		got := f.cost(t, busy)
		if got == nil || got.Runs == nil || got.Runs.Count != 8 || got.TokensIn != 80 || got.TokensOut != 8 || got.Dollars != 0.08 {
			t.Errorf("cost = %s", runJSON(got))
		}
	})

	t.Run("a run of a ticket deleted meanwhile still ends", func(t *testing.T) {
		gone := f.ts.newTicket(f.project, "A ticket deleted under a run")
		run := f.start(t, map[string]any{"ticket": gone})
		f.ts.do(http.MethodDelete, f.base+"/tickets/"+gone, f.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		if got := f.end(t, run.ID, map[string]any{"status": "abandoned", "tokens_in": 5}); got.Status != models.RunStatusAbandoned {
			t.Errorf("run = %+v", got)
		}
	})
}

func runJSON(v any) string {
	out, _ := json.Marshal(v)
	return string(out)
}

// Cost reports and runs on one ticket both count, and neither overwrites the
// other, in whichever order they arrive.
func TestCostReportsAndRunsBothCount(t *testing.T) {
	f := newRunFixture(t)
	report := func(t *testing.T, ticket string, body map[string]any) *models.AgentCost {
		t.Helper()
		var out struct {
			Cost *models.AgentCost `json:"cost"`
		}
		f.post("/tickets/"+ticket+"/cost", body).expectStatus(t, http.StatusOK).decodeData(t, &out)
		return out.Cost
	}

	t.Run("reports first, then a run, then another report", func(t *testing.T) {
		ticket := f.ts.newTicket(f.project, "Reported, then run")
		report(t, ticket, map[string]any{"tokens_in": 1000, "tokens_out": 100, "dollars": 1, "model": "model-r"})
		report(t, ticket, map[string]any{"tokens_in": 10, "tokens_out": 1, "dollars": 0.5, "estimated": false})

		run := f.start(t, map[string]any{"ticket": ticket, "model": "model-a", "estimated": false})
		f.end(t, run.ID, map[string]any{"status": "succeeded", "tokens_in": 200, "tokens_out": 20, "dollars": 2})

		runs := &models.RunCost{Count: 1, Measured: costPartOf(200, 20, 2), ByModel: []models.ModelCost{
			{Model: "model-a", Runs: 1, TokensIn: 200, TokensOut: 20, Dollars: 2, Measured: costPartOf(200, 20, 2)},
		}}
		want := &models.AgentCost{
			TokensIn: 1210, TokensOut: 121, Dollars: 3.5, Model: "model-a",
			Measured: costPartOf(210, 21, 2.5), Estimated: costPartOf(1000, 100, 1),
			Reported: &models.CostSides{Measured: costPartOf(10, 1, 0.5), Estimated: costPartOf(1000, 100, 1)},
			Runs:     runs,
		}
		if got := f.cost(t, ticket); !reflect.DeepEqual(got, want) {
			t.Errorf("after the run:\n got %s\nwant %s", runJSON(got), runJSON(want))
		}

		// A report after the run adds to what was reported, not to the runs.
		got := report(t, ticket, map[string]any{"tokens_in": 5, "tokens_out": 5, "dollars": 0.25})
		want = &models.AgentCost{
			TokensIn: 1215, TokensOut: 126, Dollars: 3.75, Model: "model-a",
			Measured: costPartOf(210, 21, 2.5), Estimated: costPartOf(1005, 105, 1.25),
			Reported: &models.CostSides{Measured: costPartOf(10, 1, 0.5), Estimated: costPartOf(1005, 105, 1.25)},
			Runs:     runs,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("after a later report:\n got %s\nwant %s", runJSON(got), runJSON(want))
		}

		// A second run recomputes the runs and keeps every report.
		second := f.start(t, map[string]any{"ticket": ticket})
		f.end(t, second.ID, map[string]any{"status": "succeeded", "tokens_in": 1, "tokens_out": 1, "dollars": 1})
		got = f.cost(t, ticket)
		if got.Dollars != 4.75 || *got.Reported != *want.Reported || got.Runs.Count != 2 ||
			got.Measured != costPartOf(210, 21, 2.5) || got.Estimated != costPartOf(1006, 106, 2.25) {
			t.Errorf("after a second run: %s", runJSON(got))
		}
	})

	t.Run("a cost stored before the split counts as reported and estimated", func(t *testing.T) {
		ticket := f.ts.newTicket(f.project, "An old cost")
		if _, err := testPool.Exec(context.Background(),
			`UPDATE tickets SET cost = '{"tokens_in": 70, "tokens_out": 7, "dollars": 0.7, "model": "old"}' WHERE id = $1`, ticket); err != nil {
			t.Fatal(err)
		}
		run := f.start(t, map[string]any{"ticket": ticket})
		f.end(t, run.ID, map[string]any{"status": "succeeded", "tokens_in": 30, "tokens_out": 3, "dollars": 0.3})
		got := f.cost(t, ticket)
		if got.Dollars != 1 || got.TokensIn != 100 || got.Model != "old" || got.Estimated != costPartOf(100, 10, 1) ||
			got.Reported.Estimated != costPartOf(70, 7, 0.7) || got.Runs.Estimated != costPartOf(30, 3, 0.3) {
			t.Errorf("cost = %s", runJSON(got))
		}
	})

	// ac-4: a ticket without runs is stored and answered exactly as before.
	t.Run("a ticket without runs keeps the cost shape it had", func(t *testing.T) {
		ticket := f.ts.newTicket(f.project, "Reported only")
		report(t, ticket, map[string]any{"tokens_in": 1000, "tokens_out": 100, "dollars": 0.1, "model": "model-a", "estimated": false})
		report(t, ticket, map[string]any{"tokens_in": 500, "tokens_out": 50, "dollars": 1.5})
		// A run on another ticket, and a run of this ticket that has not
		// ended, change nothing here.
		f.start(t, map[string]any{"ticket": ticket})

		var stored string
		if err := testPool.QueryRow(context.Background(), `SELECT cost::text FROM tickets WHERE id = $1`, ticket).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(stored), &fields); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"reported", "runs"} {
			if _, has := fields[name]; has {
				t.Errorf("the stored cost of a ticket without ended runs has %q: %s", name, stored)
			}
		}
		want := &models.AgentCost{
			TokensIn: 1500, TokensOut: 150, Dollars: 1.6, Model: "model-a",
			Measured: costPartOf(1000, 100, 0.1), Estimated: costPartOf(500, 50, 1.5),
		}
		if got := f.cost(t, ticket); !reflect.DeepEqual(got, want) {
			t.Errorf("cost:\n got %s\nwant %s", runJSON(got), runJSON(want))
		}
	})

	// What the web UI and analytics read: the top-level totals and the split.
	t.Run("analytics sums reports and runs", func(t *testing.T) {
		g := newRunFixture(t)
		ticket := g.ts.newTicket(g.project, "Counted in analytics")
		g.post("/tickets/"+ticket+"/cost", map[string]any{"tokens_in": 100, "tokens_out": 0, "dollars": 1}).expectStatus(t, http.StatusOK)
		run := g.start(t, map[string]any{"ticket": ticket, "estimated": false})
		g.end(t, run.ID, map[string]any{"status": "succeeded", "tokens_in": 50, "tokens_out": 50, "dollars": 2})

		var analytics struct {
			Overview struct {
				TotalCost float64 `json:"total_cost"`
				Split     struct {
					Measured  float64 `json:"measured"`
					Estimated float64 `json:"estimated"`
				} `json:"total_cost_split"`
				TotalTokens int64 `json:"total_tokens"`
			} `json:"overview"`
		}
		g.get("/analytics").expectStatus(t, http.StatusOK).decodeData(t, &analytics)
		summary := analytics.Overview
		if summary.TotalCost != 3 || summary.Split.Measured != 2 || summary.Split.Estimated != 1 || summary.TotalTokens != 200 {
			t.Errorf("analytics = %+v", summary)
		}
	})
}

// ac-5: the list filters by status and lane, and says how long a run has run.
func TestRunList(t *testing.T) {
	f := newRunFixture(t)
	laneA, laneB := f.lane(t, 5), f.lane(t, 5)
	waveA := f.wave(t, laneA)
	ticket := f.ts.newTicket(f.project, "A ticket in the list")
	f.join(t, waveA, ticket)

	inA := f.start(t, map[string]any{"lane": laneA.DisplayID, "label": "running in A"})
	inWave := f.start(t, map[string]any{"wave": waveA.DisplayID, "ticket": ticket, "label": "ended in A's wave"})
	inB := f.start(t, map[string]any{"lane": laneB.DisplayID, "label": "running in B"})
	loose := f.start(t, map[string]any{"label": "ended, no lane"})
	f.end(t, inWave.ID, map[string]any{"status": "succeeded"})
	f.end(t, loose.ID, map[string]any{"status": "failed"})

	// Put the running run's start in the past, to see its duration grow.
	if _, err := testPool.Exec(context.Background(),
		`UPDATE agent_runs SET started_at = NOW() - INTERVAL '90 minutes' WHERE id = $1`, inA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(),
		`UPDATE agent_runs SET started_at = ended_at - INTERVAL '10 minutes' WHERE id = $1`, inWave.ID); err != nil {
		t.Fatal(err)
	}

	labels := func(runs []models.AgentRunView) map[string]bool {
		out := map[string]bool{}
		for _, r := range runs {
			out[r.Label] = true
		}
		return out
	}
	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"running in A", "ended in A's wave", "running in B", "ended, no lane"}},
		{"?status=running", []string{"running in A", "running in B"}},
		{"?status=succeeded", []string{"ended in A's wave"}},
		{"?status=failed", []string{"ended, no lane"}},
		{"?status=abandoned", nil},
		{"?lane=" + laneA.DisplayID, []string{"running in A", "ended in A's wave"}},
		{"?lane=" + laneA.ID.String(), []string{"running in A", "ended in A's wave"}},
		{"?lane=" + laneB.DisplayID, []string{"running in B"}},
		{"?status=running&lane=" + laneA.DisplayID, []string{"running in A"}},
		{"?status=succeeded&lane=" + laneB.DisplayID, nil},
		{"?wave=" + waveA.DisplayID, []string{"ended in A's wave"}},
		{"?ticket=" + ticket, []string{"ended in A's wave"}},
	}
	for _, c := range cases {
		runs, total := f.list(t, c.query)
		got := labels(runs)
		if total != len(c.want) || len(got) != len(c.want) {
			t.Errorf("GET /runs%s: total %d, runs %v, want %v", c.query, total, got, c.want)
			continue
		}
		for _, label := range c.want {
			if !got[label] {
				t.Errorf("GET /runs%s: runs %v, want %v", c.query, got, c.want)
			}
		}
	}

	t.Run("a running run carries its duration so far, an ended one how long it ran", func(t *testing.T) {
		runs, _ := f.list(t, "?lane="+laneA.DisplayID)
		for _, r := range runs {
			switch r.ID {
			case inA.ID:
				if r.Status != models.RunStatusRunning || r.DurationSeconds < 90*60 || r.DurationSeconds > 90*60+60 {
					t.Errorf("running run: status %s, duration %d", r.Status, r.DurationSeconds)
				}
			case inWave.ID:
				if r.DurationSeconds != 10*60 {
					t.Errorf("ended run: duration %d, want 600", r.DurationSeconds)
				}
			}
		}
		// The field is there for a run that has only just started, too.
		var raw []map[string]any
		f.get("/runs?lane="+laneB.DisplayID).decodeItems(t, &raw)
		if _, has := raw[0]["duration_seconds"]; !has || raw[0]["id"] != inB.ID.String() {
			t.Errorf("run = %v", raw[0])
		}
	})

	t.Run("pages", func(t *testing.T) {
		runs, total := f.list(t, "?per_page=3&page=2")
		if total != 4 || len(runs) != 1 {
			t.Errorf("page 2 of 3 per page: %d runs of %d", len(runs), total)
		}
	})

	t.Run("a filter that names what the project does not have is refused", func(t *testing.T) {
		for query, want := range map[string]string{
			"?lane=ZZZ-L1":              "lane: no lane ZZZ-L1",
			"?lane=first":               "lane: expected a lane's display id",
			"?wave=" + uuid.NewString(): "wave: no wave ",
			"?ticket=ZZZ-1":             "ticket: no ticket ZZZ-1",
		} {
			if msg := refusal(t, query, f.get("/runs"+query)); !strings.HasPrefix(msg, want) {
				t.Errorf("GET /runs%s: message = %q", query, msg)
			}
		}
	})

	t.Run("another project's runs are not listed", func(t *testing.T) {
		other := newRunFixture(t)
		if runs, total := other.list(t, ""); total != 0 || len(runs) != 0 {
			t.Errorf("a new project lists %d runs", total)
		}
	})
}

// Starting, updating or ending a run in a lane is a heartbeat of the lane.
func TestRunIsALaneHeartbeat(t *testing.T) {
	f := newRunFixture(t)
	lane := f.lane(t, 5)
	if hb := f.heartbeat(t, lane); hb != nil {
		t.Fatalf("a new lane has a heartbeat: %v", hb)
	}
	stale := func(t *testing.T) {
		t.Helper()
		if _, err := testPool.Exec(context.Background(),
			`UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '3 hours' WHERE id = $1`, lane.ID); err != nil {
			t.Fatal(err)
		}
	}
	fresh := func(t *testing.T, after string) {
		t.Helper()
		if hb := f.heartbeat(t, lane); hb == nil || time.Since(*hb) > time.Minute {
			t.Errorf("after %s the lane's heartbeat is %v", after, hb)
		}
	}

	run := f.start(t, map[string]any{"lane": lane.DisplayID})
	fresh(t, "a start")
	stale(t)
	f.patch("/runs/"+run.ID.String(), map[string]any{"tokens_in": 1}).expectStatus(t, http.StatusOK)
	fresh(t, "an update")
	stale(t)
	f.end(t, run.ID, map[string]any{"status": "succeeded"})
	fresh(t, "an end")

	// A refused end is not a heartbeat.
	stale(t)
	f.post("/runs/"+run.ID.String()+"/end", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusConflict)
	if hb := f.heartbeat(t, lane); hb == nil || time.Since(*hb) < time.Hour {
		t.Errorf("a refused end moved the heartbeat to %v", hb)
	}
}

// Starting a run at the agent cap succeeds with a warning and a cap_exceeded
// entry in the lane's log.
func TestRunStartAtTheAgentCap(t *testing.T) {
	f := newRunFixture(t)
	lane := f.lane(t, 2)
	capEntries := func(t *testing.T) []models.LaneLogEntry {
		t.Helper()
		entries, _, err := repository.NewLaneLogRepo(testPool).ListByLane(context.Background(), lane.ID,
			[]models.LaneLogKind{models.LaneLogKindCapExceeded}, models.DefaultPagination())
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}

	first := f.start(t, map[string]any{"lane": lane.DisplayID})
	second := f.start(t, map[string]any{"lane": lane.DisplayID})
	if first.Warning != "" || second.Warning != "" || len(capEntries(t)) != 0 {
		t.Fatalf("runs within the cap were warned about: %q, %q", first.Warning, second.Warning)
	}

	third := f.start(t, map[string]any{"lane": lane.DisplayID, "label": "one too many"})
	if third.Status != models.RunStatusRunning || third.Warning != "over agent cap 3/2 in lane "+lane.DisplayID {
		t.Errorf("third run: status %s, warning %q", third.Status, third.Warning)
	}
	entries := capEntries(t)
	if len(entries) != 1 || entries[0].Message != "Run started over agent cap 3/2 in lane "+lane.DisplayID+": the lane already had 2 running" {
		t.Fatalf("cap_exceeded entries = %+v", entries)
	}

	// An ended run frees its place.
	f.end(t, first.ID, map[string]any{"status": "succeeded"})
	f.end(t, third.ID, map[string]any{"status": "succeeded"})
	if again := f.start(t, map[string]any{"lane": lane.DisplayID}); again.Warning != "" {
		t.Errorf("a run within the cap again was warned about: %q", again.Warning)
	}
	if len(capEntries(t)) != 1 {
		t.Errorf("cap_exceeded entries = %d, want 1", len(capEntries(t)))
	}
}

// A run's answers name its lane, wave and ticket by display id as well as by
// UUID, so a client can print them without reading each record.
func TestRunDisplayIDs(t *testing.T) {
	f := newRunFixture(t)
	lane := f.lane(t, 5)
	wave := f.wave(t, lane)
	ticket := f.ts.newTicket(f.project, "A ticket with a run")
	f.join(t, wave, ticket)
	ticketName := f.ts.ticketDisplayID(f.project, ticket)

	check := func(what string, run models.AgentRunView) {
		t.Helper()
		if run.LaneDisplayID != lane.DisplayID || run.WaveDisplayID != wave.DisplayID || run.TicketDisplayID != ticketName {
			t.Errorf("%s: lane %q, wave %q, ticket %q; want %s, %s, %s", what,
				run.LaneDisplayID, run.WaveDisplayID, run.TicketDisplayID, lane.DisplayID, wave.DisplayID, ticketName)
		}
	}
	started := f.start(t, map[string]any{"wave": wave.ID.String(), "ticket": ticket})
	check("start", started)

	var patched models.AgentRunView
	f.patch("/runs/"+started.ID.String(), map[string]any{"label": "named"}).expectStatus(t, http.StatusOK).decodeData(t, &patched)
	check("update", patched)
	check("end", f.end(t, started.ID, map[string]any{"status": "succeeded"}))

	loose := f.start(t, map[string]any{"label": "no lane"})
	if loose.LaneDisplayID != "" || loose.WaveDisplayID != "" || loose.TicketDisplayID != "" {
		t.Errorf("a run with no lane, wave or ticket names some: %+v", loose)
	}

	runs, _ := f.list(t, "")
	if len(runs) != 2 {
		t.Fatalf("listed %d runs, want 2", len(runs))
	}
	for _, run := range runs {
		if run.ID == started.ID {
			check("list", run)
		} else if run.LaneDisplayID != "" || run.TicketDisplayID != "" {
			t.Errorf("list: the run with no lane names one: %+v", run)
		}
	}

	// The raw answer carries the three fields by these names.
	raw := f.get("/runs?ticket="+ticketName).expectStatus(t, http.StatusOK)
	for _, field := range []string{`"lane_display_id":"` + lane.DisplayID + `"`, `"wave_display_id":"` + wave.DisplayID + `"`, `"ticket_display_id":"` + ticketName + `"`} {
		if !strings.Contains(string(raw.Body), field) {
			t.Errorf("GET /runs has no %s in %s", field, raw.Body)
		}
	}
}

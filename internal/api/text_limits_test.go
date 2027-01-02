package api_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

// columnFields says for every column with a length limit which request fields
// are stored in it. One that holds no text a caller writes says why instead.
var columnFields = map[string]struct {
	in  []any // zero values of the requests
	as  string
	why string
}{
	"agent_runs.branch": {as: "branch", in: []any{models.StartRunRequest{}, models.UpdateRunRequest{}}},
	"agent_runs.label":  {as: "label", in: []any{models.StartRunRequest{}, models.UpdateRunRequest{}}},
	"agent_runs.model":  {as: "model", in: []any{models.StartRunRequest{}, models.UpdateRunRequest{}, models.EndRunRequest{}}},
	"agent_runs.role":   {why: enumColumn},
	"agent_runs.status": {why: enumColumn},

	"benchmarks.area":                 {as: "area", in: []any{models.CreateBenchmarkRequest{}, models.UpdateBenchmarkRequest{}}},
	"benchmarks.better":               {why: enumColumn},
	"benchmarks.created_by":           {as: "agent_id", in: []any{models.BenchmarkApproval{}}},
	"benchmarks.key":                  {as: "key", in: []any{models.CreateBenchmarkRequest{}}},
	"benchmarks.kind":                 {why: enumColumn},
	"benchmarks.name":                 {as: "name", in: []any{models.CreateBenchmarkRequest{}, models.UpdateBenchmarkRequest{}}},
	"benchmarks.target_approved_by":   {as: "approved_by", in: []any{models.BenchmarkApproval{}}},
	"benchmarks.target_tightened_by":  {as: "agent_id", in: []any{models.BenchmarkApproval{}}},
	"benchmarks.unit":                 {as: "unit", in: []any{models.CreateBenchmarkRequest{}}},
	"benchmark_baselines.environment": {as: "environment", in: []any{models.SetBenchmarkBaselineRequest{}, models.SendBenchmarkRunRequest{}}},
	"benchmark_changes.approved_by":   {as: "approved_by", in: []any{models.BenchmarkApproval{}}},
	"benchmark_changes.entered_by":    {as: "agent_id", in: []any{models.BenchmarkApproval{}, models.SendBenchmarkRunRequest{}}},
	"benchmark_changes.environment":   {as: "environment", in: []any{models.SetBenchmarkBaselineRequest{}, models.SendBenchmarkRunRequest{}}},
	"benchmark_changes.field":         {why: enumColumn},
	"benchmark_results.data_of":       {why: "service.checkResult; see TestARunThatCannotBeUsedIsRefusedWhole"},
	"benchmark_runs.environment":      {as: "environment", in: []any{models.SendBenchmarkRunRequest{}}},
	"benchmark_runs.run_key":          {as: "run_key", in: []any{models.SendBenchmarkRunRequest{}}},
	"benchmark_runs.sent_by":          {as: "agent_id", in: []any{models.SendBenchmarkRunRequest{}}},
	"benchmark_runs.version":          {as: "version", in: []any{models.SendBenchmarkRunRequest{}}},
	"benchmark_runs.void_approved_by": {as: "approved_by", in: []any{models.VoidBenchmarkRunRequest{}}},
	"benchmark_runs.voided_by":        {as: "agent_id", in: []any{models.VoidBenchmarkRunRequest{}}},

	"decisions.asked_by":              {as: "agent_id", in: []any{models.CreateDecisionRequest{}}},
	"decisions.benchmark_environment": {as: "benchmark_environment", in: []any{models.CreateDecisionRequest{}}},
	"benchmark_flags.accepted_by":     {why: personColumn},
	"benchmark_flags.environment":     {why: "copied from benchmark_runs.environment"},
	"gates.version":                   {as: "version", in: []any{models.SubmitGateRequest{}}},
	"decisions.decided_by":            {as: "decided_by", in: []any{models.CreateDecisionRequest{}, models.AnswerDecisionRequest{}}},
	"decisions.key":                   {as: "key", in: []any{models.CreateDecisionRequest{}}},
	"decisions.recorded_by":           {as: "agent_id", in: []any{models.CreateDecisionRequest{}, models.AnswerDecisionRequest{}}},

	"deploys.commit_sha":  {as: "commit_sha", in: []any{models.StartDeployRequest{}, models.FinishDeployRequest{}}},
	"deploys.environment": {as: "environment", in: []any{models.StartDeployRequest{}}},
	"deploys.started_by":  {as: "agent_id", in: []any{models.StartDeployRequest{}}},
	"deploys.status":      {why: enumColumn},
	"deploys.version":     {as: "version", in: []any{models.StartDeployRequest{}, models.FinishDeployRequest{}}},

	"execution_log.event_type": {as: "event_type", in: []any{models.AppendLogRequest{}}},
	"execution_log.kind":       {why: enumColumn},

	"gate_acceptance_items.created_by": {as: "agent_id", in: []any{models.AddAcceptanceItemRequest{}}},
	"gate_acceptance_marks.marked_by":  {why: personColumn},
	"gate_acceptance_marks.result":     {why: enumColumn},
	"gate_items.created_by":            {as: "agent_id", in: []any{models.AddGateItemRequest{}}},
	"gate_items.kind":                  {why: enumColumn},
	"gate_items.resolved_by":           {as: "agent_id", in: []any{models.UpdateGateItemRequest{}}},
	"gate_items.state":                 {why: enumColumn},
	"gates.created_by":                 {as: "agent_id", in: []any{models.CreateGateRequest{}}},
	"gates.decided_by":                 {why: personColumn},
	"gates.status":                     {why: enumColumn},
	"gates.submitted_by":               {as: "agent_id", in: []any{models.SubmitGateRequest{}, models.WithdrawGateRequest{}}},
	"gates.title":                      {as: "title", in: []any{models.CreateGateRequest{}}},

	"lane_log.kind":     {why: enumColumn},
	"lanes.coordinator": {as: "coordinator", in: []any{models.CreateLaneRequest{}, models.UpdateLaneRequest{}}},
	"lanes.name":        {as: "name", in: []any{models.CreateLaneRequest{}, models.UpdateLaneRequest{}}},
	"lanes.status":      {why: enumColumn},
	"waves.name":        {as: "name", in: []any{models.CreateWaveRequest{}, models.UpdateWaveRequest{}}},
	"waves.status":      {why: enumColumn},

	"project_api_keys.agent_id":   {as: "agent_id", in: []any{models.CreateAPIKeyRequest{}}},
	"project_api_keys.key_hash":   {why: serverColumn},
	"project_api_keys.key_prefix": {why: serverColumn},
	"project_api_keys.name":       {as: "name", in: []any{models.CreateAPIKeyRequest{}}},
	"project_api_keys.role":       {why: enumColumn},

	"project_memories.author":                {as: "author", in: []any{models.CreateMemoryRequest{}}},
	"project_memories.change":                {why: enumColumn},
	"project_memories.changed_by":            {as: "agent_id", in: []any{models.UpdateMemoryRequest{}, models.NoteActionRequest{}}},
	"project_memories.removal_reason":        {why: enumColumn},
	"project_memories.status":                {why: enumColumn},
	"project_memories.type":                  {why: enumColumn},
	"project_memory_versions.change":         {why: enumColumn},
	"project_memory_versions.changed_by":     {as: "agent_id", in: []any{models.UpdateMemoryRequest{}, models.NoteActionRequest{}}},
	"project_memory_versions.removal_reason": {why: enumColumn},
	"project_memory_versions.status":         {why: enumColumn},
	"project_memory_versions.type":           {why: enumColumn},

	"projects.code":           {why: "models.ValidProjectCode takes ten characters at most"},
	"projects.default_branch": {as: "default_branch", in: []any{models.CreateProjectRequest{}, models.UpdateProjectRequest{}}},
	"projects.name":           {as: "name", in: []any{models.CreateProjectRequest{}, models.UpdateProjectRequest{}}},
	"projects.repository":     {as: "repository", in: []any{models.CreateProjectRequest{}, models.UpdateProjectRequest{}}},
	"projects.slug":           {as: "slug", in: []any{models.CreateProjectRequest{}}},
	"sub_projects.name":       {as: "name", in: []any{models.CreateSubProjectRequest{}, models.UpdateSubProjectRequest{}}},
	"sub_projects.path":       {as: "path", in: []any{models.CreateSubProjectRequest{}, models.UpdateSubProjectRequest{}}},
	"sub_projects.slug":       {as: "slug", in: []any{models.CreateSubProjectRequest{}}},

	"schema_migrations.version": {why: serverColumn},

	"specs.approved_by": {as: "approved_by", in: []any{models.TransitionSpecRequest{}}},
	"specs.author":      {as: "author", in: []any{models.CreateSpecRequest{}}},
	"specs.deleted_by":  {why: "the agent_id parameter; service.CheckActor"},
	"specs.title":       {as: "title", in: []any{models.CreateSpecRequest{}, models.UpdateSpecRequest{}}},

	"ticket_events.dedupe_key": {why: serverColumn},
	"ticket_events.source":     {why: enumColumn},
	"ticket_events.type":       {why: enumColumn},
	"ticket_links.link_type":   {why: enumColumn},

	"tickets.agent_provider":   {as: "agent_provider", in: []any{models.ClaimTicketRequest{}}},
	"tickets.assigned_to":      {as: "agent_id", in: []any{models.ClaimTicketRequest{}}},
	"tickets.branch":           {as: "branch", in: []any{models.CompleteTicketRequest{}, models.PROpenedData{}}},
	"tickets.closed_by":        {as: "agent_id", in: []any{models.TransitionTicketRequest{}, models.BulkTransitionRequest{}, models.BulkCloseRequest{}}},
	"tickets.commit_sha":       {as: "commit_sha", in: []any{models.CompleteTicketRequest{}, models.MergedData{}}},
	"tickets.deleted_by":       {why: "the agent_id parameter; service.CheckActor"},
	"tickets.display_id":       {why: serverColumn},
	"tickets.git_issue_url":    {why: "nothing writes it"},
	"tickets.idempotency_key":  {as: "idempotency_key", in: []any{models.CreateTicketRequest{}}},
	"tickets.pull_request_url": {as: "pr_url", in: []any{models.CompleteTicketRequest{}, models.PROpenedData{}}},
	"tickets.repository":       {as: "repository", in: []any{models.CreateTicketRequest{}, models.UpdateTicketRequest{}}},
	"tickets.reviewer":         {as: "reviewer", in: []any{models.UpdateTicketRequest{}}},
	"tickets.target_branch":    {as: "target_branch", in: []any{models.CreateTicketRequest{}, models.UpdateTicketRequest{}}},
	"tickets.title":            {as: "title", in: []any{models.CreateTicketRequest{}, models.UpdateTicketRequest{}}},
}

const (
	enumColumn   = "one of a closed list of values"
	personColumn = "the name of a key or a person, which is shorter"
	serverColumn = "the server writes it"
)

// The limit of a request's field is the width of the column it is stored in,
// and no column with a width is without one.
func TestTextLimitsAreTheColumns(t *testing.T) {
	newTestServer(t)
	rows, err := testPool.Query(context.Background(), `
		SELECT table_name || '.' || column_name, character_maximum_length FROM information_schema.columns
		 WHERE table_schema = current_schema() AND character_maximum_length IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var column string
		var width int
		if err := rows.Scan(&column, &width); err != nil {
			t.Fatal(err)
		}
		seen++
		fields, listed := columnFields[column]
		if !listed {
			t.Errorf("%s holds %d characters and is not in columnFields: give the request fields stored in it a max tag", column, width)
			continue
		}
		for _, request := range fields.in {
			of := reflect.TypeOf(request)
			found := false
			for i := range of.NumField() {
				name, _, _ := strings.Cut(of.Field(i).Tag.Get("json"), ",")
				if name != fields.as {
					continue
				}
				found = true
				if got := of.Field(i).Tag.Get("max"); got != strconv.Itoa(width) {
					t.Errorf("%s.%s has max %q, and %s holds %d", of.Name(), name, got, column, width)
				}
			}
			if !found {
				t.Errorf("%s has no field %s", of.Name(), fields.as)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if seen != len(columnFields) {
		t.Errorf("the database has %d columns with a width, and columnFields lists %d", seen, len(columnFields))
	}
}

// Every text that can be too long for its column is refused with 400, the
// field and the limit, and one that just fits is taken. The letter is two
// bytes long, so a limit counted in bytes fails here.
func TestTextLimits(t *testing.T) {
	f := newLaneFixture(t)
	letters := func(n int) string { return strings.Repeat("é", n) }
	// with is body with one field set.
	with := func(body map[string]any, field string, value any) map[string]any {
		out := map[string]any{field: value}
		for k, v := range body {
			if k != field {
				out[k] = v
			}
		}
		return out
	}
	type made struct {
		ID string `json:"id"`
	}
	create := func(path string, body map[string]any) string {
		t.Helper()
		var out made
		f.do(http.MethodPost, path, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out.ID
	}
	ticket := func() string { return f.ticket(t, unique("Limits"), map[string]any{"status": "ready"}).ID }
	claimed := func() string {
		id := ticket()
		f.do(http.MethodPost, "/tickets/"+id+"/claim", map[string]any{"agent_id": "a"}).expectStatus(t, http.StatusOK)
		return id
	}

	text := map[string]any{"title": "T", "description": "D"}
	spec := map[string]any{"title": "T", "description": "D", "author": "a"}
	lane := f.startedLane(t, "Limits")
	wave := f.wave(t, lane.ID, "W")
	plainTicket, specID := ticket(), create("/specs", spec)
	run := create("/runs", map[string]any{})
	gate := f.gate(t, lane.ID, "G")
	item := f.item(t, gate.ID, map[string]any{"text": "I"})
	create("/sub-projects", map[string]any{"name": "S", "slug": "limits"})

	fixed := func(path string) func() string { return func() string { return path } }
	for _, tc := range []struct {
		method string
		path   func() string
		body   map[string]any
		field  string
		max    int
		// The letters fit and are still no slug.
		refusedOnly bool
	}{
		{method: "POST", path: fixed("/tickets"), body: text, field: "title", max: 500},
		{method: "POST", path: fixed("/tickets"), body: text, field: "target_branch", max: 100},
		{method: "POST", path: fixed("/tickets"), body: text, field: "repository", max: 500},
		{method: "POST", path: fixed("/tickets"), body: text, field: "idempotency_key", max: 255},
		{method: "PATCH", path: fixed("/tickets/" + plainTicket), field: "title", max: 500},
		{method: "PATCH", path: fixed("/tickets/" + plainTicket), field: "target_branch", max: 100},
		{method: "PATCH", path: fixed("/tickets/" + plainTicket), field: "repository", max: 500},
		{method: "PATCH", path: fixed("/tickets/" + plainTicket), field: "reviewer", max: 255},
		{method: "POST", path: func() string { return "/tickets/" + ticket() + "/claim" }, field: "agent_id", max: 255},
		{method: "POST", path: func() string { return "/tickets/" + ticket() + "/claim" }, field: "agent_provider", max: 100},
		{method: "POST", path: func() string { return "/tickets/" + ticket() + "/transition" }, body: map[string]any{"status": "cancelled", "reason": "r"}, field: "agent_id", max: 255},
		{method: "POST", path: func() string { return "/tickets/" + claimed() + "/complete" }, body: map[string]any{"summary": "s"}, field: "branch", max: 255},
		{method: "POST", path: func() string { return "/tickets/" + claimed() + "/complete" }, body: map[string]any{"summary": "s"}, field: "pr_url", max: 500},
		{method: "POST", path: func() string { return "/tickets/" + claimed() + "/complete" }, body: map[string]any{"summary": "s"}, field: "commit_sha", max: 64},
		{method: "POST", path: fixed("/tickets/" + plainTicket + "/log"), body: map[string]any{"message": "m"}, field: "event_type", max: 50},

		{method: "POST", path: fixed("/specs"), body: spec, field: "title", max: 500},
		{method: "POST", path: fixed("/specs"), body: spec, field: "author", max: 255},
		{method: "PATCH", path: fixed("/specs/" + specID), field: "title", max: 500},

		{method: "PATCH", path: fixed(""), field: "name", max: 255},
		{method: "PATCH", path: fixed(""), field: "repository", max: 500},
		{method: "PATCH", path: fixed(""), field: "default_branch", max: 100},
		{method: "POST", path: fixed("/sub-projects"), body: map[string]any{"name": "S", "slug": "long-name"}, field: "name", max: 255},
		{method: "POST", path: fixed("/sub-projects"), body: map[string]any{"name": "S", "slug": "long-path"}, field: "path", max: 500},
		{method: "POST", path: fixed("/sub-projects"), body: map[string]any{"name": "S"}, field: "slug", max: 100, refusedOnly: true},
		{method: "PATCH", path: fixed("/sub-projects/limits"), field: "name", max: 255},
		{method: "PATCH", path: fixed("/sub-projects/limits"), field: "path", max: 500},

		{method: "POST", path: fixed("/keys"), field: "name", max: 100},
		{method: "POST", path: fixed("/keys"), body: map[string]any{"name": "labelled"}, field: "agent_id", max: 100},
		{method: "POST", path: fixed("/memories"), body: map[string]any{"body": "b"}, field: "author", max: 255},

		{method: "POST", path: fixed("/decisions"), body: map[string]any{"key": "K-1", "question": "q", "ticket_id": plainTicket}, field: "agent_id", max: 255},
		{method: "POST", path: fixed("/decisions"), body: map[string]any{"key": "K-2", "question": "q", "ticket_id": plainTicket, "chosen": "c"}, field: "decided_by", max: 255},
		{method: "POST", path: fixed("/decisions"), body: map[string]any{"key": "K-3", "ticket_id": plainTicket}, field: "question", max: 4000},
		{method: "POST", path: fixed("/decisions/K-1/answer"), body: map[string]any{"chosen": "c"}, field: "decided_by", max: 255},

		{method: "POST", path: fixed("/lanes"), field: "name", max: 255},
		{method: "POST", path: fixed("/lanes"), body: map[string]any{"name": "L"}, field: "coordinator", max: 255},
		{method: "PATCH", path: fixed("/lanes/" + lane.ID), field: "name", max: 255},
		{method: "PATCH", path: fixed("/lanes/" + lane.ID), field: "coordinator", max: 255},
		{method: "POST", path: fixed("/lanes/" + lane.ID + "/waves"), field: "name", max: 255},
		{method: "PATCH", path: fixed("/waves/" + wave.ID), field: "name", max: 255},

		{method: "POST", path: fixed("/runs"), field: "model", max: 100},
		{method: "POST", path: fixed("/runs"), field: "label", max: 255},
		{method: "POST", path: fixed("/runs"), field: "branch", max: 255},
		{method: "PATCH", path: fixed("/runs/" + run), field: "model", max: 100},
		{method: "PATCH", path: fixed("/runs/" + run), field: "label", max: 255},
		{method: "PATCH", path: fixed("/runs/" + run), field: "branch", max: 255},
		{method: "POST", path: fixed("/runs/" + run + "/end"), body: map[string]any{"status": "succeeded"}, field: "model", max: 100},

		{method: "POST", path: func() string { return "/lanes/" + f.startedLane(t, "G").ID + "/gates" }, field: "title", max: 255},
		{method: "POST", path: func() string { return "/lanes/" + f.startedLane(t, "G").ID + "/gates" }, body: map[string]any{"title": "G"}, field: "agent_id", max: 255},
		{method: "POST", path: fixed("/gates/" + gate.ID + "/items"), body: map[string]any{"text": "t"}, field: "agent_id", max: 255},
		{method: "PATCH", path: fixed("/gate-items/" + item.ID), body: map[string]any{"state": "done"}, field: "agent_id", max: 255},
		{method: "POST", path: fixed("/gates/" + gate.ID + "/acceptance"), body: map[string]any{"step": "s", "expect": "e"}, field: "agent_id", max: 255},
		{method: "POST", path: fixed("/gates/" + gate.ID + "/acceptance"), body: map[string]any{"step": "s"}, field: "expect", max: 2000},
	} {
		t.Run(tc.method+" "+tc.field, func(t *testing.T) {
			path := tc.path()
			resp := f.do(tc.method, path, with(tc.body, tc.field, letters(tc.max+1))).expectStatus(t, http.StatusBadRequest)
			want := fmt.Sprintf("%s: must be %d characters or fewer, got %d", tc.field, tc.max, tc.max+1)
			if code, msg := resp.errorCode(t), resp.errorMessage(t); code != "BAD_REQUEST" || msg != want {
				t.Errorf("%s %s: %s %q, want %q", tc.method, path, code, msg, want)
			}
			if tc.refusedOnly {
				return
			}
			if resp := f.do(tc.method, path, with(tc.body, tc.field, letters(tc.max))); resp.Status >= 300 {
				t.Errorf("%s %s: %d characters were refused: %d %s", tc.method, path, tc.max, resp.Status, resp.Body)
			}
		})
	}

	t.Run("a create of a project", func(t *testing.T) {
		for field, max := range map[string]int{"name": 255, "slug": 100, "repository": 500, "default_branch": 100} {
			body := map[string]any{"name": "P", "slug": unique("limits"), "code": uniqueCode()}
			msg := f.ts.do(http.MethodPost, "/api/v1/projects", f.project.APIKey, with(body, field, letters(max+1))).
				expectStatus(t, http.StatusBadRequest).errorMessage(t)
			if want := fmt.Sprintf("%s: must be %d characters or fewer, got %d", field, max, max+1); msg != want {
				t.Errorf("%q, want %q", msg, want)
			}
		}
	})

	t.Run("a deploy", func(t *testing.T) {
		landed := f.ticket(t, "Landed", map[string]any{"status": "ready"})
		wave := f.setTickets(t, f.wave(t, lane.ID, "Deployed").ID, "plan", landed.ID)
		f.moveWave(t, wave.ID, "active")
		f.landWave(t, wave)
		f.moveWave(t, wave.ID, "merged")
		path := "/waves/" + wave.ID + "/deploys"
		full := map[string]any{}
		for field, max := range map[string]int{"environment": 100, "version": 255, "commit_sha": 64, "agent_id": 255} {
			full[field] = letters(max)
			refusedWith(t, f.do(http.MethodPost, path, with(map[string]any{"environment": "e"}, field, letters(max+1))),
				fmt.Sprintf("%s: must be %d characters or fewer, got %d", field, max, max+1))
		}
		id := create(path, full)
		for field, max := range map[string]int{"version": 255, "commit_sha": 64} {
			refusedWith(t, f.do(http.MethodPost, "/deploys/"+id+"/finish", map[string]any{"status": "succeeded", field: letters(max + 1)}),
				fmt.Sprintf("%s: must be %d characters or fewer", field, max))
		}
	})

	t.Run("spaces at the end that the database cuts off", func(t *testing.T) {
		f.do(http.MethodPatch, "/tickets/"+plainTicket, map[string]any{"title": letters(500) + "   "}).expectStatus(t, http.StatusOK)
		refusedWith(t, f.do(http.MethodPatch, "/tickets/"+plainTicket, map[string]any{"title": "  " + letters(499)}), "title: must be 500 characters or fewer, got 501")
	})

	t.Run("the name in agent_id of a delete", func(t *testing.T) {
		for _, path := range []string{"/tickets/" + ticket(), "/specs/" + specID} {
			refusedWith(t, f.do(http.MethodDelete, path+"?agent_id="+strings.Repeat("a", 256), nil), "agent_id: must be 255 characters or fewer, got 256")
			f.do(http.MethodDelete, path+"?agent_id="+strings.Repeat("a", 255), nil).expectStatus(t, http.StatusNoContent)
		}
	})

	t.Run("an approver", func(t *testing.T) {
		id := create("/specs", spec)
		f.do(http.MethodPost, "/specs/"+id+"/transition", map[string]any{"status": "review"}).expectStatus(t, http.StatusOK)
		refusedWith(t, f.asOwner(http.MethodPost, "/specs/"+id+"/transition", map[string]any{"status": "approved", "approved_by": letters(256)}),
			"approved_by: must be 255 characters or fewer, got 256")
		f.asOwner(http.MethodPost, "/specs/"+id+"/transition", map[string]any{"status": "approved", "approved_by": letters(255)}).expectStatus(t, http.StatusOK)
	})

	// An event's texts end up on the ticket where a merge closes it.
	t.Run("an event", func(t *testing.T) {
		f.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"merged_means_done": true}}).expectStatus(t, http.StatusOK)
		id := claimed()
		event := func(kind string, data map[string]any) *apiResponse {
			return f.do(http.MethodPost, "/tickets/"+id+"/events", map[string]any{"type": kind, "data": data})
		}
		opened := map[string]any{"pr_number": 1, "pr_url": letters(500), "branch": letters(255)}
		refusedWith(t, event("pr_opened", with(opened, "pr_url", letters(501))), "data.pr_url: must be 500 characters or fewer, got 501")
		refusedWith(t, event("pr_opened", with(opened, "branch", letters(256))), "data.branch: must be 255 characters or fewer, got 256")
		event("pr_opened", opened).expectStatus(t, http.StatusCreated)
		refusedWith(t, event("merged", map[string]any{"pr_number": 1, "commit_sha": letters(65)}), "data.commit_sha: must be 64 characters or fewer, got 65")
		event("merged", map[string]any{"pr_number": 1, "commit_sha": letters(64)}).expectStatus(t, http.StatusCreated)
	})

	t.Run("a refused change changes nothing", func(t *testing.T) {
		id := ticket()
		before := f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK)
		f.do(http.MethodPatch, "/tickets/"+id, map[string]any{"title": letters(600), "priority": "critical"}).expectStatus(t, http.StatusBadRequest)
		after := f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK)
		var was, is struct{ Title, Priority string }
		before.decodeData(t, &was)
		after.decodeData(t, &is)
		if was != is {
			t.Errorf("%+v, was %+v", is, was)
		}
	})
}

// The bulk calls and the MCP tools refuse what the single REST calls refuse,
// under the name their caller knows the field by.
func TestTextLimitsInBulkAndOverMCP(t *testing.T) {
	f := newLaneFixture(t)
	planner := f.planner(t, "limits")
	long := strings.Repeat("é", 501)
	const title = "title: must be 500 characters or fewer, got 501"

	tasks := f.tasks(t)
	for _, anyway := range []bool{false, true} {
		planner.refuse(t, "hadron_file", map[string]any{"title": long, "description": "d", "anyway": anyway}, title)
	}
	if now := f.tasks(t); now != tasks {
		t.Errorf("%d tasks, was %d", now, tasks)
	}
	id := f.ticket(t, "Kept", map[string]any{"status": "ready"})
	mustContain(t, planner.refuse(t, "hadron_update", map[string]any{"tasks": []string{id.DisplayID}, "set": map[string]any{"title": long}}), title)
	planner.refuse(t, "hadron_spec", map[string]any{"title": long, "text": "x"}, title)

	f.do(http.MethodPost, "/tickets/"+id.ID+"/claim", map[string]any{"agent_id": "a"}).expectStatus(t, http.StatusOK)
	sha := strings.Repeat("a", 65)
	planner.refuse(t, "hadron_complete", map[string]any{"task": id.DisplayID, "summary": "s", "commit": sha}, "commit: must be 64 characters or fewer, got 65")
	planner.refuse(t, "hadron_update", map[string]any{"tasks": []string{id.DisplayID}, "status": "done", "summary": "s", "pr_url": "https://example.com/1", "commit": sha},
		"commit: must be 64 characters or fewer, got 65")

	var out struct {
		Results []struct {
			OK    bool
			Error struct{ Code, Message string }
		}
	}
	f.do(http.MethodPost, "/tickets/bulk/close", map[string]any{"tickets": []string{id.ID}, "summary": "s", "pr_url": "https://example.com/1", "commit_sha": sha}).
		expectStatus(t, http.StatusOK).decodeData(t, &out)
	if r := out.Results; len(r) != 1 || r[0].OK || r[0].Error.Code != "BAD_REQUEST" || r[0].Error.Message != "commit_sha: must be 64 characters or fewer, got 65" {
		t.Errorf("bulk close: %+v", r)
	}
}

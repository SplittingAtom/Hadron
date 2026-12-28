package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/openapi"
)

// The tests in this file hold the parts of the agent API reference that the
// OpenAPI comparison does not reach: the defaults of the project settings,
// the table of error codes, the list of owner-only actions, the gate
// walkthrough, and the endpoint overview of the onboarding guide.

// tableRows returns the cells of each row of the Markdown table whose header
// row starts with the given cells, up to the first line that is not a row.
func tableRows(t *testing.T, text string, header ...string) [][]string {
	t.Helper()
	start := "| " + strings.Join(header, " | ") + " |"
	_, rest, found := strings.Cut(text, start)
	if !found {
		t.Fatalf("no table headed %q", start)
	}
	var rows [][]string
	for i, line := range strings.Split(rest, "\n") {
		if i == 0 {
			continue // what is left of the header row
		}
		if !strings.HasPrefix(line, "|") {
			break
		}
		if strings.HasPrefix(line, "|---") || strings.HasPrefix(line, "|-") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for n := range cells {
			cells[n] = strings.TrimSpace(cells[n])
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		t.Fatalf("the table headed %q has no rows", start)
	}
	return rows
}

// TestAgentAPIReferenceSettingsDefaults: the "Project settings" table lists
// every setting the server returns with a project, with the default the
// server gives it.
func TestAgentAPIReferenceSettingsDefaults(t *testing.T) {
	inEffect := (&models.ProjectSettings{}).WithDefaults()
	raw, err := json.Marshal(inEffect)
	if err != nil {
		t.Fatal(err)
	}
	var defaults map[string]any
	if err := json.Unmarshal(raw, &defaults); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for name, value := range defaults {
		switch v := value.(type) {
		case map[string]any:
			// run_overdue_minutes: "implementer 120, reviewer 45, ...", in the order of the roles.
			var parts []string
			for _, role := range models.RunRoles {
				parts = append(parts, fmt.Sprintf("%s %v", role, v[string(role)]))
			}
			want[name] = strings.Join(parts, ", ")
		default:
			want[name] = fmt.Sprint(v)
		}
	}
	if len(want) < 4 {
		t.Fatalf("the server returns only %d settings by default: %v", len(want), want)
	}

	listed := map[string]bool{}
	for _, row := range tableRows(t, agentAPIReference(t), "Setting", "Default", "What it does") {
		name, shown := row[0], row[1]
		listed[name] = true
		if def, known := want[name]; !known {
			t.Errorf("the reference lists the setting %s, which the server does not return by default", name)
		} else if shown != def {
			t.Errorf("the reference gives %s the default %q and the server's is %q", name, shown, def)
		}
	}
	for name := range want {
		if !listed[name] {
			t.Errorf("the server returns the setting %s and the reference's table does not list it", name)
		}
	}
}

// TestAgentAPIReferenceErrorCodes: the reference's table of error codes has
// every code of the OpenAPI document, which a test holds to the code, each
// with its status, and no code the API does not write.
func TestAgentAPIReferenceErrorCodes(t *testing.T) {
	status := map[string]string{}
	for _, row := range tableRows(t, agentAPIReference(t), "Code", "Status", "Meaning") {
		for _, code := range strings.Split(row[0], ",") {
			status[strings.TrimSpace(code)] = row[1]
		}
	}
	// The document describes each code as "`CODE` (status): meaning".
	property := apiDocument().Components.Schemas["APIError"].Properties["code"]
	described := map[string]string{}
	for _, m := range regexp.MustCompile("`([A-Z_]+)` \\((\\d+)\\)").FindAllStringSubmatch(property.Description, -1) {
		described[m[1]] = m[2]
	}
	if len(property.Enum) < 20 {
		t.Fatalf("the API lists only %d error codes", len(property.Enum))
	}
	known := map[string]bool{}
	for _, code := range property.Enum {
		known[code] = true
		switch shown, listed := status[code]; {
		case !listed:
			t.Errorf("the API answers with the error code %s and the reference's table does not list it", code)
		case shown != described[code]:
			t.Errorf("the reference gives %s the status %s and the API answers %s", code, shown, described[code])
		}
	}
	for code := range status {
		if !known[code] {
			t.Errorf("the reference lists the error code %s, which the API does not write", code)
		}
	}
}

// TestAgentAPIReferenceOwnerOnlyActions: every operation the router puts
// behind an owner key is named in the reference's list of owner-only
// actions, and the list names the fields that take one.
func TestAgentAPIReferenceOwnerOnlyActions(t *testing.T) {
	_, list, found := strings.Cut(agentAPIReference(t), "**The owner-only actions**")
	list, _, ended := strings.Cut(list, "\n\n**")
	if !found || !ended {
		t.Fatal(`the reference has no list headed "The owner-only actions"`)
	}
	doc := apiDocument()
	named := map[string]bool{}
	for _, m := range referenceMentions(list) {
		if template, op := doc.Find(m.method, m.path); op != nil {
			named[m.method+" "+template] = true
		}
	}
	owner := 0
	for path, item := range doc.Paths {
		for method, op := range item {
			if op.Access != openapi.AccessOwner {
				continue
			}
			owner++
			key := strings.ToUpper(method) + " " + path
			if !named[key] {
				t.Errorf("%s takes an owner key and the reference's list of owner-only actions does not name it (it names %v)", key, sortedKeys(named))
			}
		}
	}
	if owner < 2 {
		t.Errorf("the document marks %d operations as owner-only; deciding a gate and reopening a ticket are two", owner)
	}
	// What the services check field by field: see TestAgentCap*, TestOwnerKey*
	// and TestProjectSettings* for the behaviour.
	for _, field := range []string{`"role": "owner"`, "rotating or revoking an owner key", "`agent_cap` on `POST /lanes`", "`agent_cap` on `PATCH /lanes/{id}`", "`settings.default_agent_cap`"} {
		if !strings.Contains(list, field) {
			t.Errorf("the list of owner-only actions does not mention %s", field)
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestAgentAPIGateWalkthroughRuns sends the calls of "Lane gates" in the
// order the reference gives them, to a lane whose work is finished: the
// coordinator's calls with an agent key, and the owner's decision with an
// owner key after an agent key and the keyless web UI were refused it. Each
// result the reference shows in a comment is the one the server gives.
func TestAgentAPIGateWalkthroughRuns(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug
	owner := ts.newOwnerKey(p, "owner")

	var project struct {
		Code string `json:"code"`
	}
	ts.do(http.MethodGet, base, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &project)
	here := func(s string) string { return strings.ReplaceAll(s, "CAT-", project.Code+"-") }
	asWritten := func(s string) string { return strings.ReplaceAll(s, project.Code+"-", "CAT-") }

	// The lane of the walkthrough with its work done: CAT-7 merged and
	// closed, and its wave closed.
	write := func(method, path string, body map[string]any, want int) {
		t.Helper()
		ts.do(method, base+here(path), p.APIKey, body).expectStatus(t, want)
	}
	for i := 1; i <= 7; i++ {
		write(http.MethodPost, "/tickets", map[string]any{
			"title": fmt.Sprintf("Ticket %d of the gate walkthrough", i), "description": "d", "status": "ready",
		}, http.StatusCreated)
	}
	write(http.MethodPost, "/lanes", map[string]any{"name": "Auth hardening", "coordinator": "coord-1"}, http.StatusCreated)
	write(http.MethodPost, "/lanes/CAT-L1/waves", map[string]any{"name": "Rate limits"}, http.StatusCreated)
	write(http.MethodPut, "/waves/CAT-L1-W1/tickets", map[string]any{"tickets": []string{here("CAT-7")}, "reason": "The plan"}, http.StatusOK)
	write(http.MethodPost, "/lanes/CAT-L1/transition", map[string]any{"status": "active"}, http.StatusOK)
	write(http.MethodPost, "/waves/CAT-L1-W1/transition", map[string]any{"status": "active"}, http.StatusOK)
	write(http.MethodPost, "/tickets/CAT-7/claim", map[string]any{"agent_id": "impl-1"}, http.StatusOK)
	write(http.MethodPost, "/tickets/CAT-7/events", map[string]any{
		"type": "merged", "data": map[string]any{"pr_number": 41, "commit_sha": "abc1234"},
	}, http.StatusCreated)
	write(http.MethodPost, "/tickets/bulk/close", map[string]any{
		"tickets": []string{here("CAT-7")}, "summary": "Limited", "pr_url": "https://github.com/example/app/pull/41", "commit_sha": "abc1234",
	}, http.StatusOK)
	write(http.MethodPost, "/waves/CAT-L1-W1/transition", map[string]any{"status": "merged"}, http.StatusOK)
	write(http.MethodPost, "/waves/CAT-L1-W1/transition", map[string]any{"status": "closed"}, http.StatusOK)

	// A lane with a gate is not closed by hand, which is why the gate exists.
	_, section, found := strings.Cut(agentAPIReference(t), "\n## Lane gates\n")
	section, _, ended := strings.Cut(section, "\n### What a refusal means")
	if !found || !ended {
		t.Fatal(`the reference has no "Lane gates" section that ends at "What a refusal means"`)
	}

	doc := apiDocument()
	vars := map[string]string{"BASE": base, "AUTH": "X-API-Key: " + p.APIKey, "OWNER_AUTH": "X-API-Key: " + owner}
	used := map[string]bool{}
	ownerCalls := 0
	for _, block := range bashBlocks(section) {
		for _, command := range shellCommands(block) {
			cmd := parseCommand(t, here(command), vars)
			path, _, _ := strings.Cut(cmd.url, "?")
			template, op := doc.Find(cmd.method, path)
			if op == nil {
				t.Fatalf("no operation for:\n%s", command)
			}
			used[cmd.method+" "+pathParam.ReplaceAllString(strings.TrimPrefix(template, "/api/v1/projects/{slug}"), "{id}")] = true

			var data map[string]any
			if strings.Contains(command, "$OWNER_AUTH") {
				// The owner's call. An agent key and the web UI are refused
				// it, and the refusal changes nothing.
				ownerCalls++
				body := json.RawMessage(cmd.body)
				if got := ts.do(cmd.method, cmd.url, p.APIKey, body).expectStatus(t, http.StatusForbidden).errorCode(t); got != "OWNER_KEY_REQUIRED" {
					t.Errorf("an agent key deciding the gate got %s, want OWNER_KEY_REQUIRED", got)
				}
				if got := ts.doWithHeaders(cmd.method, cmd.url, "", body, ts.browserHeaders()).expectStatus(t, http.StatusForbidden).errorCode(t); got != "OWNER_KEY_REQUIRED" {
					t.Errorf("the web UI with no key deciding the gate got %s, want OWNER_KEY_REQUIRED", got)
				}
				ts.do(cmd.method, cmd.url, owner, body).expectStatus(t, http.StatusOK).decodeData(t, &data)
			} else {
				_, data = ts.send(p, cmd)
			}

			field, direct := strings.CutPrefix(cmd.jq, ".data.")
			direct = direct && regexp.MustCompile(`^[a-z_]+$`).MatchString(field)
			if cmd.assign != "" {
				value, _ := data[field].(string)
				if !direct || value == "" {
					t.Fatalf("%s is set from %q, which the answer does not have:\n%s", cmd.assign, cmd.jq, command)
				}
				vars[cmd.assign] = value
			}
			if cmd.shows != "" {
				if !direct {
					t.Fatalf("the example shows a result (%s) and no jq field to read it from:\n%s", cmd.shows, command)
				}
				if got := asWritten(fmt.Sprint(data[field])); got != cmd.shows {
					t.Errorf("the reference shows %s = %s and the server answers %s:\n%s", cmd.jq, cmd.shows, got, command)
				}
			}
		}
	}

	if ownerCalls != 1 {
		t.Errorf("the section has %d calls made with the owner's key, want the one that decides", ownerCalls)
	}
	for _, operation := range []string{
		"POST /lanes/{id}/gates", "POST /gates/{id}/items", "GET /gates/{id}", "PATCH /gate-items/{id}",
		"POST /gates/{id}/submit", "POST /gates/{id}/decide", "GET /lanes/{id}",
	} {
		if !used[operation] {
			t.Errorf("the gate walkthrough never calls %s", operation)
		}
	}

	var lane struct {
		Status string `json:"status"`
		Gates  []struct {
			DisplayID string `json:"display_id"`
			Status    string `json:"status"`
			Round     int    `json:"round"`
			DecidedBy string `json:"decided_by"`
		} `json:"gates"`
	}
	ts.do(http.MethodGet, base+here("/lanes/CAT-L1"), p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	if lane.Status != "closed" || len(lane.Gates) != 1 || lane.Gates[0].Status != "approved" || lane.Gates[0].Round != 1 || lane.Gates[0].DecidedBy != "owner" {
		t.Errorf("the lane ends %s with gates %+v, want closed with one gate approved in round 1 by the key named owner", lane.Status, lane.Gates)
	}
}

// onboardingRow is a row of the onboarding guide's endpoint overview:
// "| POST, GET | /projects/{slug}/runs | ... |".
var onboardingRow = regexp.MustCompile(`(?m)^\| ((?:GET|POST|PATCH|PUT|DELETE)(?:, (?:GET|POST|PATCH|PUT|DELETE))*) \| (/\S+) \|`)

// TestOnboardingEndpointOverviewNamesRealEndpoints: every endpoint in the
// onboarding guide's overview table is an endpoint of the API, and the table
// has a row for every resource a project has, so that a resource added to
// the API is not left out of the guide.
func TestOnboardingEndpointOverviewNamesRealEndpoints(t *testing.T) {
	recorder := httptest.NewRecorder()
	api.BuildRouter(nil, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/onboarding", nil))
	rec := recorder.Body.String()
	doc := apiDocument()
	rows := onboardingRow.FindAllStringSubmatch(rec, -1)
	if len(rows) < 40 {
		t.Fatalf("found only %d rows in the onboarding guide's endpoint table", len(rows))
	}
	resources := map[string]bool{}
	for _, row := range rows {
		path, _, _ := strings.Cut(row[2], "?")
		for _, method := range strings.Split(row[1], ", ") {
			if _, op := doc.Find(method, "/api/v1"+path); op == nil {
				t.Errorf("the onboarding guide lists %s %s, and the API has no such endpoint", method, path)
			}
		}
		resources[resourceOf("/api/v1"+path)] = true
	}
	for path := range doc.Paths {
		if resource := resourceOf(path); !resources[resource] {
			t.Errorf("the API has %s and the onboarding guide's endpoint table has no row under %s", path, resource)
		}
	}
}

// resourceOf is the collection a path belongs to: /api/v1/projects/{slug}/gates
// for a gate's routes, /api/v1/metrics for the metrics endpoint.
func resourceOf(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	if parts[0] == "projects" && len(parts) > 2 {
		return "/api/v1/projects/{slug}/" + parts[2]
	}
	return "/api/v1/" + parts[0]
}

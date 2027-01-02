package api_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/api"
)

type route struct {
	method  string
	pattern string // as the router spells it, without a trailing slash
	path    string // with path parameters filled in
	group   string // first path segment after the project, or "global"
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// allRoutes walks the real router and returns every /api/v1 route, with path
// parameters filled in for the given project. Walking the router, rather than
// listing routes by hand, means a route added later is covered without anyone
// remembering to add it here.
func allRoutes(t *testing.T, slug, ticketID string) []route {
	t.Helper()
	var routes []route
	err := chi.Walk(api.BuildRouter(testPool, nil),
		func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if !strings.HasPrefix(pattern, "/api/v1/") {
				return nil
			}
			pattern = strings.TrimSuffix(pattern, "/")
			group := "global"
			if rest, ok := strings.CutPrefix(pattern, "/api/v1/projects/{slug}"); ok {
				group = "project"
				if seg := strings.Split(strings.TrimPrefix(rest, "/"), "/")[0]; seg != "" {
					group = seg
				}
			}
			path := strings.ReplaceAll(pattern, "{slug}", slug)
			path = strings.ReplaceAll(path, "{ticketID}", ticketID)
			// Any other id: a UUID that matches nothing.
			path = pathParam.ReplaceAllString(path, "00000000-0000-4000-8000-000000000000")
			routes = append(routes, route{method: method, pattern: pattern, path: path, group: group})
			return nil
		})
	if err != nil {
		t.Fatalf("walk routes: %v", err)
	}
	return routes
}

func isWrite(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// TestAuthMatrix checks the access rules on every route the router serves:
//
//   - a write with no key and no browser context is 401
//   - any request with an auth header the server does not read is 401, and the
//     message names X-API-Key
//   - a read with no key is served
//
// It then checks, for one write in every route group, that a project key and
// the web UI are both let through.
func TestAuthMatrix(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Auth matrix ticket")
	otherTicketID := ts.newTicket(project, "Auth matrix blocker")
	routes := allRoutes(t, project.Slug, ticketID)

	groups := map[string]bool{}
	writes := 0
	for _, rt := range routes {
		groups[rt.group] = true
		if isWrite(rt.method) {
			writes++
		}
	}
	// Guard against the walk silently finding nothing.
	for _, want := range []string{"global", "project", "keys", "sub-projects", "specs", "memories", "benchmarks", "benchmark-runs", "decisions", "lanes", "waves", "gates", "gate-items", "gate-acceptance", "tickets", "analytics", "ignite"} {
		if !groups[want] {
			t.Fatalf("route walk found no %q routes; groups: %v", want, groups)
		}
	}
	// The ticket count and summary are static paths beside /tickets/{ticketID},
	// and the OpenAPI document is a keyless read like the other references.
	for _, want := range []string{"/tickets/count", "/tickets/summary", "/api/v1/openapi.json"} {
		found := false
		for _, rt := range routes {
			found = found || (rt.method == http.MethodGet && strings.HasSuffix(rt.path, want))
		}
		if !found {
			t.Fatalf("route walk did not find GET %s", want)
		}
	}
	// So are the bulk writes, which must not be taken for a ticket called "bulk".
	for _, want := range []string{"/tickets/bulk/transition", "/tickets/bulk/label", "/tickets/bulk/link", "/tickets/bulk/close"} {
		found := false
		for _, rt := range routes {
			found = found || (rt.method == http.MethodPost && strings.HasSuffix(rt.path, want))
		}
		if !found {
			t.Fatalf("route walk did not find POST %s", want)
		}
	}
	if writes < 25 {
		t.Fatalf("route walk found only %d writes", writes)
	}

	t.Run("a write with no key and no browser context is 401", func(t *testing.T) {
		for _, rt := range routes {
			if !isWrite(rt.method) {
				continue
			}
			resp := ts.do(rt.method, rt.path, "", map[string]any{})
			if resp.Status != http.StatusUnauthorized {
				t.Errorf("%s %s [%s]: status = %d, want 401; body: %s", rt.method, rt.path, rt.group, resp.Status, resp.Body)
			}
		}
	})

	t.Run("a write from a foreign origin is 401", func(t *testing.T) {
		for _, rt := range routes {
			if !isWrite(rt.method) {
				continue
			}
			resp := ts.doWithHeaders(rt.method, rt.path, "", map[string]any{},
				map[string]string{"Origin": "http://other.example.com"})
			if resp.Status != http.StatusUnauthorized {
				t.Errorf("%s %s [%s]: status = %d, want 401", rt.method, rt.path, rt.group, resp.Status)
			}
		}
	})

	t.Run("an unrecognised auth header is 401 and the message names X-API-Key", func(t *testing.T) {
		for _, rt := range routes {
			for _, withKey := range []bool{false, true} {
				key := ""
				if withKey {
					key = project.APIKey
				}
				resp := ts.doWithHeaders(rt.method, rt.path, key, nil,
					map[string]string{"Authorization": "Bearer " + project.APIKey})
				if resp.Status != http.StatusUnauthorized {
					t.Errorf("%s %s [%s]: status = %d, want 401", rt.method, rt.path, rt.group, resp.Status)
					continue
				}
				if msg := resp.errorMessage(t); !strings.Contains(msg, "X-API-Key") {
					t.Errorf("%s %s: message %q does not name X-API-Key", rt.method, rt.path, msg)
				}
			}
		}
		for _, header := range []string{"Proxy-Authorization", "Api-Key", "X-Auth-Token", "X-Access-Token"} {
			ts.doWithHeaders(http.MethodGet, "/api/v1/projects", "", nil, map[string]string{header: "anything"}).
				expectStatus(t, http.StatusUnauthorized)
		}
	})

	t.Run("a read with no key is served", func(t *testing.T) {
		for _, rt := range routes {
			if isWrite(rt.method) || rt.group == "members" || rt.pattern == "/api/v1/provisioning-keys" || rt.pattern == "/api/v1/unsigned-callers" ||
				strings.HasSuffix(rt.pattern, "/audit") || strings.HasSuffix(rt.pattern, "/audit/export") { // for people alone: TestMembersAreForPeopleAlone, TestWhoReadsTheAuditLog
				continue
			}
			resp := ts.do(rt.method, rt.path, "", nil)
			// Routes addressed with the placeholder id answer 400 or 404;
			// what matters is that access was not refused.
			if resp.Status == http.StatusUnauthorized || resp.Status == http.StatusForbidden {
				t.Errorf("%s %s [%s]: status = %d, want the read to be served", rt.method, rt.path, rt.group, resp.Status)
			}
		}
	})

	// One representative write per route group. Each is sent twice: with the
	// project's key, and keyless from the web UI. Bodies are valid so that a
	// 2xx proves the request reached the handler and did its work.
	base := "/api/v1/projects/" + project.Slug
	var matrixLane, matrixWave struct {
		DisplayID string `json:"display_id"`
	}
	ts.do(http.MethodPost, base+"/lanes", project.APIKey, map[string]any{"name": "Auth matrix lane"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &matrixLane)
	ts.do(http.MethodPost, base+"/lanes/"+matrixLane.DisplayID+"/waves", project.APIKey, map[string]any{}).
		expectStatus(t, http.StatusCreated).decodeData(t, &matrixWave)
	// A running deploy of that wave, for the deploys group. Finishing it twice
	// with the same result is 200 both times.
	var matrixDeploy string
	if err := testPool.QueryRow(context.Background(),
		`INSERT INTO deploys (project_id, wave_id, environment)
		 SELECT l.project_id, w.id, 'production' FROM waves w JOIN lanes l ON l.id = w.lane_id WHERE l.project_id = $1
		 RETURNING id::text`, project.ID).Scan(&matrixDeploy); err != nil {
		t.Fatalf("insert a deploy: %v", err)
	}
	var matrixGate struct {
		DisplayID string `json:"display_id"`
	}
	ts.do(http.MethodPost, base+"/lanes/"+matrixLane.DisplayID+"/gates", project.APIKey, map[string]any{"title": "Auth matrix gate"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &matrixGate)
	matrixBenchmark := unique("matrix")
	ts.do(http.MethodPost, base+"/benchmarks", project.APIKey, benchmarkBody(matrixBenchmark, "exact")).expectStatus(t, http.StatusCreated)
	var matrixItem struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, base+"/gates/"+matrixGate.DisplayID+"/items", project.APIKey, map[string]any{"text": "Auth matrix item"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &matrixItem)
	var matrixStep struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, base+"/gates/"+matrixGate.DisplayID+"/acceptance", project.APIKey, map[string]any{"step": "Try it", "expect": "It works"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &matrixStep)
	representative := []struct {
		group, method, path string
		body                func() map[string]any
	}{
		{"global", http.MethodPost, "/api/v1/projects", func() map[string]any {
			s := unique("matrix")
			return map[string]any{"name": s, "slug": s, "code": uniqueCode()}
		}},
		{"global", http.MethodPost, "/api/v1/suggestions", func() map[string]any {
			return map[string]any{"project_slug": project.Slug, "body": "a suggestion", "author": "matrix"}
		}},
		{"project", http.MethodPatch, base, func() map[string]any {
			return map[string]any{"description": "updated by the auth matrix"}
		}},
		{"keys", http.MethodPost, base + "/keys", func() map[string]any {
			return map[string]any{"name": unique("matrix-key")}
		}},
		{"sub-projects", http.MethodPost, base + "/sub-projects", func() map[string]any {
			s := unique("sub")
			return map[string]any{"name": s, "slug": s}
		}},
		{"specs", http.MethodPost, base + "/specs", func() map[string]any {
			return map[string]any{"title": "Matrix spec", "description": "d", "author": "matrix"}
		}},
		{"memories", http.MethodPost, base + "/memories", func() map[string]any {
			return map[string]any{"body": "a memory", "author": "matrix"}
		}},
		{"benchmarks", http.MethodPost, base + "/benchmarks", func() map[string]any {
			return benchmarkBody(unique("matrix"), "exact")
		}},
		{"benchmark-runs", http.MethodPost, base + "/benchmark-runs", func() map[string]any {
			return sampleRun(once(matrixBenchmark, 1))
		}},
		{"decisions", http.MethodPost, base + "/decisions", func() map[string]any {
			return map[string]any{"key": unique("M"), "question": "Asked by the auth matrix?", "ticket_id": ticketID}
		}},
		{"lanes", http.MethodPost, base + "/lanes", func() map[string]any {
			return map[string]any{"name": "Matrix lane"}
		}},
		{"lanes", http.MethodPost, base + "/lanes/" + matrixLane.DisplayID + "/next", func() map[string]any {
			return map[string]any{"next": "set by the auth matrix"}
		}},
		{"lanes", http.MethodPost, base + "/lanes/" + matrixLane.DisplayID + "/heartbeat", func() map[string]any {
			return nil
		}},
		{"waves", http.MethodPut, base + "/waves/" + matrixWave.DisplayID + "/tickets", func() map[string]any {
			return map[string]any{"tickets": []string{ticketID}, "reason": "planned by the auth matrix"}
		}},
		{"waves", http.MethodPatch, base + "/waves/" + matrixWave.DisplayID, func() map[string]any {
			return map[string]any{"name": "Renamed by the auth matrix"}
		}},
		{"gates", http.MethodPost, base + "/gates/" + matrixGate.DisplayID + "/items", func() map[string]any {
			return map[string]any{"text": "added by the auth matrix"}
		}},
		{"gate-items", http.MethodPatch, base + "/gate-items/" + matrixItem.ID, func() map[string]any {
			return map[string]any{"state": "done"}
		}},
		{"gate-acceptance", http.MethodPatch, base + "/gate-acceptance/" + matrixStep.ID, func() map[string]any {
			return map[string]any{"step": "Reworded by the auth matrix"}
		}},
		{"tickets", http.MethodPost, base + "/tickets", func() map[string]any {
			return map[string]any{"title": "Matrix ticket", "description": "d"}
		}},
		{"tickets", http.MethodPost, base + "/tickets/" + ticketID + "/log", func() map[string]any {
			return map[string]any{"message": "logged by the auth matrix"}
		}},
		{"tickets", http.MethodPost, base + "/tickets/" + ticketID + "/dependencies", func() map[string]any {
			return map[string]any{"blocked_by": []string{otherTicketID}}
		}},
		{"tickets", http.MethodDelete, base + "/tickets/" + ticketID + "/dependencies", func() map[string]any {
			return map[string]any{"blocked_by": []string{otherTicketID}}
		}},
		{"tickets", http.MethodPatch, base + "/tickets/" + ticketID, func() map[string]any {
			return map[string]any{"title": "Auth matrix ticket, renamed"}
		}},
		{"tickets", http.MethodPost, base + "/tickets/bulk/transition", func() map[string]any {
			return map[string]any{"tickets": []string{ticketID}, "status": "ready"}
		}},
		{"tickets", http.MethodPost, base + "/tickets/bulk/label", func() map[string]any {
			return map[string]any{"tickets": []string{ticketID}, "add": []string{"matrix"}}
		}},
		{"tickets", http.MethodPost, base + "/tickets/bulk/link", func() map[string]any {
			return map[string]any{"tickets": []string{ticketID}, "ticket_id": ticketID, "link_type": "related"}
		}},
		{"tickets", http.MethodPost, base + "/tickets/bulk/close", func() map[string]any {
			return map[string]any{"tickets": []string{ticketID}, "summary": "s", "commit_sha": "c", "pr_url": "https://example.com/pull/1"}
		}},
		{"deploys", http.MethodPost, base + "/deploys/" + matrixDeploy + "/finish", func() map[string]any {
			return map[string]any{"status": "failed", "notes": "finished by the auth matrix"}
		}},
		{"runs", http.MethodPost, base + "/runs", func() map[string]any {
			return map[string]any{"role": "chore", "label": "started by the auth matrix", "ticket": ticketID}
		}},
		// Last, and in this order: an archived project takes no other write.
		{"archive", http.MethodPost, base + "/archive", func() map[string]any { return nil }},
		{"restore", http.MethodPost, base + "/restore", func() map[string]any { return nil }},
	}

	covered := map[string]bool{}
	for _, rep := range representative {
		covered[rep.group] = true
		t.Run("allowed: "+rep.method+" "+rep.path, func(t *testing.T) {
			withKey := ts.do(rep.method, rep.path, project.APIKey, rep.body())
			if withKey.Status < 200 || withKey.Status > 299 {
				t.Errorf("with a key: status = %d, want 2xx; body: %s", withKey.Status, withKey.Body)
			}
			fromUI := ts.doWithHeaders(rep.method, rep.path, "", rep.body(), ts.browserHeaders())
			if fromUI.Status < 200 || fromUI.Status > 299 {
				t.Errorf("from the web UI: status = %d, want 2xx; body: %s", fromUI.Status, fromUI.Body)
			}
		})
	}

	// Every group that has a write must have a representative above.
	for _, rt := range routes {
		if isWrite(rt.method) && !covered[rt.group] && rt.group != "members" {
			t.Errorf("route group %q has writes but no representative in the allowed-write table", rt.group)
		}
	}

	// Owner-only writes: the project's agent key and the web UI are both let
	// in by the rules above and then refused for want of an owner key.
	t.Run("an owner-only write is 403 without an owner key and passes with one", func(t *testing.T) {
		owner := ts.newOwnerKey(project, "matrix-owner")
		closed := ts.newTicket(project, "Auth matrix closed ticket")
		ts.do(http.MethodPost, base+"/tickets/"+closed+"/transition", project.APIKey,
			map[string]any{"status": "cancelled", "reason": "to be reopened"}).expectStatus(t, http.StatusOK)

		// A gate that awaits the owner, on a lane of its own.
		var gateLane, gate struct {
			DisplayID string `json:"display_id"`
		}
		ts.do(http.MethodPost, base+"/lanes", project.APIKey, map[string]any{"name": "Auth matrix gated lane"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &gateLane)
		ts.do(http.MethodPost, base+"/lanes/"+gateLane.DisplayID+"/transition", project.APIKey, map[string]any{"status": "active"}).
			expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, base+"/lanes/"+gateLane.DisplayID+"/gates", project.APIKey, map[string]any{"title": "Owner-only gate"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &gate)
		ts.do(http.MethodPost, base+"/gates/"+gate.DisplayID+"/submit", project.APIKey, map[string]any{"evidence": "see the matrix"}).
			expectStatus(t, http.StatusOK)

		var memory struct{ ID string }
		ts.do(http.MethodPost, base+"/memories", project.APIKey, map[string]any{"body": "to erase"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &memory)

		ownerOnly := []struct {
			method, path string
			body         map[string]any
		}{
			{http.MethodPost, base + "/memories/" + memory.ID + "/erase", nil},
			{http.MethodPost, base + "/tickets/" + closed + "/reopen", map[string]any{"reason": "reopened by the auth matrix"}},
			{http.MethodPost, base + "/gates/" + gate.DisplayID + "/decide", map[string]any{"decision": "approve", "without_results": "other rows made benchmarks"}},
		}
		for _, rt := range ownerOnly {
			expectOwnerKeyRequired(t, ts.do(rt.method, rt.path, project.APIKey, rt.body))
			expectOwnerKeyRequired(t, ts.doWithHeaders(rt.method, rt.path, "", rt.body, ts.browserHeaders()))
			ts.do(rt.method, rt.path, "", rt.body).expectStatus(t, http.StatusUnauthorized)
			withOwner := ts.do(rt.method, rt.path, owner, rt.body)
			if withOwner.Status < 200 || withOwner.Status > 299 {
				t.Errorf("%s %s with an owner key: status = %d, want 2xx; body: %s", rt.method, rt.path, withOwner.Status, withOwner.Body)
			}
		}
	})

	t.Run("a global write with an invalid key is 401", func(t *testing.T) {
		ts.do(http.MethodPost, "/api/v1/suggestions", "hdn_proj_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa_zz",
			map[string]any{"project_slug": project.Slug, "body": "x"}).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("a write identified only by Referer is allowed", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, base+"/memories", "", map[string]any{"body": "via referer"},
			map[string]string{"Referer": ts.URL + "/projects/" + project.Slug}).
			expectStatus(t, http.StatusCreated)
	})
}

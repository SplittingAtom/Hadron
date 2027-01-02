package api_test

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/openapi"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

// bodySample is a request the server accepts for one operation: where to
// send it and a body that works. It is built fresh for every attempt, since
// most of these requests can be made only once against the same record.
type bodySample func(ts *testServer, p testProject) (path string, body map[string]any)

// sampleRun is a run of a benchmark, measured a moment ago.
func sampleRun(results ...fields) fields {
	return fields{"run_key": unique("job"), "environment": "production", "version": "abc1234", "measured_at": time.Now(), "results": results}
}

// bodySamples has a working request for every operation that takes a body.
// TestOpenAPIRequiredFieldsAreTheOnesTheServerRequires fails for an
// operation with a request body that is not here.
func bodySamples() map[string]bodySample {
	base := func(p testProject) string { return "/api/v1/projects/" + p.Slug }
	ticket := func(ts *testServer, p testProject, status string) string {
		id := ts.newTicket(p, "A ticket for a request sample")
		for _, step := range []string{"ready", "in_progress"} {
			if status == "backlog" {
				break
			}
			if step == "ready" {
				ts.do(http.MethodPost, base(p)+"/tickets/"+id+"/transition", p.APIKey, map[string]any{"status": "ready"}).
					expectStatus(ts.t, http.StatusOK)
			} else {
				ts.do(http.MethodPost, base(p)+"/tickets/"+id+"/claim", p.APIKey, map[string]any{"agent_id": "sampler", "agent_provider": "test"}).
					expectStatus(ts.t, http.StatusOK)
			}
			if status == step {
				break
			}
		}
		return base(p) + "/tickets/" + id
	}
	created := func(ts *testServer, p testProject, collection string, body map[string]any, field string) string {
		var out map[string]any
		ts.do(http.MethodPost, base(p)+collection, p.APIKey, body).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &out)
		return out[field].(string)
	}
	// mergedWave makes a lane with one wave that is merged: one that can be
	// deployed.
	mergedWave := func(ts *testServer, p testProject) string {
		lane := created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id")
		ts.do(http.MethodPost, base(p)+"/lanes/"+lane+"/transition", p.APIKey, map[string]any{"status": "active"}).expectStatus(ts.t, http.StatusOK)
		wave := created(ts, p, "/lanes/"+lane+"/waves", map[string]any{}, "id")
		for _, status := range []string{"active", "merged"} {
			ts.do(http.MethodPost, base(p)+"/waves/"+wave+"/transition", p.APIKey, map[string]any{"status": status}).expectStatus(ts.t, http.StatusOK)
		}
		return wave
	}
	// gate opens a gate on a new active lane and returns its path, the gate
	// open or submitted.
	gate := func(ts *testServer, p testProject, status string) string {
		lane := created(ts, p, "/lanes", map[string]any{"name": "A lane with a gate"}, "id")
		ts.do(http.MethodPost, base(p)+"/lanes/"+lane+"/transition", p.APIKey, map[string]any{"status": "active"}).expectStatus(ts.t, http.StatusOK)
		path := base(p) + "/gates/" + created(ts, p, "/lanes/"+lane+"/gates", map[string]any{"title": "A gate"}, "id")
		if status == "submitted" {
			ts.do(http.MethodPost, path+"/submit", p.APIKey, map[string]any{"evidence": "e"}).expectStatus(ts.t, http.StatusOK)
		}
		return path
	}
	// note makes one in a project that uses them, and returns its path.
	note := func(ts *testServer, p testProject) string {
		ts.setNotes(p, true)
		return base(p) + "/memories/" + created(ts, p, "/memories", map[string]any{"body": "a fact"}, "id")
	}
	noteAction := func(action string) bodySample {
		return func(ts *testServer, p testProject) (string, map[string]any) {
			path := note(ts, p)
			if action != "accept" {
				ts.do(http.MethodPost, path+"/accept", p.APIKey, map[string]any{"as_coordinator": true}).expectStatus(ts.t, http.StatusOK)
			}
			return path + "/" + action, map[string]any{"as_coordinator": true, "agent_id": "sampler"}
		}
	}
	// benchmark makes one with a baseline and returns its path and the run that
	// was better than it.
	benchmark := func(ts *testServer, p testProject) (path, better string) {
		key := unique("bench")
		path = base(p) + "/benchmarks/" + created(ts, p, "/benchmarks", benchmarkBody(key, "exact"), "id")
		for _, value := range []float64{10, 10, 10, 9} {
			better = created(ts, p, "/benchmark-runs", sampleRun(once(key, value)), "id")
		}
		return path, better
	}
	specBody := map[string]any{"title": "A spec", "description": "d", "author": "sampler", "goals": []string{"g"}}

	return map[string]bodySample{
		"POST /api/v1/projects": func(ts *testServer, p testProject) (string, map[string]any) {
			s := unique("sample")
			return "/api/v1/projects", map[string]any{"name": s, "slug": s, "code": uniqueCode(), "description": "d"}
		},
		"POST /api/v1/provisioning-keys": func(ts *testServer, p testProject) (string, map[string]any) {
			return "/api/v1/provisioning-keys", map[string]any{"name": unique("sample"), "expires_at": time.Now().Add(time.Hour)}
		},
		"PATCH /api/v1/projects/{slug}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p), map[string]any{"description": "changed"}
		},
		"PATCH /api/v1/projects/{slug}/keys/{keyID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/keys/" + ts.listKeys(p)[0].ID, map[string]any{"tool_set": "planner"}
		},
		"POST /api/v1/projects/{slug}/keys": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/keys", map[string]any{"name": unique("key"), "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/sub-projects": func(ts *testServer, p testProject) (string, map[string]any) {
			s := unique("sub")
			return base(p) + "/sub-projects", map[string]any{"name": s, "slug": s, "description": "d"}
		},
		"PATCH /api/v1/projects/{slug}/sub-projects/{subSlug}": func(ts *testServer, p testProject) (string, map[string]any) {
			s := unique("sub")
			created(ts, p, "/sub-projects", map[string]any{"name": s, "slug": s}, "id")
			return base(p) + "/sub-projects/" + s, map[string]any{"description": "changed"}
		},
		"POST /api/v1/projects/{slug}/specs": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/specs", specBody
		},
		"PATCH /api/v1/projects/{slug}/specs/{specID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/specs/" + created(ts, p, "/specs", specBody, "id"), map[string]any{"title": "Renamed"}
		},
		"POST /api/v1/projects/{slug}/specs/{specID}/transition": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/specs/" + created(ts, p, "/specs", specBody, "id") + "/transition", map[string]any{"status": "review"}
		},
		"POST /api/v1/projects/{slug}/lanes": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes", map[string]any{"name": "A lane", "goal": "g", "agent_cap": 3, "coordinator": "sampler"}
		},
		"PATCH /api/v1/projects/{slug}/lanes/{laneID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id"), map[string]any{"name": "Renamed"}
		},
		"POST /api/v1/projects/{slug}/lanes/{laneID}/transition": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id") + "/transition",
				map[string]any{"status": "active", "reason": "starting", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/lanes/{laneID}/next": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id") + "/next",
				map[string]any{"next": "plan the first wave", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/lanes/{laneID}/log": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id") + "/log",
				map[string]any{"message": "a note", "kind": "note", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/lanes/{laneID}/waves": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id") + "/waves", map[string]any{"name": "A wave"}
		},
		"PATCH /api/v1/projects/{slug}/waves/{waveID}": func(ts *testServer, p testProject) (string, map[string]any) {
			lane := created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id")
			return base(p) + "/waves/" + created(ts, p, "/lanes/"+lane+"/waves", map[string]any{}, "id"), map[string]any{"name": "Renamed"}
		},
		"POST /api/v1/projects/{slug}/waves/{waveID}/transition": func(ts *testServer, p testProject) (string, map[string]any) {
			// A wave starts only in an active lane.
			lane := created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id")
			ts.do(http.MethodPost, base(p)+"/lanes/"+lane+"/transition", p.APIKey, map[string]any{"status": "active"}).expectStatus(ts.t, http.StatusOK)
			return base(p) + "/waves/" + created(ts, p, "/lanes/"+lane+"/waves", map[string]any{}, "id") + "/transition",
				map[string]any{"status": "active", "reason": "starting", "agent_id": "sampler"}
		},
		"PUT /api/v1/projects/{slug}/waves/{waveID}/tickets": func(ts *testServer, p testProject) (string, map[string]any) {
			lane := created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id")
			return base(p) + "/waves/" + created(ts, p, "/lanes/"+lane+"/waves", map[string]any{}, "id") + "/tickets",
				map[string]any{"tickets": []string{ts.newTicket(p, "One of a wave")}, "reason": "planned", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/waves/{waveID}/deploys": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/waves/" + mergedWave(ts, p) + "/deploys",
				map[string]any{"environment": "production", "version": "v1", "commit_sha": "abc1234", "notes": "n", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/deploys/{deployID}/finish": func(ts *testServer, p testProject) (string, map[string]any) {
			deploy := created(ts, p, "/waves/"+mergedWave(ts, p)+"/deploys", map[string]any{"environment": "production"}, "id")
			return base(p) + "/deploys/" + deploy + "/finish", map[string]any{
				"status": "succeeded", "browser_passed": 3, "browser_failed": 0, "notes": "n", "version": "v1", "commit_sha": "abc1234", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/lanes/{laneID}/gates": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/lanes/" + created(ts, p, "/lanes", map[string]any{"name": "A lane"}, "id") + "/gates",
				map[string]any{"title": "A gate", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/gates/{gateID}/items": func(ts *testServer, p testProject) (string, map[string]any) {
			return gate(ts, p, "open") + "/items",
				map[string]any{"text": "An item", "kind": "deploy_step", "source_ticket": ts.newTicket(p, "The source of an item"), "agent_id": "sampler"}
		},
		"PATCH /api/v1/projects/{slug}/gate-items/{itemID}": func(ts *testServer, p testProject) (string, map[string]any) {
			item := created(ts, p, strings.TrimPrefix(gate(ts, p, "open"), base(p))+"/items", map[string]any{"text": "An item"}, "id")
			return base(p) + "/gate-items/" + item, map[string]any{"state": "done", "text": "Reworded", "kind": "check", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/gates/{gateID}/acceptance": func(ts *testServer, p testProject) (string, map[string]any) {
			return gate(ts, p, "open") + "/acceptance",
				map[string]any{"step": "Open it", "expect": "It opens", "url": "https://example.com", "source_ticket": ts.newTicket(p, "The source of a step"), "agent_id": "sampler"}
		},
		"PATCH /api/v1/projects/{slug}/gate-acceptance/{acceptanceID}": func(ts *testServer, p testProject) (string, map[string]any) {
			item := created(ts, p, strings.TrimPrefix(gate(ts, p, "open"), base(p))+"/acceptance", map[string]any{"step": "Open it", "expect": "It opens"}, "id")
			return base(p) + "/gate-acceptance/" + item, map[string]any{"step": "Close it", "expect": "It closes", "url": "https://example.com"}
		},
		"PUT /api/v1/projects/{slug}/gate-acceptance/{acceptanceID}/mark": func(ts *testServer, p testProject) (string, map[string]any) {
			path := gate(ts, p, "open")
			item := created(ts, p, strings.TrimPrefix(path, base(p))+"/acceptance", map[string]any{"step": "Open it", "expect": "It opens"}, "id")
			ts.do(http.MethodPost, path+"/submit", p.APIKey, map[string]any{"evidence": "x"}).expectStatus(ts.t, http.StatusOK)
			return base(p) + "/gate-acceptance/" + item + "/mark", map[string]any{"submission": 1, "result": "passed", "note": "fine"}
		},
		"POST /api/v1/projects/{slug}/gates/{gateID}/submit": func(ts *testServer, p testProject) (string, map[string]any) {
			return gate(ts, p, "open") + "/submit", map[string]any{"evidence": "## Evidence", "version": "v1", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/gates/{gateID}/withdraw": func(ts *testServer, p testProject) (string, map[string]any) {
			return gate(ts, p, "submitted") + "/withdraw", map[string]any{"reason": "one more item", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/gates/{gateID}/decide": func(ts *testServer, p testProject) (string, map[string]any) {
			// The samples before this one made benchmarks, which a gate waits for.
			if _, err := testPool.Exec(context.Background(), `UPDATE benchmarks SET active = FALSE WHERE project_id = (SELECT id FROM projects WHERE slug = $1)`, p.Slug); err != nil {
				ts.t.Fatal(err)
			}
			return gate(ts, p, "submitted") + "/decide", map[string]any{"decision": "approve", "notes": "good", "without_results": "documents only"}
		},
		"POST /api/v1/projects/{slug}/memories": func(ts *testServer, p testProject) (string, map[string]any) {
			ts.setNotes(p, true)
			return base(p) + "/memories", map[string]any{"body": "a fact", "author": "sampler", "title": "t", "type": "howto", "review_on": "2031-01-31"}
		},
		"PATCH /api/v1/projects/{slug}/memories/{memoryID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return note(ts, p), map[string]any{"version": 1, "title": "t", "as_coordinator": true}
		},
		"POST /api/v1/projects/{slug}/memories/{memoryID}/accept":  noteAction("accept"),
		"POST /api/v1/projects/{slug}/memories/{memoryID}/pin":     noteAction("pin"),
		"POST /api/v1/projects/{slug}/memories/{memoryID}/unpin":   noteAction("unpin"),
		"POST /api/v1/projects/{slug}/memories/{memoryID}/restore": noteAction("restore"),
		"POST /api/v1/projects/{slug}/benchmarks": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/benchmarks", benchmarkBody(unique("bench"), "timed", fields{"limit_percent": 20, "target": 5,
				"reason": "r", "approved_by": "Ada", "agent_id": "sampler"})
		},
		"PATCH /api/v1/projects/{slug}/benchmarks/{benchmarkRef}": func(ts *testServer, p testProject) (string, map[string]any) {
			path, _ := benchmark(ts, p)
			return path, map[string]any{"name": "Renamed", "limit_percent": 50, "reason": "r", "approved_by": "Ada"}
		},
		"POST /api/v1/projects/{slug}/benchmarks/{benchmarkRef}/baseline": func(ts *testServer, p testProject) (string, map[string]any) {
			path, run := benchmark(ts, p)
			return path + "/baseline", map[string]any{"run_id": run, "environment": "production", "reason": "r"}
		},
		"POST /api/v1/projects/{slug}/benchmark-runs": func(ts *testServer, p testProject) (string, map[string]any) {
			key := unique("bench")
			created(ts, p, "/benchmarks", benchmarkBody(key, "exact"), "id")
			return base(p) + "/benchmark-runs", with(sampleRun(once(key, 1)), fields{"note": "n", "history": false, "agent_id": "sampler"})
		},
		"POST /api/v1/projects/{slug}/benchmark-runs/{benchmarkRunID}/void": func(ts *testServer, p testProject) (string, map[string]any) {
			_, run := benchmark(ts, p)
			return base(p) + "/benchmark-runs/" + run + "/void", map[string]any{"reason": "r", "approved_by": "Ada", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/decisions": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/decisions", map[string]any{
				"key": unique("D"), "question": "Which?", "options": []string{"a", "b"}, "ticket_id": ts.newTicket(p, "A ticket with a decision"),
				"chosen": "a", "note": "n", "decided_by": "owner", "decided_at": "2026-11-02T10:00:00Z", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/decisions/{decisionID}/answer": func(ts *testServer, p testProject) (string, map[string]any) {
			key := unique("D")
			created(ts, p, "/decisions", map[string]any{"key": key, "question": "Which?", "ticket_id": ts.newTicket(p, "A ticket with a question")}, "id")
			return base(p) + "/decisions/" + key + "/answer", map[string]any{
				"chosen": "a", "decided_by": "owner", "note": "n", "decided_at": "2026-11-02T10:00:00Z", "agent_id": "sampler"}
		},
		"POST /api/v1/suggestions": func(ts *testServer, p testProject) (string, map[string]any) {
			return "/api/v1/suggestions", map[string]any{"project_slug": p.Slug, "body": "an idea", "author": "sampler"}
		},
		"PATCH /api/v1/suggestions": func(ts *testServer, p testProject) (string, map[string]any) {
			var out map[string]any
			ts.do(http.MethodPost, "/api/v1/suggestions", p.APIKey, map[string]any{"project_slug": p.Slug, "body": "an idea"}).
				expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &out)
			return "/api/v1/suggestions?id=" + out["id"].(string), map[string]any{"status": "accepted"}
		},
		"POST /api/v1/projects/{slug}/tickets": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/tickets", map[string]any{"title": "A ticket", "description": "d", "priority": "high"}
		},
		"PATCH /api/v1/projects/{slug}/tickets/{ticketID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog"), map[string]any{"title": "Renamed"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/transition": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/transition", map[string]any{"status": "ready", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/links": func(ts *testServer, p testProject) (string, map[string]any) {
			other := ts.newTicket(p, "The other end of a link")
			return ticket(ts, p, "backlog") + "/links", map[string]any{"ticket_id": other, "link_type": "related"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/dependencies": func(ts *testServer, p testProject) (string, map[string]any) {
			other := ts.newTicket(p, "A blocker")
			return ticket(ts, p, "backlog") + "/dependencies", map[string]any{"blocked_by": []string{other}}
		},
		"DELETE /api/v1/projects/{slug}/tickets/{ticketID}/dependencies": func(ts *testServer, p testProject) (string, map[string]any) {
			other := ts.newTicket(p, "A blocker")
			return ticket(ts, p, "backlog") + "/dependencies", map[string]any{"blocked_by": []string{other}}
		},
		"POST /api/v1/projects/{slug}/tickets/bulk/transition": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/tickets/bulk/transition", map[string]any{
				"tickets": []string{ts.newTicket(p, "One of a bulk")}, "status": "ready", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/tickets/bulk/label": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/tickets/bulk/label", map[string]any{"tickets": []string{ts.newTicket(p, "One of a bulk")}, "add": []string{"p1"}}
		},
		"POST /api/v1/projects/{slug}/tickets/bulk/link": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/tickets/bulk/link", map[string]any{
				"tickets": []string{ts.newTicket(p, "One of a bulk")}, "ticket_id": ts.newTicket(p, "The target"), "link_type": "related"}
		},
		"POST /api/v1/projects/{slug}/tickets/bulk/close": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/tickets/bulk/close", map[string]any{
				"tickets": []string{ts.newTicket(p, "One of a bulk")}, "pr_url": "https://example.com/pr/1", "commit_sha": "abc1234"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/reopen": func(ts *testServer, p testProject) (string, map[string]any) {
			closed := ticket(ts, p, "backlog")
			ts.do(http.MethodPost, closed+"/transition", p.APIKey, map[string]any{"status": "cancelled", "reason": "to be reopened"}).
				expectStatus(ts.t, http.StatusOK)
			return closed + "/reopen", map[string]any{"reason": "still wanted", "agent_id": "sampler"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/claim": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "ready") + "/claim", map[string]any{"agent_id": "sampler", "agent_provider": "test"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/complete": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "in_progress") + "/complete", map[string]any{"summary": "done", "branch": "b"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/cost": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 0.01, "model": "m"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/notes": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/notes", map[string]any{"notes": "a note"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/criteria/{criterionID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/criteria/ac-1", map[string]any{"passed": true, "notes": "seen"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/log": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/log", map[string]any{"message": "a line", "event_type": "progress"}
		},
		"POST /api/v1/projects/{slug}/tickets/{ticketID}/events": func(ts *testServer, p testProject) (string, map[string]any) {
			return ticket(ts, p, "backlog") + "/events", map[string]any{
				"type": "fix_round", "data": map[string]any{"round": 1}, "source": "coordinator", "occurred_at": "2026-01-31T09:00:00Z"}
		},
		"POST /api/v1/projects/{slug}/members": func(ts *testServer, p testProject) (string, map[string]any) {
			sampleMember(ts, p, false)
			return base(p) + "/members", map[string]any{"kind": "group", "principal_id": sampleGroup, "role": "viewer"}
		},
		"PATCH /api/v1/projects/{slug}/members/{memberID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/members/" + sampleMember(ts, p, true), map[string]any{"role": "admin"}
		},
		"POST /api/v1/projects/{slug}/runs": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/runs", map[string]any{"role": "reviewer", "model": "m", "label": "a run", "estimated": false}
		},
		"PATCH /api/v1/projects/{slug}/runs/{runID}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/runs/" + created(ts, p, "/runs", map[string]any{}, "id"), map[string]any{"label": "renamed", "tokens_in": 10}
		},
		"POST /api/v1/projects/{slug}/runs/{runID}/end": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/runs/" + created(ts, p, "/runs", map[string]any{}, "id") + "/end",
				map[string]any{"status": "succeeded", "outcome": "merged", "tokens_in": 10, "tokens_out": 1, "dollars": 0.01}
		},
	}
}

// sampleGroup is a Catalyst group, and sampleMember makes it a member of the
// project, or no member of it.
const sampleGroup = "eeeeeeee-5555-4555-8555-555555555555"

func sampleMember(ts *testServer, p testProject, there bool) string {
	ts.t.Helper()
	ctx := context.Background()
	if _, err := testPool.Exec(ctx, `DELETE FROM project_members WHERE project_id = $1 AND principal_id = $2`, p.ID, sampleGroup); err != nil {
		ts.t.Fatal(err)
	}
	var id string
	if there {
		if err := testPool.QueryRow(ctx, `INSERT INTO project_members (project_id, kind, principal_id, role) VALUES ($1, 'group', $2, 'viewer') RETURNING id::text`,
			p.ID, sampleGroup).Scan(&id); err != nil {
			ts.t.Fatal(err)
		}
	}
	return id
}

// oneOfThese are the operations that need at least one of several fields and
// no one of them in particular, which a list of required fields cannot say.
// The document says it in the operation's description. The smallest body for
// such an operation carries the first of the fields the sample sends.
var oneOfThese = map[string][]string{
	"POST /api/v1/projects/{slug}/tickets/{ticketID}/dependencies":   {"blocked_by", "blocks"},
	"DELETE /api/v1/projects/{slug}/tickets/{ticketID}/dependencies": {"blocked_by", "blocks"},
	"POST /api/v1/projects/{slug}/tickets/bulk/label":                {"add", "remove"},
	"POST /api/v1/projects/{slug}/tickets/{ticketID}/log":            {"message", "metadata"},
	"PATCH /api/v1/projects/{slug}/gate-items/{itemID}":              {"state", "text", "kind"},
	"PATCH /api/v1/projects/{slug}/gate-acceptance/{acceptanceID}":   {"step", "expect", "url"},
	"PATCH /api/v1/projects/{slug}/memories/{memoryID}":              {"title", "body", "type", "review_on"},
	"PATCH /api/v1/projects/{slug}/benchmarks/{benchmarkRef}":        {"name", "area", "how", "limit_percent", "target", "method", "active"},
	// Exactly one of them, which the server checks and the description says.
	"POST /api/v1/projects/{slug}/benchmarks/{benchmarkRef}/baseline": {"run_id", "value"},
	"POST /api/v1/projects/{slug}/decisions":                          {"ticket_id", "spec_id", "lane_id", "benchmark_id"},
}

// TestOpenAPIRequiredFieldsAreTheOnesTheServerRequires sends requests to
// every operation that takes a body. A body with only the fields the document
// marks required is accepted, and leaving any one of them out is refused
// with a 4xx. So
// a field the document calls required really is, and no field the server
// insists on is missing from the list.
func TestOpenAPIRequiredFieldsAreTheOnesTheServerRequires(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	samples := bodySamples()

	// An owner-only operation is sent with an owner key, made when the first
	// one is met; every other with the project's agent key.
	ownerKey := ""
	// One for people alone is sent by somebody signed in.
	people := newSignInServer(t)
	people.catalyst.SetGroups(signintest.Group{ID: sampleGroup, Name: "Sampled"})
	theirs := people.newProject()
	// A Hadron Admin, who may do what any person may.
	person, _ := people.siteAdmin()
	keyFor := func(op *openapi.OperationObject) string {
		if op.Access != openapi.AccessOwner {
			return project.APIKey
		}
		if ownerKey == "" {
			ownerKey = ts.newOwnerKey(project, unique("owner"))
		}
		return ownerKey
	}

	for path, item := range apiDocument().Paths {
		for method, op := range item {
			key := strings.ToUpper(method) + " " + path
			schema := requestSchema(t, op)
			sample, sampled := samples[key]
			switch {
			case schema == nil && sampled:
				t.Errorf("bodySamples has %s, which takes no body", key)
				continue
			case schema == nil:
				continue
			case !sampled:
				t.Errorf("%s takes a body and bodySamples has no working request for it", key)
				continue
			}

			t.Run(key, func(t *testing.T) {
				ts, project := ts, project
				if op.Access == openapi.AccessPerson {
					ts, project = people.testServer, theirs
				}
				send := func(keep func(field string) bool) *apiResponse {
					target, full := sample(ts, project)
					body := map[string]any{}
					for field, value := range full {
						if _, known := schema.Properties[field]; !known {
							t.Fatalf("the sample sends %s, which the request schema does not have", field)
						}
						if keep(field) {
							body[field] = value
						}
					}
					if op.Access == openapi.AccessPerson {
						return person.send(strings.ToUpper(method), target, body, nil)
					}
					return ts.do(strings.ToUpper(method), target, keyFor(op), body)
				}
				required := map[string]bool{}
				for _, field := range schema.Required {
					required[field] = true
				}
				_, full := sample(ts, project)
				for field := range required {
					if _, sent := full[field]; !sent {
						t.Fatalf("%s is marked required and the sample body does not send it", field)
					}
				}

				// The smallest body: the required fields, and one of the
				// fields of which the operation needs any.
				smallest := map[string]bool{}
				for field := range required {
					smallest[field] = true
				}
				// A key's claim to be the coordinator's: a person needs none, so
				// the document does not call it required, and this is a key.
				smallest["as_coordinator"] = schema.Properties["as_coordinator"] != nil
				if alternatives := oneOfThese[key]; len(alternatives) > 0 {
					if !strings.Contains(op.Description, "at least one") {
						t.Errorf("the operation needs one of %v and its description does not say so", alternatives)
					}
					if resp := send(func(field string) bool { return required[field] }); resp.Status != http.StatusBadRequest {
						t.Errorf("a body with none of %v got %d, want 400; take the operation off oneOfThese", alternatives, resp.Status)
					}
					for _, field := range alternatives {
						if _, sent := full[field]; sent {
							smallest[field] = true
							break
						}
					}
				}

				if resp := send(func(string) bool { return true }); resp.Status < 200 || resp.Status > 299 {
					t.Fatalf("the sample body was refused: %d %s", resp.Status, resp.Body)
				}
				if resp := send(func(field string) bool { return smallest[field] }); resp.Status < 200 || resp.Status > 299 {
					t.Errorf("a body with only the required fields %v was refused: %d %s", schema.Required, resp.Status, resp.Body)
				}
				sorted := append([]string(nil), schema.Required...)
				sort.Strings(sorted)
				for _, missing := range sorted {
					resp := send(func(field string) bool { return field != missing })
					if resp.Status < 400 || resp.Status > 499 {
						t.Errorf("%s is marked required, and a body without it got %d, want a 4xx: %s", missing, resp.Status, resp.Body)
					}
				}
			})
		}
	}
}

package api_test

import (
	"net/http"
	"sort"
	"strings"
	"testing"
)

// bodySample is a request the server accepts for one operation: where to
// send it and a body that works. It is built fresh for every attempt, since
// most of these requests can be made only once against the same record.
type bodySample func(ts *testServer, p testProject) (path string, body map[string]any)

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
	specBody := map[string]any{"title": "A spec", "description": "d", "author": "sampler", "goals": []string{"g"}}

	return map[string]bodySample{
		"POST /api/v1/projects": func(ts *testServer, p testProject) (string, map[string]any) {
			s := unique("sample")
			return "/api/v1/projects", map[string]any{"name": s, "slug": s, "code": uniqueCode(), "description": "d"}
		},
		"PATCH /api/v1/projects/{slug}": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p), map[string]any{"description": "changed"}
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
		"POST /api/v1/projects/{slug}/memories": func(ts *testServer, p testProject) (string, map[string]any) {
			return base(p) + "/memories", map[string]any{"body": "a fact", "author": "sampler"}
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
	}
}

// TestOpenAPIRequiredFieldsAreTheOnesTheServerRequires sends requests to
// every operation that takes a body. A body with only the fields the document
// marks required is accepted, and leaving any one of them out is refused. So
// a field the document calls required really is, and no field the server
// insists on is missing from the list.
func TestOpenAPIRequiredFieldsAreTheOnesTheServerRequires(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	samples := bodySamples()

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
					return ts.do(strings.ToUpper(method), target, project.APIKey, body)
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

				if resp := send(func(string) bool { return true }); resp.Status < 200 || resp.Status > 299 {
					t.Fatalf("the sample body was refused: %d %s", resp.Status, resp.Body)
				}
				if resp := send(func(field string) bool { return required[field] }); resp.Status < 200 || resp.Status > 299 {
					t.Errorf("a body with only the required fields %v was refused: %d %s", schema.Required, resp.Status, resp.Body)
				}
				sorted := append([]string(nil), schema.Required...)
				sort.Strings(sorted)
				for _, missing := range sorted {
					resp := send(func(field string) bool { return field != missing })
					if resp.Status != http.StatusBadRequest {
						t.Errorf("%s is marked required, and a body without it got %d, want 400: %s", missing, resp.Status, resp.Body)
					}
				}
			})
		}
	}
}

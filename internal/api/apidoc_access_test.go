package api_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/openapi"
)

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

// fill puts a project and a ticket into a route pattern. Any other parameter
// becomes a UUID that matches nothing.
func fill(pattern, slug, ticketID string) string {
	path := strings.ReplaceAll(pattern, "{slug}", slug)
	path = strings.ReplaceAll(path, "{ticketID}", ticketID)
	return routeParam.ReplaceAllString(path, "00000000-0000-4000-8000-000000000000")
}

func refused(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// TestOpenAPIAccessIsWhatTheServerDoes sends requests to every route and
// compares what happens with the access the document states for it:
//
//   - public: served without a key, also when the server demands keys
//   - open:   the same, until sign-in is required (required_test.go)
//   - read:   served without a key, and refused without one when the server
//     runs with REQUIRE_API_KEY=true
//   - write:  refused without a key
//   - owner:  refused for an agent key and for the web UI with 403
//     OWNER_KEY_REQUIRED, and let through for an owner key
//
// The document reads the class off the method, the path and the owner guard
// (see accessOf); this is what holds that reading to the middleware.
func TestOpenAPIAccessIsWhatTheServerDoes(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticketID := ts.newTicket(project, "Access class ticket")
	routes := api.Routes(api.BuildRouter(nil, nil))

	counts := map[openapi.Access]int{}
	var ownerKey string
	for _, rt := range routes {
		access := operation(t, rt.Method, rt.Pattern).Access
		counts[access]++
		path := fill(rt.Pattern, project.Slug, ticketID)
		var body any
		if rt.Method != http.MethodGet {
			body = map[string]any{}
		}
		keyless := ts.do(rt.Method, path, "", body)

		switch access {
		case openapi.AccessPublic, openapi.AccessOpen, openapi.AccessRead:
			if refused(keyless.Status) {
				t.Errorf("%s is %s in the document and a keyless request got %d", rt.Key(), access, keyless.Status)
			}
		case openapi.AccessWrite:
			if keyless.Status != http.StatusUnauthorized {
				t.Errorf("%s is write in the document and a keyless request got %d, want 401", rt.Key(), keyless.Status)
			}
		case openapi.AccessOwner:
			if ownerKey == "" {
				ownerKey = ts.newOwnerKey(project, unique("owner"))
			}
			expectOwnerKeyRequired(t, ts.do(rt.Method, path, project.APIKey, body))
			expectOwnerKeyRequired(t, ts.doWithHeaders(rt.Method, path, "", body, ts.browserHeaders()))
			if resp := ts.do(rt.Method, path, ownerKey, body); refused(resp.Status) {
				t.Errorf("%s: an owner key got %d: %s", rt.Key(), resp.Status, resp.Body)
			}
		case openapi.AccessPerson:
			for _, resp := range []*apiResponse{ts.doWithHeaders(rt.Method, path, "", body, ts.browserHeaders()), ts.do(rt.Method, path, project.APIKey, body)} {
				if resp.Status != http.StatusForbidden || resp.errorCode(t) != "SIGN_IN_REQUIRED" {
					t.Errorf("%s is for people in the document and a request with none got %d", rt.Key(), resp.Status)
				}
			}
		case openapi.AccessProvisioning:
			if keyless.Status != http.StatusUnauthorized {
				t.Errorf("%s: a keyless request got %d, want 401", rt.Key(), keyless.Status)
			}
			if resp := ts.do(rt.Method, path, project.APIKey, body); resp.Status != http.StatusForbidden || resp.errorCode(t) != "PROVISIONING_KEY_REQUIRED" {
				t.Errorf("%s takes a provisioning key in the document and a project's key got %d", rt.Key(), resp.Status)
			}
		default:
			t.Errorf("%s has the unknown access %q", rt.Key(), access)
		}
	}
	if counts[openapi.AccessPublic] < 5 || counts[openapi.AccessRead] < 15 || counts[openapi.AccessWrite] < 25 || counts[openapi.AccessOwner] < 1 || counts[openapi.AccessPerson] < 5 {
		t.Fatalf("access classes = %v; the routes were not read as expected", counts)
	}

	if got := operation(t, http.MethodPost, "/api/v1/projects/{slug}/tickets/{ticketID}/reopen").Access; got != openapi.AccessOwner {
		t.Errorf("reopen is %s in the document, want owner", got)
	}

	// A server that demands keys: what separates read from public.
	t.Setenv("REQUIRE_API_KEY", "true")
	strict := newTestServer(t)
	for _, rt := range routes {
		access := operation(t, rt.Method, rt.Pattern).Access
		if access != openapi.AccessPublic && access != openapi.AccessRead {
			continue
		}
		path := fill(rt.Pattern, project.Slug, ticketID)
		keyless := strict.do(rt.Method, path, "", nil)
		if access == openapi.AccessPublic {
			if refused(keyless.Status) {
				t.Errorf("%s is public in the document and a server that demands keys answered %d", rt.Key(), keyless.Status)
			}
			continue
		}
		if keyless.Status != http.StatusUnauthorized {
			t.Errorf("%s is read in the document and a server that demands keys answered a keyless request with %d, want 401", rt.Key(), keyless.Status)
		}
		if keyed := strict.do(rt.Method, path, project.APIKey, nil); refused(keyed.Status) {
			t.Errorf("%s: a server that demands keys refused the project's key with %d", rt.Key(), keyed.Status)
		}
	}
}

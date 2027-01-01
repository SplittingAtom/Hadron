package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

// member gives somebody a role in a project, and returns their browser, signed
// in. An empty role leaves them out of it.
func (s *signInServer) member(p testProject, role string) (*browser, signintest.Person) {
	s.t.Helper()
	who := s.newPerson(userGroup)
	if role != "" {
		s.give(p, "person", who.ID, role)
	}
	b := s.newBrowser()
	b.open("/auth/sign-in")
	return b, who
}

func (s *signInServer) give(p testProject, kind, principal, role string) {
	s.t.Helper()
	if _, err := testPool.Exec(context.Background(),
		`INSERT INTO project_members (project_id, kind, principal_id, role) VALUES ($1, $2, $3, $4)`, p.ID, kind, principal, role); err != nil {
		s.t.Fatal(err)
	}
}

// codeAndMessage is what an error answer says, without its request id.
func codeAndMessage(r *apiResponse) string {
	var body struct {
		Error struct{ Code, Message string }
	}
	_ = json.Unmarshal(r.Body, &body)
	return body.Error.Code + ": " + body.Error.Message
}

// The table of section 5.2 of the requirement, by what a route looks like. It
// is written apart from the server's own list, so that each checks the other.
var (
	// Everyone with a role has keys of their own; whose they may change is in
	// personal_keys_test.go. An API key manages none.
	keyRoutes   = regexp.MustCompile(`/\{slug\}/keys(/|$)`)
	adminRoutes = regexp.MustCompile(`^PATCH /api/v1/projects/\{slug\}/?$|/\{slug\}/members(/|$)|/\{slug\}/audit(/export)?$|/decide$|/reopen$|/erase$|` +
		`^DELETE .*/(tickets/\{ticketID\}|specs/\{specID\}|sub-projects/\{subSlug\})$`)
	siteRoutes = regexp.MustCompile(`^([A-Z]+ /api/v1/provision(ing|ed)-keys(/\{keyID\})?|GET /api/v1/(unsigned-callers|audit(/export)?)|POST /api/v1/projects|DELETE /api/v1/projects/\{slug\}/?|POST /api/v1/projects/\{slug\}/(archive|restore))$`)
)

// needed is the rank a route takes: 0 anyone signed in, 1 Viewer, 2
// Contributor, 3 Project Admin, 4 Hadron Admin.
func needed(rt route) int {
	key := rt.method + " " + rt.pattern
	switch {
	case siteRoutes.MatchString(key):
		return 4
	case !strings.Contains(rt.pattern, "{slug}"):
		return 0
	case adminRoutes.MatchString(key):
		return 3
	case keyRoutes.MatchString(rt.pattern):
		return 1
	case isWrite(rt.method):
		return 2
	}
	return 1
}

func TestEveryRouteHoldsPeopleToTheirRole(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	callers := []struct {
		name string
		rank int
		b    *browser
	}{{name: "not a member", rank: 0}, {name: "viewer", rank: 1}, {name: "contributor", rank: 2}, {name: "admin", rank: 3}, {name: "Hadron Admin", rank: 4}}
	for i := range callers {
		role := callers[i].name
		if callers[i].rank == 0 {
			role = ""
		}
		if callers[i].rank == 4 {
			s.newPerson(adminGroup)
			callers[i].b = s.newBrowser()
			callers[i].b.open("/auth/sign-in")
			continue
		}
		callers[i].b, _ = s.member(project, role)
	}

	const nothing = "00000000-0000-4000-8000-000000000000"
	named := []string{"", "Viewer", "Contributor", "Project Admin", "Hadron Admin"}
	routes, seen := allRoutes(t, project.Slug, nothing), map[int]int{}
	for _, rt := range routes {
		need := needed(rt)
		seen[need]++
		for _, c := range callers {
			at := rt.method + " " + rt.pattern + " as " + c.name
			if need == 4 && c.rank == 4 && strings.Contains(rt.pattern, "{slug}") {
				continue // it would archive or delete the project; archive_test.go does
			}
			got := c.b.send(rt.method, rt.path, map[string]any{}, nil)
			said := codeAndMessage(got)
			refused := got.Status == http.StatusForbidden && strings.HasPrefix(said, "ROLE_REQUIRED")
			switch {
			case c.rank >= need:
				if refused || got.Status == http.StatusUnauthorized || got.Status == http.StatusNotFound && said == "NOT_FOUND: project not found" {
					t.Errorf("%s was refused: %d %s", at, got.Status, said)
				}
			case need < 4 && c.rank == 0:
				none := c.b.send(rt.method, strings.Replace(rt.path, project.Slug, "no-such-project", 1), map[string]any{}, nil)
				if got.Status != http.StatusNotFound || none.Status != got.Status || codeAndMessage(none) != said {
					t.Errorf("%s: %d %s, and for a project that does not exist %d %s", at, got.Status, said, none.Status, codeAndMessage(none))
				}
			case !refused || !strings.HasSuffix(said, named[need]):
				t.Errorf("%s: %d %s, want 403 naming %s", at, got.Status, said, named[need])
			}
		}
		// Nobody signed in: as without sign-in, while it is not required.
		if strings.Contains(rt.pattern, "/members") || rt.group == "global" && strings.HasPrefix(rt.pattern, "/api/v1/provisioning-keys") {
			continue // TestMembersAreForPeopleAlone, TestOnlyAHadronAdminHasProvisioningKeys
		}
		if got := s.do(rt.method, rt.path, "", map[string]any{}); isWrite(rt.method) != (got.Status == http.StatusUnauthorized) {
			t.Errorf("%s %s with nobody signed in: %d", rt.method, rt.pattern, got.Status)
		}
	}
	for need, least := range []int{8, 25, 40, 9, 2} {
		if seen[need] < least {
			t.Errorf("only %d routes take rank %d: %v", seen[need], need, seen)
		}
	}
}

func TestEveryRouteDeclaresItsAction(t *testing.T) {
	for _, problem := range api.UndeclaredRoutes(api.BuildRouter(nil, nil)) {
		t.Error(problem)
	}
}

func TestOnlyAHadronAdminCreatesAndDeletesProjects(t *testing.T) {
	s := newSignInServer(t)
	s.newPerson(adminGroup)
	b := s.newBrowser()
	b.open("/auth/sign-in")
	slug := unique("site")
	b.send(http.MethodPost, "/api/v1/projects", map[string]any{"name": slug, "slug": slug, "code": uniqueCode()}, nil).expectStatus(t, http.StatusCreated)
	b.send(http.MethodPost, "/api/v1/projects/"+slug+"/archive", nil, nil).expectStatus(t, http.StatusOK)
	b.send(http.MethodDelete, "/api/v1/projects/"+slug+"?confirm="+slug, nil, nil).expectStatus(t, http.StatusNoContent)
}

// Approving a spec shares its route with every other move of a spec.
func TestApprovingASpecTakesAProjectAdmin(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	base := "/api/v1/projects/" + project.Slug
	contributor, _ := s.member(project, "contributor")
	admin, _ := s.member(project, "admin")
	var spec struct{ ID, Status string }
	contributor.send(http.MethodPost, base+"/specs", map[string]any{"title": "t", "description": "d", "author": "Ada"}, nil).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	move := base + "/specs/" + spec.ID + "/transition"
	contributor.send(http.MethodPost, move, map[string]any{"status": "review"}, nil).expectStatus(t, http.StatusOK)
	approve := map[string]any{"status": "approved", "approved_by": "Ada"}
	if got := contributor.send(http.MethodPost, move, approve, nil).expectStatus(t, http.StatusForbidden); codeAndMessage(got) != "ROLE_REQUIRED: this takes the role Project Admin" {
		t.Errorf("told %q", codeAndMessage(got))
	}
	admin.send(http.MethodPost, move, approve, nil).expectStatus(t, http.StatusOK).decodeData(t, &spec)
	if spec.Status != "approved" {
		t.Errorf("status %s", spec.Status)
	}
}

func TestAContributorCancelsATicketAndDoesNotDeleteIt(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	ticket := "/api/v1/projects/" + project.Slug + "/tickets/" + s.newTicket(project, "Not needed")
	b, _ := s.member(project, "contributor")
	b.send(http.MethodDelete, ticket, nil, nil).expectStatus(t, http.StatusForbidden)
	b.send(http.MethodPost, ticket+"/transition", map[string]any{"status": "cancelled", "reason": "not needed"}, nil).expectStatus(t, http.StatusOK)
}

// A person's role is the highest of their own and their groups'.
func TestAGroupGivesARole(t *testing.T) {
	const team, other = "cccccccc-3333-4333-8333-333333333333", "dddddddd-4444-4444-8444-444444444444"
	s := newSignInServer(t)
	project := s.newProject()
	who := s.newPerson(userGroup, team)
	s.give(project, "person", who.ID, "viewer")
	s.give(project, "group", other, "admin")
	s.give(project, "person", team, "admin") // a group's id is not a person's
	b := s.newBrowser()
	b.open("/auth/sign-in")
	note := func(want int) {
		t.Helper()
		b.send(http.MethodPost, "/api/v1/projects/"+project.Slug+"/memories", map[string]any{"body": "a note"}, nil).expectStatus(t, want)
	}
	note(http.StatusForbidden)
	s.give(project, "group", team, "contributor")
	note(http.StatusCreated)
}

// A key is the key's, whoever's browser it is sent from.
func TestAKeyIsNotHeldToARole(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	b, _ := s.member(project, "viewer")
	b.send(http.MethodPost, "/api/v1/projects/"+project.Slug+"/memories", map[string]any{"body": "a note"},
		map[string]string{"X-API-Key": project.APIKey}).expectStatus(t, http.StatusCreated)
}

func TestARoleThatCannotBeReadIsNotARole(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	b, _ := s.member(project, "admin")
	if _, err := testPool.Exec(context.Background(), `ALTER TABLE project_members RENAME TO project_members_away`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := testPool.Exec(context.Background(), `ALTER TABLE project_members_away RENAME TO project_members`); err != nil {
			t.Fatal(err)
		}
	})
	b.send(http.MethodGet, "/api/v1/projects/"+project.Slug, nil, nil).expectStatus(t, http.StatusInternalServerError)
}

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

type memberRow struct {
	ID, Kind, Role, Name, Email string
	PrincipalID                 string `json:"principal_id"`
	Missing                     bool
}

// audit returns the actions and details of a project's audit entries.
func (s *signInServer) audit(p testProject) []string {
	s.t.Helper()
	rows, err := testPool.Query(context.Background(), `SELECT action || ' ' || actor || ' ' || (detail - 'principal_id')::text FROM audit_log WHERE project_id = $1 ORDER BY id`, p.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, line)
	}
	return out
}

func TestMembers(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, ada := s.member(project, "admin")
	path := "/api/v1/projects/" + project.Slug + "/members"
	team := signintest.Group{ID: uuid.NewString(), Name: "Platform team"}
	s.catalyst.SetGroups(team)
	bob := s.newPerson(userGroup, team.ID)

	var found struct {
		Items []memberRow
		More  bool
	}
	admin.send(http.MethodGet, path+"/search?q="+bob.Email[:8], nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &found)
	if len(found.Items) != 1 || found.More || found.Items[0].PrincipalID != bob.ID || found.Items[0].Name != bob.Name || found.Items[0].Email != bob.Email {
		t.Fatalf("found %+v", found)
	}
	admin.send(http.MethodGet, path+"/search?q=PLATFORM", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &found)
	if len(found.Items) != 1 || found.Items[0].Kind != "group" || found.Items[0].PrincipalID != team.ID {
		t.Fatalf("found %+v", found)
	}
	for range 11 {
		s.newPerson()
	}
	admin.send(http.MethodGet, path+"/search?q=example.com", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &found)
	if len(found.Items) != 10 || !found.More {
		t.Errorf("%d found, more %v", len(found.Items), found.More)
	}
	for _, q := range []string{"", "a", "%20a%20", strings.Repeat("a", 101)} {
		admin.send(http.MethodGet, path+"/search?q="+q, nil, nil).expectStatus(t, http.StatusBadRequest)
	}

	add := func(kind, id, role string) *apiResponse {
		return admin.send(http.MethodPost, path, map[string]any{"kind": kind, "principal_id": id, "role": role}, nil)
	}
	var person, group memberRow
	add("person", bob.ID, "viewer").expectStatus(t, http.StatusCreated).decodeData(t, &person)
	add("group", team.ID, "contributor").expectStatus(t, http.StatusCreated).decodeData(t, &group)
	if person.Name != bob.Name || person.Email != bob.Email || group.Name != team.Name {
		t.Errorf("added %+v and %+v", person, group)
	}
	if code := add("person", bob.ID, "admin").expectStatus(t, http.StatusConflict).errorCode(t); code != "DUPLICATE_MEMBER" {
		t.Error(code)
	}
	gone := s.newPerson(userGroup)
	s.catalyst.Change(gone.ID, func(p *signintest.Person) { p.Deactivated = true })
	for _, wrong := range [][3]string{{"person", uuid.NewString(), "viewer"}, {"person", gone.ID, "viewer"}, {"group", uuid.NewString(), "viewer"},
		{"person", team.ID, "viewer"}, {"person", ada.ID, "owner"}, {"robot", ada.ID, "viewer"}, {"person", ada.ID, ""}, {"", ada.ID, "viewer"}} {
		add(wrong[0], wrong[1], wrong[2]).expectStatus(t, http.StatusBadRequest)
	}

	one := path + "/" + person.ID
	admin.send(http.MethodPatch, one, map[string]any{"role": "contributor"}, nil).expectStatus(t, http.StatusOK).decodeData(t, &person)
	admin.send(http.MethodPatch, one, map[string]any{"role": "contributor"}, nil).expectStatus(t, http.StatusOK) // nothing to record
	admin.send(http.MethodPatch, one, map[string]any{"role": ""}, nil).expectStatus(t, http.StatusBadRequest)
	if person.Role != "contributor" {
		t.Errorf("role %s", person.Role)
	}
	// A member of another project is not one of this.
	other := s.newProject()
	otherAdmin, _ := s.member(other, "admin")
	elsewhere := "/api/v1/projects/" + other.Slug + "/members/"
	otherAdmin.send(http.MethodPatch, elsewhere+person.ID, map[string]any{"role": "admin"}, nil).expectStatus(t, http.StatusNotFound)
	otherAdmin.send(http.MethodDelete, elsewhere+person.ID, nil, nil).expectStatus(t, http.StatusNotFound)
	otherAdmin.send(http.MethodDelete, elsewhere+"x", nil, nil).expectStatus(t, http.StatusBadRequest)
	otherAdmin.send(http.MethodPatch, elsewhere+"x", map[string]any{"role": "admin"}, nil).expectStatus(t, http.StatusBadRequest)

	// A group that was renamed has its new name, and one that is gone is marked.
	list := func() map[string]memberRow {
		var members []memberRow
		admin.send(http.MethodGet, path, nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &members)
		by := map[string]memberRow{}
		for _, m := range members {
			by[m.PrincipalID] = m
		}
		return by
	}
	s.catalyst.SetGroups(signintest.Group{ID: team.ID, Name: "Platform"})
	if m := list(); len(m) != 3 || m[team.ID].Name != "Platform" || m[team.ID].Missing {
		t.Errorf("members %+v", m)
	}
	s.catalyst.SetGroups()
	if m := list(); !m[team.ID].Missing || m[bob.ID].Missing {
		t.Errorf("members %+v", m)
	}
	s.catalyst.SetDown(true)
	if m := list(); m[team.ID].Missing {
		t.Error("a group is missing because Catalyst could not be asked")
	}
	for _, r := range []*apiResponse{add("person", bob.ID, "viewer"), add("group", team.ID, "viewer"), admin.send(http.MethodGet, path+"/search?q=ada", nil, nil)} {
		if code := r.expectStatus(t, http.StatusServiceUnavailable).errorCode(t); code != "DIRECTORY_UNAVAILABLE" {
			t.Error(code)
		}
	}
	s.catalyst.SetDown(false)

	admin.send(http.MethodDelete, one, nil, nil).expectStatus(t, http.StatusNoContent)
	admin.send(http.MethodDelete, one, nil, nil).expectStatus(t, http.StatusNotFound)
	want := []string{"member_added " + ada.Name + ` {"kind": "person", "name": "` + bob.Name + `", "role": "viewer"}`,
		"member_added " + ada.Name + ` {"kind": "group", "name": "Platform team", "role": "contributor"}`,
		"member_changed " + ada.Name + ` {"was": "viewer", "kind": "person", "name": "` + bob.Name + `", "role": "contributor"}`,
		"member_removed " + ada.Name + ` {"kind": "person", "name": "` + bob.Name + `", "role": "contributor"}`}
	if got := s.audit(project); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s", strings.Join(got, "\n"))
	}
}

// A role given on the page counts at the person's next request, and so does
// taking it away.
func TestAMemberIsLetInAndOut(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, _ := s.member(project, "admin")
	bobs, bob := s.member(project, "")
	base := "/api/v1/projects/" + project.Slug
	bobs.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusNotFound)
	var m memberRow
	admin.send(http.MethodPost, base+"/members", map[string]any{"kind": "person", "principal_id": bob.ID, "role": "viewer"}, nil).
		expectStatus(t, http.StatusCreated).decodeData(t, &m)
	bobs.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusOK)
	admin.send(http.MethodDelete, base+"/members/"+m.ID, nil, nil).expectStatus(t, http.StatusNoContent)
	bobs.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusNotFound)
}

// Whoever could add a member without signing in could make themselves one.
func TestMembersAreForPeopleAlone(t *testing.T) {
	signedOut, off := newSignInServer(t), newTestServer(t)
	for _, ts := range []*testServer{signedOut.testServer, off} {
		project := ts.newProject()
		owner := ts.newOwnerKey(project, "owner")
		path := "/api/v1/projects/" + project.Slug + "/members"
		one := path + "/" + uuid.NewString()
		body := map[string]any{"kind": "person", "principal_id": uuid.NewString(), "role": "admin"}
		for _, rt := range [][2]string{{http.MethodGet, path}, {http.MethodGet, path + "/search?q=ada"}, {http.MethodPost, path}, {http.MethodPatch, one}, {http.MethodDelete, one}} {
			for _, r := range []*apiResponse{ts.do(rt[0], rt[1], owner, body), ts.do(rt[0], rt[1], project.APIKey, body), ts.doWithHeaders(rt[0], rt[1], "", body, ts.browserHeaders())} {
				if code := r.expectStatus(t, http.StatusForbidden).errorCode(t); code != "SIGN_IN_REQUIRED" {
					t.Errorf("%s %s: %s", rt[0], rt[1], code)
				}
			}
		}
	}
}

func TestAHadronAdminsVisitsAreLoggedOnce(t *testing.T) {
	s := newSignInServer(t)
	visited, joined := s.newProject(), s.newProject()
	root := s.newPerson(adminGroup)
	s.give(joined, "person", root.ID, "viewer")
	enter := func() *browser {
		b := s.newBrowser()
		b.open("/auth/sign-in")
		return b
	}
	b := enter()
	for _, p := range []testProject{visited, joined} {
		for range 2 {
			b.send(http.MethodGet, "/api/v1/projects/"+p.Slug+"/tickets", nil, nil).expectStatus(t, http.StatusOK)
		}
	}
	entry := "admin_visit " + root.Name + " {}"
	if got := s.audit(visited); len(got) != 1 || got[0] != entry {
		t.Errorf("visits: %q", got)
	}
	enter().send(http.MethodGet, "/api/v1/projects/"+visited.Slug, nil, nil).expectStatus(t, http.StatusOK)
	if got := s.audit(visited); len(got) != 2 {
		t.Errorf("visits of two sessions: %q", got)
	}
	if got := s.audit(joined); len(got) != 0 {
		t.Errorf("visits of a member: %q", got)
	}
	// A visit that cannot be logged does not happen.
	defer breakTable(t, "audit_log", "INSERT")()
	enterAgain := s.newProject()
	b.send(http.MethodGet, "/api/v1/projects/"+enterAgain.Slug, nil, nil).expectStatus(t, http.StatusInternalServerError)
}

func TestAHadronAdminSeesWhichProjectsHaveNoAdmin(t *testing.T) {
	s := newSignInServer(t)
	without, with := s.newProject(), s.newProject()
	s.give(without, "person", uuid.NewString(), "contributor")
	s.give(with, "group", uuid.NewString(), "admin")
	s.newPerson(adminGroup)
	b := s.newBrowser()
	b.open("/auth/sign-in")
	flags := func(r *apiResponse) map[string]bool {
		var list struct {
			Items []struct {
				Slug    string
				NoAdmin *bool `json:"no_admin"`
			}
		}
		r.expectStatus(t, http.StatusOK).decodeData(t, &list)
		out := map[string]bool{}
		for _, p := range list.Items {
			out[p.Slug] = p.NoAdmin != nil && *p.NoAdmin
		}
		return out
	}
	if got := flags(b.send(http.MethodGet, "/api/v1/projects?per_page=100", nil, nil)); !got[without.Slug] || got[with.Slug] {
		t.Errorf("without %v, with %v", got[without.Slug], got[with.Slug])
	}
	if raw, _ := json.Marshal(flags(s.do(http.MethodGet, "/api/v1/projects?per_page=100", "", nil))); strings.Contains(string(raw), "true") {
		t.Error("told to somebody who is not a Hadron Admin")
	}
}

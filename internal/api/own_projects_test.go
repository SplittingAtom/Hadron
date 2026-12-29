package api_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/signin"
)

type listed struct {
	Slug        string
	ProjectSlug string `json:"project_slug"`
	YourRole    string `json:"your_role"`
	Body        string
	Author      string
	ID          string
}

type listedPage struct{ Items []listed }

func slugsOf(list []listed) []string {
	out := []string{}
	for _, l := range list {
		out = append(out, l.Slug+l.ProjectSlug)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// busyProject is a project with something in every list that spans projects.
func (s *signInServer) busyProject() testProject {
	s.t.Helper()
	p := s.newProject()
	id := s.newTicket(p, "secret of "+p.Slug)
	base := "/api/v1/projects/" + p.Slug
	s.do(http.MethodPost, base+"/tickets/"+id+"/transition", p.APIKey, map[string]any{"status": "ready"}).expectStatus(s.t, http.StatusOK)
	s.do(http.MethodPost, base+"/tickets/"+id+"/claim", p.APIKey, map[string]any{"agent_id": "agent-of-" + p.Slug}).expectStatus(s.t, http.StatusOK)
	s.do(http.MethodPost, base+"/tickets/"+id+"/log", p.APIKey, map[string]any{"event_type": "progress", "message": "m"}).expectStatus(s.t, http.StatusCreated)
	s.do(http.MethodPost, "/api/v1/suggestions", p.APIKey, map[string]any{"project_slug": p.Slug, "body": "idea of " + p.Slug}).expectStatus(s.t, http.StatusCreated)
	return p
}

func TestListsThatSpanProjectsHoldThePersonsOwn(t *testing.T) {
	s := newSignInServer(t)
	mine, shared, hidden := s.busyProject(), s.busyProject(), s.busyProject()
	group := uuid.NewString()
	me := s.newPerson(userGroup, group)
	b := s.newBrowser()
	b.open("/auth/sign-in")
	s.give(mine, "person", me.ID, "contributor")
	s.give(shared, "group", group, "viewer")
	s.give(mine, "group", group, "viewer") // the higher role counts
	want := []string{mine.Slug, shared.Slug}
	sort.Strings(want)

	// The counts and the pages are of their own projects.
	for _, path := range []string{"/api/v1/projects", "/api/v1/suggestions", "/api/v1/suggestions?status=open"} {
		var all []listed
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		for page := 1; page <= 2; page++ {
			got := b.send(http.MethodGet, fmt.Sprintf("%s%sper_page=1&page=%d", path, sep, page), nil, nil).expectStatus(t, http.StatusOK)
			if !strings.Contains(string(got.Body), `"total":2`) {
				t.Errorf("%s: %s", path, got.Body)
			}
			var one listedPage
			got.decodeData(t, &one)
			if len(one.Items) != 1 {
				t.Fatalf("%s page %d holds %d", path, page, len(one.Items))
			}
			all = append(all, one.Items...)
		}
		if got := slugsOf(all); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
		for _, l := range all {
			if l.Slug == mine.Slug && l.YourRole != "contributor" || l.Slug == shared.Slug && l.YourRole != "viewer" {
				t.Errorf("role in %s: %q", l.Slug, l.YourRole)
			}
		}
	}

	// The feed, whatever is asked of it.
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"", want},
		{"?projects=" + hidden.Slug + "," + shared.Slug, []string{shared.Slug}},
		{"?projects=" + hidden.Slug, nil},
		{"?projects=", nil},
	} {
		body := string(b.send(http.MethodGet, "/api/v1/activity"+tt.query, nil, nil).expectStatus(t, http.StatusOK).Body)
		for _, p := range []testProject{mine, shared, hidden} {
			if got := strings.Contains(body, p.Slug); got != slices.Contains(tt.want, p.Slug) {
				t.Errorf("activity%s names %s: %v", tt.query, p.Slug, got)
			}
		}
	}

	// Somebody with no project sees none; a Hadron Admin and, while sign-in is
	// optional, somebody not signed in see every one.
	nobody, _ := s.member(mine, "")
	s.newPerson(adminGroup)
	admin := s.newBrowser()
	admin.open("/auth/sign-in")
	for _, path := range []string{"/api/v1/projects?per_page=200", "/api/v1/suggestions?per_page=200", "/api/v1/activity?limit=200"} {
		if body := string(nobody.send(http.MethodGet, path, nil, nil).expectStatus(t, http.StatusOK).Body); strings.Contains(body, mine.Slug) || strings.Contains(body, hidden.Slug) {
			t.Errorf("%s for somebody with no project: %s", path, body)
		}
		if body := string(admin.send(http.MethodGet, path, nil, nil).expectStatus(t, http.StatusOK).Body); !strings.Contains(body, hidden.Slug) {
			t.Errorf("%s for a Hadron Admin leaves a project out", path)
		}
		if body := string(s.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusOK).Body); !strings.Contains(body, hidden.Slug) {
			t.Errorf("%s with nobody signed in leaves a project out", path)
		}
	}
}

func TestSuggestionsHoldPeopleToTheirRole(t *testing.T) {
	s := newSignInServer(t)
	project, hidden := s.busyProject(), s.busyProject()
	contributor, ada := s.member(project, "contributor")
	viewer, _ := s.member(project, "viewer")
	var all, own listedPage
	s.do(http.MethodGet, "/api/v1/suggestions?per_page=200", "", nil).decodeData(t, &all)
	ids := map[string]string{}
	for _, l := range all.Items {
		ids[l.ProjectSlug] = l.ID
	}
	create := func(b *browser, slug string) *apiResponse {
		return b.send(http.MethodPost, "/api/v1/suggestions", map[string]any{"project_slug": slug, "body": "b", "author": "Somebody Else"}, nil)
	}
	update := func(b *browser, id string) *apiResponse {
		return b.send(http.MethodPatch, "/api/v1/suggestions?id="+id, map[string]any{"status": "accepted"}, nil)
	}
	const nothing = "00000000-0000-4000-8000-000000000000"

	create(contributor, project.Slug).expectStatus(t, http.StatusCreated)
	update(contributor, ids[project.Slug]).expectStatus(t, http.StatusOK)
	for _, got := range []*apiResponse{create(viewer, project.Slug), update(viewer, ids[project.Slug])} {
		if got.Status != http.StatusForbidden || codeAndMessage(got) != "ROLE_REQUIRED: this takes the role Contributor" {
			t.Errorf("a viewer: %d %s", got.Status, codeAndMessage(got))
		}
	}
	// A hidden project's are as one that does not exist.
	for _, pair := range [][2]*apiResponse{
		{create(contributor, hidden.Slug), create(contributor, "no-such-project")},
		{update(contributor, ids[hidden.Slug]), update(contributor, nothing)},
	} {
		if pair[0].Status < 400 || pair[0].Status != pair[1].Status || codeAndMessage(pair[0]) != codeAndMessage(pair[1]) {
			t.Errorf("hidden: %d %s, unknown: %d %s", pair[0].Status, codeAndMessage(pair[0]), pair[1].Status, codeAndMessage(pair[1]))
		}
	}
	contributor.send(http.MethodGet, "/api/v1/suggestions", nil, nil).decodeData(t, &own)
	if len(own.Items) != 2 || own.Items[0].Author != ada.Name {
		t.Errorf("suggestions: %+v", own)
	}
}

func TestOwnProjectsThatCannotBeReadAreNotGuessed(t *testing.T) {
	s := newSignInServer(t)
	project := s.busyProject()
	b, _ := s.member(project, "contributor")
	rename := func(from, to string) {
		if _, err := testPool.Exec(context.Background(), `ALTER TABLE project_members RENAME `+from+` TO `+to); err != nil {
			t.Fatal(err)
		}
	}
	rename("role", "role_gone")
	defer rename("role_gone", "role")
	for _, path := range []string{"/api/v1/projects", "/api/v1/suggestions", "/api/v1/activity"} {
		b.send(http.MethodGet, path, nil, nil).expectStatus(t, http.StatusInternalServerError)
	}
	b.send(http.MethodPost, "/api/v1/suggestions", map[string]any{"project_slug": project.Slug, "body": "b"}, nil).expectStatus(t, http.StatusInternalServerError)
	b.send(http.MethodPatch, "/api/v1/suggestions?id=00000000-0000-4000-8000-000000000000", map[string]any{"status": "accepted"}, nil).expectStatus(t, http.StatusInternalServerError)
}

// metaless leaves out an answer's request id and time.
func metaless(body string) string { return metaPart.ReplaceAllString(body, "") }

var metaPart = regexp.MustCompile(`"meta":\{[^}]*\}`)

// What a public route answers does not change when a project is made, and
// names nothing of it.
func TestPublicRoutesHoldNoProjectData(t *testing.T) {
	s := newSignInServer(t)
	public := []string{"/health", "/ready"}
	for route, action := range api.RouteActions {
		method, path, _ := strings.Cut(route, " ")
		if action != policy.Public || path == "/api/v1/metrics" {
			continue // the metrics carry project names, and have a token for it
		}
		if method != http.MethodGet {
			t.Errorf("%s is public and writes", route)
		}
		public = append(public, path)
	}
	if len(public) != 7 {
		t.Errorf("public routes: %q", public)
	}
	read := func(path string) string {
		return string(s.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusOK).Body)
	}
	before := map[string]string{}
	for _, path := range public {
		before[path] = read(path)
	}
	p := s.busyProject()
	for _, path := range public {
		after := read(path)
		if strings.Contains(after, p.Slug) || strings.Contains(after, p.ID) {
			t.Errorf("%s names a project", path)
		}
		if path != "/api/v1/me" && metaless(after) != metaless(before[path]) {
			t.Errorf("%s changed when a project was made", path)
		}
	}
}

func TestWhereSignInIsRequiredTheMetricsTakeTheirToken(t *testing.T) {
	get := func(s *signInServer, header http.Header) int {
		req, _ := http.NewRequest(http.MethodGet, s.URL+"/api/v1/metrics", nil)
		req.Header = header
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	token := http.Header{"Authorization": {"Bearer scrape-s3cret"}}
	t.Setenv("HADRON_METRICS_TOKEN", "")
	unset := newSignInServerIn(t, signin.ModeRequired)
	for _, header := range []http.Header{{}, token} {
		if got := get(unset, header); got != http.StatusUnauthorized {
			t.Errorf("no token set, %v: %d", header, got)
		}
	}
	admin, _ := unset.member(unset.newProject(), "admin")
	admin.send(http.MethodGet, "/api/v1/metrics", nil, nil).expectStatus(t, http.StatusUnauthorized)
	if got := get(newSignInServer(t), http.Header{}); got != http.StatusOK {
		t.Errorf("optional, no token set: %d", got)
	}
	t.Setenv("HADRON_METRICS_TOKEN", "scrape-s3cret")
	set := newSignInServerIn(t, signin.ModeRequired)
	if got := get(set, http.Header{}); got != http.StatusUnauthorized {
		t.Errorf("without the token: %d", got)
	}
	if got := get(set, token); got != http.StatusOK {
		t.Errorf("with the token: %d", got)
	}
}

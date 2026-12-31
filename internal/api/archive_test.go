package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
)

func (s *signInServer) hadronAdmin() *browser {
	s.newPerson(adminGroup)
	b := s.newBrowser()
	b.open("/auth/sign-in")
	return b
}

// snapshot is what a project holds, as its reads tell it.
func (s *signInServer) snapshot(p testProject) string {
	s.t.Helper()
	base := "/api/v1/projects/" + p.Slug
	var all strings.Builder
	for _, path := range []string{"/tickets", "/specs", "/lanes", "/sub-projects", "/decisions"} {
		all.WriteString(metaless(string(s.do(http.MethodGet, base+path, p.APIKey, nil).expectStatus(s.t, http.StatusOK).Body)))
	}
	return all.String()
}

func TestArchivingAProject(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			project := s.busyProject()
			admin := s.hadronAdmin()
			projectAdmin, _ := s.member(project, "admin")
			base := "/api/v1/projects/" + project.Slug
			before := s.snapshot(project)
			var planner keyView
			projectAdmin.makeKey(project, map[string]any{"name": "plan", "tool_set": "planner"}).expectStatus(t, http.StatusCreated).decodeData(t, &planner)
			mcp := s.mcp(planner.Secret)
			// What a key may never do where sign-in is required is refused as that first.
			keyRefused := func(needsAdmin bool) (int, string) {
				if needsAdmin && mode == signin.ModeRequired {
					return http.StatusForbidden, "SIGN_IN_REQUIRED"
				}
				return http.StatusConflict, "PROJECT_ARCHIVED"
			}

			// For a Hadron Admin alone.
			for _, path := range []string{base + "/archive", base + "/restore"} {
				if got := projectAdmin.send(http.MethodPost, path, nil, nil); codeAndMessage(got) != "ROLE_REQUIRED: this takes the role Hadron Admin" {
					t.Errorf("a Project Admin: %s", codeAndMessage(got))
				}
				if code := s.do(http.MethodPost, path, project.APIKey, nil).expectStatus(t, http.StatusForbidden).errorCode(t); code != "SIGN_IN_REQUIRED" {
					t.Errorf("a key: %s", code)
				}
			}
			for range 2 { // the second time nothing changes
				var got struct {
					ArchivedAt string `json:"archived_at"`
				}
				admin.send(http.MethodPost, base+"/archive", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
				if got.ArchivedAt == "" {
					t.Error("not archived")
				}
			}

			// Read-only, for everybody and by every way in.
			for _, rt := range allRoutes(t, project.Slug, "00000000-0000-4000-8000-000000000000") {
				if !isWrite(rt.method) || !strings.Contains(rt.pattern, "{slug}") || siteRoutes.MatchString(rt.method+" "+rt.pattern) {
					continue
				}
				if got := admin.send(rt.method, rt.path, map[string]any{}, nil); got.Status != http.StatusConflict || got.errorCode(t) != "PROJECT_ARCHIVED" {
					t.Errorf("%s %s as a Hadron Admin: %d", rt.method, rt.pattern, got.Status)
				}
				status, code := keyRefused(needed(rt) >= 3 || keyRoutes.MatchString(rt.pattern))
				if got := s.do(rt.method, rt.path, project.APIKey, map[string]any{}); got.Status != status || got.errorCode(t) != code {
					t.Errorf("%s %s with its key: %d", rt.method, rt.pattern, got.Status)
				}
			}
			for _, path := range []string{base, base + "/restore"} {
				method := map[bool]string{true: http.MethodPost, false: http.MethodDelete}[strings.HasSuffix(path, "restore")]
				status, want := keyRefused(true)
				if code := s.do(method, path, project.APIKey, nil).expectStatus(t, status).errorCode(t); code != want {
					t.Errorf("%s %s with a key: %s", method, path, code)
				}
			}
			mcp.refuse(t, "hadron_remember", map[string]any{"note": "x"}, "archived and read-only")
			mcp.refuse(t, "hadron_file", map[string]any{}, "archived and read-only")
			mcp.call(t, "hadron_find", map[string]any{"text": "secret"})
			s.do(http.MethodPost, "/api/v1/suggestions", project.APIKey, map[string]any{"project_slug": project.Slug, "body": "b"}).expectStatus(t, http.StatusConflict)

			// Out of the lists, for a Hadron Admin too, and still there to read.
			for _, path := range []string{"/api/v1/projects?per_page=200", "/api/v1/projects?archived=false&per_page=200", "/api/v1/activity?limit=200", "/api/v1/suggestions?per_page=200"} {
				if strings.Contains(string(admin.send(http.MethodGet, path, nil, nil).expectStatus(t, http.StatusOK).Body), project.Slug) {
					t.Errorf("%s has an archived project", path)
				}
			}
			for name, b := range map[string]*browser{"Hadron Admin": admin, "Project Admin": projectAdmin} {
				if !strings.Contains(string(b.send(http.MethodGet, "/api/v1/projects?archived=true&per_page=200", nil, nil).expectStatus(t, http.StatusOK).Body), project.Slug) {
					t.Errorf("a %s does not find it among the archived", name)
				}
			}
			if after := s.snapshot(project); after != before {
				t.Errorf("archiving changed it:\n%s\n%s", before, after)
			}

			// Restoring brings everything back.
			for range 2 {
				admin.send(http.MethodPost, base+"/restore", nil, nil).expectStatus(t, http.StatusOK)
			}
			if after := s.snapshot(project); after != before {
				t.Errorf("not as it was:\n%s\n%s", before, after)
			}
			if !strings.Contains(string(admin.send(http.MethodGet, "/api/v1/activity?limit=200", nil, nil).Body), project.Slug) {
				t.Error("a restored project is not in the feed")
			}
			s.newTicket(project, "written again")
			if got := strings.Join(s.audit(project), "\n"); strings.Count(got, "project_archived") != 1 || strings.Count(got, "project_restored") != 1 {
				t.Errorf("audit: %s", got)
			}
		})
	}
}

func TestDeletingAProjectAsAPerson(t *testing.T) {
	s := newSignInServer(t)
	project := s.busyProject()
	admin := s.hadronAdmin()
	projectAdmin, _ := s.member(project, "admin")
	base := "/api/v1/projects/" + project.Slug
	var got struct{ Name string }
	admin.send(http.MethodGet, base, nil, nil).decodeData(t, &got)
	named := base + "?confirm=" + url.QueryEscape(got.Name)

	projectAdmin.send(http.MethodDelete, named, nil, nil).expectStatus(t, http.StatusForbidden)
	if code := admin.send(http.MethodDelete, named, nil, nil).expectStatus(t, http.StatusConflict).errorCode(t); code != "PROJECT_NOT_ARCHIVED" {
		t.Errorf("in use: %s", code)
	}
	admin.send(http.MethodPost, base+"/archive", nil, nil).expectStatus(t, http.StatusOK)
	projectAdmin.send(http.MethodDelete, named, nil, nil).expectStatus(t, http.StatusForbidden)
	for _, path := range []string{base, base + "?confirm=" + url.QueryEscape(strings.ToUpper(got.Name))} {
		admin.send(http.MethodDelete, path, nil, nil).expectStatus(t, http.StatusBadRequest)
	}
	mend := breakTable(t, "projects", "DELETE")
	admin.send(http.MethodDelete, named, nil, nil).expectStatus(t, http.StatusInternalServerError)
	mend()
	admin.send(http.MethodDelete, named, nil, nil).expectStatus(t, http.StatusNoContent)
	admin.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusNotFound)
	log := s.audit(project)
	if last := log[len(log)-1]; !strings.HasPrefix(last, "project_deleted") || !strings.Contains(last, got.Name) || strings.Count(strings.Join(log, " "), "project_deleted") != 1 {
		t.Errorf("audit: %q", log)
	}
}

func TestAHadronAdminCreatesAProject(t *testing.T) {
	s := newSignInServer(t)
	slug := unique("made")
	body := map[string]any{"name": "Made", "slug": slug, "code": strings.ToUpper(strings.ReplaceAll(slug, "-", ""))[:8]}
	user := s.newBrowser()
	s.newPerson(userGroup)
	user.open("/auth/sign-in")
	user.send(http.MethodPost, "/api/v1/projects", body, nil).expectStatus(t, http.StatusForbidden)
	admin := s.hadronAdmin()
	var made testProject
	admin.send(http.MethodPost, "/api/v1/projects", body, nil).expectStatus(t, http.StatusCreated).decodeData(t, &made)
	if got := s.audit(made); len(got) != 1 || !strings.HasPrefix(got[0], "project_created") {
		t.Errorf("audit: %q", got)
	}
}

// Without sign-in a project is deleted as it always was, archived or not.
func TestWithoutSignInDeletingIsAsItWas(t *testing.T) {
	ts := newTestServer(t)
	for _, archived := range []bool{false, true} {
		project := ts.newProject()
		base := "/api/v1/projects/" + project.Slug
		if archived {
			ts.do(http.MethodPost, base+"/archive", project.APIKey, nil).expectStatus(t, http.StatusOK)
			ts.do(http.MethodPatch, base, project.APIKey, map[string]any{"name": "n"}).expectStatus(t, http.StatusConflict)
			ts.do(http.MethodPost, base+"/restore", project.APIKey, nil).expectStatus(t, http.StatusOK)
			ts.do(http.MethodPatch, base, project.APIKey, map[string]any{"name": "n"}).expectStatus(t, http.StatusOK)
			ts.do(http.MethodPost, base+"/archive", project.APIKey, nil).expectStatus(t, http.StatusOK)
		}
		ts.do(http.MethodDelete, base+"?confirm=wrong", project.APIKey, nil).expectStatus(t, http.StatusBadRequest)
		ts.do(http.MethodDelete, base, project.APIKey, nil).expectStatus(t, http.StatusNoContent)
	}
}

func TestMetricsLeaveArchivedProjectsOut(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ts.do(http.MethodPost, "/api/v1/projects/"+project.Slug+"/lanes", project.APIKey, map[string]any{"name": "L"}).expectStatus(t, http.StatusCreated)
	scrape := func() string { // a server of its own each time: a scrape is kept for 10 seconds
		return string(newTestServer(t).do(http.MethodGet, "/api/v1/metrics", "", nil).expectStatus(t, http.StatusOK).Body)
	}
	if !strings.Contains(scrape(), project.Slug) {
		t.Fatal("the metrics leave a project out")
	}
	ts.do(http.MethodPost, "/api/v1/projects/"+project.Slug+"/archive", project.APIKey, nil).expectStatus(t, http.StatusOK)
	if strings.Contains(scrape(), project.Slug) {
		t.Error("the metrics have an archived project")
	}
}

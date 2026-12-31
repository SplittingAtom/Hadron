package api_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/admin"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/signin"
)

const auditPath = "/api/v1/audit"

func projectAudit(p testProject) string { return "/api/v1/projects/" + p.Slug + "/audit" }

type auditEntry struct {
	ID          int64
	At          time.Time
	Action      string
	Actor       string
	UserID      string `json:"user_id"`
	ProjectID   string `json:"project_id"`
	ProjectSlug string `json:"project_slug"`
	Detail      map[string]any
}

// auditLog reads the log as a list, all pages of it, and as an export, and
// fails unless both have the same entries.
func (b *browser) auditLog(path, query string) (entries []auditEntry) {
	t := b.s.t
	t.Helper()
	for page := 1; ; page++ {
		var items []auditEntry
		total := b.send(http.MethodGet, fmt.Sprintf("%s?%s&per_page=200&page=%d", path, query, page), nil, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
		entries = append(entries, items...)
		if len(entries) >= total || len(items) == 0 {
			break
		}
	}
	rows := b.auditExport(path, query)
	if len(rows) != len(entries) {
		t.Fatalf("%s?%s: %d entries listed and %d exported", path, query, len(entries), len(rows))
	}
	for i, e := range entries {
		if rows[i]["id"] != fmt.Sprint(e.ID) || rows[i]["action"] != e.Action || rows[i]["user_id"] != e.UserID || rows[i]["project_id"] != e.ProjectID {
			t.Errorf("listed %+v and exported %v", e, rows[i])
		}
	}
	return entries
}

func (b *browser) auditExport(path, query string) (rows []map[string]string) {
	t := b.s.t
	t.Helper()
	body := b.send(http.MethodGet, path+"/export?"+query, nil, nil).expectStatus(t, http.StatusOK).Body
	read, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil || len(read) == 0 {
		t.Fatalf("the export is no CSV: %v", err)
	}
	for _, cells := range read[1:] {
		row := map[string]string{}
		for i, name := range read[0] {
			row[name] = cells[i]
		}
		rows = append(rows, row)
	}
	return rows
}

// addAudit writes an entry as the server does, dated days ago.
func (s *signInServer) addAudit(e models.AuditEntry, daysAgo float64) int64 {
	s.t.Helper()
	ctx := context.Background()
	if err := repository.NewAuditRepo(testPool).Add(ctx, &e); err != nil {
		s.t.Fatal(err)
	}
	// An entry cannot be changed, so an old one is written as one.
	var id int64
	if err := testPool.QueryRow(ctx, `WITH gone AS (DELETE FROM audit_log WHERE id = $1 RETURNING *)
		INSERT INTO audit_log (at, action, user_id, actor, project_id, project_slug, detail)
		SELECT NOW() - $2 * INTERVAL '1 day', action, user_id, actor, project_id, project_slug, detail FROM gone RETURNING id`, e.ID, daysAgo).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// ac-1 of HDN-153: every role and every kind of key, asking for a project's
// entries, another project's and all, as a list, filtered and exported.
func TestWhoReadsTheAuditLog(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			mine, other := s.newProject(), s.newProject()
			site, _ := s.siteAdmin()
			admin, ada := s.member(mine, "admin")
			contributor, _ := s.member(mine, "contributor")
			viewer, _ := s.member(mine, "viewer")
			outsider, _ := s.member(other, "admin")
			outsider.makeKey(other, map[string]any{"name": "theirs"}).expectStatus(t, http.StatusCreated)
			admin.makeKey(mine, map[string]any{"name": "ours"}).expectStatus(t, http.StatusCreated)

			var readOnly keyView
			admin.makeKey(mine, map[string]any{"name": "reader", "access": "viewer"}).expectStatus(t, http.StatusCreated).decodeData(t, &readOnly)
			keys := map[string]string{
				"a project's key": mine.APIKey, "a read-only key": readOnly.Secret,
				"an owner key":                newTestServer(t).newOwnerKey(mine, unique("owner")),
				"a Project Admin's own key":   admin.personalKey(mine, nil).Secret,
				"another project's key":       other.APIKey,
				"a Contributor's own key":     contributor.personalKey(mine, nil).Secret,
				"a Viewer's own key":          viewer.personalKey(mine, map[string]any{"access": "viewer"}).Secret,
				"a provisioning key":          site.provisioningKey(nil).Secret,
				"a key that does not exist":   "hdn_proj_00000000000000000000",
				"neither a session nor a key": "",
			}

			for _, form := range []string{"", "?person=" + ada.ID, "/export", "/export?person=" + ada.ID + "&action=key_created"} {
				ask := func(who string, b *browser, path string, status int, code string) {
					t.Helper()
					got := b.send(http.MethodGet, path+form, nil, nil)
					if got.Status != status || code != "" && codeOf(got) != code {
						t.Errorf("%s, GET %s: %d %s, want %d %s", who, path+form, got.Status, got.Body, status, code)
					}
				}
				ask("a Hadron Admin", site, auditPath, http.StatusOK, "")
				ask("a Hadron Admin", site, projectAudit(mine), http.StatusOK, "")
				ask("a Project Admin", admin, projectAudit(mine), http.StatusOK, "")
				for who, b := range map[string]*browser{"a Project Admin": admin, "a Contributor": contributor, "a Viewer": viewer} {
					ask(who, b, auditPath, http.StatusForbidden, "ROLE_REQUIRED")
					ask(who, b, projectAudit(other), http.StatusNotFound, "NOT_FOUND")
				}
				ask("a Contributor", contributor, projectAudit(mine), http.StatusForbidden, "ROLE_REQUIRED")
				ask("a Viewer", viewer, projectAudit(mine), http.StatusForbidden, "ROLE_REQUIRED")
				ask("another project's Admin", outsider, projectAudit(mine), http.StatusNotFound, "NOT_FOUND")

				for who, secret := range keys {
					for _, path := range []string{auditPath, projectAudit(mine), projectAudit(other)} {
						for sender, got := range map[string]*apiResponse{
							"alone": s.do(http.MethodGet, path+form, secret, nil),
							// The key counts, and not the cookie beside it.
							"from an Admin's browser": site.send(http.MethodGet, path+form, nil, map[string]string{"X-API-Key": secret}),
						} {
							if secret == "" && sender != "alone" {
								continue
							}
							if got.Status != http.StatusUnauthorized && got.Status != http.StatusForbidden || !json.Valid(got.Body) || strings.Contains(string(got.Body), "key_created") {
								t.Errorf("%s %s, GET %s: %d %s", who, sender, path+form, got.Status, got.Body)
							}
						}
					}
				}
			}
			// A project cannot be asked for past the one in the address.
			for _, form := range []string{"?project=" + other.ID, "/export?project=" + other.ID} {
				s.expectCode(admin.send(http.MethodGet, projectAudit(mine)+form, nil, nil), http.StatusBadRequest, "BAD_REQUEST", form)
			}

			// What each sees is what is theirs: no other project's entries, and
			// none of no project, though the same person has some.
			seen := admin.auditLog(projectAudit(mine), "")
			var actions []string
			for _, e := range seen {
				actions = append(actions, e.Action)
				if e.ProjectID != mine.ID {
					t.Errorf("a Project Admin sees %+v", e)
				}
			}
			for _, want := range []string{"key_created", "admin_visit"} {
				if !slices.Contains(actions, want) {
					t.Errorf("a Project Admin sees no %s in %v", want, actions)
				}
			}
			if own := admin.auditLog(projectAudit(mine), "action=sign_in"); len(own) != 0 {
				t.Errorf("signing in belongs to no project, and is listed: %+v", own)
			}
			all := site.auditLog(auditPath, "person="+ada.ID)
			if last := all[len(all)-1]; last.Action != "sign_in" || last.ProjectID != "" {
				t.Errorf("a Hadron Admin does not see the signing in: %+v", last)
			}
			for _, p := range []testProject{mine, other} {
				if got := site.auditLog(auditPath, "action=key_created&project="+p.ID); len(got) == 0 {
					t.Errorf("a Hadron Admin sees no key made in %s", p.Slug)
				}
			}

			// A role that is lost is lost at once.
			s.setRole(mine, ada, "contributor")
			s.expectCode(admin.send(http.MethodGet, projectAudit(mine), nil, nil), http.StatusForbidden, "ROLE_REQUIRED", "a former Admin")
			s.setRole(mine, ada, "")
			s.expectCode(admin.send(http.MethodGet, projectAudit(mine)+"/export", nil, nil), http.StatusNotFound, "NOT_FOUND", "a former member")
		})
	}
}

// Without sign-in there is nobody to be an Admin.
func TestTheAuditLogIsClosedWithoutSignIn(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	owner := ts.newOwnerKey(project, unique("owner"))
	for _, path := range []string{auditPath, auditPath + "/export", projectAudit(project), projectAudit(project) + "/export"} {
		for _, key := range []string{"", project.APIKey, owner} {
			if got := ts.doWithHeaders(http.MethodGet, path, key, nil, ts.browserHeaders()); got.Status != http.StatusForbidden || got.errorCode(t) != "SIGN_IN_REQUIRED" {
				t.Errorf("GET %s: %d %s", path, got.Status, got.Body)
			}
		}
	}
}

// ac-4 of HDN-153, and a slug that is used again.
func TestTheAuditLogOfADeletedProject(t *testing.T) {
	s := newSignInServer(t)
	site, siteName := s.siteAdmin()
	slug := unique("again")
	create := func() testProject {
		var p testProject
		site.send(http.MethodPost, "/api/v1/projects", map[string]any{"name": slug, "slug": slug, "code": uniqueCode()}, nil).
			expectStatus(t, http.StatusCreated).decodeData(t, &p)
		return p
	}
	first := create()
	old, _ := s.member(first, "admin")
	old.makeKey(first, map[string]any{"name": "the first project's"}).expectStatus(t, http.StatusCreated)
	site.send(http.MethodPost, "/api/v1/projects/"+slug+"/archive", nil, nil).expectStatus(t, http.StatusOK)
	// An archived project's log is still read, by its Admin too.
	if got := old.auditLog(projectAudit(first), "action=project_archived"); len(got) != 1 {
		t.Errorf("while archived: %+v", got)
	}
	site.send(http.MethodDelete, "/api/v1/projects/"+slug+"?confirm="+slug, nil, nil).expectStatus(t, http.StatusNoContent)
	s.expectCode(old.send(http.MethodGet, projectAudit(first), nil, nil), http.StatusNotFound, "NOT_FOUND", "the deleted project's Admin")

	actions := func(entries []auditEntry) (out []string) {
		for _, e := range entries {
			out = append(out, e.Action)
		}
		slices.Reverse(out)
		return out
	}
	want := []string{"project_created", "key_created", "project_archived", "project_deleted"}
	for _, project := range []string{first.ID, slug, strings.ToUpper(slug)} {
		if got := actions(site.auditLog(auditPath, "project="+project)); !slices.Equal(slices.DeleteFunc(got, func(a string) bool { return a == "admin_visit" }), want) {
			t.Errorf("project=%s: %v, want %v", project, got, want)
		}
	}

	second := create()
	if second.ID == first.ID || second.Slug != first.Slug {
		t.Fatalf("the second project is %+v", second)
	}
	admin, _ := s.member(second, "admin")
	for _, query := range []string{"", "action=key_created", "person=" + url.QueryEscape(siteName)} {
		for _, e := range admin.auditLog(projectAudit(second), query) {
			if e.ProjectID != second.ID {
				t.Errorf("the second project's Admin sees %+v", e)
			}
		}
	}
	if got := actions(admin.auditLog(projectAudit(second), "")); !slices.Equal(got, []string{"project_created"}) {
		t.Errorf("the second project has %v", got)
	}
	if got := site.auditLog(auditPath, "action=project_created&project="+slug); len(got) != 2 {
		t.Errorf("the slug finds %d projects, want both", len(got))
	}
}

// ac-2 of HDN-153.
func TestFilteringTheAuditLog(t *testing.T) {
	s := newSignInServer(t)
	site, _ := s.siteAdmin()
	project := s.newProject()
	admin, _ := s.member(project, "admin")
	pid := uuid.MustParse(project.ID)
	ada, bob, name := uuid.New(), uuid.New(), unique("Ada%_Ö")
	add := func(who uuid.UUID, actor string, action models.AuditAction, daysAgo float64) int64 {
		return s.addAudit(models.AuditEntry{Action: action, UserID: &who, Actor: actor, ProjectID: &pid, ProjectSlug: project.Slug}, daysAgo)
	}
	a1 := add(ada, name, models.AuditKeyCreated, 10)
	a2 := add(ada, name+" Later", models.AuditKeyRevoked, 5)
	b1 := add(bob, "Bob of "+name, models.AuditKeyCreated, 3)
	day := func(daysAgo float64) string {
		return url.QueryEscape(time.Now().Add(-time.Duration(daysAgo * 24 * float64(time.Hour))).Format(time.RFC3339))
	}

	for query, want := range map[string][]int64{
		"":                                {b1, a2, a1},
		"person=" + ada.String():          {a2, a1},
		"person=" + url.QueryEscape(name): {b1, a2, a1},
		"person=" + url.QueryEscape(strings.ToLower(name)+" later "): {a2},
		"person=%25":                            {b1, a2, a1}, // a sign in the name, and no wildcard
		"person=B%25b":                          {},
		"person=" + uuid.NewString():            {},
		"action=key_created":                    {b1, a1},
		"after=" + day(6):                       {b1, a2},
		"before=" + day(6):                      {a1},
		"after=" + day(6) + "&before=" + day(4): {a2},
		"after=" + day(4) + "&before=" + day(6): {},
		"person=" + ada.String() + "&action=key_created&after=" + day(20) + "&before=" + day(1): {a1},
	} {
		for path, b := range map[string]*browser{projectAudit(project): admin, auditPath: site} {
			asked := query
			if path == auditPath {
				asked += "&project=" + project.ID
			}
			got := []int64{}
			for _, e := range b.auditLog(path, asked) {
				got = append(got, e.ID)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s?%s: %v, want %v", path, query, got, want)
			}
		}
	}

	// From the first moment on, and to the last not.
	var at auditEntry
	for _, e := range admin.auditLog(projectAudit(project), "action=key_revoked") {
		at = e
	}
	exact := url.QueryEscape(at.At.Format(time.RFC3339Nano))
	if n, m := len(admin.auditLog(projectAudit(project), "action=key_revoked&after="+exact)), len(admin.auditLog(projectAudit(project), "action=key_revoked&before="+exact)); n != 1 || m != 0 {
		t.Errorf("after its own moment %d, before it %d", n, m)
	}

	var page []auditEntry
	if total := admin.send(http.MethodGet, projectAudit(project)+"?per_page=1&page=2", nil, nil).expectStatus(t, http.StatusOK).decodeItems(t, &page); total != 3 || len(page) != 1 || page[0].ID != a2 {
		t.Errorf("page 2 of 3: %d, %+v", total, page)
	}

	for query, says := range map[string]string{
		"action=nonsense": "action: ", "after=yesterday": "after: ", "before=2026-13-01": "before: ", "person=%00": "person: ", "person=%ff": "person: ",
		"person=" + strings.Repeat("a", 201): "person: ", "project=%00": "project: ", "who=ada": "who: ",
	} {
		for _, form := range []string{"?", "/export?"} {
			got := site.send(http.MethodGet, auditPath+form+query, nil, nil)
			if said := refusal(t, query, got); !strings.HasPrefix(said, says) {
				t.Errorf("%s: said %q", query, said)
			}
		}
	}
	// A project's log takes no page number in an export, and no project.
	refusal(t, "page", admin.send(http.MethodGet, projectAudit(project)+"/export?page=1", nil, nil))
}

// A name that is a formula, and one that is a key.
func TestTheAuditLogIsSafeToOpen(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, _ := s.member(project, "admin")
	pid := uuid.MustParse(project.ID)
	names := []string{`=HYPERLINK("https://example.com","x")`, "+1", "-1", "@SUM(A1)", "\t=1", "\r\n=1", "＝1", "Ada, \"the\" first", "Ada-Lovelace = 1"}
	for _, name := range names {
		s.addAudit(models.AuditEntry{Action: models.AuditKeyCreated, Actor: name, ProjectID: &pid, ProjectSlug: project.Slug}, 0)
	}
	rows := admin.auditExport(projectAudit(project), "")
	slices.Reverse(rows)
	for i, name := range names {
		want := "'" + name
		if i >= len(names)-2 {
			want = name
		}
		// Reading CSV turns a line break into \n.
		if got := rows[i]["actor"]; got != strings.ReplaceAll(want, "\r\n", "\n") {
			t.Errorf("exported %q, want %q", got, want)
		}
	}

	// Somebody names a key by its secret, or by another's.
	site, _ := s.siteAdmin()
	secret := admin.personalKey(project, nil).Secret
	provisioning := site.provisioningKey(nil).Secret
	var made ownedKey
	admin.makeKey(project, map[string]any{"name": "for " + secret}).expectStatus(t, http.StatusCreated).decodeData(t, &made)
	admin.makeKey(project, map[string]any{"name": "for " + provisioning}).expectStatus(t, http.StatusCreated)
	admin.send(http.MethodPost, "/api/v1/projects/"+project.Slug+"/keys/"+made.ID+"/rotate", nil, nil).expectStatus(t, http.StatusOK)
	var stored string
	if err := testPool.QueryRow(context.Background(), `SELECT string_agg(actor || detail::text, ' ') FROM audit_log WHERE project_id = $1`, pid).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"database": stored, "list": string(admin.send(http.MethodGet, projectAudit(project), nil, nil).Body),
		"export": string(admin.send(http.MethodGet, projectAudit(project)+"/export", nil, nil).Body), "site list": string(site.send(http.MethodGet, auditPath, nil, nil).Body)}
	for where, text := range texts {
		for _, key := range []string{secret, provisioning, made.Secret, admin.session().Value, project.APIKey} {
			if strings.Contains(text, key) {
				t.Errorf("the %s holds a secret", where)
			}
		}
	}
	if !strings.Contains(texts["export"], "hdn_proj_(removed)") {
		t.Error("the name is not in the export at all, so this proves nothing")
	}
}

// An export is read and written a batch at a time, and one that breaks off does
// not look whole.
func TestALongExportOfTheAuditLog(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, _ := s.member(project, "admin")
	fill := func(n int) {
		t.Helper()
		if _, err := testPool.Exec(context.Background(), `INSERT INTO audit_log (action, actor, project_id, project_slug, detail)
			SELECT 'key_created', 'Ada', $1, $2, jsonb_build_object('name', repeat('n', 200), 'n', n) FROM generate_series(1, $3) n`, project.ID, project.Slug, n); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{0, 1000, 1, 2499} { // up to none, a batch exactly, one more, and several
		fill(n)
		rows := admin.auditExport(projectAudit(project), "")
		seen := map[string]bool{}
		for i, row := range rows {
			seen[row["id"]] = true
			if i > 0 && len(row["id"]) == len(rows[i-1]["id"]) && row["id"] >= rows[i-1]["id"] {
				t.Fatalf("entry %s comes after %s", row["id"], rows[i-1]["id"])
			}
		}
		var want int
		if err := testPool.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE project_id = $1`, project.ID).Scan(&want); err != nil {
			t.Fatal(err)
		}
		if len(rows) != want || len(seen) != want {
			t.Errorf("%d rows, %d of them different, want %d", len(rows), len(seen), want)
		}
	}

	get := func() (*http.Response, []byte, error) {
		req, err := http.NewRequest(http.MethodGet, s.URL+projectAudit(project)+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := admin.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return resp, body, err
	}
	resp, _, err := get()
	if err != nil || resp.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("%v, headers %v", err, resp.Header)
	}

	// The server's limit on a whole answer (internal/server) is not the export's.
	slow := httptest.NewUnstartedServer(api.BuildRouter(testPool, nil, s.service))
	slow.Config.WriteTimeout = time.Millisecond
	slow.Start()
	defer slow.Close()
	inTime, err := admin.client.Get(slow.URL + projectAudit(project) + "/export")
	if err != nil {
		t.Fatal(err)
	}
	whole, err := io.ReadAll(inTime.Body)
	inTime.Body.Close()
	if err != nil || inTime.StatusCode != http.StatusOK || bytes.Count(whole, []byte("\n")) < 3000 {
		t.Errorf("past the server's limit: %d, %d bytes, %v", inTime.StatusCode, len(whole), err)
	}

	// The oldest entry cannot be read: a detail that is no object.
	if _, err := testPool.Exec(context.Background(), `INSERT INTO audit_log (id, action, project_id, detail) OVERRIDING SYSTEM VALUE
		VALUES ((SELECT MIN(id) - 1 - (random() * 1000000)::int FROM audit_log), 'key_created', $1, '[]')`, project.ID); err != nil {
		t.Fatal(err)
	}
	if resp, body, err := get(); resp.StatusCode != http.StatusOK || !errors.Is(err, io.ErrUnexpectedEOF) || bytes.Count(body, []byte("\n")) < 1000 {
		t.Errorf("broken off half way: %d, %d bytes, %v", resp.StatusCode, len(body), err)
	}
	// And when nothing can be read it is an error from the start.
	if _, err := testPool.Exec(context.Background(), `DELETE FROM audit_log WHERE project_id = $1 AND detail <> '[]'`, project.ID); err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"", "/export"} {
		if got := admin.send(http.MethodGet, projectAudit(project)+form, nil, nil); got.Status != http.StatusInternalServerError || got.errorCode(t) != "INTERNAL_ERROR" {
			t.Errorf("%s: %d %s", form, got.Status, got.Body)
		}
	}
	if _, err := testPool.Exec(context.Background(), `DELETE FROM audit_log WHERE project_id = $1`, project.ID); err != nil {
		t.Fatal(err)
	}
}

// ac-3 of HDN-153: the command the CronJob runs.
func TestPruningTheAuditLog(t *testing.T) {
	s := newSignInServer(t)
	connected := false
	run := func(days string, args ...string) (int, string) {
		t.Helper()
		var out bytes.Buffer
		connected = false
		code := admin.Main(context.Background(), append([]string{"prune-audit"}, args...), &out, &out,
			func(name string) string { return map[string]string{"HADRON_AUDIT_RETENTION_DAYS": days}[name] },
			func(ctx context.Context) (*pgxpool.Pool, error) {
				connected = true
				return pgxpool.NewWithConfig(ctx, testPool.Config())
			})
		return code, out.String()
	}
	who := uuid.New()
	left := func() (ages []int) {
		t.Helper()
		rows, err := testPool.Query(context.Background(), `SELECT EXTRACT(EPOCH FROM NOW() - at)::int / 86400 FROM audit_log WHERE user_id = $1 ORDER BY at`, who)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var age int
			if err := rows.Scan(&age); err != nil {
				t.Fatal(err)
			}
			ages = append(ages, age)
		}
		return ages
	}
	for _, age := range []float64{800, 366, 364.9, 100, 31, 29.9, 0} {
		s.addAudit(models.AuditEntry{Action: models.AuditSignIn, UserID: &who, Actor: "Ada"}, age)
	}
	all := []int{800, 366, 364, 100, 31, 29, 0}

	// A setting that is a mistake removes nothing and does not even connect.
	for _, days := range []string{"0", "-1", "-365", "1", "29", "36501", "365d", "1y", "3.65", "0x16d", " ", " 365", "365 ", "none", "99999999999999999999"} {
		if code, out := run(days); code == 0 || connected || !strings.Contains(out, "HADRON_AUDIT_RETENTION_DAYS must be a whole number of days") {
			t.Errorf("%q: exit %d, connected %v: %s", days, code, connected, out)
		}
	}
	for _, args := range [][]string{{"--dry-run", "x"}, {"--dryrun"}, {"30"}} {
		if code, out := run("", args...); code == 0 || connected || !strings.Contains(out, "Usage:") {
			t.Errorf("%v: exit %d: %s", args, code, out)
		}
	}
	if code, out := run("", "--dry-run"); code != 0 || !strings.Contains(out, "would be removed; entries are kept for 365 days") || strings.Contains(out, " 0 entries") {
		t.Errorf("dry run: exit %d: %s", code, out)
	}
	if got := left(); !slices.Equal(got, all) {
		t.Fatalf("left %v, want all of %v", got, all)
	}

	if code, out := run(""); code != 0 || !strings.Contains(out, "removed; entries are kept for 365 days") {
		t.Errorf("exit %d: %s", code, out)
	}
	if got := left(); !slices.Equal(got, all[2:]) {
		t.Errorf("after the default: %v, want %v", got, all[2:])
	}

	// More than a batch goes in one run, and another number of days counts.
	if _, err := testPool.Exec(context.Background(), `INSERT INTO audit_log (at, action, user_id) SELECT NOW() - INTERVAL '40 days', 'sign_in', $1 FROM generate_series(1, 2500)`, who); err != nil {
		t.Fatal(err)
	}
	if code, out := run("30"); code != 0 {
		t.Errorf("exit %d: %s", code, out)
	}
	if got := left(); !slices.Equal(got, []int{29, 0}) {
		t.Errorf("after 30 days: %d entries are left, want those of 29 and 0 days", len(got))
	}
	if code, out := run("30"); code != 0 || !strings.Contains(out, "audit log: 0 entries") {
		t.Errorf("again: exit %d: %s", code, out)
	}

	// What was removed before it failed is said.
	s.addAudit(models.AuditEntry{Action: models.AuditSignIn, UserID: &who}, 50)
	mend := breakTable(t, "audit_log", "DELETE")
	if code, out := run("30"); code == 0 || !strings.Contains(out, "0 audit entries were removed before that") {
		t.Errorf("a database that fails: exit %d: %s", code, out)
	}
	mend()
}

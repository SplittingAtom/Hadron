package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/signin"
)

const provisioningPath = "/api/v1/provisioning-keys"

type provisioningKey struct {
	ID, Name  string
	KeyPrefix string     `json:"key_prefix"`
	Secret    string     `json:"provisioning_key"`
	CreatedBy string     `json:"created_by_name"`
	ExpiresAt time.Time  `json:"expires_at"`
	LastUsed  *time.Time `json:"last_used_at"`
}

type provisionedProject struct {
	ID, Slug, Name string
	APIKey         string `json:"api_key"`
	KeyID          string `json:"key_id"`
}

func (p provisionedProject) project() testProject {
	return testProject{ID: p.ID, Slug: p.Slug, APIKey: p.APIKey}
}

// siteAdmin is a Hadron Admin's browser, signed in, and their name.
func (s *signInServer) siteAdmin() (*browser, string) {
	s.t.Helper()
	who := s.newPerson(adminGroup)
	b := s.newBrowser()
	b.open("/auth/sign-in")
	return b, who.Name
}

func (b *browser) provisioningKey(more map[string]any) provisioningKey {
	b.s.t.Helper()
	body := map[string]any{"name": unique("workspaces"), "expires_at": time.Now().Add(90 * 24 * time.Hour)}
	for k, v := range more {
		body[k] = v
	}
	var k provisioningKey
	b.send(http.MethodPost, provisioningPath, body, nil).expectStatus(b.s.t, http.StatusCreated).decodeData(b.s.t, &k)
	return k
}

func (s *signInServer) provision(secret string) provisionedProject {
	s.t.Helper()
	slug := unique("workspace")
	var p provisionedProject
	s.do(http.MethodPost, "/api/v1/projects", secret, map[string]any{"name": slug, "slug": slug, "code": uniqueCode()}).
		expectStatus(s.t, http.StatusCreated).decodeData(s.t, &p)
	return p
}

func (s *signInServer) expectCode(r *apiResponse, status int, code, when string) {
	s.t.Helper()
	if r.Status != status || r.errorCode(s.t) != code {
		s.t.Errorf("%s: %d %s, want %d %s", when, r.Status, r.Body, status, code)
	}
}

// audited are the entries that name a provisioning key, oldest first, as
// "action|actor|project slug|has a person|detail".
func audited(t *testing.T, id string) (entries []string) {
	t.Helper()
	rows, err := testPool.Query(context.Background(),
		`SELECT action || '|' || actor || '|' || project_slug || '|' || (user_id IS NOT NULL) || '|' || (detail - 'provisioning_key_id')::text
		 FROM audit_log WHERE detail->>'provisioning_key_id' = $1 ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	return entries
}

// ac-1 and ac-3 of HDN-151: what a key is for, each secret once, and an audit
// entry for each use.
func TestAProvisioningKeySetsUpAProject(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			t.Setenv("REQUIRE_API_KEY", map[bool]string{true: "true"}[mode == signin.ModeRequired])
			var log bytes.Buffer
			was := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
			defer slog.SetDefault(was)

			s := newSignInServerIn(t, mode)
			admin, adminName := s.siteAdmin()
			expires := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
			key := admin.provisioningKey(map[string]any{"name": "  workspaces " + uniqueCode() + " ", "expires_at": expires})
			if !strings.HasPrefix(key.Secret, "hdn_prov_") || !strings.HasPrefix(key.Secret, key.KeyPrefix) || key.CreatedBy != adminName ||
				!key.ExpiresAt.Equal(expires) || strings.TrimSpace(key.Name) != key.Name {
				t.Fatalf("made %+v", key)
			}

			made := s.provision(key.Secret)
			base := "/api/v1/projects/" + made.Slug
			// The key works, is an ordinary one of the project, and nobody's own.
			s.expectKey(made.project(), made.APIKey, "the first key", http.StatusOK, http.StatusCreated, "")
			var listed []ownedKey
			read := admin.send(http.MethodGet, base+"/keys", nil, nil).expectStatus(t, http.StatusOK)
			read.decodeData(t, &listed)
			if len(listed) != 1 || listed[0].ID != made.KeyID || listed[0].Access != "contributor" || listed[0].Role != "agent" || listed[0].OwnerID != "" {
				t.Errorf("the project has the keys %+v", listed)
			}

			// Neither secret is told again.
			all := admin.send(http.MethodGet, provisioningPath, nil, nil).expectStatus(t, http.StatusOK)
			var keys []provisioningKey
			all.decodeData(t, &keys)
			at := slices.IndexFunc(keys, func(k provisioningKey) bool { return k.ID == key.ID })
			if at < 0 || keys[at].LastUsed == nil || keys[at].Secret != "" {
				t.Errorf("listed %+v", keys)
			}
			project := admin.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusOK)

			// It revokes the key it made, which is the project's only one.
			s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, key.Secret, nil).expectStatus(t, http.StatusNoContent)
			s.expectCode(s.do(http.MethodPost, base+"/memories", made.APIKey, map[string]any{"body": "b"}), http.StatusUnauthorized, "UNAUTHORIZED", "the revoked key")
			s.expectCode(s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, key.Secret, nil), http.StatusNotFound, "NOT_FOUND", "revoking twice")
			admin.send(http.MethodDelete, provisioningPath+"/"+key.ID, nil, nil).expectStatus(t, http.StatusNoContent)

			entries := audited(t, key.ID)
			actor := "provisioning key " + key.Name
			want := []string{
				`provisioning_key_created|` + adminName + `||true|{"name": "` + key.Name + `", "expires_at": "` + expires.Format(time.RFC3339) + `"}`,
				`project_created|` + actor + `|` + made.Slug + `|false|{"name": "` + made.Slug + `", "key_id": "` + made.KeyID + `"}`,
				`key_revoked|` + actor + `|` + made.Slug + `|false|{"name": "default", "access": "contributor", "key_id": "` + made.KeyID + `"}`,
				`provisioning_key_revoked|` + adminName + `||true|{"name": "` + key.Name + `"}`,
			}
			if !slices.Equal(entries, want) {
				t.Errorf("the audit log says\n%s\nwant\n%s", strings.Join(entries, "\n"), strings.Join(want, "\n"))
			}
			if log.Len() == 0 {
				t.Error("nothing was logged, so the log proves nothing")
			}
			for _, secret := range []string{key.Secret, made.APIKey} {
				for where, text := range map[string]string{"log": log.String(), "audit log": strings.Join(entries, ""), "list": string(all.Body), "project": string(project.Body), "keys": string(read.Body)} {
					if strings.Contains(text, secret) {
						t.Errorf("the %s holds a secret", where)
					}
				}
			}
		})
	}
}

// ac-2 of HDN-151. The routes come from the router and the two exceptions are
// written here, so a route added later is refused or fails this test.
func TestAProvisioningKeyIsRefusedOnEveryOtherRoute(t *testing.T) {
	mayUse := []string{"POST /api/v1/projects", "DELETE /api/v1/provisioned-keys/{keyID}"}
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	key := admin.provisioningKey(nil)
	made := s.provision(key.Secret)
	other := s.newProject()
	ticket := s.newTicket(made.project(), "Not for a provisioning key")
	count := func() (n int) {
		t.Helper()
		if err := testPool.QueryRow(context.Background(), `SELECT (SELECT COUNT(*) FROM projects) + (SELECT COUNT(*) FROM project_api_keys)
			+ (SELECT COUNT(*) FROM provisioning_keys) + (SELECT COUNT(*) FROM tickets) + (SELECT COUNT(*) FROM audit_log)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()

	tried, served := 0, []string{}
	try := func(method, path string) {
		t.Helper()
		for name, headers := range map[string]map[string]string{
			"X-API-Key": {"X-API-Key": key.Secret},
			// Neither a person nor a key that may do it helps.
			"a bearer token":         {"Authorization": "Bearer " + key.Secret},
			"beside another key":     {"X-API-Key": made.APIKey, "Authorization": "Bearer " + key.Secret},
			"another header":         {"Api-Key": key.Secret},
			"an unknown secret":      {"X-API-Key": "hdn_prov_nobody-has-this-key"},
			"a page of Hadron's own": {"X-API-Key": key.Secret, "Origin": s.URL},
		} {
			req, err := http.NewRequest(method, s.URL+path, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			// A Hadron Admin's cookies go with it.
			resp, err := admin.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var body bytes.Buffer
			_, _ = body.ReadFrom(resp.Body)
			resp.Body.Close()
			tried++
			if resp.StatusCode != http.StatusForbidden || method != http.MethodHead && !strings.Contains(body.String(), "a provisioning key creates projects") {
				t.Errorf("%s %s with %s: %d %s", method, path, name, resp.StatusCode, body.String())
			}
		}
	}
	// With sign-in, for its routes too.
	signIn := api.BuildRouter(testPool, nil, s.service)
	if err := chi.Walk(signIn, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		trimmed := strings.TrimSuffix(pattern, "/")
		if slices.Contains(mayUse, method+" "+trimmed) {
			served = append(served, method+" "+trimmed)
			return nil
		}
		if method == http.MethodConnect || method == http.MethodTrace {
			return nil
		}
		for _, slug := range []string{made.Slug, other.Slug} {
			path := strings.NewReplacer("{slug}", slug, "{ticketID}", ticket, "{keyID}", made.KeyID).Replace(trimmed)
			try(method, pathParam.ReplaceAllString(path, uuid.NewString()))
			if !strings.Contains(pattern, "{slug}") {
				break
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(served) != len(mayUse) || tried < 900 {
		t.Fatalf("%d requests; the key's own routes found: %v", tried, served)
	}
	// Near misses of the two routes, and paths no route answers.
	for _, near := range []string{"PUT /api/v1/projects", "HEAD /api/v1/projects", "GET /api/v1/provisioned-keys/" + made.KeyID, "POST /api/v1/project%73",
		"DELETE /api/v1/projects/" + made.Slug + "/keys/" + made.KeyID, "DELETE /api/v1/provisioned-keys%2F" + made.KeyID, "DELETE /api/v1/provisioned-keys/../projects/" + made.Slug, "GET /", "GET /nothing"} {
		method, path, _ := strings.Cut(near, " ")
		try(method, path)
	}
	if after := count(); after != before {
		t.Errorf("%d rows before and %d after", before, after)
	}
}

// Which keys it may revoke is not what it may learn about.
func TestAProvisioningKeyRevokesOnlyWhatItMade(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	key, second := admin.provisioningKey(nil), admin.provisioningKey(nil)
	made, others, byHand := s.provision(key.Secret), s.provision(second.Secret), s.newProject()
	revoke := func(secret, id string) *apiResponse {
		return s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+id, secret, nil)
	}
	// A key added to the project it created is not one it made.
	var added keyView
	admin.makeKey(made.project(), map[string]any{"name": "added"}).expectStatus(t, http.StatusCreated).decodeData(t, &added)
	nobodys := codeAndMessage(revoke(key.Secret, uuid.NewString()))
	for what, id := range map[string]string{"another provisioning key's": others.KeyID, "a project's own": s.listKeys(byHand)[0].ID, "one added since": added.ID, "a provisioning key": second.ID, "its own": key.ID} {
		if got := revoke(key.Secret, id); got.Status != http.StatusNotFound || codeAndMessage(got) != nobodys {
			t.Errorf("%s: %d %s, want what is said of none: %s", what, got.Status, got.Body, nobodys)
		}
	}
	s.expectCode(revoke(key.Secret, "nonsense"), http.StatusBadRequest, "BAD_REQUEST", "no id")

	// Nobody else revokes here.
	s.expectCode(revoke("", made.KeyID), http.StatusUnauthorized, "UNAUTHORIZED", "no key")
	s.expectCode(revoke(made.APIKey, made.KeyID), http.StatusForbidden, "PROVISIONING_KEY_REQUIRED", "the project's key")
	s.expectCode(admin.send(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, nil, nil), http.StatusForbidden, "PROVISIONING_KEY_REQUIRED", "a Hadron Admin")
	// A key in a header that is not read is no key.
	if got := s.doWithHeaders(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, "", nil, map[string]string{"Authorization": "Bearer " + key.Secret}); got.Status != http.StatusUnauthorized {
		t.Errorf("as a bearer token: %d", got.Status)
	}

	// A new secret does not make it another key, and archiving does not keep it alive.
	var rotated keyView
	admin.send(http.MethodPost, "/api/v1/projects/"+made.Slug+"/keys/"+made.KeyID+"/rotate", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &rotated)
	admin.send(http.MethodPost, "/api/v1/projects/"+made.Slug+"/archive", nil, nil).expectStatus(t, http.StatusOK)
	revoke(key.Secret, made.KeyID).expectStatus(t, http.StatusNoContent)
	if got := s.do(http.MethodGet, "/api/v1/projects/"+made.Slug, rotated.Secret, nil); got.Status != http.StatusUnauthorized {
		t.Errorf("the revoked key: %d", got.Status)
	}

	// What it made outlives it.
	admin.send(http.MethodDelete, provisioningPath+"/"+second.ID, nil, nil).expectStatus(t, http.StatusNoContent)
	s.expectKey(others.project(), others.APIKey, "after its maker was revoked", http.StatusOK, http.StatusCreated, "")
	s.expectCode(revoke(second.Secret, others.KeyID), http.StatusUnauthorized, "UNAUTHORIZED", "a revoked provisioning key")
}

// ac-3 of HDN-151.
func TestAnExpiredOrRevokedProvisioningKeyDoesNothing(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	key := admin.provisioningKey(map[string]any{"expires_at": time.Now().Add(time.Hour)})
	made := s.provision(key.Secret)
	create := func(secret string) *apiResponse {
		slug := unique("no")
		return s.do(http.MethodPost, "/api/v1/projects", secret, map[string]any{"name": slug, "slug": slug, "code": uniqueCode()})
	}
	refused := func(status int, code, when string) {
		t.Helper()
		s.expectCode(create(key.Secret), status, code, when+", creating")
		s.expectCode(s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, key.Secret, nil), status, code, when+", revoking")
	}
	s.expectCode(create(key.Secret[:len(key.Secret)-1]+"~"), http.StatusUnauthorized, "UNAUTHORIZED", "a wrong secret")
	s.expectCode(create("hdn_prov_"), http.StatusUnauthorized, "UNAUTHORIZED", "no secret")

	if _, err := testPool.Exec(context.Background(), `UPDATE provisioning_keys SET expires_at = NOW() - INTERVAL '1 second' WHERE id = $1`, key.ID); err != nil {
		t.Fatal(err)
	}
	refused(http.StatusUnauthorized, "KEY_EXPIRED", "expired")
	admin.send(http.MethodDelete, provisioningPath+"/"+key.ID, nil, nil).expectStatus(t, http.StatusNoContent)
	refused(http.StatusUnauthorized, "UNAUTHORIZED", "revoked")
	s.expectCode(admin.send(http.MethodDelete, provisioningPath+"/"+key.ID, nil, nil), http.StatusNotFound, "NOT_FOUND", "revoking it twice")

	// Where nobody signs in, nobody could revoke one.
	working := admin.provisioningKey(nil)
	off := newTestServer(t)
	if got := off.do(http.MethodPost, "/api/v1/projects", working.Secret, map[string]any{}); got.Status != http.StatusUnauthorized || !strings.Contains(string(got.Body), "where people sign in") {
		t.Errorf("without sign-in: %d %s", got.Status, got.Body)
	}
}

func TestOnlyAHadronAdminHasProvisioningKeys(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	key, project := admin.provisioningKey(nil), s.newProject()
	projectAdmin, _ := s.member(project, "admin")
	ownerKey := s.newOwnerKey(project, unique("owner"))
	for _, rt := range [][2]string{{http.MethodGet, provisioningPath}, {http.MethodPost, provisioningPath}, {http.MethodDelete, provisioningPath + "/" + key.ID}} {
		body := map[string]any{"name": unique("mine"), "expires_at": time.Now().Add(time.Hour)}
		s.expectCode(projectAdmin.send(rt[0], rt[1], body, nil), http.StatusForbidden, "ROLE_REQUIRED", rt[0]+" as a Project Admin")
		for who, secret := range map[string]string{"an agent key": project.APIKey, "an owner key": ownerKey} {
			s.expectCode(s.do(rt[0], rt[1], secret, body), http.StatusForbidden, "SIGN_IN_REQUIRED", rt[0]+" with "+who)
		}
		s.expectCode(s.doWithHeaders(rt[0], rt[1], "", body, s.browserHeaders()), http.StatusForbidden, "SIGN_IN_REQUIRED", rt[0]+" with nobody signed in")
		s.expectCode(s.do(rt[0], rt[1], key.Secret, body), http.StatusForbidden, "PROVISIONING_KEY_REFUSED", rt[0]+" with a provisioning key")
	}
	const day = 24 * time.Hour
	soon := time.Now().Add(day)
	for why, tc := range map[string]struct {
		body map[string]any
		says string
	}{
		"no name":          {map[string]any{"name": " ", "expires_at": soon}, "name: "},
		"a long name":      {map[string]any{"name": strings.Repeat("n", 101), "expires_at": soon}, "name: "},
		"no expiry":        {map[string]any{"name": unique("n")}, "expires_at: an expiry is required"},
		"an empty expiry":  {map[string]any{"name": unique("n"), "expires_at": nil}, "expires_at: an expiry is required"},
		"a past expiry":    {map[string]any{"name": unique("n"), "expires_at": time.Now().Add(-time.Minute)}, "expires_at: must be in the future"},
		"more than a year": {map[string]any{"name": unique("n"), "expires_at": time.Now().Add(365*day + time.Minute)}, "expires_at: a provisioning key works for 365 days at most"},
	} {
		got := admin.send(http.MethodPost, provisioningPath, tc.body, nil)
		s.expectCode(got, http.StatusBadRequest, "BAD_REQUEST", why)
		if said := got.errorMessage(t); !strings.HasPrefix(said, tc.says) {
			t.Errorf("%s: said %q, want %q", why, said, tc.says)
		}
	}
	admin.provisioningKey(map[string]any{"expires_at": time.Now().Add(365*day - time.Minute)}) // a year is allowed
	s.expectCode(admin.send(http.MethodPost, provisioningPath, map[string]any{"name": key.Name, "expires_at": soon}, nil), http.StatusConflict, "DUPLICATE_KEY_NAME", "a taken name")
	s.expectCode(admin.send(http.MethodDelete, provisioningPath+"/nonsense", nil, nil), http.StatusBadRequest, "BAD_REQUEST", "no id")
}

// What cannot be recorded is not done.
func TestAProvisioningKeyDoesNothingUnrecorded(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	key := admin.provisioningKey(nil)
	made := s.provision(key.Secret)
	mend := breakTable(t, "audit_log", "INSERT")
	slug := unique("unrecorded")
	s.do(http.MethodPost, "/api/v1/projects", key.Secret, map[string]any{"name": slug, "slug": slug, "code": uniqueCode()}).expectStatus(t, http.StatusInternalServerError)
	s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, key.Secret, nil).expectStatus(t, http.StatusInternalServerError)
	admin.send(http.MethodDelete, provisioningPath+"/"+key.ID, nil, nil).expectStatus(t, http.StatusInternalServerError)
	mend()
	s.expectCode(admin.send(http.MethodGet, "/api/v1/projects/"+slug, nil, nil), http.StatusNotFound, "NOT_FOUND", "the unrecorded project")
	s.expectKey(made.project(), made.APIKey, "the key nobody revoked", http.StatusOK, http.StatusCreated, "")
	s.do(http.MethodDelete, "/api/v1/provisioned-keys/"+made.KeyID, key.Secret, nil).expectStatus(t, http.StatusNoContent)
}

func TestListingProvisioningKeysWhenTheDatabaseFails(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	if _, err := testPool.Exec(context.Background(), `ALTER TABLE provisioning_keys RENAME TO provisioning_keys_away`); err != nil {
		t.Fatal(err)
	}
	got := admin.send(http.MethodGet, provisioningPath, nil, nil)
	if _, err := testPool.Exec(context.Background(), `ALTER TABLE provisioning_keys_away RENAME TO provisioning_keys`); err != nil {
		t.Fatal(err)
	}
	got.expectStatus(t, http.StatusInternalServerError)
	if !json.Valid(got.Body) || strings.Contains(string(got.Body), "provisioning_keys") {
		t.Errorf("said %s", got.Body)
	}
}

// ac-4 of HDN-151: the script in the README, run as it is written but for the
// address and the names.
func TestTheProvisioningScriptInTheREADMEWorks(t *testing.T) {
	for _, tool := range []string{"sh", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	s := newSignInServer(t)
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(readme), "\n**Provisioning keys**")
	blocks := strings.Split(section, "```")
	if !found || len(blocks) < 4 || !strings.HasPrefix(blocks[1], "bash\n") || !strings.HasPrefix(blocks[3], "bash\n") {
		t.Fatal("the README has no two scripts under Provisioning keys")
	}
	admin, _ := s.siteAdmin()
	key, slug, dir := admin.provisioningKey(nil), unique("team"), t.TempDir()
	run := func(script string) {
		t.Helper()
		script = strings.TrimPrefix(script, "bash\n")
		if strings.Contains(script, "HADRON_API_URL=") && !strings.Contains(script, "https://hadron.example.com") {
			t.Fatal("the script names no example address")
		}
		cmd := exec.Command("sh", "-c", strings.NewReplacer("https://hadron.example.com", s.URL, "team-blue", slug, "BLUE", uniqueCode()).Replace(script))
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "HADRON_PROVISIONING_KEY="+key.Secret)
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run(blocks[1])
	left, err := os.ReadFile(dir + "/" + slug + ".env")
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir + "/" + slug + ".env"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file with the key: %v, %v", info.Mode(), err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(left)), "\n") {
		name, value, _ := strings.Cut(line, "=")
		values[name] = value
	}
	project := testProject{Slug: values["HADRON_PROJECT"], APIKey: values["HADRON_API_KEY"]}
	s.expectKey(project, project.APIKey, "the script's key", http.StatusOK, http.StatusCreated, "")
	run(blocks[3])
	s.expectCode(s.do(http.MethodGet, "/api/v1/projects/"+slug, project.APIKey, nil), http.StatusUnauthorized, "UNAUTHORIZED", "the key the script revoked")
}

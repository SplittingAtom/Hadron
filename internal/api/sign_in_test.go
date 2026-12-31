package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/admin"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

const (
	adminGroup = "aaaaaaaa-1111-4111-8111-111111111111"
	userGroup  = "bbbbbbbb-2222-4222-8222-222222222222"
)

// signInServer is a Hadron with sign-in on, beside a stand-in Catalyst.
type signInServer struct {
	*testServer
	catalyst *signintest.Catalyst
	service  *signin.Service
}

func newSignInServer(t *testing.T) *signInServer { return newSignInServerIn(t, signin.ModeOptional) }

func newSignInServerIn(t *testing.T, mode signin.Mode) *signInServer {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	// The address is part of the settings, so it has to be known first.
	var router http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { router.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	catalyst := signintest.New(t, srv.URL)
	env := map[string]string{
		signin.EnvMode: string(mode), signin.EnvPublicURL: srv.URL, signin.EnvCatalystURL: catalyst.URL, signin.EnvClientID: signintest.ClientID,
		signin.EnvAdminGroup: adminGroup, signin.EnvUserGroup: userGroup,
		signin.EnvDirectoryKey: signintest.DirectoryKey,
		signin.EnvSessionKey:   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
	}
	cfg, err := signin.ConfigFromEnv(func(name string) string { return env[name] })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := signin.Open(cfg, testPool)
	if err != nil {
		t.Fatal(err)
	}
	router = api.BuildRouter(testPool, nil, svc)
	return &signInServer{&testServer{t: t, URL: srv.URL, client: srv.Client()}, catalyst, svc}
}

// newProject creates a project as with nobody signed in, which a server that
// requires sign-in refuses: another on the same database does it.
func (s *signInServer) newProject() testProject {
	s.t.Helper()
	if s.service.Config().Mode == signin.ModeRequired {
		return newTestServer(s.t).newProject()
	}
	return s.testServer.newProject()
}

// browser is a person's browser: it keeps cookies and follows redirects until
// it is back at a page of the web UI.
type browser struct {
	s      *signInServer
	client *http.Client
}

func (s *signInServer) newBrowser() *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return &browser{s, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// open follows an address and returns the page of the web UI it ends at, and
// the address Catalyst sent the browser back to.
func (b *browser) open(address string) (page string, callback *url.URL) {
	b.s.t.Helper()
	next, err := url.Parse(b.s.URL + address)
	if err != nil {
		b.s.t.Fatal(err)
	}
	for range 6 {
		resp, err := b.client.Get(next.String())
		if err != nil {
			b.s.t.Fatal(err)
		}
		resp.Body.Close()
		to, err := resp.Location()
		if err != nil {
			b.s.t.Fatalf("%s answered %d and no way on", next, resp.StatusCode)
		}
		if to.Path == signin.CallbackPath {
			callback = to
		} else if strings.HasPrefix(to.String(), b.s.URL) {
			return strings.TrimPrefix(to.String(), b.s.URL), callback
		}
		next = to
	}
	b.s.t.Fatal("too many redirects")
	return "", nil
}

// send makes a request as a page of Hadron does.
func (b *browser) send(method, path string, body any, headers map[string]string) *apiResponse {
	b.s.t.Helper()
	raw, _ := json.Marshal(body)
	return b.sendRaw(method, path, string(raw), headers)
}

// sendRaw is send with the body as it is.
func (b *browser) sendRaw(method, path, raw string, headers map[string]string) *apiResponse {
	b.s.t.Helper()
	req, err := http.NewRequest(method, b.s.URL+path, strings.NewReader(raw))
	if err != nil {
		b.s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", b.s.URL)
	}
	req.Header.Set("X-Hadron-Session", "1")
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		b.s.t.Fatal(err)
	}
	if strings.HasPrefix(path, "/api/") {
		checkAgainstDocument(b.s.t, method, path, resp.StatusCode, resp.Header.Get("Content-Type"), answer)
	}
	return &apiResponse{Status: resp.StatusCode, Body: answer}
}

type me struct {
	SignIn string `json:"sign_in"`
	User   *struct {
		ID, Email   string
		DisplayName string `json:"display_name"`
		SiteRole    string `json:"site_role"`
	}
}

func (b *browser) me() me {
	b.s.t.Helper()
	var m me
	b.send(http.MethodGet, "/api/v1/me", nil, nil).expectStatus(b.s.t, http.StatusOK).decodeData(b.s.t, &m)
	return m
}

func (b *browser) session() *http.Cookie {
	b.s.t.Helper()
	at, _ := url.Parse(b.s.URL)
	for _, c := range b.client.Jar.Cookies(at) {
		if c.Name == "hadron_session" {
			return c
		}
	}
	return nil
}

// newPerson gives somebody an account in Catalyst, with a new id each time.
func (s *signInServer) newPerson(groups ...string) signintest.Person {
	id := uuid.NewString()
	return s.catalyst.Add(signintest.Person{ID: id, Email: id[:8] + "@example.com", Name: "Ada " + id[:4], Groups: groups})
}

// age moves a time of a person's sessions into the past.
func (s *signInServer) age(p signintest.Person, column, by string) {
	s.t.Helper()
	if _, err := testPool.Exec(context.Background(), `UPDATE sessions SET `+column+` = NOW() - $2::interval WHERE user_id = $1`, p.ID, by); err != nil {
		s.t.Fatal(err)
	}
}

func (s *signInServer) audited(p signintest.Person) string {
	s.t.Helper()
	var actions string
	if err := testPool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(action, ' ' ORDER BY id), '') FROM audit_log WHERE user_id = $1`, p.ID).Scan(&actions); err != nil {
		s.t.Fatal(err)
	}
	return actions
}

func TestSignInAndOut(t *testing.T) {
	s := newSignInServer(t)
	ada, b := s.newPerson(userGroup), s.newBrowser()
	if m := b.me(); m.SignIn != "optional" || m.User != nil {
		t.Fatalf("before signing in: %+v", m)
	}

	page, callback := b.open("/auth/sign-in?return_to=" + url.QueryEscape("/projects/x?tab=board"))
	if page != "/projects/x?tab=board" {
		t.Fatalf("landed on %s", page)
	}
	if m := b.me(); m.User == nil || m.User.ID != ada.ID || m.User.Email != ada.Email || m.User.DisplayName != ada.Name {
		t.Fatalf("signed in as %+v", m.User)
	}

	// Nothing that opens anything can be read in the database.
	var stored string
	if err := testPool.QueryRow(context.Background(), `SELECT encode(token_hash,'escape') || encode(access_token,'escape') || encode(refresh_token,'escape') FROM sessions WHERE user_id = $1`, ada.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "cmcp_") || strings.Contains(stored, b.session().Value) {
		t.Error("the database holds a readable token")
	}

	// The way back is good once, and only in the browser that left.
	if page, _ := b.open(callback.RequestURI()); page != "/sign-in?problem=expired" {
		t.Errorf("used again: %s", page)
	}
	if m := b.me(); m.User == nil {
		t.Error("a failed sign-in ended the session there was")
	}

	b.send(http.MethodPost, "/auth/sign-out", nil, map[string]string{"X-Hadron-Session": ""}).expectStatus(t, http.StatusForbidden)
	b.send(http.MethodPost, "/auth/sign-out", nil, nil).expectStatus(t, http.StatusNoContent)
	if m := b.me(); m.User != nil || b.session() != nil || s.catalyst.Live() != 0 {
		t.Errorf("after signing out: %+v, %d live in Catalyst", m.User, s.catalyst.Live())
	}
	b.send(http.MethodPost, "/auth/sign-out", nil, nil).expectStatus(t, http.StatusNoContent)
	if got := s.audited(ada); got != "sign_in sign_out" {
		t.Errorf("audit = %q", got)
	}
}

func TestSignInRefusesAForgedReturn(t *testing.T) {
	s := newSignInServer(t)
	s.newPerson(userGroup)

	// away starts a sign-in and stops at Catalyst's door on the way back.
	away := func() (*browser, *url.URL) {
		b := s.newBrowser()
		resp, err := b.client.Get(s.URL + "/auth/sign-in")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		resp, err = b.client.Get(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		back, err := resp.Location()
		if err != nil {
			t.Fatal(err)
		}
		return b, back
	}
	with := func(u *url.URL, name, value string) string {
		q := u.Query()
		q.Set(name, value)
		return u.Path + "?" + q.Encode()
	}

	b, back := away()
	if page, _ := b.open(with(back, "state", "forged")); page != "/sign-in?problem=expired" {
		t.Errorf("another state: %s", page)
	}
	_, back = away()
	if page, _ := s.newBrowser().open(back.RequestURI()); page != "/sign-in?problem=expired" {
		t.Errorf("another browser: %s", page)
	}
	b, back = away()
	if page, _ := b.open(with(back, "iss", "https://evil.example.com")); page != "/sign-in?problem=cancelled" {
		t.Errorf("another issuer: %s", page)
	}
	b, back = away()
	if page, _ := b.open(with(back, "code", "cmcp_ac_made-up")); page != "/sign-in?problem=expired" {
		t.Errorf("another code: %s", page)
	}
	b, back = away()
	if page, _ := b.open(with(back, "error", "access_denied")); page != "/sign-in?problem=cancelled" {
		t.Errorf("a refusal: %s", page)
	}
	b, back = away()
	if page, _ := b.open(with(back, "error", "invalid_target")); page != "/sign-in?problem=unavailable" {
		t.Errorf("a wrong registration: %s", page)
	}
	b, back = away()
	s.catalyst.SetDown(true)
	if page, _ := b.open(back.RequestURI()); page != "/sign-in?problem=unavailable" || b.session() != nil {
		t.Errorf("Catalyst down: %s", page)
	}
}

// Only a sign-in that was under way can put a refusal in the audit log, which
// nobody can fill by asking for the callback.
func TestStrayCallbacksAreNotAudited(t *testing.T) {
	s := newSignInServer(t)
	marker := uuid.NewString()
	b := s.newBrowser()
	if page, _ := b.open("/auth/callback?state=" + marker + "&code=x"); page != "/sign-in?problem=expired" {
		t.Errorf("landed on %s", page)
	}
	var before, after int
	count := `SELECT COUNT(*) FROM audit_log WHERE action = 'sign_in_refused' AND detail->>'reason' IN ('state', 'unknown_state')`
	if err := testPool.QueryRow(context.Background(), count).Scan(&before); err != nil {
		t.Fatal(err)
	}
	b.open("/auth/callback?state=" + marker)
	if err := testPool.QueryRow(context.Background(), count).Scan(&after); err != nil || after != 0 || before != 0 {
		t.Errorf("%d then %d entries, %v", before, after, err)
	}
}

func TestSafeReturn(t *testing.T) {
	for to, want := range map[string]string{
		"/projects/x?tab=1": "/projects/x?tab=1", "/": "/", "/author": "/author",
		"": "/", "projects": "/", "https://evil.example.com": "/", "//evil.example.com": "/", `/\evil.example.com`: "/",
		"/\tx": "/", "/%2f%2fevil.example.com": "/", "/auth/sign-in": "/", "/api/v1/projects": "/", "/sign-in?problem=x": "/", "/%zz": "/",
		"/" + strings.Repeat("a", 3000): "/",
	} {
		if got := signin.SafeReturn(to); got != want {
			t.Errorf("SafeReturn(%.40q) = %q, want %q", to, got, want)
		}
	}
}

// Whoever loses access in Catalyst is out at the next check, and while
// Catalyst cannot be asked the last good answer counts for an hour.
func TestSessionsAreCheckedWithCatalyst(t *testing.T) {
	s := newSignInServer(t)
	ada, b := s.newPerson(userGroup), s.newBrowser()
	b.open("/auth/sign-in")
	asked := s.catalyst.Count("/auth/introspect")
	b.me()
	if got := s.catalyst.Count("/auth/introspect"); got != asked {
		t.Error("Catalyst is asked on every request")
	}

	s.age(ada, "checked_at", "26 seconds")
	s.catalyst.Change(ada.ID, func(p *signintest.Person) { p.Name = "Ada L" })
	if m := b.me(); m.User == nil || m.User.DisplayName != "Ada L" {
		t.Errorf("after a check: %+v", m.User)
	}
	// Its token ends after an hour and is replaced.
	s.age(ada, "access_expires_at", "1 minute")
	s.age(ada, "checked_at", "26 seconds")
	if m := b.me(); m.User == nil || s.catalyst.Count("/oauth/token") != 2 {
		t.Errorf("after a refresh: %+v", m.User)
	}

	s.catalyst.SetDown(true)
	s.age(ada, "checked_at", "59 minutes")
	if m := b.me(); m.User == nil {
		t.Error("signed out as soon as Catalyst was down")
	}
	s.age(ada, "checked_at", "61 minutes")
	resp := b.send(http.MethodGet, "/api/v1/projects", nil, nil).expectStatus(t, http.StatusServiceUnavailable)
	if resp.errorCode(t) != "SIGN_IN_UNAVAILABLE" {
		t.Errorf("code %s", resp.errorCode(t))
	}
	s.catalyst.SetDown(false)
	if _, err := testPool.Exec(context.Background(), `UPDATE sessions SET checking_until = NULL WHERE user_id = $1`, ada.ID); err != nil {
		t.Fatal(err)
	}
	if m := b.me(); m.User == nil {
		t.Error("Catalyst is back and the session is not")
	}

	s.catalyst.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = true })
	s.age(ada, "checked_at", "26 seconds")
	resp = b.send(http.MethodGet, "/api/v1/projects", nil, nil).expectStatus(t, http.StatusUnauthorized)
	if resp.errorCode(t) != "SESSION_ENDED" || b.session() != nil {
		t.Errorf("a deactivated person: %s", resp.Body)
	}
	if got := s.audited(ada); got != "sign_in session_ended" {
		t.Errorf("audit = %q", got)
	}
}

// Introspection calls a token inactive when Catalyst has trouble of its own.
// That must not sign everybody out.
func TestAFaultInCatalystDoesNotEndASession(t *testing.T) {
	s := newSignInServer(t)
	ada, b := s.newPerson(userGroup), s.newBrowser()
	b.open("/auth/sign-in")
	s.catalyst.SetFaulty(true)
	s.age(ada, "checked_at", "26 seconds")
	if m := b.me(); m.User == nil {
		t.Fatal("signed out by a fault in Catalyst")
	}
	s.catalyst.SetFaulty(false)
	if _, err := testPool.Exec(context.Background(), `UPDATE sessions SET checking_until = NULL WHERE user_id = $1`, ada.ID); err != nil {
		t.Fatal(err)
	}
	if m := b.me(); m.User == nil || s.audited(ada) != "sign_in" {
		t.Errorf("after it: %+v, audit %q", m.User, s.audited(ada))
	}
}

func TestSessionsEnd(t *testing.T) {
	s := newSignInServer(t)
	for column, by := range map[string]string{"last_used_at": "481 minutes", "created_at": "721 minutes"} {
		ada, b := s.newPerson(userGroup), s.newBrowser()
		b.open("/auth/sign-in")
		s.age(ada, column, by)
		if m := b.me(); m.User != nil {
			t.Errorf("%s %s ago: still signed in", column, by)
		}
	}
	// Several requests at once refresh a token once: using one twice would
	// end the sign-in.
	ada, b := s.newPerson(userGroup), s.newBrowser()
	b.open("/auth/sign-in")
	s.age(ada, "access_expires_at", "1 minute")
	s.age(ada, "checked_at", "26 seconds")
	before, done := s.catalyst.Count("/oauth/token"), make(chan int, 8)
	for range 8 {
		go func() { done <- b.send(http.MethodGet, "/api/v1/projects", nil, nil).Status }()
	}
	for range 8 {
		if status := <-done; status != http.StatusOK {
			t.Errorf("status %d", status)
		}
	}
	if got := s.catalyst.Count("/oauth/token") - before; got != 1 {
		t.Errorf("refreshed %d times", got)
	}
}

func TestChangesWithASessionComeFromHadronsPages(t *testing.T) {
	s := newSignInServer(t)
	p := s.newProject()
	b, _ := s.member(p, "contributor")
	path, note := "/api/v1/projects/"+p.Slug+"/memories", map[string]any{"body": "a note"}

	b.send(http.MethodPost, path, note, nil).expectStatus(t, http.StatusCreated)
	for name, headers := range map[string]map[string]string{
		"another origin": {"Origin": "https://evil.example.com"},
		"no origin":      {"Origin": ""},
		"no header":      {"X-Hadron-Session": ""},
	} {
		resp := b.send(http.MethodPost, path, note, headers).expectStatus(t, http.StatusForbidden)
		if resp.errorCode(t) != "CROSS_SITE_REQUEST" {
			t.Errorf("%s: %s", name, resp.Body)
		}
	}
	// A key is a key whatever cookie comes with it.
	b.send(http.MethodPost, path, note, map[string]string{"X-API-Key": p.APIKey, "Origin": "", "X-Hadron-Session": ""}).expectStatus(t, http.StatusCreated)
}

func TestWithoutSignIn(t *testing.T) {
	ts := newTestServer(t)
	var m me
	ts.do(http.MethodGet, "/api/v1/me", "", nil).expectStatus(t, http.StatusOK).decodeData(t, &m)
	if m.SignIn != "off" || m.User != nil {
		t.Errorf("me = %+v", m)
	}
	for _, path := range []string{"/auth/sign-in", signin.CallbackPath} {
		resp, err := ts.client.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s answers %d", path, resp.StatusCode)
		}
	}
}

// siteRole is the role of whoever is at the browser, or none.
func (b *browser) siteRole() string {
	b.s.t.Helper()
	if m := b.me(); m.User != nil {
		return m.User.SiteRole
	}
	return "none"
}

func TestSiteRolesComeFromGroups(t *testing.T) {
	s := newSignInServer(t)
	for name, tc := range map[string]struct {
		groups []string
		page   string
		role   string
	}{
		"a user":             {[]string{userGroup}, "/", "user"},
		"an admin":           {[]string{strings.ToUpper(adminGroup)}, "/", "admin"},
		"both":               {[]string{userGroup, adminGroup}, "/", "admin"},
		"neither":            {[]string{uuid.NewString()}, "/sign-in?problem=refused", "none"},
		"no groups whatever": {nil, "/sign-in?problem=refused", "none"},
	} {
		t.Run(name, func(t *testing.T) {
			p, b, live := s.newPerson(tc.groups...), s.newBrowser(), s.catalyst.Live()
			if page, _ := b.open("/auth/sign-in"); page != tc.page || b.siteRole() != tc.role {
				t.Errorf("landed on %s as %s", page, b.siteRole())
			}
			if tc.role == "none" && (s.audited(p) != "sign_in_refused" || s.catalyst.Live() != live) {
				t.Errorf("audit = %q, %d live in Catalyst", s.audited(p), s.catalyst.Live()-live)
			}
		})
	}
}

func TestSiteRolesFollowTheGroups(t *testing.T) {
	s := newSignInServer(t)
	p, b := s.newPerson(userGroup), s.newBrowser()
	b.open("/auth/sign-in")
	move := func(groups ...string) {
		s.catalyst.Change(p.ID, func(p *signintest.Person) { p.Groups = groups })
		s.age(p, "checked_at", "26 seconds")
	}
	move(adminGroup)
	if got := b.siteRole(); got != "admin" {
		t.Errorf("moved to the administrators: %s", got)
	}
	move()
	resp := b.send(http.MethodGet, "/api/v1/projects", nil, nil).expectStatus(t, http.StatusUnauthorized)
	if resp.errorCode(t) != "SESSION_ENDED" || s.catalyst.Live() != 0 || s.audited(p) != "sign_in session_ended" {
		t.Errorf("taken out of both: %s, %d live, audit %q", resp.Body, s.catalyst.Live(), s.audited(p))
	}
}

func TestAdminRecover(t *testing.T) {
	s := newSignInServer(t)
	p, b := s.newPerson(), s.newBrowser()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := admin.Main(context.Background(), args, &out, &errOut, os.Getenv, func(ctx context.Context) (*pgxpool.Pool, error) {
			return pgxpool.NewWithConfig(ctx, testPool.Config())
		})
		return code, out.String() + errOut.String()
	}
	for _, args := range [][]string{{}, {"recover"}, {"recover", "--help"}, {"recover", "ada"}, {"recover", "a b@example.com"}, {"grant", p.Email}} {
		if code, out := run(args...); code != 1 || out == "" {
			t.Errorf("%v: %d %s", args, code, out)
		}
	}
	if page, _ := b.open("/auth/sign-in"); page != "/sign-in?problem=refused" {
		t.Fatalf("before: %s", page)
	}
	if code, out := run("recover", strings.ToUpper(p.Email)); code != 0 || !strings.Contains(out, "Hadron Admin until") {
		t.Fatalf("recover: %d %s", code, out)
	}
	if page, _ := b.open("/auth/sign-in"); page != "/" || b.siteRole() != "admin" {
		t.Errorf("after: %s as %s", page, b.siteRole())
	}
	ctx := context.Background()
	var minutes float64
	if err := testPool.QueryRow(ctx, `SELECT EXTRACT(EPOCH FROM expires_at - NOW()) / 60 FROM admin_recoveries WHERE email = $1`, p.Email).Scan(&minutes); err != nil || minutes < 59 || minutes > 60 {
		t.Errorf("lasts %.1f minutes, %v", minutes, err)
	}
	var entries int
	if err := testPool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'admin_recovered' AND LOWER(detail->>'email') = $1`, p.Email).Scan(&entries); err != nil || entries != 1 {
		t.Errorf("%d audit entries, %v", entries, err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE admin_recoveries SET expires_at = NOW() WHERE email = $1`, p.Email); err != nil {
		t.Fatal(err)
	}
	if got := b.siteRole(); got != "none" {
		t.Errorf("after the hour: %s", got)
	}
}

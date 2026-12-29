package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

// breakTable makes the database refuse one kind of statement on a table until
// the returned function is called.
func breakTable(t *testing.T, table, statement string) (mend func()) {
	t.Helper()
	exec := func(sql string) {
		t.Helper()
		if _, err := testPool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE OR REPLACE FUNCTION test_fault() RETURNS TRIGGER AS $$ BEGIN RAISE EXCEPTION 'broken for a test'; END; $$ LANGUAGE plpgsql`)
	exec(`CREATE TRIGGER test_fault BEFORE ` + statement + ` ON ` + table + ` FOR EACH STATEMENT EXECUTE FUNCTION test_fault()`)
	mended := false
	mend = func() {
		if !mended {
			mended = true
			exec(`DROP TRIGGER test_fault ON ` + table)
		}
	}
	t.Cleanup(mend)
	return mend
}

// A fault while signing in ends on the sign-in page with nobody signed in.
func TestAFaultWhileSigningInSignsNobodyIn(t *testing.T) {
	s := newSignInServer(t)
	for _, tc := range []struct{ table, statement string }{
		{"sign_in_requests", "INSERT"}, // starting
		{"sign_in_requests", "DELETE"}, // starting, and coming back
		{"users", "INSERT"},
		{"sessions", "INSERT"},
		{"audit_log", "INSERT"}, // a sign-in that cannot be recorded does not count
	} {
		t.Run(tc.table+" "+tc.statement, func(t *testing.T) {
			s.newPerson(userGroup)
			b := s.newBrowser()
			mend := breakTable(t, tc.table, tc.statement)
			page, _ := b.open("/auth/sign-in")
			mend()
			if page != "/sign-in?problem=failed" || b.session() != nil || b.me().User != nil {
				t.Errorf("landed on %s, session %v", page, b.session())
			}
		})
	}
}

// Coming back with a refusal that cannot be recorded, or to a database that
// does not answer, is a failure too.
func TestAFaultOnTheWayBack(t *testing.T) {
	s := newSignInServer(t)
	s.newPerson(userGroup)
	for _, tc := range []struct{ table, statement, query string }{
		{"sign_in_requests", "DELETE", ""},
		{"audit_log", "INSERT", "&error=access_denied"},
	} {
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
		mend := breakTable(t, tc.table, tc.statement)
		page, _ := b.open(back.RequestURI() + tc.query)
		mend()
		if page != "/sign-in?problem=failed" || b.session() != nil {
			t.Errorf("%s: landed on %s", tc.table, page)
		}
	}
}

// While a session cannot be checked or ended, the request fails; it is never
// answered as if all were well.
func TestAFaultWhileCheckingASession(t *testing.T) {
	s := newSignInServer(t)
	ada, b := s.newPerson(userGroup), s.newBrowser()
	b.open("/auth/sign-in")
	fails := func(what, table, statement string) {
		t.Helper()
		s.age(ada, "checked_at", "26 seconds")
		if _, err := testPool.Exec(context.Background(), `UPDATE sessions SET checking_until = NULL WHERE user_id = $1`, ada.ID); err != nil {
			t.Fatal(err)
		}
		mend := breakTable(t, table, statement)
		defer mend()
		b.send(http.MethodGet, "/api/v1/projects", nil, nil).expectStatus(t, http.StatusInternalServerError)
	}
	fails("claiming the check", "sessions", "UPDATE")
	fails("bringing the person up to date", "users", "INSERT")
	s.catalyst.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = true })
	fails("ending it", "sessions", "DELETE")

	s.catalyst.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = false })
	mend := breakTable(t, "sessions", "DELETE")
	b.send(http.MethodPost, "/auth/sign-out", nil, nil).expectStatus(t, http.StatusInternalServerError)
	mend()
	if b.session() == nil {
		t.Error("the browser forgot a session that is still open")
	}
}

// After HADRON_SESSION_KEY is changed nobody's stored tokens can be read, so
// people sign in again.
func TestAChangedSessionKeyEndsSessions(t *testing.T) {
	s := newSignInServer(t)
	for _, columns := range []string{"access_token = 'x'", "refresh_token = 'x', access_expires_at = NOW()"} {
		ada, b := s.newPerson(userGroup), s.newBrowser()
		b.open("/auth/sign-in")
		s.age(ada, "checked_at", "26 seconds")
		if _, err := testPool.Exec(context.Background(), `UPDATE sessions SET `+columns+` WHERE user_id = $1`, ada.ID); err != nil {
			t.Fatal(err)
		}
		b.send(http.MethodGet, "/api/v1/projects", nil, nil).expectStatus(t, http.StatusUnauthorized)
		if got := s.audited(ada); got != "sign_in session_ended" {
			t.Errorf("%s: audit = %q", columns, got)
		}
	}
}

func TestOpenNeedsAKeyOfTheRightLength(t *testing.T) {
	if svc, err := signin.Open(signin.Config{Mode: signin.ModeOptional, SessionKey: []byte("short")}, nil); err == nil || svc != nil {
		t.Error("opened with a short key")
	}
	if svc, err := signin.Open(signin.Config{Mode: signin.ModeOff}, nil); err != nil || svc != nil {
		t.Errorf("off: %v, %v", svc, err)
	}
}

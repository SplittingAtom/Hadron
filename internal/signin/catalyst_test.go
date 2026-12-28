package signin_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

const (
	home     = "https://hadron.example.com"
	verifier = "a-verifier-that-is-long-enough-to-be-one-0123456789"
)

var ctx = context.Background()

func clientOf(c *signintest.Catalyst) *signin.Catalyst {
	return signin.NewCatalyst(signin.Config{CatalystURL: c.URL, PublicURL: home, ClientID: signintest.ClientID})
}

// visit follows the sign-in address as a browser would and returns what comes
// back to Hadron.
func visit(t *testing.T, address string) url.Values {
	t.Helper()
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, err := resp.Location()
	if err != nil {
		t.Fatalf("no way back: status %d", resp.StatusCode)
	}
	if got := back.Scheme + "://" + back.Host + back.Path; got != home+"/auth/callback" {
		t.Fatalf("sent back to %s", got)
	}
	return back.Query()
}

func signInWith(t *testing.T, client *signin.Catalyst) signin.Tokens {
	t.Helper()
	sum := sha256.Sum256([]byte(verifier))
	back := visit(t, client.SignInURL("the-state", base64.RawURLEncoding.EncodeToString(sum[:])))
	if back.Get("state") != "the-state" || back.Get("iss") != client.Issuer() {
		t.Fatalf("came back with %v", back)
	}
	tokens, err := client.Exchange(ctx, back.Get("code"), verifier)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Exchange(ctx, back.Get("code"), verifier); !errors.Is(err, signin.ErrInactive) {
		t.Errorf("a code used twice: %v", err)
	}
	return tokens
}

func TestCatalystSignsAPersonIn(t *testing.T) {
	c := signintest.New(t, home)
	ada := c.Add(signintest.Person{Email: "ada@example.com", Name: "Ada", Groups: []string{"AAAAAAAA-1111-4111-8111-111111111111"}})
	client := clientOf(c)
	tokens := signInWith(t, client)

	p, err := client.Person(ctx, tokens.Access)
	if err != nil || p.ID.String() != ada.ID || p.Email != ada.Email || p.Name != "Ada" ||
		len(p.GroupIDs) != 1 || p.GroupIDs[0] != "aaaaaaaa-1111-4111-8111-111111111111" {
		t.Fatalf("person = %+v, %v", p, err)
	}

	fresh, err := client.Refresh(ctx, tokens.Refresh)
	if err != nil || fresh.Refresh == tokens.Refresh || fresh.Access == tokens.Access {
		t.Fatalf("refresh = %v", err)
	}
	if err := client.Revoke(ctx, fresh.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Person(ctx, fresh.Access); !errors.Is(err, signin.ErrInactive) {
		t.Errorf("after revoking: %v", err)
	}
}

func TestCatalystTellsAnEndedSignInFromAFault(t *testing.T) {
	c := signintest.New(t, home)
	ada := c.Add(signintest.Person{Email: "ada@example.com"})
	client := clientOf(c)
	tokens := signInWith(t, client)

	c.SetVersion("2")
	if _, err := client.Person(ctx, tokens.Access); !errors.Is(err, signin.ErrUnavailable) {
		t.Errorf("another contract version: %v", err)
	}
	c.SetVersion("1")

	c.SetDown(true)
	if _, err := client.Person(ctx, tokens.Access); !errors.Is(err, signin.ErrUnavailable) {
		t.Errorf("person while down: %v", err)
	}
	if _, err := client.Refresh(ctx, tokens.Refresh); !errors.Is(err, signin.ErrUnavailable) {
		t.Errorf("refresh while down: %v", err)
	}
	if err := client.Revoke(ctx, tokens.Refresh); !errors.Is(err, signin.ErrUnavailable) {
		t.Errorf("revoke while down: %v", err)
	}
	c.SetDown(false)

	c.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = true })
	if _, err := client.Person(ctx, tokens.Access); !errors.Is(err, signin.ErrInactive) {
		t.Errorf("a deactivated person: %v", err)
	}
	if _, err := client.Refresh(ctx, tokens.Refresh); !errors.Is(err, signin.ErrInactive) {
		t.Errorf("refresh of a deactivated person: %v", err)
	}
}

// Answers a working Catalyst never gives, from something in its place.
func TestCatalystRefusesAnswersItCannotTrust(t *testing.T) {
	const good = `{"active":true,"ver":"1","sub":"11111111-1111-4111-8111-111111111111","principal_type":"user","aud":"` + home + `","client_id":"` + signintest.ClientID + `"}`
	cases := []struct {
		name, body string
		want       error
	}{
		{"good", good, nil},
		{"another audience", strings.Replace(good, home, "https://other.example.com", 1), signin.ErrInactive},
		{"another client", strings.Replace(good, signintest.ClientID, "someone", 1), signin.ErrInactive},
		{"a service account", strings.Replace(good, `"user"`, `"service_account"`, 1), signin.ErrInactive},
		{"no id", strings.Replace(good, "11111111-1111-4111-8111-111111111111", "x", 1), signin.ErrInactive},
		{"not JSON", "<html>", signin.ErrUnavailable},
		{"nothing said", "{}", signin.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
			defer srv.Close()
			client := signin.NewCatalyst(signin.Config{CatalystURL: srv.URL, PublicURL: home, ClientID: signintest.ClientID})
			if _, err := client.Person(ctx, "secret-token"); !errors.Is(err, tc.want) {
				t.Errorf("person: %v, want %v", err, tc.want)
			}
			if _, err := client.Refresh(ctx, "secret-token"); !errors.Is(err, signin.ErrUnavailable) || strings.Contains(err.Error(), "secret-token") {
				t.Errorf("tokens from such an answer: %v", err)
			}
		})
	}
	gone := signin.NewCatalyst(signin.Config{CatalystURL: "http://127.0.0.1:1", PublicURL: home, ClientID: "c"})
	if _, err := gone.Person(ctx, "secret-token"); !errors.Is(err, signin.ErrUnavailable) || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("unreachable: %v", err)
	}
}

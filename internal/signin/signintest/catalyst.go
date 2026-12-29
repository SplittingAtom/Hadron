// Package signintest is a stand-in for Catalyst, for tests: the authorization,
// token, revocation and introspection endpoints Hadron uses, with the rules of
// the real ones that Hadron depends on. A refresh token is good once, and
// using it again ends the sign-in; a token is active only for the resource it
// was issued for.
package signintest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// ClientID is the client Hadron is registered as.
const ClientID = "cmcp_client_hadron"

// Person is somebody with an account.
type Person struct {
	ID          string
	Email, Name string
	Groups      []string
	Deactivated bool
}

type grant struct {
	person          string
	access, refresh string
	revoked         bool
}

type code struct{ person, challenge, redirect, resource string }

// Catalyst is the stand-in. Its exported fields may be changed through Set.
type Catalyst struct {
	URL string
	// Resource is the address Hadron is registered under.
	Resource string

	mu       sync.Mutex
	people   map[string]*Person
	signedIn string
	codes    map[string]code
	grants   []*grant
	down     bool
	version  string
	faulty   bool
	counts   map[string]int
	groups   []Group
}

// DirectoryKey is the key of the service account that may read the directory.
const DirectoryKey = "sk_live_directory"

// Group is a group of people.
type Group struct{ ID, Name string }

// New starts a stand-in for the Hadron at resource.
func New(t *testing.T, resource string) *Catalyst {
	t.Helper()
	c := &Catalyst{Resource: resource, people: map[string]*Person{}, codes: map[string]code{}, version: "1", counts: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", c.authorize)
	mux.HandleFunc("POST /oauth/token", c.token)
	mux.HandleFunc("POST /oauth/revoke", c.revoke)
	mux.HandleFunc("POST /auth/introspect", c.introspect)
	mux.HandleFunc("GET /auth/directory/people/{id}", c.directory(c.lookup))
	mux.HandleFunc("GET /auth/directory/people", c.directory(c.searchPeople))
	mux.HandleFunc("GET /auth/directory/groups", c.directory(c.searchGroups))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.counts[r.URL.Path]++
		if c.down {
			http.Error(w, "upstream error", http.StatusBadGateway)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c.URL = srv.URL
	return c
}

// Add gives somebody an account and makes them the one at the browser.
func (c *Catalyst) Add(p Person) Person {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	c.people[p.ID] = &p
	c.signedIn = p.ID
	return p
}

// SetGroups replaces the groups the directory knows.
func (c *Catalyst) SetGroups(groups ...Group) { c.mu.Lock(); c.groups = groups; c.mu.Unlock() }

// Change changes an account.
func (c *Catalyst) Change(id string, change func(*Person)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change(c.people[id])
}

// SetDown makes every endpoint fail, or work again.
func (c *Catalyst) SetDown(down bool) { c.mu.Lock(); c.down = down; c.mu.Unlock() }

// SetFaulty makes Catalyst fail inside: introspection then says every token is
// inactive, as the real one does, and the token endpoint says it is unavailable.
func (c *Catalyst) SetFaulty(faulty bool) { c.mu.Lock(); c.faulty = faulty; c.mu.Unlock() }

// SetVersion changes the version of the introspection contract.
func (c *Catalyst) SetVersion(v string) { c.mu.Lock(); c.version = v; c.mu.Unlock() }

// Count is how many requests a path has had.
func (c *Catalyst) Count(path string) int { c.mu.Lock(); defer c.mu.Unlock(); return c.counts[path] }

// Live is how many sign-ins have not ended.
func (c *Catalyst) Live() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, g := range c.grants {
		if !g.revoked {
			n++
		}
	}
	return n
}

// authorize is the whole visit: the person is signed in and has approved
// Hadron, so the browser goes straight back.
func (c *Catalyst) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if q.Get("client_id") != ClientID || err != nil || q.Get("redirect_uri") != c.Resource+"/auth/callback" {
		http.Error(w, "this application is not registered", http.StatusBadRequest)
		return
	}
	back := url.Values{"state": {q.Get("state")}, "iss": {c.URL}}
	switch {
	case q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43:
		back.Set("error", "invalid_request")
	case q.Get("resource") != c.Resource:
		back.Set("error", "invalid_target")
	case c.signedIn == "":
		back.Set("error", "access_denied")
	default:
		value := "cmcp_ac_" + uuid.NewString()
		c.codes[value] = code{c.signedIn, q.Get("code_challenge"), q.Get("redirect_uri"), q.Get("resource")}
		back.Set("code", value)
	}
	redirect.RawQuery = back.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func (c *Catalyst) token(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil || r.PostForm.Get("client_id") != ClientID {
		answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_client"})
		return
	}
	f := r.PostForm
	if c.faulty {
		answer(w, http.StatusServiceUnavailable, map[string]any{"error": "temporarily_unavailable"})
		return
	}
	refuse := func() { answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"}) }
	var g *grant
	switch f.Get("grant_type") {
	case "authorization_code":
		issued, ok := c.codes[f.Get("code")]
		delete(c.codes, f.Get("code"))
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if !ok || issued.redirect != f.Get("redirect_uri") || issued.resource != f.Get("resource") ||
			issued.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) || c.people[issued.person].Deactivated {
			refuse()
			return
		}
		g = &grant{person: issued.person}
		c.grants = append(c.grants, g)
	case "refresh_token":
		for _, each := range c.grants {
			if each.refresh == f.Get("refresh_token") {
				g = each
			}
		}
		if g == nil {
			// Used before: whoever has it may have stolen it. End them all.
			for _, each := range c.grants {
				each.revoked = true
			}
			refuse()
			return
		}
		if g.revoked || c.people[g.person].Deactivated {
			refuse()
			return
		}
	default:
		answer(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
		return
	}
	g.access, g.refresh = "cmcp_at_"+uuid.NewString(), "cmcp_rt_"+uuid.NewString()
	answer(w, http.StatusOK, map[string]any{"access_token": g.access, "refresh_token": g.refresh, "token_type": "Bearer", "expires_in": 3600, "scope": "read"})
}

func (c *Catalyst) revoke(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	for _, g := range c.grants {
		if t := r.PostForm.Get("token"); t != "" && (t == g.refresh || t == g.access) {
			g.revoked = true
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (c *Catalyst) introspect(w http.ResponseWriter, r *http.Request) {
	var ask struct{ Token, Resource string }
	if json.NewDecoder(r.Body).Decode(&ask) != nil {
		answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}
	for _, g := range c.grants {
		p := c.people[g.person]
		if c.faulty || g.access != ask.Token || g.revoked || p.Deactivated || ask.Resource != c.Resource {
			continue
		}
		groups := []map[string]string{}
		for i, id := range p.Groups {
			groups = append(groups, map[string]string{"id": id, "name": fmt.Sprint("group ", i)})
		}
		answer(w, http.StatusOK, map[string]any{"active": true, "ver": c.version, "token_type": "mcp_oauth", "sub": p.ID, "principal_type": "user",
			"email": p.Email, "display_name": p.Name, "is_super_admin": false, "groups": groups, "aud": c.Resource, "client_id": ClientID, "oauth_scope": "read"})
		return
	}
	answer(w, http.StatusOK, map[string]any{"active": false})
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// directory lets in the service account alone.
func (c *Catalyst) directory(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-API-Key") != DirectoryKey:
			answer(w, http.StatusForbidden, map[string]any{"detail": "missing permission"})
		case c.faulty:
			answer(w, http.StatusServiceUnavailable, map[string]any{"detail": "temporarily unavailable"})
		default:
			next(w, r)
		}
	}
}

func (c *Catalyst) entry(p *Person) map[string]any {
	groups := []map[string]string{}
	for _, id := range p.Groups {
		if !p.Deactivated {
			groups = append(groups, map[string]string{"id": id, "name": "a group"})
		}
	}
	return map[string]any{"id": p.ID, "display_name": p.Name, "email": p.Email, "active": !p.Deactivated, "groups": groups}
}

func (c *Catalyst) lookup(w http.ResponseWriter, r *http.Request) {
	p, known := c.people[r.PathValue("id")]
	if !known {
		answer(w, http.StatusNotFound, map[string]any{"detail": "person not found"})
		return
	}
	answer(w, http.StatusOK, map[string]any{"ver": c.version, "person": c.entry(p)})
}

func contains(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}

// page cuts a list to the limit asked for, and says whether that left any out.
func page(r *http.Request, items []map[string]any) ([]map[string]any, any) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit > 0 && len(items) > limit {
		return items[:limit], "more"
	}
	return items, nil
}

func (c *Catalyst) searchPeople(w http.ResponseWriter, r *http.Request) {
	found := []map[string]any{}
	for _, p := range c.people {
		if q := r.URL.Query().Get("q"); !p.Deactivated && (contains(p.Name, q) || contains(p.Email, q)) {
			found = append(found, c.entry(p))
		}
	}
	found, next := page(r, found)
	answer(w, http.StatusOK, map[string]any{"ver": c.version, "people": found, "next_cursor": next})
}

func (c *Catalyst) searchGroups(w http.ResponseWriter, r *http.Request) {
	found, ids := []map[string]any{}, r.URL.Query()["id"]
	for _, g := range c.groups {
		if len(ids) > 0 && slices.Contains(ids, g.ID) || len(ids) == 0 && contains(g.Name, r.URL.Query().Get("q")) {
			found = append(found, map[string]any{"id": g.ID, "name": g.Name})
		}
	}
	found, next := page(r, found)
	answer(w, http.StatusOK, map[string]any{"ver": c.version, "groups": found, "next_cursor": next})
}

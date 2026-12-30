package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

// codeOf is the error code of an answer that may be no JSON.
func codeOf(r *apiResponse) string { return strings.Split(codeAndMessage(r), ":")[0] }

type ownedKey struct {
	keyView
	Access    string
	OwnerID   string `json:"owner_id"`
	OwnerName string `json:"owner_name"`
}

func (b *browser) makeKey(p testProject, body map[string]any) *apiResponse {
	return b.send(http.MethodPost, "/api/v1/projects/"+p.Slug+"/keys", body, nil)
}

// personalKey makes the browser's person a key of their own.
func (b *browser) personalKey(p testProject, more map[string]any) ownedKey {
	b.s.t.Helper()
	body := map[string]any{"name": unique("mine"), "personal": true}
	for k, v := range more {
		body[k] = v
	}
	var k ownedKey
	b.makeKey(p, body).expectStatus(b.s.t, http.StatusCreated).decodeData(b.s.t, &k)
	return k
}

// recheck makes the last answer about a person old enough to be asked again.
func (s *signInServer) recheck(p signintest.Person, age string) {
	s.t.Helper()
	if _, err := testPool.Exec(context.Background(), `UPDATE users SET checked_at = NOW() - $2::interval, checking_until = NULL WHERE id = $1`, p.ID, age); err != nil {
		s.t.Fatal(err)
	}
}

func (s *signInServer) setRole(p testProject, who signintest.Person, role string) {
	s.t.Helper()
	if _, err := testPool.Exec(context.Background(), `DELETE FROM project_members WHERE project_id = $1 AND principal_id = $2`, p.ID, who.ID); err != nil {
		s.t.Fatal(err)
	}
	if role != "" {
		s.give(p, "person", who.ID, role)
	}
}

// expectKey asks for a read and a write with a key, over REST and MCP.
func (s *signInServer) expectKey(p testProject, secret, when string, read, write int, code string) {
	s.t.Helper()
	base := "/api/v1/projects/" + p.Slug
	r := s.do(http.MethodGet, base+"/tickets", secret, nil)
	w := s.do(http.MethodPost, base+"/memories", secret, map[string]any{"body": "b"})
	if r.Status != read || w.Status != write || w.errorCode(s.t) != code {
		s.t.Errorf("%s: read %d, write %d %s; want %d, %d %s", when, r.Status, w.Status, w.errorCode(s.t), read, write, code)
	}
	listed := s.mcp(secret).request(s.t, "tools/list", nil, nil)
	if listed.Status != read {
		s.t.Errorf("%s: MCP answered %d, want %d", when, listed.Status, read)
	}
}

func TestAPersonalKeyFollowsItsPerson(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	b, ada := s.member(project, "admin")
	key := b.personalKey(project, nil)
	if key.OwnerID != ada.ID || key.OwnerName != ada.Name || key.Access != "contributor" || key.Role != "agent" {
		t.Fatalf("made %+v", key)
	}
	ok := func(when string) {
		t.Helper()
		s.expectKey(project, key.Secret, when, http.StatusOK, http.StatusCreated, "")
	}
	suspended := func(when string) {
		t.Helper()
		s.expectKey(project, key.Secret, when, http.StatusForbidden, http.StatusForbidden, "KEY_SUSPENDED")
	}
	ok("a Project Admin's")

	// A role in Hadron counts at once.
	s.setRole(project, ada, "viewer")
	s.expectKey(project, key.Secret, "a Viewer's", http.StatusOK, http.StatusForbidden, "ROLE_REQUIRED")
	s.setRole(project, ada, "")
	suspended("a former member's")
	s.setRole(project, ada, "contributor")
	ok("a member's again")

	// What Catalyst says counts when it is next asked: before the last answer is
	// 30 seconds old, though another request is asking.
	change := func(f func(*signintest.Person)) { s.catalyst.Change(ada.ID, f) }
	change(func(p *signintest.Person) { p.Deactivated = true })
	s.recheck(ada, "5 seconds")
	ok("just checked")
	s.recheck(ada, "31 seconds")
	if _, err := testPool.Exec(context.Background(), `UPDATE users SET checking_until = NOW() + INTERVAL '10 seconds' WHERE id = $1`, ada.ID); err != nil {
		t.Fatal(err)
	}
	suspended("a deactivated person's")
	change(func(p *signintest.Person) { p.Deactivated = false })
	s.recheck(ada, "26 seconds")
	ok("a restored person's")
	change(func(p *signintest.Person) { p.Groups = nil })
	s.recheck(ada, "26 seconds")
	suspended("somebody's who may not use Hadron")

	// Through a group, and for a Hadron Admin with no role.
	s.setRole(project, ada, "")
	team := uuid.NewString()
	s.give(project, "group", team, "contributor")
	change(func(p *signintest.Person) { p.Groups = []string{userGroup, team} })
	s.recheck(ada, "26 seconds")
	ok("a member's of a group")
	change(func(p *signintest.Person) { p.Groups = []string{adminGroup} })
	s.recheck(ada, "26 seconds")
	ok("a Hadron Admin's")

	// Catalyst down: the last answer is good for an hour. The project's own keys
	// do not depend on it.
	s.catalyst.SetDown(true)
	s.recheck(ada, "50 minutes")
	ok("with Catalyst down")
	s.recheck(ada, "61 minutes")
	s.expectKey(project, key.Secret, "with Catalyst down for long", http.StatusServiceUnavailable, http.StatusServiceUnavailable, "SIGN_IN_UNAVAILABLE")
	s.expectKey(project, project.APIKey, "the project's", http.StatusOK, http.StatusCreated, "")
	s.catalyst.SetDown(false)
	ok("with Catalyst back")

	// Without sign-in there is nobody to ask about.
	off := newTestServer(t)
	if code := off.do(http.MethodGet, "/api/v1/projects/"+project.Slug, key.Secret, nil).expectStatus(t, http.StatusForbidden).errorCode(t); code != "KEY_SUSPENDED" {
		t.Error(code)
	}
}

// Every route is tried with every kind of key that is held to its rights.
func TestNoKeyHasAdminRights(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			project := s.newProject()
			admin, _ := s.member(project, "admin")
			root := s.hadronAdmin()
			var reader ownedKey
			admin.makeKey(project, map[string]any{"name": "reader", "access": "viewer"}).expectStatus(t, http.StatusCreated).decodeData(t, &reader)
			mine := admin.personalKey(project, nil).Secret
			// Checking a key takes time by design, so one of each goes everywhere and
			// the others to one route.
			keys, readers := map[string]string{"a Project Admin's": mine}, map[string]string{"a personal read-only one": admin.personalKey(project, map[string]any{"access": "viewer"}).Secret}
			others := []string{mine, root.personalKey(project, nil).Secret, reader.Secret}
			if mode == signin.ModeRequired {
				keys, readers = map[string]string{"the project's": project.APIKey}, map[string]string{"a read-only one": reader.Secret}
				others = append(others, s.newOwnerKey(project, "owner"))
			}
			for i, secret := range others {
				if code := codeOf(s.do(http.MethodPatch, "/api/v1/projects/"+project.Slug, secret, map[string]any{"name": "x"})); code != "SIGN_IN_REQUIRED" {
					t.Errorf("key %d changed the settings: %q", i, code)
				}
			}
			for _, rt := range allRoutes(t, project.Slug, "00000000-0000-4000-8000-000000000000") {
				need := needed(rt)
				if keyRoutes.MatchString(rt.pattern) {
					need = 3
				}
				marks := mode == signin.ModeRequired && strings.HasSuffix(rt.pattern, "/mark") // for people alone
				for name, secret := range keys {
					code := codeOf(s.do(rt.method, rt.path, secret, map[string]any{}))
					if (code == "SIGN_IN_REQUIRED") != (need >= 3 || marks) {
						t.Errorf("%s %s with %s: %q", rt.method, rt.pattern, name, code)
					}
				}
				for name, secret := range readers {
					got := s.do(rt.method, rt.path, secret, map[string]any{})
					want := ""
					if need >= 3 {
						want = "SIGN_IN_REQUIRED"
					} else if isWrite(rt.method) {
						want = "ROLE_REQUIRED"
					}
					if code := codeOf(got); want != "" && code != want || want == "" && got.Status == http.StatusForbidden {
						t.Errorf("%s %s with %s: %d %q, want %q", rt.method, rt.pattern, name, got.Status, code, want)
					}
				}
			}

			// Approving a spec shares its route, and its tool, with other moves.
			var spec struct{ ID string }
			base := "/api/v1/projects/" + project.Slug
			s.do(http.MethodPost, base+"/specs", mine, map[string]any{"title": "t", "description": "d", "author": "a"}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
			move := base + "/specs/" + spec.ID + "/transition"
			s.do(http.MethodPost, move, mine, map[string]any{"status": "review"}).expectStatus(t, http.StatusOK)
			if code := s.do(http.MethodPost, move, mine, map[string]any{"status": "approved", "approved_by": "Ada"}).expectStatus(t, http.StatusForbidden).errorCode(t); code != "SIGN_IN_REQUIRED" {
				t.Error(code)
			}
			planner := s.mcp(admin.personalKey(project, map[string]any{"tool_set": "planner"}).Secret)
			if text, failed := planner.try(t, "hadron_spec", map[string]any{"spec": spec.ID, "status": "approved", "approved_by": "Ada"}); !failed || !strings.Contains(text, "no API key can do it") {
				t.Errorf("approving over MCP: %v %s", failed, text)
			}
			if text, failed := s.mcp(reader.Secret).try(t, "hadron_remember", map[string]any{"note": "b"}); !failed || !strings.Contains(text, "may only read") {
				t.Errorf("writing over MCP with a read-only key: %v %s", failed, text)
			}
			if text, failed := s.mcp(reader.Secret).try(t, "hadron_find", map[string]any{"text": "x"}); failed {
				t.Errorf("reading over MCP with a read-only key: %s", text)
			}
		})
	}
}

func TestWhoMakesWhichKey(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, _ := s.member(project, "admin")
	contributor, bob := s.member(project, "contributor")
	viewer, _ := s.member(project, "viewer")
	refused := func(r *apiResponse, status int, code string) {
		t.Helper()
		if got := r.expectStatus(t, status).errorCode(t); got != code {
			t.Errorf("code %s, want %s", got, code)
		}
	}

	// A Viewer gets one that reads, and is not given another.
	if k := viewer.personalKey(project, nil); k.Access != "viewer" {
		t.Errorf("a Viewer's key has %s", k.Access)
	}
	refused(viewer.makeKey(project, map[string]any{"name": "w", "personal": true, "access": "contributor"}), http.StatusForbidden, "ROLE_REQUIRED")
	for _, b := range []*browser{viewer, contributor} {
		refused(b.makeKey(project, map[string]any{"name": "p"}), http.StatusForbidden, "ROLE_REQUIRED")
	}
	// Without a person there is nobody for it to be of.
	personal := map[string]any{"name": "p", "personal": true}
	path := "/api/v1/projects/" + project.Slug + "/keys"
	refused(s.do(http.MethodPost, path, project.APIKey, personal), http.StatusForbidden, "SIGN_IN_REQUIRED")
	refused(s.doWithHeaders(http.MethodPost, path, "", personal, s.browserHeaders()), http.StatusForbidden, "SIGN_IN_REQUIRED")
	for _, wrong := range []map[string]any{{"access": "admin"}, {"role": "owner"}, {"expires_at": time.Now().Add(366 * 24 * time.Hour)}} {
		wrong["name"], wrong["personal"] = "wrong", true
		refused(admin.makeKey(project, wrong), http.StatusBadRequest, "BAD_REQUEST")
	}
	refused(admin.makeKey(project, map[string]any{"name": "o", "role": "owner", "access": "viewer"}), http.StatusBadRequest, "BAD_REQUEST")

	// 90 days when nobody says, and up to 365.
	mine := contributor.personalKey(project, nil)
	if days := time.Until(*mine.ExpiresAt).Hours() / 24; days < 89.9 || days > 90.1 {
		t.Errorf("expires in %.1f days", days)
	}
	contributor.personalKey(project, map[string]any{"expires_at": time.Now().Add(364 * 24 * time.Hour)})

	// A name is one person's own.
	contributor.personalKey(project, map[string]any{"name": "laptop"})
	theirs := admin.personalKey(project, map[string]any{"name": "laptop"})
	refused(contributor.makeKey(project, map[string]any{"name": "laptop", "personal": true}), http.StatusConflict, "DUPLICATE_KEY_NAME")

	// Whose keys who sees.
	count := func(r *apiResponse) (own, personal int) {
		t.Helper()
		var keys []ownedKey
		r.expectStatus(t, http.StatusOK).decodeData(t, &keys)
		for _, k := range keys {
			if k.OwnerID == "" {
				own++
			} else {
				personal++
			}
		}
		return own, personal
	}
	for name, c := range map[string]struct {
		r             *apiResponse
		own, personal int
	}{
		"a Project Admin": {admin.send(http.MethodGet, path, nil, nil), 1, 5},
		"a Contributor":   {contributor.send(http.MethodGet, path, nil, nil), 0, 3},
		"a key":           {s.do(http.MethodGet, path, project.APIKey, nil), 1, 0},
		"nobody":          {s.do(http.MethodGet, path, "", nil), 1, 0},
	} {
		if own, personal := count(c.r); own != c.own || personal != c.personal {
			t.Errorf("%s sees %d of the project's and %d personal", name, own, personal)
		}
	}

	// Changing them: one's own, and a Project Admin may take any away.
	one := path + "/" + mine.ID
	for name, r := range map[string]*apiResponse{
		"another person": viewer.send(http.MethodDelete, one, nil, nil),
		"a key":          s.do(http.MethodPost, one+"/rotate", project.APIKey, nil),
		"nobody":         s.doWithHeaders(http.MethodDelete, one, "", nil, s.browserHeaders()),
		"of an admin's":  contributor.send(http.MethodDelete, path+"/"+theirs.ID, nil, nil),
	} {
		if r.Status != http.StatusNotFound {
			t.Errorf("%s: %d", name, r.Status)
		}
	}
	refused(admin.send(http.MethodPost, one+"/rotate", nil, nil), http.StatusForbidden, "NOT_YOUR_KEY")
	refused(admin.send(http.MethodPatch, one, map[string]any{"tool_set": "planner"}, nil), http.StatusForbidden, "NOT_YOUR_KEY")
	contributor.send(http.MethodPatch, one, map[string]any{"tool_set": "planner"}, nil).expectStatus(t, http.StatusOK)
	var rotated ownedKey
	contributor.send(http.MethodPost, one+"/rotate", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &rotated)
	s.expectKey(project, rotated.Secret, "a rotated key", http.StatusOK, http.StatusCreated, "")
	if rotated.OwnerID != bob.ID || !rotated.ExpiresAt.Equal(*mine.ExpiresAt) {
		t.Errorf("rotated %+v", rotated)
	}
	admin.send(http.MethodDelete, one, nil, nil).expectStatus(t, http.StatusNoContent)
	s.do(http.MethodGet, path, rotated.Secret, nil).expectStatus(t, http.StatusUnauthorized)

	log := strings.Join(s.audit(project), "\n")
	for _, action := range []string{"key_created", "key_changed", "key_rotated", "key_revoked"} {
		if !strings.Contains(log, action) {
			t.Errorf("no %s in the audit log", action)
		}
	}
	if strings.Contains(log, "hdn_proj_") {
		t.Error("the audit log holds a key")
	}
}

func TestKeyLimitsAreSettings(t *testing.T) {
	t.Setenv("HADRON_PERSONAL_KEY_LIMIT", "2")
	t.Setenv("HADRON_PROJECT_KEY_LIMIT", "3")
	s := newSignInServer(t)
	project, other := s.newProject(), s.newProject()
	b, ada := s.member(project, "admin")
	s.give(other, "person", ada.ID, "contributor")
	for range 2 {
		b.personalKey(project, nil)
		b.makeKey(project, map[string]any{"name": unique("shared")}).expectStatus(t, http.StatusCreated) // beside the first
	}
	for _, personal := range []bool{true, false} {
		if code := b.makeKey(project, map[string]any{"name": "more", "personal": personal}).expectStatus(t, http.StatusConflict).errorCode(t); code != "KEY_LIMIT_REACHED" {
			t.Error(code)
		}
	}
	b.personalKey(other, nil) // each project has its own
	colleague, _ := s.member(project, "contributor")
	colleague.personalKey(project, nil) // and each person
}

func TestAPersonalKeyNeedsTheDirectory(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	b, _ := s.member(project, "contributor")
	s.catalyst.SetVersion("2")
	if code := b.makeKey(project, map[string]any{"name": "mine", "personal": true}).expectStatus(t, http.StatusServiceUnavailable).errorCode(t); code != "DIRECTORY_UNAVAILABLE" {
		t.Error(code)
	}
}

// A key held to its rights writes suggestions for its own project alone.
func TestSuggestionsWithAPersonalKey(t *testing.T) {
	s := newSignInServer(t)
	project, other := s.newProject(), s.newProject()
	b, _ := s.member(project, "contributor")
	secret := b.personalKey(project, nil).Secret
	suggest := func(p testProject, key string) *apiResponse {
		return s.do(http.MethodPost, "/api/v1/suggestions", key, map[string]any{"project_slug": p.Slug, "body": "b", "author": "a"})
	}
	var mine, theirs struct{ ID string }
	suggest(project, secret).expectStatus(t, http.StatusCreated).decodeData(t, &mine)
	suggest(other, secret).expectStatus(t, http.StatusBadRequest)
	suggest(other, other.APIKey).expectStatus(t, http.StatusCreated).decodeData(t, &theirs)
	accept := func(id string) *apiResponse {
		return s.do(http.MethodPatch, "/api/v1/suggestions?id="+id, secret, map[string]any{"status": "accepted"})
	}
	accept(mine.ID).expectStatus(t, http.StatusOK)
	accept(theirs.ID).expectStatus(t, http.StatusNotFound)
}

package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/signin/signintest"
)

// wrongSecret has the prefix of a key, so its row is found, and another end.
func wrongSecret(secret string) string { return secret[:len(secret)-4] + "~~~~" }

// What the server remembers of a key that was used is only that its secret was
// right. Everything else about the key counts on the next request.
func TestAUsedKeyIsHeldToItsRowOnEveryRequest(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	project := s.newProject()
	s.newOwnerKey(project, "stays") // the last key cannot be revoked
	base := "/api/v1/projects/" + project.Slug
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := testPool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// read uses a project's key, and create a provisioning key.
	read := func(secret string) *apiResponse { return s.do(http.MethodGet, base+"/tickets", secret, nil) }
	create := func(secret string) *apiResponse {
		slug := unique("used")
		return s.do(http.MethodPost, "/api/v1/projects", secret, map[string]any{"name": slug, "slug": slug, "code": uniqueCode()})
	}
	expect := func(r *apiResponse, status int, code, when string) {
		t.Helper()
		if r.Status != status || code != "" && r.errorCode(t) != code {
			t.Errorf("%s: %d %s, want %d %s", when, r.Status, r.Body, status, code)
		}
	}

	type usedKey struct{ id, secret string }
	kinds := []struct {
		name, table string
		use         func(string) *apiResponse
		ok          int
		make        func() usedKey
		revoke      func(id string)
	}{
		{"project", "project_api_keys", read, http.StatusOK, func() usedKey {
			var k keyView
			s.do(http.MethodPost, base+"/keys", project.APIKey, map[string]any{"name": unique("k")}).expectStatus(t, http.StatusCreated).decodeData(t, &k)
			return usedKey{k.ID, k.Secret}
		}, func(id string) {
			admin.send(http.MethodDelete, base+"/keys/"+id, nil, nil).expectStatus(t, http.StatusNoContent)
		}},
		{"owner", "project_api_keys", read, http.StatusOK, func() usedKey {
			secret := s.newOwnerKey(project, unique("owner"))
			var id string
			if err := testPool.QueryRow(context.Background(), `SELECT id FROM project_api_keys WHERE key_prefix = $1`, secret[:17]).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return usedKey{id, secret}
		}, func(id string) {
			admin.send(http.MethodDelete, base+"/keys/"+id, nil, nil).expectStatus(t, http.StatusNoContent)
		}},
		{"personal", "project_api_keys", read, http.StatusOK, func() usedKey {
			b, _ := s.member(project, "contributor")
			k := b.personalKey(project, nil)
			return usedKey{k.ID, k.Secret}
		}, func(id string) {
			admin.send(http.MethodDelete, base+"/keys/"+id, nil, nil).expectStatus(t, http.StatusNoContent)
		}},
		{"provisioning", "provisioning_keys", create, http.StatusCreated, func() usedKey {
			k := admin.provisioningKey(nil)
			return usedKey{k.ID, k.Secret}
		}, func(id string) {
			admin.send(http.MethodDelete, provisioningPath+"/"+id, nil, nil).expectStatus(t, http.StatusNoContent)
		}},
	}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			// used is a key that has been right once, with a wrong secret refused
			// before and after.
			used := func() usedKey {
				k := kind.make()
				expect(kind.use(wrongSecret(k.secret)), http.StatusUnauthorized, "UNAUTHORIZED", "a wrong secret first")
				expect(kind.use(k.secret), kind.ok, "", "the first use")
				expect(kind.use(wrongSecret(k.secret)), http.StatusUnauthorized, "UNAUTHORIZED", "a wrong secret after the right one")
				expect(kind.use(k.secret), kind.ok, "", "the second use")
				return k
			}
			k := used()
			exec(`UPDATE `+kind.table+` SET expires_at = NOW() - INTERVAL '1 second' WHERE id = $1`, k.id)
			expect(kind.use(k.secret), http.StatusUnauthorized, "KEY_EXPIRED", "expired")
			expect(kind.use(wrongSecret(k.secret)), http.StatusUnauthorized, "UNAUTHORIZED", "expired, with a wrong secret")
			exec(`UPDATE `+kind.table+` SET expires_at = NOW() + INTERVAL '1 hour' WHERE id = $1`, k.id)
			expect(kind.use(k.secret), kind.ok, "", "with a later expiry")
			kind.revoke(k.id)
			expect(kind.use(k.secret), http.StatusUnauthorized, "UNAUTHORIZED", "revoked")
		})
	}

	t.Run("rotated", func(t *testing.T) {
		b, _ := s.member(project, "contributor")
		mine, shared := b.personalKey(project, nil), kinds[0].make()
		for id, old := range map[string]struct {
			by     *browser
			secret string
		}{mine.ID: {b, mine.Secret}, shared.id: {admin, shared.secret}} {
			expect(read(old.secret), http.StatusOK, "", "before")
			var rotated keyView
			old.by.send(http.MethodPost, base+"/keys/"+id+"/rotate", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &rotated)
			expect(read(old.secret), http.StatusUnauthorized, "UNAUTHORIZED", "the old secret")
			expect(read(rotated.Secret), http.StatusOK, "", "the new secret")
		}
	})

	t.Run("with other rights", func(t *testing.T) {
		write := func(secret string) *apiResponse {
			return s.do(http.MethodPost, base+"/memories", secret, map[string]any{"body": "b"})
		}
		k := kinds[0].make()
		expect(write(k.secret), http.StatusCreated, "", "before")
		exec(`UPDATE project_api_keys SET access = 'viewer', tool_set = 'reader' WHERE id = $1`, k.id)
		expect(write(k.secret), http.StatusForbidden, "ROLE_REQUIRED", "made read-only")

		b, ada := s.member(project, "contributor")
		mine := b.personalKey(project, nil)
		expect(write(mine.Secret), http.StatusCreated, "", "a Contributor's")
		s.setRole(project, ada, "viewer")
		expect(write(mine.Secret), http.StatusForbidden, "ROLE_REQUIRED", "a Viewer's")
		s.setRole(project, ada, "contributor")
		expect(write(mine.Secret), http.StatusCreated, "", "a Contributor's again")
		s.catalyst.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = true })
		s.recheck(ada, "31 seconds")
		expect(write(mine.Secret), http.StatusForbidden, "KEY_SUSPENDED", "a disabled person's")

		// An owner key does an owner's work until it is one no longer.
		secret := s.newOwnerKey(project, unique("owner"))
		settings := func(agentCap int) *apiResponse {
			return s.do(http.MethodPatch, base, secret, map[string]any{"settings": map[string]any{"default_agent_cap": agentCap}})
		}
		expect(settings(4), http.StatusOK, "", "an owner's")
		exec(`UPDATE project_api_keys SET role = 'agent' WHERE key_prefix = $1`, secret[:17])
		expect(settings(5), http.StatusForbidden, "OWNER_KEY_REQUIRED", "an agent's")
	})
}

// The time a key was last used is written once a minute at most.
func TestLastUsedIsWrittenOnceAMinute(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	project, provisioning := s.newProject(), admin.provisioningKey(nil)
	for _, k := range []struct {
		table, secret string
		use           func()
	}{
		{"project_api_keys", project.APIKey, func() { s.listKeys(project) }},
		{"provisioning_keys", provisioning.Secret, func() { s.provision(provisioning.Secret) }},
	} {
		read := func() (at *time.Time) {
			t.Helper()
			if err := testPool.QueryRow(context.Background(), `SELECT last_used_at FROM `+k.table+` WHERE key_prefix = $1`, k.secret[:17]).Scan(&at); err != nil {
				t.Fatal(err)
			}
			return at
		}
		age := func(by string) time.Time {
			t.Helper()
			if _, err := testPool.Exec(context.Background(), `UPDATE `+k.table+` SET last_used_at = NOW() - $2::interval WHERE key_prefix = $1`, k.secret[:17], by); err != nil {
				t.Fatal(err)
			}
			return *read()
		}
		if read() != nil {
			t.Fatalf("%s: used before its first use", k.table)
		}
		k.use()
		if read() == nil {
			t.Errorf("%s: the first use was not written", k.table)
		}
		was := age("50 seconds")
		k.use()
		if at := read(); !at.Equal(was) {
			t.Errorf("%s: written again within a minute", k.table)
		}
		was = age("61 seconds")
		k.use()
		if at := read(); !at.After(was.Add(time.Minute)) {
			t.Errorf("%s: not written after a minute: %v, was %v", k.table, at, was)
		}
	}
}

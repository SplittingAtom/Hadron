package repository_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func TestSignInRequestsAreGoodOnce(t *testing.T) {
	db := pool(t)
	ctx, repo := context.Background(), repository.NewSignInRepo(db)
	state := []byte(uuid.NewString())
	req := models.SignInRequest{Verifier: []byte("sealed"), ReturnTo: "/projects/x"}
	if err := repo.StartSignIn(ctx, state, req, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err := repo.TakeSignIn(ctx, state, time.Minute)
	if err != nil || got == nil || got.ReturnTo != req.ReturnTo || string(got.Verifier) != "sealed" {
		t.Fatalf("taken = %+v, %v", got, err)
	}
	if got, err := repo.TakeSignIn(ctx, state, time.Minute); got != nil || err != nil {
		t.Errorf("taken again = %+v, %v", got, err)
	}
	if err := repo.StartSignIn(ctx, state, req, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE sign_in_requests SET created_at = NOW() - INTERVAL '2 minutes' WHERE state_hash = $1`, state); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.TakeSignIn(ctx, state, time.Minute); got != nil || err != nil {
		t.Errorf("an old one = %+v, %v", got, err)
	}
}

func TestSessions(t *testing.T) {
	db := pool(t)
	ctx, repo := context.Background(), repository.NewSignInRepo(db)
	u := models.User{ID: uuid.New(), Email: "ada@example.com"}
	if err := repo.SaveUser(ctx, &u); err != nil {
		t.Fatal(err)
	}
	u.DisplayName = "Ada"
	if err := repo.SaveUser(ctx, &u); err != nil {
		t.Fatal(err)
	}
	hash := []byte(uuid.NewString())
	s := &models.Session{ID: uuid.New(), User: u, AccessToken: []byte("a"), RefreshToken: []byte("r"),
		AccessExpiresAt: time.Now().Add(time.Hour), GroupIDs: []string{"g1"}}
	if err := repo.CreateSession(ctx, hash, s, 12*time.Hour); err != nil {
		t.Fatal(err)
	}
	read := func() *models.Session {
		t.Helper()
		got, err := repo.Session(ctx, hash, 8*time.Hour, 12*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got == nil || got.User.Name() != "Ada" || got.GroupIDs[0] != "g1" || string(got.RefreshToken) != "r" {
		t.Fatalf("session = %+v", got)
	}

	// Only one server asks Catalyst at a time, and only when it is time to.
	begin := func() bool {
		t.Helper()
		first, err := repo.BeginCheck(ctx, s.ID, time.Minute, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return first
	}
	if begin() {
		t.Error("a check was due at once")
	}
	age := func(column, by string) {
		t.Helper()
		if _, err := db.Exec(ctx, `UPDATE sessions SET `+column+` = NOW() - $2::interval WHERE id = $1`, s.ID, by); err != nil {
			t.Fatal(err)
		}
	}
	age("checked_at", "2 minutes")
	if !begin() || begin() {
		t.Error("a due check must be one server's")
	}
	if err := repo.SaveTokens(ctx, s.ID, []byte("a2"), []byte("r2"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.EndCheck(ctx, s.ID, []string{"g2"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.GroupIDs[0] != "g2" || string(got.AccessToken) != "a2" || begin() {
		t.Errorf("after a check: %+v", got)
	}

	age("last_used_at", "9 hours")
	if read() != nil {
		t.Error("a session was good after its idle time")
	}
	age("last_used_at", "2 hours")
	if read() == nil || time.Since(read().LastUsedAt) > time.Minute {
		t.Error("reading a session did not count as use")
	}
	age("created_at", "13 hours")
	if read() != nil {
		t.Error("a session was good after its longest time")
	}
	if there, err := repo.DeleteSession(ctx, s.ID); !there || err != nil {
		t.Errorf("delete = %v, %v", there, err)
	}
}

func TestAuditEntriesCannotBeChanged(t *testing.T) {
	db := pool(t)
	ctx, repo := context.Background(), repository.NewAuditRepo(db)
	who, project := uuid.New(), uuid.New() // neither exists, or not any more
	e := &models.AuditEntry{Action: models.AuditSignIn, UserID: &who, Actor: "Ada", ProjectID: &project, ProjectSlug: "gone", Detail: map[string]any{"role": "admin"}}
	if err := repo.Add(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := repo.Add(ctx, &models.AuditEntry{Action: models.AuditSignOut, UserID: &who}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE audit_log SET actor = 'Eve' WHERE id = $1`, e.ID); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Errorf("changing an entry: %v", err)
	}
	got, _, err := repo.List(ctx, models.AuditFilter{Person: who.String()}, models.DefaultPagination())
	if err != nil || len(got) != 2 || got[0].Action != models.AuditSignOut || got[1].Actor != "Ada" || got[1].Detail["role"] != "admin" || got[1].ProjectSlug != "gone" {
		t.Errorf("entries = %+v, %v", got, err)
	}
}

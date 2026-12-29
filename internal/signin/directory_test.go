package signin_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/signin/signintest"
)

func directoryAt(url, key string) signin.Directory {
	return signin.NewCatalyst(signin.Config{CatalystURL: url, DirectoryKey: key})
}

func TestDirectory(t *testing.T) {
	ctx, c := context.Background(), signintest.New(t, "https://hadron.example.com")
	ada := c.Add(signintest.Person{Name: "Ada", Email: "ada@example.com", Groups: []string{"AAAAAAAA-1111-4111-8111-111111111111"}})
	d := directoryAt(c.URL, signintest.DirectoryKey)

	got, err := d.Lookup(ctx, uuid.MustParse(ada.ID))
	if err != nil || got.Name != "Ada" || got.Email != "ada@example.com" || !got.Active || len(got.GroupIDs) != 1 || got.GroupIDs[0] != "aaaaaaaa-1111-4111-8111-111111111111" {
		t.Fatalf("%+v, %v", got, err)
	}
	c.Change(ada.ID, func(p *signintest.Person) { p.Deactivated = true })
	if got, err := d.Lookup(ctx, uuid.MustParse(ada.ID)); err != nil || got.Active || len(got.GroupIDs) != 0 {
		t.Errorf("deactivated: %+v, %v", got, err)
	}
	if _, err := d.Lookup(ctx, uuid.New()); !errors.Is(err, signin.ErrUnknown) {
		t.Errorf("unknown: %v", err)
	}

	// More groups than one request may name.
	var groups []signintest.Group
	var ids []uuid.UUID
	for range 60 {
		id := uuid.New()
		ids, groups = append(ids, id), append(groups, signintest.Group{ID: id.String(), Name: "team"})
	}
	c.SetGroups(groups[1:]...)
	if found, err := d.Groups(ctx, ids); err != nil || len(found) != 59 {
		t.Errorf("%d groups, %v", len(found), err)
	}
	if found, more, err := d.SearchGroups(ctx, "TEA", 5); err != nil || len(found) != 5 || !more {
		t.Errorf("%d groups, more %v, %v", len(found), more, err)
	}

	// Nothing but a clear answer says anything about a person.
	unavailable := func(what string, d signin.Directory) {
		t.Helper()
		if _, err := d.Lookup(ctx, uuid.MustParse(ada.ID)); !errors.Is(err, signin.ErrUnavailable) {
			t.Errorf("%s: %v", what, err)
		}
		if _, err := d.Groups(ctx, ids); !errors.Is(err, signin.ErrUnavailable) {
			t.Errorf("%s: %v", what, err)
		}
	}
	unavailable("another key", directoryAt(c.URL, "sk_live_other"))
	c.SetFaulty(true)
	unavailable("a fault", d)
	c.SetFaulty(false)
	c.SetVersion("2")
	unavailable("another version", d)
	if _, err := directoryAt(c.URL, "").Lookup(ctx, uuid.New()); !errors.Is(err, signin.ErrNoDirectory) {
		t.Errorf("no key: %v", err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ver":"1","person":{"id":"` + uuid.NewString() + `","active":true}}`))
	}))
	if _, err := directoryAt(other.URL, "k").Lookup(ctx, uuid.New()); !errors.Is(err, signin.ErrUnavailable) {
		t.Errorf("somebody else: %v", err)
	}
	other.Close()
	if _, _, err := directoryAt(other.URL, "sk_live_secret").SearchPeople(ctx, "private-text", 5); !errors.Is(err, signin.ErrUnavailable) ||
		strings.Contains(err.Error(), "private-text") || strings.Contains(err.Error(), "sk_live") {
		t.Errorf("not there: %v", err)
	}
}

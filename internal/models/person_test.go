package models

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestActorFor(t *testing.T) {
	id := uuid.New()
	mine, projects := &APIKey{OwnerID: &id, OwnerName: "Ada"}, &APIKey{}
	for _, tc := range []struct {
		key         *APIKey
		agent, want string
	}{
		{projects, "scout", "scout"},
		{mine, "scout", "scout for Ada"},
		{mine, "scout for Ada", "scout for Ada"},
		{mine, "scout for Bob", "scout for Bob for Ada"}, // it cannot pass for his
	} {
		if got := tc.key.ActorFor(tc.agent); got != tc.want {
			t.Errorf("%q is named %q, want %q", tc.agent, got, tc.want)
		}
	}
	long := &APIKey{OwnerID: &id, OwnerName: strings.Repeat("é", 300)}
	if got := long.ActorFor(strings.Repeat("ü", 255)); utf8.RuneCountInString(got) != maxActor || !utf8.ValidString(got) {
		t.Errorf("%d characters, valid %v", utf8.RuneCountInString(got), utf8.ValidString(got))
	}
	if got := mine.ActorFor(strings.Repeat("a", 256)); len(got) <= maxActor {
		t.Error("a name that is too long was cut instead of refused")
	}
}

func TestPersonID(t *testing.T) {
	if PersonID(context.Background()) != nil {
		t.Error("nobody has an id")
	}
	id := uuid.New()
	if got := PersonID(WithPerson(context.Background(), id)); got == nil || *got != id {
		t.Errorf("got %v", got)
	}
}

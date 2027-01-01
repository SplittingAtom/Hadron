package models

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// What a record holds of who did something: their name, and in the _id column
// beside it the person's id, when a person was behind it.
const (
	maxActor           = 255 // characters, which is what the columns hold
	maxPersonBytes     = 200
	maxAgentOwnerBytes = 100 // of the person an agent worked for
)

type personContextKey struct{}

// WithPerson returns ctx for work done by a person, or for them by an agent
// with their personal key.
func WithPerson(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, personContextKey{}, id)
}

// PersonID is the id of the person behind the work, or nil when nobody is
// known to be: a key of the project, a server without sign-in, a scheduled job.
func PersonID(ctx context.Context) *uuid.UUID {
	if id, known := ctx.Value(personContextKey{}).(uuid.UUID); known {
		return &id
	}
	return nil
}

// RecordName is the person's name as records keep it.
func (u User) RecordName() string { return clipName(u.Name(), maxPersonBytes) }

// ActorFor names an agent that uses the key: with a personal key as
// "agent for Ada", and with any other by its own name. An agent that sends back
// the name a record gave it is not named twice.
func (k *APIKey) ActorFor(agent string) string {
	if !k.Personal() {
		return agent
	}
	of := " for " + clipName(k.OwnerName, maxAgentOwnerBytes)
	if strings.HasSuffix(agent, of) {
		return agent
	}
	// A name that is too long by itself is left so, to be refused.
	if name := []rune(agent); len(name) <= maxActor {
		agent = string(name[:min(len(name), maxActor-utf8.RuneCountInString(of))])
	}
	return agent + of
}

func clipName(name string, limit int) string {
	return strings.ToValidUTF8(name[:min(len(name), limit)], "")
}

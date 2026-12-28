package signin

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Provider is who holds the users. Catalyst is the only one there is; the
// rest of Hadron knows people through this interface alone.
type Provider interface {
	// SignInURL is where to send a browser to sign in. challenge is the PKCE
	// challenge of the verifier that Exchange is given later.
	SignInURL(state, challenge string) string
	// Issuer is the address the provider names itself by when it sends a
	// person back.
	Issuer() string
	// Exchange turns the code a person came back with into tokens.
	Exchange(ctx context.Context, code, verifier string) (Tokens, error)
	// Refresh turns a refresh token, good once, into new tokens.
	Refresh(ctx context.Context, refreshToken string) (Tokens, error)
	// Person says who a token is for and which groups they are in now.
	Person(ctx context.Context, accessToken string) (Person, error)
	// Revoke ends the tokens of a sign-in.
	Revoke(ctx context.Context, refreshToken string) error
}

// Tokens are the provider's, for one person and for Hadron alone.
type Tokens struct {
	Access, Refresh string
	ExpiresAt       time.Time
}

// Person is who signed in.
type Person struct {
	ID          uuid.UUID
	Email, Name string
	GroupIDs    []string
}

var (
	// ErrInactive means the provider does not vouch for the token: the person
	// was deactivated, or it ended or was revoked.
	ErrInactive = errors.New("Catalyst does not accept this sign-in any more")
	// ErrUnavailable means the provider gave no usable answer, which says
	// nothing about the person.
	ErrUnavailable = errors.New("Catalyst cannot be reached")
)

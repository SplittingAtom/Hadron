package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// maxProvenKeys bounds what keyChecks remembers. When it is full it starts
// again, and every key in use costs one bcrypt more.
const maxProvenKeys = 1024

// keyChecks says whether a secret is the one a stored bcrypt hash was made
// from. bcrypt is slow on purpose, so it runs until a hash has been matched
// once; from then on the digest of the secret that matched decides. A digest
// does for this where it would not do for a password: a key is 192 random bits.
//
// It knows hashes, not keys. Whether a key is there, has expired and what it may
// do is read from its row on every request, and a rotated key has another hash.
type keyChecks struct {
	compare func(hash, secret []byte) error
	// running has a place for each bcrypt that may run at once: as many as
	// there are processors, since more would not finish sooner.
	running chan struct{}

	mu     sync.Mutex
	proven map[string][sha256.Size]byte // by stored hash
	turns  map[string]*keyTurn          // by stored hash, while a request has or waits for one
}

// keyTurn lets one request at a time run bcrypt against one hash.
type keyTurn struct {
	taken chan struct{}
	users int
}

func newKeyChecks() *keyChecks {
	return &keyChecks{
		compare: bcrypt.CompareHashAndPassword,
		running: make(chan struct{}, runtime.GOMAXPROCS(0)),
		proven:  map[string][sha256.Size]byte{},
		turns:   map[string]*keyTurn{},
	}
}

// matches says whether secret is the one hash was made from. An error means
// that it could not be told, and is not a refusal.
//
// Requests with the same hash wait for each other before they take a place to
// run in. A flood of wrong secrets against one key that has not been used yet
// so takes one place, and other keys do not queue behind it.
func (c *keyChecks) matches(ctx context.Context, hash, secret string) (bool, error) {
	digest := sha256.Sum256([]byte(secret))
	if same, known := c.known(hash, digest); known {
		return same, nil
	}

	turn := c.join(hash)
	defer c.leave(hash, turn)
	if err := enter(ctx, turn.taken); err != nil {
		return false, err
	}
	defer func() { <-turn.taken }()
	// Whoever was before may have had the right secret.
	if same, known := c.known(hash, digest); known {
		return same, nil
	}
	if err := enter(ctx, c.running); err != nil {
		return false, err
	}
	defer func() { <-c.running }()

	switch err := c.compare([]byte(hash), []byte(secret)); {
	case err == nil:
		c.remember(hash, digest)
		return true, nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return false, nil
	default:
		return false, fmt.Errorf("check an API key: %w", err)
	}
}

// enter takes a place, or gives up when the request ends.
func enter(ctx context.Context, places chan struct{}) error {
	select {
	case places <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("wait to check an API key: %w", ctx.Err())
	}
	if err := ctx.Err(); err != nil { // both were ready
		<-places
		return fmt.Errorf("wait to check an API key: %w", err)
	}
	return nil
}

func (c *keyChecks) known(hash string, digest [sha256.Size]byte) (same, known bool) {
	c.mu.Lock()
	want, known := c.proven[hash]
	c.mu.Unlock()
	return known && subtle.ConstantTimeCompare(want[:], digest[:]) == 1, known
}

func (c *keyChecks) remember(hash string, digest [sha256.Size]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.proven) >= maxProvenKeys {
		clear(c.proven)
	}
	c.proven[hash] = digest
}

func (c *keyChecks) join(hash string) *keyTurn {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn := c.turns[hash]
	if turn == nil {
		turn = &keyTurn{taken: make(chan struct{}, 1)}
		c.turns[hash] = turn
	}
	turn.users++
	return turn
}

func (c *keyChecks) leave(hash string, turn *keyTurn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if turn.users--; turn.users == 0 {
		delete(c.turns, hash)
	}
}

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// countedChecks compares by "hash of <secret>" and counts how often.
func countedChecks(places int) (*keyChecks, *atomic.Int64) {
	c, n := newKeyChecks(), &atomic.Int64{}
	c.running = make(chan struct{}, places)
	c.compare = func(hash, secret []byte) error {
		n.Add(1)
		if !bytes.Equal(hash, append([]byte("hash of "), secret...)) {
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return nil
	}
	return c, n
}

func expectMatch(t *testing.T, c *keyChecks, hash, secret string, want bool) {
	t.Helper()
	if got, err := c.matches(context.Background(), hash, secret); got != want || err != nil {
		t.Errorf("%s with %s: %v, %v; want %v", hash, secret, got, err, want)
	}
}

func TestAMatchedKeyIsNotComparedAgain(t *testing.T) {
	c, n := countedChecks(2)
	expectMatch(t, c, "hash of a", "wrong", false)
	expectMatch(t, c, "hash of a", "wrong", false)
	if n.Load() != 2 || len(c.proven) != 0 {
		t.Errorf("%d comparisons and %d remembered: a wrong secret is not to be", n.Load(), len(c.proven))
	}
	for range 5 {
		expectMatch(t, c, "hash of a", "a", true)
		expectMatch(t, c, "hash of a", "wrong", false)
	}
	if n.Load() != 3 {
		t.Errorf("%d comparisons, want 3", n.Load())
	}
	// Another hash, as after a rotation, knows nothing of it.
	expectMatch(t, c, "hash of b", "a", false)
	expectMatch(t, c, "hash of b", "b", true)
	if n.Load() != 5 || len(c.turns) != 0 || len(c.running) != 0 {
		t.Errorf("%d comparisons, %d turns and %d places left", n.Load(), len(c.turns), len(c.running))
	}
}

func TestWhatIsRememberedIsBounded(t *testing.T) {
	c, n := countedChecks(2)
	for i := range maxProvenKeys {
		expectMatch(t, c, fmt.Sprint("hash of ", i), fmt.Sprint(i), true)
	}
	if len(c.proven) != maxProvenKeys {
		t.Fatalf("%d remembered", len(c.proven))
	}
	expectMatch(t, c, "hash of more", "more", true)
	if len(c.proven) != 1 {
		t.Errorf("%d remembered after it was full, want 1", len(c.proven))
	}
	expectMatch(t, c, "hash of 0", "0", true)
	if n.Load() != maxProvenKeys+2 {
		t.Errorf("%d comparisons", n.Load())
	}
}

func TestRequestsTogetherCompareOnce(t *testing.T) {
	c, n := countedChecks(4)
	var all sync.WaitGroup
	for range 50 {
		for _, key := range []string{"a", "b", "c"} {
			all.Go(func() { expectMatch(t, c, "hash of "+key, key, true) })
		}
	}
	all.Wait()
	if n.Load() != 3 || len(c.turns) != 0 {
		t.Errorf("%d comparisons for three keys, %d turns left", n.Load(), len(c.turns))
	}
}

// Wrong secrets against one key take one place, whatever their number, so
// another key's first use does not wait for them.
func TestAFloodOnOneKeyLeavesRoomForOthers(t *testing.T) {
	c, n := countedChecks(2)
	plain, hold, most, now := c.compare, make(chan struct{}), atomic.Int64{}, atomic.Int64{}
	c.compare = func(hash, secret []byte) error {
		if string(hash) == "hash of flooded" {
			most.Store(max(most.Load(), now.Add(1)))
			defer now.Add(-1)
			<-hold
		}
		return plain(hash, secret)
	}
	var flood sync.WaitGroup
	for i := range 30 {
		flood.Go(func() { expectMatch(t, c, "hash of flooded", fmt.Sprint("wrong ", i), false) })
	}
	for now.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	for _, key := range []string{"a", "b"} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if ok, err := c.matches(ctx, "hash of "+key, key); !ok || err != nil {
			t.Errorf("%s: %v, %v", key, ok, err)
		}
		cancel()
	}
	// A request that ends gives up, and is not told that its key is wrong.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ok, err := c.matches(ctx, "hash of flooded", "flooded"); ok || !errors.Is(err, context.Canceled) {
		t.Errorf("a request that ended: %v, %v", ok, err)
	}
	close(hold)
	flood.Wait()
	if most.Load() != 1 || n.Load() != 32 || len(c.turns) != 0 || len(c.running) != 0 {
		t.Errorf("%d at once, %d comparisons, %d turns and %d places left", most.Load(), n.Load(), len(c.turns), len(c.running))
	}
}

// With every place taken, a request waits for one until it ends.
func TestWaitingForAPlaceEndsWithTheRequest(t *testing.T) {
	c, n := countedChecks(1)
	c.running <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if ok, err := c.matches(ctx, "hash of a", "a"); ok || !errors.Is(err, context.DeadlineExceeded) || n.Load() != 0 {
		t.Errorf("%v, %v after %d comparisons", ok, err, n.Load())
	}
	<-c.running
	expectMatch(t, c, "hash of a", "a", true)
}

// A hash that cannot be read is a fault, and not a wrong key.
func TestAStoredHashThatIsNone(t *testing.T) {
	if ok, err := newKeyChecks().matches(context.Background(), "no hash", "a"); ok || err == nil {
		t.Errorf("%v, %v", ok, err)
	}
}

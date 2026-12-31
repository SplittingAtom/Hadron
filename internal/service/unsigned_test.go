package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

// slowStore is a store that can be held up, or fail.
type slowStore struct {
	mu      sync.Mutex
	counts  map[models.UnsignedCall]int64
	fail    bool
	started chan struct{} // told when an Add begins, if set
	hold    chan struct{} // an Add waits for it, if set
	at, max int
}

func (s *slowStore) Add(ctx context.Context, call models.UnsignedCall, n int64) error {
	s.mu.Lock()
	s.at++
	s.max = max(s.max, s.at)
	started, hold := s.started, s.hold
	s.mu.Unlock()
	if started != nil {
		started <- struct{}{}
		<-hold
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.at--
	if s.fail {
		return errors.New("the database is away")
	}
	s.counts[call] += n
	return ctx.Err()
}

func (s *slowStore) List(context.Context, int) ([]models.UnsignedCaller, int, error) {
	return nil, 0, nil
}

func (s *slowStore) total() (n int64) {
	for _, c := range s.counts {
		n += c
	}
	return n
}

func call(client string) models.UnsignedCall {
	return models.UnsignedCall{Method: "GET", Route: "/api/v1/projects", Client: client}
}

// While one request writes, the others leave their counts to it: there is one
// write at a time, whatever arrives, and what waits is bounded.
func TestUnsignedRequestsShareOneWrite(t *testing.T) {
	store := &slowStore{counts: map[models.UnsignedCall]int64{}, started: make(chan struct{}), hold: make(chan struct{})}
	s := NewUnsignedCallerService(store)
	gone, cancel := context.WithCancel(context.Background())
	cancel() // a caller that has hung up is counted
	done := make(chan struct{})
	go func() { s.Count(gone, call("first")); close(done) }()
	<-store.started

	const more = 2 * maxPendingUnsigned
	for i := range more {
		s.Count(context.Background(), call(fmt.Sprintf("made-up-%d", i))) // returns at once
	}
	if len(s.pending) > maxPendingUnsigned+1 {
		t.Errorf("%d kinds wait in memory", len(s.pending))
	}
	store.mu.Lock()
	store.started = nil
	store.mu.Unlock()
	close(store.hold)
	<-done
	if store.total() != more+1 || store.max != 1 || store.counts[call(models.ClientOther)] != more-maxPendingUnsigned {
		t.Errorf("%d counted, %d as other, %d writes at once", store.total(), store.counts[call(models.ClientOther)], store.max)
	}
}

func TestACountThatCannotBeWrittenWaits(t *testing.T) {
	store := &slowStore{counts: map[models.UnsignedCall]int64{}, fail: true}
	s := NewUnsignedCallerService(store)
	s.Count(context.Background(), call("curl"))
	s.Count(context.Background(), call("curl"))
	store.fail = false
	s.Count(context.Background(), call("wget"))
	if store.counts[call("curl")] != 2 || store.counts[call("wget")] != 1 {
		t.Errorf("counts = %v", store.counts)
	}
}

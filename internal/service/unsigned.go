package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

const (
	// unsignedWriteTime is how long one request may spend writing counts.
	unsignedWriteTime = time.Second
	// maxPendingUnsigned bounds what waits in memory while the database is slow.
	maxPendingUnsigned = 500
	// maxUnsignedCallers is how much of the report is given.
	maxUnsignedCallers = 500
)

// UnsignedCallerStore is where the counts are kept, for every replica.
type UnsignedCallerStore interface {
	Add(ctx context.Context, call models.UnsignedCall, n int64) error
	List(ctx context.Context, limit int) (callers []models.UnsignedCaller, total int, err error)
}

// UnsignedCallerService counts the requests that a server which requires
// sign-in would refuse.
//
// A request writes its own count, and those that come while it does leave
// theirs to it. So a flood of unsigned requests holds one database connection
// of a replica and not all of them, and nothing runs between requests.
type UnsignedCallerService struct {
	store   UnsignedCallerStore
	mu      sync.Mutex
	pending map[models.UnsignedCall]int64
	writing bool
}

func NewUnsignedCallerService(store UnsignedCallerStore) *UnsignedCallerService {
	return &UnsignedCallerService{store: store, pending: map[models.UnsignedCall]int64{}}
}

// List returns the kinds of unsigned request seen lately, and how many there
// are.
func (s *UnsignedCallerService) List(ctx context.Context) ([]models.UnsignedCaller, int, error) {
	return s.store.List(ctx, maxUnsignedCallers)
}

// Count counts one request. It never fails the request: a count that cannot be
// written waits for the next one.
func (s *UnsignedCallerService) Count(ctx context.Context, call models.UnsignedCall) {
	s.mu.Lock()
	s.keep(call, 1)
	if s.writing {
		s.mu.Unlock()
		return
	}
	s.writing = true
	s.mu.Unlock()

	// The caller may have gone, and is counted all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unsignedWriteTime)
	defer cancel()
	for {
		s.mu.Lock()
		call, n := s.take()
		if n == 0 || ctx.Err() != nil {
			s.keep(call, n)
			s.writing = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		if err := s.store.Add(ctx, call, n); err != nil {
			slog.Warn("could not count unsigned requests", "error", err)
			s.mu.Lock()
			s.keep(call, n)
			s.writing = false
			s.mu.Unlock()
			return
		}
	}
}

// keep adds to what waits to be written, and take removes one kind from it.
// Both are called with the lock held.
func (s *UnsignedCallerService) keep(call models.UnsignedCall, n int64) {
	if n == 0 {
		return
	}
	if _, waits := s.pending[call]; !waits && len(s.pending) >= maxPendingUnsigned {
		call.Client = models.ClientOther
	}
	s.pending[call] += n
}

func (s *UnsignedCallerService) take() (call models.UnsignedCall, n int64) {
	for call, n = range s.pending {
		delete(s.pending, call)
		break
	}
	return call, n
}

package database

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// syncBuffer is a bytes.Buffer that a test may read while a migration writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// scratchPool opens a pool on a new, empty database.
func scratchPool(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := scratchDatabase(t)
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, dsn
}

// holdMigrateLock takes the migration lock on a connection of its own, as a
// second `hadron migrate` would, and returns a function that frees it.
func holdMigrateLock(t *testing.T, dsn string) (release func()) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, MigrateLockKey); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	// Unlock before closing: a closed connection's locks are freed only when
	// the server has noticed, which is a moment later.
	release = func() {
		once.Do(func() {
			if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, MigrateLockKey); err != nil {
				t.Errorf("unlock: %v", err)
			}
			conn.Close(ctx)
		})
	}
	t.Cleanup(release)
	return release
}

func lockHeld(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var held bool
	err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_locks
	   WHERE locktype = 'advisory' AND granted AND classid = 1751213170 AND objid = 1869507943 AND objsubid = 1
	     AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&held)
	if err != nil {
		t.Fatal(err)
	}
	return held
}

func TestMigrateLockWaitParsing(t *testing.T) {
	for value, want := range map[string]time.Duration{"": DefaultMigrateLockWait, "0": 0, "90s": 90 * time.Second, "10m": 10 * time.Minute} {
		if got, err := migrateLockWait(value); err != nil || got != want {
			t.Errorf("%q = %v, %v; want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"soon", "30", "-5s"} {
		if _, err := migrateLockWait(value); err == nil || !strings.Contains(err.Error(), "MIGRATE_LOCK_TIMEOUT") {
			t.Errorf("%q: err = %v", value, err)
		}
	}

	// A bad value stops a migration before it touches the database.
	pool, _ := scratchPool(t)
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "soon")
	if err := applyPending(context.Background(), pool, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "MIGRATE_LOCK_TIMEOUT") {
		t.Fatalf("err = %v", err)
	}
	if got := appliedNow(t, pool); len(got) != 0 {
		t.Fatalf("applied = %v", got)
	}
}

// While another session holds the lock, a command that would change the
// schema is refused (here at once, and after a short wait) and changes
// nothing; the commands that only read still answer.
func TestMigrateRefusesWhileAnotherHoldsTheLock(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	// Leave one migration pending so that up has something to do.
	if err := Down(ctx, pool, DownOptions{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	before := all[:len(all)-1]

	release := holdMigrateLock(t, pool.Config().ConnString())

	for _, wait := range []string{"0", "600ms"} {
		t.Setenv("MIGRATE_LOCK_TIMEOUT", wait)
		var out bytes.Buffer
		start := time.Now()
		err := applyPending(ctx, pool, &out)
		if err == nil || !strings.Contains(err.Error(), "another hadron migrate command is") ||
			!strings.Contains(err.Error(), "Nothing was changed") || !strings.Contains(err.Error(), "database session ") {
			t.Fatalf("up with wait %s: err = %v", wait, err)
		}
		if wait == "0" && (out.Len() != 0 || !strings.Contains(err.Error(), "MIGRATE_LOCK_TIMEOUT is 0")) {
			t.Errorf("wait 0: out = %q, err = %v", out.String(), err)
		}
		if wait != "0" {
			if waited := time.Since(start); waited < 300*time.Millisecond || waited > 5*time.Second {
				t.Errorf("waited %s for a 600ms timeout", waited)
			}
			if !strings.Contains(out.String(), "Waiting up to 600ms") || !strings.Contains(err.Error(), "session mode") {
				t.Errorf("wait %s: out = %q, err = %v", wait, out.String(), err)
			}
		}
		for _, opts := range []DownOptions{{}, {Count: 2}, {To: before[0]}} {
			if err := Down(ctx, pool, opts, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "another hadron migrate command is") {
				t.Fatalf("down %+v with wait %s: err = %v", opts, wait, err)
			}
		}
		if got := appliedNow(t, pool); !slices.Equal(got, before) {
			t.Fatalf("applied = %v", got)
		}
	}

	// Reading is not held up, and a request that cannot be met is refused
	// for its own reason without waiting.
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "1h")
	done := make(chan error, 1)
	go func() {
		var out bytes.Buffer
		if err := Status(ctx, pool, &out); err != nil || !strings.Contains(out.String(), "Pending (1):") {
			done <- err
			return
		}
		out.Reset()
		if err := Down(ctx, pool, DownOptions{DryRun: true}, &out); err != nil || !strings.Contains(out.String(), "Dry run: nothing was changed.") {
			done <- err
			return
		}
		if err := Down(ctx, pool, DownOptions{Count: 99}, &out); err == nil || !strings.Contains(err.Error(), "cannot reverse 99 migrations") {
			t.Errorf("down 99: %v", err)
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("status or dry run: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("status, a dry run or a refused request waited for the migration lock")
	}

	// Once the holder is gone the same commands work, and give the lock back.
	release()
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "0")
	if err := applyPending(ctx, pool, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all) {
		t.Fatalf("applied = %v", got)
	}
	if lockHeld(t, pool) {
		t.Fatal("up kept the migration lock")
	}
	if err := Down(ctx, pool, DownOptions{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if lockHeld(t, pool) {
		t.Fatal("down kept the migration lock")
	}
	// A down that fails gives the lock back too.
	if err := Down(ctx, pool, DownOptions{Count: len(all) + 5, All: true}, &bytes.Buffer{}); err == nil {
		t.Fatal("down past everything was not refused")
	}
	if lockHeld(t, pool) {
		t.Fatal("a refused down kept the migration lock")
	}
}

// A runner that starts while another holds the lock waits, applies nothing
// in the meantime, and carries on when the lock is free.
func TestMigrateWaitsForTheLock(t *testing.T) {
	ctx := context.Background()
	pool, dsn := scratchPool(t)
	release := holdMigrateLock(t, dsn)
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "2m")

	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- applyPending(ctx, pool, &out) }()

	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(out.String(), "Waiting up to 2m0s") {
		if time.Now().After(deadline) {
			t.Fatalf("the second runner never said it was waiting: %q", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(2 * migrateLockPoll)
	select {
	case err := <-done:
		t.Fatalf("the second runner did not wait: %v", err)
	default:
	}
	if got := appliedNow(t, pool); len(got) != 0 {
		t.Fatalf("applied while another runner held the lock: %v", got)
	}
	if strings.Contains(out.String(), "Applying migration") {
		t.Fatalf("output: %s", out.String())
	}

	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the second runner did not carry on once the lock was free")
	}
	if !strings.Contains(out.String(), "The other migration finished after") {
		t.Errorf("output: %s", out.String())
	}
	pending, err := Pending(ctx, pool)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending = %v, %v", pending, err)
	}
	if lockHeld(t, pool) {
		t.Fatal("the lock was kept")
	}
}

// Runners started together on an empty database: every one succeeds and each
// migration is applied once. Without the lock all but one fail on a table
// that already exists.
func TestConcurrentMigrateAppliesEachMigrationOnce(t *testing.T) {
	ctx := context.Background()
	_, dsn := scratchPool(t)
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "2m")

	const runners = 4
	outs := make([]syncBuffer, runners)
	errs := make([]error, runners)
	var wg sync.WaitGroup
	for i := range runners {
		pool, err := pgxpool.New(ctx, dsn) // each runner is its own process in real life
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = applyPending(ctx, pool, &outs[i])
		}()
	}
	wg.Wait()

	applications := map[string]int{}
	for i := range runners {
		if errs[i] != nil {
			t.Errorf("runner %d: %v", i, errs[i])
		}
		for _, line := range strings.Split(outs[i].String(), "\n") {
			if version, ok := strings.CutPrefix(line, "Applying migration "); ok {
				applications[version]++
			}
		}
	}
	files, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, f := range files {
		if version, ok := strings.CutSuffix(f.Name(), ".up.sql"); ok {
			want++
			if n := applications[version+" (up)..."]; n != 1 {
				t.Errorf("%s was applied %d times", version, n)
			}
		}
	}
	if len(applications) != want {
		t.Errorf("%d migrations applied, want %d: %v", len(applications), want, applications)
	}
}

// The lock is not the only guard: a migration already recorded cannot be
// committed again, and one no longer recorded cannot be reversed again.
func TestApplyAndReverseRefuseARepeat(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	newest := all[len(all)-1]

	err := applyOne(ctx, pool, newest, `CREATE TABLE applied_twice (id INT)`)
	if err == nil || !strings.Contains(err.Error(), "record migration "+newest) {
		t.Fatalf("err = %v", err)
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('applied_twice') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("the repeated migration was not rolled back (%v, %v)", exists, err)
	}
	if err := applyOne(ctx, pool, "999_broken", `SELECT no_such_function()`); err == nil || !strings.Contains(err.Error(), "execute 999_broken.up.sql") {
		t.Fatalf("err = %v", err)
	}

	err = reverseOne(ctx, pool, "999_never_applied", `DROP TABLE projects CASCADE`)
	if err == nil || !strings.Contains(err.Error(), "no longer recorded as applied") {
		t.Fatalf("err = %v", err)
	}
	if projectCount(t, pool) != 1 {
		t.Error("the repeated reversal was not rolled back")
	}
}

// A wait for the lock ends when the command is cancelled, and a lock that
// cannot be given back the ordinary way is freed by closing its connection.
func TestMigrateLockCancelAndDiscard(t *testing.T) {
	ctx := context.Background()
	pool, dsn := scratchPool(t)
	t.Setenv("MIGRATE_LOCK_TIMEOUT", "2m")

	release := holdMigrateLock(t, dsn)
	short, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	if _, _, err := lockForMigration(short, pool, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "wait for the migration lock") {
		t.Fatalf("err = %v", err)
	}
	release()

	conn, giveBack, err := lockForMigration(ctx, pool, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !lockHeld(t, pool) {
		t.Fatal("the lock is not held")
	}
	// The unlock answers false when the session does not hold the lock.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, MigrateLockKey); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock_shared($1)`, MigrateLockKey); err != nil {
		t.Fatal(err)
	}
	giveBack()
	// The connection is closed, and the server frees its lock a moment later.
	for deadline := time.Now().Add(10 * time.Second); lockHeld(t, pool); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the connection that could not unlock still holds a lock: it was not closed")
		}
	}
	if pool.Stat().TotalConns() > 1 {
		t.Fatalf("%d connections in the pool", pool.Stat().TotalConns())
	}
	if err := applyPending(ctx, pool, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

package database

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultConnectWait is how long Connect waits for the database when
// DB_CONNECT_TIMEOUT is not set.
const DefaultConnectWait = 30 * time.Second

// Connect opens a pool on the database named by DATABASE_URL.
//
// A database that does not answer yet is not an error straight away: Connect
// keeps trying for DB_CONNECT_TIMEOUT (a Go duration such as 90s or 10m;
// default 30s; 0 means one attempt). A process that starts before its database
// is reachable (a new pod whose network rules are still being applied, or a
// database that is still being created or restored) then waits instead of
// exiting and being restarted with a growing delay.
func Connect(ctx context.Context) (*pgxpool.Pool, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://hadron:hadron_dev@localhost:18880/hadron?sslmode=disable"
	}
	wait, err := connectWait(os.Getenv("DB_CONNECT_TIMEOUT"))
	if err != nil {
		return nil, err
	}
	return connect(ctx, dsn, wait)
}

// connectWait parses DB_CONNECT_TIMEOUT.
func connectWait(value string) (time.Duration, error) {
	if value == "" {
		return DefaultConnectWait, nil
	}
	wait, err := time.ParseDuration(value)
	if err != nil || wait < 0 {
		return 0, fmt.Errorf("DB_CONNECT_TIMEOUT %q is not a duration such as 30s or 10m", value)
	}
	return wait, nil
}

// connect pings the database until it answers or wait has passed.
func connect(ctx context.Context, dsn string, wait time.Duration) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	utcTimestamps(config)
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}

	start := time.Now()
	deadline := start.Add(wait)
	pause := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		// One attempt never outlasts the time that is left by much: a dropped
		// packet must not hold a single dial for minutes.
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err == nil {
			if attempt > 1 {
				slog.Info("database answered", "attempts", attempt, "waited", time.Since(start).Round(time.Millisecond).String())
			}
			return pool, nil
		}
		if ctx.Err() != nil || !time.Now().Add(pause).Before(deadline) {
			pool.Close()
			if attempt == 1 {
				return nil, fmt.Errorf("ping database: %w", err)
			}
			return nil, fmt.Errorf("ping database: no answer after %d attempts over %s: %w",
				attempt, time.Since(start).Round(time.Second), err)
		}
		if attempt == 1 {
			slog.Warn("database is not reachable yet; waiting", "for", wait.String(), "error", err.Error())
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
		if pause < 2*time.Second {
			pause *= 2
		}
	}
}

// utcTimestamps makes every connection of the pool read and write time in
// UTC, whatever the time zone of the server's host (TZ) or of the database.
//
// pgx hands a timestamptz to Go in the process's local zone, and Go writes a
// time to JSON with the offset of its zone, so on a host that is not in UTC
// every timestamp of a record came back with that host's offset while
// meta.timestamp, which the API makes itself, was in UTC. Scanning in UTC
// here, where every query of the server passes, makes all of them UTC: the
// instant is the same, only the offset it is written with changes.
//
// The session's time zone is set as well, so that SQL that turns a time into
// a date or a text (a day of an analytics chart, say) cuts days at UTC too.
func utcTimestamps(config *pgxpool.Config) {
	if config.ConnConfig.RuntimeParams == nil {
		config.ConnConfig.RuntimeParams = map[string]string{}
	}
	config.ConnConfig.RuntimeParams["timezone"] = "UTC"

	afterConnect := config.AfterConnect
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		timestamptz := &pgtype.Type{
			Name: "timestamptz", OID: pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		}
		conn.TypeMap().RegisterType(timestamptz)
		conn.TypeMap().RegisterType(&pgtype.Type{
			Name: "_timestamptz", OID: pgtype.TimestamptzArrayOID,
			Codec: &pgtype.ArrayCodec{ElementType: timestamptz},
		})
		if afterConnect != nil {
			return afterConnect(ctx, conn)
		}
		return nil
	}
}

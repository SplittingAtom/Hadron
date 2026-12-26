package database

import (
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// unusedAddr returns a local address nothing is listening on.
func unusedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestConnectWaitParsing(t *testing.T) {
	for value, want := range map[string]time.Duration{"": DefaultConnectWait, "0": 0, "90s": 90 * time.Second, "10m": 10 * time.Minute} {
		got, err := connectWait(value)
		if err != nil || got != want {
			t.Errorf("connectWait(%q) = %v, %v; want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"soon", "30", "-5s"} {
		if _, err := connectWait(value); err == nil || !strings.Contains(err.Error(), "DB_CONNECT_TIMEOUT") {
			t.Errorf("connectWait(%q): err = %v, want it refused by name", value, err)
		}
	}
}

func TestConnectRefusesABadTimeoutOrURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@"+unusedAddr(t)+"/db?sslmode=disable")
	t.Setenv("DB_CONNECT_TIMEOUT", "whenever")
	if _, err := Connect(context.Background()); err == nil || !strings.Contains(err.Error(), "DB_CONNECT_TIMEOUT") {
		t.Fatalf("err = %v", err)
	}
	if _, err := connect(context.Background(), "postgres://u:p@host:notaport/db", time.Second); err == nil ||
		!strings.Contains(err.Error(), "parse database URL") {
		t.Fatalf("bad URL: err = %v", err)
	}
}

// With no wait, an unreachable database fails on the first attempt, as before.
func TestConnectOneAttempt(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@"+unusedAddr(t)+"/db?sslmode=disable")
	t.Setenv("DB_CONNECT_TIMEOUT", "0")
	start := time.Now()
	_, err := Connect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ping database") || strings.Contains(err.Error(), "attempts") {
		t.Fatalf("err = %v, want a plain ping failure", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("one attempt took %s", time.Since(start))
	}
}

// A database that never answers is given the whole wait, then reported with
// how long was spent.
func TestConnectGivesUpAfterTheWait(t *testing.T) {
	dsn := "postgres://u:p@" + unusedAddr(t) + "/db?sslmode=disable"
	start := time.Now()
	_, err := connect(context.Background(), dsn, 1200*time.Millisecond)
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "attempts") {
		t.Fatalf("err = %v, want it to report the attempts", err)
	}
	if elapsed < 700*time.Millisecond || elapsed > 5*time.Second {
		t.Errorf("gave up after %s, want about the 1.2s wait", elapsed)
	}
}

func TestConnectStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	_, err := connect(ctx, "postgres://u:p@"+unusedAddr(t)+"/db?sslmode=disable", time.Minute)
	if err == nil {
		t.Fatal("no error")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %s to notice the cancellation", time.Since(start))
	}
}

// The case this exists for: the database is not reachable when the process
// starts and becomes reachable a moment later. Connect must wait and succeed.
// A local port that forwards to the test database opens after a delay.
func TestConnectWaitsForADatabaseThatComesUp(t *testing.T) {
	real := os.Getenv("HADRON_TEST_DATABASE_URL")
	if real == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set")
	}
	u, err := url.Parse(real)
	if err != nil {
		t.Fatal(err)
	}
	backend := u.Host
	front := unusedAddr(t)

	time.AfterFunc(900*time.Millisecond, func() {
		l, err := net.Listen("tcp", front)
		if err != nil {
			return
		}
		t.Cleanup(func() { l.Close() })
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer client.Close()
				server, err := net.Dial("tcp", backend)
				if err != nil {
					return
				}
				defer server.Close()
				go io.Copy(server, client)
				io.Copy(client, server)
			}()
		}
	})

	u.Host = front
	start := time.Now()
	pool, err := connect(context.Background(), u.String(), 20*time.Second)
	if err != nil {
		t.Fatalf("connect did not wait for the database: %v", err)
	}
	defer pool.Close()
	if waited := time.Since(start); waited < 800*time.Millisecond {
		t.Errorf("connected after %s, before the database was reachable", waited)
	}
	var one int
	if err := pool.QueryRow(context.Background(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("the pool does not work: %v", err)
	}
}

func TestConnectReachableDatabase(t *testing.T) {
	real := os.Getenv("HADRON_TEST_DATABASE_URL")
	if real == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set")
	}
	t.Setenv("DATABASE_URL", real)
	t.Setenv("DB_CONNECT_TIMEOUT", "")
	pool, err := Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
}

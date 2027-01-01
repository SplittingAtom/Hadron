package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// running is a server started on a free local port.
type running struct {
	srv  *Server
	url  string
	stop context.CancelFunc
	done chan error
}

func start(t *testing.T, handler http.Handler, drain, timeout time.Duration) *running {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{
		srv:  New(Config{Handler: handler, Drain: drain, ShutdownTimeout: timeout}),
		url:  "http://" + ln.Addr().String(),
		stop: cancel,
		done: make(chan error, 1),
	}
	go func() { r.done <- r.srv.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		r.srv.http.Close()
	})
	return r
}

// get makes one request on a connection of its own, as a client arriving
// through a load balancer does.
func get(t *testing.T, url string) (*http.Response, string, error) {
	t.Helper()
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body), nil
}

func (r *running) wait(t *testing.T, within time.Duration) error {
	t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(within):
		t.Fatalf("the server had not stopped after %s", within)
		return nil
	}
}

// app stands in for the router: a readiness path that is healthy and one
// ordinary path.
func app() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(ReadyPath, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":"ready"}`)
	})
	mux.HandleFunc("/work", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "done")
	})
	return mux
}

func TestServesNormallyUntilToldToStop(t *testing.T) {
	r := start(t, app(), time.Minute, time.Second)

	resp, body, err := get(t, r.url+ReadyPath)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(body, "ready") {
		t.Fatalf("ready before stop: status %v, body %q, err %v", resp, body, err)
	}
	if r.srv.Draining() {
		t.Error("the server reports draining before it was told to stop")
	}

	// A kept-alive connection is left open: nothing asks the client to close.
	keep := &http.Client{Timeout: 5 * time.Second}
	defer keep.CloseIdleConnections()
	kresp, err := keep.Get(r.url + "/work")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	io.Copy(io.Discard, kresp.Body)
	kresp.Body.Close()
	if kresp.Close {
		t.Error("the response closed the connection although the server is not draining")
	}
}

func TestDrainFailsReadinessAndKeepsServing(t *testing.T) {
	// The drain is long, so everything below happens inside it.
	r := start(t, app(), time.Minute, time.Second)
	r.stop()

	// Readiness fails as soon as the stop is noticed.
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, body, err := get(t, r.url+ReadyPath)
		if err != nil {
			t.Fatalf("readiness request during the drain: %v", err)
		}
		if resp.StatusCode == http.StatusServiceUnavailable {
			if !strings.Contains(body, `"status":"not_ready"`) || !strings.Contains(body, "shutting down") {
				t.Errorf("readiness body during the drain = %q", body)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("readiness Content-Type = %q", ct)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("readiness still answers %d after the stop", resp.StatusCode)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !r.srv.Draining() {
		t.Error("the server does not report draining")
	}

	// A HEAD probe fails the same way, without a body.
	req, _ := http.NewRequest(http.MethodHead, r.url+ReadyPath, nil)
	hresp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("HEAD readiness: %v", err)
	}
	hresp.Body.Close()
	if hresp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("HEAD readiness during the drain = %d, want 503", hresp.StatusCode)
	}

	// Ordinary requests on new connections are still served, and each
	// response tells the client to close its connection.
	for i := 0; i < 5; i++ {
		keep := &http.Client{Timeout: 5 * time.Second}
		resp, err := keep.Get(r.url + "/work")
		if err != nil {
			t.Fatalf("request %d during the drain: %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		keep.CloseIdleConnections()
		if resp.StatusCode != http.StatusOK || string(body) != "done" {
			t.Errorf("request %d during the drain: status %d, body %q", i, resp.StatusCode, body)
		}
		if !resp.Close {
			t.Errorf("request %d during the drain: the response did not ask to close the connection", i)
		}
	}

	// The server is still inside its drain.
	select {
	case err := <-r.done:
		t.Fatalf("the server stopped during the drain: %v", err)
	default:
	}
}

func TestStopsAfterTheDrain(t *testing.T) {
	const drain = 300 * time.Millisecond
	r := start(t, app(), drain, time.Second)

	stopped := time.Now()
	r.stop()
	// Served for the whole of the drain.
	for time.Since(stopped) < drain-100*time.Millisecond {
		if _, _, err := get(t, r.url+"/work"); err != nil {
			t.Fatalf("request %s into a %s drain: %v", time.Since(stopped), drain, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := r.wait(t, 5*time.Second); err != nil {
		t.Fatalf("Serve returned %v after a clean stop", err)
	}
	if took := time.Since(stopped); took < drain {
		t.Errorf("the server stopped after %s, before its %s drain was over", took, drain)
	}
	// It no longer listens.
	if _, _, err := get(t, r.url+"/work"); err == nil {
		t.Error("a request succeeded after the server stopped")
	}
}

func TestRequestInFlightCompletes(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		io.WriteString(w, "finished")
	})
	// No drain: the server goes straight to shutting down, with the request open.
	r := start(t, mux, 0, 10*time.Second)

	type result struct {
		status int
		body   string
		err    error
	}
	got := make(chan result, 1)
	go func() {
		resp, body, err := get(t, r.url+"/slow")
		if err != nil {
			got <- result{err: err}
			return
		}
		got <- result{status: resp.StatusCode, body: body}
	}()
	<-entered
	r.stop()

	// The server waits for the request instead of returning.
	select {
	case err := <-r.done:
		t.Fatalf("the server stopped with a request in flight: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	// It has stopped listening, though: shutdown has begun.
	if conn, err := net.DialTimeout("tcp", strings.TrimPrefix(r.url, "http://"), time.Second); err == nil {
		conn.Close()
		t.Error("the server still accepts connections while it shuts down")
	}

	close(release)
	res := <-got
	if res.err != nil || res.status != http.StatusOK || res.body != "finished" {
		t.Errorf("the request in flight: status %d, body %q, err %v", res.status, res.body, res.err)
	}
	if err := r.wait(t, 5*time.Second); err != nil {
		t.Errorf("Serve returned %v after the request finished", err)
	}
}

func TestShutdownIsBounded(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	mux := http.NewServeMux()
	mux.HandleFunc("/stuck", func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	})
	r := start(t, mux, 0, 100*time.Millisecond)

	failed := make(chan error, 1)
	go func() {
		_, _, err := get(t, r.url+"/stuck")
		failed <- err
	}()
	<-entered
	r.stop()

	err := r.wait(t, 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "shutdown after 100ms") {
		t.Fatalf("Serve returned %v, want an error naming the shutdown timeout", err)
	}
	// The request that outlasted the timeout is cut off, not left hanging.
	select {
	case err := <-failed:
		if err == nil {
			t.Error("the stuck request succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Error("the stuck request was not cut off")
	}
}

func TestServeReportsAListenerThatFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ln.Close() // accepting on it fails at once
	err = New(Config{Handler: app()}).Serve(context.Background(), ln)
	if err == nil || !strings.Contains(err.Error(), "serve:") {
		t.Fatalf("Serve on a closed listener returned %v", err)
	}
}

func TestServeReportsAListenerThatFailsDuringTheDrain(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv := New(Config{Handler: app(), Drain: time.Minute, ShutdownTimeout: time.Second})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()

	cancel()
	for !srv.Draining() {
		time.Sleep(time.Millisecond)
	}
	ln.Close()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "serve:") {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return when its listener failed during the drain")
	}
}

func TestListenAndServe(t *testing.T) {
	// Find a free port, then let the server listen on it itself.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := probe.Addr().String()

	t.Run("an address in use is an error", func(t *testing.T) {
		err := New(Config{Addr: addr, Handler: app()}).ListenAndServe(context.Background())
		if err == nil || !strings.Contains(err.Error(), "listen on "+addr) {
			t.Fatalf("ListenAndServe on a taken address returned %v", err)
		}
	})
	probe.Close()

	t.Run("serves, then stops when the context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srv := New(Config{Addr: addr, Handler: app(), ShutdownTimeout: time.Second})
		done := make(chan error, 1)
		go func() { done <- srv.ListenAndServe(ctx) }()

		deadline := time.Now().Add(5 * time.Second)
		for {
			if resp, _, err := get(t, "http://"+addr+"/work"); err == nil && resp.StatusCode == http.StatusOK {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the server did not start serving")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("ListenAndServe returned %v after a clean stop", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("ListenAndServe did not return")
		}
	})
}

func TestConfigFromEnv(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}

	t.Run("defaults", func(t *testing.T) {
		cfg, err := ConfigFromEnv(env(nil))
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.Addr != ":18881" || cfg.Drain != DefaultDrain || cfg.ShutdownTimeout != DefaultShutdownTimeout {
			t.Errorf("defaults = %+v", cfg)
		}
	})

	t.Run("values from the environment", func(t *testing.T) {
		cfg, err := ConfigFromEnv(env(map[string]string{
			"PORT": "8080", "SHUTDOWN_DRAIN": "5s", "SHUTDOWN_TIMEOUT": "0",
		}))
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.Addr != ":8080" || cfg.Drain != 5*time.Second || cfg.ShutdownTimeout != 0 {
			t.Errorf("config = %+v", cfg)
		}
	})

	for _, tc := range []struct{ name, value string }{
		{"SHUTDOWN_DRAIN", "5"},
		{"SHUTDOWN_DRAIN", "-1s"},
		{"SHUTDOWN_TIMEOUT", "soon"},
	} {
		t.Run("refuses "+tc.name+"="+tc.value, func(t *testing.T) {
			_, err := ConfigFromEnv(env(map[string]string{tc.name: tc.value}))
			if err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Errorf("error = %v, want one naming %s", err, tc.name)
			}
		})
	}
}

func TestLimitMemory(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(before)
	env := func(limit, goLimit string) func(string) string {
		return func(name string) string { return map[string]string{EnvMemoryLimit: limit, "GOMEMLIMIT": goLimit}[name] }
	}
	for _, tc := range []struct {
		limit, goLimit string
		want           int64
	}{
		{"", "", before},
		{"268435456", "100MiB", before},
		{"268435456", "", 192 << 20},
	} {
		if err := LimitMemory(env(tc.limit, tc.goLimit)); err != nil || debug.SetMemoryLimit(-1) != tc.want {
			t.Errorf("limit %q, GOMEMLIMIT %q: %d, %v; want %d", tc.limit, tc.goLimit, debug.SetMemoryLimit(-1), err, tc.want)
		}
	}
	for _, bad := range []string{"256Mi", "0", "-1"} {
		if err := LimitMemory(env(bad, "")); err == nil || !strings.Contains(err.Error(), EnvMemoryLimit) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

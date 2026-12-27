// Package server runs the HTTP server and takes it down without dropping
// requests.
//
// A process that is told to stop is not taken out of rotation at the same
// instant. In Kubernetes the pod is removed from its Service's endpoints and
// sent SIGTERM at the same time, and every node and the ingress controller
// act on the removal a moment later; until they have, they still send new
// connections to the pod. A server that stops listening at once refuses them.
//
// So stopping has three steps:
//
//  1. Drain. The server keeps serving as before, except that the readiness
//     path answers 503 and every response asks the client to close its
//     connection, so that kept-alive connections move to another instance.
//  2. Shut down. The server stops listening and waits for the requests in
//     flight, for a bounded time.
//  3. Whatever is still open after that is closed.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

const (
	// DefaultDrain is the drain period when SHUTDOWN_DRAIN is not set: none,
	// which suits a server run by hand. The Helm chart sets a period, because
	// a Service needs one.
	DefaultDrain = 0 * time.Second

	// DefaultShutdownTimeout is how long requests in flight get to finish
	// once the server has stopped listening, when SHUTDOWN_TIMEOUT is not set.
	DefaultShutdownTimeout = 10 * time.Second

	// ReadyPath is the readiness path that fails while the server drains.
	ReadyPath = "/ready"
)

// Config says what to serve and how to stop.
type Config struct {
	// Addr is the address to listen on, such as ":18881".
	Addr string
	// Handler serves the requests. While the server drains, GET ReadyPath is
	// answered here and does not reach it.
	Handler http.Handler
	// Drain is how long the server keeps serving after it is told to stop.
	Drain time.Duration
	// ShutdownTimeout bounds the wait for requests in flight after the drain.
	ShutdownTimeout time.Duration
}

// Server is an HTTP server that drains before it shuts down.
type Server struct {
	cfg      Config
	http     *http.Server
	draining atomic.Bool
}

// New returns a server for cfg. It does not listen yet.
func New(cfg Config) *Server {
	s := &Server{cfg: cfg}
	s.http = &http.Server{
		Addr:         cfg.Addr,
		Handler:      s.handler(cfg.Handler),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	return s
}

// Draining reports whether the server has been told to stop.
func (s *Server) Draining() bool { return s.draining.Load() }

// handler wraps next with the two things that change while the server drains.
func (s *Server) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.draining.Load() {
			next.ServeHTTP(w, r)
			return
		}
		// net/http closes the connection after a response that carries this
		// header, so a client that keeps connections alive opens its next one
		// through the load balancer, which no longer lists this instance.
		w.Header().Set("Connection", "close")
		if r.URL.Path == ReadyPath && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			if r.Method == http.MethodGet {
				fmt.Fprintln(w, `{"status":"not_ready","reason":"shutting down"}`)
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ListenAndServe listens on the configured address and serves until ctx is
// cancelled, then stops as Serve describes.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.cfg.Addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve serves on ln until ctx is cancelled, then drains for the configured
// period, stops listening and waits for requests in flight. It returns nil
// after a clean stop, and an error if serving failed or if requests were
// still running when the shutdown timeout passed (they are cut off).
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	// The one goroutine here is the accept loop itself.
	serveErr := make(chan error, 1)
	go func() { serveErr <- s.http.Serve(ln) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.draining.Store(true)
	slog.Info("stop requested: failing readiness and draining", "drain", s.cfg.Drain.String())
	if s.cfg.Drain > 0 {
		drain := time.NewTimer(s.cfg.Drain)
		defer drain.Stop()
		select {
		case err := <-serveErr:
			return fmt.Errorf("serve: %w", err)
		case <-drain.C:
		}
	}

	slog.Info("shutting down server", "timeout", s.cfg.ShutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	if err := s.http.Shutdown(shutdownCtx); err != nil {
		// Requests outlasted the timeout. Close their connections so the
		// process can exit.
		closeErr := s.http.Close()
		return errors.Join(fmt.Errorf("shutdown after %s: %w", s.cfg.ShutdownTimeout, err), closeErr)
	}
	slog.Info("server stopped")
	return nil
}

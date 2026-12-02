package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// ErrStopping is the cause of a request's context that the shutdown cancelled.
var ErrStopping = errors.New("the service is stopping")

// drainReserve is the part of the stop timeout the HTTP server leaves for the stop hooks that run
// after it (the background jobs give their claimed work back, the database closes, telemetry
// flushes): a quarter of the timeout, at most 15 s.
func drainReserve(timeout time.Duration) time.Duration { return min(timeout/4, 15*time.Second) }

// cancelGrace is how long cancelled requests get to answer before their connections are closed:
// half the reserve, at most 5 s.
func cancelGrace(reserve time.Duration) time.Duration { return min(reserve/2, 5*time.Second) }

// httpServer is the API's listener. It replaces the base's hosting.StartHTTPServer, which stops
// with http.Server.Shutdown alone: a request still running at the stop deadline (an AI call can
// take minutes) was never cancelled, and fx then skipped every later stop hook, so the background
// jobs never gave their claimed work back.
type httpServer struct {
	server  *http.Server
	cancel  context.CancelCauseFunc
	logger  *zap.Logger
	reserve time.Duration
}

func newHTTPServer(handler http.Handler, logger *zap.Logger, port int, stopTimeout time.Duration) *httpServer {
	base, cancel := context.WithCancelCause(context.Background())
	return &httpServer{
		server: &http.Server{
			Addr:              fmt.Sprintf(":%d", port),
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			// Every request's context derives from base, so the stop can cancel what still runs.
			BaseContext: func(net.Listener) context.Context { return base },
		},
		cancel:  cancel,
		logger:  logger,
		reserve: drainReserve(stopTimeout),
	}
}

// StartHTTPServer runs the API on http.port with the app (main adds it; tests use the handler)
// and stops it within shutdown.timeout (main sets it as fx's stop timeout): see stop.
func StartHTTPServer(lc fx.Lifecycle, shutdowner fx.Shutdowner, handler http.Handler, logger *zap.Logger, cfg config.Config) {
	s := newHTTPServer(handler, logger, cfg.HTTP.Port, cfg.Shutdown.Timeout)
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Bind synchronously so a busy port fails startup instead of exiting later.
			listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.server.Addr)
			if err != nil {
				return fmt.Errorf("listen on %s: %w", s.server.Addr, err)
			}
			s.serve(listener, func() { _ = shutdowner.Shutdown(fx.ExitCode(1)) })
			return nil
		},
		OnStop: s.stop,
	})
}

func (s *httpServer) serve(listener net.Listener, failed func()) {
	s.logger.Info("HTTP server listening", zap.String("addr", listener.Addr().String()))
	go func() {
		if err := s.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("HTTP server failed", zap.Error(err))
			failed()
		}
	}()
}

// stop stops taking connections and lets the requests in flight finish until the reserve before
// ctx's deadline. Then it cancels the contexts of those still running (an AI call returns at
// once and the handler answers with its error), gives them cancelGrace to answer, and closes
// what is left, so the hooks after it still have the reserve.
func (s *httpServer) stop(ctx context.Context) error {
	s.logger.Info("HTTP server stopping")
	defer s.cancel(ErrStopping)
	drain := ctx
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		drain, cancel = context.WithDeadline(ctx, deadline.Add(-s.reserve))
		defer cancel()
	}
	if err := s.server.Shutdown(drain); err == nil {
		return nil
	}
	s.logger.Warn("HTTP requests still running at the end of the drain: cancelling them", zap.Duration("grace", cancelGrace(s.reserve)))
	s.cancel(ErrStopping)
	grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelGrace(s.reserve))
	defer cancel()
	if err := s.server.Shutdown(grace); err != nil {
		s.logger.Warn("HTTP requests did not end after being cancelled: closing their connections")
		return s.server.Close()
	}
	return nil
}

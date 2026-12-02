package hosting

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

func StartHTTPServer(lc fx.Lifecycle, shutdowner fx.Shutdowner, handler http.Handler, logger *zap.Logger, config *configuration.Config) {
	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", config.Manifest.MetaData.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Bind synchronously so a busy port fails startup instead of exiting later.
			listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", server.Addr)
			if err != nil {
				return fmt.Errorf("listen on %s: %w", server.Addr, err)
			}
			logger.Info("HTTP server listening", zap.String("addr", server.Addr))

			go func() {
				if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Error("HTTP server failed", zap.Error(err))
					_ = shutdowner.Shutdown(fx.ExitCode(1))
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			logger.Info("HTTP server stopping")
			return server.Shutdown(ctx)
		},
	})
}

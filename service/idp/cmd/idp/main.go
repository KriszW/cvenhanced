// Binary idp runs the lightweight OpenID Connect 1.0 Identity Provider for CVEnhanced.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/config"
	"github.com/KriszW/cvenhanced/service/idp/internal/oidc"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/KriszW/cvenhanced/service/idp/internal/web"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("idp exited with error", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.LookupEnv, os.ReadFile)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, closeStore, err := store.MigrateAndOpen(ctx, cfg.DatabaseURL())
	if err != nil {
		return err
	}
	defer closeStore()

	now := time.Now().UTC()
	if _, err := st.EnsureSigningKey(ctx, now); err != nil {
		return fmt.Errorf("ensure signing key: %w", err)
	}
	if err := st.UpsertClient(ctx, store.Client{
		ClientID:               cfg.ClientID,
		ClientSecretHash:       store.HashToken(cfg.ClientSecret),
		RedirectURIs:           cfg.RedirectURIs,
		PostLogoutRedirectURIs: cfg.PostLogoutRedirectURIs,
	}, now); err != nil {
		return fmt.Errorf("register client: %w", err)
	}

	oidcSvc := oidc.New(cfg, st, nil)
	handler := web.New(cfg, st, oidcSvc, logger, nil)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("idp listening", "port", cfg.Port, "base_path", cfg.BasePath, "issuer", cfg.IssuerURL, "version", version, "commit", commit)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("idp shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func runHealthcheck() int {
	port := config.DefaultPort
	if raw := strings.TrimSpace(os.Getenv("IDP_PORT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 65535 {
			port = n
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	target := fmt.Sprintf("http://127.0.0.1:%d/readyz", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) // #nosec G704 -- loopback probe on validated port
	if err != nil {
		return 1
	}
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req) // #nosec G704 -- loopback healthcheck probe
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// Command server runs the cvenhanced backend.
//
//	server              start the service (SERVICE_ENV selects config/config.<env>.yml)
//	server healthcheck  exit 0 when the running service is ready (/readyz), for the container's
//	                    HEALTHCHECK (the image has no shell or curl)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/app"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/KriszW/cvenhanced/service/backend/internal/system"
	"go.uber.org/fx"
)

// Set at build time: -ldflags "-X main.version=… -X main.commit=…".
var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if len(os.Args) > 1 && os.Args[1] == "reextract" {
		if err := reextract(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "cvenhanced reextract:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "cvenhanced:", err)
		os.Exit(1)
	}
}

func reextract(args []string) error {
	telemetry.SetMetricPrefix(config.ServiceName)
	fs := flag.NewFlagSet("reextract", flag.ContinueOnError)
	since := fs.Duration("since", 0, "only listings posted within this duration (e.g. 72h); 0: all")
	batch := fs.Int("batch", 0, "listings per transaction (0: the default, 200)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *since < 0 || *batch < 0 {
		return errors.New("--since and --batch must not be negative")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	source, err := config.LoadSecrets(context.Background(), &cfg, os.LookupEnv)
	if err != nil {
		return fmt.Errorf("secrets (provider %q): %w", source.Provider, err)
	}
	return app.Reextract(context.Background(), cfg, system.Build{Version: version, Commit: commit}, *since, *batch)
}

func run() error {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	source, err := config.LoadSecrets(context.Background(), &cfg, os.LookupEnv)
	if err != nil {
		return fmt.Errorf("secrets (provider %q): %w", source.Provider, err)
	}
	options, err := app.Options(app.Settings{
		Config:       cfg,
		Build:        system.Build{Version: version, Commit: commit},
		SecretSource: source,
	})
	if err != nil {
		return err
	}
	// The stop timeout bounds the whole shutdown (fx's default is 15 s, shorter than an AI call):
	// app.StartHTTPServer lets requests finish within it and leaves time for the jobs to stop.
	fx.New(options, fx.StopTimeout(cfg.Shutdown.Timeout), fx.Invoke(app.StartHTTPServer)).Run()
	return nil
}

// healthcheck asks the running service whether it is ready.
func healthcheck() int {
	port := 8080
	if cfg, err := config.Load(); err == nil {
		port = cfg.HTTP.Port
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/readyz", port), nil)
	if err != nil {
		return 1
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

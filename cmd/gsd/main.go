// Command gsd runs the go-gsd server.
//
// Usage: gsd [serve|migrate|seed]   (default: serve)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/config"
	"github.com/g8rswimmer/go-gsd/internal/httpapi"
	"github.com/g8rswimmer/go-gsd/internal/store"
	"github.com/g8rswimmer/go-gsd/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	switch cmd {
	case "serve":
		return serve(ctx, cfg, logger, st)
	case "migrate":
		return st.Migrate(ctx)
	case "seed":
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		id, err := st.EnsureOrg(ctx, cfg.DefaultOrg, cfg.DefaultOrg)
		if err != nil {
			return err
		}
		logger.Info("seeded", "org", cfg.DefaultOrg, "org_id", id)
		return nil
	default:
		return fmt.Errorf("unknown command %q (want serve, migrate, or seed)", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger, st *store.Store) error {
	if cfg.AutoMigrate {
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		logger.Info("migrations applied")
	}

	static, err := web.Dist()
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.New(logger, st, version, static),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.Addr, "version", version)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

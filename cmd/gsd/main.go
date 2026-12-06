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

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/config"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/httpapi"
	"github.com/g8rswimmer/go-gsd/internal/seed"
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
	if cmd != "serve" && cmd != "migrate" && cmd != "seed" {
		return fmt.Errorf("unknown command %q (want serve, migrate, or seed)", cmd)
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
	case "migrate":
		return st.Migrate(ctx)
	case "seed":
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		orgID, err := st.EnsureOrg(ctx, cfg.DefaultOrg, cfg.DefaultOrg)
		if err != nil {
			return err
		}
		return seed.Run(ctx, st, orgID, logger)
	default:
		return serve(ctx, cfg, logger, st)
	}
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger, st *store.Store) error {
	if cfg.AutoMigrate {
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		logger.Info("migrations applied")
	}

	orgID, err := st.EnsureOrg(ctx, cfg.DefaultOrg, cfg.DefaultOrg)
	if err != nil {
		return err
	}
	if cfg.AdminEmail != "" {
		if err := bootstrapAdmin(ctx, st, orgID, cfg, logger); err != nil {
			return err
		}
	}

	static, err := web.Dist()
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.New(httpapi.Deps{
			Logger:       logger,
			Ping:         st,
			Store:        st,
			OrgID:        orgID,
			Version:      version,
			Static:       static,
			CookieSecure: cfg.CookieSecure,
		}),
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

// bootstrapAdmin creates the configured org admin if that email has no account yet.
func bootstrapAdmin(ctx context.Context, st *store.Store, orgID int64, cfg config.Config, logger *slog.Logger) error {
	email := domain.NormalizeEmail(cfg.AdminEmail)
	if !domain.ValidEmail(email) {
		return fmt.Errorf("GSD_ADMIN_EMAIL %q is not a valid email", cfg.AdminEmail)
	}
	if _, err := st.UserByEmail(ctx, orgID, email); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := auth.ValidatePassword(cfg.AdminPassword, domain.MinPasswordLn); err != nil {
		return fmt.Errorf("GSD_ADMIN_PASSWORD: %w", err)
	}
	hash, err := auth.HashPassword(cfg.AdminPassword)
	if err != nil {
		return err
	}
	if _, err := st.CreateUser(ctx, orgID, email, "Administrator", hash, domain.RoleAdmin); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}
	logger.Info("bootstrap admin created", "email", email)
	return nil
}

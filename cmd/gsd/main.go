// Command gsd runs the go-gsd server.
//
// Usage: gsd [serve|migrate|seed]   (default: serve)
//
//	gsd replay  send a recorded GitHub webhook to a server, to try the integration
//	gsd receive run a small receiver that shows outbound webhooks arriving
//	gsd seed-load [--tickets N]  fill a LOAD project with N tickets and a year of history, for performance tests
//	gsd healthcheck  exit 0 if a server on this machine answers /healthz (the container's HEALTHCHECK)
//	gsd bench   measure a running server's response times under load (see docs/operator-guide.md)
//	gsd bench-live   measure how fast grooming changes reach people's live streams
//	gsd passwd  reset a person's password from the server (GSD_PASSWD_EMAIL, GSD_NEW_PASSWORD)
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
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/seed"
	"github.com/g8rswimmer/go-gsd/internal/store"
	"github.com/g8rswimmer/go-gsd/internal/worker"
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
	switch cmd {
	case "replay": // these two need no database or configuration
		return runReplay(args[1:])
	case "receive":
		return runReceive(args[1:])
	case "bench":
		return runBench(args[1:])
	case "bench-live":
		return runBenchLive(args[1:])
	case "healthcheck":
		return runHealthcheck(args[1:])
	case "serve", "migrate", "seed", "seed-load", "passwd":
	default:
		return fmt.Errorf("unknown command %q (want serve, migrate, seed, seed-load, passwd, bench, bench-live, healthcheck, replay, or receive)", cmd)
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
	case "passwd":
		return resetPassword(ctx, st, cfg, logger)
	case "seed-load":
		return seedLoad(ctx, st, cfg, args[1:], logger)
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
	box, err := secrets.New(cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("GSD_SECRET_KEY: %w", err)
	}
	if cfg.GitHubWebhookSecret == "" {
		logger.Info("GitHub webhook is off: set GSD_GITHUB_WEBHOOK_SECRET to turn it on")
	}
	if box == nil {
		logger.Info("outbound webhooks cannot be created: set GSD_SECRET_KEY (openssl rand -base64 32)")
	}
	if !cfg.DisableWorker {
		w := &worker.Worker{
			Store: st, OrgID: orgID, Logger: logger, Secrets: box, AllowPrivate: cfg.WebhookAllowPrivate,
			ReminderEvery: cfg.ReminderInterval, EscalateAfterDays: cfg.EscalateAfterDays,
		}
		go func() {
			if err := w.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("worker stopped", "err", err)
			}
		}()
	}

	// Live streams (SSE) never finish by themselves, so shutdown ends them first.
	streamsDone := make(chan struct{})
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

			GitHubSecret:      cfg.GitHubWebhookSecret,
			Secrets:           box,
			EscalateAfterDays: cfg.EscalateAfterDays,

			Limits:       httpapi.Limits{Enabled: cfg.RateLimit, TrustProxy: cfg.TrustProxy, APIPerMinute: cfg.APIRatePerMinute},
			MetricsToken: cfg.MetricsToken,

			ReportCacheTTL: cfg.ReportCacheTTL,
			StreamsDone:    streamsDone,
		}),
		// Slow clients cannot hold connections open indefinitely. The write timeout
		// leaves room for the largest reports on a loaded server.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
	}
	if !cfg.CookieSecure {
		logger.Warn("GSD_COOKIE_SECURE is off: session cookies are sent over plain HTTP. Set it when serving over HTTPS")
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
		close(streamsDone)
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

// resetPassword is the way back in when every administrator is locked out: run by
// someone with access to the server, it sets the password, ends the person's
// sessions, and re-enables the account. The email and the new password come from
// the environment so neither lands in a process list or shell history.
func resetPassword(ctx context.Context, st *store.Store, cfg config.Config, logger *slog.Logger) error {
	email := domain.NormalizeEmail(os.Getenv("GSD_PASSWD_EMAIL"))
	if email == "" {
		return errors.New("set GSD_PASSWD_EMAIL to the account's email and GSD_NEW_PASSWORD to the new password")
	}
	password := os.Getenv("GSD_NEW_PASSWORD")
	if err := auth.ValidatePassword(password, domain.MinPasswordLn); err != nil {
		return fmt.Errorf("GSD_NEW_PASSWORD: %w", err)
	}
	orgID, err := st.EnsureOrg(ctx, cfg.DefaultOrg, cfg.DefaultOrg)
	if err != nil {
		return err
	}
	u, err := st.UserByEmail(ctx, orgID, email)
	if err != nil {
		return fmt.Errorf("no account for %q: %w", email, err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if err := st.SetPassword(ctx, orgID, u.ID, hash, nil); err != nil {
		return err
	}
	if _, err := st.SetDisabled(ctx, orgID, u.ID, false); err != nil {
		return err
	}
	logger.Info("password reset", "email", email)
	return nil
}

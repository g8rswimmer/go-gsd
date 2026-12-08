package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"log/slog"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/config"
	"github.com/g8rswimmer/go-gsd/internal/replay"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// LoadPassword is the password of every load-test account.
const LoadPassword = "load-password"

// seedLoad fills the LOAD project for performance testing.
func seedLoad(ctx context.Context, st *store.Store, cfg config.Config, args []string, logger *slog.Logger) error {
	fs := flag.NewFlagSet("seed-load", flag.ContinueOnError)
	tickets := fs.Int("tickets", 50000, "how many tickets to create")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	orgID, err := st.EnsureOrg(ctx, cfg.DefaultOrg, cfg.DefaultOrg)
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(LoadPassword)
	if err != nil {
		return err
	}
	start := time.Now()
	res, err := st.SeedLoad(ctx, orgID, *tickets, hash)
	if err != nil {
		return err
	}
	logger.Info("load data created", "project", res.Project, "tickets", res.Tickets, "events", res.Events,
		"users", res.Users, "took", time.Since(start).Round(time.Millisecond).String())
	fmt.Printf("Created project %s: %d tickets, %d events, %d users in %s.\nSign in as %s or %s with password %s.\n",
		res.Project, res.Tickets, res.Events, res.Users, time.Since(start).Round(time.Millisecond),
		store.LoadEmail(0), store.LoadEmail(1), LoadPassword)
	return nil
}

// runReplay sends a recorded GitHub webhook to a running server.
func runReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	url := fs.String("url", envOr("GSD_URL", "http://localhost:8080"), "the server's address")
	secret := fs.String("secret", os.Getenv("GSD_GITHUB_WEBHOOK_SECRET"), "the webhook secret (default: $GSD_GITHUB_WEBHOOK_SECRET)")
	event := fs.String("event", "", "what to send: "+strings.Join(replay.Names(), ", "))
	key := fs.String("key", "", "the ticket the pull request or commit names, such as GSD-42")
	repo := fs.String("repo", "acme/app", "the repository, owner/name")
	number := fs.Int("pr", 42, "the pull request number")
	branch := fs.String("branch", "", "the branch (default: feature/<key>-change)")
	title := fs.String("title", "", "the pull request title (default: \"<key>: change\")")
	commit := fs.String("commit", "", "the commit message for a push")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *event == "" {
		return fmt.Errorf("choose an event with --event: %s", strings.Join(replay.Names(), ", "))
	}
	if *secret == "" {
		return errors.New("give the webhook secret with --secret or GSD_GITHUB_WEBHOOK_SECRET")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	status, body, err := replay.Send(ctx, *url, *secret, replay.Options{
		Event: *event, Key: strings.ToUpper(*key), Repo: *repo, Number: *number, Branch: *branch, Title: *title, Commit: *commit,
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s %s -> HTTP %d\n%s\n", *event, strings.TrimRight(*url, "/"), status, strings.TrimSpace(body))
	if status >= 300 {
		return fmt.Errorf("the server answered %d", status)
	}
	return nil
}

// runReceive runs a receiver that prints each outbound webhook it gets.
func runReceive(args []string) error {
	fs := flag.NewFlagSet("receive", flag.ContinueOnError)
	addr := fs.String("addr", ":9000", "where to listen")
	secret := fs.String("secret", "", "the webhook's signing secret, to check signatures")
	if err := fs.Parse(args); err != nil {
		return err
	}
	srv := replay.Receiver(*addr, *secret, os.Stdout)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Printf("listening on %s for webhooks; Ctrl-C to stop\n", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// runHealthcheck asks a server on this machine whether it is up. A distroless
// container has no curl, so the image's HEALTHCHECK runs this.
func runHealthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	addr := fs.String("addr", envOr("GSD_ADDR", ":8080"), "the address the server listens on")
	if err := fs.Parse(args); err != nil {
		return err
	}
	host := *addr
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz answered %d", resp.StatusCode)
	}
	return nil
}

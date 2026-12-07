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

	"github.com/g8rswimmer/go-gsd/internal/replay"
)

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

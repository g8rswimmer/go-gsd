// Package worker runs go-gsd's background work in the server process: fanning
// ticket events out to webhooks, delivering them with retry, and sending
// reminders. Jobs live in Postgres and are claimed with FOR UPDATE SKIP LOCKED,
// so more than one server can run workers without doing anything twice.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/integration"
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// DefaultBackoff is how long a failed delivery waits before each retry.
var DefaultBackoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, time.Hour, 6 * time.Hour}

const (
	fanOutBatch    = 200
	retention      = 14 * 24 * time.Hour
	responseExcerp = 300
)

// Worker does the background work.
type Worker struct {
	Store   *store.Store
	OrgID   int64
	Logger  *slog.Logger
	Secrets *secrets.Box
	Client  *http.Client // defaults to NewClient(AllowPrivate)

	AllowPrivate      bool
	Backoff           []time.Duration // defaults to DefaultBackoff
	PollEvery         time.Duration   // defaults to a second
	ReminderEvery     time.Duration   // defaults to an hour
	EscalateAfterDays int             // defaults to 3
	Now               func() time.Time
}

func (w *Worker) defaults() {
	if w.Client == nil {
		w.Client = NewClient(w.AllowPrivate)
	}
	if len(w.Backoff) == 0 {
		w.Backoff = DefaultBackoff
	}
	if w.PollEvery <= 0 {
		w.PollEvery = time.Second
	}
	if w.ReminderEvery <= 0 {
		w.ReminderEvery = time.Hour
	}
	if w.EscalateAfterDays <= 0 {
		w.EscalateAfterDays = 3
	}
	if w.Now == nil {
		w.Now = time.Now
	}
	if w.Logger == nil {
		w.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
}

// Run works until ctx is cancelled: it fans out events and runs due jobs
// continuously, and sends reminders and tidies old records on a timer.
func (w *Worker) Run(ctx context.Context) error {
	w.defaults()
	w.Logger.Info("worker started")
	nextReminders := time.Time{} // run once at startup
	nextPrune := time.Time{}
	for ctx.Err() == nil {
		did, err := w.Step(ctx)
		if err != nil && ctx.Err() == nil {
			w.Logger.Error("worker step", "err", err)
		}
		if now := w.Now(); !now.Before(nextReminders) {
			nextReminders = now.Add(w.ReminderEvery)
			if res, err := w.Store.RunReminders(ctx, w.OrgID, now, w.EscalateAfterDays); err != nil {
				w.Logger.Error("reminders", "err", err)
			} else if res.Reminders+res.Escalations > 0 {
				w.Logger.Info("reminders sent", "reminders", res.Reminders, "tickets", res.Tickets, "escalations", res.Escalations)
			}
		}
		if now := w.Now(); !now.Before(nextPrune) {
			nextPrune = now.Add(24 * time.Hour)
			if _, err := w.Store.PruneDeliveries(ctx, now.Add(-retention)); err != nil {
				w.Logger.Error("prune", "err", err)
			}
		}
		if did == 0 || err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(w.PollEvery):
			}
		}
	}
	return ctx.Err()
}

// Step does one pass: fan out new events, then run every job that is due. It
// returns how many events and jobs it handled. Tests call it directly.
func (w *Worker) Step(ctx context.Context) (int, error) {
	w.defaults()
	did := 0
	for {
		n, err := w.Store.FanOutEvents(ctx, fanOutBatch)
		if err != nil {
			return did, err
		}
		did += n
		if n < fanOutBatch {
			break
		}
	}
	for ctx.Err() == nil {
		job, err := w.Store.ClaimJob(ctx)
		if err != nil {
			return did, err
		}
		if job == nil {
			break
		}
		did++
		w.run(ctx, job)
	}
	return did, ctx.Err()
}

func (w *Worker) run(ctx context.Context, j *store.Job) {
	switch j.Kind {
	case store.JobWebhook:
		w.deliver(ctx, j)
	default:
		w.Logger.Error("unknown job kind", "kind", j.Kind, "id", j.ID)
		_, _ = w.Store.RetryJob(ctx, j.ID, "unknown job kind "+j.Kind, 0)
	}
}

// backoffFor is the wait after a failed attempt (attempt counts from 1).
func (w *Worker) backoffFor(attempt int) time.Duration {
	i := attempt - 1
	if i >= len(w.Backoff) {
		i = len(w.Backoff) - 1
	}
	if i < 0 {
		i = 0
	}
	return w.Backoff[i]
}

func (w *Worker) deliver(ctx context.Context, j *store.Job) {
	var p struct {
		DeliveryID int64 `json:"delivery_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		_, _ = w.Store.RetryJob(ctx, j.ID, "bad payload", 0)
		return
	}
	t, err := w.Store.DeliveryTarget(ctx, p.DeliveryID)
	if errors.Is(err, store.ErrNotFound) {
		_ = w.Store.FinishJob(ctx, j.ID) // the endpoint was deleted
		return
	}
	if err != nil {
		w.fail(ctx, j, p.DeliveryID, nil, err.Error())
		return
	}
	if !t.Active {
		_ = w.Store.RecordDelivery(ctx, t.ID, nil, "the endpoint is switched off", false, true)
		_ = w.Store.FinishJob(ctx, j.ID)
		return
	}
	secret, err := w.Secrets.Open(t.SecretEnc)
	if err != nil {
		w.fail(ctx, j, t.ID, nil, err.Error())
		return
	}
	if _, err := url.Parse(t.URL); err != nil {
		w.fail(ctx, j, t.ID, nil, "bad URL")
		return
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(t.Payload))
	if err != nil {
		w.fail(ctx, j, t.ID, nil, err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "go-gsd-webhook")
	req.Header.Set("X-GSD-Event", t.Event)
	req.Header.Set("X-GSD-Delivery", strconv.FormatInt(t.ID, 10))
	req.Header.Set("X-GSD-Timestamp", strconv.FormatInt(w.Now().Unix(), 10))
	req.Header.Set("X-GSD-Signature", integration.Sign(secret, t.Payload))

	resp, err := w.Client.Do(req)
	if err != nil {
		w.fail(ctx, j, t.ID, nil, err.Error())
		return
	}
	defer func() { _ = resp.Body.Close() }()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, responseExcerp))
	code := resp.StatusCode
	if code >= 200 && code < 300 {
		_ = w.Store.RecordDelivery(ctx, t.ID, &code, "", true, false)
		_ = w.Store.FinishJob(ctx, j.ID)
		return
	}
	cause := fmt.Sprintf("the endpoint answered %d", code)
	if s := string(bytes.TrimSpace(snippet)); s != "" {
		cause += ": " + s
	}
	w.fail(ctx, j, t.ID, &code, cause)
}

// fail records a failed attempt and schedules the next, or gives up.
func (w *Worker) fail(ctx context.Context, j *store.Job, deliveryID int64, code *int, cause string) {
	final, err := w.Store.RetryJob(ctx, j.ID, cause, w.backoffFor(j.Attempts))
	if err != nil {
		w.Logger.Error("retry job", "id", j.ID, "err", err)
	}
	if err := w.Store.RecordDelivery(ctx, deliveryID, code, cause, false, final); err != nil {
		w.Logger.Error("record delivery", "id", deliveryID, "err", err)
	}
	w.Logger.Warn("webhook delivery failed", "delivery", deliveryID, "attempt", j.Attempts, "final", final, "cause", cause)
}

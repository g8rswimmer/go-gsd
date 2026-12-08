package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// staleAfter is how long a claimed job may run before another worker may take
// it over (its worker probably died).
const staleAfter = 5 * time.Minute

// Job is a unit of background work.
type Job struct {
	ID          int64
	Kind        string
	Payload     json.RawMessage
	Attempts    int // including this one
	MaxAttempts int
}

// enqueue schedules a job. A zero runAt means now, by the database's clock: jobs
// are claimed against that clock, and the server's may differ by a few
// milliseconds.
func enqueue(ctx context.Context, q querier, kind string, payload any, runAt time.Time, maxAttempts int) (int64, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	var at *time.Time
	if !runAt.IsZero() {
		at = &runAt
	}
	var id int64
	err = q.QueryRow(ctx, `
		INSERT INTO jobs (kind, payload, run_at, max_attempts) VALUES ($1, $2, COALESCE($3::timestamptz, now()), $4) RETURNING id`,
		kind, raw, at, maxAttempts).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", kind, err)
	}
	return id, nil
}

// EnqueueJob schedules work to run at or after runAt (zero: as soon as possible).
func (s *Store) EnqueueJob(ctx context.Context, kind string, payload any, runAt time.Time, maxAttempts int) (int64, error) {
	return enqueue(ctx, s.pool, kind, payload, runAt, maxAttempts)
}

// ClaimJob takes the next job that is due, or returns nil if there is none.
// Several workers can call it at once: each job goes to exactly one of them.
func (s *Store) ClaimJob(ctx context.Context) (*Job, error) {
	var j Job
	err := s.pool.QueryRow(ctx, `
		UPDATE jobs SET status = 'running', locked_at = now(), attempts = attempts + 1
		WHERE id = (
			SELECT id FROM jobs
			WHERE (status = 'pending' AND run_at <= now())
			   OR (status = 'running' AND locked_at < now() - make_interval(secs => $1))
			ORDER BY run_at, id
			FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, kind, payload, attempts, max_attempts`, staleAfter.Seconds()).
		Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts, &j.MaxAttempts)
	if err != nil {
		if notFound(err) == ErrNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("claim job: %w", err)
	}
	return &j, nil
}

// FinishJob marks a job done.
func (s *Store) FinishJob(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE jobs SET status = 'done', finished_at = now(), locked_at = NULL WHERE id = $1`, id)
	return err
}

// RetryJob records a failed attempt. The job runs again after the delay, unless
// it has used all its attempts, in which case it is failed for good and
// final is true.
func (s *Store) RetryJob(ctx context.Context, id int64, cause string, after time.Duration) (final bool, err error) {
	err = s.pool.QueryRow(ctx, `
		UPDATE jobs SET
		    last_error = $2, locked_at = NULL,
		    status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'pending' END,
		    run_at = now() + make_interval(secs => $3),
		    finished_at = CASE WHEN attempts >= max_attempts THEN now() END
		WHERE id = $1 RETURNING status = 'failed'`, id, cause, after.Seconds()).Scan(&final)
	return final, err
}

// JobCounts says how many jobs are in each state, for tests and diagnostics.
func (s *Store) JobCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT status, count(*) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

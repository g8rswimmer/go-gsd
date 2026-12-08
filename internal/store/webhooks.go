package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// JobWebhook is the kind of job that delivers one webhook.
const JobWebhook = "webhook.deliver"

// webhookJobAttempts is how many times a delivery is tried before it is failed.
const webhookJobAttempts = 6

const tailerLockKey = 727001

// CreateWebhook adds an endpoint to a project. The secret arrives already
// sealed. The endpoint only receives events from now on, never history.
func (s *Store) CreateWebhook(ctx context.Context, orgID, projectID, actorID int64, url string, events []string, sealedSecret []byte) (domain.WebhookEndpoint, error) {
	var e domain.WebhookEndpoint
	if events == nil {
		events = []string{}
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO webhook_endpoints (org_id, project_id, url, secret_enc, events, since_event_id, created_by)
		VALUES ($1, $2, $3, $4, $5, (SELECT COALESCE(max(id), 0) FROM ticket_events), $6)
		RETURNING id, url, events, active, created_at`,
		orgID, projectID, url, sealedSecret, events, actorID).Scan(&e.ID, &e.URL, &e.Events, &e.Active, &e.CreatedAt)
	if err != nil {
		return e, fmt.Errorf("create webhook: %w", err)
	}
	return e, nil
}

// ListWebhooks returns a project's endpoints, oldest first.
func (s *Store) ListWebhooks(ctx context.Context, projectID int64) ([]domain.WebhookEndpoint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, url, events, active, created_at FROM webhook_endpoints WHERE project_id = $1 ORDER BY id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	defer rows.Close()
	out := []domain.WebhookEndpoint{}
	for rows.Next() {
		var e domain.WebhookEndpoint
		if err := rows.Scan(&e.ID, &e.URL, &e.Events, &e.Active, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// WebhookProject returns the project an endpoint belongs to.
func (s *Store) WebhookProject(ctx context.Context, orgID, id int64) (int64, error) {
	var p int64
	err := s.pool.QueryRow(ctx, `SELECT project_id FROM webhook_endpoints WHERE id = $1 AND org_id = $2`, id, orgID).Scan(&p)
	return p, notFound(err)
}

// WebhookPatch changes an endpoint; nil fields are left alone.
type WebhookPatch struct {
	URL    *string
	Events *[]string
	Active *bool
}

// UpdateWebhook edits an endpoint.
func (s *Store) UpdateWebhook(ctx context.Context, orgID, id int64, p WebhookPatch) (domain.WebhookEndpoint, error) {
	var e domain.WebhookEndpoint
	err := s.pool.QueryRow(ctx, `
		UPDATE webhook_endpoints SET
		    url = COALESCE($3, url), events = COALESCE($4, events), active = COALESCE($5, active)
		WHERE id = $1 AND org_id = $2
		RETURNING id, url, events, active, created_at`, id, orgID, p.URL, p.Events, p.Active).
		Scan(&e.ID, &e.URL, &e.Events, &e.Active, &e.CreatedAt)
	return e, notFound(err)
}

// DeleteWebhook removes an endpoint and its delivery log.
func (s *Store) DeleteWebhook(ctx context.Context, orgID, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM webhook_endpoints WHERE id = $1 AND org_id = $2`, id, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDeliveries returns an endpoint's latest deliveries, newest first.
func (s *Store) ListDeliveries(ctx context.Context, endpointID int64, limit int) ([]domain.WebhookDelivery, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, event, status, attempts, response_code, COALESCE(error, ''), created_at, delivered_at
		FROM webhook_deliveries WHERE endpoint_id = $1 ORDER BY id DESC LIMIT $2`, endpointID, limit)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	defer rows.Close()
	out := []domain.WebhookDelivery{}
	for rows.Next() {
		var d domain.WebhookDelivery
		if err := rows.Scan(&d.ID, &d.Event, &d.Status, &d.Attempts, &d.ResponseCode, &d.Error, &d.CreatedAt, &d.DeliveredAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeliveryEndpoint returns the endpoint a delivery belongs to.
func (s *Store) DeliveryEndpoint(ctx context.Context, orgID, deliveryID int64) (endpointID, projectID int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT d.endpoint_id, e.project_id FROM webhook_deliveries d JOIN webhook_endpoints e ON e.id = d.endpoint_id
		WHERE d.id = $1 AND e.org_id = $2`, deliveryID, orgID).Scan(&endpointID, &projectID)
	return endpointID, projectID, notFound(err)
}

func queueDelivery(ctx context.Context, q querier, endpointID int64, event string, ticketEventID *int64, payload []byte) error {
	var id int64
	if err := q.QueryRow(ctx, `
		INSERT INTO webhook_deliveries (endpoint_id, event, ticket_event_id, payload) VALUES ($1, $2, $3, $4) RETURNING id`,
		endpointID, event, ticketEventID, payload).Scan(&id); err != nil {
		return fmt.Errorf("queue delivery: %w", err)
	}
	_, err := enqueue(ctx, q, JobWebhook, map[string]int64{"delivery_id": id}, time.Time{}, webhookJobAttempts)
	return err
}

// QueueTestDelivery sends a "ping" to an endpoint so its owner can check it works.
func (s *Store) QueueTestDelivery(ctx context.Context, endpointID int64) error {
	payload, _ := json.Marshal(map[string]any{
		"event": "ping", "occurred_at": time.Now().UTC(), "message": "This is a test delivery from go-gsd.",
	})
	return queueDelivery(ctx, s.pool, endpointID, "ping", nil, payload)
}

// Redeliver puts a delivery back in the queue for another go at the same payload.
func (s *Store) Redeliver(ctx context.Context, deliveryID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		tag, err := tx.Exec(ctx, `
			UPDATE webhook_deliveries SET status = 'pending', attempts = 0, error = NULL, response_code = NULL, delivered_at = NULL
			WHERE id = $1`, deliveryID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		_, err = enqueue(ctx, tx, JobWebhook, map[string]int64{"delivery_id": deliveryID}, time.Time{}, webhookJobAttempts)
		return err
	})
}

// DeliveryTarget is what the worker needs to send one delivery.
type DeliveryTarget struct {
	ID         int64
	URL        string
	SecretEnc  []byte
	Event      string
	Payload    []byte
	Active     bool
	EndpointID int64
}

// DeliveryTarget loads a delivery with its endpoint. ErrNotFound if either is gone.
func (s *Store) DeliveryTarget(ctx context.Context, id int64) (DeliveryTarget, error) {
	var t DeliveryTarget
	err := s.pool.QueryRow(ctx, `
		SELECT d.id, e.url, e.secret_enc, d.event, d.payload, e.active, e.id
		FROM webhook_deliveries d JOIN webhook_endpoints e ON e.id = d.endpoint_id WHERE d.id = $1`, id).
		Scan(&t.ID, &t.URL, &t.SecretEnc, &t.Event, &t.Payload, &t.Active, &t.EndpointID)
	return t, notFound(err)
}

// RecordDelivery notes the outcome of one attempt. A success marks the delivery
// delivered; a failure that will not be retried marks it failed; otherwise it
// stays pending.
func (s *Store) RecordDelivery(ctx context.Context, id int64, code *int, cause string, delivered, final bool) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE webhook_deliveries SET
		    attempts = attempts + 1, response_code = $2, error = NULLIF($3, ''),
		    status = CASE WHEN $4 THEN 'delivered' WHEN $5 THEN 'failed' ELSE 'pending' END,
		    delivered_at = CASE WHEN $4 THEN now() END
		WHERE id = $1`, id, code, cause, delivered, final)
	return err
}

// PruneDeliveries deletes delivery records older than the cutoff.
func (s *Store) PruneDeliveries(ctx context.Context, olderThan time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM webhook_deliveries WHERE created_at < $1 AND status <> 'pending'`, olderThan)
	if err != nil {
		return 0, err
	}
	n := tag.RowsAffected()
	if _, err := s.pool.Exec(ctx, `DELETE FROM jobs WHERE status IN ('done', 'failed') AND finished_at < $1`, olderThan); err != nil {
		return n, err
	}
	return n, nil
}

type payloadTicket struct {
	Key            string  `json:"key"`
	Title          string  `json:"title"`
	Type           string  `json:"type"`
	Priority       string  `json:"priority"`
	Status         string  `json:"status"`
	StatusCategory string  `json:"status_category"`
	Assignee       *string `json:"assignee"`
	Points         *int    `json:"points"`
	DueDate        *string `json:"due_date"`
}

type payloadChange struct {
	Field      string `json:"field,omitempty"`
	Old        string `json:"old_value,omitempty"`
	New        string `json:"new_value,omitempty"`
	FromStatus string `json:"from_status,omitempty"`
	ToStatus   string `json:"to_status,omitempty"`
	Excerpt    string `json:"excerpt,omitempty"`
}

// FanOutEvents reads ticket events nobody has fanned out yet and queues a
// delivery for every endpoint that wants them. It is safe to call from several
// workers at once: one does the reading and the rest return 0. It returns how
// many events it looked at, including those no endpoint wanted.
func (s *Store) FanOutEvents(ctx context.Context, batch int) (int, error) {
	read := 0
	err := s.inTx(ctx, func(tx txn) error {
		var got bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, tailerLockKey).Scan(&got); err != nil {
			return err
		}
		if !got {
			return nil
		}
		var cursor int64
		if err := tx.QueryRow(ctx, `SELECT last_id FROM event_cursors WHERE name = 'webhooks' FOR UPDATE`).Scan(&cursor); err != nil {
			return fmt.Errorf("read cursor: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT e.id, e.type, COALESCE(e.field, ''), COALESCE(e.old_value, ''), COALESCE(e.new_value, ''), e.at,
			       u.id, u.name, p.id, p.key, t.id, t.number, t.title, t.type, t.priority, st.name, st.category,
			       asg.name, t.points, to_char(t.due_date, 'YYYY-MM-DD'), COALESCE(fs.name, ''), COALESCE(ts.name, ''), e.ticket_id
			FROM ticket_events e
			JOIN tickets t ON t.id = e.ticket_id
			JOIN projects p ON p.id = t.project_id
			JOIN users u ON u.id = e.actor_id
			JOIN statuses st ON st.id = t.status_id
			LEFT JOIN users asg ON asg.id = t.assignee_id
			LEFT JOIN statuses fs ON fs.id = e.from_status_id
			LEFT JOIN statuses ts ON ts.id = e.to_status_id
			WHERE e.id > $1 ORDER BY e.id LIMIT $2`, cursor, batch)
		if err != nil {
			return fmt.Errorf("read events: %w", err)
		}
		type pending struct {
			id      int64
			project int64
			ticket  int64
			author  int64
			at      time.Time
			event   string
			body    []byte
			comment bool
		}
		var evs []pending
		scanned := 0
		last := cursor
		for rows.Next() {
			var (
				id, actorID, projectID, ticketID, number, evTicket int64
				typ, field, oldV, newV, actorName, key, title      string
				ttype, priority, status, category                  string
				at                                                 time.Time
				assignee                                           *string
				points                                             *int
				due                                                *string
				fromStatus, toStatus                               string
			)
			if err := rows.Scan(&id, &typ, &field, &oldV, &newV, &at, &actorID, &actorName, &projectID, &key, &ticketID, &number,
				&title, &ttype, &priority, &status, &category, &assignee, &points, &due, &fromStatus, &toStatus, &evTicket); err != nil {
				rows.Close()
				return err
			}
			last = id
			scanned++
			name := domain.WebhookEventFor(typ)
			if name == "" {
				continue
			}
			body, err := json.Marshal(map[string]any{
				"event": name, "occurred_at": at.UTC(), "actor": domain.UserRef{ID: actorID, Name: actorName}, "project": key,
				"ticket": payloadTicket{Key: domain.FormatTicketKey(key, number), Title: title, Type: ttype, Priority: priority,
					Status: status, StatusCategory: category, Assignee: assignee, Points: points, DueDate: due},
				"change": payloadChange{Field: field, Old: oldV, New: newV, FromStatus: fromStatus, ToStatus: toStatus},
			})
			if err != nil {
				rows.Close()
				return err
			}
			evs = append(evs, pending{id: id, project: projectID, ticket: ticketID, author: actorID, at: at, event: name, body: body, comment: typ == domain.EventCommentAdded})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		read = scanned // every event looked at, not only those sent: the caller stops when a batch comes back short

		type endpoint struct {
			id     int64
			events []string
			since  int64
		}
		byProject := map[int64][]endpoint{}
		er, err := tx.Query(ctx, `SELECT id, project_id, events, since_event_id FROM webhook_endpoints WHERE active`)
		if err != nil {
			return err
		}
		for er.Next() {
			var e endpoint
			var project int64
			if err := er.Scan(&e.id, &project, &e.events, &e.since); err != nil {
				er.Close()
				return err
			}
			byProject[project] = append(byProject[project], e)
		}
		er.Close()
		if err := er.Err(); err != nil {
			return err
		}

		for _, ev := range evs {
			for _, ep := range byProject[ev.project] {
				if ev.id <= ep.since || (len(ep.events) > 0 && !contains(ep.events, ev.event)) {
					continue
				}
				body := ev.body
				if ev.comment { // the text of the comment, best effort: the author's latest comment by then
					var text string
					err := tx.QueryRow(ctx, `
						SELECT body FROM comments WHERE ticket_id = $1 AND author_id = $2 AND created_at <= $3::timestamptz + interval '2 seconds'
						ORDER BY id DESC LIMIT 1`, ev.ticket, ev.author, ev.at).Scan(&text)
					if err != nil && notFound(err) != ErrNotFound {
						return fmt.Errorf("read comment: %w", err)
					}
					if err == nil {
						var m map[string]any
						if err := json.Unmarshal(body, &m); err != nil {
							return err
						}
						if ch, ok := m["change"].(map[string]any); ok {
							ch["excerpt"] = excerpt(text)
						}
						if body, err = json.Marshal(m); err != nil {
							return err
						}
					}
				}
				id := ev.id
				if err := queueDelivery(ctx, tx, ep.id, ev.event, &id, body); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx, `UPDATE event_cursors SET last_id = $1 WHERE name = 'webhooks'`, last)
		return err
	})
	return read, err
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

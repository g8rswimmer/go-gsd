package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// notice is a notification about to be written.
type notice struct {
	UserID   int64
	TicketID int64
	Type     string
	ActorID  *int64
	Data     map[string]any
}

// notify writes notifications in the caller's transaction, so a notification
// exists exactly when the change it announces does. Nobody is told about their
// own actions, and system accounts are never notified.
func notify(ctx context.Context, q querier, orgID int64, ns []notice) error {
	for _, n := range ns {
		if n.ActorID != nil && *n.ActorID == n.UserID {
			continue
		}
		data := n.Data
		if data == nil {
			data = map[string]any{}
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		var ticket *int64
		if n.TicketID != 0 {
			ticket = &n.TicketID
		}
		if _, err := q.Exec(ctx, `
			INSERT INTO notifications (org_id, user_id, ticket_id, type, actor_id, data)
			SELECT $1, u.id, $3, $4, $5, $6 FROM users u WHERE u.id = $2 AND u.org_id = $1 AND NOT u.system AND u.disabled_at IS NULL`,
			orgID, n.UserID, ticket, n.Type, n.ActorID, raw); err != nil {
			return fmt.Errorf("insert notification: %w", err)
		}
	}
	return nil
}

func excerpt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 140 {
		return s
	}
	r := []rune(s)
	return string(r[:139]) + "…"
}

// mentionedUsers resolves @names to users by the part of their email before the
// @. A name that matches more than one person reaches nobody: guessing who was
// meant would be worse than a missed notification.
func mentionedUsers(ctx context.Context, q querier, orgID int64, names []string) ([]int64, error) {
	if len(names) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `
		SELECT lower(split_part(email, '@', 1)) AS name, min(id), count(*)
		FROM users WHERE org_id = $1 AND NOT system AND disabled_at IS NULL AND lower(split_part(email, '@', 1)) = ANY($2)
		GROUP BY 1`, orgID, names)
	if err != nil {
		return nil, fmt.Errorf("resolve mentions: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var name string
		var id, n int64
		if err := rows.Scan(&name, &id, &n); err != nil {
			return nil, err
		}
		if n == 1 {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// commentNotices works out who hears about a new comment: people it mentions,
// then the ticket's assignee and reporter if they were not already told.
func commentNotices(ctx context.Context, q querier, orgID, ticketID, authorID int64, assignee, reporter *int64, body string) ([]notice, error) {
	mentioned, err := mentionedUsers(ctx, q, orgID, domain.Mentions(body))
	if err != nil {
		return nil, err
	}
	data := map[string]any{"excerpt": excerpt(body)}
	var out []notice
	told := map[int64]bool{authorID: true}
	for _, id := range mentioned {
		if !told[id] {
			told[id] = true
			out = append(out, notice{UserID: id, TicketID: ticketID, Type: domain.NotifyMentioned, ActorID: &authorID, Data: data})
		}
	}
	for _, id := range []*int64{assignee, reporter} {
		if id != nil && !told[*id] {
			told[*id] = true
			out = append(out, notice{UserID: *id, TicketID: ticketID, Type: domain.NotifyCommented, ActorID: &authorID, Data: data})
		}
	}
	return out, nil
}

// ListNotifications returns a user's notifications, newest first. before is a
// cursor (the id of the last one already seen; 0 for the first page).
func (s *Store) ListNotifications(ctx context.Context, userID int64, unreadOnly bool, before int64, limit int) ([]domain.Notification, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT n.id, n.type, p.key, t.number, t.title, a.id, a.name, n.data, n.read_at, n.created_at
		FROM notifications n
		LEFT JOIN tickets t ON t.id = n.ticket_id
		LEFT JOIN projects p ON p.id = t.project_id
		LEFT JOIN users a ON a.id = n.actor_id
		WHERE n.user_id = $1 AND ($2 = 0 OR n.id < $2) AND (NOT $3 OR n.read_at IS NULL)
		ORDER BY n.id DESC LIMIT $4`, userID, before, unreadOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()
	out := []domain.Notification{}
	for rows.Next() {
		var n domain.Notification
		var key, title, actorName *string
		var number, actorID *int64
		var data []byte
		if err := rows.Scan(&n.ID, &n.Type, &key, &number, &title, &actorID, &actorName, &data, &n.ReadAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		if key != nil && number != nil && title != nil {
			n.Ticket = &domain.TicketBrief{Key: domain.FormatTicketKey(*key, *number), Title: *title}
		}
		if actorID != nil && actorName != nil {
			n.Actor = &domain.UserRef{ID: *actorID, Name: *actorName}
		}
		n.Data = json.RawMessage(data)
		out = append(out, n)
	}
	return out, rows.Err()
}

// UnreadCount is how many notifications a user has not read.
func (s *Store) UnreadCount(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, userID).Scan(&n)
	return n, err
}

// MarkNotificationRead marks one of the user's notifications read. It is not an
// error to mark one that is already read; another user's is ErrNotFound.
func (s *Store) MarkNotificationRead(ctx context.Context, userID, id int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE notifications SET read_at = COALESCE(read_at, now()) WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkAllNotificationsRead marks everything unread as read and says how many.
func (s *Store) MarkAllNotificationsRead(ctx context.Context, userID int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE notifications SET read_at = now() WHERE user_id = $1 AND read_at IS NULL`, userID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

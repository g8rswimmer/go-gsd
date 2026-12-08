package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// ReminderResult says what a reminder pass sent.
type ReminderResult struct {
	Reminders   int `json:"reminders"`   // people sent a due/overdue digest
	Tickets     int `json:"tickets"`     // tickets those digests named
	Escalations int `json:"escalations"` // people sent an escalation digest
	Escalated   int `json:"escalated"`   // tickets escalated
}

type dueItem struct {
	ID       int64  `json:"-"`
	Key      string `json:"key"`
	Title    string `json:"title"`
	DueDate  string `json:"due_date"`
	DaysOver int    `json:"days_overdue,omitempty"`
	Assignee string `json:"assignee,omitempty"`
	Project  int64  `json:"-"`
	// AssigneeID is who has the ticket (0 for nobody); they are not escalated to
	// about it, having been reminded already.
	AssigneeID int64 `json:"-"`
}

// RunReminders sends reminders for due and overdue tickets (FR-46), and
// escalates tickets that stay overdue.
//
// To avoid notification fatigue each person gets at most one reminder digest and
// at most one escalation digest a day, however much is due; whatever a digest
// could not include waits for tomorrow's. A ticket is reminded about once per due
// date and kind, and escalated once. Someone is reminded about tickets assigned
// to them, due today or tomorrow and then once when overdue; tickets overdue by
// escalateAfter days or more go to the project's maintainers and admins (or the
// org admins if it has none).
func (s *Store) RunReminders(ctx context.Context, orgID int64, now time.Time, escalateAfter int) (ReminderResult, error) {
	var res ReminderResult
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	err := s.inTx(ctx, func(tx txn) error {
		// One reminder pass at a time.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(727002)`); err != nil {
			return err
		}
		return s.remind(ctx, tx, orgID, now, today, escalateAfter, &res)
	})
	return res, err
}

func (s *Store) remind(ctx context.Context, tx txn, orgID int64, now, today time.Time, escalateAfter int, res *ReminderResult) error {
	// ---- reminders for the assignee ----
	rows, err := tx.Query(ctx, `
		SELECT t.id, t.assignee_id, p.key, t.number, t.title, t.due_date
		FROM tickets t
		JOIN projects p ON p.id = t.project_id
		JOIN users u ON u.id = t.assignee_id AND NOT u.system AND u.disabled_at IS NULL
		WHERE p.org_id = $1 AND t.type <> 'epic' AND t.resolved_at IS NULL
		  AND t.due_date IS NOT NULL AND t.due_date <= $2::date + 1
		  AND NOT EXISTS (SELECT 1 FROM reminder_log r WHERE r.ticket_id = t.id AND r.due_date = t.due_date
		                  AND r.kind = CASE WHEN t.due_date < $2::date THEN 'overdue' ELSE 'due' END)
		ORDER BY t.assignee_id, t.due_date, t.id`, orgID, today)
	if err != nil {
		return fmt.Errorf("find reminders: %w", err)
	}
	type group struct{ due, overdue []dueItem }
	byUser := map[int64]*group{}
	var order []int64
	for rows.Next() {
		var it dueItem
		var user, number int64
		var key string
		var due time.Time
		if err := rows.Scan(&it.ID, &user, &key, &number, &it.Title, &due); err != nil {
			rows.Close()
			return err
		}
		it.Key, it.DueDate = domain.FormatTicketKey(key, number), due.Format("2006-01-02")
		g := byUser[user]
		if g == nil {
			g = &group{due: []dueItem{}, overdue: []dueItem{}} // empty lists are [], not null
			byUser[user] = g
			order = append(order, user)
		}
		if due.Before(today) {
			it.DaysOver = int(today.Sub(due).Hours() / 24)
			g.overdue = append(g.overdue, it)
		} else {
			g.due = append(g.due, it)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, user := range order {
		g := byUser[user]
		sent, err := s.sendDigest(ctx, tx, orgID, user, domain.NotifyReminder, now, today, map[string]any{"due": g.due, "overdue": g.overdue})
		if err != nil {
			return err
		}
		if !sent {
			continue // already had one today: these wait for tomorrow
		}
		res.Reminders++
		for _, it := range g.due {
			if err := logReminder(ctx, tx, it, "due", now); err != nil {
				return err
			}
			res.Tickets++
		}
		for _, it := range g.overdue {
			if err := logReminder(ctx, tx, it, "overdue", now); err != nil {
				return err
			}
			res.Tickets++
		}
	}

	// ---- escalation of what stays overdue ----
	er, err := tx.Query(ctx, `
		SELECT t.id, t.project_id, p.key, t.number, t.title, t.due_date, COALESCE(u.name, ''), COALESCE(t.assignee_id, 0)
		FROM tickets t
		JOIN projects p ON p.id = t.project_id
		LEFT JOIN users u ON u.id = t.assignee_id
		WHERE p.org_id = $1 AND t.type <> 'epic' AND t.resolved_at IS NULL
		  AND t.due_date IS NOT NULL AND t.due_date <= $2::date - $3::int
		  AND NOT EXISTS (SELECT 1 FROM reminder_log r WHERE r.ticket_id = t.id AND r.due_date = t.due_date AND r.kind = 'escalation')
		ORDER BY t.due_date, t.id`, orgID, today, escalateAfter)
	if err != nil {
		return fmt.Errorf("find escalations: %w", err)
	}
	var late []dueItem
	for er.Next() {
		var it dueItem
		var number int64
		var key string
		var due time.Time
		if err := er.Scan(&it.ID, &it.Project, &key, &number, &it.Title, &due, &it.Assignee, &it.AssigneeID); err != nil {
			er.Close()
			return err
		}
		it.Key, it.DueDate = domain.FormatTicketKey(key, number), due.Format("2006-01-02")
		it.DaysOver = int(today.Sub(due).Hours() / 24)
		late = append(late, it)
	}
	er.Close()
	if err := er.Err(); err != nil {
		return err
	}
	if len(late) == 0 {
		return nil
	}

	// Who answers for each project.
	owners := map[int64][]int64{}
	var orgAdmins []int64
	for _, q := range []struct {
		sql  string
		into func(project, user int64)
	}{
		{`SELECT m.project_id, m.user_id FROM project_members m JOIN users u ON u.id = m.user_id
		  WHERE u.org_id = $1 AND NOT u.system AND u.disabled_at IS NULL AND m.role IN ('maintainer', 'project_admin')`, func(p, u int64) { owners[p] = append(owners[p], u) }},
		{`SELECT 0, id FROM users WHERE org_id = $1 AND NOT system AND disabled_at IS NULL AND role = 'admin'`, func(_, u int64) { orgAdmins = append(orgAdmins, u) }},
	} {
		r, err := tx.Query(ctx, q.sql, orgID)
		if err != nil {
			return err
		}
		for r.Next() {
			var p, u int64
			if err := r.Scan(&p, &u); err != nil {
				r.Close()
				return err
			}
			q.into(p, u)
		}
		r.Close()
		if err := r.Err(); err != nil {
			return err
		}
	}
	perUser := map[int64][]dueItem{}
	var users []int64
	for _, it := range late {
		who := owners[it.Project]
		if len(who) == 0 {
			who = orgAdmins
		}
		for _, u := range who {
			if u == it.AssigneeID {
				continue // they have their own reminder
			}
			if _, seen := perUser[u]; !seen {
				users = append(users, u)
			}
			perUser[u] = append(perUser[u], it)
		}
	}
	escalated := map[int64]dueItem{}
	for _, u := range users {
		sent, err := s.sendDigest(ctx, tx, orgID, u, domain.NotifyEscalation, now, today, map[string]any{"tickets": perUser[u]})
		if err != nil {
			return err
		}
		if !sent {
			continue
		}
		res.Escalations++
		for _, it := range perUser[u] {
			escalated[it.ID] = it
		}
	}
	for _, it := range escalated {
		if err := logReminder(ctx, tx, it, "escalation", now); err != nil {
			return err
		}
		res.Escalated++
	}
	return nil
}

// sendDigest writes one digest notification unless the person already had one
// of that kind today. It stamps the notification with now so a pass can be
// replayed for a particular day.
func (s *Store) sendDigest(ctx context.Context, tx txn, orgID, userID int64, kind string, now, today time.Time, data map[string]any) (bool, error) {
	var had bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM notifications WHERE user_id = $1 AND type = $2 AND created_at >= $3 AND created_at < $3 + interval '1 day')`,
		userID, kind, today).Scan(&had); err != nil {
		return false, err
	}
	if had {
		return false, nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO notifications (org_id, user_id, type, data, created_at)
		SELECT $1, u.id, $3, $4, $5 FROM users u WHERE u.id = $2 AND u.org_id = $1 AND NOT u.system AND u.disabled_at IS NULL`, orgID, userID, kind, raw, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func logReminder(ctx context.Context, tx txn, it dueItem, kind string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO reminder_log (ticket_id, due_date, kind, sent_at) VALUES ($1, $2::date, $3, $4)
		ON CONFLICT DO NOTHING`, it.ID, it.DueDate, kind, now)
	return err
}

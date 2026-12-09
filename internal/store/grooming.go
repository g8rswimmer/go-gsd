package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const groomingCols = `g.id, g.name, g.state, g.version, g.created_at, g.started_at, g.closed_at,
    u.id, u.name,
    (SELECT count(*) FROM grooming_session_tickets x WHERE x.session_id = g.id),
    (SELECT count(*) FROM grooming_session_tickets x WHERE x.session_id = g.id AND x.state = 'accepted'),
    (SELECT count(*) FROM grooming_session_tickets x WHERE x.session_id = g.id AND x.state = 'skipped')`

const groomingFrom = ` FROM grooming_sessions g JOIN users u ON u.id = g.facilitator_id`

func scanGrooming(r scanner) (domain.GroomingSession, error) {
	var g domain.GroomingSession
	err := r.Scan(&g.ID, &g.Name, &g.State, &g.Version, &g.CreatedAt, &g.StartedAt, &g.ClosedAt,
		&g.Facilitator.ID, &g.Facilitator.Name, &g.TicketCount, &g.AcceptedCount, &g.SkippedCount)
	return g, err
}

// ListGroomingSessions returns the project's sessions: active first, then
// planned, then closed, newest first within each.
func (s *Store) ListGroomingSessions(ctx context.Context, orgID, projectID int64) ([]domain.GroomingSession, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+groomingCols+groomingFrom+`
		WHERE g.org_id = $1 AND g.project_id = $2
		ORDER BY CASE g.state WHEN 'active' THEN 0 WHEN 'planned' THEN 1 ELSE 2 END, g.id DESC`, orgID, projectID)
	if err != nil {
		return nil, fmt.Errorf("list grooming sessions: %w", err)
	}
	defer rows.Close()
	out := []domain.GroomingSession{}
	for rows.Next() {
		g, err := scanGrooming(rows)
		if err != nil {
			return nil, fmt.Errorf("scan grooming session: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GetGroomingSession returns a session and the id of its project.
func (s *Store) GetGroomingSession(ctx context.Context, orgID, id int64) (domain.GroomingSession, int64, error) {
	var projectID int64
	g, err := scanGroomingWithProject(s.pool.QueryRow(ctx, `SELECT `+groomingCols+`, g.project_id`+groomingFrom+`
		WHERE g.id = $1 AND g.org_id = $2`, id, orgID), &projectID)
	return g, projectID, notFound(err)
}

func scanGroomingWithProject(r scanner, projectID *int64) (domain.GroomingSession, error) {
	var g domain.GroomingSession
	err := r.Scan(&g.ID, &g.Name, &g.State, &g.Version, &g.CreatedAt, &g.StartedAt, &g.ClosedAt,
		&g.Facilitator.ID, &g.Facilitator.Name, &g.TicketCount, &g.AcceptedCount, &g.SkippedCount, projectID)
	return g, err
}

// GroomingDetail returns a session with its ordered ticket queue.
func (s *Store) GroomingDetail(ctx context.Context, orgID, id int64) (domain.GroomingDetail, error) {
	g, _, err := s.GetGroomingSession(ctx, orgID, id)
	if err != nil {
		return domain.GroomingDetail{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.key || '-' || t.number, t.title, t.type, t.description, t.points,
		       x.state, x.position, x.round, x.final_points
		FROM grooming_session_tickets x
		JOIN tickets t ON t.id = x.ticket_id
		JOIN projects p ON p.id = t.project_id
		WHERE x.session_id = $1 ORDER BY x.position`, id)
	if err != nil {
		return domain.GroomingDetail{}, fmt.Errorf("grooming queue: %w", err)
	}
	defer rows.Close()
	d := domain.GroomingDetail{GroomingSession: g, Tickets: []domain.GroomingTicket{}}
	for rows.Next() {
		var t domain.GroomingTicket
		if err := rows.Scan(&t.Key, &t.Title, &t.Type, &t.Description, &t.Points,
			&t.State, &t.Position, &t.Round, &t.FinalPoints); err != nil {
			return d, fmt.Errorf("scan grooming ticket: %w", err)
		}
		d.Tickets = append(d.Tickets, t)
	}
	return d, rows.Err()
}

// CreateGroomingSession starts a planned session facilitated by the creator.
func (s *Store) CreateGroomingSession(ctx context.Context, orgID, projectID, facilitatorID int64, name string) (domain.GroomingSession, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO grooming_sessions (org_id, project_id, name, facilitator_id)
		VALUES ($1, $2, $3, $4) RETURNING id`, orgID, projectID, name, facilitatorID).Scan(&id)
	if isUnique(err) {
		return domain.GroomingSession{}, ErrConflict
	}
	if err != nil {
		return domain.GroomingSession{}, fmt.Errorf("create grooming session: %w", err)
	}
	g, _, err := s.GetGroomingSession(ctx, orgID, id)
	return g, err
}

// RenameGroomingSession changes a session's name; closed sessions are frozen.
func (s *Store) RenameGroomingSession(ctx context.Context, orgID, id int64, name string) (domain.GroomingSession, error) {
	err := s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE grooming_sessions SET name = $2, version = version + 1 WHERE id = $1`, id, name)
		if isUnique(err) {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return domain.GroomingSession{}, err
	}
	g, _, err := s.GetGroomingSession(ctx, orgID, id)
	return g, err
}

// DeleteGroomingSession removes a session that is not running.
func (s *Store) DeleteGroomingSession(ctx context.Context, orgID, id int64) error {
	return s.inTx(ctx, func(tx txn) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM grooming_sessions WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID).
			Scan(&state); err != nil {
			return notFound(err)
		}
		if state == domain.GroomingActive {
			return invalidf("an active session is closed, not deleted")
		}
		_, err := tx.Exec(ctx, `DELETE FROM grooming_sessions WHERE id = $1`, id)
		return err
	})
}

// lockOpenGrooming locks a session and returns its state, failing if it is closed.
func lockOpenGrooming(ctx context.Context, tx txn, orgID, id int64) (string, error) {
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM grooming_sessions WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID).
		Scan(&state); err != nil {
		return "", notFound(err)
	}
	if state == domain.GroomingClosed {
		return state, invalidf("the session is closed")
	}
	return state, nil
}

// AddGroomingTickets queues tickets of the session's project, by number, after
// the existing ones. Tickets already queued are ignored. It returns how many
// were added.
func (s *Store) AddGroomingTickets(ctx context.Context, orgID, id, projectID int64, numbers []int64) (int, error) {
	added := 0
	err := s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		for _, n := range numbers {
			var ticketID int64
			if err := tx.QueryRow(ctx, `SELECT id FROM tickets WHERE project_id = $1 AND number = $2`, projectID, n).
				Scan(&ticketID); err != nil {
				if notFound(err) == ErrNotFound {
					return invalidf("ticket number %d does not exist in this project", n)
				}
				return err
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO grooming_session_tickets (session_id, ticket_id, position)
				VALUES ($1, $2, (SELECT COALESCE(max(position), 0) + 1 FROM grooming_session_tickets WHERE session_id = $1))
				ON CONFLICT (session_id, ticket_id) DO NOTHING`, id, ticketID)
			if err != nil {
				return err
			}
			added += int(tag.RowsAffected())
		}
		_, err := tx.Exec(ctx, `UPDATE grooming_sessions SET version = version + 1 WHERE id = $1`, id)
		return err
	})
	return added, err
}

// RemoveGroomingTicket takes a ticket that has not been voted on out of the queue.
func (s *Store) RemoveGroomingTicket(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		var state string
		err := tx.QueryRow(ctx, `
			SELECT x.state FROM grooming_session_tickets x JOIN tickets t ON t.id = x.ticket_id
			WHERE x.session_id = $1 AND t.project_id = $2 AND t.number = $3`, id, projectID, number).Scan(&state)
		if err != nil {
			return notFound(err)
		}
		if state != domain.QueuePending {
			return invalidf("only a ticket that has not been voted on can be removed")
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM grooming_session_tickets x USING tickets t
			WHERE x.ticket_id = t.id AND x.session_id = $1 AND t.project_id = $2 AND t.number = $3`, id, projectID, number); err != nil {
			return err
		}
		if err := renumberQueue(ctx, tx, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE grooming_sessions SET version = version + 1 WHERE id = $1`, id)
		return err
	})
}

// MoveGroomingTicket puts a pending ticket at the 1-based position among the
// session's queue.
func (s *Store) MoveGroomingTicket(ctx context.Context, orgID, id, projectID, number int64, position int) error {
	return s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT x.id, x.state, t.project_id = $2 AND t.number = $3
			FROM grooming_session_tickets x JOIN tickets t ON t.id = x.ticket_id
			WHERE x.session_id = $1 ORDER BY x.position`, id, projectID, number)
		if err != nil {
			return err
		}
		var ids []int64
		moving := -1
		for rows.Next() {
			var xid int64
			var state string
			var is bool
			if err := rows.Scan(&xid, &state, &is); err != nil {
				rows.Close()
				return err
			}
			if is {
				if state != domain.QueuePending {
					rows.Close()
					return invalidf("only a ticket that has not been voted on can be moved")
				}
				moving = len(ids)
			}
			ids = append(ids, xid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if moving < 0 {
			return ErrNotFound
		}
		if position < 1 || position > len(ids) {
			return invalidf("position must be between 1 and %d", len(ids))
		}
		moved := ids[moving]
		ids = append(ids[:moving], ids[moving+1:]...)
		ids = append(ids[:position-1], append([]int64{moved}, ids[position-1:]...)...)
		for i, xid := range ids {
			if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET position = $2 WHERE id = $1`, xid, i+1); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE grooming_sessions SET version = version + 1 WHERE id = $1`, id)
		return err
	})
}

func renumberQueue(ctx context.Context, tx txn, id int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE grooming_session_tickets x SET position = r.n
		FROM (SELECT id, row_number() OVER (ORDER BY position) AS n FROM grooming_session_tickets WHERE session_id = $1) r
		WHERE x.id = r.id`, id)
	return err
}

// StartGroomingSession opens a planned session; it needs at least one ticket.
func (s *Store) StartGroomingSession(ctx context.Context, orgID, id int64) (domain.GroomingSession, error) {
	err := s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenGrooming(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state != domain.GroomingPlanned {
			return invalidf("the session has already started")
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM grooming_session_tickets WHERE session_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalidf("add at least one ticket before starting the session")
		}
		_, err = tx.Exec(ctx, `UPDATE grooming_sessions SET state = 'active', started_at = now(), version = version + 1 WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return domain.GroomingSession{}, err
	}
	g, _, err := s.GetGroomingSession(ctx, orgID, id)
	return g, err
}

// CloseGroomingSession ends a session. Tickets still queued stay unestimated.
func (s *Store) CloseGroomingSession(ctx context.Context, orgID, id int64) (domain.GroomingSession, error) {
	err := s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenGrooming(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state != domain.GroomingActive {
			return invalidf("only an active session can be closed; a planned one is deleted instead")
		}
		_, err = tx.Exec(ctx, `UPDATE grooming_sessions SET state = 'closed', closed_at = now(), version = version + 1 WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return domain.GroomingSession{}, err
	}
	g, _, err := s.GetGroomingSession(ctx, orgID, id)
	return g, err
}

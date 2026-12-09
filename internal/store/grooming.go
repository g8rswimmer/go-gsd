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
    (SELECT count(*) FROM grooming_session_tickets x WHERE x.session_id = g.id AND x.state = 'skipped'),
    (SELECT COALESCE(sum(x.final_points), 0) FROM grooming_session_tickets x WHERE x.session_id = g.id AND x.state = 'accepted')`

const groomingFrom = ` FROM grooming_sessions g JOIN users u ON u.id = g.facilitator_id`

func scanGrooming(r scanner) (domain.GroomingSession, error) {
	var g domain.GroomingSession
	err := r.Scan(&g.ID, &g.Name, &g.State, &g.Version, &g.CreatedAt, &g.StartedAt, &g.ClosedAt,
		&g.Facilitator.ID, &g.Facilitator.Name, &g.TicketCount, &g.AcceptedCount, &g.SkippedCount, &g.AcceptedPoints)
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
		&g.Facilitator.ID, &g.Facilitator.Name, &g.TicketCount, &g.AcceptedCount, &g.SkippedCount, &g.AcceptedPoints, projectID)
	return g, err
}

// GroomingDetail returns a session with its ordered ticket queue and the state
// of the open round as viewerID may see it: nobody's card but their own is
// shown until the round is revealed.
func (s *Store) GroomingDetail(ctx context.Context, orgID, id, viewerID int64) (domain.GroomingDetail, error) {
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
	if err := rows.Err(); err != nil {
		return d, err
	}
	rows.Close()
	d.Current, err = s.currentRound(ctx, id, viewerID)
	return d, err
}

func (s *Store) currentRound(ctx context.Context, id, viewerID int64) (*domain.GroomingRound, error) {
	var (
		xid int64
		r   domain.GroomingRound
	)
	err := s.pool.QueryRow(ctx, `
		SELECT x.id, p.key || '-' || t.number, x.round, x.state
		FROM grooming_session_tickets x
		JOIN tickets t ON t.id = x.ticket_id JOIN projects p ON p.id = t.project_id
		WHERE x.session_id = $1 AND x.state IN ('voting', 'revealed')`, id).Scan(&xid, &r.TicketKey, &r.Round, &r.State)
	if err := notFound(err); err == ErrNotFound {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name, v.value FROM grooming_votes v JOIN users u ON u.id = v.user_id
		WHERE v.session_ticket_id = $1 AND v.round = $2 ORDER BY v.voted_at, u.id`, xid, r.Round)
	if err != nil {
		return nil, fmt.Errorf("grooming votes: %w", err)
	}
	defer rows.Close()
	r.Votes = []domain.GroomingVote{}
	var cards []*int
	for rows.Next() {
		var v domain.GroomingVote
		var value *int
		if err := rows.Scan(&v.User.ID, &v.User.Name, &value); err != nil {
			return nil, fmt.Errorf("scan grooming vote: %w", err)
		}
		cards = append(cards, value)
		mine := v.User.ID == viewerID
		if mine || r.State == domain.QueueRevealed {
			v.Value, v.Unsure = value, value == nil
		}
		if mine {
			own := v
			r.MyVote = &own
		}
		r.Votes = append(r.Votes, v)
	}
	if r.State == domain.QueueRevealed {
		st := domain.Stats(cards)
		r.Stats = &st
	}
	return &r, rows.Err()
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

// queueRow locks nothing; it reads a queued ticket's row inside tx.
func queueRow(ctx context.Context, tx txn, id, projectID, number int64) (xid int64, state string, round int, err error) {
	err = tx.QueryRow(ctx, `
		SELECT x.id, x.state, x.round FROM grooming_session_tickets x JOIN tickets t ON t.id = x.ticket_id
		WHERE x.session_id = $1 AND t.project_id = $2 AND t.number = $3 FOR UPDATE OF x`, id, projectID, number).Scan(&xid, &state, &round)
	return xid, state, round, notFound(err)
}

// lockActiveGrooming locks a session that must be running.
func lockActiveGrooming(ctx context.Context, tx txn, orgID, id int64) error {
	state, err := lockOpenGrooming(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	if state != domain.GroomingActive {
		return invalidf("the session has not started")
	}
	return nil
}

func bumpGrooming(ctx context.Context, tx txn, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE grooming_sessions SET version = version + 1 WHERE id = $1`, id)
	return err
}

// OpenGroomingTicket makes a queued ticket the one being voted on. A ticket
// that was open is put back in the queue with its votes kept; an accepted or
// skipped ticket starts a new round.
func (s *Store) OpenGroomingTicket(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, _, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state == domain.QueueVoting || state == domain.QueueRevealed {
			return nil // already open
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET state = 'pending'
			WHERE session_id = $1 AND state IN ('voting', 'revealed')`, id); err != nil {
			return err
		}
		next := 0
		if state == domain.QueueAccepted || state == domain.QueueSkipped {
			next = 1
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET state = 'voting', round = round + $2,
			final_points = NULL, accepted_by = NULL, accepted_at = NULL WHERE id = $1`, xid, next); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

// VoteGrooming records userID's card for the open ticket, replacing an earlier
// one this round. value nil is "?".
func (s *Store) VoteGrooming(ctx context.Context, orgID, id, projectID, number, userID int64, value *int) error {
	if value != nil {
		if err := domain.ValidateDeckValue(*value); err != nil {
			return invalidf("%s", err)
		}
	}
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, round, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state != domain.QueueVoting {
			return invalidf("the ticket is not open for voting")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO grooming_votes (session_ticket_id, round, user_id, value) VALUES ($1, $2, $3, $4)
			ON CONFLICT (session_ticket_id, round, user_id) DO UPDATE SET value = EXCLUDED.value, voted_at = now()`,
			xid, round, userID, value); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

// RevealGrooming shows the open ticket's votes; at least one is needed.
func (s *Store) RevealGrooming(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, round, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state != domain.QueueVoting {
			return invalidf("the ticket is not open for voting")
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM grooming_votes WHERE session_ticket_id = $1 AND round = $2`, xid, round).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalidf("nobody has voted yet")
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET state = 'revealed' WHERE id = $1`, xid); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

// RevoteGrooming starts a fresh round on a revealed ticket; earlier rounds' votes are kept.
func (s *Store) RevoteGrooming(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, _, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state != domain.QueueRevealed {
			return invalidf("only a revealed ticket can be voted on again")
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET state = 'voting', round = round + 1 WHERE id = $1`, xid); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

// AcceptGrooming settles the revealed ticket on points, a card from the deck,
// and writes them to the ticket in the same transaction, so the ticket's
// history, scope-change tracking and webhooks see an ordinary points edit by
// actorID.
func (s *Store) AcceptGrooming(ctx context.Context, orgID, id, projectID, number, actorID int64, points int) error {
	if err := domain.ValidateDeckValue(points); err != nil {
		return invalidf("%s", err)
	}
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, _, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state != domain.QueueRevealed {
			return invalidf("reveal the votes before accepting points")
		}
		patch := TicketPatch{Points: domain.Optional[int]{Set: true, Valid: true, Value: points}}
		if _, err := updateTicketTx(ctx, tx, orgID, projectID, number, actorID, patch, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets
			SET state = 'accepted', final_points = $2, accepted_by = $3, accepted_at = now() WHERE id = $1`,
			xid, points, actorID); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

// SkipGrooming sets a ticket aside without estimating it; it can be opened again later.
func (s *Store) SkipGrooming(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if err := lockActiveGrooming(ctx, tx, orgID, id); err != nil {
			return err
		}
		xid, state, _, err := queueRow(ctx, tx, id, projectID, number)
		if err != nil {
			return err
		}
		if state == domain.QueueSkipped || state == domain.QueueAccepted {
			return invalidf("the ticket has already been settled")
		}
		if _, err := tx.Exec(ctx, `UPDATE grooming_session_tickets SET state = 'skipped' WHERE id = $1`, xid); err != nil {
			return err
		}
		return bumpGrooming(ctx, tx, id)
	})
}

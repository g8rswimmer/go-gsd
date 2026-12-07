package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// CreateIntakeToken records a token (by its hash) that may create tickets in a project.
func (s *Store) CreateIntakeToken(ctx context.Context, orgID, projectID, createdBy int64, name string, hash []byte) (domain.IntakeToken, error) {
	var t domain.IntakeToken
	err := s.pool.QueryRow(ctx, `
		INSERT INTO intake_tokens (org_id, project_id, name, token_hash, created_by) VALUES ($1, $2, $3, $4, $5)
		RETURNING id, name, created_at, last_used_at`, orgID, projectID, name, hash, createdBy).
		Scan(&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt)
	if isUnique(err) {
		return t, ErrConflict
	}
	if err != nil {
		return t, fmt.Errorf("create intake token: %w", err)
	}
	return t, nil
}

// ListIntakeTokens returns a project's tokens that have not been revoked.
func (s *Store) ListIntakeTokens(ctx context.Context, projectID int64) ([]domain.IntakeToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, created_at, last_used_at FROM intake_tokens
		WHERE project_id = $1 AND revoked_at IS NULL ORDER BY id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list intake tokens: %w", err)
	}
	defer rows.Close()
	out := []domain.IntakeToken{}
	for rows.Next() {
		var t domain.IntakeToken
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// IntakeTokenProject returns the project a token may write to.
func (s *Store) IntakeTokenProject(ctx context.Context, orgID, tokenID int64) (int64, error) {
	var p int64
	err := s.pool.QueryRow(ctx, `SELECT project_id FROM intake_tokens WHERE id = $1 AND org_id = $2 AND revoked_at IS NULL`, tokenID, orgID).Scan(&p)
	return p, notFound(err)
}

// RevokeIntakeToken stops a token working.
func (s *Store) RevokeIntakeToken(ctx context.Context, orgID, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE intake_tokens SET revoked_at = now() WHERE id = $1 AND org_id = $2 AND revoked_at IS NULL`, id, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AuthenticateIntake finds the project for a token hash and notes that it was used.
func (s *Store) AuthenticateIntake(ctx context.Context, hash []byte) (orgID, projectID, tokenID int64, name string, err error) {
	err = s.pool.QueryRow(ctx, `
		UPDATE intake_tokens SET last_used_at = now() WHERE token_hash = $1 AND revoked_at IS NULL
		RETURNING org_id, project_id, id, name`, hash).Scan(&orgID, &projectID, &tokenID, &name)
	return orgID, projectID, tokenID, name, notFound(err)
}

// IntakeInput is a ticket arriving through the intake API.
type IntakeInput struct {
	OrgID       int64
	ProjectID   int64
	TokenName   string
	Type        domain.TicketType
	Title       string
	Description string
	Priority    domain.Priority
	Labels      []string
	DueDate     *string
	Points      *int
	ComponentID *int64
	AssigneeID  *int64
	DedupeKey   string
	// Group, with a dedupe key that matches an open ticket, records the repeat on
	// that ticket as a comment and a higher count; otherwise a repeat is dropped.
	Group bool
}

// IntakeResult says what the intake API did.
type IntakeResult struct {
	Ticket      domain.Ticket
	Duplicate   bool
	Occurrences int
}

// IntakeTicket creates a ticket from outside, or recognizes a repeat of one by
// its dedupe key. A repeat is matched against open tickets only: once the first
// is resolved, the same key opens a new ticket, because the problem has come
// back. Two requests with the same key arriving together are serialized, so
// they cannot both create a ticket.
func (s *Store) IntakeTicket(ctx context.Context, in IntakeInput) (IntakeResult, error) {
	bot, err := s.SystemUser(ctx, in.OrgID, SystemIntake)
	if err != nil {
		return IntakeResult{}, err
	}
	var res IntakeResult
	err = s.inTx(ctx, func(tx txn) error {
		if in.DedupeKey != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
				fmt.Sprintf("intake:%d:%s", in.ProjectID, in.DedupeKey)); err != nil {
				return err
			}
			var id int64
			var n int
			err := tx.QueryRow(ctx, `
				SELECT id, occurrences FROM tickets
				WHERE project_id = $1 AND dedupe_key = $2 AND resolved_at IS NULL ORDER BY id DESC LIMIT 1 FOR UPDATE`,
				in.ProjectID, in.DedupeKey).Scan(&id, &n)
			if err == nil {
				res.Duplicate, res.Occurrences = true, n
				if in.Group {
					n++
					res.Occurrences = n
					if _, err := tx.Exec(ctx, `UPDATE tickets SET occurrences = $2 WHERE id = $1`, id, n); err != nil {
						return err
					}
					text := fmt.Sprintf("Received again through the intake API (%s): occurrence %d.", in.TokenName, n)
					if in.Description != "" {
						text += "\n\n" + in.Description
					}
					if _, err := tx.Exec(ctx, `INSERT INTO comments (ticket_id, author_id, body) VALUES ($1, $2, $3)`, id, bot.ID, text); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `INSERT INTO ticket_events (ticket_id, actor_id, type) VALUES ($1, $2, $3)`, id, bot.ID, domain.EventCommentAdded); err != nil {
						return err
					}
				}
				res.Ticket, err = scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id = $1`, id))
				return err
			}
			if notFound(err) != ErrNotFound {
				return err
			}
		}
		t, err := createTicket(ctx, tx, CreateTicketInput{
			OrgID: in.OrgID, ProjectID: in.ProjectID, ActorID: bot.ID,
			Type: in.Type, Title: in.Title, Description: in.Description, Priority: in.Priority,
			AssigneeID: in.AssigneeID, Points: in.Points, Labels: in.Labels, DueDate: in.DueDate,
			ComponentID: in.ComponentID, DedupeKey: in.DedupeKey,
		})
		res.Ticket, res.Occurrences = t, 1
		return err
	})
	return res, err
}

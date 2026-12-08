package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

var errLastAdmin = invalidf("the organization needs at least one active administrator")

// UserByID returns a person (not a system account) in the org.
func (s *Store) UserByID(ctx context.Context, orgID, id int64) (domain.User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM users u WHERE u.org_id = $1 AND u.id = $2 AND NOT u.system`, orgID, id))
	return u, notFound(err)
}

// PasswordHash returns the stored password hash of a user.
func (s *Store) PasswordHash(ctx context.Context, userID int64) (string, error) {
	var h string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&h)
	return h, notFound(err)
}

// lockAdmins locks the org's active administrators and returns their ids, so
// two requests cannot each remove "the other" administrator.
func lockAdmins(ctx context.Context, tx txn, orgID int64) (map[int64]bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT id FROM users
		WHERE org_id = $1 AND role = 'admin' AND disabled_at IS NULL AND NOT system
		ORDER BY id FOR UPDATE`, orgID)
	if err != nil {
		return nil, fmt.Errorf("lock admins: %w", err)
	}
	defer rows.Close()
	ids := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// UserChange is a partial update of a person; nil fields are left alone.
type UserChange struct {
	Name  *string
	Email *string // already normalized
	Role  *domain.Role
}

// UpdateUser changes a person's name, email, or organization role. The last
// active administrator cannot be demoted. ErrConflict means the email is taken.
func (s *Store) UpdateUser(ctx context.Context, orgID, id int64, c UserChange) (domain.User, error) {
	var out domain.User
	err := s.inTx(ctx, func(tx txn) error {
		admins, err := lockAdmins(ctx, tx, orgID)
		if err != nil {
			return err
		}
		cur, err := scanUser(tx.QueryRow(ctx,
			`SELECT `+userCols+` FROM users u WHERE u.org_id = $1 AND u.id = $2 AND NOT u.system FOR UPDATE`, orgID, id))
		if err != nil {
			return notFound(err)
		}
		if c.Role != nil && *c.Role != domain.RoleAdmin && admins[id] && len(admins) == 1 {
			return errLastAdmin
		}
		if c.Name != nil {
			cur.Name = *c.Name
		}
		if c.Email != nil {
			cur.Email = *c.Email
		}
		if c.Role != nil {
			cur.Role = *c.Role
		}
		_, err = tx.Exec(ctx, `UPDATE users SET name = $2, email = $3, role = $4 WHERE id = $1`,
			id, cur.Name, cur.Email, cur.Role)
		if isUnique(err) {
			return ErrConflict
		}
		if err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		out = cur
		return nil
	})
	return out, err
}

// SetPassword replaces a user's password hash and ends their sessions, except
// the one whose token hash is keep (nil keeps none).
func (s *Store) SetPassword(ctx context.Context, orgID, id int64, hash string, keep []byte) error {
	return s.inTx(ctx, func(tx txn) error {
		tag, err := tx.Exec(ctx,
			`UPDATE users SET password_hash = $3 WHERE org_id = $1 AND id = $2 AND NOT system`, orgID, id, hash)
		if err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		_, err = tx.Exec(ctx,
			`DELETE FROM sessions WHERE user_id = $1 AND ($2::bytea IS NULL OR token_hash <> $2)`, id, keep)
		if err != nil {
			return fmt.Errorf("end sessions: %w", err)
		}
		return nil
	})
}

// SetDisabled disables or re-enables a person. Disabling ends their sessions.
// The last active administrator cannot be disabled.
func (s *Store) SetDisabled(ctx context.Context, orgID, id int64, disabled bool) (domain.User, error) {
	var out domain.User
	err := s.inTx(ctx, func(tx txn) error {
		admins, err := lockAdmins(ctx, tx, orgID)
		if err != nil {
			return err
		}
		if disabled && admins[id] && len(admins) == 1 {
			return errLastAdmin
		}
		u, err := scanUser(tx.QueryRow(ctx, `
			UPDATE users u SET disabled_at = CASE WHEN $3 THEN coalesce(disabled_at, now()) END
			WHERE u.org_id = $1 AND u.id = $2 AND NOT u.system
			RETURNING `+userCols, orgID, id, disabled))
		if err != nil {
			return notFound(err)
		}
		if disabled {
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
				return fmt.Errorf("end sessions: %w", err)
			}
		}
		out = u
		return nil
	})
	return out, err
}

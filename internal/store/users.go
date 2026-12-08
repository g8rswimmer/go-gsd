package store

import (
	"context"
	"fmt"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const userCols = `u.id, u.org_id, u.email, u.name, u.role, u.created_at, u.disabled_at IS NOT NULL`

type scanner interface{ Scan(dest ...any) error }

func scanUser(r scanner) (domain.User, error) {
	var u domain.User
	err := r.Scan(&u.ID, &u.OrgID, &u.Email, &u.Name, &u.Role, &u.CreatedAt, &u.Disabled)
	return u, err
}

// CreateUser inserts a user. email must already be normalized. ErrConflict is
// returned if the email is taken in the org.
func (s *Store) CreateUser(ctx context.Context, orgID int64, email, name, passwordHash string, role domain.Role) (domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (org_id, email, name, password_hash, role)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, org_id, email, name, role, created_at, false`,
		orgID, email, name, passwordHash, role).
		Scan(&u.ID, &u.OrgID, &u.Email, &u.Name, &u.Role, &u.CreatedAt, &u.Disabled)
	if isUnique(err) {
		return domain.User{}, ErrConflict
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// UserForLogin returns the user and password hash for email in the org.
func (s *Store) UserForLogin(ctx context.Context, orgID int64, email string) (domain.User, string, error) {
	var hash string
	var u domain.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, email, name, role, created_at, false, password_hash
		FROM users u WHERE org_id = $1 AND lower(email) = lower($2) AND NOT u.system AND u.disabled_at IS NULL`, orgID, email).
		Scan(&u.ID, &u.OrgID, &u.Email, &u.Name, &u.Role, &u.CreatedAt, &u.Disabled, &hash)
	if err != nil {
		return domain.User{}, "", notFound(err)
	}
	return u, hash, nil
}

// UserByEmail returns the user with email in the org.
func (s *Store) UserByEmail(ctx context.Context, orgID int64, email string) (domain.User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM users u WHERE org_id = $1 AND lower(email) = lower($2)`, orgID, email))
	return u, notFound(err)
}

// ListUsers returns the org's people ordered by name. System accounts are not
// people. Disabled accounts are left out unless includeDisabled is set.
func (s *Store) ListUsers(ctx context.Context, orgID int64, includeDisabled bool) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+userCols+` FROM users u WHERE org_id = $1 AND NOT u.system
		 AND ($2 OR u.disabled_at IS NULL) ORDER BY lower(name), id`, orgID, includeDisabled)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateSession stores a session for the user.
func (s *Store) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		tokenHash, userID, expiresAt)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// UserBySession returns the user owning an unexpired session.
func (s *Store) UserBySession(ctx context.Context, tokenHash []byte) (domain.User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT `+userCols+`
		FROM sessions se JOIN users u ON u.id = se.user_id
		WHERE se.token_hash = $1 AND se.expires_at > now() AND u.disabled_at IS NULL`, tokenHash))
	return u, notFound(err)
}

// DeleteSession removes a session (logout).
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

// DeleteExpiredSessions removes sessions past their expiry.
func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return err
}

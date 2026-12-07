package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// The accounts the system acts as.
const (
	SystemGitHub = "github"
	SystemIntake = "intake"
)

var systemNames = map[string]string{SystemGitHub: "GitHub", SystemIntake: "Intake API"}

// SystemUser returns the account the system acts as for kind, creating it on
// first use. It has no usable password, never appears in people pickers, and is
// never notified, but its changes carry its name in a ticket's history.
func (s *Store) SystemUser(ctx context.Context, orgID int64, kind string) (domain.User, error) {
	name, ok := systemNames[kind]
	if !ok {
		return domain.User{}, fmt.Errorf("unknown system account %q", kind)
	}
	email := kind + "@system.invalid"
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO users (org_id, email, name, password_hash, role, system)
		VALUES ($1, $2, $3, '!', 'member', true)
		ON CONFLICT (org_id, lower(email)) DO NOTHING`, orgID, email, name); err != nil {
		return domain.User{}, fmt.Errorf("create system user: %w", err)
	}
	u, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM users u WHERE org_id = $1 AND lower(email) = $2 AND u.system`, orgID, email))
	return u, notFound(err)
}

package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// CreateTeam inserts a team. ErrConflict if the name is taken.
func (s *Store) CreateTeam(ctx context.Context, orgID int64, name string) (domain.Team, error) {
	t := domain.Team{Name: name, Members: []domain.UserRef{}}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO teams (org_id, name) VALUES ($1, $2) RETURNING id, created_at`, orgID, name).
		Scan(&t.ID, &t.CreatedAt)
	if isUnique(err) {
		return domain.Team{}, ErrConflict
	}
	if err != nil {
		return domain.Team{}, fmt.Errorf("create team: %w", err)
	}
	return t, nil
}

// ListTeams returns every team in the org with its members.
func (s *Store) ListTeams(ctx context.Context, orgID int64) ([]domain.Team, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, name, created_at FROM teams WHERE org_id = $1 ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list teams: %w", err)
	}
	teams := []domain.Team{}
	index := map[int64]int{}
	for rows.Next() {
		t := domain.Team{Members: []domain.UserRef{}}
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan team: %w", err)
		}
		index[t.ID] = len(teams)
		teams = append(teams, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	mrows, err := s.pool.Query(ctx, `
		SELECT tm.team_id, u.id, u.name
		FROM team_members tm
		JOIN teams t ON t.id = tm.team_id
		JOIN users u ON u.id = tm.user_id
		WHERE t.org_id = $1 ORDER BY lower(u.name)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list team members: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var teamID int64
		var m domain.UserRef
		if err := mrows.Scan(&teamID, &m.ID, &m.Name); err != nil {
			return nil, fmt.Errorf("scan team member: %w", err)
		}
		if i, ok := index[teamID]; ok {
			teams[i].Members = append(teams[i].Members, m)
		}
	}
	return teams, mrows.Err()
}

// AddTeamMember adds a user to a team; adding an existing member is a no-op.
func (s *Store) AddTeamMember(ctx context.Context, orgID, teamID, userID int64) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO team_members (team_id, user_id)
		SELECT t.id, u.id FROM teams t, users u
		WHERE t.id = $1 AND t.org_id = $3 AND u.id = $2 AND u.org_id = $3
		ON CONFLICT DO NOTHING`, teamID, userID, orgID)
	if err != nil {
		return fmt.Errorf("add team member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Either already a member, or the team or user does not exist.
		var n int
		if err := s.pool.QueryRow(ctx, `
			SELECT count(*) FROM team_members tm
			JOIN teams t ON t.id = tm.team_id
			WHERE tm.team_id = $1 AND tm.user_id = $2 AND t.org_id = $3`, teamID, userID, orgID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// RemoveTeamMember removes a user from a team.
func (s *Store) RemoveTeamMember(ctx context.Context, orgID, teamID, userID int64) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM team_members tm USING teams t
		WHERE tm.team_id = t.id AND t.org_id = $3 AND tm.team_id = $1 AND tm.user_id = $2`,
		teamID, userID, orgID)
	if err != nil {
		return fmt.Errorf("remove team member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

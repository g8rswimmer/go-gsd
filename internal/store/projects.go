package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const projectCols = `p.id, p.org_id, p.key, p.name, p.team_id, p.created_at`

func scanProject(r scanner) (domain.Project, error) {
	var p domain.Project
	err := r.Scan(&p.ID, &p.OrgID, &p.Key, &p.Name, &p.TeamID, &p.CreatedAt)
	return p, err
}

// CreateProject creates a project with the default workflow and a default board
// (kanban, or scrum when method is "scrum"), and makes creator its project_admin, all in one transaction. ErrConflict if the key is taken.
func (s *Store) CreateProject(ctx context.Context, orgID int64, key, name string, teamID *int64, creatorID int64, method string) (domain.Project, error) {
	var p domain.Project
	err := s.inTx(ctx, func(tx txn) error {
		if teamID != nil {
			var ok bool
			if err := tx.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM teams WHERE id = $1 AND org_id = $2)`, *teamID, orgID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return invalidf("team %d does not exist", *teamID)
			}
		}
		var err error
		p, err = scanProject(tx.QueryRow(ctx, `
			INSERT INTO projects AS p (org_id, key, name, team_id) VALUES ($1, $2, $3, $4)
			RETURNING `+projectCols, orgID, key, name, teamID))
		if isUnique(err) {
			return ErrConflict
		}
		if err != nil {
			return fmt.Errorf("insert project: %w", err)
		}

		var workflowID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO workflows (org_id, project_id, name) VALUES ($1, $2, 'Default') RETURNING id`,
			orgID, p.ID).Scan(&workflowID); err != nil {
			return fmt.Errorf("insert workflow: %w", err)
		}
		// New workflows start flexible: every status can be reached from any
		// other. Maintainers tighten this from the workflow editor.
		for i, st := range domain.WorkflowFor(method) {
			if _, err := tx.Exec(ctx,
				`INSERT INTO statuses (workflow_id, name, category, position, is_global_target) VALUES ($1, $2, $3, $4, true)`,
				workflowID, st.Name, st.Category, i); err != nil {
				return fmt.Errorf("insert status: %w", err)
			}
		}
		board, kind := "Kanban board", domain.BoardKanban
		if method == domain.BoardScrum {
			board, kind = "Sprint board", domain.BoardScrum
		}
		if _, err := createDefaultBoard(ctx, tx, orgID, p.ID, board, kind); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, $3)`,
			p.ID, creatorID, domain.ProjectAdmin); err != nil {
			return fmt.Errorf("insert creator membership: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

// ListProjects returns all projects in the org ordered by key.
func (s *Store) ListProjects(ctx context.Context, orgID int64) ([]domain.Project, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+projectCols+` FROM projects p WHERE p.org_id = $1 ORDER BY p.key`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()
	out := []domain.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProjectByKey returns the project with key in the org.
func (s *Store) ProjectByKey(ctx context.Context, orgID int64, key string) (domain.Project, error) {
	p, err := scanProject(s.pool.QueryRow(ctx,
		`SELECT `+projectCols+` FROM projects p WHERE p.org_id = $1 AND p.key = $2`, orgID, key))
	return p, notFound(err)
}

// ProjectKeyByID returns a project's key.
func (s *Store) ProjectKeyByID(ctx context.Context, projectID int64) (string, error) {
	var key string
	err := s.pool.QueryRow(ctx, `SELECT key FROM projects WHERE id = $1`, projectID).Scan(&key)
	return key, notFound(err)
}

// ProjectRole returns userID's explicit role in the project, or "" for none.
func (s *Store) ProjectRole(ctx context.Context, projectID, userID int64) (domain.ProjectRole, error) {
	var r domain.ProjectRole
	err := s.pool.QueryRow(ctx,
		`SELECT role FROM project_members WHERE project_id = $1 AND user_id = $2`, projectID, userID).Scan(&r)
	if err != nil {
		if notFound(err) == ErrNotFound {
			return "", nil
		}
		return "", err
	}
	return r, nil
}

// ListProjectMembers returns the project's explicit members.
func (s *Store) ListProjectMembers(ctx context.Context, projectID int64) ([]domain.ProjectMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name, u.email, pm.role
		FROM project_members pm JOIN users u ON u.id = pm.user_id
		WHERE pm.project_id = $1 ORDER BY lower(u.name), u.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project members: %w", err)
	}
	defer rows.Close()
	out := []domain.ProjectMember{}
	for rows.Next() {
		var m domain.ProjectMember
		if err := rows.Scan(&m.User.ID, &m.User.Name, &m.Email, &m.Role); err != nil {
			return nil, fmt.Errorf("scan project member: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetProjectMember adds or changes a member's role. The project must always
// keep at least one project_admin.
func (s *Store) SetProjectMember(ctx context.Context, orgID, projectID, userID int64, role domain.ProjectRole) error {
	return s.inTx(ctx, func(tx txn) error {
		var ok bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND org_id = $2 AND disabled_at IS NULL)`, userID, orgID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalidf("user %d does not exist or is disabled", userID)
		}
		if role != domain.ProjectAdmin {
			if err := guardLastAdmin(ctx, tx, projectID, userID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO project_members (project_id, user_id, role) VALUES ($1, $2, $3)
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role`,
			projectID, userID, role)
		return err
	})
}

// RemoveProjectMember removes a member's explicit role (they become a viewer).
func (s *Store) RemoveProjectMember(ctx context.Context, projectID, userID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if err := guardLastAdmin(ctx, tx, projectID, userID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx,
			`DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`, projectID, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// guardLastAdmin fails if userID is the project's only project_admin. It locks
// the admin rows so concurrent demotions cannot both succeed.
func guardLastAdmin(ctx context.Context, q querier, projectID, userID int64) error {
	rows, err := q.Query(ctx, `
		SELECT user_id FROM project_members
		WHERE project_id = $1 AND role = 'project_admin' FOR UPDATE`, projectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	admins, isAdmin := 0, false
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		admins++
		if id == userID {
			isAdmin = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if isAdmin && admins == 1 {
		return invalidf("a project must keep at least one project admin")
	}
	return nil
}

// ListStatuses returns the project's workflow statuses in order.
func (s *Store) ListStatuses(ctx context.Context, projectID int64) ([]domain.Status, error) {
	wf, err := loadWorkflow(ctx, s.pool, projectID)
	return wf.Statuses, err
}

// ProjectRolesForUser returns userID's explicit role in every project, keyed by
// project id. Projects where the user has no role are absent.
func (s *Store) ProjectRolesForUser(ctx context.Context, userID int64) (map[int64]domain.ProjectRole, error) {
	rows, err := s.pool.Query(ctx, `SELECT project_id, role FROM project_members WHERE user_id = $1`, userID)
	if err != nil {
		return nil, fmt.Errorf("project roles: %w", err)
	}
	defer rows.Close()
	out := map[int64]domain.ProjectRole{}
	for rows.Next() {
		var id int64
		var r domain.ProjectRole
		if err := rows.Scan(&id, &r); err != nil {
			return nil, fmt.Errorf("scan project role: %w", err)
		}
		out[id] = r
	}
	return out, rows.Err()
}

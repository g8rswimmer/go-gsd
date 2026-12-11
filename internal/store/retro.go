package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const retroCols = `r.id, r.sprint_id, r.state, r.version, r.dots_per_person, r.goal_result, r.goal_note,
    r.created_at, r.revealed_at, r.closed_at, u.id, u.name`

const retroFrom = ` FROM retros r JOIN users u ON u.id = r.facilitator_id`

// scanRetro reads a retro row; the sprint is filled in by the caller.
func scanRetro(r scanner) (domain.Retro, int64, error) {
	var (
		t        domain.Retro
		sprintID int64
	)
	err := r.Scan(&t.ID, &sprintID, &t.State, &t.Version, &t.DotsPerPerson, &t.GoalResult, &t.GoalNote,
		&t.CreatedAt, &t.RevealedAt, &t.ClosedAt, &t.Facilitator.ID, &t.Facilitator.Name)
	return t, sprintID, err
}

// ListRetros returns the project's retros, newest first.
func (s *Store) ListRetros(ctx context.Context, orgID, projectID int64) ([]domain.Retro, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+retroCols+retroFrom+`
		WHERE r.org_id = $1 AND r.project_id = $2 ORDER BY r.created_at DESC, r.id DESC`, orgID, projectID)
	if err != nil {
		return nil, fmt.Errorf("list retros: %w", err)
	}
	type pending struct {
		retro    domain.Retro
		sprintID int64
	}
	var found []pending
	for rows.Next() {
		t, sprintID, err := scanRetro(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan retro: %w", err)
		}
		found = append(found, pending{t, sprintID})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sprints, err := querySprints(ctx, s.pool, `sp.org_id = $1 AND sp.project_id = $2`, orgID, projectID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]domain.Sprint, len(sprints))
	for _, sp := range sprints {
		byID[sp.ID] = sp
	}
	out := make([]domain.Retro, 0, len(found))
	for _, f := range found {
		f.retro.Sprint = byID[f.sprintID]
		out = append(out, f.retro)
	}
	return out, nil
}

// GetRetro returns a retro and the id of its project.
func (s *Store) GetRetro(ctx context.Context, orgID, id int64) (domain.Retro, int64, error) {
	t, sprintID, err := scanRetro(s.pool.QueryRow(ctx, `SELECT `+retroCols+retroFrom+` WHERE r.id = $1 AND r.org_id = $2`, id, orgID))
	if err != nil {
		return domain.Retro{}, 0, notFound(err)
	}
	sp, projectID, err := s.GetSprint(ctx, orgID, sprintID)
	if err != nil {
		return domain.Retro{}, 0, err
	}
	t.Sprint = sp
	return t, projectID, nil
}

// RetroForSprint returns the id of a sprint's retro, or ErrNotFound.
func (s *Store) RetroForSprint(ctx context.Context, orgID, sprintID int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM retros WHERE sprint_id = $1 AND org_id = $2`, sprintID, orgID).Scan(&id)
	return id, notFound(err)
}

// CreateRetro starts the retro of a sprint that has begun, run by facilitatorID.
// Each person's vote budget is copied from the project's settings at this point.
func (s *Store) CreateRetro(ctx context.Context, orgID, sprintID, facilitatorID int64) (domain.Retro, error) {
	sp, projectID, err := s.GetSprint(ctx, orgID, sprintID)
	if err != nil {
		return domain.Retro{}, err
	}
	if sp.State == domain.SprintPlanned {
		return domain.Retro{}, invalidf("a sprint that has not started has nothing to look back on")
	}
	settings, err := s.GetRetroSettings(ctx, projectID)
	if err != nil {
		return domain.Retro{}, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `
		INSERT INTO retros (org_id, project_id, sprint_id, facilitator_id, dots_per_person)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, orgID, projectID, sprintID, facilitatorID, settings.DotsPerPerson).Scan(&id)
	if isUnique(err) {
		return domain.Retro{}, ErrConflict
	}
	if err != nil {
		return domain.Retro{}, fmt.Errorf("create retro: %w", err)
	}
	t, _, err := s.GetRetro(ctx, orgID, id)
	return t, err
}

// lockOpenRetro locks a retro and returns its state, failing if it is closed.
func lockOpenRetro(ctx context.Context, tx txn, orgID, id int64) (string, error) {
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM retros WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID).Scan(&state); err != nil {
		return "", notFound(err)
	}
	if state == domain.RetroClosed {
		return state, invalidf("the retro is closed")
	}
	return state, nil
}

// SetRetroGoal records how the team judges the sprint goal; a nil result clears it.
func (s *Store) SetRetroGoal(ctx context.Context, orgID, id int64, result *string, note string) (domain.Retro, error) {
	if result != nil && !domain.ValidGoalResult(*result) {
		return domain.Retro{}, invalidf("result must be met, partly, or not")
	}
	err := s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenRetro(ctx, tx, orgID, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE retros SET goal_result = $2, goal_note = $3, version = version + 1 WHERE id = $1`, id, result, note)
		return err
	})
	if err != nil {
		return domain.Retro{}, err
	}
	t, _, err := s.GetRetro(ctx, orgID, id)
	return t, err
}

// DeleteRetro removes a retro that has no actions; unlink them first (their tickets stay).
func (s *Store) DeleteRetro(ctx context.Context, orgID, id int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM retros WHERE id = $1 AND org_id = $2 FOR UPDATE`, id, orgID); err != nil {
			return err
		}
		var actions int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM retro_actions WHERE retro_id = $1`, id).Scan(&actions); err != nil {
			return err
		}
		if actions > 0 {
			return invalidf("a retro with actions cannot be deleted; remove its actions first")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM retros WHERE id = $1 AND org_id = $2`, id, orgID)
		if err != nil {
			return fmt.Errorf("delete retro: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// GetRetroSettings returns a project's retro settings, or the defaults.
func (s *Store) GetRetroSettings(ctx context.Context, projectID int64) (domain.RetroSettings, error) {
	var out domain.RetroSettings
	err := s.pool.QueryRow(ctx, `SELECT action_due_days, dots_per_person, pulse_enabled FROM project_retro_settings WHERE project_id = $1`, projectID).
		Scan(&out.ActionDueDays, &out.DotsPerPerson, &out.PulseEnabled)
	if notFound(err) == ErrNotFound {
		return domain.DefaultRetroSettings(), nil
	}
	return out, err
}

// SetRetroSettings stores a project's retro settings. Retros already created
// keep the vote budget they started with.
func (s *Store) SetRetroSettings(ctx context.Context, projectID int64, in domain.RetroSettings) (domain.RetroSettings, error) {
	if err := domain.ValidateRetroSettings(in); err != nil {
		return in, invalidf("%s", err)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO project_retro_settings (project_id, action_due_days, dots_per_person, pulse_enabled) VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id) DO UPDATE SET action_due_days = EXCLUDED.action_due_days,
		    dots_per_person = EXCLUDED.dots_per_person, pulse_enabled = EXCLUDED.pulse_enabled`,
		projectID, in.ActionDueDays, in.DotsPerPerson, in.PulseEnabled)
	return in, err
}

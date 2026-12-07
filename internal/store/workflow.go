package store

import (
	"context"
	"fmt"
	"slices"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// loadWorkflow reads a project's statuses (in order) and transitions.
func loadWorkflow(ctx context.Context, q querier, projectID int64) (domain.Workflow, error) {
	wf := domain.Workflow{Statuses: []domain.Status{}, Transitions: []domain.Transition{}}
	rows, err := q.Query(ctx, `
		SELECT st.id, st.name, st.category, st.position, st.is_global_target
		FROM statuses st JOIN workflows w ON w.id = st.workflow_id
		WHERE w.project_id = $1 ORDER BY st.position, st.id`, projectID)
	if err != nil {
		return wf, fmt.Errorf("list statuses: %w", err)
	}
	for rows.Next() {
		var st domain.Status
		if err := rows.Scan(&st.ID, &st.Name, &st.Category, &st.Position, &st.IsGlobalTarget); err != nil {
			rows.Close()
			return wf, fmt.Errorf("scan status: %w", err)
		}
		wf.Statuses = append(wf.Statuses, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return wf, err
	}

	trows, err := q.Query(ctx, `
		SELECT t.from_status_id, t.to_status_id
		FROM transitions t JOIN workflows w ON w.id = t.workflow_id
		WHERE w.project_id = $1 ORDER BY t.from_status_id, t.to_status_id`, projectID)
	if err != nil {
		return wf, fmt.Errorf("list transitions: %w", err)
	}
	defer trows.Close()
	for trows.Next() {
		var t domain.Transition
		if err := trows.Scan(&t.From, &t.To); err != nil {
			return wf, fmt.Errorf("scan transition: %w", err)
		}
		wf.Transitions = append(wf.Transitions, t)
	}
	return wf, trows.Err()
}

// GetWorkflow returns the project's workflow.
func (s *Store) GetWorkflow(ctx context.Context, projectID int64) (domain.Workflow, error) {
	return loadWorkflow(ctx, s.pool, projectID)
}

// lockWorkflow locks the project's workflow row so concurrent edits serialize,
// and returns its id.
func lockWorkflow(ctx context.Context, q querier, projectID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM workflows WHERE project_id = $1 FOR UPDATE`, projectID).Scan(&id)
	return id, notFound(err)
}

// AddStatus appends a status to the workflow. ErrConflict if the name is taken.
func (s *Store) AddStatus(ctx context.Context, projectID int64, name string, category domain.StatusCategory, global bool) (domain.Status, error) {
	var st domain.Status
	err := s.inTx(ctx, func(tx txn) error {
		wfID, err := lockWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		var count int
		var next int
		if err := tx.QueryRow(ctx,
			`SELECT count(*), COALESCE(max(position) + 1, 0) FROM statuses WHERE workflow_id = $1`, wfID).Scan(&count, &next); err != nil {
			return err
		}
		if count >= domain.MaxStatuses {
			return invalidf("a workflow can have at most %d statuses", domain.MaxStatuses)
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO statuses (workflow_id, name, category, position, is_global_target)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, name, category, position, is_global_target`,
			wfID, name, category, next, global).Scan(&st.ID, &st.Name, &st.Category, &st.Position, &st.IsGlobalTarget)
		if isUnique(err) {
			return ErrConflict
		}
		return err
	})
	return st, err
}

// StatusPatch holds the fields of a status that can change; nil means unchanged.
type StatusPatch struct {
	Name     *string
	Category *domain.StatusCategory
	Global   *bool
}

// UpdateStatus renames a status, changes its category, or changes whether it is
// a global target. Changing into or out of the done category adjusts
// resolved_at on the tickets currently in the status. The workflow must keep at
// least one done status.
func (s *Store) UpdateStatus(ctx context.Context, projectID, statusID int64, p StatusPatch) (domain.Status, error) {
	var st domain.Status
	err := s.inTx(ctx, func(tx txn) error {
		wfID, err := lockWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT id, name, category, position, is_global_target FROM statuses WHERE id = $1 AND workflow_id = $2`,
			statusID, wfID).Scan(&st.ID, &st.Name, &st.Category, &st.Position, &st.IsGlobalTarget)
		if err != nil {
			return notFound(err)
		}
		oldCategory := st.Category
		if p.Name != nil {
			st.Name = *p.Name
		}
		if p.Category != nil {
			st.Category = *p.Category
		}
		if p.Global != nil {
			st.IsGlobalTarget = *p.Global
		}
		if oldCategory == domain.CategoryDone && st.Category != domain.CategoryDone {
			if err := requireOtherDone(ctx, tx, wfID, statusID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE statuses SET name = $2, category = $3, is_global_target = $4 WHERE id = $1`,
			statusID, st.Name, st.Category, st.IsGlobalTarget)
		if isUnique(err) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		switch {
		case oldCategory != domain.CategoryDone && st.Category == domain.CategoryDone:
			_, err = tx.Exec(ctx, `UPDATE tickets SET resolved_at = COALESCE(resolved_at, now()) WHERE status_id = $1`, statusID)
		case oldCategory == domain.CategoryDone && st.Category != domain.CategoryDone:
			_, err = tx.Exec(ctx, `UPDATE tickets SET resolved_at = NULL WHERE status_id = $1`, statusID)
		}
		return err
	})
	return st, err
}

// requireOtherDone fails unless the workflow has a done status besides exceptID.
func requireOtherDone(ctx context.Context, q querier, wfID, exceptID int64) error {
	var n int
	if err := q.QueryRow(ctx,
		`SELECT count(*) FROM statuses WHERE workflow_id = $1 AND category = 'done' AND id <> $2`, wfID, exceptID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalidf("a workflow needs at least one done status")
	}
	return nil
}

// DeleteStatus removes a status that no ticket is in. Board columns left with
// no status are removed, and transitions to or from it are dropped.
func (s *Store) DeleteStatus(ctx context.Context, projectID, statusID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		wfID, err := lockWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		var category domain.StatusCategory
		if err := tx.QueryRow(ctx,
			`SELECT category FROM statuses WHERE id = $1 AND workflow_id = $2`, statusID, wfID).Scan(&category); err != nil {
			return notFound(err)
		}
		var tickets, statuses int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM tickets WHERE status_id = $1),
			       (SELECT count(*) FROM statuses WHERE workflow_id = $2)`, statusID, wfID).Scan(&tickets, &statuses); err != nil {
			return err
		}
		if tickets > 0 {
			return invalidf("%d ticket(s) are in this status; move them to another status first", tickets)
		}
		if statuses <= 1 {
			return invalidf("a workflow needs at least one status")
		}
		if category == domain.CategoryDone {
			if err := requireOtherDone(ctx, tx, wfID, statusID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM statuses WHERE id = $1`, statusID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM board_columns bc
			WHERE bc.board_id IN (SELECT id FROM boards WHERE project_id = $1)
			  AND NOT EXISTS (SELECT 1 FROM column_statuses cs WHERE cs.column_id = bc.id)`, projectID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE statuses SET position = r.n
			FROM (SELECT id, row_number() OVER (ORDER BY position, id) - 1 AS n
			      FROM statuses WHERE workflow_id = $1) r
			WHERE statuses.id = r.id`, wfID)
		return err
	})
}

// ReorderStatuses sets the workflow order. ids must list every status exactly
// once. The first status is where new tickets start.
func (s *Store) ReorderStatuses(ctx context.Context, projectID int64, ids []int64) error {
	return s.inTx(ctx, func(tx txn) error {
		wfID, err := lockWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		current, err := statusIDs(ctx, tx, wfID)
		if err != nil {
			return err
		}
		if !sameSet(current, ids) {
			return invalidf("status_ids must list every status of the workflow exactly once")
		}
		pos := make([]int32, len(ids))
		for i := range ids {
			pos[i] = int32(i)
		}
		_, err = tx.Exec(ctx, `
			UPDATE statuses SET position = x.pos
			FROM unnest($1::bigint[], $2::int[]) AS x(id, pos)
			WHERE statuses.id = x.id AND statuses.workflow_id = $3`, ids, pos, wfID)
		return err
	})
}

func statusIDs(ctx context.Context, q querier, wfID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM statuses WHERE workflow_id = $1`, wfID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// sameSet reports whether a and b hold the same values, each exactly once.
func sameSet(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	for i := range x {
		if x[i] != y[i] || (i > 0 && x[i] == x[i-1]) {
			return false
		}
	}
	return true
}

// SetTransitions replaces the workflow's explicit transitions.
func (s *Store) SetTransitions(ctx context.Context, projectID int64, transitions []domain.Transition) error {
	return s.inTx(ctx, func(tx txn) error {
		wfID, err := lockWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		ids, err := statusIDs(ctx, tx, wfID)
		if err != nil {
			return err
		}
		valid := make(map[int64]bool, len(ids))
		for _, id := range ids {
			valid[id] = true
		}
		seen := map[domain.Transition]bool{}
		var unique []domain.Transition
		for _, t := range transitions {
			if !valid[t.From] || !valid[t.To] {
				return invalidf("transition %d -> %d names a status outside this workflow", t.From, t.To)
			}
			if t.From == t.To {
				return invalidf("a status cannot transition to itself")
			}
			if !seen[t] {
				seen[t] = true
				unique = append(unique, t)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM transitions WHERE workflow_id = $1`, wfID); err != nil {
			return err
		}
		for _, t := range unique {
			if _, err := tx.Exec(ctx,
				`INSERT INTO transitions (workflow_id, from_status_id, to_status_id) VALUES ($1, $2, $3)`,
				wfID, t.From, t.To); err != nil {
				return err
			}
		}
		return nil
	})
}

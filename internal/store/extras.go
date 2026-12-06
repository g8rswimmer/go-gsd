package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// ---- Components (FR-43) -------------------------------------------------

const componentCols = `c.id, c.name, c.created_at, ot.id, ot.name`

func scanComponent(r scanner) (domain.Component, error) {
	var c domain.Component
	var teamID *int64
	var teamName *string
	if err := r.Scan(&c.ID, &c.Name, &c.CreatedAt, &teamID, &teamName); err != nil {
		return c, err
	}
	if teamID != nil && teamName != nil {
		c.OwnerTeam = &domain.TeamRef{ID: *teamID, Name: *teamName}
	}
	return c, nil
}

const componentFrom = ` FROM components c LEFT JOIN teams ot ON ot.id = c.owner_team_id`

func checkTeam(ctx context.Context, q querier, orgID int64, teamID *int64) error {
	if teamID == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM teams WHERE id = $1 AND org_id = $2)`, *teamID, orgID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalidf("team %d does not exist", *teamID)
	}
	return nil
}

// ListComponents returns the project's components ordered by name.
func (s *Store) ListComponents(ctx context.Context, projectID int64) ([]domain.Component, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+componentCols+componentFrom+` WHERE c.project_id = $1 ORDER BY lower(c.name)`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list components: %w", err)
	}
	defer rows.Close()
	out := []domain.Component{}
	for rows.Next() {
		c, err := scanComponent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan component: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateComponent adds a component. ErrConflict if the name is taken.
func (s *Store) CreateComponent(ctx context.Context, orgID, projectID int64, name string, ownerTeamID *int64) (domain.Component, error) {
	if err := checkTeam(ctx, s.pool, orgID, ownerTeamID); err != nil {
		return domain.Component{}, err
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO components (org_id, project_id, name, owner_team_id) VALUES ($1, $2, $3, $4) RETURNING id`,
		orgID, projectID, name, ownerTeamID).Scan(&id)
	if isUnique(err) {
		return domain.Component{}, ErrConflict
	}
	if err != nil {
		return domain.Component{}, fmt.Errorf("create component: %w", err)
	}
	c, err := scanComponent(s.pool.QueryRow(ctx, `SELECT `+componentCols+componentFrom+` WHERE c.id = $1`, id))
	return c, err
}

// ComponentProject returns the id of the project a component belongs to.
func (s *Store) ComponentProject(ctx context.Context, orgID, componentID int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`SELECT project_id FROM components WHERE id = $1 AND org_id = $2`, componentID, orgID).Scan(&id)
	return id, notFound(err)
}

// ComponentPatch holds the fields of a component that can change.
type ComponentPatch struct {
	Name      *string
	OwnerTeam domain.Optional[int64] // null clears the owner
}

// UpdateComponent renames a component or changes its owning team.
func (s *Store) UpdateComponent(ctx context.Context, orgID, componentID int64, p ComponentPatch) (domain.Component, error) {
	err := s.inTx(ctx, func(tx txn) error {
		var cur *int64
		var name string
		if err := tx.QueryRow(ctx,
			`SELECT name, owner_team_id FROM components WHERE id = $1 AND org_id = $2 FOR UPDATE`, componentID, orgID).Scan(&name, &cur); err != nil {
			return notFound(err)
		}
		if p.Name != nil {
			name = *p.Name
		}
		if p.OwnerTeam.Set {
			cur = nil
			if p.OwnerTeam.Valid {
				v := p.OwnerTeam.Value
				cur = &v
			}
			if err := checkTeam(ctx, tx, orgID, cur); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE components SET name = $2, owner_team_id = $3 WHERE id = $1`, componentID, name, cur)
		if isUnique(err) {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return domain.Component{}, err
	}
	c, err := scanComponent(s.pool.QueryRow(ctx, `SELECT `+componentCols+componentFrom+` WHERE c.id = $1`, componentID))
	return c, err
}

// DeleteComponent removes a component; its tickets simply lose the component.
func (s *Store) DeleteComponent(ctx context.Context, orgID, componentID int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM components WHERE id = $1 AND org_id = $2`, componentID, orgID)
	if err != nil {
		return fmt.Errorf("delete component: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Templates (FR-48) --------------------------------------------------

func getTemplate(ctx context.Context, q querier, projectID int64, typ domain.TicketType) (*domain.Template, error) {
	var t domain.Template
	var raw []byte
	err := q.QueryRow(ctx,
		`SELECT type, body, checklist FROM ticket_templates WHERE project_id = $1 AND type = $2`, projectID, typ).
		Scan(&t.Type, &t.Body, &raw)
	if err != nil {
		if notFound(err) == ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	t.Checklist = []string{}
	if err := json.Unmarshal(raw, &t.Checklist); err != nil {
		return nil, fmt.Errorf("decode template checklist: %w", err)
	}
	return &t, nil
}

// ListTemplates returns the project's templates, one per ticket type at most.
func (s *Store) ListTemplates(ctx context.Context, projectID int64) ([]domain.Template, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT type, body, checklist FROM ticket_templates WHERE project_id = $1 ORDER BY type`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()
	out := []domain.Template{}
	for rows.Next() {
		var t domain.Template
		var raw []byte
		if err := rows.Scan(&t.Type, &t.Body, &raw); err != nil {
			return nil, fmt.Errorf("scan template: %w", err)
		}
		t.Checklist = []string{}
		if err := json.Unmarshal(raw, &t.Checklist); err != nil {
			return nil, fmt.Errorf("decode template checklist: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetTemplate creates or replaces the template for a ticket type.
func (s *Store) SetTemplate(ctx context.Context, projectID int64, t domain.Template) error {
	raw, err := json.Marshal(t.Checklist)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO ticket_templates (project_id, type, body, checklist) VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id, type) DO UPDATE SET body = EXCLUDED.body, checklist = EXCLUDED.checklist`,
		projectID, t.Type, t.Body, raw)
	return err
}

// DeleteTemplate removes the template for a ticket type.
func (s *Store) DeleteTemplate(ctx context.Context, projectID int64, typ domain.TicketType) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM ticket_templates WHERE project_id = $1 AND type = $2`, projectID, typ)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Checklist ----------------------------------------------------------

// ChecklistPatch holds the fields of a checklist item that can change.
type ChecklistPatch struct {
	Text *string
	Done *bool
}

// checklistEvent records a checklist change in the ticket's history. The
// ticket's updated_at is deliberately left alone: ticking a step is progress,
// not an edit, and must not make someone else's open edit form stale.
func checklistEvent(ctx context.Context, q querier, ticketID, actorID int64, msg string) error {
	_, err := q.Exec(ctx, `
		INSERT INTO ticket_events (ticket_id, actor_id, type, field, new_value)
		VALUES ($1, $2, $3, 'checklist', $4)`, ticketID, actorID, domain.EventFieldChanged, msg)
	return err
}

func ticketID(ctx context.Context, q querier, projectID, number int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM tickets WHERE project_id = $1 AND number = $2 FOR UPDATE`, projectID, number).Scan(&id)
	return id, notFound(err)
}

// AddChecklistItem appends a step to a ticket's checklist.
func (s *Store) AddChecklistItem(ctx context.Context, projectID, number, actorID int64, text string) (domain.ChecklistItem, error) {
	var item domain.ChecklistItem
	err := s.inTx(ctx, func(tx txn) error {
		id, err := ticketID(ctx, tx, projectID, number)
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ticket_checklist_items WHERE ticket_id = $1`, id).Scan(&count); err != nil {
			return err
		}
		if count >= domain.MaxChecklistItems {
			return invalidf("a ticket can have at most %d checklist items", domain.MaxChecklistItems)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO ticket_checklist_items (ticket_id, position, text)
			VALUES ($1, COALESCE((SELECT max(position) + 1 FROM ticket_checklist_items WHERE ticket_id = $1), 0), $2)
			RETURNING id, text, done`, id, text).Scan(&item.ID, &item.Text, &item.Done); err != nil {
			return err
		}
		return checklistEvent(ctx, tx, id, actorID, "added: "+text)
	})
	return item, err
}

// UpdateChecklistItem edits or ticks a checklist step.
func (s *Store) UpdateChecklistItem(ctx context.Context, projectID, number, actorID, itemID int64, p ChecklistPatch) (domain.ChecklistItem, error) {
	var item domain.ChecklistItem
	err := s.inTx(ctx, func(tx txn) error {
		id, err := ticketID(ctx, tx, projectID, number)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT id, text, done FROM ticket_checklist_items WHERE id = $1 AND ticket_id = $2 FOR UPDATE`, itemID, id).
			Scan(&item.ID, &item.Text, &item.Done); err != nil {
			return notFound(err)
		}
		oldText, oldDone := item.Text, item.Done
		if p.Text != nil {
			item.Text = *p.Text
		}
		if p.Done != nil {
			item.Done = *p.Done
		}
		if item.Text == oldText && item.Done == oldDone {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE ticket_checklist_items SET text = $2, done = $3 WHERE id = $1`,
			itemID, item.Text, item.Done); err != nil {
			return err
		}
		switch {
		case item.Text != oldText:
			return checklistEvent(ctx, tx, id, actorID, "renamed: "+oldText+" -> "+item.Text)
		case item.Done:
			return checklistEvent(ctx, tx, id, actorID, "checked: "+item.Text)
		default:
			return checklistEvent(ctx, tx, id, actorID, "unchecked: "+item.Text)
		}
	})
	return item, err
}

// DeleteChecklistItem removes a checklist step.
func (s *Store) DeleteChecklistItem(ctx context.Context, projectID, number, actorID, itemID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		id, err := ticketID(ctx, tx, projectID, number)
		if err != nil {
			return err
		}
		var text string
		if err := tx.QueryRow(ctx,
			`DELETE FROM ticket_checklist_items WHERE id = $1 AND ticket_id = $2 RETURNING text`, itemID, id).Scan(&text); err != nil {
			return notFound(err)
		}
		return checklistEvent(ctx, tx, id, actorID, "removed: "+text)
	})
}

// ---- Saved filters (FR-60) ---------------------------------------------

// ListSavedFilters returns the caller's own filters and the project's shared
// ones, personal first.
func (s *Store) ListSavedFilters(ctx context.Context, projectID, userID int64) ([]domain.SavedFilter, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.name, f.shared, u.id, u.name, f.params
		FROM saved_filters f JOIN users u ON u.id = f.owner_id
		WHERE f.project_id = $1 AND (f.owner_id = $2 OR f.shared)
		ORDER BY (f.owner_id = $2) DESC, lower(f.name)`, projectID, userID)
	if err != nil {
		return nil, fmt.Errorf("list saved filters: %w", err)
	}
	defer rows.Close()
	out := []domain.SavedFilter{}
	for rows.Next() {
		var f domain.SavedFilter
		var raw []byte
		if err := rows.Scan(&f.ID, &f.Name, &f.Shared, &f.Owner.ID, &f.Owner.Name, &raw); err != nil {
			return nil, fmt.Errorf("scan saved filter: %w", err)
		}
		if err := json.Unmarshal(raw, &f.Params); err != nil {
			return nil, fmt.Errorf("decode filter params: %w", err)
		}
		f.Mine = f.Owner.ID == userID
		out = append(out, f)
	}
	return out, rows.Err()
}

// CreateSavedFilter stores a filter. ErrConflict if the owner already has one
// with that name in the project.
func (s *Store) CreateSavedFilter(ctx context.Context, orgID, projectID, ownerID int64, name string, shared bool, params map[string]string) (domain.SavedFilter, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return domain.SavedFilter{}, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `
		INSERT INTO saved_filters (org_id, project_id, owner_id, name, shared, params)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, orgID, projectID, ownerID, name, shared, raw).Scan(&id)
	if isUnique(err) {
		return domain.SavedFilter{}, ErrConflict
	}
	if err != nil {
		return domain.SavedFilter{}, fmt.Errorf("create saved filter: %w", err)
	}
	filters, err := s.ListSavedFilters(ctx, projectID, ownerID)
	if err != nil {
		return domain.SavedFilter{}, err
	}
	for _, f := range filters {
		if f.ID == id {
			return f, nil
		}
	}
	return domain.SavedFilter{}, ErrNotFound
}

// SavedFilterOwner returns who owns a saved filter, whether it is shared, and
// which project it belongs to. Filters that others keep private are not found.
func (s *Store) SavedFilterOwner(ctx context.Context, orgID, filterID, viewerID int64) (ownerID int64, shared bool, projectID int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT owner_id, shared, project_id FROM saved_filters
		WHERE id = $1 AND org_id = $2 AND (owner_id = $3 OR shared)`, filterID, orgID, viewerID).Scan(&ownerID, &shared, &projectID)
	return ownerID, shared, projectID, notFound(err)
}

// DeleteSavedFilter removes a saved filter.
func (s *Store) DeleteSavedFilter(ctx context.Context, orgID, filterID int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM saved_filters WHERE id = $1 AND org_id = $2`, filterID, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

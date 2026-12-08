package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// Board view limits: each column returns at most BoardColumnCap cards, and
// columns of done statuses only show tickets resolved in the last DoneWindowDays
// so a long-running board stays usable (as in Jira).
const (
	BoardColumnCap = 100
	DoneWindowDays = 14
)

// createDefaultBoard makes a board with one column per status. A kanban board
// leaves out the first status (the backlog stage, which its backlog view shows
// instead); a scrum board shows every status, since its backlog is not a stage.
func createDefaultBoard(ctx context.Context, q querier, orgID, projectID int64, name, kind string) (int64, error) {
	var boardID int64
	err := q.QueryRow(ctx, `
		INSERT INTO boards (org_id, project_id, name, type) VALUES ($1, $2, $3, $4) RETURNING id`,
		orgID, projectID, name, kind).Scan(&boardID)
	if isUnique(err) {
		return 0, ErrConflict
	}
	if err != nil {
		return 0, fmt.Errorf("insert board: %w", err)
	}
	wf, err := loadWorkflow(ctx, q, projectID)
	if err != nil {
		return 0, err
	}
	position := 0
	for i, st := range wf.Statuses {
		if i == 0 && kind == domain.BoardKanban {
			continue
		}
		var colID int64
		if err := q.QueryRow(ctx,
			`INSERT INTO board_columns (board_id, name, position) VALUES ($1, $2, $3) RETURNING id`,
			boardID, st.Name, position).Scan(&colID); err != nil {
			return 0, fmt.Errorf("insert column: %w", err)
		}
		if _, err := q.Exec(ctx,
			`INSERT INTO column_statuses (board_id, column_id, status_id) VALUES ($1, $2, $3)`,
			boardID, colID, st.ID); err != nil {
			return 0, fmt.Errorf("map status: %w", err)
		}
		position++
	}
	return boardID, nil
}

// loadBoard reads a board and its columns. orgID scopes the lookup.
func loadBoard(ctx context.Context, q querier, orgID, boardID int64) (domain.Board, error) {
	var b domain.Board
	err := q.QueryRow(ctx, `
		SELECT b.id, b.project_id, p.key, b.name, b.type
		FROM boards b JOIN projects p ON p.id = b.project_id
		WHERE b.id = $1 AND b.org_id = $2`, boardID, orgID).Scan(&b.ID, &b.ProjectID, &b.ProjectKey, &b.Name, &b.Type)
	if err != nil {
		return b, notFound(err)
	}
	b.CycleStatusIDs = []int64{}
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(array_agg(cs.status_id ORDER BY st.position, st.id), '{}')
		FROM board_cycle_statuses cs JOIN statuses st ON st.id = cs.status_id
		WHERE cs.board_id = $1`, boardID).Scan(&b.CycleStatusIDs); err != nil {
		return b, fmt.Errorf("load cycle statuses: %w", err)
	}
	b.Columns = []domain.BoardColumn{}
	rows, err := q.Query(ctx, `
		SELECT c.id, c.name, c.position, c.wip_limit,
		       COALESCE((SELECT array_agg(cs.status_id ORDER BY st.position, st.id)
		                 FROM column_statuses cs JOIN statuses st ON st.id = cs.status_id
		                 WHERE cs.column_id = c.id), '{}')
		FROM board_columns c WHERE c.board_id = $1 ORDER BY c.position, c.id`, boardID)
	if err != nil {
		return b, fmt.Errorf("load columns: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c domain.BoardColumn
		if err := rows.Scan(&c.ID, &c.Name, &c.Position, &c.WIPLimit, &c.StatusIDs); err != nil {
			return b, fmt.Errorf("scan column: %w", err)
		}
		b.Columns = append(b.Columns, c)
	}
	return b, rows.Err()
}

// GetBoard returns a board with its columns.
func (s *Store) GetBoard(ctx context.Context, orgID, boardID int64) (domain.Board, error) {
	return loadBoard(ctx, s.pool, orgID, boardID)
}

// ListBoards returns the project's boards, oldest first.
func (s *Store) ListBoards(ctx context.Context, orgID, projectID int64) ([]domain.Board, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id FROM boards WHERE org_id = $1 AND project_id = $2 ORDER BY id`, orgID, projectID)
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []domain.Board{}
	for _, id := range ids {
		b, err := loadBoard(ctx, s.pool, orgID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// CreateBoard adds a board of the given kind (kanban or scrum) with the default
// columns. ErrConflict if the project already has a board with that name.
func (s *Store) CreateBoard(ctx context.Context, orgID, projectID int64, name, kind string) (domain.Board, error) {
	var id int64
	err := s.inTx(ctx, func(tx txn) error {
		var err error
		id, err = createDefaultBoard(ctx, tx, orgID, projectID, name, kind)
		return err
	})
	if err != nil {
		return domain.Board{}, err
	}
	return s.GetBoard(ctx, orgID, id)
}

// RenameBoard changes a board's name.
func (s *Store) RenameBoard(ctx context.Context, orgID, boardID int64, name string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE boards SET name = $3 WHERE id = $1 AND org_id = $2`, boardID, orgID, name)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("rename board: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteBoard removes a board. A project keeps at least one board.
func (s *Store) DeleteBoard(ctx context.Context, orgID, boardID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		var projectID int64
		if err := tx.QueryRow(ctx,
			`SELECT project_id FROM boards WHERE id = $1 AND org_id = $2 FOR UPDATE`, boardID, orgID).Scan(&projectID); err != nil {
			return notFound(err)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boards WHERE project_id = $1`, projectID).Scan(&n); err != nil {
			return err
		}
		if n <= 1 {
			return invalidf("a project must keep at least one board")
		}
		_, err := tx.Exec(ctx, `DELETE FROM boards WHERE id = $1`, boardID)
		return err
	})
}

// ColumnInput describes one column in a board configuration. ID is nil for a
// new column.
type ColumnInput struct {
	ID        *int64
	Name      string
	WIPLimit  *int
	StatusIDs []int64
}

// SetBoardColumns replaces the board's columns: it reorders, renames, sets WIP
// limits, and maps statuses. Columns omitted from cols are deleted. Every
// column maps at least one status and no status sits in two columns; statuses
// left unmapped form the board's backlog.
func (s *Store) SetBoardColumns(ctx context.Context, orgID, boardID int64, cols []ColumnInput) (domain.Board, error) {
	err := s.inTx(ctx, func(tx txn) error {
		var projectID int64
		if err := tx.QueryRow(ctx,
			`SELECT project_id FROM boards WHERE id = $1 AND org_id = $2 FOR UPDATE`, boardID, orgID).Scan(&projectID); err != nil {
			return notFound(err)
		}
		if len(cols) > domain.MaxColumns {
			return invalidf("a board can have at most %d columns", domain.MaxColumns)
		}
		wf, err := loadWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		validStatus := map[int64]bool{}
		for _, st := range wf.Statuses {
			validStatus[st.ID] = true
		}
		existing := map[int64]bool{}
		rows, err := tx.Query(ctx, `SELECT id FROM board_columns WHERE board_id = $1`, boardID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			existing[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		mapped := map[int64]bool{}
		keep := map[int64]bool{}
		for _, c := range cols {
			if strings.TrimSpace(c.Name) == "" {
				return invalidf("every column needs a name")
			}
			if c.WIPLimit != nil && (*c.WIPLimit < 1 || *c.WIPLimit > domain.MaxWIPLimit) {
				return invalidf("a WIP limit must be between 1 and %d", domain.MaxWIPLimit)
			}
			if len(c.StatusIDs) == 0 {
				return invalidf("column %q needs at least one status", c.Name)
			}
			for _, id := range c.StatusIDs {
				if !validStatus[id] {
					return invalidf("status %d is not in this project's workflow", id)
				}
				if mapped[id] {
					return invalidf("a status can be in only one column")
				}
				mapped[id] = true
			}
			if c.ID != nil {
				if !existing[*c.ID] {
					return invalidf("column %d does not belong to this board", *c.ID)
				}
				if keep[*c.ID] {
					return invalidf("column %d is listed twice", *c.ID)
				}
				keep[*c.ID] = true
			}
		}

		if _, err := tx.Exec(ctx, `DELETE FROM column_statuses WHERE board_id = $1`, boardID); err != nil {
			return err
		}
		for id := range existing {
			if !keep[id] {
				if _, err := tx.Exec(ctx, `DELETE FROM board_columns WHERE id = $1`, id); err != nil {
					return err
				}
			}
		}
		for i, c := range cols {
			var colID int64
			if c.ID != nil {
				colID = *c.ID
				if _, err := tx.Exec(ctx,
					`UPDATE board_columns SET name = $2, position = $3, wip_limit = $4 WHERE id = $1`,
					colID, strings.TrimSpace(c.Name), i, c.WIPLimit); err != nil {
					return err
				}
			} else if err := tx.QueryRow(ctx, `
				INSERT INTO board_columns (board_id, name, position, wip_limit) VALUES ($1, $2, $3, $4) RETURNING id`,
				boardID, strings.TrimSpace(c.Name), i, c.WIPLimit).Scan(&colID); err != nil {
				return err
			}
			for _, sid := range c.StatusIDs {
				if _, err := tx.Exec(ctx,
					`INSERT INTO column_statuses (board_id, column_id, status_id) VALUES ($1, $2, $3)`,
					boardID, colID, sid); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return domain.Board{}, err
	}
	return s.GetBoard(ctx, orgID, boardID)
}

const priorityRank = `CASE t.priority WHEN 'highest' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END`

// BoardView returns the board with each column's cards. Cards are ordered by
// priority, then most recently updated. WIP counts ignore the filter so the
// warning does not change as people filter the board.
func (s *Store) BoardView(ctx context.Context, orgID, boardID int64, f TicketFilter) (domain.BoardView, error) {
	board, err := loadBoard(ctx, s.pool, orgID, boardID)
	if err != nil {
		return domain.BoardView{}, err
	}
	view := domain.BoardView{Board: board, Columns: make([]domain.BoardColumnView, len(board.Columns))}
	index := map[int64]int{}
	for i, c := range board.Columns {
		view.Columns[i] = domain.BoardColumnView{BoardColumn: c, Tickets: []domain.Ticket{}}
		index[c.ID] = i
	}

	// A scrum board shows only the active sprint (FR-26); with none running it is empty.
	scrum := board.Type == domain.BoardScrum
	var sprintID *int64
	if scrum {
		active, err := activeSprint(ctx, s.pool, orgID, board.ProjectID)
		if err != nil {
			return view, err
		}
		view.Sprint = active
		if err := s.pool.QueryRow(ctx, `
			SELECT count(*) FROM tickets t
			WHERE t.project_id = $1 AND t.sprint_id IS NULL AND t.resolved_at IS NULL AND t.type <> 'epic'`,
			board.ProjectID).Scan(&view.BacklogCount); err != nil {
			return view, fmt.Errorf("backlog count: %w", err)
		}
		if active == nil {
			return view, nil
		}
		sprintID = &active.ID
	}

	rows, err := s.pool.Query(ctx, `
		SELECT cs.column_id, count(*)
		FROM tickets t JOIN column_statuses cs ON cs.status_id = t.status_id AND cs.board_id = $1
		WHERE t.project_id = $2 AND ($3::bigint IS NULL OR t.sprint_id = $3)
		GROUP BY cs.column_id`, boardID, board.ProjectID, sprintID)
	if err != nil {
		return view, fmt.Errorf("wip counts: %w", err)
	}
	for rows.Next() {
		var colID int64
		var n int
		if err := rows.Scan(&colID, &n); err != nil {
			rows.Close()
			return view, err
		}
		if i, ok := index[colID]; ok {
			view.Columns[i].WIPCount = n
			if lim := view.Columns[i].WIPLimit; lim != nil && n > *lim {
				view.Columns[i].WIPExceeded = true
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return view, err
	}

	if !scrum {
		if err := s.pool.QueryRow(ctx, `
			SELECT count(*) FROM tickets t
			WHERE t.project_id = $1
			  AND NOT EXISTS (SELECT 1 FROM column_statuses cs WHERE cs.board_id = $2 AND cs.status_id = t.status_id)`,
			board.ProjectID, boardID).Scan(&view.BacklogCount); err != nil {
			return view, fmt.Errorf("backlog count: %w", err)
		}
	}

	f.After, f.Limit = 0, 0
	base := []string{"t.project_id = $2"}
	if scrum {
		f.SprintID = *sprintID // every ticket of the sprint shows, however long ago it finished
	} else {
		// resolved_at is set exactly while a ticket is in a done status, so this is "not done,
		// or finished lately" in a form an index can answer without joining statuses.
		base = append(base, fmt.Sprintf("(t.resolved_at IS NULL OR t.resolved_at > now() - interval '%d days')", DoneWindowDays))
	}
	conds, args := f.conditions([]any{boardID, board.ProjectID, BoardColumnCap})
	where := append(base, conds...)
	// Rank on ids alone, then build full cards for the few that are shown. Building a card
	// costs several lookups, and doing it for every ticket in a column before cutting the
	// column to its cap made the board slow in proportion to the project's size.
	q := `SELECT * FROM (SELECT t.id, cs.column_id,
	        row_number() OVER (PARTITION BY cs.column_id ORDER BY ` + priorityRank + `, t.updated_at DESC, t.id DESC) AS rn,
	        count(*) OVER (PARTITION BY cs.column_id) AS total` +
		ticketFrom + `
	      JOIN column_statuses cs ON cs.status_id = t.status_id AND cs.board_id = $1
	      WHERE ` + strings.Join(where, " AND ") + `) r WHERE r.rn <= $3 ORDER BY r.column_id, r.rn`
	crows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return view, fmt.Errorf("board cards: %w", err)
	}
	type placed struct{ id, column, total int64 }
	var order []placed
	var ids []int64
	for crows.Next() {
		var pl placed
		var rn int64
		if err := crows.Scan(&pl.id, &pl.column, &rn, &pl.total); err != nil {
			crows.Close()
			return view, fmt.Errorf("scan card: %w", err)
		}
		order = append(order, pl)
		ids = append(ids, pl.id)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return view, err
	}
	cards := map[int64]domain.Ticket{}
	if len(ids) > 0 {
		trows, err := s.pool.Query(ctx, ticketSelect+` WHERE t.id = ANY($1)`, ids)
		if err != nil {
			return view, fmt.Errorf("board card details: %w", err)
		}
		defer trows.Close()
		for trows.Next() {
			t, err := scanTicket(trows)
			if err != nil {
				return view, fmt.Errorf("scan card: %w", err)
			}
			cards[t.ID] = t
		}
		if err := trows.Err(); err != nil {
			return view, err
		}
	}
	for _, pl := range order {
		if i, ok := index[pl.column]; ok {
			view.Columns[i].Total = int(pl.total)
			view.Columns[i].Tickets = append(view.Columns[i].Tickets, cards[pl.id])
		}
	}
	return view, nil
}

// SetBoardCycleStatuses chooses the statuses whose first entry starts the
// cycle-time clock (FR-55). They must belong to the board's project, and an
// empty list restores the default (every in-progress-category status).
func (s *Store) SetBoardCycleStatuses(ctx context.Context, orgID, boardID int64, statusIDs []int64) (domain.Board, error) {
	err := s.inTx(ctx, func(tx txn) error {
		b, err := loadBoard(ctx, tx, orgID, boardID)
		if err != nil {
			return err
		}
		wf, err := loadWorkflow(ctx, tx, b.ProjectID)
		if err != nil {
			return err
		}
		valid := map[int64]bool{}
		for _, st := range wf.Statuses {
			valid[st.ID] = true
		}
		seen := map[int64]bool{}
		for _, id := range statusIDs {
			if !valid[id] {
				return invalidf("status %d is not in this project's workflow", id)
			}
			if seen[id] {
				return invalidf("status %d is listed twice", id)
			}
			seen[id] = true
		}
		if _, err := tx.Exec(ctx, `DELETE FROM board_cycle_statuses WHERE board_id = $1`, boardID); err != nil {
			return err
		}
		for _, id := range statusIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO board_cycle_statuses (board_id, status_id) VALUES ($1, $2)`, boardID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.Board{}, err
	}
	return loadBoard(ctx, s.pool, orgID, boardID)
}

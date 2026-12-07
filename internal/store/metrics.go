package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
)

// MetricsFilter narrows which tickets the reports look at (FR-35). Epics are
// never included: they hold work, they are not work.
type MetricsFilter struct {
	ProjectIDs []int64 // empty means every project
	TeamID     *int64  // the team that owns the ticket's component
	Types      []string
	// BoardID, with exactly one project, chooses whose cycle-time statuses
	// apply; otherwise each project's oldest board does.
	BoardID *int64
}

// MetricsInput loads the histories the flow reports replay. It reads every
// matching ticket with its status moves and point changes, which is fine at the
// MVP's scale (see docs/02-architecture.md); a rollup table is the next step.
func (s *Store) MetricsInput(ctx context.Context, orgID int64, f MetricsFilter, now time.Time) (metrics.Input, error) {
	in := metrics.Input{Now: now, Statuses: map[int64]metrics.Status{}, CycleStatus: map[int64]bool{}}

	where := []string{"p.org_id = $1", "t.type <> 'epic'"}
	args := []any{orgID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if len(f.ProjectIDs) > 0 {
		where = append(where, "t.project_id = ANY("+arg(f.ProjectIDs)+")")
	}
	if len(f.Types) > 0 {
		where = append(where, "t.type = ANY("+arg(f.Types)+")")
	}
	if f.TeamID != nil {
		where = append(where, "c.owner_team_id = "+arg(*f.TeamID))
	}
	tickets, err := s.loadHistories(ctx, strings.Join(where, " AND "), args)
	if err != nil {
		return in, err
	}
	in.Tickets = tickets

	projects := f.ProjectIDs
	if len(projects) == 0 {
		rows, err := s.pool.Query(ctx, `SELECT id FROM projects WHERE org_id = $1`, orgID)
		if err != nil {
			return in, fmt.Errorf("list projects: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return in, err
			}
			projects = append(projects, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return in, err
		}
	}
	if err := s.loadStatuses(ctx, projects, f.BoardID, &in); err != nil {
		return in, err
	}
	return in, nil
}

// loadStatuses fills in the statuses of the projects and the cycle-time set.
func (s *Store) loadStatuses(ctx context.Context, projects []int64, boardOverride *int64, in *metrics.Input) error {
	type st struct {
		id       int64
		project  int64
		category string
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.name, st.category, st.position, w.project_id
		FROM statuses st JOIN workflows w ON w.id = st.workflow_id
		WHERE w.project_id = ANY($1)`, projects)
	if err != nil {
		return fmt.Errorf("load statuses: %w", err)
	}
	var all []st
	for rows.Next() {
		var m metrics.Status
		var project int64
		if err := rows.Scan(&m.ID, &m.Name, &m.Category, &m.Position, &project); err != nil {
			rows.Close()
			return err
		}
		in.Statuses[m.ID] = m
		all = append(all, st{m.ID, project, m.Category})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Whose configuration governs each project: the chosen board, else its oldest.
	boardOf := map[int64]int64{}
	brows, err := s.pool.Query(ctx, `SELECT project_id, min(id) FROM boards WHERE project_id = ANY($1) GROUP BY project_id`, projects)
	if err != nil {
		return fmt.Errorf("load boards: %w", err)
	}
	for brows.Next() {
		var p, b int64
		if err := brows.Scan(&p, &b); err != nil {
			brows.Close()
			return err
		}
		boardOf[p] = b
	}
	brows.Close()
	if err := brows.Err(); err != nil {
		return err
	}
	if boardOverride != nil && len(projects) == 1 {
		var p int64
		if err := s.pool.QueryRow(ctx, `SELECT project_id FROM boards WHERE id = $1`, *boardOverride).Scan(&p); err == nil && p == projects[0] {
			boardOf[p] = *boardOverride
		}
	}

	configured := map[int64]map[int64]bool{} // board -> statuses
	crows, err := s.pool.Query(ctx, `
		SELECT board_id, status_id FROM board_cycle_statuses WHERE board_id IN (SELECT id FROM boards WHERE project_id = ANY($1))`, projects)
	if err != nil {
		return fmt.Errorf("load cycle statuses: %w", err)
	}
	for crows.Next() {
		var b, id int64
		if err := crows.Scan(&b, &id); err != nil {
			crows.Close()
			return err
		}
		if configured[b] == nil {
			configured[b] = map[int64]bool{}
		}
		configured[b][id] = true
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return err
	}
	for _, x := range all {
		if set := configured[boardOf[x.project]]; len(set) > 0 {
			if set[x.id] {
				in.CycleStatus[x.id] = true
			}
		} else if x.category == string(domain.CategoryInProgress) {
			in.CycleStatus[x.id] = true
		}
	}
	return nil
}

// loadHistories reads tickets matching the condition (over t, p, c, and the
// joined tables below) together with their status moves and point changes.
func (s *Store) loadHistories(ctx context.Context, where string, args []any) ([]metrics.Ticket, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, p.key, t.number, t.title, t.type, c.owner_team_id, COALESCE(tm.name, ''),
		       t.assignee_id, COALESCE(u.name, ''), t.points, t.due_date, t.created_at, t.resolved_at, t.status_id
		FROM tickets t
		JOIN projects p ON p.id = t.project_id
		LEFT JOIN components c ON c.id = t.component_id
		LEFT JOIN teams tm ON tm.id = c.owner_team_id
		LEFT JOIN users u ON u.id = t.assignee_id
		WHERE `+where+` ORDER BY t.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("load tickets: %w", err)
	}
	var out []metrics.Ticket
	index := map[int64]int{}
	var ids []int64
	for rows.Next() {
		var t metrics.Ticket
		var number int64
		var due *time.Time
		if err := rows.Scan(&t.ID, &t.Project, &number, &t.Title, &t.Type, &t.TeamID, &t.Team,
			&t.AssigneeID, &t.Assignee, &t.Points, &due, &t.CreatedAt, &t.ResolvedAt, &t.StatusID); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan ticket: %w", err)
		}
		t.Key = domain.FormatTicketKey(t.Project, number)
		if due != nil {
			d := metrics.Day(*due)
			t.Due = &d
		}
		index[t.ID] = len(out)
		ids = append(ids, t.ID)
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []metrics.Ticket{}, nil
	}

	// Status moves, oldest first. Creating a ticket writes the first one.
	ev, err := s.pool.Query(ctx, `
		SELECT ticket_id, at, to_status_id FROM ticket_events
		WHERE ticket_id = ANY($1) AND type = 'status_changed' AND to_status_id IS NOT NULL
		ORDER BY ticket_id, at, id`, ids)
	if err != nil {
		return nil, fmt.Errorf("load moves: %w", err)
	}
	for ev.Next() {
		var id, status int64
		var at time.Time
		if err := ev.Scan(&id, &at, &status); err != nil {
			ev.Close()
			return nil, err
		}
		t := &out[index[id]]
		t.Moves = append(t.Moves, metrics.Move{At: at, StatusID: status})
	}
	ev.Close()
	if err := ev.Err(); err != nil {
		return nil, err
	}

	pe, err := s.pool.Query(ctx, `
		SELECT ticket_id, at, old_value, new_value FROM ticket_events
		WHERE ticket_id = ANY($1) AND type = 'field_changed' AND field = 'points'
		ORDER BY ticket_id, at, id`, ids)
	if err != nil {
		return nil, fmt.Errorf("load point changes: %w", err)
	}
	for pe.Next() {
		var id int64
		var at time.Time
		var oldV, newV *string
		if err := pe.Scan(&id, &at, &oldV, &newV); err != nil {
			pe.Close()
			return nil, err
		}
		t := &out[index[id]]
		t.PointChanges = append(t.PointChanges, metrics.PointChange{At: at, Old: atoiPtr(oldV), New: atoiPtr(newV)})
	}
	pe.Close()
	return out, pe.Err()
}

func atoiPtr(s *string) *int {
	if s == nil {
		return nil
	}
	n, err := strconv.Atoi(*s)
	if err != nil {
		return nil
	}
	return &n
}

// Deferrals lists the slips (FR-50) of tickets matching the filter whose event
// fell in [from, to], newest first.
func (s *Store) Deferrals(ctx context.Context, orgID int64, f MetricsFilter, from, to time.Time) ([]metrics.Deferral, error) {
	where := []string{"p.org_id = $1", "t.type <> 'epic'", "e.type = 'deferred'", "e.at >= $2", "e.at < $3"}
	args := []any{orgID, from, to.Add(24 * time.Hour)}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if len(f.ProjectIDs) > 0 {
		where = append(where, "t.project_id = ANY("+arg(f.ProjectIDs)+")")
	}
	if len(f.Types) > 0 {
		where = append(where, "t.type = ANY("+arg(f.Types)+")")
	}
	if f.TeamID != nil {
		where = append(where, "c.owner_team_id = "+arg(*f.TeamID))
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, p.key, t.number, t.title, e.field, COALESCE(e.old_value, ''), COALESCE(e.new_value, ''), e.at, u.name
		FROM ticket_events e
		JOIN tickets t ON t.id = e.ticket_id
		JOIN projects p ON p.id = t.project_id
		LEFT JOIN components c ON c.id = t.component_id
		JOIN users u ON u.id = e.actor_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY e.at DESC, e.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list deferrals: %w", err)
	}
	defer rows.Close()
	out := []metrics.Deferral{}
	for rows.Next() {
		var d metrics.Deferral
		var key string
		var number int64
		if err := rows.Scan(&d.TicketID, &key, &number, &d.Title, &d.Field, &d.From, &d.To, &d.At, &d.Actor); err != nil {
			return nil, err
		}
		d.Key = domain.FormatTicketKey(key, number)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SprintProgressInput is what the burndown and burnup replay for one sprint.
type SprintProgressInput struct {
	Window   metrics.SprintWindow
	Members  []metrics.Membership
	Tickets  map[int64]metrics.Ticket
	Statuses map[int64]metrics.Status
}

// SprintProgressInput loads a started sprint's membership and its tickets'
// histories. A sprint that has not started has no progress: ErrNotFound.
func (s *Store) SprintProgressInput(ctx context.Context, orgID, sprintID int64) (SprintProgressInput, domain.Sprint, error) {
	sp, projectID, err := s.GetSprint(ctx, orgID, sprintID)
	if err != nil {
		return SprintProgressInput{}, domain.Sprint{}, err
	}
	if sp.StartedAt == nil {
		return SprintProgressInput{}, sp, invalidf("a sprint that has not started has no progress yet")
	}
	out := SprintProgressInput{
		Window:   metrics.SprintWindow{StartedAt: *sp.StartedAt, EndsOn: sp.EndsOn, ClosedAt: sp.CompletedAt},
		Tickets:  map[int64]metrics.Ticket{},
		Statuses: map[int64]metrics.Status{},
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ticket_id, committed, added_at, removed_at FROM sprint_tickets_snapshot WHERE sprint_id = $1 ORDER BY ticket_id`, sprintID)
	if err != nil {
		return out, sp, fmt.Errorf("load sprint members: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var m metrics.Membership
		var added *time.Time
		if err := rows.Scan(&m.TicketID, &m.Committed, &added, &m.To); err != nil {
			rows.Close()
			return out, sp, err
		}
		m.From = *sp.StartedAt
		if !m.Committed && added != nil {
			m.From = *added
		}
		out.Members = append(out.Members, m)
		ids = append(ids, m.TicketID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, sp, err
	}
	if len(ids) > 0 {
		hs, err := s.loadHistories(ctx, "t.id = ANY($1)", []any{ids})
		if err != nil {
			return out, sp, err
		}
		for _, h := range hs {
			out.Tickets[h.ID] = h
		}
	}
	in := metrics.Input{Statuses: out.Statuses, CycleStatus: map[int64]bool{}}
	if err := s.loadStatuses(ctx, []int64{projectID}, nil, &in); err != nil {
		return out, sp, err
	}
	return out, sp, nil
}

// SprintReportTicket is a ticket as it stood in a sprint.
type SprintReportTicket struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	Points    *int   `json:"points"`
	Committed bool   `json:"committed"`
}

// SprintReport is the FR-57 report: what the sprint committed to, what it
// finished, what was pushed back, and how its scope moved.
type SprintReport struct {
	Sprint     domain.Sprint        `json:"sprint"`
	Completed  []SprintReportTicket `json:"completed"`
	PushedBack []SprintReportTicket `json:"pushed_back"`
	Added      []SprintReportTicket `json:"added"`
	Removed    []SprintReportTicket `json:"removed"`
	// Totals, in points and tickets.
	CompletedPoints  int `json:"completed_points"`
	PushedBackPoints int `json:"pushed_back_points"`
	AddedPoints      int `json:"added_points"`
	RemovedPoints    int `json:"removed_points"`
}

// SprintReport builds the report for a started sprint. Finished and pushed
// back follow the frozen outcome for a closed sprint and the live tickets for a
// running one. "Added" and "removed" are the flagged scope changes.
func (s *Store) SprintReport(ctx context.Context, orgID, sprintID int64) (SprintReport, error) {
	sp, _, err := s.GetSprint(ctx, orgID, sprintID)
	if err != nil {
		return SprintReport{}, err
	}
	if sp.StartedAt == nil {
		return SprintReport{}, invalidf("a sprint that has not started has no report yet")
	}
	closed := sp.State == domain.SprintClosed
	rows, err := s.pool.Query(ctx, `
		SELECT p.key, t.number, t.title, t.type, st.name,
		       CASE WHEN $2 AND sn.removed_at IS NULL THEN sn.points_at_end
		            WHEN sn.removed_at IS NOT NULL THEN COALESCE(t.points, sn.points_at_start)
		            ELSE t.points END,
		       sn.points_at_start, sn.committed, sn.removed_at IS NOT NULL,
		       CASE WHEN $2 THEN COALESCE(sn.completed, false) ELSE t.resolved_at IS NOT NULL END,
		       (NOT sn.committed AND sn.removed_at IS NULL)
		FROM sprint_tickets_snapshot sn
		JOIN tickets t ON t.id = sn.ticket_id
		JOIN projects p ON p.id = t.project_id
		JOIN statuses st ON st.id = t.status_id
		WHERE sn.sprint_id = $1
		ORDER BY t.rank, t.id`, sprintID, closed)
	if err != nil {
		return SprintReport{}, fmt.Errorf("sprint report: %w", err)
	}
	defer rows.Close()
	rep := SprintReport{Sprint: sp, Completed: []SprintReportTicket{}, PushedBack: []SprintReportTicket{}, Added: []SprintReportTicket{}, Removed: []SprintReportTicket{}}
	for rows.Next() {
		var key, status string
		var number int64
		var t SprintReportTicket
		var pointsNow, atStart *int
		var removed, completed, addedLate bool
		if err := rows.Scan(&key, &number, &t.Title, &t.Type, &status, &pointsNow, &atStart, &t.Committed, &removed, &completed, &addedLate); err != nil {
			return rep, err
		}
		t.Key, t.Status, t.Points = domain.FormatTicketKey(key, number), status, pointsNow
		if t.Points == nil {
			t.Points = atStart
		}
		pts := 0
		if t.Points != nil {
			pts = *t.Points
		}
		switch {
		case removed:
			rep.Removed = append(rep.Removed, t)
			rep.RemovedPoints += pts
		case completed:
			rep.Completed = append(rep.Completed, t)
			rep.CompletedPoints += pts
		default:
			rep.PushedBack = append(rep.PushedBack, t)
			rep.PushedBackPoints += pts
		}
		if addedLate {
			rep.Added = append(rep.Added, t)
			rep.AddedPoints += pts
		}
	}
	return rep, rows.Err()
}

// EpicReport is the FR-56 report for one epic: its progress and its work.
type EpicReport struct {
	domain.EpicProgress
	Children []EpicChild  `json:"children"`
	ByStatus []EpicStatus `json:"by_status"`
}

// EpicChild is one ticket under an epic.
type EpicChild struct {
	Key      string           `json:"key"`
	Title    string           `json:"title"`
	Type     string           `json:"type"`
	Status   domain.StatusRef `json:"status"`
	Points   *int             `json:"points"`
	Done     bool             `json:"done"`
	Assignee string           `json:"assignee"`
	Sprint   string           `json:"sprint"`
}

// EpicStatus counts an epic's work in one status.
type EpicStatus struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
	Points int    `json:"points"`
}

// EpicReport reports on the epic with the given number. ErrNotFound if the
// ticket does not exist or is not an epic.
func (s *Store) EpicReport(ctx context.Context, projectID, number int64) (EpicReport, error) {
	var rep EpicReport
	var epicID int64
	var typ string
	err := s.pool.QueryRow(ctx, `SELECT id, type FROM tickets WHERE project_id = $1 AND number = $2`, projectID, number).Scan(&epicID, &typ)
	if err != nil {
		return rep, notFound(err)
	}
	if typ != string(domain.TypeEpic) {
		return rep, ErrNotFound
	}
	all, err := s.ListEpics(ctx, projectID)
	if err != nil {
		return rep, err
	}
	var key string
	if err := s.pool.QueryRow(ctx, `SELECT key FROM projects WHERE id = $1`, projectID).Scan(&key); err != nil {
		return rep, err
	}
	want := domain.FormatTicketKey(key, number)
	for _, e := range all {
		if e.Key == want {
			rep.EpicProgress = e
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT t.number, t.title, t.type, st.id, st.name, st.category, t.points, t.resolved_at IS NOT NULL,
		       COALESCE(u.name, ''), COALESCE(sp.name, '')
		FROM tickets t
		JOIN statuses st ON st.id = t.status_id
		LEFT JOIN users u ON u.id = t.assignee_id
		LEFT JOIN sprints sp ON sp.id = t.sprint_id
		WHERE t.parent_id = $1
		ORDER BY st.position, t.rank, t.id`, epicID)
	if err != nil {
		return rep, fmt.Errorf("epic children: %w", err)
	}
	defer rows.Close()
	rep.Children = []EpicChild{}
	rep.ByStatus = []EpicStatus{}
	at := map[string]int{}
	for rows.Next() {
		var c EpicChild
		var n int64
		if err := rows.Scan(&n, &c.Title, &c.Type, &c.Status.ID, &c.Status.Name, &c.Status.Category, &c.Points, &c.Done, &c.Assignee, &c.Sprint); err != nil {
			return rep, err
		}
		c.Key = domain.FormatTicketKey(key, n)
		rep.Children = append(rep.Children, c)
		i, seen := at[c.Status.Name]
		if !seen {
			i = len(rep.ByStatus)
			at[c.Status.Name] = i
			rep.ByStatus = append(rep.ByStatus, EpicStatus{Status: c.Status.Name})
		}
		rep.ByStatus[i].Count++
		if c.Points != nil {
			rep.ByStatus[i].Points += *c.Points
		}
	}
	return rep, rows.Err()
}

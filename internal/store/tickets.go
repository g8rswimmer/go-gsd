package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// ticketCols and ticketFrom are the shared SELECT for tickets, joined with
// everything the API embeds. Callers append a WHERE clause.
const ticketCols = `t.id, p.key, t.number, t.type, t.title, t.description, t.priority,
       t.status_id, s.name, s.category,
       t.assignee_id, a.name, t.reporter_id, r.name,
       pt.number, t.points, t.created_at, t.updated_at, t.resolved_at,
       COALESCE((SELECT array_agg(l.label ORDER BY l.label) FROM ticket_labels l WHERE l.ticket_id = t.id), '{}'),
       t.due_date, cp.id, cp.name, ct.id, ct.name,
       COALESCE((SELECT max(e.at) FROM ticket_events e WHERE e.ticket_id = t.id AND e.type = 'status_changed'), t.created_at),
       COALESCE((SELECT json_agg(json_build_object('id', c.id, 'text', c.text, 'done', c.done) ORDER BY c.position, c.id)
                 FROM ticket_checklist_items c WHERE c.ticket_id = t.id), '[]'::json),
       t.rank, t.sprint_id, sp.name, sp.state,
       CASE WHEN sn.ticket_id IS NULL OR sn.removed_at IS NOT NULL THEN NULL
            WHEN NOT sn.committed THEN 'added'
            WHEN (CASE WHEN sp.state = 'closed' THEN sn.points_at_end ELSE t.points END)
                 IS DISTINCT FROM sn.points_at_start THEN 'repointed' END,
       sn.points_at_start`

const ticketFrom = `
FROM tickets t
JOIN projects p ON p.id = t.project_id
JOIN statuses s ON s.id = t.status_id
JOIN users r ON r.id = t.reporter_id
LEFT JOIN users a ON a.id = t.assignee_id
LEFT JOIN tickets pt ON pt.id = t.parent_id
LEFT JOIN components cp ON cp.id = t.component_id
LEFT JOIN teams ct ON ct.id = cp.owner_team_id
LEFT JOIN sprints sp ON sp.id = t.sprint_id
LEFT JOIN sprint_tickets_snapshot sn ON sn.sprint_id = t.sprint_id AND sn.ticket_id = t.id`

const ticketSelect = "SELECT " + ticketCols + ticketFrom

func scanTicket(r scanner) (domain.Ticket, error) { return scanTicketExtra(r) }

// scanTicketExtra scans a ticketCols row followed by extra destinations.
func scanTicketExtra(r scanner, extra ...any) (domain.Ticket, error) {
	var (
		t             domain.Ticket
		assigneeID    *int64
		assignee      *string
		parentNum     *int64
		due           *time.Time
		compID        *int64
		compName      *string
		teamID        *int64
		teamName      *string
		checklistJSON []byte
		sprintID      *int64
		sprintName    *string
		sprintState   *string
		scopeKind     *string
		scopeFrom     *int
	)
	dest := []any{&t.ID, &t.ProjectKey, &t.Number, &t.Type, &t.Title, &t.Description, &t.Priority,
		&t.Status.ID, &t.Status.Name, &t.Status.Category,
		&assigneeID, &assignee, &t.Reporter.ID, &t.Reporter.Name,
		&parentNum, &t.Points, &t.CreatedAt, &t.UpdatedAt, &t.ResolvedAt, &t.Labels,
		&due, &compID, &compName, &teamID, &teamName, &t.StatusSince, &checklistJSON,
		&t.Rank, &sprintID, &sprintName, &sprintState, &scopeKind, &scopeFrom}
	if err := r.Scan(append(dest, extra...)...); err != nil {
		return t, err
	}
	t.Key = domain.FormatTicketKey(t.ProjectKey, t.Number)
	if assigneeID != nil && assignee != nil {
		t.Assignee = &domain.UserRef{ID: *assigneeID, Name: *assignee}
	}
	if parentNum != nil {
		k := domain.FormatTicketKey(t.ProjectKey, *parentNum)
		t.ParentKey = &k
	}
	if t.Labels == nil {
		t.Labels = []string{}
	}
	if due != nil {
		d := due.Format("2006-01-02")
		t.DueDate = &d
	}
	if compID != nil && compName != nil {
		t.Component = &domain.ComponentRef{ID: *compID, Name: *compName}
	}
	if teamID != nil && teamName != nil {
		t.Team = &domain.TeamRef{ID: *teamID, Name: *teamName}
	}
	t.Checklist = []domain.ChecklistItem{}
	if err := json.Unmarshal(checklistJSON, &t.Checklist); err != nil {
		return t, fmt.Errorf("decode checklist: %w", err)
	}
	if sprintID != nil && sprintName != nil && sprintState != nil {
		t.Sprint = &domain.SprintRef{ID: *sprintID, Name: *sprintName, State: *sprintState}
	}
	if scopeKind != nil {
		t.ScopeChange = &domain.TicketScope{Kind: *scopeKind}
		if *scopeKind == "repointed" {
			t.ScopeChange.From = scopeFrom
		}
	}
	return t, nil
}

// CreateTicketInput describes a new ticket. Validation of text fields is the
// caller's job; references (assignee, parent, status, component) are checked
// here. When Description is empty or Checklist is nil, the project's template
// for the ticket type fills them in.
type CreateTicketInput struct {
	OrgID       int64
	ProjectID   int64
	ActorID     int64
	Type        domain.TicketType
	Title       string
	Description string
	Priority    domain.Priority
	StatusID    *int64 // nil: the workflow's first status
	AssigneeID  *int64
	ParentKey   *string
	Points      *int
	Labels      []string // already normalized
	DueDate     *string  // YYYY-MM-DD
	ComponentID *int64
	Checklist   *[]string // nil: copy the template's steps; already normalized
	DedupeKey   string    // set by the intake API; empty for everything else
}

// CreateTicket inserts a ticket and its initial history events.
func (s *Store) CreateTicket(ctx context.Context, in CreateTicketInput) (domain.Ticket, error) {
	var created domain.Ticket
	err := s.inTx(ctx, func(tx txn) error {
		var err error
		created, err = createTicket(ctx, tx, in)
		return err
	})
	if err != nil {
		return domain.Ticket{}, err
	}
	return created, nil
}

// createTicket does CreateTicket's work in the caller's transaction.
func createTicket(ctx context.Context, tx txn, in CreateTicketInput) (domain.Ticket, error) {
	statusID, err := resolveInitialStatus(ctx, tx, in.ProjectID, in.StatusID)
	if err != nil {
		return domain.Ticket{}, err
	}
	if err := checkAssignee(ctx, tx, in.OrgID, in.AssigneeID); err != nil {
		return domain.Ticket{}, err
	}
	if err := checkComponent(ctx, tx, in.ProjectID, in.ComponentID); err != nil {
		return domain.Ticket{}, err
	}
	due, err := parseDue(in.DueDate)
	if err != nil {
		return domain.Ticket{}, err
	}
	parentID, err := resolveParent(ctx, tx, in.ProjectID, in.Type, in.ParentKey, 0)
	if err != nil {
		return domain.Ticket{}, err
	}

	description, checklist := in.Description, []string{}
	if in.Checklist != nil {
		checklist = *in.Checklist
	}
	if in.Description == "" || in.Checklist == nil {
		tpl, err := getTemplate(ctx, tx, in.ProjectID, in.Type)
		if err != nil {
			return domain.Ticket{}, err
		}
		if tpl != nil {
			if in.Description == "" {
				description = tpl.Body
			}
			if in.Checklist == nil {
				checklist = tpl.Checklist
			}
		}
	}

	var number int64
	if err := tx.QueryRow(ctx, `
			UPDATE projects SET next_ticket_num = next_ticket_num + 1
			WHERE id = $1 RETURNING next_ticket_num - 1`, in.ProjectID).Scan(&number); err != nil {
		return domain.Ticket{}, fmt.Errorf("allocate ticket number: %w", notFound(err))
	}

	var id int64
	err = tx.QueryRow(ctx, `
			INSERT INTO tickets (org_id, project_id, number, type, title, description, priority,
			                     status_id, assignee_id, reporter_id, parent_id, points,
			                     due_date, component_id, rank, dedupe_key, resolved_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			        (SELECT COALESCE(max(rank), 0) + $15 FROM tickets WHERE project_id = $2),
			        NULLIF($16, ''),
			        CASE WHEN (SELECT category FROM statuses WHERE id = $8) = 'done' THEN now() END)
			RETURNING id`,
		in.OrgID, in.ProjectID, number, in.Type, in.Title, description, in.Priority,
		statusID, in.AssigneeID, in.ActorID, parentID, in.Points, due, in.ComponentID, domain.RankGap, in.DedupeKey).Scan(&id)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("insert ticket: %w", err)
	}
	for _, l := range in.Labels {
		if _, err := tx.Exec(ctx, `INSERT INTO ticket_labels (ticket_id, label) VALUES ($1, $2)`, id, l); err != nil {
			return domain.Ticket{}, fmt.Errorf("insert label: %w", err)
		}
	}
	for i, text := range checklist {
		if _, err := tx.Exec(ctx,
			`INSERT INTO ticket_checklist_items (ticket_id, position, text) VALUES ($1, $2, $3)`,
			id, i, text); err != nil {
			return domain.Ticket{}, fmt.Errorf("insert checklist item: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
			INSERT INTO ticket_events (ticket_id, actor_id, type, new_value) VALUES ($1, $2, $3, $4)`,
		id, in.ActorID, domain.EventCreated, in.Title); err != nil {
		return domain.Ticket{}, fmt.Errorf("insert created event: %w", err)
	}
	// The initial status is recorded as a transition from nothing so that
	// time-in-status and flow metrics see the ticket's whole life.
	if _, err := tx.Exec(ctx, `
			INSERT INTO ticket_events (ticket_id, actor_id, type, to_status_id) VALUES ($1, $2, $3, $4)`,
		id, in.ActorID, domain.EventStatusChanged, statusID); err != nil {
		return domain.Ticket{}, fmt.Errorf("insert initial status event: %w", err)
	}
	if in.AssigneeID != nil {
		if err := notify(ctx, tx, in.OrgID, []notice{{UserID: *in.AssigneeID, TicketID: id, Type: domain.NotifyAssigned, ActorID: &in.ActorID}}); err != nil {
			return domain.Ticket{}, err
		}
	}

	created, err := scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id = $1`, id))
	return created, err
}

func parseDue(s *string) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	d, err := domain.ValidateDueDate(*s)
	if err != nil {
		return nil, invalidf("%s", err)
	}
	return &d, nil
}

func resolveInitialStatus(ctx context.Context, q querier, projectID int64, requested *int64) (int64, error) {
	if requested == nil {
		var id int64
		err := q.QueryRow(ctx, `
			SELECT st.id FROM statuses st JOIN workflows w ON w.id = st.workflow_id
			WHERE w.project_id = $1 ORDER BY st.position, st.id LIMIT 1`, projectID).Scan(&id)
		if err != nil {
			return 0, fmt.Errorf("initial status: %w", notFound(err))
		}
		return id, nil
	}
	if err := checkStatus(ctx, q, projectID, *requested); err != nil {
		return 0, err
	}
	return *requested, nil
}

func checkStatus(ctx context.Context, q querier, projectID, statusID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM statuses st JOIN workflows w ON w.id = st.workflow_id
		               WHERE st.id = $1 AND w.project_id = $2)`, statusID, projectID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalidf("status %d is not in this project's workflow", statusID)
	}
	return nil
}

func checkAssignee(ctx context.Context, q querier, orgID int64, assigneeID *int64) error {
	if assigneeID == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND org_id = $2)`, *assigneeID, orgID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalidf("assignee %d does not exist", *assigneeID)
	}
	return nil
}

func checkComponent(ctx context.Context, q querier, projectID int64, componentID *int64) error {
	if componentID == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM components WHERE id = $1 AND project_id = $2)`, *componentID, projectID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalidf("component %d does not exist in this project", *componentID)
	}
	return nil
}

// resolveParent validates a parent reference and returns the parent's id, or
// nil when there is none. selfID is the ticket being updated (0 on create).
func resolveParent(ctx context.Context, q querier, projectID int64, typ domain.TicketType, parentKey *string, selfID int64) (*int64, error) {
	if parentKey == nil {
		if typ == domain.TypeSubtask {
			return nil, invalidf("a sub-task requires a parent")
		}
		return nil, nil
	}
	if typ == domain.TypeEpic {
		return nil, invalidf("an epic cannot have a parent")
	}
	pk, num, err := domain.ParseTicketKey(*parentKey)
	if err != nil {
		return nil, invalidf("invalid parent key %q", *parentKey)
	}
	var id int64
	var ptype domain.TicketType
	err = q.QueryRow(ctx, `
		SELECT t.id, t.type FROM tickets t JOIN projects p ON p.id = t.project_id
		WHERE t.project_id = $1 AND p.key = $2 AND t.number = $3`, projectID, pk, num).Scan(&id, &ptype)
	if err != nil {
		if notFound(err) == ErrNotFound {
			return nil, invalidf("parent %s does not exist in this project", *parentKey)
		}
		return nil, err
	}
	if id == selfID {
		return nil, invalidf("a ticket cannot be its own parent")
	}
	if ptype == domain.TypeSubtask {
		return nil, invalidf("a sub-task cannot be a parent")
	}
	if typ == domain.TypeSubtask && ptype == domain.TypeEpic {
		return nil, invalidf("a sub-task must belong to a story, task, or bug, not an epic")
	}
	return &id, nil
}

// GetTicket returns ticket number in the project.
func (s *Store) GetTicket(ctx context.Context, projectID, number int64) (domain.Ticket, error) {
	t, err := scanTicket(s.pool.QueryRow(ctx,
		ticketSelect+` WHERE t.project_id = $1 AND t.number = $2`, projectID, number))
	return t, notFound(err)
}

// TicketFilter narrows ticket queries. Zero values mean no filter.
type TicketFilter struct {
	StatusID    int64
	StatusIDs   []int64 // any of these statuses
	NotOnBoard  int64   // tickets whose status is mapped to no column of this board
	AssigneeID  int64
	Type        domain.TicketType
	Label       string
	Query       string // case-insensitive match on title or description
	ComponentID int64
	SprintID    int64  // tickets in this sprint
	TeamID      int64  // the owning team of the ticket's component
	Epic        int64  // number of an epic in the project: its children and their sub-tasks
	Due         string // overdue, today, week, none, or has
	Today       time.Time
	Resolved    *bool
	After       int64 // cursor: only tickets with number < After
	Limit       int
}

// DueFilters are the accepted values of TicketFilter.Due.
var DueFilters = map[string]bool{"overdue": true, "today": true, "week": true, "none": true, "has": true}

// conditions turns the filter into WHERE conditions on the ticket query
// (aliases from ticketFrom), appending bind values to args.
func (f TicketFilter) conditions(args []any) ([]string, []any) {
	var conds []string
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.StatusID != 0 {
		conds = append(conds, "t.status_id = "+arg(f.StatusID))
	}
	if len(f.StatusIDs) > 0 {
		conds = append(conds, "t.status_id = ANY("+arg(f.StatusIDs)+")")
	}
	if f.NotOnBoard != 0 {
		conds = append(conds, "NOT EXISTS (SELECT 1 FROM column_statuses cs WHERE cs.board_id = "+arg(f.NotOnBoard)+" AND cs.status_id = t.status_id)")
	}
	if f.AssigneeID != 0 {
		conds = append(conds, "t.assignee_id = "+arg(f.AssigneeID))
	}
	if f.Type != "" {
		conds = append(conds, "t.type = "+arg(f.Type))
	}
	if f.Label != "" {
		conds = append(conds, "EXISTS (SELECT 1 FROM ticket_labels fl WHERE fl.ticket_id = t.id AND fl.label = "+arg(f.Label)+")")
	}
	if f.Query != "" {
		n := arg("%" + escapeLike(f.Query) + "%")
		conds = append(conds, `(t.title ILIKE `+n+` ESCAPE '\' OR t.description ILIKE `+n+` ESCAPE '\')`)
	}
	if f.ComponentID != 0 {
		conds = append(conds, "t.component_id = "+arg(f.ComponentID))
	}
	if f.TeamID != 0 {
		conds = append(conds, "cp.owner_team_id = "+arg(f.TeamID))
	}
	if f.SprintID != 0 {
		conds = append(conds, "t.sprint_id = "+arg(f.SprintID))
	}
	if f.Epic != 0 {
		n := arg(f.Epic)
		epic := "(SELECT e.id FROM tickets e WHERE e.project_id = t.project_id AND e.number = " + n + ")"
		conds = append(conds, "(t.parent_id = "+epic+" OR t.parent_id IN (SELECT c.id FROM tickets c WHERE c.parent_id = "+epic+"))")
	}
	if f.Due != "" {
		today := f.Today
		if today.IsZero() {
			today = time.Now().UTC()
		}
		day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
		switch f.Due {
		case "overdue":
			conds = append(conds, "(t.due_date < "+arg(day)+"::date AND t.resolved_at IS NULL)")
		case "today":
			conds = append(conds, "t.due_date = "+arg(day)+"::date")
		case "week":
			n := arg(day)
			conds = append(conds, "t.due_date BETWEEN "+n+"::date AND "+n+"::date + 6")
		case "none":
			conds = append(conds, "t.due_date IS NULL")
		case "has":
			conds = append(conds, "t.due_date IS NOT NULL")
		}
	}
	if f.Resolved != nil {
		if *f.Resolved {
			conds = append(conds, "t.resolved_at IS NOT NULL")
		} else {
			conds = append(conds, "t.resolved_at IS NULL")
		}
	}
	if f.After > 0 {
		conds = append(conds, "t.number < "+arg(f.After))
	}
	return conds, args
}

// ListTickets returns tickets newest first, plus the cursor for the next page
// (0 when there are no more).
func (s *Store) ListTickets(ctx context.Context, projectID int64, f TicketFilter) ([]domain.Ticket, int64, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	conds, args := f.conditions([]any{projectID})
	where := append([]string{"t.project_id = $1"}, conds...)
	args = append(args, f.Limit+1)
	q := ticketSelect + " WHERE " + strings.Join(where, " AND ") +
		" ORDER BY t.number DESC LIMIT $" + strconv.Itoa(len(args))

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list tickets: %w", err)
	}
	defer rows.Close()
	out := []domain.Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan ticket: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(out) > f.Limit {
		out = out[:f.Limit]
		next = out[len(out)-1].Number
	}
	return out, next, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// TicketPatch holds the fields a PATCH may change. Absent fields are left alone.
type TicketPatch struct {
	Title       domain.Optional[string]
	Description domain.Optional[string]
	Type        domain.Optional[domain.TicketType]
	Priority    domain.Optional[domain.Priority]
	AssigneeID  domain.Optional[int64]
	ParentKey   domain.Optional[string]
	Points      domain.Optional[int]
	Labels      domain.Optional[[]string] // already normalized
	DueDate     domain.Optional[string]   // YYYY-MM-DD; null clears
	ComponentID domain.Optional[int64]
}

// UpdateTicket applies patch and records one history event per changed field.
// If ifUnmodifiedSince is non-nil and differs from the ticket's updated_at,
// ErrPrecondition is returned and nothing changes.
func (s *Store) UpdateTicket(ctx context.Context, orgID, projectID, number, actorID int64, patch TicketPatch, ifUnmodifiedSince *time.Time) (domain.Ticket, error) {
	var out domain.Ticket
	err := s.inTx(ctx, func(tx txn) (err error) {
		out, err = updateTicketTx(ctx, tx, orgID, projectID, number, actorID, patch, ifUnmodifiedSince)
		return err
	})
	if err != nil {
		return domain.Ticket{}, err
	}
	return out, nil
}

// updateTicketTx is UpdateTicket inside a transaction the caller owns.
func updateTicketTx(ctx context.Context, tx txn, orgID, projectID, number, actorID int64, patch TicketPatch, ifUnmodifiedSince *time.Time) (domain.Ticket, error) {
	var out domain.Ticket
	err := func() error {
		cur, err := scanTicket(tx.QueryRow(ctx,
			ticketSelect+` WHERE t.project_id = $1 AND t.number = $2 FOR UPDATE OF t`, projectID, number))
		if err != nil {
			return notFound(err)
		}
		if ifUnmodifiedSince != nil && !cur.UpdatedAt.Truncate(time.Microsecond).Equal(ifUnmodifiedSince.Truncate(time.Microsecond)) {
			return ErrPrecondition
		}

		var (
			sets   []string
			args   []any
			events []fieldEvent
			scope  []fieldEvent // re-estimates of tickets in an active sprint (FR-64)
			// due dates moved later (FR-50)
			deferred []fieldEvent
			notices  []notice
		)
		set := func(col string, v any) {
			args = append(args, v)
			sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
		}

		if patch.Title.Set {
			if cur.Title != patch.Title.Value {
				set("title", patch.Title.Value)
				events = append(events, fieldEvent{"title", cur.Title, patch.Title.Value})
			}
		}
		if patch.Description.Set {
			nv := patch.Description.Value // null clears
			if cur.Description != nv {
				set("description", nv)
				events = append(events, fieldEvent{"description", "", ""}) // text omitted: can be long
			}
		}
		newType := cur.Type
		if patch.Type.Set && patch.Type.Value != cur.Type {
			newType = patch.Type.Value
			set("type", newType)
			events = append(events, fieldEvent{"type", string(cur.Type), string(newType)})
		}
		if patch.Priority.Set && patch.Priority.Value != cur.Priority {
			set("priority", patch.Priority.Value)
			events = append(events, fieldEvent{"priority", string(cur.Priority), string(patch.Priority.Value)})
		}
		if patch.AssigneeID.Set {
			var nv *int64
			if patch.AssigneeID.Valid {
				nv = &patch.AssigneeID.Value
			}
			if err := checkAssignee(ctx, tx, orgID, nv); err != nil {
				return err
			}
			if !sameID(cur.Assignee, nv) {
				set("assignee_id", nv)
				events = append(events, fieldEvent{"assignee", idText(cur.Assignee), idPtrText(nv)})
				if nv != nil {
					notices = append(notices, notice{UserID: *nv, TicketID: cur.ID, Type: domain.NotifyAssigned, ActorID: &actorID})
				}
			}
		}

		// Re-validate the parent whenever the parent or the type changes.
		if patch.ParentKey.Set || patch.Type.Set {
			pk := cur.ParentKey
			if patch.ParentKey.Set {
				pk = nil
				if patch.ParentKey.Valid {
					v := patch.ParentKey.Value
					pk = &v
				}
			}
			parentID, err := resolveParent(ctx, tx, projectID, newType, pk, cur.ID)
			if err != nil {
				return err
			}
			if patch.ParentKey.Set && !sameKey(cur.ParentKey, pk) {
				set("parent_id", parentID)
				events = append(events, fieldEvent{"parent", keyText(cur.ParentKey), keyText(pk)})
			}
		}
		if patch.Type.Set && newType != cur.Type {
			if err := checkChildrenCompatible(ctx, tx, cur.ID, newType); err != nil {
				return err
			}
		}

		if patch.Points.Set {
			var nv *int
			if patch.Points.Valid {
				nv = &patch.Points.Value
			}
			if !samePoints(cur.Points, nv) {
				set("points", nv)
				events = append(events, fieldEvent{"points", pointsText(cur.Points), pointsText(nv)})
				if cur.Sprint != nil && cur.Sprint.State == domain.SprintActive {
					scope = append(scope, fieldEvent{"points", pointsText(cur.Points), pointsText(nv)})
				}
			}
		}

		if patch.DueDate.Set {
			var nv *string
			if patch.DueDate.Valid {
				v := patch.DueDate.Value
				nv = &v
			}
			due, err := parseDue(nv)
			if err != nil {
				return err
			}
			if !sameKey(cur.DueDate, nv) {
				set("due_date", due)
				events = append(events, fieldEvent{"due_date", keyText(cur.DueDate), keyText(nv)})
				// ISO dates sort as text: a later date is a deferral. Setting a first
				// due date or clearing one is not.
				if cur.DueDate != nil && nv != nil && *nv > *cur.DueDate {
					deferred = append(deferred, fieldEvent{"due_date", *cur.DueDate, *nv})
				}
			}
		}

		if patch.ComponentID.Set {
			var nv *int64
			if patch.ComponentID.Valid {
				nv = &patch.ComponentID.Value
			}
			if err := checkComponent(ctx, tx, projectID, nv); err != nil {
				return err
			}
			var curID *int64
			if cur.Component != nil {
				curID = &cur.Component.ID
			}
			if !samePtr(curID, nv) {
				set("component_id", nv)
				events = append(events, fieldEvent{"component", idPtrText(curID), idPtrText(nv)})
			}
		}

		if len(sets) > 0 {
			args = append(args, cur.ID)
			if _, err := tx.Exec(ctx,
				"UPDATE tickets SET "+strings.Join(sets, ", ")+", updated_at = now() WHERE id = $"+strconv.Itoa(len(args)),
				args...); err != nil {
				return fmt.Errorf("update ticket: %w", err)
			}
		}

		if patch.Labels.Set {
			nl := patch.Labels.Value
			if !sameStrings(cur.Labels, nl) {
				if _, err := tx.Exec(ctx, `DELETE FROM ticket_labels WHERE ticket_id = $1`, cur.ID); err != nil {
					return fmt.Errorf("clear labels: %w", err)
				}
				for _, l := range nl {
					if _, err := tx.Exec(ctx, `INSERT INTO ticket_labels (ticket_id, label) VALUES ($1, $2)`, cur.ID, l); err != nil {
						return fmt.Errorf("insert label: %w", err)
					}
				}
				events = append(events, fieldEvent{"labels", strings.Join(cur.Labels, ","), strings.Join(nl, ",")})
				if len(sets) == 0 {
					if _, err := tx.Exec(ctx, `UPDATE tickets SET updated_at = now() WHERE id = $1`, cur.ID); err != nil {
						return fmt.Errorf("touch ticket: %w", err)
					}
				}
			}
		}

		for _, e := range events {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value)
				VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''))`,
				cur.ID, actorID, domain.EventFieldChanged, e.field, e.old, e.new); err != nil {
				return fmt.Errorf("insert event: %w", err)
			}
		}

		if err := notify(ctx, tx, orgID, notices); err != nil {
			return err
		}

		for _, e := range deferred {
			if err := deferralEvent(ctx, tx, cur.ID, actorID, 0, e.field, e.old, e.new); err != nil {
				return err
			}
		}

		for _, e := range scope {
			if err := scopeEvent(ctx, tx, cur.ID, actorID, cur.Sprint.ID, e.field, e.old, e.new); err != nil {
				return err
			}
		}

		out, err = scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id = $1`, cur.ID))
		return err
	}()
	return out, err
}

type fieldEvent struct{ field, old, new string }

// deferralEvent records that planned work slipped (FR-50). sprintID is 0 when
// the deferral is not about a sprint.
func deferralEvent(ctx context.Context, q querier, ticketID, actorID, sprintID int64, field, old, new string) error {
	var sprint *int64
	if sprintID != 0 {
		sprint = &sprintID
	}
	_, err := q.Exec(ctx, `
		INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value, sprint_id)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7)`,
		ticketID, actorID, domain.EventDeferred, field, old, new, sprint)
	return err
}

// scopeEvent records a change to an active sprint's scope in a ticket's history.
func scopeEvent(ctx context.Context, q querier, ticketID, actorID, sprintID int64, field, old, new string) error {
	_, err := q.Exec(ctx, `
		INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value, sprint_id)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7)`,
		ticketID, actorID, domain.EventScopeChanged, field, old, new, sprintID)
	return err
}

// checkChildrenCompatible rejects a type change that would leave a ticket's
// existing children invalid: a sub-task cannot have children, and an epic
// cannot have sub-task children.
func checkChildrenCompatible(ctx context.Context, q querier, ticketID int64, newType domain.TicketType) error {
	var bad bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tickets c WHERE c.parent_id = $1
		               AND ($2 = 'sub-task' OR ($2 = 'epic' AND c.type = 'sub-task')))`,
		ticketID, newType).Scan(&bad)
	if err != nil {
		return err
	}
	if bad {
		return invalidf("cannot change type to %s: existing child tickets would become invalid", newType)
	}
	return nil
}

func sameID(a *domain.UserRef, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.ID == *b
}

func samePtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func idText(u *domain.UserRef) string {
	if u == nil {
		return ""
	}
	return strconv.FormatInt(u.ID, 10)
}

func idPtrText(id *int64) string {
	if id == nil {
		return ""
	}
	return strconv.FormatInt(*id, 10)
}

func sameKey(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func keyText(k *string) string {
	if k == nil {
		return ""
	}
	return *k
}

func samePoints(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func pointsText(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TransitionError reports a move the project's workflow does not allow.
type TransitionError struct{ From, To string }

func (e *TransitionError) Error() string {
	return fmt.Sprintf("the workflow does not allow moving a ticket from %q to %q", e.From, e.To)
}

// TransitionTicket moves a ticket to another status of its project's workflow,
// if the workflow allows it (the target is a global target, or a transition
// from the current status exists). Moving into a done-category status sets
// resolved_at; moving out clears it (reopen). Moving to the current status is a
// no-op that records nothing.
func (s *Store) TransitionTicket(ctx context.Context, projectID, number, actorID, toStatusID int64) (domain.Ticket, error) {
	var out domain.Ticket
	err := s.inTx(ctx, func(tx txn) error {
		var id, fromID int64
		err := tx.QueryRow(ctx, `
			SELECT id, status_id FROM tickets WHERE project_id = $1 AND number = $2 FOR UPDATE`,
			projectID, number).Scan(&id, &fromID)
		if err != nil {
			return notFound(err)
		}
		if err := checkStatus(ctx, tx, projectID, toStatusID); err != nil {
			return err
		}
		if fromID != toStatusID {
			wf, err := loadWorkflow(ctx, tx, projectID)
			if err != nil {
				return err
			}
			if !wf.Allows(fromID, toStatusID) {
				return &TransitionError{From: statusName(wf, fromID), To: statusName(wf, toStatusID)}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE tickets SET status_id = $2, updated_at = now(),
				    resolved_at = CASE WHEN (SELECT category FROM statuses WHERE id = $2) = 'done' THEN now() END
				WHERE id = $1`, id, toStatusID); err != nil {
				return fmt.Errorf("update status: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO ticket_events (ticket_id, actor_id, type, from_status_id, to_status_id)
				VALUES ($1, $2, $3, $4, $5)`,
				id, actorID, domain.EventStatusChanged, fromID, toStatusID); err != nil {
				return fmt.Errorf("insert status event: %w", err)
			}
		}
		out, err = scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id = $1`, id))
		return err
	})
	if err != nil {
		return domain.Ticket{}, err
	}
	return out, nil
}

func statusName(wf domain.Workflow, id int64) string {
	for _, st := range wf.Statuses {
		if st.ID == id {
			return st.Name
		}
	}
	return strconv.FormatInt(id, 10)
}

// DeleteTicket removes a ticket and, by cascade, its comments and history.
func (s *Store) DeleteTicket(ctx context.Context, projectID, number int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM tickets WHERE project_id = $1 AND number = $2`, projectID, number)
	if err != nil {
		return fmt.Errorf("delete ticket: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AddComment adds a comment and a history event.
func (s *Store) AddComment(ctx context.Context, projectID, number, authorID int64, body string) (domain.Comment, error) {
	var c domain.Comment
	err := s.inTx(ctx, func(tx txn) error {
		var ticketID, orgID int64
		var assignee, reporter *int64
		if err := tx.QueryRow(ctx, `
			SELECT t.id, p.org_id, t.assignee_id, t.reporter_id
			FROM tickets t JOIN projects p ON p.id = t.project_id
			WHERE t.project_id = $1 AND t.number = $2`, projectID, number).Scan(&ticketID, &orgID, &assignee, &reporter); err != nil {
			return notFound(err)
		}
		err := tx.QueryRow(ctx, `
			WITH ins AS (
				INSERT INTO comments (ticket_id, author_id, body) VALUES ($1, $2, $3)
				RETURNING id, author_id, body, created_at)
			SELECT ins.id, u.id, u.name, ins.body, ins.created_at FROM ins JOIN users u ON u.id = ins.author_id`,
			ticketID, authorID, body).Scan(&c.ID, &c.Author.ID, &c.Author.Name, &c.Body, &c.CreatedAt)
		if err != nil {
			return fmt.Errorf("insert comment: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ticket_events (ticket_id, actor_id, type) VALUES ($1, $2, $3)`,
			ticketID, authorID, domain.EventCommentAdded); err != nil {
			return fmt.Errorf("insert comment event: %w", err)
		}
		ns, err := commentNotices(ctx, tx, orgID, ticketID, authorID, assignee, reporter, body)
		if err != nil {
			return err
		}
		return notify(ctx, tx, orgID, ns)
	})
	if err != nil {
		return domain.Comment{}, err
	}
	return c, nil
}

// ListComments returns a ticket's comments oldest first.
func (s *Store) ListComments(ctx context.Context, projectID, number int64) ([]domain.Comment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, u.id, u.name, c.body, c.created_at
		FROM comments c
		JOIN tickets t ON t.id = c.ticket_id
		JOIN users u ON u.id = c.author_id
		WHERE t.project_id = $1 AND t.number = $2 ORDER BY c.id`, projectID, number)
	if err != nil {
		return nil, fmt.Errorf("list comments: %w", err)
	}
	defer rows.Close()
	out := []domain.Comment{}
	for rows.Next() {
		var c domain.Comment
		if err := rows.Scan(&c.ID, &c.Author.ID, &c.Author.Name, &c.Body, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan comment: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListEvents returns a ticket's history oldest first.
func (s *Store) ListEvents(ctx context.Context, projectID, number int64) ([]domain.Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, u.id, u.name, e.type, COALESCE(e.field, ''), COALESCE(e.old_value, ''), COALESCE(e.new_value, ''),
		       fs.id, fs.name, fs.category, ts.id, ts.name, ts.category, e.at, e.sprint_id
		FROM ticket_events e
		JOIN tickets t ON t.id = e.ticket_id
		JOIN users u ON u.id = e.actor_id
		LEFT JOIN statuses fs ON fs.id = e.from_status_id
		LEFT JOIN statuses ts ON ts.id = e.to_status_id
		WHERE t.project_id = $1 AND t.number = $2
		  AND e.type <> 'deferred' -- report data: the change itself is already here as a field change
		ORDER BY e.id`, projectID, number)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	out := []domain.Event{}
	for rows.Next() {
		var (
			e                  domain.Event
			fID, tID           *int64
			fName, tName       *string
			fCategory, tCatego *domain.StatusCategory
		)
		if err := rows.Scan(&e.ID, &e.Actor.ID, &e.Actor.Name, &e.Type, &e.Field, &e.Old, &e.New,
			&fID, &fName, &fCategory, &tID, &tName, &tCatego, &e.At, &e.Sprint); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		if fID != nil {
			e.From = &domain.StatusRef{ID: *fID, Name: *fName, Category: *fCategory}
		}
		if tID != nil {
			e.To = &domain.StatusRef{ID: *tID, Name: *tName, Category: *tCatego}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ShiftTicketHistory moves a ticket's timestamps (creation, updates, resolution,
// comments, and history) back by d. It exists so the demo seed can give tickets
// a believable past; nothing in the application calls it.
func (s *Store) ShiftTicketHistory(ctx context.Context, projectID, number int64, d time.Duration) error {
	return s.inTx(ctx, func(tx txn) error {
		var id int64
		if err := tx.QueryRow(ctx,
			`SELECT id FROM tickets WHERE project_id = $1 AND number = $2`, projectID, number).Scan(&id); err != nil {
			return notFound(err)
		}
		secs := d.Seconds()
		for _, q := range []string{
			`UPDATE tickets SET created_at = created_at - make_interval(secs => $2),
			                    updated_at = updated_at - make_interval(secs => $2),
			                    resolved_at = resolved_at - make_interval(secs => $2) WHERE id = $1`,
			`UPDATE ticket_events SET at = at - make_interval(secs => $2) WHERE ticket_id = $1`,
			`UPDATE comments SET created_at = created_at - make_interval(secs => $2) WHERE ticket_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, id, secs); err != nil {
				return fmt.Errorf("shift history: %w", err)
			}
		}
		return nil
	})
}

// StampTicket gives a ticket an exact history, for the seed and for tests (a
// real transition would stamp "now"). created is when it was created; moves
// holds one time per status event, in order, the first being the creation
// itself. A resolved ticket's resolved_at becomes its last move. Every other
// event (a sprint change, a comment, a checklist tick) is placed a minute after
// the event before it, and comments a minute after the last move, so the
// history reads in order.
func (s *Store) StampTicket(ctx context.Context, projectID, number int64, created time.Time, moves []time.Time) error {
	return s.inTx(ctx, func(tx txn) error {
		var id int64
		if err := tx.QueryRow(ctx,
			`SELECT id FROM tickets WHERE project_id = $1 AND number = $2`, projectID, number).Scan(&id); err != nil {
			return notFound(err)
		}
		rows, err := tx.Query(ctx, `SELECT id, type FROM ticket_events WHERE ticket_id = $1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		type ev struct {
			id  int64
			typ string
		}
		var evs []ev
		statusEvents := 0
		for rows.Next() {
			var e ev
			if err := rows.Scan(&e.id, &e.typ); err != nil {
				rows.Close()
				return err
			}
			if e.typ == domain.EventStatusChanged {
				statusEvents++
			}
			evs = append(evs, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if statusEvents != len(moves) {
			return fmt.Errorf("stamp ticket: %d status events but %d times", statusEvents, len(moves))
		}
		i, prev := 0, created
		for _, e := range evs {
			at := prev.Add(time.Minute)
			switch e.typ {
			case domain.EventCreated:
				at = created
			case domain.EventStatusChanged:
				at = moves[i]
				i++
			}
			if _, err := tx.Exec(ctx, `UPDATE ticket_events SET at = $2 WHERE id = $1`, e.id, at); err != nil {
				return err
			}
			prev = at
		}
		last := created
		if len(moves) > 0 {
			last = moves[len(moves)-1]
		}
		if _, err := tx.Exec(ctx, `UPDATE comments SET created_at = $2::timestamptz + interval '1 minute' WHERE ticket_id = $1`, id, last); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE tickets SET created_at = $2, updated_at = $3::timestamptz,
			                   resolved_at = CASE WHEN resolved_at IS NOT NULL THEN $3::timestamptz END
			WHERE id = $1`, id, created, last)
		return err
	})
}

// SpreadTicketHistory re-times a ticket so its last status event is at last
// and each earlier one is gap before the next. Like StampTicket it is for the
// seed, when only the shape of the history matters, not exact times.
func (s *Store) SpreadTicketHistory(ctx context.Context, projectID, number int64, last time.Time, gap time.Duration) error {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM ticket_events e JOIN tickets t ON t.id = e.ticket_id
		WHERE t.project_id = $1 AND t.number = $2 AND e.type = 'status_changed'`, projectID, number).Scan(&n)
	if err != nil {
		return err
	}
	moves := make([]time.Time, n)
	for i := range moves {
		moves[i] = last.Add(-time.Duration(n-1-i) * gap)
	}
	created := last
	if n > 0 {
		created = moves[0]
	}
	return s.StampTicket(ctx, projectID, number, created, moves)
}

package store

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// effPoints is a ticket's points as the sprint sees them: frozen at completion
// once the sprint is closed, live before that.
const effPoints = `(CASE WHEN sp.state = 'closed' THEN s.points_at_end ELSE t.points END)`

const sprintFrom = `
FROM sprints sp
LEFT JOIN LATERAL (
    SELECT
        count(*) FILTER (WHERE s.committed)                                                       AS committed_count,
        COALESCE(sum(s.points_at_start) FILTER (WHERE s.committed), 0)                            AS committed_points,
        count(*) FILTER (WHERE s.completed)                                                       AS completed_count,
        COALESCE(sum(s.points_at_end) FILTER (WHERE s.completed), 0)                              AS completed_points,
        count(*) FILTER (WHERE NOT s.committed AND s.removed_at IS NULL)                          AS added_count,
        COALESCE(sum(` + effPoints + `) FILTER (WHERE NOT s.committed AND s.removed_at IS NULL), 0) AS added_points,
        count(*) FILTER (WHERE s.committed AND s.removed_at IS NOT NULL)                          AS removed_count,
        COALESCE(sum(s.points_at_start) FILTER (WHERE s.committed AND s.removed_at IS NOT NULL), 0) AS removed_points,
        count(*) FILTER (WHERE s.committed AND s.removed_at IS NULL
                         AND ` + effPoints + ` IS DISTINCT FROM s.points_at_start)               AS changed_count,
        COALESCE(sum(COALESCE(` + effPoints + `, 0) - COALESCE(s.points_at_start, 0))
                 FILTER (WHERE s.committed AND s.removed_at IS NULL
                         AND ` + effPoints + ` IS DISTINCT FROM s.points_at_start), 0)          AS changed_delta
    FROM sprint_tickets_snapshot s
    -- A closed sprint's points are frozen in the snapshot, so its tickets need not be read at all.
    LEFT JOIN tickets t ON t.id = s.ticket_id AND sp.state <> 'closed'
    WHERE s.sprint_id = sp.id
) sc ON true
LEFT JOIN LATERAL (
    SELECT count(*) AS n, COALESCE(sum(t.points), 0) AS points,
           count(*) FILTER (WHERE t.resolved_at IS NOT NULL) AS done_n,
           COALESCE(sum(t.points) FILTER (WHERE t.resolved_at IS NOT NULL), 0) AS done_points
    FROM tickets t WHERE t.sprint_id = sp.id
) tc ON true`

const sprintCols = `sp.id, sp.project_id, sp.name, sp.goal, sp.state, sp.starts_on, sp.ends_on, sp.started_at, sp.completed_at,
    tc.n, tc.points, tc.done_n, tc.done_points,
    sc.committed_count, sc.committed_points, sc.completed_count, sc.completed_points,
    sc.added_count, sc.added_points, sc.removed_count, sc.removed_points, sc.changed_count, sc.changed_delta`

func scanSprint(r scanner) (domain.Sprint, int64, error) {
	var (
		sp                  domain.Sprint
		projectID           int64
		starts, ends        *time.Time
		committedC, commitP int
		completedC, compP   int
	)
	err := r.Scan(&sp.ID, &projectID, &sp.Name, &sp.Goal, &sp.State, &starts, &ends, &sp.StartedAt, &sp.CompletedAt,
		&sp.TicketCount, &sp.Points, &sp.DoneCount, &sp.DonePoints,
		&committedC, &commitP, &completedC, &compP,
		&sp.Scope.AddedCount, &sp.Scope.AddedPoints, &sp.Scope.RemovedCount, &sp.Scope.RemovedPoints,
		&sp.Scope.ChangedCount, &sp.Scope.ChangedDelta)
	if err != nil {
		return sp, 0, err
	}
	if starts != nil {
		d := starts.Format("2006-01-02")
		sp.StartsOn = &d
	}
	if ends != nil {
		d := ends.Format("2006-01-02")
		sp.EndsOn = &d
	}
	if sp.State != domain.SprintPlanned {
		sp.CommittedCount, sp.CommittedPoints = &committedC, &commitP
	}
	if sp.State == domain.SprintClosed {
		sp.CompletedCount, sp.CompletedPoints = &completedC, &compP
	}
	sp.ScopeChanged = sp.State != domain.SprintPlanned && sp.Scope.Any()
	return sp, projectID, nil
}

func querySprints(ctx context.Context, q querier, where string, args ...any) ([]domain.Sprint, error) {
	rows, err := q.Query(ctx, `SELECT `+sprintCols+sprintFrom+` WHERE `+where+` ORDER BY sp.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query sprints: %w", err)
	}
	defer rows.Close()
	out := []domain.Sprint{}
	for rows.Next() {
		sp, _, err := scanSprint(rows)
		if err != nil {
			return nil, fmt.Errorf("scan sprint: %w", err)
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// ListSprints returns the project's sprints: the active one first, then planned
// ones in creation order, then closed ones, newest first.
func (s *Store) ListSprints(ctx context.Context, orgID, projectID int64) ([]domain.Sprint, error) {
	all, err := querySprints(ctx, s.pool, `sp.org_id = $1 AND sp.project_id = $2`, orgID, projectID)
	if err != nil {
		return nil, err
	}
	var active, planned, closed []domain.Sprint
	for _, sp := range all {
		switch sp.State {
		case domain.SprintActive:
			active = append(active, sp)
		case domain.SprintPlanned:
			planned = append(planned, sp)
		default:
			closed = append([]domain.Sprint{sp}, closed...)
		}
	}
	return append(append(active, planned...), closed...), nil
}

// ActiveSprint returns the project's running sprint, or nil.
func (s *Store) ActiveSprint(ctx context.Context, orgID, projectID int64) (*domain.Sprint, error) {
	return activeSprint(ctx, s.pool, orgID, projectID)
}

func activeSprint(ctx context.Context, q querier, orgID, projectID int64) (*domain.Sprint, error) {
	sps, err := querySprints(ctx, q, `sp.org_id = $1 AND sp.project_id = $2 AND sp.state = 'active'`, orgID, projectID)
	if err != nil || len(sps) == 0 {
		return nil, err
	}
	return &sps[0], nil
}

// GetSprint returns a sprint and the id of the project it belongs to.
func (s *Store) GetSprint(ctx context.Context, orgID, sprintID int64) (domain.Sprint, int64, error) {
	sp, pid, err := scanSprint(s.pool.QueryRow(ctx, `SELECT `+sprintCols+sprintFrom+` WHERE sp.id = $1 AND sp.org_id = $2`, sprintID, orgID))
	return sp, pid, notFound(err)
}

func parseDate(s *string) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", *s)
	if err != nil {
		return nil, invalidf("dates must look like 2026-12-31")
	}
	return &d, nil
}

// CreateSprint adds a planned sprint. ErrConflict if the name is taken.
func (s *Store) CreateSprint(ctx context.Context, orgID, projectID int64, name, goal string, startsOn, endsOn *string) (domain.Sprint, error) {
	if err := domain.ValidateSprintDates(startsOn, endsOn); err != nil {
		return domain.Sprint{}, invalidf("%s", err)
	}
	start, _ := parseDate(startsOn)
	end, _ := parseDate(endsOn)
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sprints (org_id, project_id, name, goal, starts_on, ends_on)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, orgID, projectID, name, goal, start, end).Scan(&id)
	if isUnique(err) {
		return domain.Sprint{}, ErrConflict
	}
	if err != nil {
		return domain.Sprint{}, fmt.Errorf("create sprint: %w", err)
	}
	sp, _, err := s.GetSprint(ctx, orgID, id)
	return sp, err
}

// SprintPatch holds the fields of a sprint that can change.
type SprintPatch struct {
	Name     *string
	Goal     *string
	StartsOn domain.Optional[string] // null clears
	EndsOn   domain.Optional[string]
}

// UpdateSprint edits a planned or active sprint; a closed sprint is history.
func (s *Store) UpdateSprint(ctx context.Context, orgID, sprintID int64, p SprintPatch) (domain.Sprint, error) {
	err := s.inTx(ctx, func(tx txn) error {
		var name, goal, state string
		var starts, ends *time.Time
		if err := tx.QueryRow(ctx,
			`SELECT name, goal, state, starts_on, ends_on FROM sprints WHERE id = $1 AND org_id = $2 FOR UPDATE`, sprintID, orgID).
			Scan(&name, &goal, &state, &starts, &ends); err != nil {
			return notFound(err)
		}
		if state == domain.SprintClosed {
			return invalidf("a completed sprint cannot be edited")
		}
		if p.Name != nil {
			name = *p.Name
		}
		if p.Goal != nil {
			goal = *p.Goal
		}
		if p.StartsOn.Set {
			starts = nil
			if p.StartsOn.Valid {
				d, err := parseDate(&p.StartsOn.Value)
				if err != nil {
					return err
				}
				starts = d
			}
		}
		if p.EndsOn.Set {
			ends = nil
			if p.EndsOn.Valid {
				d, err := parseDate(&p.EndsOn.Value)
				if err != nil {
					return err
				}
				ends = d
			}
		}
		if starts != nil && ends != nil && ends.Before(*starts) {
			return invalidf("a sprint cannot end before it starts")
		}
		if state == domain.SprintActive && ends == nil {
			return invalidf("an active sprint needs an end date")
		}
		_, err := tx.Exec(ctx, `UPDATE sprints SET name = $2, goal = $3, starts_on = $4, ends_on = $5 WHERE id = $1`,
			sprintID, name, goal, starts, ends)
		if isUnique(err) {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return domain.Sprint{}, err
	}
	sp, _, err := s.GetSprint(ctx, orgID, sprintID)
	return sp, err
}

// DeleteSprint removes a planned sprint; its tickets return to the backlog.
func (s *Store) DeleteSprint(ctx context.Context, orgID, sprintID, actorID int64) error {
	return s.inTx(ctx, func(tx txn) error {
		var name, state string
		if err := tx.QueryRow(ctx, `SELECT name, state FROM sprints WHERE id = $1 AND org_id = $2 FOR UPDATE`, sprintID, orgID).
			Scan(&name, &state); err != nil {
			return notFound(err)
		}
		if state != domain.SprintPlanned {
			return invalidf("only a planned sprint can be deleted; an active sprint is completed instead")
		}
		rows, err := tx.Query(ctx, `SELECT id FROM tickets WHERE sprint_id = $1`, sprintID)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := sprintFieldEvent(ctx, tx, id, actorID, name, ""); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE tickets SET sprint_id = NULL WHERE sprint_id = $1`, sprintID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM sprints WHERE id = $1`, sprintID)
		return err
	})
}

// sprintFieldEvent records that a ticket's sprint changed (names, "" for the backlog).
func sprintFieldEvent(ctx context.Context, q querier, ticketID, actorID int64, from, to string) error {
	_, err := q.Exec(ctx, `
		INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value)
		VALUES ($1, $2, $3, 'sprint', NULLIF($4, ''), NULLIF($5, ''))`,
		ticketID, actorID, domain.EventFieldChanged, from, to)
	return err
}

// StartSprint makes a planned sprint the project's active one and freezes what
// it committed to. The sprint needs an end date (given now or set earlier); the
// start date defaults to today. Only one sprint is active at a time.
func (s *Store) StartSprint(ctx context.Context, orgID, sprintID int64, startsOn, endsOn *string) (domain.Sprint, error) {
	err := s.inTx(ctx, func(tx txn) error {
		var projectID int64
		var state string
		var starts, ends *time.Time
		if err := tx.QueryRow(ctx,
			`SELECT project_id, state, starts_on, ends_on FROM sprints WHERE id = $1 AND org_id = $2 FOR UPDATE`, sprintID, orgID).
			Scan(&projectID, &state, &starts, &ends); err != nil {
			return notFound(err)
		}
		if state != domain.SprintPlanned {
			return invalidf("only a planned sprint can be started")
		}
		if d, err := parseDate(startsOn); err != nil {
			return err
		} else if d != nil {
			starts = d
		}
		if d, err := parseDate(endsOn); err != nil {
			return err
		} else if d != nil {
			ends = d
		}
		if ends == nil {
			return invalidf("set an end date before starting the sprint")
		}
		if starts == nil {
			today := time.Now().UTC()
			day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
			starts = &day
		}
		if ends.Before(*starts) {
			return invalidf("a sprint cannot end before it starts")
		}
		var other string
		err := tx.QueryRow(ctx, `SELECT name FROM sprints WHERE project_id = $1 AND state = 'active'`, projectID).Scan(&other)
		if err == nil {
			return invalidf("%q is already active; complete it before starting another sprint", other)
		}
		if notFound(err) != ErrNotFound {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sprints SET state = 'active', starts_on = $2, ends_on = $3, started_at = now() WHERE id = $1`,
			sprintID, starts, ends); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO sprint_tickets_snapshot (sprint_id, ticket_id, committed, points_at_start)
			SELECT $1, t.id, true, t.points FROM tickets t WHERE t.sprint_id = $1`, sprintID)
		return err
	})
	if err != nil {
		return domain.Sprint{}, err
	}
	sp, _, err := s.GetSprint(ctx, orgID, sprintID)
	return sp, err
}

// Carry-over destinations for the unfinished tickets of a completed sprint.
const (
	DestBacklog   = "backlog"
	DestSprint    = "sprint"
	DestNewSprint = "new_sprint"
)

// CompleteDest says where a sprint's unfinished tickets go.
type CompleteDest struct {
	Kind      string // DestBacklog, DestSprint, or DestNewSprint
	SprintID  int64  // for DestSprint: an existing planned sprint
	NewName   string // for DestNewSprint
	NewGoal   string
	NewStarts *string
	NewEnds   *string
}

// CompleteResult reports what completing a sprint did.
type CompleteResult struct {
	Sprint       domain.Sprint
	Destination  *domain.Sprint // the sprint that received unfinished tickets, if any
	CarriedCount int
}

// CompleteSprint closes the active sprint (FR-54): it freezes what finished,
// then moves the unfinished tickets to the backlog, a planned sprint, or a new
// one. Finished tickets stay with the closed sprint as its history. A finished
// ticket that still has unfinished sub-tasks blocks completion.
func (s *Store) CompleteSprint(ctx context.Context, orgID, sprintID, actorID int64, dest CompleteDest) (CompleteResult, error) {
	var destID *int64
	var carried int
	err := s.inTx(ctx, func(tx txn) error {
		var projectID int64
		var name, state string
		if err := tx.QueryRow(ctx, `SELECT project_id, name, state FROM sprints WHERE id = $1 AND org_id = $2 FOR UPDATE`, sprintID, orgID).
			Scan(&projectID, &name, &state); err != nil {
			return notFound(err)
		}
		if state != domain.SprintActive {
			return invalidf("only an active sprint can be completed")
		}

		// Sub-tasks must be finished before their finished parent leaves the sprint.
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT p.number, pr.key
			FROM tickets p
			JOIN projects pr ON pr.id = p.project_id
			JOIN tickets c ON c.parent_id = p.id AND c.type = 'sub-task' AND c.resolved_at IS NULL
			WHERE p.sprint_id = $1 AND p.resolved_at IS NOT NULL
			ORDER BY p.number`, sprintID)
		if err != nil {
			return err
		}
		var blocked []string
		for rows.Next() {
			var n int64
			var key string
			if err := rows.Scan(&n, &key); err != nil {
				rows.Close()
				return err
			}
			blocked = append(blocked, domain.FormatTicketKey(key, n))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(blocked) > 0 {
			return invalidf("finished tickets still have unfinished sub-tasks: %s. Finish the sub-tasks first", strings.Join(blocked, ", "))
		}

		// Resolve the destination.
		var destName string
		switch dest.Kind {
		case DestBacklog, "":
		case DestSprint:
			var dstate string
			if err := tx.QueryRow(ctx, `SELECT name, state FROM sprints WHERE id = $1 AND project_id = $2`, dest.SprintID, projectID).
				Scan(&destName, &dstate); err != nil {
				if notFound(err) == ErrNotFound {
					return invalidf("sprint %d does not exist in this project", dest.SprintID)
				}
				return err
			}
			if dstate != domain.SprintPlanned {
				return invalidf("unfinished tickets can only move to a planned sprint")
			}
			id := dest.SprintID
			destID = &id
		case DestNewSprint:
			if err := domain.ValidateSprintDates(dest.NewStarts, dest.NewEnds); err != nil {
				return invalidf("%s", err)
			}
			start, _ := parseDate(dest.NewStarts)
			end, _ := parseDate(dest.NewEnds)
			var id int64
			err := tx.QueryRow(ctx, `
				INSERT INTO sprints (org_id, project_id, name, goal, starts_on, ends_on)
				VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, orgID, projectID, dest.NewName, dest.NewGoal, start, end).Scan(&id)
			if isUnique(err) {
				return invalidf("a sprint named %q already exists", dest.NewName)
			}
			if err != nil {
				return err
			}
			destID, destName = &id, dest.NewName
		default:
			return invalidf("destination must be backlog, sprint, or new_sprint")
		}

		// Freeze the outcome for every ticket still in the sprint.
		if _, err := tx.Exec(ctx, `
			UPDATE sprint_tickets_snapshot s
			SET points_at_end = t.points, completed = (t.resolved_at IS NOT NULL)
			FROM tickets t
			WHERE s.sprint_id = $1 AND s.removed_at IS NULL AND t.id = s.ticket_id AND t.sprint_id = $1`, sprintID); err != nil {
			return err
		}

		// Move the unfinished tickets out; the finished ones stay as history.
		rows, err = tx.Query(ctx, `SELECT id FROM tickets WHERE sprint_id = $1 AND resolved_at IS NULL`, sprintID)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := sprintFieldEvent(ctx, tx, id, actorID, name, destName); err != nil {
				return err
			}
			if err := deferralEvent(ctx, tx, id, actorID, sprintID, "sprint", name, destName); err != nil {
				return err
			}
		}
		if len(ids) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE tickets SET sprint_id = $2 WHERE sprint_id = $1 AND resolved_at IS NULL`, sprintID, destID); err != nil {
				return err
			}
		}
		carried = len(ids)

		_, err = tx.Exec(ctx, `UPDATE sprints SET state = 'closed', completed_at = now() WHERE id = $1`, sprintID)
		return err
	})
	if err != nil {
		return CompleteResult{}, err
	}
	res := CompleteResult{CarriedCount: carried}
	if res.Sprint, _, err = s.GetSprint(ctx, orgID, sprintID); err != nil {
		return CompleteResult{}, err
	}
	if destID != nil {
		d, _, err := s.GetSprint(ctx, orgID, *destID)
		if err != nil {
			return CompleteResult{}, err
		}
		res.Destination = &d
	}
	return res, nil
}

// ShiftSprintTimes moves a sprint's dates and timestamps back by d. Like
// ShiftTicketHistory it exists for the demo seed only.
func (s *Store) ShiftSprintTimes(ctx context.Context, sprintID int64, d time.Duration) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sprints SET
		    starts_on = starts_on - ($2::int * 1),
		    ends_on = ends_on - ($2::int * 1),
		    started_at = started_at - make_interval(secs => $3),
		    completed_at = completed_at - make_interval(secs => $3),
		    created_at = created_at - make_interval(secs => $3)
		WHERE id = $1`, sprintID, int(d.Hours()/24), d.Seconds())
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE sprint_tickets_snapshot SET
		    added_at = added_at - make_interval(secs => $2),
		    removed_at = removed_at - make_interval(secs => $2)
		WHERE sprint_id = $1`, sprintID, d.Seconds())
	return err
}

// RankInput places a ticket in the ranking and optionally moves it between the
// backlog and sprints. Before and After name the ticket (by number) it should
// sit directly before or after; at most one may be set. With neither, the rank
// is unchanged (a plain move to another list). SprintSet says whether SprintID
// is meaningful: nil moves the ticket to the backlog.
type RankInput struct {
	SprintSet    bool
	SprintID     *int64
	BeforeNumber *int64
	AfterNumber  *int64
}

// RankTicket reorders a ticket and/or moves it between the backlog and sprints
// (FR-21, FR-23). Moving a ticket into or out of the active sprint is a scope
// change (FR-64): it is allowed, recorded, and reflected in the sprint's scope
// summary. Tickets in a completed sprint stay with it. Neither ranking nor
// moving counts as editing the ticket, so neither changes its ETag.
func (s *Store) RankTicket(ctx context.Context, orgID, projectID, number, actorID int64, in RankInput) (domain.Ticket, error) {
	var out domain.Ticket
	err := s.inTx(ctx, func(tx txn) error {
		// Serialize with ticket creation and other ranking in this project.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR UPDATE`, projectID); err != nil {
			return err
		}
		cur, err := scanTicket(tx.QueryRow(ctx,
			ticketSelect+` WHERE t.project_id = $1 AND t.number = $2 FOR UPDATE OF t`, projectID, number))
		if err != nil {
			return notFound(err)
		}
		if in.BeforeNumber != nil && in.AfterNumber != nil {
			return invalidf("give either before or after, not both")
		}

		// Where does it go?
		var target *domain.SprintRef
		changed := false
		if in.SprintSet {
			if in.SprintID != nil {
				var sp domain.SprintRef
				err := tx.QueryRow(ctx, `SELECT id, name, state FROM sprints WHERE id = $1 AND project_id = $2`, *in.SprintID, projectID).
					Scan(&sp.ID, &sp.Name, &sp.State)
				if err != nil {
					if notFound(err) == ErrNotFound {
						return invalidf("sprint %d does not exist in this project", *in.SprintID)
					}
					return err
				}
				if sp.State == domain.SprintClosed {
					return invalidf("a completed sprint cannot take new tickets")
				}
				target = &sp
			}
			changed = (cur.Sprint == nil) != (target == nil) || (cur.Sprint != nil && target != nil && cur.Sprint.ID != target.ID)
		}
		if changed && cur.Sprint != nil && cur.Sprint.State == domain.SprintClosed {
			return invalidf("tickets in a completed sprint stay with it")
		}

		// Where in the order?
		newRank := cur.Rank
		if in.BeforeNumber != nil || in.AfterNumber != nil {
			n := in.BeforeNumber
			if n == nil {
				n = in.AfterNumber
			}
			if *n == number {
				return invalidf("a ticket cannot be placed relative to itself")
			}
			newRank, err = placeRank(ctx, tx, projectID, cur.ID, *n, in.BeforeNumber != nil)
			if err != nil {
				return err
			}
		}

		var targetID *int64
		if in.SprintSet {
			if target != nil {
				targetID = &target.ID
			}
		} else if cur.Sprint != nil {
			targetID = &cur.Sprint.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE tickets SET rank = $2, sprint_id = $3 WHERE id = $1`, cur.ID, newRank, targetID); err != nil {
			return err
		}

		if changed {
			from, to := "", ""
			if cur.Sprint != nil {
				from = cur.Sprint.Name
			}
			if target != nil {
				to = target.Name
			}
			if err := sprintFieldEvent(ctx, tx, cur.ID, actorID, from, to); err != nil {
				return err
			}
			if cur.Sprint != nil && cur.Sprint.State == domain.SprintActive {
				if _, err := tx.Exec(ctx, `
					UPDATE sprint_tickets_snapshot SET removed_at = now() WHERE sprint_id = $1 AND ticket_id = $2`,
					cur.Sprint.ID, cur.ID); err != nil {
					return err
				}
				if err := scopeEvent(ctx, tx, cur.ID, actorID, cur.Sprint.ID, "removed", pointsText(cur.Points), ""); err != nil {
					return err
				}
				if cur.ResolvedAt == nil {
					if err := deferralEvent(ctx, tx, cur.ID, actorID, cur.Sprint.ID, "sprint", cur.Sprint.Name, to); err != nil {
						return err
					}
				}
			}
			if target != nil && target.State == domain.SprintActive {
				if _, err := tx.Exec(ctx, `
					INSERT INTO sprint_tickets_snapshot (sprint_id, ticket_id, committed, added_at)
					VALUES ($1, $2, false, now())
					ON CONFLICT (sprint_id, ticket_id) DO UPDATE SET removed_at = NULL`,
					target.ID, cur.ID); err != nil {
					return err
				}
				if err := scopeEvent(ctx, tx, cur.ID, actorID, target.ID, "added", "", pointsText(cur.Points)); err != nil {
					return err
				}
			}
		}

		out, err = scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id = $1`, cur.ID))
		return err
	})
	if err != nil {
		return domain.Ticket{}, err
	}
	return out, nil
}

// placeRank returns a rank that puts selfID directly before or after the ticket
// numbered n, renumbering the project's ranks first if the neighbors have no
// room between them. The caller holds the project lock.
func placeRank(ctx context.Context, q querier, projectID, selfID, n int64, before bool) (int64, error) {
	for attempt := 0; attempt < 2; attempt++ {
		var nid, nrank int64
		if err := q.QueryRow(ctx, `SELECT id, rank FROM tickets WHERE project_id = $1 AND number = $2`, projectID, n).
			Scan(&nid, &nrank); err != nil {
			if notFound(err) == ErrNotFound {
				return 0, invalidf("ticket #%d does not exist in this project", n)
			}
			return 0, err
		}
		var lo, hi *int64
		if before {
			hi = &nrank
			if err := q.QueryRow(ctx, `SELECT max(rank) FROM tickets WHERE project_id = $1 AND rank < $2 AND id <> $3`,
				projectID, nrank, selfID).Scan(&lo); err != nil {
				return 0, err
			}
		} else {
			lo = &nrank
			if err := q.QueryRow(ctx, `SELECT min(rank) FROM tickets WHERE project_id = $1 AND rank > $2 AND id <> $3`,
				projectID, nrank, selfID).Scan(&hi); err != nil {
				return 0, err
			}
		}
		switch {
		case lo == nil && hi != nil:
			return *hi - domain.RankGap, nil
		case lo != nil && hi == nil:
			return *lo + domain.RankGap, nil
		case lo != nil && hi != nil && *hi-*lo >= 2:
			return *lo + (*hi-*lo)/2, nil
		}
		// No room between the neighbors: renumber the project and look again.
		if _, err := q.Exec(ctx, `
			UPDATE tickets SET rank = r.n * $2
			FROM (SELECT id, row_number() OVER (ORDER BY rank, id) AS n FROM tickets WHERE project_id = $1) r
			WHERE tickets.id = r.id`, projectID, domain.RankGap); err != nil {
			return 0, err
		}
	}
	return 0, fmt.Errorf("could not place rank after renumbering")
}

const planningSprintCap = 500

// PlanningView returns what the scrum backlog page shows: the active and
// planned sprints with their tickets, then the ranked backlog (unresolved
// tickets in no sprint, other than epics). Filters narrow the tickets, not the sprints. The
// backlog pages by rank: pass the previous page's NextCursor as afterRank.
func (s *Store) PlanningView(ctx context.Context, orgID, projectID int64, f TicketFilter, backlogLimit int, afterRank *int64) (domain.PlanningView, error) {
	if backlogLimit <= 0 || backlogLimit > 200 {
		backlogLimit = 100
	}
	f.After, f.Limit, f.SprintID = 0, 0, 0
	view := domain.PlanningView{Sprints: []domain.SprintPlan{}}

	// Closed sprints are history, not planning: leave them out of the query, not just the page.
	sprints, err := querySprints(ctx, s.pool, `sp.org_id = $1 AND sp.project_id = $2 AND sp.state <> 'closed'`, orgID, projectID)
	if err != nil {
		return view, err
	}
	sort.SliceStable(sprints, func(i, j int) bool { // the running sprint first, then planned ones in creation order
		return sprints[i].State == domain.SprintActive && sprints[j].State != domain.SprintActive
	})
	for _, sp := range sprints {
		conds, args := f.conditions([]any{sp.ID})
		where := strings.Join(append([]string{"t.sprint_id = $1"}, conds...), " AND ")
		tickets, err := s.rankedTickets(ctx, where, args, planningSprintCap)
		if err != nil {
			return view, err
		}
		view.Sprints = append(view.Sprints, domain.SprintPlan{Sprint: sp, Tickets: tickets, Total: len(tickets)})
	}

	// Epics are managed from the epic panel, not ranked in the backlog.
	base := []string{"t.project_id = $1", "t.sprint_id IS NULL", "t.resolved_at IS NULL", "t.type <> 'epic'"}
	conds, args := f.conditions([]any{projectID})
	where := strings.Join(append(base, conds...), " AND ")
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*), COALESCE(sum(t.points), 0) FROM tickets t LEFT JOIN components cp ON cp.id = t.component_id WHERE `+where,
		args...).Scan(&view.Backlog.Total, &view.Backlog.Points); err != nil {
		return view, fmt.Errorf("backlog totals: %w", err)
	}
	pageWhere, pageArgs := where, args
	if afterRank != nil {
		pageArgs = append(append([]any{}, args...), *afterRank)
		pageWhere += " AND t.rank > $" + strconv.Itoa(len(pageArgs))
	}
	tickets, err := s.rankedTickets(ctx, pageWhere, pageArgs, backlogLimit+1)
	if err != nil {
		return view, err
	}
	if len(tickets) > backlogLimit {
		tickets = tickets[:backlogLimit]
		next := tickets[len(tickets)-1].Rank
		view.Backlog.NextCursor = &next
	}
	view.Backlog.Tickets = tickets
	return view, nil
}

func (s *Store) rankedTickets(ctx context.Context, where string, args []any, limit int) ([]domain.Ticket, error) {
	args = append(append([]any{}, args...), limit)
	rows, err := s.pool.Query(ctx, ticketSelect+` WHERE `+where+` ORDER BY t.rank, t.id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, fmt.Errorf("ranked tickets: %w", err)
	}
	defer rows.Close()
	out := []domain.Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("scan ticket: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListEpics returns each epic with the progress of its children and their
// sub-tasks (FR-56), in rank order.
func (s *Store) ListEpics(ctx context.Context, projectID int64) ([]domain.EpicProgress, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.number, p.key, e.title, st.id, st.name, st.category,
		       count(d.id),
		       count(d.id) FILTER (WHERE d.resolved_at IS NOT NULL),
		       COALESCE(sum(d.points), 0),
		       COALESCE(sum(d.points) FILTER (WHERE d.resolved_at IS NOT NULL), 0),
		       COALESCE(sum(d.points) FILTER (WHERE d.resolved_at IS NULL), 0),
		       count(d.id) FILTER (WHERE d.resolved_at IS NULL AND d.points IS NULL)
		FROM tickets e
		JOIN projects p ON p.id = e.project_id
		JOIN statuses st ON st.id = e.status_id
		LEFT JOIN tickets d ON d.parent_id = e.id
		     OR d.parent_id IN (SELECT c.id FROM tickets c WHERE c.parent_id = e.id)
		WHERE e.project_id = $1 AND e.type = 'epic'
		GROUP BY e.id, p.key, st.id
		ORDER BY e.rank, e.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list epics: %w", err)
	}
	defer rows.Close()
	out := []domain.EpicProgress{}
	for rows.Next() {
		var ep domain.EpicProgress
		var number int64
		var key string
		if err := rows.Scan(&number, &key, &ep.Title, &ep.Status.ID, &ep.Status.Name, &ep.Status.Category,
			&ep.TotalCount, &ep.DoneCount, &ep.TotalPoints, &ep.DonePoints, &ep.RemainingPoints, &ep.UnestimatedCount); err != nil {
			return nil, fmt.Errorf("scan epic: %w", err)
		}
		ep.Key = domain.FormatTicketKey(key, number)
		out = append(out, ep)
	}
	return out, rows.Err()
}

// SprintStamp is the exact timing of a sprint, for the seed.
type SprintStamp struct {
	StartedAt   time.Time
	EndsOn      time.Time
	CompletedAt *time.Time
	// Added and Removed time the tickets (by id) that joined or left after the
	// sprint started.
	Added   map[int64]time.Time
	Removed map[int64]time.Time
}

// StampSprint gives a sprint exact dates and times, and times its mid-sprint
// scope changes. It exists for the demo seed only, like ShiftSprintTimes.
func (s *Store) StampSprint(ctx context.Context, sprintID int64, st SprintStamp) error {
	return s.inTx(ctx, func(tx txn) error {
		if _, err := tx.Exec(ctx, `
			UPDATE sprints SET starts_on = $2::timestamptz::date, ends_on = $3::date,
			    started_at = $2::timestamptz, completed_at = $4::timestamptz,
			    created_at = LEAST(created_at, $2::timestamptz - interval '3 days')
			WHERE id = $1`, sprintID, st.StartedAt, st.EndsOn, st.CompletedAt); err != nil {
			return err
		}
		for id, at := range st.Added {
			if _, err := tx.Exec(ctx, `UPDATE sprint_tickets_snapshot SET added_at = $3 WHERE sprint_id = $1 AND ticket_id = $2`, sprintID, id, at); err != nil {
				return err
			}
		}
		for id, at := range st.Removed {
			if _, err := tx.Exec(ctx, `UPDATE sprint_tickets_snapshot SET removed_at = $3 WHERE sprint_id = $1 AND ticket_id = $2`, sprintID, id, at); err != nil {
				return err
			}
		}
		return nil
	})
}

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
)

// RetroVelocity reads the sprint against the trailing average of closed ones.
type RetroVelocity struct {
	// Completed is the sprint's completed points: frozen for a closed sprint,
	// done so far for a running one.
	Completed       int     `json:"completed"`
	TrailingAverage float64 `json:"trailing_average"`
	// Sprints is how many closed sprints the average is over.
	Sprints int `json:"sprints"`
}

// RetroData is the sprint data view of a retro: the sprint's tickets and the
// numbers worked out from them. It is computed on demand while the retro is
// open, and kept as it was when the retro closed.
type RetroData struct {
	Sprint      domain.Sprint `json:"sprint"`
	Frozen      bool          `json:"frozen"`
	GeneratedAt time.Time     `json:"generated_at"`

	Figures    metrics.Figures `json:"figures"`
	SayDo      metrics.Ratio   `json:"say_do"`
	CarryOver  metrics.Ratio   `json:"carry_over"`
	ScopeAdded metrics.Ratio   `json:"scope_added"`
	Scope      metrics.Scope   `json:"scope"`
	Velocity   RetroVelocity   `json:"velocity"`

	Tickets     []metrics.TicketRow  `json:"tickets"`
	Unestimated []string             `json:"unestimated"`
	Progress    metrics.Progress     `json:"progress"`
	Lanes       []metrics.LaneRow    `json:"lanes"`
	Cycle       metrics.Cycle        `json:"cycle"`
	Flow        metrics.CFD          `json:"flow"`
	Workload    []metrics.PersonLoad `json:"workload"`
	Mix         metrics.Mix          `json:"mix"`
	// Trend is the last closed sprints up to and including this one, oldest first.
	Trend []metrics.TrendRow `json:"trend"`
}

// RetroData returns the retro's sprint data: the copy frozen at close if there
// is one, otherwise worked out now.
func (s *Store) RetroData(ctx context.Context, orgID, retroID int64, now time.Time) (RetroData, error) {
	r, projectID, err := s.GetRetro(ctx, orgID, retroID)
	if err != nil {
		return RetroData{}, err
	}
	var frozen []byte
	if err := s.pool.QueryRow(ctx, `SELECT metrics FROM retros WHERE id = $1`, retroID).Scan(&frozen); err != nil {
		return RetroData{}, notFound(err)
	}
	if len(frozen) > 0 {
		var d RetroData
		if err := json.Unmarshal(frozen, &d); err != nil {
			return RetroData{}, fmt.Errorf("read frozen retro data: %w", err)
		}
		d.Frozen = true
		return d, nil
	}
	return s.ComputeRetroData(ctx, projectID, r.Sprint, now)
}

// ComputeRetroData works the sprint's numbers out from the tickets as they are
// now. A sprint that has not started has none: ErrInvalid.
func (s *Store) ComputeRetroData(ctx context.Context, projectID int64, sp domain.Sprint, now time.Time) (RetroData, error) {
	if sp.StartedAt == nil {
		return RetroData{}, invalidf("a sprint that has not started has no data yet")
	}
	closed := sp.State == domain.SprintClosed
	window := metrics.SprintWindow{StartedAt: *sp.StartedAt, EndsOn: sp.EndsOn, ClosedAt: sp.CompletedAt}
	rng, end := metrics.SprintWindowOf(window, now)

	ts, members, err := s.loadSprintTickets(ctx, sp, closed)
	if err != nil {
		return RetroData{}, err
	}
	in := metrics.Input{Statuses: map[int64]metrics.Status{}, CycleStatus: map[int64]bool{}}
	if err := s.loadStatuses(ctx, []int64{projectID}, nil, &in); err != nil {
		return RetroData{}, err
	}

	figures := metrics.SprintFigures(ts)
	flow := metrics.SprintInput(ts, in.Statuses, in.CycleStatus, end)
	histories := make(map[int64]metrics.Ticket, len(ts))
	for _, t := range ts {
		histories[t.Ticket.ID] = t.Ticket
	}

	past, err := s.pastSprints(ctx, projectID)
	if err != nil {
		return RetroData{}, err
	}
	upTo := time.Time{}
	if closed {
		upTo = *sp.CompletedAt
	}
	d := RetroData{
		Sprint: sp, GeneratedAt: now.UTC(),
		Figures: figures, SayDo: figures.SayDo(), CarryOver: figures.CarryOver(), ScopeAdded: figures.ScopeAdded(),
		Scope:       metrics.ScopeChange(ts),
		Tickets:     metrics.TicketRows(ts, in.Statuses, end),
		Unestimated: metrics.Unestimated(ts),
		Progress:    metrics.SprintProgress(window, members, histories, in.Statuses, now),
		Lanes:       metrics.TimeInLane(flow, rng),
		Cycle:       metrics.SprintCycle(flow, rng),
		Flow:        metrics.CumulativeFlow(flow, rng),
		Workload:    metrics.SprintWorkload(ts),
		Mix:         metrics.WorkMix(ts, *sp.StartedAt),
		Trend:       metrics.Trend(past, upTo),
	}
	d.Velocity = retroVelocity(figures.Completed.Points, sp.CompletedAt, past)
	return d, nil
}

// retroVelocity compares the sprint's completed points with the average of the
// closed sprints that ended before it (at most metrics.VelocityWindow of them).
func retroVelocity(completed int, closedAt *time.Time, past []metrics.PastSprint) RetroVelocity {
	var before []metrics.PastSprint
	for _, p := range past {
		if closedAt == nil || p.CompletedAt.Before(*closedAt) {
			before = append(before, p)
		}
	}
	rows := metrics.Velocity(velocityIn(before))
	if len(rows) > metrics.VelocityWindow {
		rows = rows[len(rows)-metrics.VelocityWindow:]
	}
	out := RetroVelocity{Completed: completed, Sprints: len(rows)}
	sum := 0
	for _, r := range rows {
		sum += r.CompletedPoints
	}
	if len(rows) > 0 {
		out.TrailingAverage = math.Round(float64(sum)/float64(len(rows))*100) / 100
	}
	return out
}

func velocityIn(past []metrics.PastSprint) []metrics.SprintIn {
	out := make([]metrics.SprintIn, 0, len(past))
	for _, p := range past {
		out = append(out, metrics.SprintIn{ID: p.ID, Name: p.Name, CompletedAt: p.CompletedAt, CompletedPoints: p.Figures.Completed.Points})
	}
	return out
}

// loadSprintTickets reads a sprint's members from the frozen snapshot, with
// each ticket's history, the sprints it was carried across, and where this
// sprint's end sent it.
func (s *Store) loadSprintTickets(ctx context.Context, sp domain.Sprint, closed bool) ([]metrics.SprintTicket, []metrics.Membership, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sn.ticket_id, sn.committed, sn.points_at_start, sn.points_at_end, sn.completed, sn.added_at, sn.removed_at,
		       t.points, t.resolved_at IS NOT NULL
		FROM sprint_tickets_snapshot sn
		JOIN tickets t ON t.id = sn.ticket_id
		WHERE sn.sprint_id = $1
		ORDER BY sn.ticket_id`, sp.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("load sprint tickets: %w", err)
	}
	var (
		ts      []metrics.SprintTicket
		members []metrics.Membership
		ids     []int64
	)
	for rows.Next() {
		var (
			id                         int64
			t                          metrics.SprintTicket
			atEnd, live                *int
			snapCompleted, resolvedNow bool
		)
		if err := rows.Scan(&id, &t.Committed, &t.StartPoints, &atEnd, &snapCompleted, &t.AddedAt, &t.RemovedAt, &live, &resolvedNow); err != nil {
			rows.Close()
			return nil, nil, err
		}
		switch {
		case t.RemovedAt != nil:
			t.Points = live
		case closed:
			t.Points, t.Completed = atEnd, snapCompleted
		default:
			t.Points, t.Completed = live, resolvedNow
		}
		t.Ticket.ID = id
		m := metrics.Membership{TicketID: id, Committed: t.Committed, From: *sp.StartedAt, To: t.RemovedAt}
		if !t.Committed && t.AddedAt != nil {
			m.From = *t.AddedAt
		}
		members = append(members, m)
		ts = append(ts, t)
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		return []metrics.SprintTicket{}, members, nil
	}

	hs, err := s.loadHistories(ctx, "t.id = ANY($1)", []any{ids})
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]metrics.Ticket, len(hs))
	for _, h := range hs {
		byID[h.ID] = h
	}

	// Carry-overs: every time a ticket was moved on at the end of a sprint, up
	// to the end of this one; and where this sprint sent it.
	ev, err := s.pool.Query(ctx, `
		SELECT ticket_id, COALESCE(old_value, ''), COALESCE(new_value, ''), at
		FROM ticket_events
		WHERE ticket_id = ANY($1) AND type = 'deferred' AND field = 'sprint'
		ORDER BY ticket_id, at, id`, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("load carry-overs: %w", err)
	}
	carried := map[int64]int{}
	dest := map[int64]string{}
	for ev.Next() {
		var id int64
		var from, to string
		var at time.Time
		if err := ev.Scan(&id, &from, &to, &at); err != nil {
			ev.Close()
			return nil, nil, err
		}
		if sp.CompletedAt != nil && at.After(*sp.CompletedAt) {
			continue
		}
		carried[id]++
		if from == sp.Name {
			if to == "" {
				to = "Backlog"
			}
			dest[id] = to
		}
	}
	ev.Close()
	if err := ev.Err(); err != nil {
		return nil, nil, err
	}
	for i := range ts {
		id := ts[i].Ticket.ID
		ts[i].Ticket = byID[id]
		ts[i].Carried, ts[i].Destination = carried[id], dest[id]
	}
	return ts, members, nil
}

// pastSprints totals every closed sprint of the project from its frozen
// snapshot, in one query. Only the points are filled in: they are all the trend
// reads.
func (s *Store) pastSprints(ctx context.Context, projectID int64) ([]metrics.PastSprint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sp.id, sp.name, sp.completed_at,
		  COALESCE(SUM(sn.points_at_start) FILTER (WHERE sn.committed), 0),
		  COALESCE(SUM(sn.points_at_start) FILTER (WHERE sn.committed AND sn.completed AND sn.removed_at IS NULL), 0),
		  COALESCE(SUM(COALESCE(sn.points_at_end, sn.points_at_start)) FILTER (WHERE NOT sn.committed AND sn.removed_at IS NULL), 0),
		  COALESCE(SUM(COALESCE(sn.points_at_end, CASE WHEN NOT sn.committed THEN sn.points_at_start END)) FILTER (WHERE sn.completed AND sn.removed_at IS NULL), 0),
		  COALESCE(SUM(COALESCE(sn.points_at_end, CASE WHEN NOT sn.committed THEN sn.points_at_start END)) FILTER (WHERE NOT sn.completed AND sn.removed_at IS NULL), 0)
		FROM sprints sp
		LEFT JOIN sprint_tickets_snapshot sn ON sn.sprint_id = sp.id
		WHERE sp.project_id = $1 AND sp.state = 'closed' AND sp.completed_at IS NOT NULL
		GROUP BY sp.id
		ORDER BY sp.completed_at, sp.id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("load past sprints: %w", err)
	}
	defer rows.Close()
	var out []metrics.PastSprint
	for rows.Next() {
		var p metrics.PastSprint
		if err := rows.Scan(&p.ID, &p.Name, &p.CompletedAt,
			&p.Figures.Committed.Points, &p.Figures.DeliveredCommitted.Points, &p.Figures.Added.Points,
			&p.Figures.Completed.Points, &p.Figures.NotCompleted.Points); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

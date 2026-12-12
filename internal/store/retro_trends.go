package store

import (
	"context"
	"fmt"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
)

// RetroTrends reads a project's retros together: whether the actions got done,
// how the team's pulse moved, how the sprints did against their commitments, and
// which topics keep returning. It costs a handful of queries however many retros
// there are. Only revealed cards feed the themes, and the pulse is only ever an
// average over enough answers.
func (s *Store) RetroTrends(ctx context.Context, orgID, projectID int64, now time.Time) (domain.RetroTrends, error) {
	out := domain.RetroTrends{Retros: []domain.RetroTrendRow{}, Themes: []domain.RecurringTheme{}}
	newestFirst, err := s.ListRetros(ctx, orgID, projectID)
	if err != nil {
		return out, err
	}
	order := map[int64]int{} // oldest is 0
	rows := make([]domain.RetroTrendRow, len(newestFirst))
	for i, r := range newestFirst {
		pos := len(newestFirst) - 1 - i
		order[r.ID] = pos
		rows[pos] = domain.RetroTrendRow{RetroID: r.ID, Sprint: r.Sprint.Name, State: r.State, GoalResult: r.GoalResult}
	}
	if len(rows) == 0 {
		return out, nil
	}
	index := map[int64]int{}
	for i, r := range rows {
		index[r.RetroID] = i
	}

	// The actions: how each ticket stands today.
	ar, err := s.pool.Query(ctx, `
		SELECT ra.retro_id, t.resolved_at, t.due_date
		FROM retro_actions ra
		JOIN retros r ON r.id = ra.retro_id
		JOIN tickets t ON t.id = ra.ticket_id
		WHERE r.org_id = $1 AND r.project_id = $2`, orgID, projectID)
	if err != nil {
		return out, fmt.Errorf("retro trends: actions: %w", err)
	}
	for ar.Next() {
		var (
			id       int64
			resolved *time.Time
			due      *time.Time
		)
		if err := ar.Scan(&id, &resolved, &due); err != nil {
			ar.Close()
			return out, fmt.Errorf("retro trends: scan action: %w", err)
		}
		state := domain.ActionState(resolved, due, now)
		rows[index[id]].Actions.Add(state)
		out.FollowThrough.Add(state)
	}
	ar.Close()
	if err := ar.Err(); err != nil {
		return out, err
	}

	// The pulse, as an average only.
	pr, err := s.pool.Query(ctx, `
		SELECT p.retro_id, count(*), avg(p.score)::float8
		FROM retro_pulse p JOIN retros r ON r.id = p.retro_id
		WHERE r.org_id = $1 AND r.project_id = $2 GROUP BY p.retro_id`, orgID, projectID)
	if err != nil {
		return out, fmt.Errorf("retro trends: pulse: %w", err)
	}
	for pr.Next() {
		var (
			id  int64
			n   int
			avg float64
		)
		if err := pr.Scan(&id, &n, &avg); err != nil {
			pr.Close()
			return out, fmt.Errorf("retro trends: scan pulse: %w", err)
		}
		rows[index[id]].PulseAnswers = n
		if n >= domain.MinPulseAnswers {
			rows[index[id]].Pulse = &avg
		}
	}
	pr.Close()
	if err := pr.Err(); err != nil {
		return out, err
	}

	// The numbers frozen at close.
	fr, err := s.pool.Query(ctx, `
		SELECT id, (metrics->'say_do'->>'points')::float8, (metrics->'carry_over'->>'points')::float8
		FROM retros WHERE org_id = $1 AND project_id = $2 AND metrics IS NOT NULL`, orgID, projectID)
	if err != nil {
		return out, fmt.Errorf("retro trends: frozen data: %w", err)
	}
	for fr.Next() {
		var (
			id           int64
			sayDo, carry *float64
		)
		if err := fr.Scan(&id, &sayDo, &carry); err != nil {
			fr.Close()
			return out, fmt.Errorf("retro trends: scan frozen data: %w", err)
		}
		rows[index[id]].SayDo, rows[index[id]].CarryOver = sayDo, carry
	}
	fr.Close()
	if err := fr.Err(); err != nil {
		return out, err
	}

	// Cards of retros that have been revealed, for the recurring themes.
	cr, err := s.pool.Query(ctx, `
		SELECT c.id, c.retro_id, c.col, c.body, c.repeat_of
		FROM retro_cards c JOIN retros r ON r.id = c.retro_id
		WHERE r.org_id = $1 AND r.project_id = $2 AND r.state <> 'collecting'`, orgID, projectID)
	if err != nil {
		return out, fmt.Errorf("retro trends: cards: %w", err)
	}
	var cards []metrics.ThemeCard
	for cr.Next() {
		var c metrics.ThemeCard
		if err := cr.Scan(&c.ID, &c.RetroID, &c.Column, &c.Body, &c.RepeatOf); err != nil {
			cr.Close()
			return out, fmt.Errorf("retro trends: scan card: %w", err)
		}
		c.Order = order[c.RetroID]
		c.Sprint = rows[index[c.RetroID]].Sprint
		cards = append(cards, c)
	}
	cr.Close()
	if err := cr.Err(); err != nil {
		return out, err
	}
	for _, t := range metrics.Themes(cards) {
		out.Themes = append(out.Themes, domain.RecurringTheme(t))
	}

	if len(rows) > domain.TrendRetros {
		rows = rows[len(rows)-domain.TrendRetros:]
	}
	out.Retros = rows
	return out, nil
}

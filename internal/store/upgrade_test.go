package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
)

// TestUpgradeFromPhase1 builds a database at the Phase 1 schema, fills it with
// data the way Phase 1 would have, then applies the newer migrations and checks
// that existing projects keep working: every status stays reachable from every
// other (Phase 1 behavior), each project gets a default Kanban board, and no
// ticket is lost.
func TestUpgradeFromPhase1(t *testing.T) {
	baseURL := os.Getenv("GSD_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("GSD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("gsd_upgrade_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create a scratch database: %v", err)
	}
	defer func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)") }()

	cfg, err := pgxpool.ParseConfig(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := newProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil { // the Phase 1 schema
		t.Fatalf("migrate to phase 1: %v", err)
	}

	// Phase 1 data: two projects, tickets in several statuses.
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	scan := func(dest any, q string, args ...any) {
		t.Helper()
		if err := db.QueryRowContext(ctx, q, args...).Scan(dest); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var orgID, userID int64
	scan(&orgID, `INSERT INTO orgs (slug, name) VALUES ('legacy', 'Legacy') RETURNING id`)
	scan(&userID, `INSERT INTO users (org_id, email, name, password_hash, role) VALUES ($1, 'a@example.com', 'A', 'x', 'admin') RETURNING id`, orgID)
	type proj struct {
		key      string
		statuses []string
		ids      map[string]int64
		id       int64
	}
	projects := []*proj{
		{key: "OLD", statuses: []string{"Backlog", "To Do", "In Progress", "Code Review", "QA/Testing", "Done"}},
		{key: "ODD", statuses: []string{"Ideas", "Doing", "Shipped"}},
	}
	for _, p := range projects {
		p.ids = map[string]int64{}
		scan(&p.id, `INSERT INTO projects (org_id, key, name) VALUES ($1, $2, $2) RETURNING id`, orgID, p.key)
		var wf int64
		scan(&wf, `INSERT INTO workflows (org_id, project_id, name) VALUES ($1, $2, 'Default') RETURNING id`, orgID, p.id)
		for i, s := range p.statuses {
			cat := "in_progress"
			switch {
			case i < 2 && len(p.statuses) > 3, i == 0:
				cat = "todo"
			case i == len(p.statuses)-1:
				cat = "done"
			}
			var id int64
			scan(&id, `INSERT INTO statuses (workflow_id, name, category, position) VALUES ($1, $2, $3, $4) RETURNING id`, wf, s, cat, i)
			p.ids[s] = id
		}
		for n, s := range p.statuses {
			exec(`INSERT INTO tickets (org_id, project_id, number, type, title, status_id, reporter_id)
			      VALUES ($1, $2, $3, 'task', $4, $5, $6)`, orgID, p.id, n+1, fmt.Sprintf("%s ticket %d", p.key, n+1), p.ids[s], userID)
		}
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	s := &Store{pool: pool}

	for _, p := range projects {
		wf, err := s.GetWorkflow(ctx, p.id)
		if err != nil {
			t.Fatal(err)
		}
		if len(wf.Statuses) != len(p.statuses) || len(wf.Transitions) != 0 {
			t.Fatalf("%s workflow = %+v", p.key, wf)
		}
		for _, st := range wf.Statuses {
			if !st.IsGlobalTarget {
				t.Errorf("%s: %q is not a global target after the upgrade; Phase 1 allowed any move", p.key, st.Name)
			}
		}
		// Any move still works.
		first, last := p.ids[p.statuses[0]], p.ids[p.statuses[len(p.statuses)-1]]
		if !wf.Allows(last, first) || !wf.Allows(first, last) {
			t.Errorf("%s: moves between the first and last status are refused", p.key)
		}

		boards, err := s.ListBoards(ctx, orgID, p.id)
		if err != nil {
			t.Fatal(err)
		}
		if len(boards) != 1 || boards[0].Type != domain.BoardKanban {
			t.Fatalf("%s boards = %+v", p.key, boards)
		}
		cols := boards[0].Columns
		if len(cols) != len(p.statuses)-1 {
			t.Fatalf("%s: %d columns, want %d (every status but the first)", p.key, len(cols), len(p.statuses)-1)
		}
		for i, c := range cols {
			want := p.statuses[i+1]
			if c.Name != want || len(c.StatusIDs) != 1 || c.StatusIDs[0] != p.ids[want] || c.WIPLimit != nil {
				t.Errorf("%s column %d = %+v, want %q mapped to its status", p.key, i, c, want)
			}
		}

		view, err := s.BoardView(ctx, orgID, boards[0].ID, TicketFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if view.BacklogCount != 1 { // the ticket in the first status
			t.Errorf("%s backlog count = %d, want 1", p.key, view.BacklogCount)
		}
		var cards int
		for _, c := range view.Columns {
			cards += len(c.Tickets)
		}
		// The done ticket is resolved_at NULL in this synthetic data, so the done column hides it.
		if cards < len(p.statuses)-2 {
			t.Errorf("%s: board shows %d cards", p.key, cards)
		}
		list, _, err := s.ListTickets(ctx, p.id, TicketFilter{})
		if err != nil || len(list) != len(p.statuses) {
			t.Errorf("%s: %d tickets after the upgrade (err %v), want %d", p.key, len(list), err, len(p.statuses))
		}
		for _, tk := range list {
			if tk.DueDate != nil || tk.Component != nil || len(tk.Checklist) != 0 || tk.StatusSince.IsZero() {
				t.Errorf("%s %s: new fields = due %v, component %v, checklist %v, since %v", p.key, tk.Key, tk.DueDate, tk.Component, tk.Checklist, tk.StatusSince)
			}
		}
	}

	// Phase 3: every existing ticket got a distinct rank in creation order, so the
	// backlog opens in a sensible order, and the sprint tables are ready and empty.
	for _, p := range projects {
		rows, err := pool.Query(ctx, `SELECT rank, number FROM tickets WHERE project_id = $1 ORDER BY number`, p.id)
		if err != nil {
			t.Fatal(err)
		}
		var prev int64
		var count int
		for rows.Next() {
			var rank, number int64
			if err := rows.Scan(&rank, &number); err != nil {
				t.Fatal(err)
			}
			if rank <= prev {
				t.Errorf("%s: ticket %d has rank %d after %d; ranks must follow creation order", p.key, number, rank, prev)
			}
			prev = rank
			count++
		}
		rows.Close()
		if count != len(p.statuses) {
			t.Errorf("%s: %d ranked tickets, want %d", p.key, count, len(p.statuses))
		}
	}
	var sprintCount, snapshotCount int
	scan(&sprintCount, `SELECT count(*) FROM sprints`)
	scan(&snapshotCount, `SELECT count(*) FROM sprint_tickets_snapshot`)
	if sprintCount != 0 || snapshotCount != 0 {
		t.Errorf("sprints = %d, snapshots = %d after the upgrade; want none", sprintCount, snapshotCount)
	}

	// Phase 4: nothing is configured for cycle time (so the default applies), the
	// deferral event type is accepted, and the reports cope with tickets that
	// were inserted with no event history at all.
	var cycleRows int
	scan(&cycleRows, `SELECT count(*) FROM board_cycle_statuses`)
	if cycleRows != 0 {
		t.Errorf("%d cycle-time rows after the upgrade; want none", cycleRows)
	}
	for _, p := range projects {
		boards, err := s.ListBoards(ctx, orgID, p.id)
		if err != nil || len(boards) != 1 || len(boards[0].CycleStatusIDs) != 0 {
			t.Fatalf("%s boards = %+v (%v)", p.key, boards, err)
		}
		in, err := s.MetricsInput(ctx, orgID, MetricsFilter{ProjectIDs: []int64{p.id}}, time.Now().UTC())
		if err != nil {
			t.Fatalf("%s metrics input: %v", p.key, err)
		}
		if len(in.Tickets) != len(p.statuses) {
			t.Errorf("%s: %d tickets in the reports, want %d", p.key, len(in.Tickets), len(p.statuses))
		}
		today := metrics.Day(time.Now().UTC())
		rng := metrics.Range{From: today.AddDate(0, 0, -30), To: today}
		_ = metrics.CycleTimes(in, rng)
		_ = metrics.CumulativeFlow(in, rng)
		_ = metrics.TimeInStatus(in, rng)
		_ = metrics.AverageAge(in)
	}
	exec(`INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value)
	      SELECT id, reporter_id, 'deferred', 'due_date', '2026-01-01', '2026-01-08' FROM tickets LIMIT 1`)

	// The downgrade path works too, so a bad deploy can be rolled back.
	if _, err := provider.DownTo(ctx, 4); err != nil {
		t.Fatalf("downgrade: %v", err)
	}
	var n int
	scan(&n, `SELECT count(*) FROM tickets`)
	if n != 9 {
		t.Fatalf("tickets after the downgrade = %d, want 9", n)
	}
}

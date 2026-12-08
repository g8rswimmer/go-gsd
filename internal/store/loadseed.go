package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// LoadSeedResult says what SeedLoad created.
type LoadSeedResult struct {
	Project string
	Tickets int
	Events  int
	Users   int
}

const (
	LoadProjectKey = "LOAD"
	LoadUsers      = 40
	loadSprints    = 26 // closed, two weeks each, ending yesterday-ish
)

// LoadEmail is the address of load user n (1-based); n 0 is the load admin.
func LoadEmail(n int) string {
	if n == 0 {
		return "load-admin@load.test"
	}
	return fmt.Sprintf("load%02d@load.test", n)
}

// SeedLoad fills one project (LOAD) with n tickets and a year of history for
// performance testing: events for every move, comments, labels, epics, 26
// closed sprints with snapshots, a running sprint, and planned sprints. It is
// set-based SQL and deterministic, so 50,000 tickets load in under two minutes and
// two runs give the same data. It refuses to run twice. passwordHash is given to the load
// users.
func (s *Store) SeedLoad(ctx context.Context, orgID int64, n int, passwordHash string) (LoadSeedResult, error) {
	if n < 300 {
		return LoadSeedResult{}, invalidf("a load seed needs at least 300 tickets")
	}
	if _, err := s.ProjectByKey(ctx, orgID, LoadProjectKey); err == nil {
		return LoadSeedResult{}, fmt.Errorf("project %s already exists: drop the database for a fresh load", LoadProjectKey)
	}

	userIDs := make([]int64, 0, LoadUsers)
	var admin domain.User
	for i := 0; i <= LoadUsers; i++ {
		role := domain.RoleMember
		if i == 0 {
			role = domain.RoleAdmin
		}
		u, err := s.CreateUser(ctx, orgID, LoadEmail(i), fmt.Sprintf("Load User %02d", i), passwordHash, role)
		if errors.Is(err, ErrConflict) { // left by an earlier run that stopped part-way
			u, err = s.UserByEmail(ctx, orgID, LoadEmail(i))
		}
		if err != nil {
			return LoadSeedResult{}, fmt.Errorf("create load user %d: %w", i, err)
		}
		if i == 0 {
			admin = u
		} else {
			userIDs = append(userIDs, u.ID)
		}
	}
	p, err := s.CreateProject(ctx, orgID, LoadProjectKey, "Load test", nil, admin.ID, domain.BoardScrum)
	if err != nil {
		return LoadSeedResult{}, err
	}

	var res LoadSeedResult
	err = s.inTx(ctx, func(tx txn) error {
		if _, err := createDefaultBoard(ctx, tx, orgID, p.ID, "Flow board", domain.BoardKanban); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_members (project_id, user_id, role)
			SELECT $1, u, CASE WHEN u = ($3::bigint[])[1] THEN 'maintainer' ELSE 'contributor' END FROM unnest($2::bigint[]) u`,
			p.ID, userIDs, userIDs); err != nil {
			return fmt.Errorf("members: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			CREATE FUNCTION pg_temp.h(i bigint, salt text, m int) RETURNS int LANGUAGE sql IMMUTABLE AS
			$$ SELECT (abs(hashtext(i::text || salt)::bigint) % m)::int $$`); err != nil {
			return err
		}
		// Components and sprints: 26 closed windows of 14 days, the running one, and three planned.
		if _, err := tx.Exec(ctx, `
			INSERT INTO components (org_id, project_id, name)
			SELECT $1, $2, 'Component ' || lpad(c::text, 2, '0') FROM generate_series(1, 10) c`, orgID, p.ID); err != nil {
			return fmt.Errorf("components: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			WITH w AS (SELECT k, (current_date - 13 - 26 * 14 + (k - 1) * 14) AS starts FROM generate_series(1, 30) k)
			INSERT INTO sprints (org_id, project_id, name, goal, state, starts_on, ends_on, started_at, completed_at)
			SELECT $1, $2, 'Sprint ' || k, '',
			       CASE WHEN k <= 26 THEN 'closed' WHEN k = 27 THEN 'active' ELSE 'planned' END,
			       starts, starts + 13,
			       CASE WHEN k <= 27 THEN starts::timestamptz END,
			       CASE WHEN k <= 26 THEN (starts + 14)::timestamptz END
			FROM w`, orgID, p.ID); err != nil {
			return fmt.Errorf("sprints: %w", err)
		}

		// The shape of every ticket, decided once. Recent tickets are mostly open and spread
		// over the board; older ones are almost all done. Creation order is ticket order.
		if _, err := tx.Exec(ctx, `
			CREATE TEMP TABLE gen ON COMMIT DROP AS
			WITH base AS (
				SELECT i,
				       now() - make_interval(secs => ((($1::int - i)::float8 / $1::int) * 360 * 86400)) AS created_at,
				       CASE WHEN i % 250 = 1 THEN 'epic'
				            ELSE (ARRAY['story','story','task','bug'])[1 + pg_temp.h(i, 't', 4)] END AS typ,
				       pg_temp.h(i, 'b', 100) AS b
				FROM generate_series(1, $1::int) i
			), aged AS (
				SELECT *, extract(epoch FROM now() - created_at) / 86400 AS age FROM base
			), st AS (
				SELECT *, CASE
				    WHEN typ = 'epic' THEN 'todo'
				    WHEN age > 10 THEN CASE WHEN b < 96 THEN 'done' WHEN b < 98 THEN 'todo' ELSE 'prog' END
				    WHEN b < 15 AND age > 4 THEN 'done'
				    WHEN b < 45 THEN 'todo' WHEN b < 70 THEN 'prog' WHEN b < 90 THEN 'review' ELSE 'qa' END AS state
				FROM aged
			)
			SELECT st.*,
			       CASE WHEN state = 'done'
			            THEN least(created_at + make_interval(days => 2 + pg_temp.h(i, 'l', 19)), now() - interval '1 hour') END AS resolved_at
			FROM st`, n); err != nil {
			return fmt.Errorf("generate: %w", err)
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE gen ADD COLUMN end_at timestamptz`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE gen SET end_at = coalesce(resolved_at, now())`); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			WITH sid AS (
				SELECT max(id) FILTER (WHERE lower(name) = 'to do') AS todo, max(id) FILTER (WHERE lower(name) = 'in progress') AS prog,
				       max(id) FILTER (WHERE lower(name) = 'code review') AS review, max(id) FILTER (WHERE lower(name) = 'qa/testing') AS qa,
				       max(id) FILTER (WHERE lower(name) = 'done') AS done
				FROM statuses WHERE workflow_id = (SELECT id FROM workflows WHERE project_id = $2)
			), comps AS (SELECT array_agg(id ORDER BY id) AS ids FROM components WHERE project_id = $2)
			INSERT INTO tickets (org_id, project_id, number, type, title, description, priority, status_id, assignee_id, reporter_id,
			                     points, created_at, updated_at, resolved_at, rank, due_date, component_id)
			SELECT $1, $2, g.i, g.typ,
			       (ARRAY['Fix','Add','Improve','Refactor','Document','Investigate','Remove','Migrate'])[1 + pg_temp.h(g.i, 'v', 8)]
			         || ' ' || (ARRAY['login','billing','search','exports','the board','notifications','permissions','reports','imports','the API'])[1 + pg_temp.h(g.i, 'o', 10)]
			         || ' (' || g.i || ')',
			       'Load-test ticket ' || g.i || E'.\nGenerated for the performance check; the text only has to be a realistic size.',
			       (ARRAY['lowest','low','medium','medium','medium','high','highest'])[1 + pg_temp.h(g.i, 'p', 7)],
			       CASE g.state WHEN 'todo' THEN sid.todo WHEN 'prog' THEN sid.prog WHEN 'review' THEN sid.review WHEN 'qa' THEN sid.qa ELSE sid.done END,
			       CASE WHEN g.typ = 'epic' OR (g.state = 'todo' AND pg_temp.h(g.i, 'a', 100) < 40) THEN NULL
			            ELSE ($3::bigint[])[1 + pg_temp.h(g.i, 'u', $4::int)] END,
			       ($3::bigint[])[1 + pg_temp.h(g.i, 'r', $4::int)],
			       CASE WHEN g.typ = 'epic' OR pg_temp.h(g.i, 'q', 100) < 15 THEN NULL ELSE (ARRAY[1,2,3,5,8,13])[1 + pg_temp.h(g.i, 'z', 6)] END,
			       g.created_at, g.end_at, g.resolved_at, g.i::bigint * 1048576,
			       CASE WHEN g.state <> 'done' AND g.typ <> 'epic' AND pg_temp.h(g.i, 'd', 100) < 20
			            THEN current_date + (pg_temp.h(g.i, 'D', 61) - 30) END,
			       CASE WHEN g.typ <> 'epic' THEN comps.ids[1 + pg_temp.h(g.i, 'k', 10)] END
			FROM gen g, sid, comps`, orgID, p.ID, userIDs, len(userIDs)); err != nil {
			return fmt.Errorf("tickets: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE projects SET next_ticket_num = $2 + 1 WHERE id = $1`, p.ID, n); err != nil {
			return err
		}
		// Epics group the tickets created after them.
		if _, err := tx.Exec(ctx, `
			UPDATE tickets t SET parent_id = e.id
			FROM tickets e
			WHERE t.project_id = $1 AND e.project_id = $1 AND t.type <> 'epic' AND e.type = 'epic'
			  AND e.number = ((t.number - 1) / 250) * 250 + 1 AND pg_temp.h(t.number, 'e', 100) < 40`, p.ID); err != nil {
			return fmt.Errorf("epics: %w", err)
		}

		// Sprints: done work belongs to the sprint it finished in, in-flight recent work to the
		// running one, and the top of the backlog to the planned ones.
		if _, err := tx.Exec(ctx, `
			UPDATE tickets t SET sprint_id = sp.id
			FROM sprints sp
			WHERE t.project_id = $1 AND sp.project_id = $1 AND sp.state = 'closed' AND t.resolved_at IS NOT NULL
			  AND t.resolved_at::date BETWEEN sp.starts_on AND sp.ends_on AND pg_temp.h(t.number, 's', 100) < 85`, p.ID); err != nil {
			return fmt.Errorf("closed sprints: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tickets t SET sprint_id = sp.id
			FROM sprints sp
			WHERE t.project_id = $1 AND sp.project_id = $1 AND sp.state = 'active' AND t.type <> 'epic'
			  AND ((t.resolved_at IS NULL AND t.created_at > now() - interval '10 days' AND pg_temp.h(t.number, 'S', 100) < 70)
			    OR (t.resolved_at::date BETWEEN sp.starts_on AND sp.ends_on))`, p.ID); err != nil {
			return fmt.Errorf("active sprint: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			WITH top AS (
				SELECT t.id, row_number() OVER (ORDER BY t.number DESC) AS rn
				FROM tickets t JOIN statuses s ON s.id = t.status_id
				WHERE t.project_id = $1 AND t.sprint_id IS NULL AND t.type <> 'epic' AND lower(s.name) = 'to do'
			), planned AS (SELECT id, row_number() OVER (ORDER BY id) AS k FROM sprints WHERE project_id = $1 AND state = 'planned')
			UPDATE tickets t SET sprint_id = planned.id
			FROM top JOIN planned ON planned.k = (top.rn - 1) / 100 + 1
			WHERE t.id = top.id AND top.rn <= 300`, p.ID); err != nil {
			return fmt.Errorf("planned sprints: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO sprint_tickets_snapshot (sprint_id, ticket_id, committed, points_at_start, points_at_end, completed)
			SELECT t.sprint_id, t.id, true, t.points,
			       CASE WHEN sp.state = 'closed' THEN t.points END, sp.state = 'closed' AND t.resolved_at IS NOT NULL
			FROM tickets t JOIN sprints sp ON sp.id = t.sprint_id
			WHERE t.project_id = $1 AND sp.state IN ('closed', 'active')`, p.ID); err != nil {
			return fmt.Errorf("snapshots: %w", err)
		}

		// Labels and comments.
		if _, err := tx.Exec(ctx, `
			WITH lab AS (SELECT ARRAY['backend','frontend','api','ui','infra','docs','perf','security','tech-debt','customer'] AS l)
			INSERT INTO ticket_labels (ticket_id, label)
			SELECT t.id, lab.l[1 + (pg_temp.h(t.number, 'L', 10) + k) % 10]
			FROM tickets t, lab, generate_series(0, 1) k
			WHERE t.project_id = $1 AND t.type <> 'epic' AND (pg_temp.h(t.number, 'm', 100) < CASE k WHEN 0 THEN 50 ELSE 15 END)
			ON CONFLICT DO NOTHING`, p.ID); err != nil {
			return fmt.Errorf("labels: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO comments (ticket_id, author_id, body, created_at)
			SELECT t.id, ($2::bigint[])[1 + pg_temp.h(t.number, 'ca' || k, $3::int)],
			       'Load-test comment ' || k || ' on ' || t.number || '. Looks right to me; one question on the edge case.',
			       g.created_at + (g.end_at - g.created_at) * (0.2 + 0.2 * k)
			FROM tickets t JOIN gen g ON g.i = t.number, generate_series(1, 2) k
			WHERE t.project_id = $1 AND pg_temp.h(t.number, 'c', 100) < CASE k WHEN 1 THEN 60 ELSE 20 END`,
			p.ID, userIDs, len(userIDs)); err != nil {
			return fmt.Errorf("comments: %w", err)
		}

		// History: created, then each move a ticket has made, then its comments.
		if _, err := tx.Exec(ctx, `
			WITH sid AS (
				SELECT max(id) FILTER (WHERE lower(name) = 'to do') AS todo, max(id) FILTER (WHERE lower(name) = 'in progress') AS prog,
				       max(id) FILTER (WHERE lower(name) = 'code review') AS review, max(id) FILTER (WHERE lower(name) = 'qa/testing') AS qa,
				       max(id) FILTER (WHERE lower(name) = 'done') AS done
				FROM statuses WHERE workflow_id = (SELECT id FROM workflows WHERE project_id = $1)
			), tk AS (
				SELECT t.id, t.reporter_id, coalesce(t.assignee_id, t.reporter_id) AS actor, g.*
				FROM tickets t JOIN gen g ON g.i = t.number WHERE t.project_id = $1
			), moves AS (
				SELECT id, actor, created_at + (end_at - created_at) * 0.2 AS at, sid.todo AS f, sid.prog AS t, 1 AS ord FROM tk, sid WHERE state IN ('prog','review','qa','done')
				UNION ALL SELECT id, actor, created_at + (end_at - created_at) * 0.6, sid.prog, sid.review, 2 FROM tk, sid WHERE state IN ('review','qa','done')
				UNION ALL SELECT id, actor, created_at + (end_at - created_at) * 0.8, sid.review, sid.qa, 3 FROM tk, sid WHERE state = 'qa'
				UNION ALL SELECT id, actor, resolved_at, sid.review, sid.done, 4 FROM tk, sid WHERE state = 'done'
			), evs AS (
				SELECT id AS ticket_id, reporter_id AS actor_id, 'created' AS type, NULL::bigint AS f, NULL::bigint AS t, created_at AS at, 0 AS ord FROM tk
				UNION ALL SELECT id, actor, 'status_changed', f, t, at, ord FROM moves
				UNION ALL SELECT c.ticket_id, c.author_id, 'comment_added', NULL, NULL, c.created_at, 5 FROM comments c JOIN tk ON tk.id = c.ticket_id
			)
			INSERT INTO ticket_events (ticket_id, actor_id, type, from_status_id, to_status_id, at)
			SELECT ticket_id, actor_id, type, f, t, at FROM evs ORDER BY at, ord`, p.ID); err != nil {
			return fmt.Errorf("events: %w", err)
		}
		// The webhook tailer starts after this history; it is not a stream of 200,000 deliveries.
		if _, err := tx.Exec(ctx, `UPDATE event_cursors SET last_id = (SELECT coalesce(max(id), 0) FROM ticket_events) WHERE name = 'webhooks'`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE project_id = $1`, p.ID).Scan(&res.Tickets); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ticket_events e JOIN tickets t ON t.id = e.ticket_id WHERE t.project_id = $1`, p.ID).Scan(&res.Events); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		// Leave nothing half-made behind, so the load can simply be run again.
		if _, derr := s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, p.ID); derr != nil {
			err = fmt.Errorf("%w (and removing the partial project failed: %v)", err, derr)
		}
		return LoadSeedResult{}, err
	}
	for _, t := range []string{"tickets", "ticket_events", "comments", "ticket_labels", "sprint_tickets_snapshot", "sprints", "statuses"} {
		if _, err := s.pool.Exec(ctx, "ANALYZE "+t); err != nil {
			return LoadSeedResult{}, err
		}
	}
	res.Project, res.Users = LoadProjectKey, len(userIDs)+1
	return res, nil
}

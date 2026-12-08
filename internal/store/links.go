package store

import (
	"context"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// TicketRef is a ticket found by its key.
type TicketRef struct {
	ID         int64
	ProjectID  int64
	ProjectKey string
	Number     int64
	Key        string
	StatusID   int64
	Resolved   bool
}

// TicketsByKeys looks up tickets by key ("GSD-42"). Keys that name no ticket,
// or are not keys, are ignored: text such as "utf8-1" is only a candidate.
func (s *Store) TicketsByKeys(ctx context.Context, orgID int64, keys []string) ([]TicketRef, error) {
	var projects []string
	var numbers []int64
	for _, k := range keys {
		p, n, err := domain.ParseTicketKey(k)
		if err != nil {
			continue
		}
		projects, numbers = append(projects, p), append(numbers, n)
	}
	if len(projects) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.project_id, p.key, t.number, t.status_id, t.resolved_at IS NOT NULL
		FROM tickets t
		JOIN projects p ON p.id = t.project_id
		JOIN unnest($2::text[], $3::bigint[]) AS k(key, number) ON p.key = k.key AND t.number = k.number
		WHERE p.org_id = $1
		ORDER BY t.id`, orgID, projects, numbers)
	if err != nil {
		return nil, fmt.Errorf("find tickets: %w", err)
	}
	defer rows.Close()
	var out []TicketRef
	for rows.Next() {
		var r TicketRef
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.ProjectKey, &r.Number, &r.StatusID, &r.Resolved); err != nil {
			return nil, err
		}
		r.Key = domain.FormatTicketKey(r.ProjectKey, r.Number)
		out = append(out, r)
	}
	return out, rows.Err()
}

// LinkInput describes a piece of linked work as the provider reports it.
type LinkInput struct {
	Kind       string
	ExternalID string // "owner/repo#12", "owner/repo:branch", or "owner/repo@sha"
	Repo       string
	Title      string
	URL        string
	State      string
	Author     string
}

// LinkChange says what an upsert did.
type LinkChange struct {
	Link     domain.ExternalLink
	Created  bool
	OldState string // empty when Created
}

// Changed reports whether anything a person would care about happened: a new
// link, or a new state.
func (c LinkChange) Changed() bool { return c.Created || c.OldState != c.Link.State }

// UpsertLink records linked work for a ticket. A new link, or a link whose
// state changed, is written to the ticket's history as a "linked" event.
func (s *Store) UpsertLink(ctx context.Context, orgID, ticketID, actorID int64, in LinkInput) (LinkChange, error) {
	var out LinkChange
	err := s.inTx(ctx, func(tx txn) error {
		var oldState *string
		err := tx.QueryRow(ctx, `
			SELECT state FROM ticket_external_links WHERE ticket_id = $1 AND kind = $2 AND external_id = $3 FOR UPDATE`,
			ticketID, in.Kind, in.ExternalID).Scan(&oldState)
		if err != nil && notFound(err) != ErrNotFound {
			return err
		}
		out.Created = oldState == nil
		if oldState != nil {
			out.OldState = *oldState
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO ticket_external_links (org_id, ticket_id, kind, external_id, repo, title, url, state, author)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (ticket_id, kind, external_id) DO UPDATE SET
			    title = CASE WHEN EXCLUDED.title = '' THEN ticket_external_links.title ELSE EXCLUDED.title END,
			    url = CASE WHEN EXCLUDED.url = '' THEN ticket_external_links.url ELSE EXCLUDED.url END,
			    state = EXCLUDED.state, updated_at = now()
			RETURNING id, kind, external_id, repo, title, url, state, author, created_at, updated_at`,
			orgID, ticketID, in.Kind, in.ExternalID, in.Repo, in.Title, in.URL, in.State, in.Author).
			Scan(&out.Link.ID, &out.Link.Kind, &out.Link.ExternalID, &out.Link.Repo, &out.Link.Title, &out.Link.URL,
				&out.Link.State, &out.Link.Author, &out.Link.CreatedAt, &out.Link.UpdatedAt)
		if err != nil {
			return fmt.Errorf("upsert link: %w", err)
		}
		if out.Changed() {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ticket_events (ticket_id, actor_id, type, field, old_value, new_value)
				VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6)`,
				ticketID, actorID, domain.EventLinked, in.Kind+" "+in.ExternalID, out.OldState, in.State); err != nil {
				return fmt.Errorf("insert link event: %w", err)
			}
		}
		return nil
	})
	return out, err
}

// ListLinks returns the work linked to a ticket, newest first.
func (s *Store) ListLinks(ctx context.Context, projectID, number int64) ([]domain.ExternalLink, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.kind, l.external_id, l.repo, l.title, l.url, l.state, l.author, l.created_at, l.updated_at
		FROM ticket_external_links l JOIN tickets t ON t.id = l.ticket_id
		WHERE t.project_id = $1 AND t.number = $2
		ORDER BY l.updated_at DESC, l.id DESC`, projectID, number)
	if err != nil {
		return nil, fmt.Errorf("list links: %w", err)
	}
	defer rows.Close()
	out := []domain.ExternalLink{}
	for rows.Next() {
		var l domain.ExternalLink
		if err := rows.Scan(&l.ID, &l.Kind, &l.ExternalID, &l.Repo, &l.Title, &l.URL, &l.State, &l.Author, &l.CreatedAt, &l.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// OtherOpenPullRequests counts a ticket's pull requests that are still open or
// draft, apart from the one named.
func (s *Store) OtherOpenPullRequests(ctx context.Context, ticketID int64, exceptExternalID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM ticket_external_links
		WHERE ticket_id = $1 AND kind = 'pull_request' AND state IN ('open', 'draft') AND external_id <> $2`,
		ticketID, exceptExternalID).Scan(&n)
	return n, err
}

// ClosedByAutomation reports whether the ticket is done now because the system
// account moved it there, so a regression may reopen it. A ticket a person
// finished stays finished.
func (s *Store) ClosedByAutomation(ctx context.Context, ticketID, botID int64) (bool, error) {
	var by bool
	err := s.pool.QueryRow(ctx, `
		SELECT e.actor_id = $2 AND ts.category = 'done'
		FROM ticket_events e JOIN statuses ts ON ts.id = e.to_status_id
		WHERE e.ticket_id = $1 AND e.type = 'status_changed'
		ORDER BY e.id DESC LIMIT 1`, ticketID, botID).Scan(&by)
	if notFound(err) == ErrNotFound {
		return false, nil
	}
	return by, err
}

// StatusPosition returns a status's place in its workflow, and whether it is a
// done-category status.
func (s *Store) StatusPosition(ctx context.Context, statusID int64) (position int, done bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT position, category = 'done' FROM statuses WHERE id = $1`, statusID).Scan(&position, &done)
	return position, done, notFound(err)
}

// GitHubRules returns a project's pull-request rules. A project that never set
// them gets Configured false and no actions.
func (s *Store) GitHubRules(ctx context.Context, projectID int64) (domain.GitHubRules, error) {
	var r domain.GitHubRules
	err := s.pool.QueryRow(ctx, `
		SELECT on_opened_status_id, on_merged_status_id, close_when_all_merged, reopen_on_new_pr
		FROM project_github_rules WHERE project_id = $1`, projectID).
		Scan(&r.OnOpenedStatusID, &r.OnMergedStatusID, &r.CloseWhenAllMerged, &r.ReopenOnNewPR)
	if notFound(err) == ErrNotFound {
		return domain.GitHubRules{}, nil
	}
	r.Configured = err == nil
	return r, err
}

// SetGitHubRules stores a project's pull-request rules. The statuses must be the
// project's own.
func (s *Store) SetGitHubRules(ctx context.Context, orgID, projectID int64, r domain.GitHubRules) (domain.GitHubRules, error) {
	err := s.inTx(ctx, func(tx txn) error {
		wf, err := loadWorkflow(ctx, tx, projectID)
		if err != nil {
			return err
		}
		valid := map[int64]bool{}
		for _, st := range wf.Statuses {
			valid[st.ID] = true
		}
		for _, id := range []*int64{r.OnOpenedStatusID, r.OnMergedStatusID} {
			if id != nil && !valid[*id] {
				return invalidf("status %d is not in this project's workflow", *id)
			}
		}
		if r.CloseWhenAllMerged && r.OnMergedStatusID == nil {
			return invalidf("choose the status a merged pull request moves a ticket to before asking to wait for all of them")
		}
		if r.ReopenOnNewPR && r.OnOpenedStatusID == nil {
			return invalidf("choose the status an opened pull request moves a ticket to before asking to reopen on a new one")
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO project_github_rules (project_id, org_id, on_opened_status_id, on_merged_status_id, close_when_all_merged, reopen_on_new_pr)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (project_id) DO UPDATE SET
			    on_opened_status_id = EXCLUDED.on_opened_status_id, on_merged_status_id = EXCLUDED.on_merged_status_id,
			    close_when_all_merged = EXCLUDED.close_when_all_merged, reopen_on_new_pr = EXCLUDED.reopen_on_new_pr,
			    updated_at = now()`,
			projectID, orgID, r.OnOpenedStatusID, r.OnMergedStatusID, r.CloseWhenAllMerged, r.ReopenOnNewPR)
		return err
	})
	if err != nil {
		return domain.GitHubRules{}, err
	}
	return s.GitHubRules(ctx, projectID)
}

// ClearGitHubRules removes a project's rules: it records links only again.
func (s *Store) ClearGitHubRules(ctx context.Context, projectID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM project_github_rules WHERE project_id = $1`, projectID)
	return err
}

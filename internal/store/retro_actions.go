package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// RetroActionInput is a new action item.
type RetroActionInput struct {
	ActorID     int64
	Title       string
	Description string
	Type        domain.TicketType
	AssigneeID  int64
	DueDate     *string // YYYY-MM-DD; nil: the project's due-in-days setting from today
	CardID      *int64  // the card it came from, which must be revealed
	NextSprint  bool    // put it in the project's next planned sprint
}

const retroActionSelect = `
	SELECT p.key, t.number, t.title, u.id, u.name, st.id, st.name, st.category, t.due_date, t.resolved_at,
	       tsp.name, c.body, r.id, rsp.name, ra.created_at
	FROM retro_actions ra
	JOIN retros r ON r.id = ra.retro_id
	JOIN sprints rsp ON rsp.id = r.sprint_id
	JOIN tickets t ON t.id = ra.ticket_id
	JOIN projects p ON p.id = t.project_id
	JOIN statuses st ON st.id = t.status_id
	LEFT JOIN users u ON u.id = t.assignee_id
	LEFT JOIN sprints tsp ON tsp.id = t.sprint_id
	LEFT JOIN retro_cards c ON c.id = ra.source_card_id`

func queryRetroActions(ctx context.Context, q querier, now time.Time, where string, args ...any) ([]domain.RetroAction, error) {
	rows, err := q.Query(ctx, retroActionSelect+` WHERE `+where+` ORDER BY ra.created_at, t.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("retro actions: %w", err)
	}
	defer rows.Close()
	out := []domain.RetroAction{}
	for rows.Next() {
		var (
			a        domain.RetroAction
			number   int64
			key      string
			uid      *int64
			uname    *string
			due      *time.Time
			resolved *time.Time
		)
		if err := rows.Scan(&key, &number, &a.Title, &uid, &uname, &a.Status.ID, &a.Status.Name, &a.Status.Category,
			&due, &resolved, &a.Sprint, &a.FromCard, &a.RetroID, &a.RetroSprint, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan retro action: %w", err)
		}
		a.Key = domain.FormatTicketKey(key, number)
		if uid != nil && uname != nil {
			a.Assignee = &domain.UserRef{ID: *uid, Name: *uname}
		}
		if due != nil {
			d := due.Format("2006-01-02")
			a.DueDate = &d
		}
		a.ResolvedAt = resolved
		a.State = domain.ActionState(resolved, due, now)
		out = append(out, a)
	}
	return out, rows.Err()
}

// RetroActions lists the actions a retro agreed, oldest first, with how each stands today.
func (s *Store) RetroActions(ctx context.Context, orgID, id int64, now time.Time) ([]domain.RetroAction, error) {
	if _, _, err := s.GetRetro(ctx, orgID, id); err != nil {
		return nil, err
	}
	return queryRetroActions(ctx, s.pool, now, `ra.retro_id = $1`, id)
}

// PreviousRetroActions is the review that opens a retro: the actions of the
// project's retro before this one, and anything still open from those before that.
func (s *Store) PreviousRetroActions(ctx context.Context, orgID, id int64, now time.Time) (domain.PreviousActions, error) {
	out := domain.PreviousActions{Items: []domain.RetroAction{}, Earlier: []domain.RetroAction{}}
	var (
		prev      domain.PreviousRetro
		prevAt    time.Time
		projectID int64
	)
	err := s.pool.QueryRow(ctx, `
		SELECT me.project_id, pr.id, sp.name, pr.state, pr.created_at
		FROM retros me
		JOIN retros pr ON pr.project_id = me.project_id AND pr.id <> me.id AND pr.created_at < me.created_at
		JOIN sprints sp ON sp.id = pr.sprint_id
		WHERE me.id = $1 AND me.org_id = $2
		ORDER BY pr.created_at DESC, pr.id DESC LIMIT 1`, id, orgID).Scan(&projectID, &prev.ID, &prev.Sprint, &prev.State, &prevAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, _, err := s.GetRetro(ctx, orgID, id); err != nil { // no earlier retro, or no such retro
			return out, err
		}
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("previous retro: %w", err)
	}
	out.Retro = &prev
	if out.Items, err = queryRetroActions(ctx, s.pool, now, `ra.retro_id = $1`, prev.ID); err != nil {
		return out, err
	}
	out.Earlier, err = queryRetroActions(ctx, s.pool, now,
		`r.project_id = $1 AND r.created_at < $2 AND t.resolved_at IS NULL`, projectID, prevAt)
	return out, err
}

// AddRetroAction creates an action item as an ordinary ticket (type task by
// default, label retro, assigned, due) in one transaction and links it to the retro.
func (s *Store) AddRetroAction(ctx context.Context, orgID, id int64, in RetroActionInput, now time.Time) error {
	if in.AssigneeID == 0 {
		return invalidf("an action needs someone to own it")
	}
	if in.Type == "" {
		in.Type = domain.TypeTask
	}
	r, projectID, err := s.GetRetro(ctx, orgID, id)
	if err != nil {
		return err
	}
	key, err := s.ProjectKeyByID(ctx, projectID)
	if err != nil {
		return err
	}
	settings, err := s.GetRetroSettings(ctx, projectID)
	if err != nil {
		return err
	}
	due := now.UTC().AddDate(0, 0, settings.ActionDueDays).Format("2006-01-02")
	if in.DueDate != nil {
		due = *in.DueDate
	}

	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		description := fmt.Sprintf("Action from the retro of %s (/p/%s/retros/%d).", r.Sprint.Name, key, id)
		if in.CardID != nil {
			if state == domain.RetroCollecting {
				return invalidf("cards can become actions once they are revealed")
			}
			var body string
			if err := tx.QueryRow(ctx, `SELECT body FROM retro_cards WHERE id = $1 AND retro_id = $2`, *in.CardID, id).Scan(&body); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return invalidf("that card is not in this retro")
				}
				return err
			}
			description += "\n\n> " + strings.ReplaceAll(body, "\n", "\n> ")
		}
		if strings.TrimSpace(in.Description) != "" {
			description += "\n\n" + strings.TrimSpace(in.Description)
		}

		var next *domain.SprintRef
		if in.NextSprint {
			var sp domain.SprintRef
			err := tx.QueryRow(ctx, `
				SELECT id, name, state FROM sprints WHERE project_id = $1 AND state = 'planned'
				ORDER BY starts_on NULLS LAST, id LIMIT 1`, projectID).Scan(&sp.ID, &sp.Name, &sp.State)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidf("there is no planned sprint to put it in")
			}
			if err != nil {
				return err
			}
			next = &sp
		}

		t, err := createTicket(ctx, tx, CreateTicketInput{
			OrgID: orgID, ProjectID: projectID, ActorID: in.ActorID, Type: in.Type,
			Title: in.Title, Description: description, Priority: domain.PriorityMedium,
			AssigneeID: &in.AssigneeID, Labels: []string{domain.RetroActionLabel}, DueDate: &due,
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO retro_actions (retro_id, ticket_id, source_card_id, created_by) VALUES ($1, $2, $3, $4)`,
			id, t.ID, in.CardID, in.ActorID); err != nil {
			return err
		}
		if next != nil {
			if _, err := tx.Exec(ctx, `UPDATE tickets SET sprint_id = $2 WHERE id = $1`, t.ID, next.ID); err != nil {
				return err
			}
			if err := sprintFieldEvent(ctx, tx, t.ID, in.ActorID, "", next.Name); err != nil {
				return err
			}
		}
		return bumpRetro(ctx, tx, id)
	})
}

// RemoveRetroAction unlinks an action from its retro; the ticket stays.
func (s *Store) RemoveRetroAction(ctx context.Context, orgID, id, projectID, number int64) error {
	return s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenRetro(ctx, tx, orgID, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM retro_actions WHERE retro_id = $1
			  AND ticket_id = (SELECT id FROM tickets WHERE project_id = $2 AND number = $3)`, id, projectID, number)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return bumpRetro(ctx, tx, id)
	})
}

// CloseRetro ends the retro. The sprint data is frozen as the team saw it, and
// cards, dots, the pulse, the goal check, and the action list become read-only.
// The cards must have been revealed first.
func (s *Store) CloseRetro(ctx context.Context, orgID, id int64, now time.Time) error {
	r, projectID, err := s.GetRetro(ctx, orgID, id)
	if err != nil {
		return err
	}
	data, err := s.ComputeRetroData(ctx, projectID, r.Sprint, now)
	if err != nil {
		return err
	}
	frozen, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("freeze retro data: %w", err)
	}
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state == domain.RetroCollecting {
			return invalidf("reveal the cards before closing the retro")
		}
		_, err = tx.Exec(ctx, `UPDATE retros SET state = 'closed', closed_at = $2, metrics = $3, version = version + 1 WHERE id = $1`, id, now, frozen)
		return err
	})
}

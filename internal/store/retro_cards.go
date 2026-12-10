package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// ErrForbidden is returned when someone changes a card or pulse that is not theirs to change.
var ErrForbidden = errors.New("forbidden")

func bumpRetro(ctx context.Context, tx txn, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE retros SET version = version + 1 WHERE id = $1`, id)
	return err
}

// RetroBoard returns the cards and pulse of a retro as viewerID may see them.
// This is where the hide-until-reveal rule lives: while the retro is collecting
// a person gets only their own cards, with the number written per column; after
// the reveal everyone gets every card with its author. The pulse is only ever
// the caller's own score and an average over enough answers.
func (s *Store) RetroBoard(ctx context.Context, orgID, id, viewerID int64) (domain.RetroBoard, error) {
	return retroBoard(ctx, s.pool, s, orgID, id, viewerID)
}

func retroBoard(ctx context.Context, q querier, s *Store, orgID, id, viewerID int64) (domain.RetroBoard, error) {
	var (
		b         domain.RetroBoard
		projectID int64
	)
	err := q.QueryRow(ctx, `SELECT state, dots_per_person, project_id FROM retros WHERE id = $1 AND org_id = $2`, id, orgID).
		Scan(&b.State, &b.Dots, &projectID)
	if err != nil {
		return b, notFound(err)
	}
	revealed := b.State != domain.RetroCollecting

	rows, err := q.Query(ctx, `
		SELECT c.id, c.col, c.body, c.author_id, u.name, c.merged_into, c.created_at,
		       rc.id, rc.body, COALESCE(rsp.name, ''),
		       COALESCE((SELECT SUM(v.dots) FROM retro_votes v WHERE v.card_id = c.id), 0)::int,
		       COALESCE((SELECT v.dots FROM retro_votes v WHERE v.card_id = c.id AND v.user_id = $2), 0)
		FROM retro_cards c
		JOIN users u ON u.id = c.author_id
		LEFT JOIN retro_cards rc ON rc.id = c.repeat_of
		LEFT JOIN retros rr ON rr.id = rc.retro_id
		LEFT JOIN sprints rsp ON rsp.id = rr.sprint_id
		WHERE c.retro_id = $1 AND ($3 OR c.author_id = $2)
		ORDER BY c.created_at, c.id`, id, viewerID, revealed)
	if err != nil {
		return b, fmt.Errorf("retro cards: %w", err)
	}
	defer rows.Close()
	b.Cards = []domain.RetroCard{}
	for rows.Next() {
		var (
			c        domain.RetroCard
			authorID int64
			author   string
			repeatID *int64
			repeatTx *string
			repeatSp string
		)
		if err := rows.Scan(&c.ID, &c.Column, &c.Body, &authorID, &author, &c.MergedInto, &c.CreatedAt,
			&repeatID, &repeatTx, &repeatSp, &c.Votes, &c.MyDots); err != nil {
			return b, fmt.Errorf("scan retro card: %w", err)
		}
		c.Mine = authorID == viewerID
		if c.Mine || revealed {
			c.Author = &domain.UserRef{ID: authorID, Name: author}
		}
		if repeatID != nil && repeatTx != nil {
			c.Repeat = &domain.RepeatRef{CardID: *repeatID, Body: *repeatTx, Sprint: repeatSp}
		}
		b.Cards = append(b.Cards, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return b, err
	}

	b.Counts = map[string]int{}
	for _, col := range domain.RetroColumns {
		b.Counts[col] = 0
	}
	crows, err := q.Query(ctx, `SELECT col, count(*) FROM retro_cards WHERE retro_id = $1 GROUP BY col`, id)
	if err != nil {
		return b, fmt.Errorf("retro card counts: %w", err)
	}
	defer crows.Close()
	for crows.Next() {
		var (
			col string
			n   int
		)
		if err := crows.Scan(&col, &n); err != nil {
			return b, err
		}
		b.Counts[col] = n
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return b, err
	}

	var spent int
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(v.dots), 0)::int FROM retro_votes v JOIN retro_cards c ON c.id = v.card_id
		WHERE c.retro_id = $1 AND v.user_id = $2`, id, viewerID).Scan(&spent); err != nil {
		return b, fmt.Errorf("retro dots: %w", err)
	}
	b.DotsLeft = max(b.Dots-spent, 0)

	settings, err := s.GetRetroSettings(ctx, projectID)
	if err != nil {
		return b, err
	}
	b.Pulse.Enabled = settings.PulseEnabled
	var avg *float64
	if err := q.QueryRow(ctx, `SELECT count(*), avg(score)::float8 FROM retro_pulse WHERE retro_id = $1`, id).Scan(&b.Pulse.Answers, &avg); err != nil {
		return b, fmt.Errorf("retro pulse: %w", err)
	}
	if b.Pulse.Answers >= domain.MinPulseAnswers {
		b.Pulse.Average = avg
	}
	var mine int
	switch err := q.QueryRow(ctx, `SELECT score FROM retro_pulse WHERE retro_id = $1 AND user_id = $2`, id, viewerID).Scan(&mine); {
	case err == nil:
		b.Pulse.Mine = &mine
	case !errors.Is(err, pgx.ErrNoRows):
		return b, err
	}
	return b, nil
}

// AddRetroCard writes a card. Cards can be added until the retro closes, so a
// late thought can still go in after the reveal.
func (s *Store) AddRetroCard(ctx context.Context, orgID, id, userID int64, column, body string) (int64, error) {
	if !domain.ValidRetroColumn(column) {
		return 0, invalidf("column must be keep, stop, or start")
	}
	if err := domain.ValidateCardBody(body); err != nil {
		return 0, invalidf("%s", err)
	}
	var cardID int64
	err := s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenRetro(ctx, tx, orgID, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO retro_cards (retro_id, author_id, col, body) VALUES ($1, $2, $3, $4) RETURNING id`,
			id, userID, column, strings.TrimSpace(body)).Scan(&cardID); err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
	return cardID, err
}

// retroCardRow is the part of a card the rules below look at.
type retroCardRow struct {
	author   int64
	column   string
	mergedBy *int64
}

// lockCard reads a card of the retro. A card the caller may not see yet (someone
// else's, before the reveal) is reported as not found, so that its existence is not confirmed.
func lockCard(ctx context.Context, tx txn, id, cardID, viewerID int64, state string) (retroCardRow, error) {
	var c retroCardRow
	err := tx.QueryRow(ctx, `SELECT author_id, col, merged_into FROM retro_cards WHERE id = $1 AND retro_id = $2 FOR UPDATE`, cardID, id).
		Scan(&c.author, &c.column, &c.mergedBy)
	if err != nil {
		return c, notFound(err)
	}
	if state == domain.RetroCollecting && c.author != viewerID {
		return c, ErrNotFound
	}
	return c, nil
}

// EditRetroCard changes the text of the caller's own card while the retro is collecting.
func (s *Store) EditRetroCard(ctx context.Context, orgID, id, cardID, userID int64, body string) error {
	if err := domain.ValidateCardBody(body); err != nil {
		return invalidf("%s", err)
	}
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		c, err := lockCard(ctx, tx, id, cardID, userID, state)
		if err != nil {
			return err
		}
		if c.author != userID {
			return ErrForbidden
		}
		if state != domain.RetroCollecting {
			return invalidf("cards cannot be edited once they are revealed")
		}
		if _, err := tx.Exec(ctx, `UPDATE retro_cards SET body = $2, updated_at = now() WHERE id = $1`, cardID, strings.TrimSpace(body)); err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

// DeleteRetroCard removes a card: its author may while the retro is collecting,
// and the facilitator (manage) may remove any card they can see until it closes. Cards that
// were merged into it become cards of their own again.
func (s *Store) DeleteRetroCard(ctx context.Context, orgID, id, cardID, userID int64, manage bool) error {
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		// Before the reveal a card is only its author's to see, and so to delete.
		c, err := lockCard(ctx, tx, id, cardID, userID, state)
		if err != nil {
			return err
		}
		if c.author != userID && !manage {
			return ErrForbidden
		}
		if c.author == userID && !manage && state != domain.RetroCollecting {
			return invalidf("cards cannot be deleted once they are revealed")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM retro_cards WHERE id = $1`, cardID); err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

// SetRetroCardRepeat marks a card as a repeat of a card from an earlier retro of
// the same project, or clears the mark (repeatOf nil). The author or the facilitator may.
func (s *Store) SetRetroCardRepeat(ctx context.Context, orgID, id, cardID, userID int64, manage bool, repeatOf *int64) error {
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		c, err := lockCard(ctx, tx, id, cardID, userID, state)
		if err != nil {
			return err
		}
		if c.author != userID && !manage {
			return ErrForbidden
		}
		if repeatOf != nil {
			var ok bool
			// An earlier retro of this project, already revealed: its cards are no secret.
			err := tx.QueryRow(ctx, `
				SELECT true FROM retro_cards pc
				JOIN retros pr ON pr.id = pc.retro_id
				JOIN retros me ON me.id = $1
				WHERE pc.id = $2 AND pr.project_id = me.project_id AND pr.id <> me.id
				  AND pr.created_at < me.created_at AND pr.state <> 'collecting'`, id, *repeatOf).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidf("that card is not from an earlier retro of this project")
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE retro_cards SET repeat_of = $2 WHERE id = $1`, cardID, repeatOf); err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

// EarlierRetroCards lists the revealed cards of the project's earlier retros in a
// column, newest first, for choosing what a card repeats.
func (s *Store) EarlierRetroCards(ctx context.Context, orgID, id int64, column string) ([]domain.RepeatRef, error) {
	if !domain.ValidRetroColumn(column) {
		return nil, invalidf("column must be keep, stop, or start")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.body, sp.name
		FROM retros me
		JOIN retros pr ON pr.project_id = me.project_id AND pr.id <> me.id AND pr.created_at < me.created_at AND pr.state <> 'collecting'
		JOIN retro_cards c ON c.retro_id = pr.id AND c.col = $3 AND c.merged_into IS NULL
		JOIN sprints sp ON sp.id = pr.sprint_id
		WHERE me.id = $1 AND me.org_id = $2
		ORDER BY pr.created_at DESC, c.id LIMIT 100`, id, orgID, column)
	if err != nil {
		return nil, fmt.Errorf("earlier retro cards: %w", err)
	}
	defer rows.Close()
	out := []domain.RepeatRef{}
	for rows.Next() {
		var r domain.RepeatRef
		if err := rows.Scan(&r.CardID, &r.Body, &r.Sprint); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RevealRetro turns the collecting retro into the discussion: everyone now sees every card.
func (s *Store) RevealRetro(ctx context.Context, orgID, id int64) error {
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state != domain.RetroCollecting {
			return invalidf("the cards are already revealed")
		}
		_, err = tx.Exec(ctx, `UPDATE retros SET state = 'discussing', revealed_at = now(), version = version + 1 WHERE id = $1`, id)
		return err
	})
}

// MergeRetroCard puts a card into the group headed by target, or, with a nil
// target, makes it a card of its own again. The cards must be in one column.
// Cards already grouped under the one moved go with it, and so do its dots.
func (s *Store) MergeRetroCard(ctx context.Context, orgID, id, cardID int64, target *int64) error {
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state != domain.RetroDiscussing {
			return invalidf("cards can be grouped once they are revealed")
		}
		c, err := lockCard(ctx, tx, id, cardID, 0, state)
		if err != nil {
			return err
		}
		if target == nil {
			if c.mergedBy == nil {
				return invalidf("the card is not in a group")
			}
			if _, err := tx.Exec(ctx, `UPDATE retro_cards SET merged_into = NULL WHERE id = $1`, cardID); err != nil {
				return err
			}
			return bumpRetro(ctx, tx, id)
		}
		if *target == cardID {
			return invalidf("a card cannot be merged into itself")
		}
		t, err := lockCard(ctx, tx, id, *target, 0, state)
		if err != nil {
			return invalidf("the card to merge into is not in this retro")
		}
		if t.mergedBy != nil {
			return invalidf("merge into the card that heads the group")
		}
		if t.column != c.column {
			return invalidf("cards can only be merged within a column")
		}
		// The moved card's own group joins the new one, and its dots are added to the target's.
		if _, err := tx.Exec(ctx, `UPDATE retro_cards SET merged_into = $2 WHERE merged_into = $1`, cardID, *target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE retro_cards SET merged_into = $2 WHERE id = $1`, cardID, *target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO retro_votes (card_id, user_id, dots)
			SELECT $2, user_id, dots FROM retro_votes WHERE card_id = $1
			ON CONFLICT (card_id, user_id) DO UPDATE SET dots = retro_votes.dots + EXCLUDED.dots`, cardID, *target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM retro_votes WHERE card_id = $1`, cardID); err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

// SetRetroDots sets how many of their dots userID puts on a card that heads a
// group; zero takes them off. Each person has dots_per_person across the retro.
func (s *Store) SetRetroDots(ctx context.Context, orgID, id, cardID, userID int64, dots int) error {
	if dots < 0 {
		return invalidf("dots cannot be negative")
	}
	return s.inTx(ctx, func(tx txn) error {
		state, err := lockOpenRetro(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		if state != domain.RetroDiscussing {
			return invalidf("voting opens when the cards are revealed")
		}
		c, err := lockCard(ctx, tx, id, cardID, userID, state)
		if err != nil {
			return err
		}
		if c.mergedBy != nil {
			return invalidf("vote on the card that heads the group")
		}
		var budget, others int
		if err := tx.QueryRow(ctx, `SELECT dots_per_person FROM retros WHERE id = $1`, id).Scan(&budget); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(v.dots), 0)::int FROM retro_votes v JOIN retro_cards k ON k.id = v.card_id
			WHERE k.retro_id = $1 AND v.user_id = $2 AND v.card_id <> $3`, id, userID, cardID).Scan(&others); err != nil {
			return err
		}
		if others+dots > budget {
			return invalidf("you have %d dots in all and %d are on other cards", budget, others)
		}
		if dots == 0 {
			_, err = tx.Exec(ctx, `DELETE FROM retro_votes WHERE card_id = $1 AND user_id = $2`, cardID, userID)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO retro_votes (card_id, user_id, dots) VALUES ($1, $2, $3)
				ON CONFLICT (card_id, user_id) DO UPDATE SET dots = EXCLUDED.dots`, cardID, userID, dots)
		}
		if err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

// SetRetroPulse records the caller's 1 to 5 health score, or removes it (nil).
func (s *Store) SetRetroPulse(ctx context.Context, orgID, id, userID int64, score *int) error {
	if score != nil && (*score < domain.MinPulseScore || *score > domain.MaxPulseScore) {
		return invalidf("score must be between %d and %d", domain.MinPulseScore, domain.MaxPulseScore)
	}
	return s.inTx(ctx, func(tx txn) error {
		if _, err := lockOpenRetro(ctx, tx, orgID, id); err != nil {
			return err
		}
		var projectID int64
		if err := tx.QueryRow(ctx, `SELECT project_id FROM retros WHERE id = $1`, id).Scan(&projectID); err != nil {
			return err
		}
		var enabled bool
		switch err := tx.QueryRow(ctx, `SELECT pulse_enabled FROM project_retro_settings WHERE project_id = $1`, projectID).Scan(&enabled); {
		case errors.Is(err, pgx.ErrNoRows):
			enabled = domain.DefaultRetroSettings().PulseEnabled
		case err != nil:
			return err
		}
		if !enabled {
			return invalidf("the team health pulse is turned off for this project")
		}
		var err error
		if score == nil {
			_, err = tx.Exec(ctx, `DELETE FROM retro_pulse WHERE retro_id = $1 AND user_id = $2`, id, userID)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO retro_pulse (retro_id, user_id, score) VALUES ($1, $2, $3)
				ON CONFLICT (retro_id, user_id) DO UPDATE SET score = EXCLUDED.score`, id, userID, *score)
		}
		if err != nil {
			return err
		}
		return bumpRetro(ctx, tx, id)
	})
}

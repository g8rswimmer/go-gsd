-- +goose Up
-- Retro cards, dot votes, and the team health pulse (FR-71, FR-75, FR-76).
--   column      keep, stop or start; a constrained value so other formats can be added later
--   merged_into the card that heads this card's group; null for a card that heads (or is in no) group
--   repeat_of   a card of an earlier retro in the same project that this one repeats
CREATE TABLE retro_cards (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    retro_id    BIGINT      NOT NULL REFERENCES retros (id) ON DELETE CASCADE,
    author_id   BIGINT      NOT NULL REFERENCES users (id),
    col         TEXT        NOT NULL CHECK (col IN ('keep', 'stop', 'start')),
    body        TEXT        NOT NULL CHECK (body <> ''),
    merged_into BIGINT      REFERENCES retro_cards (id) ON DELETE SET NULL,
    repeat_of   BIGINT      REFERENCES retro_cards (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX retro_cards_retro ON retro_cards (retro_id);
CREATE INDEX retro_cards_repeat ON retro_cards (repeat_of) WHERE repeat_of IS NOT NULL;

-- A person's dots on a card that heads a group. Their total across the retro
-- may not exceed retros.dots_per_person; the store checks that in a transaction.
CREATE TABLE retro_votes (
    card_id BIGINT NOT NULL REFERENCES retro_cards (id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users (id),
    dots    INT    NOT NULL CHECK (dots >= 1),
    PRIMARY KEY (card_id, user_id)
);

-- The team health pulse. Stored with the person so each can change their own
-- score; the API only ever returns the caller's own and the aggregate.
CREATE TABLE retro_pulse (
    retro_id BIGINT NOT NULL REFERENCES retros (id) ON DELETE CASCADE,
    user_id  BIGINT NOT NULL REFERENCES users (id),
    score    INT    NOT NULL CHECK (score BETWEEN 1 AND 5),
    PRIMARY KEY (retro_id, user_id)
);

-- +goose Down
DROP TABLE retro_pulse;
DROP TABLE retro_votes;
DROP TABLE retro_cards;

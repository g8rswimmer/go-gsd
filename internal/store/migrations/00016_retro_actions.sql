-- +goose Up
-- Retro action items (FR-72). An action is an ordinary ticket (type task, label
-- retro) linked to the retro that agreed it, and optionally to the card it came from.
-- Deleting the ticket removes the link; unlinking keeps the ticket.
CREATE TABLE retro_actions (
    retro_id       BIGINT      NOT NULL REFERENCES retros (id) ON DELETE CASCADE,
    ticket_id      BIGINT      NOT NULL UNIQUE REFERENCES tickets (id) ON DELETE CASCADE,
    source_card_id BIGINT      REFERENCES retro_cards (id) ON DELETE SET NULL,
    created_by     BIGINT      NOT NULL REFERENCES users (id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (retro_id, ticket_id)
);
CREATE INDEX retro_actions_retro ON retro_actions (retro_id);

-- +goose Down
DROP TABLE retro_actions;

-- +goose Up
-- Grooming sessions (planning poker, FR-63). A session belongs to a project and
-- holds an ordered queue of its tickets; participants vote on one ticket at a
-- time. version is bumped by every change so live viewers know to refresh.
CREATE TABLE grooming_sessions (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id         BIGINT      NOT NULL REFERENCES orgs (id),
    project_id     BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name           TEXT        NOT NULL,
    state          TEXT        NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'active', 'closed')),
    facilitator_id BIGINT      NOT NULL REFERENCES users (id),
    version        BIGINT      NOT NULL DEFAULT 1,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at     TIMESTAMPTZ,
    closed_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX grooming_sessions_project_name ON grooming_sessions (project_id, lower(name));

--   state   pending (queued), voting (the current ticket), revealed (votes
--           shown), accepted (points written to the ticket), skipped
--   round   starts at 1; a re-vote begins the next round
CREATE TABLE grooming_session_tickets (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id   BIGINT      NOT NULL REFERENCES grooming_sessions (id) ON DELETE CASCADE,
    ticket_id    BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    position     INT         NOT NULL,
    state        TEXT        NOT NULL DEFAULT 'pending'
                 CHECK (state IN ('pending', 'voting', 'revealed', 'accepted', 'skipped')),
    round        INT         NOT NULL DEFAULT 1,
    final_points INT,
    accepted_by  BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    accepted_at  TIMESTAMPTZ,
    UNIQUE (session_id, ticket_id)
);
CREATE INDEX grooming_session_tickets_order ON grooming_session_tickets (session_id, position);
-- At most one ticket is open for voting or revealed at a time.
CREATE UNIQUE INDEX grooming_one_current ON grooming_session_tickets (session_id)
    WHERE state IN ('voting', 'revealed');

-- value is NULL for "?" (no estimate); otherwise a Fibonacci deck value.
CREATE TABLE grooming_votes (
    session_ticket_id BIGINT      NOT NULL REFERENCES grooming_session_tickets (id) ON DELETE CASCADE,
    round             INT         NOT NULL,
    user_id           BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    value             INT         CHECK (value IN (1, 2, 3, 5, 8, 13)),
    voted_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_ticket_id, round, user_id)
);

-- +goose Down
DROP TABLE grooming_votes;
DROP TABLE grooming_session_tickets;
DROP TABLE grooming_sessions;

-- +goose Up
-- Sprints belong to a project; a project has at most one active sprint at a time.
CREATE TABLE sprints (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id       BIGINT      NOT NULL REFERENCES orgs (id),
    project_id   BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name         TEXT        NOT NULL,
    goal         TEXT        NOT NULL DEFAULT '',
    state        TEXT        NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'active', 'closed')),
    starts_on    DATE,
    ends_on      DATE,
    started_at   TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (starts_on IS NULL OR ends_on IS NULL OR starts_on <= ends_on)
);
CREATE UNIQUE INDEX sprints_project_name ON sprints (project_id, lower(name));
CREATE UNIQUE INDEX sprints_one_active ON sprints (project_id) WHERE state = 'active';

-- rank orders the backlog and sprints (FR-21): smaller is higher. Ranks are
-- spaced 2^20 apart so moving a ticket usually rewrites one row; when two
-- neighbors run out of room the project's ranks are renumbered.
ALTER TABLE tickets
    ADD COLUMN rank      BIGINT,
    ADD COLUMN sprint_id BIGINT REFERENCES sprints (id) ON DELETE SET NULL;
UPDATE tickets t SET rank = r.n * 1048576
FROM (SELECT id, row_number() OVER (PARTITION BY project_id ORDER BY number) AS n FROM tickets) r
WHERE t.id = r.id;
ALTER TABLE tickets ALTER COLUMN rank SET NOT NULL;
CREATE INDEX tickets_project_rank ON tickets (project_id, rank);
CREATE INDEX tickets_sprint_rank ON tickets (sprint_id, rank);

-- Frozen facts about a sprint's scope, so later edits never rewrite history.
--   committed       the ticket was in the sprint when it started
--   points_at_start its points at that moment (NULL: unestimated)
--   added_at        when it joined after the start (committed = false)
--   removed_at      when it left mid-sprint
--   points_at_end   its points when the sprint was completed
--   completed       it was done when the sprint was completed
CREATE TABLE sprint_tickets_snapshot (
    sprint_id       BIGINT  NOT NULL REFERENCES sprints (id) ON DELETE CASCADE,
    ticket_id       BIGINT  NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    committed       BOOLEAN NOT NULL,
    points_at_start INT,
    added_at        TIMESTAMPTZ,
    removed_at      TIMESTAMPTZ,
    points_at_end   INT,
    completed       BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (sprint_id, ticket_id)
);
CREATE INDEX sprint_snapshot_ticket ON sprint_tickets_snapshot (ticket_id);

-- Scope changes (FR-64) are recorded in ticket history against the sprint.
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added', 'scope_changed'));
ALTER TABLE ticket_events ADD COLUMN sprint_id BIGINT REFERENCES sprints (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE ticket_events DROP COLUMN sprint_id;
DELETE FROM ticket_events WHERE type = 'scope_changed';
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added'));
DROP TABLE sprint_tickets_snapshot;
DROP INDEX tickets_sprint_rank;
DROP INDEX tickets_project_rank;
ALTER TABLE tickets DROP COLUMN sprint_id, DROP COLUMN rank;
DROP TABLE sprints;

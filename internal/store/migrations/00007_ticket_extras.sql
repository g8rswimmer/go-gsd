-- +goose Up
-- Components map work to an owning team (FR-43).
CREATE TABLE components (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id        BIGINT      NOT NULL REFERENCES orgs (id),
    project_id    BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name          TEXT        NOT NULL,
    owner_team_id BIGINT      REFERENCES teams (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX components_project_name ON components (project_id, lower(name));

-- Due dates are calendar dates, not instants (FR-44).
ALTER TABLE tickets
    ADD COLUMN due_date     DATE,
    ADD COLUMN component_id BIGINT REFERENCES components (id) ON DELETE SET NULL;
CREATE INDEX tickets_due ON tickets (project_id, due_date) WHERE due_date IS NOT NULL;
CREATE INDEX tickets_component ON tickets (component_id);

-- One template per ticket type per project (FR-48).
CREATE TABLE ticket_templates (
    project_id BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    type       TEXT   NOT NULL CHECK (type IN ('epic', 'story', 'task', 'bug', 'sub-task')),
    body       TEXT   NOT NULL DEFAULT '',
    checklist  JSONB  NOT NULL DEFAULT '[]',
    PRIMARY KEY (project_id, type)
);

CREATE TABLE ticket_checklist_items (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id BIGINT  NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    position  INT     NOT NULL,
    text      TEXT    NOT NULL,
    done      BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX checklist_ticket ON ticket_checklist_items (ticket_id, position, id);

-- Saved form-based filters (FR-60): personal, or shared with the project.
CREATE TABLE saved_filters (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id     BIGINT      NOT NULL REFERENCES orgs (id),
    project_id BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    owner_id   BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    shared     BOOLEAN     NOT NULL DEFAULT false,
    params     JSONB       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX saved_filters_owner_name ON saved_filters (project_id, owner_id, lower(name));

-- +goose Down
DROP TABLE saved_filters;
DROP TABLE ticket_checklist_items;
DROP TABLE ticket_templates;
DROP INDEX tickets_component;
DROP INDEX tickets_due;
ALTER TABLE tickets DROP COLUMN component_id, DROP COLUMN due_date;
DROP TABLE components;

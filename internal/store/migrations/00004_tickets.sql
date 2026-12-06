-- +goose Up
CREATE TABLE tickets (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id      BIGINT      NOT NULL REFERENCES orgs (id),
    project_id  BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number      BIGINT      NOT NULL,
    type        TEXT        NOT NULL CHECK (type IN ('epic', 'story', 'task', 'bug', 'sub-task')),
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    priority    TEXT        NOT NULL DEFAULT 'medium'
                CHECK (priority IN ('lowest', 'low', 'medium', 'high', 'highest')),
    status_id   BIGINT      NOT NULL REFERENCES statuses (id),
    assignee_id BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    reporter_id BIGINT      NOT NULL REFERENCES users (id),
    parent_id   BIGINT      REFERENCES tickets (id) ON DELETE SET NULL,
    points      INT         CHECK (points BETWEEN 0 AND 1000),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at TIMESTAMPTZ,
    UNIQUE (project_id, number)
);
CREATE INDEX tickets_project_status ON tickets (project_id, status_id);
CREATE INDEX tickets_assignee ON tickets (assignee_id);
CREATE INDEX tickets_parent ON tickets (parent_id);

CREATE TABLE ticket_labels (
    ticket_id BIGINT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    label     TEXT   NOT NULL,
    PRIMARY KEY (ticket_id, label)
);
CREATE INDEX ticket_labels_label ON ticket_labels (label);

CREATE TABLE comments (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id  BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    author_id  BIGINT      NOT NULL REFERENCES users (id),
    body       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX comments_ticket ON comments (ticket_id, id);

-- Append-only history; the source of truth for metrics. Rows are written in the
-- same transaction as the change they describe.
CREATE TABLE ticket_events (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id      BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    actor_id       BIGINT      NOT NULL REFERENCES users (id),
    type           TEXT        NOT NULL
                   CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added')),
    field          TEXT,
    old_value      TEXT,
    new_value      TEXT,
    from_status_id BIGINT      REFERENCES statuses (id) ON DELETE SET NULL,
    to_status_id   BIGINT      REFERENCES statuses (id) ON DELETE SET NULL,
    at             TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ticket_events_ticket ON ticket_events (ticket_id, id);
CREATE INDEX ticket_events_at ON ticket_events (at);

-- +goose Down
DROP TABLE ticket_events;
DROP TABLE comments;
DROP TABLE ticket_labels;
DROP TABLE tickets;

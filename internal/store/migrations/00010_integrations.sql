-- +goose Up

-- Accounts the system acts as (the GitHub integration, the intake API). They
-- appear in history but cannot sign in, and are left out of people pickers.
ALTER TABLE users ADD COLUMN system BOOLEAN NOT NULL DEFAULT false;

-- Intake API (FR-42): tickets created from outside carry a key that groups or
-- skips repeats; occurrences counts how many times it arrived.
ALTER TABLE tickets ADD COLUMN dedupe_key TEXT;
ALTER TABLE tickets ADD COLUMN occurrences INT NOT NULL DEFAULT 1;
CREATE INDEX tickets_dedupe ON tickets (project_id, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- A change to a ticket's linked work shows in its history.
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added', 'scope_changed', 'deferred', 'linked'));

-- Branches, pull requests, and commits that name a ticket (FR-36).
CREATE TABLE ticket_external_links (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id      BIGINT      NOT NULL REFERENCES orgs (id),
    ticket_id   BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    kind        TEXT        NOT NULL CHECK (kind IN ('pull_request', 'branch', 'commit')),
    external_id TEXT        NOT NULL,
    repo        TEXT        NOT NULL,
    title       TEXT        NOT NULL DEFAULT '',
    url         TEXT        NOT NULL DEFAULT '',
    state       TEXT        NOT NULL CHECK (state IN ('open', 'draft', 'merged', 'closed', 'active', 'deleted')),
    author      TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (ticket_id, kind, external_id)
);
CREATE INDEX ticket_external_links_ticket ON ticket_external_links (ticket_id);

-- What a project does when a linked pull request opens or merges (FR-37, FR-47).
-- A project with no row only records the links.
CREATE TABLE project_github_rules (
    project_id           BIGINT      PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    org_id               BIGINT      NOT NULL REFERENCES orgs (id),
    on_opened_status_id  BIGINT      REFERENCES statuses (id) ON DELETE SET NULL,
    on_merged_status_id  BIGINT      REFERENCES statuses (id) ON DELETE SET NULL,
    close_when_all_merged BOOLEAN    NOT NULL DEFAULT false,
    reopen_on_new_pr     BOOLEAN     NOT NULL DEFAULT false,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Background work, claimed with FOR UPDATE SKIP LOCKED.
CREATE TABLE jobs (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         TEXT        NOT NULL,
    payload      JSONB       NOT NULL DEFAULT '{}',
    run_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempts     INT         NOT NULL DEFAULT 0,
    max_attempts INT         NOT NULL DEFAULT 6,
    status       TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed')),
    locked_at    TIMESTAMPTZ,
    last_error   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at  TIMESTAMPTZ
);
CREATE INDEX jobs_due ON jobs (run_at) WHERE status = 'pending';

-- How far the event tailer has read, so each ticket event fans out once.
CREATE TABLE event_cursors (
    name    TEXT   PRIMARY KEY,
    last_id BIGINT NOT NULL
);
INSERT INTO event_cursors (name, last_id) SELECT 'webhooks', COALESCE(max(id), 0) FROM ticket_events;

-- Outbound webhooks (FR-39). since_event_id keeps a new endpoint from receiving history.
CREATE TABLE webhook_endpoints (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id         BIGINT      NOT NULL REFERENCES orgs (id),
    project_id     BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    url            TEXT        NOT NULL,
    secret_enc     BYTEA       NOT NULL,
    events         TEXT[]      NOT NULL DEFAULT '{}',
    active         BOOLEAN     NOT NULL DEFAULT true,
    since_event_id BIGINT      NOT NULL DEFAULT 0,
    created_by     BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX webhook_endpoints_project ON webhook_endpoints (project_id);

CREATE TABLE webhook_deliveries (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    endpoint_id     BIGINT      NOT NULL REFERENCES webhook_endpoints (id) ON DELETE CASCADE,
    event           TEXT        NOT NULL,
    ticket_event_id BIGINT,
    payload         JSONB       NOT NULL,
    status          TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'failed')),
    attempts        INT         NOT NULL DEFAULT 0,
    response_code   INT,
    error           TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ
);
CREATE INDEX webhook_deliveries_endpoint ON webhook_deliveries (endpoint_id, id DESC);

-- In-app notifications (FR-40) and reminders (FR-46).
CREATE TABLE notifications (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id     BIGINT      NOT NULL REFERENCES orgs (id),
    user_id    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    ticket_id  BIGINT      REFERENCES tickets (id) ON DELETE CASCADE,
    type       TEXT        NOT NULL CHECK (type IN ('assigned', 'mentioned', 'commented', 'reminder', 'escalation')),
    actor_id   BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    data       JSONB       NOT NULL DEFAULT '{}',
    read_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notifications_user ON notifications (user_id, id DESC);
CREATE INDEX notifications_unread ON notifications (user_id) WHERE read_at IS NULL;

-- Which reminders have gone out, so each fires once per ticket and due date.
CREATE TABLE reminder_log (
    ticket_id BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    due_date  DATE        NOT NULL,
    kind      TEXT        NOT NULL CHECK (kind IN ('due', 'overdue', 'escalation')),
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (ticket_id, due_date, kind)
);

-- Tokens that let a script create tickets in one project (FR-42).
CREATE TABLE intake_tokens (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id       BIGINT      NOT NULL REFERENCES orgs (id),
    project_id   BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name         TEXT        NOT NULL,
    token_hash   BYTEA       NOT NULL UNIQUE,
    created_by   BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);

-- +goose Down
DROP TABLE intake_tokens;
DROP TABLE reminder_log;
DROP TABLE notifications;
DROP TABLE webhook_deliveries;
DROP TABLE webhook_endpoints;
DROP TABLE event_cursors;
DROP TABLE jobs;
DROP TABLE project_github_rules;
DROP TABLE ticket_external_links;
DELETE FROM ticket_events WHERE type = 'linked';
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added', 'scope_changed', 'deferred'));
DROP INDEX tickets_dedupe;
ALTER TABLE tickets DROP COLUMN occurrences, DROP COLUMN dedupe_key;
-- System accounts stay (history refers to them) but become ordinary, unusable users.
ALTER TABLE users DROP COLUMN system;

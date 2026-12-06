-- +goose Up
CREATE TABLE projects (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id          BIGINT      NOT NULL REFERENCES orgs (id),
    key             TEXT        NOT NULL,
    name            TEXT        NOT NULL,
    team_id         BIGINT      REFERENCES teams (id) ON DELETE SET NULL,
    next_ticket_num BIGINT      NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (org_id, key)
);

-- No row for a user means an implicit read-only viewer.
CREATE TABLE project_members (
    project_id BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       TEXT   NOT NULL CHECK (role IN ('contributor', 'maintainer', 'project_admin')),
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_user ON project_members (user_id);

-- One workflow per project.
CREATE TABLE workflows (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id     BIGINT NOT NULL REFERENCES orgs (id),
    project_id BIGINT NOT NULL UNIQUE REFERENCES projects (id) ON DELETE CASCADE,
    name       TEXT   NOT NULL
);

CREATE TABLE statuses (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workflow_id BIGINT NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    name        TEXT   NOT NULL,
    category    TEXT   NOT NULL CHECK (category IN ('todo', 'in_progress', 'done')),
    position    INT    NOT NULL,
    UNIQUE (workflow_id, name)
);

-- +goose Down
DROP TABLE statuses;
DROP TABLE workflows;
DROP TABLE project_members;
DROP TABLE projects;

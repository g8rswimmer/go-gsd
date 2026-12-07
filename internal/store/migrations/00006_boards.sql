-- +goose Up
CREATE TABLE boards (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id     BIGINT      NOT NULL REFERENCES orgs (id),
    project_id BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    type       TEXT        NOT NULL CHECK (type IN ('kanban', 'scrum')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX boards_project_name ON boards (project_id, lower(name));

CREATE TABLE board_columns (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board_id  BIGINT NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    name      TEXT   NOT NULL,
    position  INT    NOT NULL,
    wip_limit INT    CHECK (wip_limit BETWEEN 1 AND 999)
);
CREATE INDEX board_columns_board ON board_columns (board_id, position);

-- A column maps one or more statuses; a status sits in at most one column of a
-- board. Statuses mapped to no column form the Kanban backlog (FR-61).
CREATE TABLE column_statuses (
    board_id  BIGINT NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    column_id BIGINT NOT NULL REFERENCES board_columns (id) ON DELETE CASCADE,
    status_id BIGINT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
    PRIMARY KEY (column_id, status_id),
    UNIQUE (board_id, status_id)
);

-- Give every existing project a default Kanban board: one column per status
-- except the first (the backlog status), in workflow order.
INSERT INTO boards (org_id, project_id, name, type)
SELECT org_id, id, 'Kanban board', 'kanban' FROM projects;

INSERT INTO board_columns (board_id, name, position)
SELECT b.id, s.name, s.position
FROM boards b
JOIN workflows w ON w.project_id = b.project_id
JOIN statuses s ON s.workflow_id = w.id
WHERE s.position > (SELECT min(position) FROM statuses WHERE workflow_id = w.id);

INSERT INTO column_statuses (board_id, column_id, status_id)
SELECT c.board_id, c.id, s.id
FROM board_columns c
JOIN boards b ON b.id = c.board_id
JOIN workflows w ON w.project_id = b.project_id
JOIN statuses s ON s.workflow_id = w.id AND s.name = c.name;

-- +goose Down
DROP TABLE column_statuses;
DROP TABLE board_columns;
DROP TABLE boards;

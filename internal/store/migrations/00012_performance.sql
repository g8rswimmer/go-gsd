-- +goose Up

-- Indexes found by measuring a 50,000-ticket project (docs/operator-guide.md, "Performance").
--
-- Most of a long-lived project's tickets are done. The board, the backlog, the
-- counts, and the reports all ask about open work or recently finished work, and
-- both are a small slice that a partial index reaches without reading the rest.
CREATE INDEX tickets_open ON tickets (project_id, status_id) WHERE resolved_at IS NULL;
CREATE INDEX tickets_resolved ON tickets (project_id, resolved_at) WHERE resolved_at IS NOT NULL;

-- A sprint's counts and points come from an index alone.
CREATE INDEX tickets_sprint_cover ON tickets (sprint_id) INCLUDE (points, resolved_at);

-- +goose Down

DROP INDEX tickets_sprint_cover;

DROP INDEX tickets_resolved;
DROP INDEX tickets_open;

-- +goose Up
-- Which statuses count as "being worked on" for cycle time (FR-55). A board with
-- no rows uses the project's in-progress-category statuses.
CREATE TABLE board_cycle_statuses (
    board_id  BIGINT NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    status_id BIGINT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
    PRIMARY KEY (board_id, status_id)
);

-- Deferrals (FR-50): a due date pushed later, or unfinished work leaving a
-- running sprint.
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added', 'scope_changed', 'deferred'));
CREATE INDEX ticket_events_type_at ON ticket_events (type, at);

-- +goose Down
DROP INDEX ticket_events_type_at;
DELETE FROM ticket_events WHERE type = 'deferred';
ALTER TABLE ticket_events DROP CONSTRAINT ticket_events_type_check;
ALTER TABLE ticket_events ADD CONSTRAINT ticket_events_type_check
    CHECK (type IN ('created', 'field_changed', 'status_changed', 'comment_added', 'scope_changed'));
DROP TABLE board_cycle_statuses;

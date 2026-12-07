-- +goose Up
-- A status marked as a global target can be reached from any status (FR-52).
ALTER TABLE statuses ADD COLUMN is_global_target BOOLEAN NOT NULL DEFAULT false;

-- Phase 1 allowed any-to-any moves. Keep that behavior for existing workflows;
-- project maintainers can tighten it from the workflow editor.
UPDATE statuses SET is_global_target = true;

-- Explicit one-way transitions between statuses (FR-14). Two transitions are
-- needed to allow moving back and forth.
CREATE TABLE transitions (
    workflow_id    BIGINT NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    from_status_id BIGINT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
    to_status_id   BIGINT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
    PRIMARY KEY (from_status_id, to_status_id),
    CHECK (from_status_id <> to_status_id)
);
CREATE INDEX transitions_workflow ON transitions (workflow_id);

-- Status names are unique within a workflow regardless of case.
ALTER TABLE statuses DROP CONSTRAINT statuses_workflow_id_name_key;
CREATE UNIQUE INDEX statuses_workflow_name ON statuses (workflow_id, lower(name));

-- +goose Down
DROP INDEX statuses_workflow_name;
ALTER TABLE statuses ADD CONSTRAINT statuses_workflow_id_name_key UNIQUE (workflow_id, name);
DROP TABLE transitions;
ALTER TABLE statuses DROP COLUMN is_global_target;

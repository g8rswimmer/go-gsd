-- +goose Up
-- Sprint retrospectives (FR-69 on). One retro per sprint. version is bumped by
-- every change so live viewers know to refresh (the live stream arrives with M5).
--   state        collecting (people write), discussing (cards revealed), closed
--   goal_result  how the team judges the sprint goal; null until they do
--   metrics      the sprint data as the team saw it, written when the retro closes
CREATE TABLE retros (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id          BIGINT      NOT NULL REFERENCES orgs (id),
    project_id      BIGINT      NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    sprint_id       BIGINT      NOT NULL UNIQUE REFERENCES sprints (id) ON DELETE CASCADE,
    state           TEXT        NOT NULL DEFAULT 'collecting' CHECK (state IN ('collecting', 'discussing', 'closed')),
    facilitator_id  BIGINT      NOT NULL REFERENCES users (id),
    version         BIGINT      NOT NULL DEFAULT 1,
    dots_per_person INT         NOT NULL CHECK (dots_per_person BETWEEN 1 AND 10),
    goal_result     TEXT        CHECK (goal_result IN ('met', 'partly', 'not')),
    goal_note       TEXT        NOT NULL DEFAULT '',
    metrics         JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    revealed_at     TIMESTAMPTZ,
    closed_at       TIMESTAMPTZ
);
CREATE INDEX retros_project_created ON retros (project_id, created_at DESC);

-- Per-project retro settings. A project with no row uses the defaults below.
--   action_due_days  an action item's due date is pre-filled this many days out
--   dots_per_person  votes each person may spend on cards in a retro
CREATE TABLE project_retro_settings (
    project_id      BIGINT  PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    action_due_days INT     NOT NULL DEFAULT 14 CHECK (action_due_days BETWEEN 1 AND 90),
    dots_per_person INT     NOT NULL DEFAULT 3 CHECK (dots_per_person BETWEEN 1 AND 10),
    pulse_enabled   BOOLEAN NOT NULL DEFAULT true
);

-- +goose Down
DROP TABLE project_retro_settings;
DROP TABLE retros;

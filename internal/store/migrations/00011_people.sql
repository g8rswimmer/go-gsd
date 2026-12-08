-- +goose Up

-- A disabled account keeps its history (comments, events, assignments) but can
-- no longer sign in, be assigned work, or be notified.
ALTER TABLE users ADD COLUMN disabled_at TIMESTAMPTZ;

-- +goose Down

ALTER TABLE users DROP COLUMN disabled_at;

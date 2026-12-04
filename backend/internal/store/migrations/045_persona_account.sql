-- +goose Up
ALTER TABLE personas ADD COLUMN account TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE personas DROP COLUMN account;

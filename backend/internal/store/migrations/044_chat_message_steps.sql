-- +goose Up
ALTER TABLE chat_messages ADD COLUMN steps TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE chat_messages DROP COLUMN steps;

-- +goose Up
CREATE TABLE hub_sessions (
    token      TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL,
    persona_id TEXT NOT NULL,
    chat_id    TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE hub_sessions;

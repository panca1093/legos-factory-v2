-- +goose Up
CREATE TABLE personas (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL,
    name          TEXT NOT NULL,
    color         TEXT NOT NULL,
    soul          TEXT NOT NULL,
    template      TEXT NOT NULL DEFAULT '',
    harness       TEXT NOT NULL,
    model         TEXT NOT NULL DEFAULT '',
    permission    TEXT NOT NULL,
    mcp_allow     TEXT NOT NULL DEFAULT '[]',
    skills        TEXT NOT NULL DEFAULT '[]',
    greeting_rank INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    UNIQUE (user_id, name)
);
ALTER TABLE chats ADD COLUMN persona_id TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_messages ADD COLUMN persona_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE chat_messages DROP COLUMN persona_id;
ALTER TABLE chats DROP COLUMN persona_id;
DROP TABLE personas;

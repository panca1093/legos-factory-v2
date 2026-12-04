-- +goose Up
CREATE TABLE mailbox_messages (
    id         TEXT PRIMARY KEY,
    thread_id  TEXT NOT NULL,
    kind       TEXT NOT NULL,
    from_kind  TEXT NOT NULL,
    from_id    TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    idem_key   TEXT,
    created_at INTEGER NOT NULL
);

CREATE TABLE mailbox_deliveries (
    id            TEXT PRIMARY KEY,
    message_id    TEXT NOT NULL REFERENCES mailbox_messages(id) ON DELETE CASCADE,
    thread_id     TEXT NOT NULL,
    lane          TEXT NOT NULL,
    to_id         TEXT NOT NULL DEFAULT '',
    origin        TEXT NOT NULL,
    trust         TEXT NOT NULL,
    hop           INTEGER NOT NULL,
    parent_id     TEXT NOT NULL DEFAULT '',
    state         TEXT NOT NULL,
    acted         INTEGER NOT NULL DEFAULT 0,
    tainted       INTEGER NOT NULL DEFAULT 0,
    taint_sources TEXT NOT NULL DEFAULT '[]',
    attempt       INTEGER NOT NULL DEFAULT 1,
    error         TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_mailbox_messages_idem ON mailbox_messages(thread_id, idem_key);
CREATE INDEX idx_mailbox_deliveries_lane ON mailbox_deliveries(lane, state, created_at);
CREATE INDEX idx_mailbox_deliveries_thread ON mailbox_deliveries(thread_id);

-- +goose Down
DROP TABLE mailbox_deliveries;
DROP TABLE mailbox_messages;

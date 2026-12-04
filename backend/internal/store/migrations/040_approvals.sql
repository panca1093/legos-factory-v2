-- +goose Up
CREATE TABLE approvals (
    id            TEXT PRIMARY KEY,
    delivery_id   TEXT NOT NULL,
    thread_id     TEXT NOT NULL,
    persona_id    TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    server        TEXT NOT NULL,
    tool          TEXT NOT NULL,
    input         TEXT NOT NULL DEFAULT '',
    class         TEXT NOT NULL,
    reason        TEXT NOT NULL,
    taint_sources TEXT NOT NULL DEFAULT '[]',
    state         TEXT NOT NULL,
    decided_at    INTEGER,
    created_at    INTEGER NOT NULL
);
CREATE INDEX idx_approvals_thread ON approvals(thread_id, state);

-- +goose Down
DROP TABLE approvals;

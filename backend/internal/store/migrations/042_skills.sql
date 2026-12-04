-- +goose Up
CREATE TABLE skill_sources (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL,
    ref            TEXT NOT NULL,
    name           TEXT NOT NULL,
    last_synced_at INTEGER,
    last_error     TEXT NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL
);
CREATE TABLE skills (
    id          TEXT PRIMARY KEY,
    source_id   TEXT NOT NULL REFERENCES skill_sources(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL,
    plugin      TEXT NOT NULL DEFAULT '',
    version     TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL,
    sha         TEXT NOT NULL,
    installed   INTEGER NOT NULL DEFAULT 0,
    orphaned    INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX skills_source ON skills(source_id);

-- +goose Down
DROP TABLE skills;
DROP TABLE skill_sources;

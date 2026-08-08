-- Initial schema. Mirrors the frontend projects.json model so Phase 1 can
-- populate it directly. Photos/EXIF tables land in a later migration.

CREATE TABLE IF NOT EXISTS projects (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('software', 'game')),
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    language    TEXT NOT NULL DEFAULT '',
    stack       TEXT,               -- JSON array
    engine      TEXT,
    stars       INTEGER NOT NULL DEFAULT 0,
    tags        TEXT NOT NULL DEFAULT '[]', -- JSON array
    url         TEXT NOT NULL,
    website     TEXT,
    docs        TEXT,
    archived    INTEGER NOT NULL DEFAULT 0,
    featured    INTEGER NOT NULL DEFAULT 0,
    platforms   TEXT,               -- JSON array
    status      TEXT,
    screenshots INTEGER,
    pushed_at   TEXT,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Hand-curated overrides that must survive a GitHub re-sync (descriptions,
-- featured flags, docs, pretty names). Applied on top of synced rows.
CREATE TABLE IF NOT EXISTS project_overrides (
    id          TEXT PRIMARY KEY,
    name        TEXT,
    description TEXT,
    featured    INTEGER,
    docs        TEXT,
    tags        TEXT,               -- JSON array
    website     TEXT
);

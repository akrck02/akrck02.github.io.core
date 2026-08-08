-- Albums table: explicit metadata for photo albums
CREATE TABLE IF NOT EXISTS albums (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    cover_photo_id TEXT REFERENCES photos(id) ON DELETE SET NULL,
    created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Backfill 'default' album from any existing photos
INSERT INTO albums (id, name, description)
SELECT 'default', 'Default', 'Default photo album'
WHERE EXISTS (SELECT 1 FROM photos WHERE album = 'default')
ON CONFLICT(id) DO NOTHING;

-- Link table between photos and projects (software or game)
CREATE TABLE IF NOT EXISTS project_photos (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    photo_id   TEXT NOT NULL REFERENCES photos(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL DEFAULT 'screenshot' CHECK (kind IN ('screenshot', 'banner', 'icon', 'gallery')),
    position   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (project_id, photo_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_project_photos_project ON project_photos(project_id);
CREATE INDEX IF NOT EXISTS idx_project_photos_photo ON project_photos(photo_id);

-- Photos and their EXIF metadata. Originals live on disk (original_path);
-- derivatives (thumb/display) are content-addressed by id under the derived dir.

CREATE TABLE IF NOT EXISTS photos (
    id            TEXT PRIMARY KEY,   -- content hash of the original
    album         TEXT NOT NULL DEFAULT 'default',
    name          TEXT NOT NULL,      -- original filename
    original_path TEXT NOT NULL,      -- path to the original on disk
    width         INTEGER NOT NULL,   -- full (auto-oriented) dimensions
    height        INTEGER NOT NULL,
    lqip          TEXT,               -- tiny blurred data: URI
    taken_at      TEXT,               -- from EXIF, for ordering
    created_at    TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_photos_album ON photos(album);

CREATE TABLE IF NOT EXISTS photo_exif (
    photo_id     TEXT PRIMARY KEY REFERENCES photos(id) ON DELETE CASCADE,
    camera       TEXT,
    lens         TEXT,
    aperture     TEXT,
    shutter      TEXT,
    iso          INTEGER,
    focal_length TEXT,
    taken_at     TEXT,
    gps_lat      REAL,
    gps_lng      REAL
);

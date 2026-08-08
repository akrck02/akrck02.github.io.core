package dal

import (
	"database/sql"

	"github.com/akrck02/akrck02.github.io.core/model"
)

// PhotoRow is a stored photo (the on-disk/derived URLs are derived in service).
type PhotoRow struct {
	ID           string
	Album        string
	Name         string
	OriginalPath string
	Width        int
	Height       int
	LQIP         string
	TakenAt      string
}

// PhotoExists reports whether a photo with this id (content hash) is stored.
func PhotoExists(q Querier, id string) (bool, error) {
	var one int
	err := q.QueryRow("SELECT 1 FROM photos WHERE id = ?", id).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// UpsertPhoto writes (or replaces) a photo row.
func UpsertPhoto(exec Execer, p PhotoRow) error {
	_, err := exec.Exec(
		`INSERT INTO photos (id, album, name, original_path, width, height, lqip, taken_at)
		 VALUES (?,?,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET
		   album=excluded.album, name=excluded.name, original_path=excluded.original_path,
		   width=excluded.width, height=excluded.height, lqip=excluded.lqip,
		   taken_at=excluded.taken_at`,
		p.ID, p.Album, p.Name, p.OriginalPath, p.Width, p.Height,
		nullStr(p.LQIP), nullStr(p.TakenAt),
	)
	return err
}

// UpsertExif writes (or replaces) a photo's EXIF row.
func UpsertExif(exec Execer, photoID string, e model.Exif) error {
	var lat, lng any
	if e.GPSLat != nil {
		lat = *e.GPSLat
	}
	if e.GPSLng != nil {
		lng = *e.GPSLng
	}
	_, err := exec.Exec(
		`INSERT INTO photo_exif
		   (photo_id, camera, lens, aperture, shutter, iso, focal_length, taken_at, gps_lat, gps_lng)
		 VALUES (?,?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(photo_id) DO UPDATE SET
		   camera=excluded.camera, lens=excluded.lens, aperture=excluded.aperture,
		   shutter=excluded.shutter, iso=excluded.iso, focal_length=excluded.focal_length,
		   taken_at=excluded.taken_at, gps_lat=excluded.gps_lat, gps_lng=excluded.gps_lng`,
		photoID, nullStr(e.Camera), nullStr(e.Lens), nullStr(e.Aperture), nullStr(e.Shutter),
		nullIntVal(e.ISO), nullStr(e.FocalLength), nullStr(e.TakenAt), lat, lng,
	)
	return err
}

// ListPhotos returns every photo, newest first (taken_at desc, then name).
func ListPhotos(q Querier) ([]PhotoRow, error) {
	rows, err := q.Query(
		`SELECT id, album, name, original_path, width, height, lqip, taken_at
		 FROM photos
		 ORDER BY COALESCE(taken_at, created_at) DESC, name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PhotoRow
	for rows.Next() {
		var (
			p             PhotoRow
			lqip, takenAt sql.NullString
		)
		if err := rows.Scan(&p.ID, &p.Album, &p.Name, &p.OriginalPath, &p.Width, &p.Height, &lqip, &takenAt); err != nil {
			return nil, err
		}
		p.LQIP = lqip.String
		p.TakenAt = takenAt.String
		out = append(out, p)
	}
	return out, rows.Err()
}

// OriginalPath returns the on-disk path of a photo's original, if stored.
func OriginalPath(q Querier, id string) (string, bool, error) {
	var path string
	err := q.QueryRow("SELECT original_path FROM photos WHERE id = ?", id).Scan(&path)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}

// GetExif returns a photo's EXIF, if present.
func GetExif(q Querier, photoID string) (model.Exif, bool, error) {
	var (
		e                                               model.Exif
		camera, lens, aperture, shutter, focal, takenAt sql.NullString
		iso                                             sql.NullInt64
		lat, lng                                        sql.NullFloat64
	)
	err := q.QueryRow(
		`SELECT camera, lens, aperture, shutter, iso, focal_length, taken_at, gps_lat, gps_lng
		 FROM photo_exif WHERE photo_id = ?`, photoID,
	).Scan(&camera, &lens, &aperture, &shutter, &iso, &focal, &takenAt, &lat, &lng)
	if err == sql.ErrNoRows {
		return model.Exif{}, false, nil
	}
	if err != nil {
		return model.Exif{}, false, err
	}
	e.Camera = camera.String
	e.Lens = lens.String
	e.Aperture = aperture.String
	e.Shutter = shutter.String
	e.FocalLength = focal.String
	e.TakenAt = takenAt.String
	if iso.Valid {
		e.ISO = int(iso.Int64)
	}
	if lat.Valid {
		v := lat.Float64
		e.GPSLat = &v
	}
	if lng.Valid {
		v := lng.Float64
		e.GPSLng = &v
	}
	return e, true, nil
}

// AlbumRow represents an album in the albums table.
type AlbumRow struct {
	ID           string
	Name         string
	Description  string
	CoverPhotoID string
}

// UpsertAlbum creates or updates an album.
func UpsertAlbum(exec Execer, id, name, description, coverPhotoID string) error {
	_, err := exec.Exec(
		`INSERT INTO albums (id, name, description, cover_photo_id)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   name=excluded.name, description=excluded.description, cover_photo_id=excluded.cover_photo_id`,
		id, name, description, nullStr(coverPhotoID),
	)
	return err
}

// SetPhotoAlbum assigns a photo to an album.
func SetPhotoAlbum(exec Execer, photoID, albumID string) error {
	_, err := exec.Exec(`UPDATE photos SET album = ? WHERE id = ?`, albumID, photoID)
	return err
}

// LinkProjectPhoto links a photo to a project (software or game).
func LinkProjectPhoto(exec Execer, projectID, photoID, kind string, position int) error {
	_, err := exec.Exec(
		`INSERT INTO project_photos (project_id, photo_id, kind, position)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(project_id, photo_id, kind) DO UPDATE SET position=excluded.position`,
		projectID, photoID, kind, position,
	)
	return err
}

// UnlinkProjectPhoto removes a link between a photo and a project.
func UnlinkProjectPhoto(exec Execer, projectID, photoID, kind string) error {
	_, err := exec.Exec(`DELETE FROM project_photos WHERE project_id = ? AND photo_id = ? AND kind = ?`, projectID, photoID, kind)
	return err
}

// ListProjectPhotos returns PhotoRows linked to a project for a specific kind.
func ListProjectPhotos(q Querier, projectID, kind string) ([]PhotoRow, error) {
	rows, err := q.Query(
		`SELECT p.id, p.album, p.name, p.original_path, p.width, p.height, p.lqip, p.taken_at
		 FROM photos p
		 JOIN project_photos pp ON p.id = pp.photo_id
		 WHERE pp.project_id = ? AND pp.kind = ?
		 ORDER BY pp.position ASC, COALESCE(p.taken_at, p.created_at) DESC`,
		projectID, kind,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PhotoRow
	for rows.Next() {
		var (
			p             PhotoRow
			lqip, takenAt sql.NullString
		)
		if err := rows.Scan(&p.ID, &p.Album, &p.Name, &p.OriginalPath, &p.Width, &p.Height, &lqip, &takenAt); err != nil {
			return nil, err
		}
		p.LQIP = lqip.String
		p.TakenAt = takenAt.String
		out = append(out, p)
	}
	return out, rows.Err()
}

func nullIntVal(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

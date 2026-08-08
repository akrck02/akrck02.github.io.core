package service

import (
	"database/sql"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/model"
)

// Photos serves the photo index and EXIF from the store.
type Photos struct {
	db *sql.DB
}

// NewPhotos builds a Photos service backed by the given database.
func NewPhotos(db *sql.DB) *Photos {
	return &Photos{db: db}
}

// Index groups stored photos into albums (album order = recency of first photo,
// since ListPhotos returns newest-first).
func (s *Photos) Index() (model.PhotosIndex, error) {
	rows, err := dal.ListPhotos(s.db)
	if err != nil {
		return model.PhotosIndex{}, err
	}

	order := []string{}
	byAlbum := map[string]*model.Album{}
	for _, r := range rows {
		album, ok := byAlbum[r.Album]
		if !ok {
			album = &model.Album{Name: r.Album, Cover: thumbURL(r.ID)}
			byAlbum[r.Album] = album
			order = append(order, r.Album)
		}
		album.Photos = append(album.Photos, toPhoto(r))
		album.Count++
	}

	index := model.PhotosIndex{Albums: make([]model.Album, 0, len(order))}
	for _, name := range order {
		index.Albums = append(index.Albums, *byAlbum[name])
	}
	return index, nil
}

// Exif returns a photo's EXIF, or ok=false if the photo/EXIF is unknown.
func (s *Photos) Exif(id string) (model.Exif, bool, error) {
	return dal.GetExif(s.db, id)
}

// OriginalPath returns the on-disk path of a photo's original, for serving.
func (s *Photos) OriginalPath(id string) (string, bool, error) {
	return dal.OriginalPath(s.db, id)
}

// ProjectPhotos returns photos linked to a project/game by kind.
func (s *Photos) ProjectPhotos(projectID, kind string) ([]model.Photo, error) {
	rows, err := dal.ListProjectPhotos(s.db, projectID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]model.Photo, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPhoto(r))
	}
	return out, nil
}

func toPhoto(r dal.PhotoRow) model.Photo {
	return model.Photo{
		ID:       r.ID,
		Album:    r.Album,
		Name:     r.Name,
		Width:    r.Width,
		Height:   r.Height,
		LQIP:     r.LQIP,
		Thumb:    thumbURL(r.ID),
		Display:  "/img/display/" + r.ID + ".jpg",
		Original: "/img/original/" + r.ID,
		TakenAt:  r.TakenAt,
	}
}

func thumbURL(id string) string { return "/img/thumb/" + id + ".jpg" }

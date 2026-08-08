package model

// Photo is one image plus the URLs to its derivative tiers. Dimensions are of
// the full (auto-oriented) image, so the frontend can reserve aspect ratio.
type Photo struct {
	ID       string `json:"id"`
	Album    string `json:"album"`
	Name     string `json:"name"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	LQIP     string `json:"lqip,omitempty"`    // tiny blurred data: URI
	Thumb    string `json:"thumb"`             // /img/thumb/<id>.jpg
	Display  string `json:"display"`           // /img/display/<id>.jpg
	Original string `json:"original"`          // /img/original/<id>
	TakenAt  string `json:"takenAt,omitempty"` // RFC3339, from EXIF
}

// Album groups photos under a name (an ingest subdirectory).
type Album struct {
	Name   string  `json:"name"`
	Count  int     `json:"count"`
	Cover  string  `json:"cover,omitempty"` // cover photo's thumb URL
	Photos []Photo `json:"photos"`
}

// PhotosIndex is the top-level shape returned by GET /api/photos.
type PhotosIndex struct {
	Albums []Album `json:"albums"`
}

// Exif is the subset of camera metadata we surface for a photo.
type Exif struct {
	Camera      string   `json:"camera,omitempty"`
	Lens        string   `json:"lens,omitempty"`
	Aperture    string   `json:"aperture,omitempty"`
	Shutter     string   `json:"shutter,omitempty"`
	ISO         int      `json:"iso,omitempty"`
	FocalLength string   `json:"focalLength,omitempty"`
	TakenAt     string   `json:"takenAt,omitempty"`
	GPSLat      *float64 `json:"gpsLat,omitempty"`
	GPSLng      *float64 `json:"gpsLng,omitempty"`
}

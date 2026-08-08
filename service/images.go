package service

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	"github.com/rwcarlsen/goexif/exif"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/model"
	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// Derivative tiers. Kept JPEG (cgo-free encode); WebP/AVIF would need a cgo
// encoder, which we avoid to keep single static binaries.
const (
	thumbMax    = 600
	displayMax  = 2000
	lqipMax     = 24
	thumbQ      = 72
	displayQ    = 82
	lqipQ       = 40
	ThumbTier   = "thumb"
	DisplayTier = "display"
)

var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true}

// Pipeline turns original images into content-addressed derivatives + EXIF.
type Pipeline struct {
	originalsDir string
	derivedDir   string
}

// NewPipeline builds a pipeline reading from originalsDir and writing thumb/
// and display/ derivatives under derivedDir.
func NewPipeline(originalsDir, derivedDir string) *Pipeline {
	return &Pipeline{originalsDir: originalsDir, derivedDir: derivedDir}
}

// IngestResult summarises an ingest run.
type IngestResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// IngestDir walks originalsDir, and for each not-yet-seen image generates
// derivatives + EXIF and records it. Idempotent: unchanged files (same content
// hash) are skipped. The derived dir is skipped if it sits under originals.
func (p *Pipeline) IngestDir(db *sql.DB) (IngestResult, error) {
	var res IngestResult

	derivedAbs, _ := filepath.Abs(p.derivedDir)

	err := filepath.WalkDir(p.originalsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if abs, _ := filepath.Abs(path); abs == derivedAbs {
				return filepath.SkipDir
			}
			return nil
		}
		if !imageExts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			logger.Warning("ingest read failed:", path, err)
			res.Failed++
			return nil
		}
		id := hashID(data)

		exists, err := dal.PhotoExists(db, id)
		if err != nil {
			return err
		}
		if exists {
			res.Skipped++
			return nil
		}

		row, ex, err := p.process(id, data, path)
		if err != nil {
			logger.Warning("ingest process failed:", path, err)
			res.Failed++
			return nil
		}
		if err := dal.UpsertPhoto(db, row); err != nil {
			return err
		}
		if err := dal.UpsertExif(db, id, ex); err != nil {
			return err
		}
		res.Added++
		return nil
	})
	if err != nil {
		return res, err
	}

	logger.Success(fmt.Sprintf("ingest: added=%d skipped=%d failed=%d", res.Added, res.Skipped, res.Failed))
	return res, nil
}

// process decodes one image (auto-oriented), writes thumb + display derivatives,
// builds the LQIP, extracts EXIF, and returns the row to store.
func (p *Pipeline) process(id string, data []byte, path string) (dal.PhotoRow, model.Exif, error) {
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return dal.PhotoRow{}, model.Exif{}, fmt.Errorf("decode: %w", err)
	}
	b := img.Bounds()

	if err := p.saveDerivative(img, ThumbTier, id, thumbMax, thumbQ); err != nil {
		return dal.PhotoRow{}, model.Exif{}, err
	}
	if err := p.saveDerivative(img, DisplayTier, id, displayMax, displayQ); err != nil {
		return dal.PhotoRow{}, model.Exif{}, err
	}

	lqip, err := makeLQIP(img)
	if err != nil {
		return dal.PhotoRow{}, model.Exif{}, err
	}

	ex := extractExif(data)

	row := dal.PhotoRow{
		ID:           id,
		Album:        p.albumOf(path),
		Name:         filepath.Base(path),
		OriginalPath: path,
		Width:        b.Dx(),
		Height:       b.Dy(),
		LQIP:         lqip,
		TakenAt:      ex.TakenAt,
	}
	return row, ex, nil
}

// saveDerivative fits the image into a max box and writes a JPEG under
// derivedDir/<tier>/<id>.jpg.
func (p *Pipeline) saveDerivative(img image.Image, tier, id string, max, quality int) error {
	dir := filepath.Join(p.derivedDir, tier)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	resized := imaging.Fit(img, max, max, imaging.Lanczos)
	return imaging.Save(resized, filepath.Join(dir, id+".jpg"), imaging.JPEGQuality(quality))
}

// makeLQIP returns a tiny blurred JPEG as a data: URI for instant blur-up.
func makeLQIP(img image.Image) (string, error) {
	small := imaging.Fit(img, lqipMax, lqipMax, imaging.Linear)
	var buf bytes.Buffer
	if err := imaging.Encode(&buf, small, imaging.JPEG, imaging.JPEGQuality(lqipQ)); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// albumOf derives the album from the first path segment under originalsDir.
func (p *Pipeline) albumOf(path string) string {
	rel, err := filepath.Rel(p.originalsDir, path)
	if err != nil {
		return "default"
	}
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." || dir == "" {
		return "default"
	}
	return strings.SplitN(dir, "/", 2)[0]
}

func hashID(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16]) // 32 hex chars — short but collision-safe here
}

// extractExif pulls a subset of camera metadata, ignoring anything missing.
func extractExif(data []byte) model.Exif {
	var e model.Exif
	x, err := exif.Decode(bytes.NewReader(data))
	if err != nil {
		return e
	}

	if t, err := x.Get(exif.Model); err == nil {
		if s, err := t.StringVal(); err == nil {
			e.Camera = strings.TrimSpace(s)
		}
	}
	if t, err := x.Get(exif.LensModel); err == nil {
		if s, err := t.StringVal(); err == nil {
			e.Lens = strings.TrimSpace(s)
		}
	}
	if t, err := x.Get(exif.ISOSpeedRatings); err == nil {
		if n, err := t.Int(0); err == nil {
			e.ISO = n
		}
	}
	if t, err := x.Get(exif.FNumber); err == nil {
		if num, den, err := t.Rat2(0); err == nil && den != 0 {
			e.Aperture = fmt.Sprintf("f/%.1f", float64(num)/float64(den))
		}
	}
	if t, err := x.Get(exif.ExposureTime); err == nil {
		if num, den, err := t.Rat2(0); err == nil && num != 0 {
			e.Shutter = formatShutter(float64(num) / float64(den))
		}
	}
	if t, err := x.Get(exif.FocalLength); err == nil {
		if num, den, err := t.Rat2(0); err == nil && den != 0 {
			e.FocalLength = fmt.Sprintf("%gmm", float64(num)/float64(den))
		}
	}
	if t, err := x.DateTime(); err == nil {
		e.TakenAt = t.Format(time.RFC3339)
	}
	if lat, lng, err := x.LatLong(); err == nil {
		e.GPSLat = &lat
		e.GPSLng = &lng
	}
	return e
}

func formatShutter(seconds float64) string {
	if seconds <= 0 {
		return ""
	}
	if seconds < 1 {
		return fmt.Sprintf("1/%ds", int(math.Round(1/seconds)))
	}
	return fmt.Sprintf("%gs", seconds)
}

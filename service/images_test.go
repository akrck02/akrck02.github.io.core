package service_test

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/service"
)

// writeJPEG creates a w×h test JPEG at path.
func writeJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
}

func TestIngestPipeline(t *testing.T) {
	db, _ := openDB(t)
	dir := t.TempDir()
	originals := filepath.Join(dir, "images")
	derived := filepath.Join(dir, "derived")

	// A wide image in album "trips", and one at the root (→ default album).
	writeJPEG(t, filepath.Join(originals, "trips", "a.jpg"), 1200, 800)
	writeJPEG(t, filepath.Join(originals, "b.jpg"), 400, 400)

	res, err := service.NewPipeline(originals, derived).IngestDir(db)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Added != 2 || res.Failed != 0 {
		t.Fatalf("result = %+v, want Added=2 Failed=0", res)
	}

	// Derivatives exist for both, under thumb/ and display/.
	photos, err := service.NewPhotos(db).Index()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, al := range photos.Albums {
		total += len(al.Photos)
		for _, p := range al.Photos {
			id := p.ID
			for _, tier := range []string{"thumb", "display"} {
				if _, err := os.Stat(filepath.Join(derived, tier, id+".jpg")); err != nil {
					t.Errorf("%s derivative missing for %s: %v", tier, id, err)
				}
			}
			if !strings.HasPrefix(p.LQIP, "data:image/jpeg;base64,") {
				t.Errorf("bad LQIP for %s: %.30q", id, p.LQIP)
			}
			if p.Thumb == "" || p.Display == "" || p.Original == "" {
				t.Errorf("missing URLs: %+v", p)
			}
		}
	}
	if total != 2 {
		t.Errorf("total photos = %d, want 2", total)
	}

	// Albums: "trips" (wide 1200x800) and "default".
	names := map[string]bool{}
	for _, al := range photos.Albums {
		names[al.Name] = true
	}
	if !names["trips"] || !names["default"] {
		t.Errorf("albums = %v, want trips+default", names)
	}

	// Full dimensions are recorded (auto-oriented; here unchanged).
	for _, al := range photos.Albums {
		if al.Name == "trips" && (al.Photos[0].Width != 1200 || al.Photos[0].Height != 800) {
			t.Errorf("trips dims = %dx%d, want 1200x800", al.Photos[0].Width, al.Photos[0].Height)
		}
	}
}

func TestIngestIdempotent(t *testing.T) {
	db, _ := openDB(t)
	dir := t.TempDir()
	originals := filepath.Join(dir, "images")
	derived := filepath.Join(dir, "derived")
	writeJPEG(t, filepath.Join(originals, "a.jpg"), 300, 200)

	p := service.NewPipeline(originals, derived)
	if r, _ := p.IngestDir(db); r.Added != 1 {
		t.Fatalf("first ingest Added = %d, want 1", r.Added)
	}
	// Second run: same content hash → skipped, not re-added.
	r, err := p.IngestDir(db)
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 0 || r.Skipped != 1 {
		t.Errorf("second ingest = %+v, want Added=0 Skipped=1", r)
	}
}

func TestIngestSkipsDerivedDirNested(t *testing.T) {
	db, _ := openDB(t)
	dir := t.TempDir()
	originals := filepath.Join(dir, "images")
	derived := filepath.Join(originals, "derived") // derived nested under originals

	writeJPEG(t, filepath.Join(originals, "a.jpg"), 300, 200)

	p := service.NewPipeline(originals, derived)
	if _, err := p.IngestDir(db); err != nil {
		t.Fatal(err)
	}
	// The generated derivatives must not be re-ingested as new photos.
	r, err := p.IngestDir(db)
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 0 {
		t.Errorf("re-ingest Added = %d, want 0 (derived dir must be skipped)", r.Added)
	}

	rows, _ := dal.ListPhotos(db)
	if len(rows) != 1 {
		t.Errorf("photos = %d, want 1 (derivatives not counted)", len(rows))
	}
}

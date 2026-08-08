package httpx_test

import (
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/config"
	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/httpx"
	"github.com/akrck02/akrck02.github.io.core/migrations"
	"github.com/akrck02/akrck02.github.io.core/service"
)

// photoServer ingests one image and returns a router + a stored photo id.
func photoServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	originals := filepath.Join(dir, "images")
	derived := filepath.Join(dir, "derived")

	if err := os.MkdirAll(originals, 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 500, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 500; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	f, _ := os.Create(filepath.Join(originals, "a.jpg"))
	_ = jpeg.Encode(f, img, &jpeg.Options{Quality: 90})
	f.Close()

	db, err := database.GetConnection(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close(db) })

	if _, err := service.NewPipeline(originals, derived).IngestDir(db); err != nil {
		t.Fatal(err)
	}

	index, err := service.NewPhotos(db).Index()
	if err != nil || len(index.Albums) == 0 || len(index.Albums[0].Photos) == 0 {
		t.Fatalf("no photos ingested: %v", err)
	}
	id := index.Albums[0].Photos[0].ID

	cfg := config.Config{CorsOrigins: []string{"https://akrck02.org"}, DerivedDir: derived}
	return httpx.Router(cfg, db), id
}

func TestPhotosEndpoint(t *testing.T) {
	srv, id := photoServer(t)

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/photos", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if rr.Header().Get("ETag") == "" {
		t.Error("missing ETag")
	}
	if body := rr.Body.String(); !strings.Contains(body, id) || !strings.Contains(body, "/img/thumb/"+id+".jpg") {
		t.Errorf("payload missing photo/thumb url: %s", body)
	}
}

func TestImageServing(t *testing.T) {
	srv, id := photoServer(t)

	get := func(path string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		return rr
	}

	for _, tier := range []string{"thumb", "display"} {
		rr := get("/img/" + tier + "/" + id + ".jpg")
		if rr.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", tier, rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); ct != "image/jpeg" {
			t.Errorf("%s: content-type = %q, want image/jpeg", tier, ct)
		}
		if cc := rr.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Errorf("%s: cache-control = %q", tier, cc)
		}
	}

	// Original.
	if rr := get("/img/original/" + id); rr.Code != http.StatusOK {
		t.Errorf("original: status = %d, want 200", rr.Code)
	}

	// If-None-Match → 304 on a derivative.
	etag := get("/img/thumb/" + id + ".jpg").Header().Get("ETag")
	req := httptest.NewRequest(http.MethodGet, "/img/thumb/"+id+".jpg", nil)
	req.Header.Set("If-None-Match", etag)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotModified {
		t.Errorf("If-None-Match: status = %d, want 304", rr.Code)
	}

	// Bad tier / unknown id → 404.
	if rr := get("/img/bogus/" + id + ".jpg"); rr.Code != http.StatusNotFound {
		t.Errorf("bad tier: status = %d, want 404", rr.Code)
	}
	if rr := get("/img/thumb/deadbeef.jpg"); rr.Code != http.StatusNotFound {
		t.Errorf("unknown file: status = %d, want 404", rr.Code)
	}
}

func TestExifEndpoint(t *testing.T) {
	srv, id := photoServer(t)

	// Ingested photo has an EXIF row (empty for a synthetic JPEG) → 200.
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/photos/"+id+"/exif", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("exif status = %d, want 200", rr.Code)
	}

	// Unknown photo → 404.
	rr2 := httptest.NewRecorder()
	srv.ServeHTTP(rr2, httptest.NewRequest(http.MethodGet, "/api/photos/nope/exif", nil))
	if rr2.Code != http.StatusNotFound {
		t.Errorf("unknown exif status = %d, want 404", rr2.Code)
	}
}

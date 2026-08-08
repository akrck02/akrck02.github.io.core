package httpx

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/akrck02/akrck02.github.io.core/service"
)

// imageHandler serves derivative and original image files. Derivatives are
// content-addressed (immutable), so they get a long-lived cache.
type imageHandler struct {
	derivedDir string
	svc        *service.Photos
}

// ServeHTTP handles GET /img/{tier}/{name}. tier ∈ {thumb, display, original}.
func (h *imageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tier := r.PathValue("tier")
	name := r.PathValue("name")

	// A path value is a single segment, but guard against "." / ".." escapes.
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") {
		http.Error(w, "bad name", http.StatusBadRequest)
		return
	}

	var path, etag string
	switch tier {
	case service.ThumbTier, service.DisplayTier:
		path = filepath.Join(h.derivedDir, tier, name)
		etag = `"` + name + `"`
	case "original":
		id := strings.TrimSuffix(name, filepath.Ext(name))
		p, ok, err := h.svc.OriginalPath(id)
		if err != nil {
			http.Error(w, "lookup failed", http.StatusInternalServerError)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		path, etag = p, `"`+id+`"`
	default:
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", etag)
	// ServeContent honours If-None-Match/Range and sets Content-Type by name.
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

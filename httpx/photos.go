package httpx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/akrck02/akrck02.github.io.core/service"
)

type photosHandler struct {
	svc *service.Photos
}

// ServeHTTP returns { albums: [...] } with an ETag / 304.
func (h *photosHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	index, err := h.svc.Index()
	if err != nil {
		http.Error(w, "failed to load photos", http.StatusInternalServerError)
		return
	}
	body, err := json.Marshal(index)
	if err != nil {
		http.Error(w, "failed to encode photos", http.StatusInternalServerError)
		return
	}

	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

type exifHandler struct {
	svc *service.Photos
}

// ServeHTTP returns a photo's EXIF, or 404 when absent.
func (h *exifHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ex, ok, err := h.svc.Exif(r.PathValue("id"))
	if err != nil {
		http.Error(w, "failed to load exif", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(ex)
}

type projectPhotosHandler struct {
	svc *service.Photos
}

// ServeHTTP returns photos linked to a project/game: GET /api/projects/{id}/photos?kind=screenshot
func (h *projectPhotosHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "screenshot"
	}
	photos, err := h.svc.ProjectPhotos(projectID, kind)
	if err != nil {
		http.Error(w, "failed to load project photos", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project_id": projectID, "kind": kind, "photos": photos})
}

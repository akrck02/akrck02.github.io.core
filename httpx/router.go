// Package httpx builds the HTTP surface: router, middleware and handlers.
package httpx

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/akrck02/akrck02.github.io.core/config"
	"github.com/akrck02/akrck02.github.io.core/service"
)

// Router wires the routes and returns the fully-decorated handler.
func Router(cfg config.Config, db *sql.DB) http.Handler {
	mux := http.NewServeMux()

	// Read-only surface. All mutations happen via the CLI (cmd/cli), not here.
	photos := service.NewPhotos(db)
	mux.Handle("GET /healthz", &healthHandler{svc: service.NewHealth(db)})
	mux.Handle("GET /api/projects", &projectsHandler{
		cache: service.NewProjectsCache(service.NewProjects(db), cfg.CacheTTL),
	})
	mux.Handle("GET /api/photos", &photosHandler{svc: photos})
	mux.Handle("GET /api/photos/{id}/exif", &exifHandler{svc: photos})
	mux.Handle("GET /api/projects/{id}/photos", &projectPhotosHandler{svc: photos})
	mux.Handle("GET /img/{tier}/{name}", &imageHandler{derivedDir: cfg.DerivedDir, svc: photos})

	return chain(mux,
		recoverer,
		requestLogger,
		cors(cfg.CorsOrigins),
	)
}

// writeJSON encodes v as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

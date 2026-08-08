package httpx

import (
	"net/http"

	"github.com/akrck02/akrck02.github.io.core/service"
)

type projectsHandler struct {
	cache *service.ProjectsCache
}

// ServeHTTP returns the { software, games } index from the SWR cache with an
// ETag; honours If-None-Match with a 304 so the frontend can cache cheaply.
func (h *projectsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, etag, err := h.cache.Get()
	if err != nil {
		http.Error(w, "failed to load projects", http.StatusInternalServerError)
		return
	}

	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	if match := r.Header.Get("If-None-Match"); match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

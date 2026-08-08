package httpx

import (
	"net/http"

	"github.com/akrck02/akrck02.github.io.core/service"
)

type healthHandler struct {
	svc *service.Health
}

// ServeHTTP reports liveness plus a quick database check.
func (h *healthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	code := http.StatusOK
	if err := h.svc.Check(r.Context()); err != nil {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status})
}

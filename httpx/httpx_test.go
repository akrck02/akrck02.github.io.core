package httpx_test

import (
	"encoding/json"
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
	"github.com/akrck02/akrck02.github.io.core/model"
	"github.com/akrck02/akrck02.github.io.core/service"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	db, err := database.GetConnection(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { database.Close(db) })

	seed := filepath.Join(dir, "projects.json")
	body := `{"software":[{"id":"gtd","name":"GTD","description":"lib","language":"TypeScript","stars":4,"tags":[],"url":"u","featured":true,"archived":false}],"games":[]}`
	if err := os.WriteFile(seed, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.SeedFromJSON(db, seed); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{CorsOrigins: []string{"https://akrck02.org"}, GithubUser: "akrck02"}
	return httpx.Router(cfg, db)
}

func TestHealthz(t *testing.T) {
	srv := newServer(t)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
}

func TestProjectsPayload(t *testing.T) {
	srv := newServer(t)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/projects", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
	if rr.Header().Get("ETag") == "" {
		t.Error("missing ETag")
	}

	var idx model.ProjectsIndex
	if err := json.Unmarshal(rr.Body.Bytes(), &idx); err != nil {
		t.Fatal(err)
	}
	if len(idx.Software) != 1 || idx.Software[0].ID != "gtd" {
		t.Errorf("unexpected payload: %+v", idx)
	}
	// tags must serialize as [] not null (frontend parity).
	if !strings.Contains(rr.Body.String(), `"tags":[]`) {
		t.Errorf("tags not serialized as empty array: %s", rr.Body.String())
	}
}

func TestProjectsETag304(t *testing.T) {
	srv := newServer(t)

	first := httptest.NewRecorder()
	srv.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/api/projects", nil))
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag on first response")
	}

	// Matching If-None-Match -> 304, empty body.
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req.Header.Set("If-None-Match", etag)
	second := httptest.NewRecorder()
	srv.ServeHTTP(second, req)
	if second.Code != http.StatusNotModified {
		t.Errorf("status = %d, want 304", second.Code)
	}
	if second.Body.Len() != 0 {
		t.Errorf("304 body not empty: %q", second.Body.String())
	}

	// Stale tag -> 200.
	req2 := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req2.Header.Set("If-None-Match", `"stale"`)
	third := httptest.NewRecorder()
	srv.ServeHTTP(third, req2)
	if third.Code != http.StatusOK {
		t.Errorf("stale-tag status = %d, want 200", third.Code)
	}
}

func TestCORSAllowList(t *testing.T) {
	srv := newServer(t)

	// Allowed origin echoes back.
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req.Header.Set("Origin", "https://akrck02.org")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "https://akrck02.org" {
		t.Errorf("ACAO = %q, want origin echoed", got)
	}

	// Disallowed origin gets no ACAO header.
	req2 := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req2.Header.Set("Origin", "https://evil.example")
	rr2 := httptest.NewRecorder()
	srv.ServeHTTP(rr2, req2)
	if got := rr2.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("ACAO = %q, want empty for disallowed origin", got)
	}
}

func TestMethodRouting(t *testing.T) {
	srv := newServer(t)
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
		// Read-only API: writes to data routes are not allowed, and no admin route exists.
		{http.MethodPost, "/api/projects", http.StatusMethodNotAllowed},
		{http.MethodPost, "/admin/sync", http.StatusNotFound},
		{http.MethodGet, "/api/nope", http.StatusNotFound},
	}
	for _, c := range cases {
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, httptest.NewRequest(c.method, c.path, nil))
		if rr.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rr.Code, c.want)
		}
	}
}

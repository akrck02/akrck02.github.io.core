// Package config loads runtime configuration from the environment.
// All values have sane defaults so the service boots with zero config.
package config

import (
	"os"
	"strings"
	"time"

	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// Config holds every tunable the service reads at startup.
type Config struct {
	// Addr is the TCP address the HTTP server binds to (e.g. ":8080").
	Addr string
	// DBPath is the SQLite file path.
	DBPath string
	// GithubToken is a PAT used to raise the GitHub rate limit (optional today).
	GithubToken string
	// GithubUser is the account whose repos are synced.
	GithubUser string
	// ProjectsSeed is a projects.json path used to bootstrap an empty DB.
	ProjectsSeed string
	// GithubWebhookSecret verifies incoming webhook payloads (optional today).
	GithubWebhookSecret string
	// ImagesDir is the folder of original images the pipeline ingests.
	ImagesDir string
	// DerivedDir is where generated thumb/display derivatives are written/served.
	DerivedDir string
	// SyncInterval is how often the daemon's periodic GitHub sync runs.
	SyncInterval time.Duration
	// WebhookAddr is the private bind address for the daemon's webhook listener.
	WebhookAddr string
	// CacheTTL is how long the API serves a cached projects payload before it
	// refreshes in the background (stale-while-revalidate).
	CacheTTL time.Duration
	// CorsOrigins is the allow-list for browser requests.
	CorsOrigins []string
}

// Load reads the environment and fills in defaults for anything unset.
func Load() Config {
	cfg := Config{
		Addr:                env("ADDR", ":8080"),
		DBPath:              env("DB_PATH", "core.db"),
		GithubToken:         env("GITHUB_TOKEN", ""),
		GithubUser:          env("GITHUB_USER", "akrck02"),
		GithubWebhookSecret: env("GITHUB_WEBHOOK_SECRET", ""),
		ProjectsSeed:        env("PROJECTS_SEED", ""),
		ImagesDir:           env("IMAGES_DIR", "images"),
		DerivedDir:          env("DERIVED_DIR", "derived"),
		SyncInterval:        duration("SYNC_INTERVAL", 30*time.Minute),
		WebhookAddr:         env("WEBHOOK_ADDR", ":8081"),
		CacheTTL:            duration("CACHE_TTL", 60*time.Second),
		CorsOrigins:         list("CORS_ORIGINS", []string{"https://akrck02.org"}),
	}
	return cfg
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func duration(key string, fallback time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		logger.Warning("invalid duration for", key, "-> using default", fallback)
	}
	return fallback
}

func list(key string, fallback []string) []string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return fallback
}

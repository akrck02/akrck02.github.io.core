// Command cli is the admin/writer tool for the akrck02.org backend.
//
// It owns every mutation to the store — schema migrations, seeding from a
// projects.json, and the GitHub sync — writing to the same SQLite file the
// read-only api (cmd/api) serves. Run it from a trusted machine; the public API
// exposes none of this.
//
// Usage:
//
//	cli migrate          apply schema migrations
//	cli seed [path]      seed projects from a projects.json (arg or PROJECTS_SEED)
//	cli sync             sync live repo data from GitHub (once)
//	cli daemon           run periodic sync + webhook listener until stopped
//
// Config comes from the environment (see package config): DB_PATH, GITHUB_TOKEN,
// GITHUB_USER, PROJECTS_SEED.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/akrck02/akrck02.github.io.core/config"
	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/migrations"
	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
	"github.com/akrck02/akrck02.github.io.core/service"
	"github.com/akrck02/akrck02.github.io.core/webhook"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cfg := config.Load()
	args := os.Args[2:]

	var err error
	switch os.Args[1] {
	case "migrate":
		err = withDB(cfg, func(_ *sql.DB) error {
			logger.Success("migrations up to date")
			return nil
		})

	case "seed":
		path := cfg.ProjectsSeed
		if len(args) > 0 {
			path = args[0]
		}
		if path == "" {
			logger.Error("seed: pass a projects.json path or set PROJECTS_SEED")
			os.Exit(2)
		}
		err = withDB(cfg, func(db *sql.DB) error {
			return service.SeedFromJSON(db, path)
		})

	case "sync":
		err = withDB(cfg, func(db *sql.DB) error {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			res, err := service.NewGitHub(db, cfg.GithubToken, cfg.GithubUser).Sync(ctx)
			if err != nil {
				return err
			}
			logger.Log(fmt.Sprintf("updated=%d added=%d skipped=%d", res.Updated, res.Added, res.Skipped))
			return nil
		})

	case "ingest":
		err = withDB(cfg, func(db *sql.DB) error {
			res, err := service.NewPipeline(cfg.ImagesDir, cfg.DerivedDir).IngestDir(db)
			if err != nil {
				return err
			}
			logger.Log(fmt.Sprintf("ingest: added=%d skipped=%d failed=%d", res.Added, res.Skipped, res.Failed))
			return nil
		})

	case "album-create":
		if len(args) < 2 {
			logger.Error("usage: cli album-create <id> <name> [description] [coverPhotoID]")
			os.Exit(2)
		}
		desc := ""
		if len(args) > 2 {
			desc = args[2]
		}
		cover := ""
		if len(args) > 3 {
			cover = args[3]
		}
		err = withDB(cfg, func(db *sql.DB) error {
			if err := dal.UpsertAlbum(db, args[0], args[1], desc, cover); err != nil {
				return err
			}
			logger.Success(fmt.Sprintf("album created/updated: %s (%s)", args[1], args[0]))
			return nil
		})

	case "album-assign":
		if len(args) < 2 {
			logger.Error("usage: cli album-assign <photoID> <albumID>")
			os.Exit(2)
		}
		err = withDB(cfg, func(db *sql.DB) error {
			if err := dal.SetPhotoAlbum(db, args[0], args[1]); err != nil {
				return err
			}
			logger.Success(fmt.Sprintf("photo %s assigned to album %s", args[0], args[1]))
			return nil
		})

	case "link-photo":
		if len(args) < 3 {
			logger.Error("usage: cli link-photo <projectID> <photoID> <kind: screenshot|banner|icon|gallery> [position]")
			os.Exit(2)
		}
		pos := 0
		if len(args) > 3 {
			_, _ = fmt.Sscanf(args[3], "%d", &pos)
		}
		err = withDB(cfg, func(db *sql.DB) error {
			if err := dal.LinkProjectPhoto(db, args[0], args[1], args[2], pos); err != nil {
				return err
			}
			logger.Success(fmt.Sprintf("photo %s linked to project %s as %s (pos: %d)", args[1], args[0], args[2], pos))
			return nil
		})

	case "unlink-photo":
		if len(args) < 3 {
			logger.Error("usage: cli unlink-photo <projectID> <photoID> <kind>")
			os.Exit(2)
		}
		err = withDB(cfg, func(db *sql.DB) error {
			if err := dal.UnlinkProjectPhoto(db, args[0], args[1], args[2]); err != nil {
				return err
			}
			logger.Success(fmt.Sprintf("photo %s unlinked from project %s (%s)", args[1], args[0], args[2]))
			return nil
		})

	case "daemon":
		err = runDaemon(cfg)

	case "help", "-h", "--help":
		usage()
		return

	default:
		logger.Error("unknown command:", os.Args[1])
		usage()
		os.Exit(2)
	}

	if err != nil {
		logger.Error(err)
		os.Exit(1)
	}
}

// runDaemon runs the long-lived writer: an initial sync, a periodic sync every
// SyncInterval, and (when a webhook secret is set) an HMAC-verified webhook
// listener that triggers a sync on push. Syncs are single-flight, so overlapping
// triggers never pile up. Exits cleanly on SIGINT/SIGTERM.
func runDaemon(cfg config.Config) error {
	return withDB(cfg, func(db *sql.DB) error {
		gh := service.NewGitHub(db, cfg.GithubToken, cfg.GithubUser)

		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()

		trigger := func(reason string) {
			res, ran, err := gh.TrySync(ctx)
			switch {
			case err != nil && errors.Is(err, service.ErrRateLimited):
				logger.Warning("sync ("+reason+") rate limited:", err)
			case err != nil:
				logger.Error("sync ("+reason+") failed:", err)
			case !ran:
				logger.Log("sync (" + reason + ") skipped: already running")
			default:
				logger.Success(fmt.Sprintf("sync (%s): updated=%d added=%d skipped=%d", reason, res.Updated, res.Added, res.Skipped))
			}
		}

		trigger("startup")

		var srv *http.Server
		if cfg.GithubWebhookSecret != "" {
			mux := http.NewServeMux()
			mux.Handle("POST /webhooks/github", webhook.Handler(cfg.GithubWebhookSecret, func() { go trigger("webhook") }))
			mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
			srv = &http.Server{Addr: cfg.WebhookAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
			go func() {
				logger.Success("webhook listener on", cfg.WebhookAddr)
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Error("webhook server:", err)
				}
			}()
		} else {
			logger.Warning("GITHUB_WEBHOOK_SECRET unset — webhook listener disabled")
		}

		ticker := time.NewTicker(cfg.SyncInterval)
		defer ticker.Stop()
		logger.Log("daemon running; sync interval", cfg.SyncInterval)

		for {
			select {
			case <-ctx.Done():
				logger.Log("daemon shutting down...")
				if srv != nil {
					sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = srv.Shutdown(sctx)
					cancel()
				}
				return nil
			case <-ticker.C:
				trigger("tick")
			}
		}
	})
}

// withDB opens the DB, applies migrations (so every command is self-sufficient),
// runs fn, and closes cleanly.
func withDB(cfg config.Config, fn func(*sql.DB) error) error {
	db, err := database.GetConnection(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database %s: %w", cfg.DBPath, err)
	}
	defer database.Close(db)

	if err := migrations.Apply(db); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	return fn(db)
}

func usage() {
	fmt.Fprint(os.Stderr, `akrck02 core cli — admin/writer for the backend store

usage:
  cli migrate                                                apply schema migrations
  cli seed [path]                                            seed projects from a projects.json (arg or PROJECTS_SEED)
  cli sync                                                   sync live repo data from GitHub (once)
  cli ingest                                                 process images from IMAGES_DIR into derivatives + EXIF
  cli album-create <id> <name> [description] [coverPhotoID]  create or update an album
  cli album-assign <photoID> <albumID>                       assign photo to an album
  cli link-photo <projectID> <photoID> <kind> [position]     link photo to project/game (kind: screenshot|banner|icon|gallery)
  cli unlink-photo <projectID> <photoID> <kind>              unlink photo from project/game
  cli daemon                                                 run periodic sync + webhook listener until stopped

env:
  DB_PATH                SQLite file (default core.db)
  GITHUB_TOKEN           PAT to raise the GitHub rate limit (sync)
  GITHUB_USER            account to sync (default akrck02)
  PROJECTS_SEED          default projects.json path for seed
  IMAGES_DIR             originals to ingest (default images)
  DERIVED_DIR            where derivatives are written (default derived)
  SYNC_INTERVAL          daemon sync cadence (default 30m)
  GITHUB_WEBHOOK_SECRET  enables the webhook listener when set
  WEBHOOK_ADDR           webhook bind address (default :8081)
`)
}

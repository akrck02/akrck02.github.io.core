// Command api is the read-only public backend for akrck02.org.
//
// It only serves data (GET endpoints consumed by the web frontend). Every
// mutation — GitHub sync, seeding, curation overrides — lives in the CLI
// (cmd/cli), which writes to the same SQLite file. The API never writes data;
// it applies schema migrations on boot so it can start against a fresh DB.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/akrck02/akrck02.github.io.core/config"
	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/httpx"
	"github.com/akrck02/akrck02.github.io.core/migrations"
	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

func main() {
	cfg := config.Load()

	db, err := database.GetConnection(cfg.DBPath)
	if err != nil {
		logger.Error("cannot open database:", err)
		os.Exit(1)
	}
	defer database.Close(db)

	// Schema only — no data writes. Safe/idempotent so the API self-inits.
	if err := migrations.Apply(db); err != nil {
		logger.Error("migrations failed:", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpx.Router(cfg, db),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Success("read-only api listening on", cfg.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error:", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	logger.Log("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed:", err)
	}
}

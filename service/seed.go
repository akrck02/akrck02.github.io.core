package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/model"
	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// SeedFromJSON bootstraps the projects table from a projects.json file (the same
// shape the frontend consumes), but only when the table is empty. This gives the
// API an immediate byte-compatible payload before the first GitHub sync, and
// carries the existing curation (games/featured/docs) into the DB.
func SeedFromJSON(db *sql.DB, path string) error {
	if path == "" {
		return nil
	}

	n, err := dal.CountProjects(db)
	if err != nil {
		return err
	}
	if n > 0 {
		logger.Log("seed skipped: projects table already populated (", n, "rows )")
		return nil
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read seed %s: %w", path, err)
	}

	var index model.ProjectsIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		return fmt.Errorf("parse seed: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	for _, p := range index.Software {
		if err := dal.UpsertProject(tx, p, model.KindSoftware); err != nil {
			tx.Rollback()
			return err
		}
	}
	for _, p := range index.Games {
		if err := dal.UpsertProject(tx, p, model.KindGame); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	logger.Success("seeded projects:", len(index.Software), "software /", len(index.Games), "games")
	return nil
}

// Package database owns the SQLite connection.
//
// Uses the cgo-free modernc.org/sqlite driver so the service builds to a single
// static binary. Pragmas (WAL, foreign keys) are applied via Exec rather than
// the DSN, which keeps the setup driver-agnostic.
package database

import (
	"database/sql"

	_ "modernc.org/sqlite"

	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// pragmas run once per connection setup for durability and integrity.
var pragmas = []string{
	"PRAGMA journal_mode=WAL;",
	"PRAGMA foreign_keys=ON;",
	"PRAGMA busy_timeout=5000;",
}

// GetConnection opens the database at path and applies the standard pragmas.
func GetConnection(path string) (*sql.DB, error) {
	db, err := Connect(path)
	if err != nil {
		logger.Errorf(err)
		return nil, err
	}

	db.SetMaxOpenConns(100)
	return db, nil
}

// Connect opens the SQLite file and verifies it, applying the pragmas.
func Connect(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, err
		}
	}

	return db, nil
}

// Close closes the connection if it is non-nil.
func Close(c *sql.DB) {
	if nil == c {
		return
	}
	c.Close()
}

package database_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/migrations"
)

// countMigrationFiles counts the .sql files shipped in the migrations package.
func countMigrationFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("../migrations")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			n++
		}
	}
	return n
}

func TestConnectPragmas(t *testing.T) {
	db, err := database.Connect(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer database.Close(db)

	var journal string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journal); err != nil {
		t.Fatalf("pragma: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}

	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("pragma fk: %v", err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")

	db, err := database.GetConnection(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer database.Close(db)

	if err := migrations.Apply(db); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	// Second apply must be a no-op, not an error.
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("second apply: %v", err)
	}

	for _, table := range []string{"projects", "project_overrides", "schema_migrations"} {
		var name string
		err := db.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='table' AND name=?", table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}

	// Every embedded migration is recorded exactly once, and a second Apply
	// (above) doesn't duplicate rows. Count matches the embedded .sql files.
	want := countMigrationFiles(t)
	var applied int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != want {
		t.Errorf("schema_migrations rows = %d, want %d (one per migration file)", applied, want)
	}
}

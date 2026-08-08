package service_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/migrations"
	"github.com/akrck02/akrck02.github.io.core/model"
	"github.com/akrck02/akrck02.github.io.core/service"
)

func openDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "t.db")
	db, err := database.GetConnection(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { database.Close(db) })
	return db, dir
}

const seedJSON = `{
  "software": [
    {"id":"valhalla","name":"Valhalla","description":"app","language":"TypeScript","stars":8,"tags":["a"],"url":"u","featured":true,"archived":false},
    {"id":"gtd","name":"GTD","description":"lib","language":"TypeScript","stars":4,"tags":[],"url":"u","featured":false,"archived":false},
    {"id":"zzz","name":"Zzz","description":"x","language":"Go","stars":20,"tags":[],"url":"u","featured":false,"archived":false},
    {"id":"papiro","name":"Papiro","description":"wiki","language":"TypeScript","stars":2,"tags":[],"url":"u","featured":false,"archived":false,"docs":"https://akrck02.org/papiro"}
  ],
  "games": [
    {"id":"io-world","name":"io World","description":"g","language":"GDScript","stars":1,"tags":[],"url":"u","featured":false,"archived":false,"engine":"Godot"}
  ]
}`

func writeSeed(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "projects.json")
	if err := os.WriteFile(p, []byte(seedJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSeedThenIndex(t *testing.T) {
	db, dir := openDB(t)
	seed := writeSeed(t, dir)

	if err := service.SeedFromJSON(db, seed); err != nil {
		t.Fatalf("seed: %v", err)
	}

	idx, err := service.NewProjects(db).Index()
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if len(idx.Software) != 4 || len(idx.Games) != 1 {
		t.Fatalf("counts: software=%d games=%d", len(idx.Software), len(idx.Games))
	}

	// Sort: featured first, then stars desc. valhalla(featured) then zzz(20) > gtd(4) > papiro(2).
	order := []string{idx.Software[0].ID, idx.Software[1].ID, idx.Software[2].ID, idx.Software[3].ID}
	want := []string{"valhalla", "zzz", "gtd", "papiro"}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("sort[%d] = %q, want %q (full: %v)", i, order[i], want[i], order)
		}
	}

	// docs + engine carried through the DB round-trip.
	papiro := findID(idx.Software, "papiro")
	if papiro.Docs != "https://akrck02.org/papiro" {
		t.Errorf("papiro docs = %q", papiro.Docs)
	}
	if idx.Games[0].Engine != "Godot" {
		t.Errorf("game engine = %q", idx.Games[0].Engine)
	}
}

func TestSeedIsIdempotentOnPopulatedDB(t *testing.T) {
	db, dir := openDB(t)
	seed := writeSeed(t, dir)

	if err := service.SeedFromJSON(db, seed); err != nil {
		t.Fatal(err)
	}
	// Mutate a live value, then re-seed: should NOT overwrite (table not empty).
	if _, err := dal.UpdateLiveFields(db, "valhalla", 999, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := service.SeedFromJSON(db, seed); err != nil {
		t.Fatal(err)
	}
	idx, _ := service.NewProjects(db).Index()
	if v := findID(idx.Software, "valhalla"); v.Stars != 999 {
		t.Errorf("re-seed clobbered live data: stars = %d, want 999", v.Stars)
	}
}

func TestOverridesApplied(t *testing.T) {
	db, dir := openDB(t)
	seed := writeSeed(t, dir)
	if err := service.SeedFromJSON(db, seed); err != nil {
		t.Fatal(err)
	}
	// gtd is not featured in seed; override flips it featured and renames it.
	_, err := db.Exec(
		`INSERT INTO project_overrides (id, name, featured, description) VALUES (?,?,?,?)`,
		"gtd", "GTD (curated)", 1, "polished description",
	)
	if err != nil {
		t.Fatal(err)
	}

	idx, _ := service.NewProjects(db).Index()
	gtd := findID(idx.Software, "gtd")
	if gtd.Name != "GTD (curated)" || !gtd.Featured || gtd.Description != "polished description" {
		t.Errorf("override not applied: %+v", gtd)
	}
	// And now featured, gtd should sort to the front alongside valhalla.
	if idx.Software[0].ID != "valhalla" && idx.Software[0].ID != "gtd" {
		t.Errorf("featured not sorted first: %s", idx.Software[0].ID)
	}
}

func TestSeedSkippedWhenPathEmpty(t *testing.T) {
	db, _ := openDB(t)
	if err := service.SeedFromJSON(db, ""); err != nil {
		t.Fatalf("empty path should be a no-op, got %v", err)
	}
	if n, _ := dal.CountProjects(db); n != 0 {
		t.Errorf("count = %d, want 0", n)
	}
}

func findID(items []model.Project, id string) model.Project {
	for _, p := range items {
		if p.ID == id {
			return p
		}
	}
	return model.Project{}
}

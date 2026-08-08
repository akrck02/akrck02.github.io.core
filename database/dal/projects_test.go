package dal_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/database"
	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/migrations"
	"github.com/akrck02/akrck02.github.io.core/model"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.GetConnection(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { database.Close(db) })
	return db
}

func TestUpsertAndListRoundTrip(t *testing.T) {
	db := openDB(t)

	shots := 4
	want := model.Project{
		ID:          "valhalla",
		Name:        "Valhalla",
		Description: "The modern productivity app.",
		Language:    "TypeScript",
		Stack:       []string{"electron", "nodejs"},
		Stars:       8,
		Tags:        []string{"electron", "productivity"},
		URL:         "https://github.com/akrck02/valhalla",
		Website:     "https://akrck02.org/valhalla",
		Docs:        "https://akrck02.org/valhalla",
		Archived:    false,
		Featured:    true,
		Screenshots: &shots,
	}
	if err := dal.UpsertProject(db, want, model.KindSoftware); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	rows, err := dal.ListProjects(db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	got := rows[0].Project
	if rows[0].Kind != model.KindSoftware {
		t.Errorf("kind = %q, want software", rows[0].Kind)
	}
	if got.ID != want.ID || got.Name != want.Name || got.Stars != want.Stars ||
		got.Website != want.Website || got.Docs != want.Docs || !got.Featured {
		t.Errorf("scalar mismatch: got %+v", got)
	}
	if got.Screenshots == nil || *got.Screenshots != shots {
		t.Errorf("screenshots = %v, want %d", got.Screenshots, shots)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "electron" {
		t.Errorf("tags = %v", got.Tags)
	}
	if len(got.Stack) != 2 {
		t.Errorf("stack = %v", got.Stack)
	}
}

func TestUpsertReplaces(t *testing.T) {
	db := openDB(t)
	base := model.Project{ID: "gtd", Name: "GTD", Stars: 4, Tags: []string{}, URL: "u"}
	if err := dal.UpsertProject(db, base, model.KindSoftware); err != nil {
		t.Fatal(err)
	}
	base.Stars = 10
	base.Name = "GTD v2"
	if err := dal.UpsertProject(db, base, model.KindSoftware); err != nil {
		t.Fatal(err)
	}
	rows, _ := dal.ListProjects(db)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (upsert should replace)", len(rows))
	}
	if rows[0].Project.Stars != 10 || rows[0].Project.Name != "GTD v2" {
		t.Errorf("not replaced: %+v", rows[0].Project)
	}
}

func TestUpdateLiveFieldsPreservesCuration(t *testing.T) {
	db := openDB(t)
	shots := 2
	seed := model.Project{
		ID: "papiro", Name: "Papiro", Description: "curated desc", Language: "TypeScript",
		Stars: 2, Tags: []string{"wiki"}, URL: "u", Docs: "https://akrck02.org/papiro",
		Featured: true, Screenshots: &shots,
	}
	if err := dal.UpsertProject(db, seed, model.KindSoftware); err != nil {
		t.Fatal(err)
	}

	affected, err := dal.UpdateLiveFields(db, "papiro", 99, true, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if affected != 1 {
		t.Fatalf("affected = %d, want 1", affected)
	}

	rows, _ := dal.ListProjects(db)
	got := rows[0].Project
	if got.Stars != 99 {
		t.Errorf("stars = %d, want 99 (live)", got.Stars)
	}
	if !got.Archived {
		t.Error("archived not updated")
	}
	// Curated fields must survive.
	if got.Description != "curated desc" || got.Docs != "https://akrck02.org/papiro" ||
		!got.Featured || got.Screenshots == nil || *got.Screenshots != shots {
		t.Errorf("curation clobbered: %+v", got)
	}
}

func TestUpdateLiveFieldsUnknownID(t *testing.T) {
	db := openDB(t)
	affected, err := dal.UpdateLiveFields(db, "nope", 1, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if affected != 0 {
		t.Errorf("affected = %d, want 0 for unknown id", affected)
	}
}

func TestOverridesRoundTrip(t *testing.T) {
	db := openDB(t)
	_, err := db.Exec(
		`INSERT INTO project_overrides (id, name, description, featured, docs, tags, website)
		 VALUES (?,?,?,?,?,?,?)`,
		"gtd", "GTD (curated)", nil, 1, nil, `["a","b"]`, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	ovs, err := dal.ListOverrides(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(ovs) != 1 {
		t.Fatalf("overrides = %d, want 1", len(ovs))
	}
	o := ovs[0]
	if o.Name == nil || *o.Name != "GTD (curated)" {
		t.Errorf("name = %v", o.Name)
	}
	if o.Featured == nil || !*o.Featured {
		t.Errorf("featured = %v", o.Featured)
	}
	if o.Description != nil {
		t.Errorf("description should be nil, got %v", *o.Description)
	}
	if len(o.Tags) != 2 {
		t.Errorf("tags = %v", o.Tags)
	}
}

func TestCountProjects(t *testing.T) {
	db := openDB(t)
	if n, _ := dal.CountProjects(db); n != 0 {
		t.Fatalf("empty count = %d, want 0", n)
	}
	_ = dal.UpsertProject(db, model.Project{ID: "a", Tags: []string{}, URL: "u"}, model.KindSoftware)
	_ = dal.UpsertProject(db, model.Project{ID: "b", Tags: []string{}, URL: "u"}, model.KindGame)
	if n, _ := dal.CountProjects(db); n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
}

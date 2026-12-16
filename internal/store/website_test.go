package store

import (
	"context"
	"testing"
)

// A website is a medium in the database. SQLite cannot widen a CHECK in place, so the migration rebuilds works the
// same way 0004 rebuilt entries; this test takes a real database at the version before it and upgrades it over
// live data (docs/slices/S23-websites.md S23.2).
func TestUpgradingForTheWebsiteMediumKeepsEveryWork(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	seed(t, s)

	// Step back to the schema just before the website medium: the old CHECK, the same columns and indexes. This
	// runs through the rebuild path, as dropping a table other tables reference requires.
	stepBack := `CREATE TABLE works_old (
			id TEXT PRIMARY KEY,
			medium TEXT NOT NULL CHECK (medium IN ('film','tv','book','game','album','podcast','theatre','other')),
			title TEXT NOT NULL,
			original_title TEXT NOT NULL DEFAULT '',
			year INTEGER NOT NULL DEFAULT 0 CHECK (year BETWEEN 0 AND 9999),
			creator_json TEXT NOT NULL DEFAULT '[]',
			details_json TEXT NOT NULL DEFAULT '{}',
			cover_path TEXT NOT NULL DEFAULT '',
			cover_source TEXT NOT NULL DEFAULT '',
			primary_provider TEXT NOT NULL DEFAULT '',
			primary_id TEXT NOT NULL DEFAULT '',
			verified INTEGER NOT NULL DEFAULT 0 CHECK (verified IN (0, 1)),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL);
		INSERT INTO works_old SELECT id, medium, title, original_title, year, creator_json, details_json, cover_path,
			cover_source, primary_provider, primary_id, verified, created_at, updated_at FROM works;
		DROP TABLE works;
		ALTER TABLE works_old RENAME TO works;
		DROP INDEX IF EXISTS works_medium_title;
		DROP INDEX IF EXISTS works_title;
		CREATE INDEX works_medium_title ON works (medium, title, year DESC, id);
		CREATE INDEX works_title ON works (title);
		-- 0013's ref and seed belong to a later release too.
		DROP INDEX IF EXISTS entries_external_ref;
		ALTER TABLE entries DROP COLUMN external_ref;
		ALTER TABLE sessions DROP COLUMN seed_json;`
	if applyErr := s.apply(ctx, migration{version: 11, name: "step_back", sql: stepBack, foreignKeysOff: true}); applyErr != nil {
		t.Fatalf("step back: %v", applyErr)
	}
	if err := raw(t, s, `INSERT INTO works (id, medium, title, created_at, updated_at)
		VALUES ('w-live', 'website', 'Example', '2026-12-16T00:00:00Z', '2026-12-16T00:00:00Z')`); err == nil {
		t.Fatal("the old schema accepted the website medium")
	}

	if upgradeErr := s.Migrate(ctx); upgradeErr != nil {
		t.Fatalf("Migrate: %v", upgradeErr)
	}
	work, err := s.Work(ctx, "w1")
	if err != nil {
		t.Fatalf("Work after the rebuild: %v", err)
	}
	if work.Title != "Dune" || work.Medium != "book" {
		t.Errorf("work = %+v, want the row unchanged", work)
	}
	entry, err := s.Entry(ctx, "e1")
	if err != nil {
		t.Fatalf("Entry after the rebuild: %v", err)
	}
	if entry.WorkID != "w1" {
		t.Errorf("entry work = %q, want the original reference", entry.WorkID)
	}
	if err := raw(t, s, `INSERT INTO works (id, medium, title, created_at, updated_at)
		VALUES ('w-live', 'website', 'Example', '2026-12-16T00:00:00Z', '2026-12-16T00:00:00Z')`); err != nil {
		t.Errorf("the website medium was refused after the migration: %v", err)
	}
	// The rebuild drops the search triggers before the table goes and recreates them afterwards; the doctor
	// requires all four, and a migration that lost one would stop search following writes.
	if err := s.VerifyTriggers(ctx); err != nil {
		t.Errorf("VerifyTriggers after the rebuild: %v", err)
	}
}

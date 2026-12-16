package store

import (
	"context"
	"strings"
	"testing"

	"github.com/AutumnsGrove/sepia/internal/domain"
)

// A database written before the Harbor link keeps every row unchanged, and the new columns default to empty
// (docs/slices/S24-the-harbor-link.md S24.2).
func TestUpgradingForTheHarborLinkKeepsRowsAndLeavesThemEmpty(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	seed(t, s)

	// Step back to the schema just before 0013: the two new columns did not exist.
	stepBack := `DROP INDEX IF EXISTS entries_external_ref;
		ALTER TABLE entries DROP COLUMN external_ref;
		ALTER TABLE sessions DROP COLUMN seed_json;`
	if err := s.apply(ctx, migration{version: 12, name: "step_back", sql: stepBack}); err != nil {
		t.Fatalf("step back: %v", err)
	}
	if err := raw(t, s, `INSERT INTO entries (id, work_id, rating_q, body, body_origin, status, created_at, updated_at)
		VALUES ('e-old', 'w1', 16, 'kept', 'typed', 'saved', '2026-12-16T00:00:00Z', '2026-12-16T00:00:00Z')`); err != nil {
		t.Fatalf("insert old entry: %v", err)
	}

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if version, err := s.Version(ctx); err != nil || version != 13 {
		t.Fatalf("version = %d, %v; want 13", version, err)
	}
	entry, err := s.Entry(ctx, "e-old")
	if err != nil {
		t.Fatalf("Entry: %v", err)
	}
	if entry.Body != "kept" || entry.Rating != 16 {
		t.Errorf("entry = %+v, want the row unchanged", entry)
	}
	if entry.ExternalRef != "" {
		t.Errorf("external_ref = %q, want empty on an old row", entry.ExternalRef)
	}
	sess, err := s.Session(ctx, "sess1")
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if sess.Seed.Medium != "" || sess.Seed.Applied {
		t.Errorf("seed = %+v, want empty on an old session", sess.Seed)
	}
	var stored string
	if err := s.readers.QueryRowContext(ctx, `SELECT seed_json FROM sessions WHERE id = 'sess1'`).Scan(&stored); err != nil {
		t.Fatalf("read seed_json: %v", err)
	}
	if stored != "{}" {
		t.Errorf("seed_json = %q, want the empty default", stored)
	}
}

func TestTheExternalRefLookupUsesItsPartialIndex(t *testing.T) {
	s := openTest(t)
	query := `SELECT entries.* FROM entries INDEXED BY entries_external_ref JOIN works ON works.id = entries.work_id
		WHERE entries.status = 'saved' AND entries.deleted_at IS NULL
		  AND entries.external_ref = ? AND entries.external_ref <> ''
		ORDER BY entries.finished_on DESC, entries.id DESC LIMIT ?`
	plan := strings.Join(planFor(t, s, query, "harbor:item-1", 10), "\n")
	if !strings.Contains(plan, "entries_external_ref") {
		t.Fatalf("the ref lookup does not use its partial index:\n%s", plan)
	}
}

func TestTheRefLookupFindsSavedEntriesOnly(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.SaveWork(ctx, sampleWork("w1")); err != nil {
		t.Fatal(err)
	}
	saved := sampleEntry("e-saved", "w1", 18)
	saved.Status = domain.StatusSaved
	saved.FinishedOn = "2026-12-01"
	saved.ExternalRef = "harbor:item-1"
	draft := sampleEntry("e-draft", "w1", 0)
	draft.Status = domain.StatusDraft
	draft.ExternalRef = "harbor:item-1"
	deleted := sampleEntry("e-deleted", "w1", 16)
	deleted.Status = domain.StatusSaved
	deleted.FinishedOn = "2026-12-02"
	deleted.ExternalRef = "harbor:item-1"
	for _, e := range []domain.Entry{saved, draft, deleted} {
		if err := s.CreateDraft(ctx, e); err != nil {
			t.Fatalf("CreateDraft(%s): %v", e.ID, err)
		}
	}
	if err := s.SoftDeleteEntry(ctx, "e-deleted"); err != nil {
		t.Fatal(err)
	}

	query := domain.LibraryQuery{ExternalRef: "harbor:item-1"}
	entries, _, err := s.LibraryPage(ctx, query, domain.Cursor{}, 50)
	if err != nil {
		t.Fatalf("LibraryPage: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != "e-saved" {
		t.Fatalf("ref lookup = %+v, want only the saved entry", entries)
	}
	total, err := s.LibraryCount(ctx, query)
	if err != nil {
		t.Fatalf("LibraryCount: %v", err)
	}
	if total != 1 {
		t.Errorf("total = %d, want 1", total)
	}
	other, _, err := s.LibraryPage(ctx, domain.LibraryQuery{ExternalRef: "harbor:item-2"}, domain.Cursor{}, 50)
	if err != nil {
		t.Fatalf("LibraryPage(other): %v", err)
	}
	if len(other) != 0 {
		t.Errorf("another ref found %+v", other)
	}
}

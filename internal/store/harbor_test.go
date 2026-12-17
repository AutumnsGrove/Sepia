package store

import (
	"context"
	"encoding/json"
	"errors"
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

func TestClaimSeedRunsOnce(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	seed := domain.Seed{
		Medium: "website", Title: "The Lantern Keeper", URL: "https://example.com/a", Ref: "harbor:once-1",
	}
	sess := domain.Session{
		ID: "s-seeded", Kind: domain.SessionEntry, State: domain.SessionActive,
		Messages: json.RawMessage("[]"), Seed: domain.SessionSeed{Seed: seed},
	}
	if err := s.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	got, ok, err := s.ClaimSeed(ctx, "s-seeded")
	if err != nil || !ok {
		t.Fatalf("ClaimSeed = %v, %v, %v; want the seed claimed", got, ok, err)
	}
	if got != seed {
		t.Errorf("seed = %+v, want %+v", got, seed)
	}
	if again, ok, againErr := s.ClaimSeed(ctx, "s-seeded"); againErr != nil || ok || again.Medium != "" {
		t.Errorf("second ClaimSeed = %+v, %v, %v; want ok=false", again, ok, againErr)
	}
	stored, err := s.Session(ctx, "s-seeded")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Seed.Applied || stored.Seed.Ref != seed.Ref {
		t.Errorf("stored seed = %+v, want applied and still carrying the ref", stored.Seed)
	}
	plain := domain.Session{ID: "s-plain", Kind: domain.SessionEntry, State: domain.SessionActive}
	if err := s.CreateSession(ctx, plain); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimSeed(ctx, "s-plain"); err != nil || ok {
		t.Errorf("a plain session claimed a seed: %v, %v", ok, err)
	}
	if _, _, err := s.ClaimSeed(ctx, "s-nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ClaimSeed missing = %v, want ErrNotFound", err)
	}
}

func TestSourceKeepsItsProposedFields(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.SaveWork(ctx, sampleWork("w1")); err != nil {
		t.Fatal(err)
	}
	id, err := s.AddSource(ctx, "w1", domain.Source{
		Provider: "url", ProviderID: "https://example.com/a", Trust: domain.TrustUnverified,
		Title: "The Lantern Keeper", Year: 2026, Creators: []domain.Creator{{Role: "creator", Name: "A. Person"}},
		CoverPath: "covers/a.png", CoverSource: "https://example.com/a.png",
		Citations: []domain.Citation{{URL: "https://example.com/a"}},
	})
	if err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	sources, err := s.Sources(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 {
		t.Fatalf("sources = %+v", sources)
	}
	src := sources[0]
	if src.Title != "The Lantern Keeper" || src.Year != 2026 || len(src.Creators) != 1 || src.CoverPath == "" {
		t.Errorf("source = %+v, want the proposed fields restored", src)
	}
	if len(src.Citations) != 1 || src.Citations[0].URL != "https://example.com/a" {
		t.Errorf("citations = %+v", src.Citations)
	}
	// Accepting the source changes its trust on the row; the proposed fields must still be restored afterwards.
	if acceptErr := s.AcceptSource(ctx, id); acceptErr != nil {
		t.Fatalf("AcceptSource: %v", acceptErr)
	}
	accepted, err := s.Sources(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 {
		t.Fatalf("sources after accept = %+v", accepted)
	}
	got := accepted[0]
	if got.Trust != domain.TrustAccepted {
		t.Errorf("trust after accept = %q, want accepted", got.Trust)
	}
	if got.Title != "The Lantern Keeper" || got.Year != 2026 || len(got.Creators) != 1 || got.CoverPath == "" {
		t.Errorf("source after accept = %+v, want the proposed fields still restored", got)
	}
	if len(got.Citations) != 1 || got.Citations[0].URL != "https://example.com/a" {
		t.Errorf("citations after accept = %+v", got.Citations)
	}
	if len(got.Raw) != 0 {
		t.Errorf("raw after accept = %s, want no internal snapshot leaked", got.Raw)
	}
}

func TestRefLookupWithOtherOrders(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.SaveWork(ctx, sampleWork("w1")); err != nil {
		t.Fatal(err)
	}
	wanted := sampleEntry("e-want", "w1", 0)
	wanted.Status = domain.StatusSaved
	wanted.Completion = domain.CompletionWantTo
	wanted.ExternalRef = "harbor:w-1"
	rated := sampleEntry("e-rate", "w1", 18)
	rated.Status = domain.StatusSaved
	rated.ExternalRef = "harbor:r-1"
	for _, e := range []domain.Entry{wanted, rated} {
		if err := s.CreateDraft(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	queries := []domain.LibraryQuery{
		{ExternalRef: "harbor:w-1", Shelf: domain.CompletionWantTo},
		{ExternalRef: "harbor:r-1", Sort: domain.SortRating},
	}
	for _, q := range queries {
		entries, _, err := s.LibraryPage(ctx, q, domain.Cursor{}, 10)
		if err != nil {
			t.Fatalf("LibraryPage(%+v): %v", q, err)
		}
		if len(entries) != 1 || entries[0].ExternalRef != q.ExternalRef {
			t.Errorf("LibraryPage(%+v) = %+v", q, entries)
		}
		if total, err := s.LibraryCount(ctx, q); err != nil || total != 1 {
			t.Errorf("LibraryCount(%+v) = %d, %v", q, total, err)
		}
	}
}

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/store/db"
)

// The repositories. Each method is a small typed operation over the generated queries; the rules that must not be
// broken live in the schema, so these are the honest, boring layer that reads and writes rows (docs/BUILD.md 4).

// ErrNotFound is returned when a row the caller named does not exist.
var ErrNotFound = errors.New("store: not found")

// ErrNotAcceptable is returned when a source cannot be accepted: it is already accepted, or it was verified and needs
// no tap. The database refuses the change; this names it.
var ErrNotAcceptable = errors.New("store: source is not unverified")

const timeLayout = time.RFC3339

// --- works ---------------------------------------------------------------------------------------------

// SaveWork inserts or updates a work. A work has no history of its own: the sources are its history.
func (s *Store) SaveWork(ctx context.Context, w domain.Work) error {
	creators, err := json.Marshal(w.Creators)
	if err != nil {
		return fmt.Errorf("store: encode creators: %w", err)
	}
	details, err := json.Marshal(w.Details)
	if err != nil {
		return fmt.Errorf("store: encode details: %w", err)
	}
	now := s.Now().UTC().Format(timeLayout)

	return s.InTx(ctx, func(q *db.Queries) error {
		_, err := q.GetWork(ctx, w.ID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return q.CreateWork(ctx, db.CreateWorkParams{
				ID: w.ID, Medium: w.Medium, Title: w.Title, OriginalTitle: w.OriginalTitle,
				Year: int64(w.Year), CreatorJson: string(creators), DetailsJson: string(details),
				CoverPath: w.CoverPath, CoverSource: w.CoverSource,
				PrimaryProvider: w.PrimaryProvider, PrimaryID: w.PrimaryID,
				Verified: boolToInt(w.Verified), CreatedAt: now, UpdatedAt: now,
			})
		case err != nil:
			return fmt.Errorf("store: read work: %w", err)
		default:
			return q.UpdateWork(ctx, db.UpdateWorkParams{
				Title: w.Title, OriginalTitle: w.OriginalTitle, Year: int64(w.Year),
				CreatorJson: string(creators), DetailsJson: string(details),
				CoverPath: w.CoverPath, CoverSource: w.CoverSource,
				PrimaryProvider: w.PrimaryProvider, PrimaryID: w.PrimaryID,
				Verified: boolToInt(w.Verified), UpdatedAt: now, ID: w.ID,
			})
		}
	})
}

// Work reads one work.
func (s *Store) Work(ctx context.Context, id string) (domain.Work, error) {
	row, err := s.ReadQueries().GetWork(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Work{}, ErrNotFound
	}
	if err != nil {
		return domain.Work{}, fmt.Errorf("store: read work: %w", err)
	}
	return workFromRow(row), nil
}

// WorkByCoverPath finds the work a stored cover belongs to. The cover route needs it to know what to refresh when a
// cover has outlived the 180 days G3 allows: the file name alone cannot be turned back into a provider id, because
// the name is sanitised on the way in.
func (s *Store) WorkByCoverPath(ctx context.Context, coverPath string) (domain.Work, error) {
	row, err := s.ReadQueries().FindWorkByCoverPath(ctx, coverPath)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Work{}, ErrNotFound
	}
	if err != nil {
		return domain.Work{}, fmt.Errorf("store: read work by cover path: %w", err)
	}
	return workFromRow(row), nil
}

// WorkByProvider finds the work a provider and its id identify. The lookups prefer this over a title match, because
// a provider id is stable while a title can be reworded or answered differently.
func (s *Store) WorkByProvider(ctx context.Context, provider, providerID string) (domain.Work, error) {
	row, err := s.ReadQueries().FindWorkByProvider(ctx, db.FindWorkByProviderParams{
		PrimaryProvider: provider, PrimaryID: providerID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Work{}, ErrNotFound
	}
	if err != nil {
		return domain.Work{}, fmt.Errorf("store: read work by provider: %w", err)
	}
	return workFromRow(row), nil
}

// SetWorkCover writes only the cover's two columns. A background cover refresh holds a work it read before two
// provider round trips, so saving the whole row would re-assert every other field from that snapshot and could
// revert metadata a newer fetch had already written.
func (s *Store) SetWorkCover(ctx context.Context, workID, coverPath, coverSource string) error {
	now := s.Now().UTC().Format(timeLayout)
	if err := s.Queries().UpdateWorkCover(ctx, db.UpdateWorkCoverParams{
		CoverPath: coverPath, CoverSource: coverSource, UpdatedAt: now, ID: workID,
	}); err != nil {
		return fmt.Errorf("store: set work cover: %w", err)
	}
	return nil
}

// WorksByTitle finds works with the same normalised title in a medium, which is the last of the merge's matching
// rules (PLAN.md 7).
func (s *Store) WorksByTitle(ctx context.Context, medium, title string) ([]domain.Work, error) {
	rows, err := s.ReadQueries().FindWorksByTitle(ctx, db.FindWorksByTitleParams{Medium: medium, Title: title})
	if err != nil {
		return nil, fmt.Errorf("store: find works: %w", err)
	}
	out := make([]domain.Work, 0, len(rows))
	for _, row := range rows {
		out = append(out, workFromRow(row))
	}
	return out, nil
}

// AddSource records what a provider said, exactly as it said it. It is never updated, except by AcceptSource.
func (s *Store) AddSource(ctx context.Context, workID string, src domain.Source) (string, error) {
	raw := src.Raw
	if len(raw) == 0 {
		// A source with no provider document of its own is the web or a doorway's seed: keep its proposed fields
		// (title, year, creators, cover) in the snapshot so a later read can show what it proposed.
		if src.Title != "" || src.Year != 0 || len(src.Creators) > 0 || len(src.Details) > 0 ||
			src.CoverPath != "" || src.CoverSource != "" {
			encoded, err := json.Marshal(sourceSnapshot{SepiaSnapshot: true, Source: src})
			if err != nil {
				return "", fmt.Errorf("store: encode source snapshot: %w", err)
			}
			raw = encoded
		} else {
			raw = json.RawMessage("{}")
		}
	}
	citations, err := json.Marshal(src.Citations)
	if err != nil {
		return "", fmt.Errorf("store: encode citations: %w", err)
	}
	id := s.NewID()
	err = s.InTx(ctx, func(q *db.Queries) error {
		return q.CreateWorkSource(ctx, db.CreateWorkSourceParams{
			ID: id, WorkID: workID, Provider: src.Provider, ProviderID: src.ProviderID,
			RawJson: string(raw), Trust: string(src.Trust), CitationsJson: string(citations),
			PolarisThreadID: src.PolarisThreadID, FetchedAt: s.Now().UTC().Format(timeLayout),
		})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// sourceSnapshot is the JSON AddSource writes into raw_json when a source has no provider document of its own: the
// web, or a doorway's seed. The marker is what tells Sources it is a stored snapshot rather than a provider's raw
// document, so restoring the proposed fields never depends on the mutable trust column Accept changes.
type sourceSnapshot struct {
	SepiaSnapshot bool `json:"sepia_snapshot"`
	domain.Source
}

// Sources lists every source that contributed to a work, oldest first.
func (s *Store) Sources(ctx context.Context, workID string) ([]domain.Source, error) {
	rows, err := s.ReadQueries().ListWorkSources(ctx, workID)
	if err != nil {
		return nil, fmt.Errorf("store: list sources: %w", err)
	}
	out := make([]domain.Source, 0, len(rows))
	for _, row := range rows {
		src := domain.Source{
			Provider: row.Provider, ProviderID: row.ProviderID, Trust: domain.Trust(row.Trust),
			PolarisThreadID: row.PolarisThreadID, Raw: json.RawMessage(row.RawJson),
		}
		// A web or seed source keeps its proposed fields inside a marked snapshot. The marker, not the row's trust
		// (which Accept changes), says the snapshot is ours; a provider's raw document has no marker.
		var snapshot sourceSnapshot
		if json.Unmarshal([]byte(row.RawJson), &snapshot) == nil && snapshot.SepiaSnapshot {
			stored := snapshot.Source
			stored.Provider, stored.ProviderID = row.Provider, row.ProviderID
			stored.Trust = domain.Trust(row.Trust)
			stored.PolarisThreadID = row.PolarisThreadID
			stored.Raw = nil
			stored.Citations = nil
			src = stored
		}
		_ = json.Unmarshal([]byte(row.CitationsJson), &src.Citations)
		out = append(out, src)
	}
	return out, nil
}

// AcceptSource is the operator's tap on a web or image field. The database allows this once and refuses everything
// else about a snapshot, so this method is deliberately the only writer.
func (s *Store) AcceptSource(ctx context.Context, sourceID string) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		// The statement's own WHERE clause is the guard, so the count is what tells the caller the tap did
		// something. A no-op that reports success would look like an accepted field that is not accepted.
		res, err := q.AcceptWorkSource(ctx, db.AcceptWorkSourceParams{AcceptedAt: &now, ID: sourceID})
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: accept source: %w", err)
		}
		if n == 0 {
			return ErrNotAcceptable
		}
		return nil
	})
}

// --- entries -------------------------------------------------------------------------------------------

// CreateDraft stores a new draft. A draft is an entry with status draft and never appears in the library.
func (s *Store) CreateDraft(ctx context.Context, e domain.Entry) error {
	params, err := s.entryParams(e)
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(q *db.Queries) error { return q.CreateEntry(ctx, params) })
}

// SaveEntry is the confirm tap: it saves the draft and writes the revision of what it replaced, in one transaction,
// so an edit can never exist without the version it replaced (docs/ENTRY_CARD.md 7). A saved entry is rewritten here
// too, which is what a confirmed revision is, and it is only reachable through the guard the statement carries.
func (s *Store) SaveEntry(ctx context.Context, e domain.Entry) (int, error) {
	return s.saveEntryWith(ctx, e, "")
}

// SaveEntryAt is SaveEntry with an expected version: the row must still be at expectedUpdatedAt when the write happens,
// or nothing is written and ErrStaleVersion comes back. The comparison reads the row inside the same transaction as
// the write, so a save from another screen cannot slip between the check and the write. A caller that proposed a change
// from a snapshot she has seen uses this rather than SaveEntry (docs/slices/S16-search-and-chat.md, S16.4).
func (s *Store) SaveEntryAt(ctx context.Context, e domain.Entry, expectedUpdatedAt time.Time) (int, error) {
	return s.saveEntryWith(ctx, e, expectedUpdatedAt.UTC().Format(timeLayout))
}

// saveEntryWith is the write both of the above use. An empty expected version means "whatever is there".
func (s *Store) saveEntryWith(ctx context.Context, e domain.Entry, expected string) (int, error) {
	now := s.Now().UTC()
	var revision int

	err := s.InTx(ctx, func(q *db.Queries) error {
		previous, err := q.GetEntry(ctx, e.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: read entry before saving: %w", err)
		}
		// The version she was shown, checked here rather than by the caller: a compare followed by a write is two
		// transactions, and the row can change between them.
		if expected != "" {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if previous.UpdatedAt != expected {
				return ErrStaleVersion
			}
		}
		if err == nil && domain.Status(previous.Status) == domain.StatusSaved {
			// The revision is the entry as it was, written before the change, in this same transaction. A draft
			// is not a version: the first confirm has nothing to revise.
			number, revErr := q.LatestRevisionNumber(ctx, e.ID)
			if revErr != nil {
				return fmt.Errorf("store: latest revision: %w", revErr)
			}
			snapshot, snapErr := json.Marshal(entryFromRow(previous))
			if snapErr != nil {
				return fmt.Errorf("store: encode revision: %w", snapErr)
			}
			revision = int(asInt(number)) + 1
			if createErr := q.CreateRevision(ctx, db.CreateRevisionParams{
				ID: s.NewID(), EntryID: e.ID, Revision: int64(revision),
				SnapshotJson: string(snapshot), CreatedAt: now.Format(timeLayout),
			}); createErr != nil {
				return fmt.Errorf("store: write revision: %w", createErr)
			}
		}

		spans, err := json.Marshal(e.BodySpans)
		if err != nil {
			return fmt.Errorf("store: encode spans: %w", err)
		}
		return saveEntry(ctx, q, e, e.ID, spans, now)
	})
	if err != nil {
		return 0, err
	}
	return revision, nil
}

// saveEntry writes one confirmed card onto the row id names. The statement's own guard decides what may be written
// and the count tells the caller what happened, so a confirm never reports success for a row that is not there.
// id is separate from e.ID because a confirmed revision writes the working copy's fields onto the saved entry.
func saveEntry(ctx context.Context, q *db.Queries, e domain.Entry, id string, spans []byte, now time.Time) error {
	scale := e.RatingScale
	if scale == "" {
		scale = domain.RatingScale
	}
	res, err := q.SaveEntry(ctx, db.SaveEntryParams{
		WorkID: e.WorkID, RatingQ: int64(e.Rating), RatingScale: scale,
		Favourite: boolToInt(e.Favourite), Season: seasonPtr(e.Season), Verdict: e.Verdict,
		Body: e.Body, BodyOrigin: string(e.BodyOrigin), ExternalRef: e.ExternalRef, BodySpansJson: string(spans),
		Format: e.Format, Completion: string(e.CompletionState()), Progress: e.Normalized().Progress,
		FinishedOn: nullableString(e.FinishedOn), UpdatedAt: now.Format(timeLayout), ID: id,
	})
	if err != nil {
		return fmt.Errorf("store: save entry: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// Entry reads one entry.
func (s *Store) Entry(ctx context.Context, id string) (domain.Entry, error) {
	row, err := s.ReadQueries().GetEntry(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Entry{}, ErrNotFound
	}
	if err != nil {
		return domain.Entry{}, fmt.Errorf("store: read entry: %w", err)
	}
	return entryFromRow(row), nil
}

// SoftDeleteEntry marks an entry deleted. There is no hard delete, and the database refuses one.
func (s *Store) SoftDeleteEntry(ctx context.Context, id string) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		return q.SoftDeleteEntry(ctx, db.SoftDeleteEntryParams{DeletedAt: &now, UpdatedAt: now, ID: id})
	})
}

// RestoreEntry un-deletes a soft-deleted entry.
func (s *Store) RestoreEntry(ctx context.Context, id string) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		return q.RestoreEntry(ctx, db.RestoreEntryParams{UpdatedAt: now, ID: id})
	})
}

// Library returns a page of saved entries, newest finished first, and the cursor for the next page. An empty next
// cursor means the list ended.
func (s *Store) Library(ctx context.Context, cursor domain.Cursor, limit int) ([]domain.Entry, domain.Cursor, error) {
	return s.LibraryPage(ctx, domain.LibraryQuery{}, cursor, limit)
}

// LibraryPage is the library with its filters, in the order its sort names. Both orders and every filter are
// applied in SQL, so a filtered page is still one indexed read and a cursor never has to be filtered afterwards.
func (s *Store) LibraryPage(ctx context.Context, query domain.LibraryQuery, cursor domain.Cursor,
	limit int,
) ([]domain.Entry, domain.Cursor, error) {
	limit = clampLimit(limit)
	mediumArg, favouriteArg, workArg := any(nil), any(nil), any(nil)
	if query.Medium != "" {
		mediumArg = query.Medium
	}
	if query.Favourite != nil {
		favouriteArg = boolToInt(*query.Favourite)
	}
	if query.Work != "" {
		workArg = query.Work
	}
	ratingMinArg, ratingMaxArg := any(nil), any(nil)
	if query.RatingMin > 0 {
		ratingMinArg = int64(query.RatingMin)
	}
	if query.RatingMax > 0 {
		ratingMaxArg = int64(query.RatingMax)
	}
	fromArg, toArg := any(nil), any(nil)
	if query.From != "" {
		fromArg = query.From
	}
	if query.To != "" {
		toArg = query.To
	}
	beforeID := nullableString(cursor.ID)
	externalRefArg := any(nil)
	if query.ExternalRef != "" {
		externalRefArg = query.ExternalRef
	}

	var rows []db.Entry
	if query.ExternalRef != "" && !query.Deleted && query.Sort != domain.SortRating &&
		query.Shelf != domain.CompletionWantTo {
		// The doorway's lookup: exact on the ref, newest first, through the partial index.
		page, err := s.ReadQueries().ListLibraryByRef(ctx, db.ListLibraryByRefParams{
			ExternalRef: query.ExternalRef, Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg,
			Shelf: stringNull(string(query.Shelf)), RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
			BeforeFinishedOn: nullableString(cursor.FinishedOn), BeforeID: beforeID, RowLimit: int64(limit + 1),
		})
		if err != nil {
			return nil, domain.Cursor{}, fmt.Errorf("store: list library by ref: %w", err)
		}
		rows = page
	} else if query.Deleted {
		page, err := s.ReadQueries().ListDeletedPage(ctx, db.ListDeletedPageParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, Shelf: stringNull(string(query.Shelf)),
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
			BeforeDeletedAt: nullableString(cursor.DeletedAt),
			BeforeID:        beforeID, RowLimit: int64(limit + 1),
		})
		if err != nil {
			return nil, domain.Cursor{}, fmt.Errorf("store: list deleted: %w", err)
		}
		rows = page
	} else if query.Sort == domain.SortRating {
		page, err := s.ReadQueries().ListLibraryByRating(ctx, db.ListLibraryByRatingParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, ExternalRef: externalRefArg,
			Shelf:     stringNull(string(query.Shelf)),
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
			BeforeRank:      rankNull(cursor.CompletionRank, cursor.ID != ""),
			BeforeRating:    rankNull(cursor.Rating, cursor.ID != ""),
			BeforeCreatedAt: stringNull(cursor.CreatedAt),
			BeforeID:        beforeID, RowLimit: int64(limit + 1),
		})
		if err != nil {
			return nil, domain.Cursor{}, fmt.Errorf("store: list library by rating: %w", err)
		}
		rows = page
	} else if query.Shelf == domain.CompletionWantTo {
		// A wish has no finish date, so the library's newest order would put every row in the same undated tie and
		// leave it to the id, which is a random string. It is ordered by when it was added (S22.2).
		page, err := s.ReadQueries().ListWantedPage(ctx, db.ListWantedPageParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, ExternalRef: externalRefArg,
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
			BeforeID:        beforeID,
			BeforeCreatedAt: stringNull(cursor.CreatedAt), RowLimit: int64(limit + 1),
		})
		if err != nil {
			return nil, domain.Cursor{}, fmt.Errorf("store: list wanted: %w", err)
		}
		rows = page
	} else {
		page, err := s.ReadQueries().ListLibraryPage(ctx, db.ListLibraryPageParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, Shelf: stringNull(string(query.Shelf)),
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
			BeforeFinishedOn: nullableString(cursor.FinishedOn), BeforeID: beforeID, RowLimit: int64(limit + 1),
		})
		if err != nil {
			return nil, domain.Cursor{}, fmt.Errorf("store: list library: %w", err)
		}
		rows = page
	}

	var next domain.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = domain.Cursor{ID: last.ID, FinishedOn: derefString(last.FinishedOn)}
		if query.Deleted {
			next = domain.Cursor{ID: last.ID, DeletedAt: derefString(last.DeletedAt)}
		}
		if query.Sort == domain.SortRating && !query.Deleted {
			rank := 0
			if last.Completion == string(domain.CompletionFinished) {
				rank = 1
			}
			next = domain.Cursor{
				ID: last.ID, Rating: int(last.RatingQ), CreatedAt: last.CreatedAt, CompletionRank: rank,
			}
		}
		if query.Shelf == domain.CompletionWantTo && query.Sort != domain.SortRating && !query.Deleted {
			next = domain.Cursor{ID: last.ID, CreatedAt: last.CreatedAt}
		}
	}
	out := make([]domain.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryFromRow(row))
	}
	return out, next, nil
}

// LibraryCount is how many entries the same query would list, independent of the page and the sort. A failed read is an
// error rather than zero: a screen that says "0 entries" because the database was busy is worse than one that says it
// could not count.
func (s *Store) LibraryCount(ctx context.Context, query domain.LibraryQuery) (int, error) {
	mediumArg, favouriteArg, workArg := any(nil), any(nil), any(nil)
	if query.Medium != "" {
		mediumArg = query.Medium
	}
	if query.Favourite != nil {
		favouriteArg = boolToInt(*query.Favourite)
	}
	if query.Work != "" {
		workArg = query.Work
	}
	ratingMinArg, ratingMaxArg := any(nil), any(nil)
	if query.RatingMin > 0 {
		ratingMinArg = int64(query.RatingMin)
	}
	if query.RatingMax > 0 {
		ratingMaxArg = int64(query.RatingMax)
	}
	fromArg, toArg := any(nil), any(nil)
	if query.From != "" {
		fromArg = query.From
	}
	if query.To != "" {
		toArg = query.To
	}
	// The two lists have different shelf rules (the Deleted list has no "not a wish" default), so each has its own
	// count rather than one number that would disagree with one of them.
	externalRefArg := any(nil)
	if query.ExternalRef != "" {
		externalRefArg = query.ExternalRef
	}
	var (
		total int64
		err   error
	)
	switch {
	case query.Deleted:
		total, err = s.ReadQueries().CountDeleted(ctx, db.CountDeletedParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, Shelf: stringNull(string(query.Shelf)),
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg, FinishedFrom: fromArg, FinishedTo: toArg,
		})
	case query.ExternalRef != "":
		total, err = s.ReadQueries().CountLibraryByRef(ctx, db.CountLibraryByRefParams{
			ExternalRef: query.ExternalRef, Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg,
			Shelf: stringNull(string(query.Shelf)), RatingMin: ratingMinArg, RatingMax: ratingMaxArg,
			FinishedFrom: fromArg, FinishedTo: toArg,
		})
	default:
		total, err = s.ReadQueries().CountLibrary(ctx, db.CountLibraryParams{
			Medium: mediumArg, Favourite: favouriteArg, WorkID: workArg, ExternalRef: externalRefArg,
			Shelf:     stringNull(string(query.Shelf)),
			RatingMin: ratingMinArg, RatingMax: ratingMaxArg, FinishedFrom: fromArg, FinishedTo: toArg,
		})
	}
	if err != nil {
		return 0, fmt.Errorf("store: count library: %w", err)
	}
	return int(total), nil
}

// Setting reads one stored switch, or the default when it was never written. A storage failure is an error, not the
// default: a switch that silently reads as on when the database is unavailable is a lie about her choice.
func (s *Store) Setting(ctx context.Context, key, fallback string) (string, error) {
	value, err := s.ReadQueries().GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read setting %q: %w", key, err)
	}
	return value, nil
}

// SetSetting stores one switch.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	now := s.Now().UTC().Format(timeLayout)
	if err := s.InTx(ctx, func(q *db.Queries) error {
		return q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: value, UpdatedAt: now})
	}); err != nil {
		return fmt.Errorf("store: write setting %q: %w", key, err)
	}
	return nil
}

// rankNull turns a cursor's number into the nullable argument a first page needs. It takes the presence flag rather
// than reading zero as absent, because zero is a real key on a rating-sorted library: an unfinished entry has no
// rating, so its rating and its rank are both 0. Only an empty cursor means there is no key at all, and getting that
// wrong ends a page early with rows still in the list.
func rankNull(value int, present bool) sql.NullInt64 {
	return sql.NullInt64{Int64: int64(value), Valid: present}
}

// stringNull is the same for a text key, where the empty string is never a real value either.
func stringNull(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

// Drafts returns drafts, most recently touched first, which is the Drafts list on the home screen.
func (s *Store) Drafts(ctx context.Context, limit int) ([]domain.Entry, error) {
	rows, err := s.ReadQueries().ListDrafts(ctx, int64(clampLimit(limit)))
	if err != nil {
		return nil, fmt.Errorf("store: list drafts: %w", err)
	}
	out := make([]domain.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryFromRow(row))
	}
	return out, nil
}

// EntriesOnWork returns the timeline of entries on one work, newest first.
func (s *Store) EntriesOnWork(ctx context.Context, workID string) ([]domain.Entry, error) {
	rows, err := s.ReadQueries().ListEntriesOnWork(ctx, workID)
	if err != nil {
		return nil, fmt.Errorf("store: entries on work: %w", err)
	}
	out := make([]domain.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryFromRow(row))
	}
	return out, nil
}

// Revisions returns an entry's history, newest first. It is append-only, so this is the whole truth.
func (s *Store) Revisions(ctx context.Context, entryID string) ([]domain.Revision, error) {
	all, _, err := s.RevisionsPage(ctx, entryID, 0, 0)
	if err != nil {
		return nil, err
	}
	return all, nil
}

// RevisionsPage returns one page of an entry's history, newest first, and a cursor for the next page. A zero
// before means the first page; a zero limit means every revision, which is what the library screen asks for.
func (s *Store) RevisionsPage(ctx context.Context, entryID string, before, limit int) ([]domain.Revision, int, error) {
	var beforeArg interface{}
	if before > 0 {
		beforeArg = int64(before)
	}
	rowLimit := int64(clampLimit(limit))
	if limit <= 0 {
		rowLimit = 1 << 31
	}
	rows, err := s.ReadQueries().ListRevisionsPage(ctx, db.ListRevisionsPageParams{
		EntryID: entryID, Before: beforeArg, RowLimit: rowLimit + 1,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("store: list revisions: %w", err)
	}
	var next int
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
		next = int(rows[len(rows)-1].Revision)
	}
	out := make([]domain.Revision, 0, len(rows))
	for _, row := range rows {
		var snapshot domain.Entry
		if err := json.Unmarshal([]byte(row.SnapshotJson), &snapshot); err != nil {
			return nil, 0, fmt.Errorf("store: decode revision: %w", err)
		}
		created, _ := time.Parse(timeLayout, row.CreatedAt)
		out = append(out, domain.Revision{
			ID: row.ID, EntryID: row.EntryID, Number: int(row.Revision), Snapshot: snapshot, CreatedAt: created,
		})
	}
	return out, next, nil
}

// RevisionAt reads one version of an entry, newest first being number one. A version that is not there is
// ErrNotFound, which the caller turns into a plain refusal rather than a restore of something else.
func (s *Store) RevisionAt(ctx context.Context, entryID string, revision int) (domain.Entry, error) {
	row, err := s.ReadQueries().GetRevision(ctx, db.GetRevisionParams{EntryID: entryID, Revision: int64(revision)})
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Entry{}, ErrNotFound
	}
	if err != nil {
		return domain.Entry{}, fmt.Errorf("store: read revision: %w", err)
	}
	var snapshot domain.Entry
	if err := json.Unmarshal([]byte(row.SnapshotJson), &snapshot); err != nil {
		return domain.Entry{}, fmt.Errorf("store: decode revision: %w", err)
	}
	return snapshot, nil
}

// EntryTags reads the genres and her own tags on an entry, in name order.
func (s *Store) EntryTags(ctx context.Context, entryID string) ([]domain.Tag, error) {
	rows, err := s.ReadQueries().ListEntryTags(ctx, entryID)
	if err != nil {
		return nil, fmt.Errorf("store: list entry tags: %w", err)
	}
	out := make([]domain.Tag, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Tag{Name: row.Name, Source: row.Source})
	}
	return out, nil
}

// AddAnswers stores the answers for an entry, in the same transaction as the save that needs them.
func (s *Store) AddAnswers(ctx context.Context, entryID string, answers []domain.Answer) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		// An answer is never deleted (invariant 4), so the first one she gave for a question is the one that stands.
		// A retried turn remembers the answers it already has and offers them again; a second row would put the same
		// question on the card twice.
		existing, err := q.ListAnswers(ctx, entryID)
		if err != nil {
			return fmt.Errorf("store: list answers: %w", err)
		}
		// A real answer stands first, between two of those. A skipped marker is not an answer: she can still answer
		// that question on a later turn, and the read prefers the answer she gave over the skip.
		answered := make(map[string]bool, len(existing))
		skipped := make(map[string]bool, len(existing))
		for _, row := range existing {
			if row.Skipped == 1 {
				skipped[row.QuestionID] = true
			} else {
				answered[row.QuestionID] = true
			}
		}
		for _, a := range answers {
			if answered[a.QuestionID] || (a.Skipped && skipped[a.QuestionID]) {
				continue
			}
			if a.Skipped {
				skipped[a.QuestionID] = true
			} else {
				answered[a.QuestionID] = true
			}
			values, err := json.Marshal(a.Values)
			if err != nil {
				return fmt.Errorf("store: encode answer: %w", err)
			}
			id := a.ID
			if id == "" {
				id = s.NewID()
			}
			if err := q.CreateAnswer(ctx, db.CreateAnswerParams{
				ID: id, EntryID: entryID, QuestionID: a.QuestionID, Category: a.Category, Prompt: a.Prompt,
				AnswerType: string(a.Type), AnswerJson: string(values), Skipped: boolToInt(a.Skipped), CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("store: create answer: %w", err)
			}
		}
		return nil
	})
}

// ReplaceTagAnswers writes a new set of describe picks and supersedes the old ones. The old rows stay, marked
// superseded, because an answer is never deleted; the card reads the newest one.
func (s *Store) ReplaceTagAnswers(ctx context.Context, entryID string, answers []domain.Answer) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		// The categories that had an answer before this edit. A category she cleared has to keep an empty row, or
		// the next AddAnswers would see no answer for it and put the old chips back from the turn's memory.
		current, err := q.ListAnswers(ctx, entryID)
		if err != nil {
			return fmt.Errorf("store: list answers to replace: %w", err)
		}
		had := make(map[string]db.Answer, len(current))
		for _, row := range current {
			if row.AnswerType == "tags" {
				had[row.QuestionID] = row
			}
		}
		if err := q.SupersedeTagAnswers(ctx, db.SupersedeTagAnswersParams{
			SupersededAt: sql.NullString{String: now, Valid: true}, EntryID: entryID,
		}); err != nil {
			return fmt.Errorf("store: supersede tag answers: %w", err)
		}
		written := make(map[string]bool, len(answers))
		for _, answer := range answers {
			values, err := json.Marshal(answer.Values)
			if err != nil {
				return fmt.Errorf("store: encode answer: %w", err)
			}
			id := answer.ID
			if id == "" {
				id = s.NewID()
			}
			if err := q.CreateAnswer(ctx, db.CreateAnswerParams{
				ID: id, EntryID: entryID, QuestionID: answer.QuestionID, Category: answer.Category,
				Prompt: answer.Prompt, AnswerType: string(answer.Type), AnswerJson: string(values),
				Skipped: boolToInt(answer.Skipped), CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("store: create answer: %w", err)
			}
			written[answer.QuestionID] = true
		}
		for questionID, row := range had {
			if written[questionID] {
				continue
			}
			if err := q.CreateAnswer(ctx, db.CreateAnswerParams{
				ID: s.NewID(), EntryID: entryID, QuestionID: questionID, Category: row.Category,
				Prompt: row.Prompt, AnswerType: row.AnswerType, AnswerJson: "[]", Skipped: 0, CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("store: clear answer: %w", err)
			}
		}
		return nil
	})
}

// Answers returns an entry's answers in the order they were written.
func (s *Store) Answers(ctx context.Context, entryID string) ([]domain.Answer, error) {
	rows, err := s.ReadQueries().ListAnswers(ctx, entryID)
	if err != nil {
		return nil, fmt.Errorf("store: list answers: %w", err)
	}
	// One row per question, in the order the questions first appear, and her answer wins over a skipped marker for
	// the same question: a skip is where the card was, not what she said.
	at := make(map[string]int, len(rows))
	out := make([]domain.Answer, 0, len(rows))
	for _, row := range rows {
		var values []string
		if err := json.Unmarshal([]byte(row.AnswerJson), &values); err != nil {
			return nil, fmt.Errorf("store: decode answer: %w", err)
		}
		created, _ := time.Parse(timeLayout, row.CreatedAt)
		answer := domain.Answer{
			ID: row.ID, EntryID: row.EntryID, QuestionID: row.QuestionID, Category: row.Category,
			Prompt: row.Prompt, Type: domain.AnswerType(row.AnswerType), Values: values,
			Skipped: row.Skipped == 1, CreatedAt: created,
		}
		if i, seen := at[answer.QuestionID]; seen {
			if out[i].Skipped && !answer.Skipped {
				out[i] = answer
			}
			continue
		}
		at[answer.QuestionID] = len(out)
		out = append(out, answer)
	}
	return out, nil
}

// --- sessions and the event log ------------------------------------------------------------------------

// CreateSession stores a new session.
func (s *Store) CreateSession(ctx context.Context, sess domain.Session) error {
	messages := sess.Messages
	if len(messages) == 0 {
		messages = json.RawMessage("[]")
	}
	seedJSON := "{}"
	if sess.Seed.Medium != "" {
		encoded, err := json.Marshal(sess.Seed)
		if err != nil {
			return fmt.Errorf("store: encode session seed: %w", err)
		}
		seedJSON = string(encoded)
	}
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		return q.CreateSession(ctx, db.CreateSessionParams{
			ID: sess.ID, Kind: string(sess.Kind), Title: sess.Title, EntryID: nullableString(sess.EntryID),
			MessagesJson: string(messages), SeedJson: seedJSON, State: string(sess.State),
			CreatedAt: now, UpdatedAt: now,
		})
	})
}

// ClaimSeed marks a session's seed as applied and returns it, once. A reconnect, a second device or a restart after
// the seed step ran finds Applied true and gets ok=false, so the seed step never runs twice. The check and the mark
// are one transaction, so two sockets opening at once cannot both claim it.
func (s *Store) ClaimSeed(ctx context.Context, sessionID string) (domain.Seed, bool, error) {
	var seed domain.Seed
	claimed := false
	err := s.InTx(ctx, func(q *db.Queries) error {
		row, err := q.GetSession(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: read session seed: %w", err)
		}
		var stored domain.SessionSeed
		if row.SeedJson != "" && row.SeedJson != "{}" {
			if unmarshalErr := json.Unmarshal([]byte(row.SeedJson), &stored); unmarshalErr != nil {
				return fmt.Errorf("store: read session seed: %w", unmarshalErr)
			}
		}
		if stored.Medium == "" || stored.Applied || row.State != string(domain.SessionActive) {
			return nil
		}
		stored.Applied = true
		encoded, err := json.Marshal(stored)
		if err != nil {
			return fmt.Errorf("store: encode session seed: %w", err)
		}
		if err := q.UpdateSessionSeed(ctx, db.UpdateSessionSeedParams{SeedJson: string(encoded), ID: sessionID}); err != nil {
			return fmt.Errorf("store: claim session seed: %w", err)
		}
		seed, claimed = stored.Seed, true
		return nil
	})
	return seed, claimed, err
}

// Session reads one session.
func (s *Store) Session(ctx context.Context, id string) (domain.Session, error) {
	row, err := s.ReadQueries().GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, ErrNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("store: read session: %w", err)
	}
	return sessionFromRow(row), nil
}

// SetSessionState moves a session to saved or discarded.
func (s *Store) SetSessionState(ctx context.Context, id string, state domain.SessionState) error {
	now := s.Now().UTC().Format(timeLayout)
	return s.InTx(ctx, func(q *db.Queries) error {
		return q.SetSessionState(ctx, db.SetSessionStateParams{State: string(state), UpdatedAt: now, ID: id})
	})
}

// ActiveSessions is the Drafts list of sessions that can be resumed.
func (s *Store) ActiveSessions(ctx context.Context, limit int) ([]domain.Session, error) {
	return s.Sessions(ctx, domain.SessionActive, "", "", limit)
}

// GeneralSessions is the past library chats, newest first.
func (s *Store) GeneralSessions(ctx context.Context, limit int) ([]domain.Session, error) {
	return s.Sessions(ctx, "", domain.SessionGeneral, "", limit)
}

// Sessions lists sessions newest first, with an optional state and kind. before is the opaque cursor from the
// previous page (see domain.SessionKey), empty on the first page.
func (s *Store) Sessions(ctx context.Context, state domain.SessionState, kind domain.SessionKind, before string, limit int) ([]domain.Session, error) {
	var stateArg, kindArg, beforeArg interface{}
	if state != "" {
		stateArg = string(state)
	}
	if kind != "" {
		kindArg = string(kind)
	}
	if before != "" {
		beforeArg = before
	}
	rows, err := s.ReadQueries().ListSessions(ctx, db.ListSessionsParams{
		State: stateArg, Kind: kindArg, Before: beforeArg, RowLimit: int64(clampLimit(limit)),
	})
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	out := make([]domain.Session, 0, len(rows))
	for _, row := range rows {
		out = append(out, sessionFromRow(row))
	}
	return out, nil
}

// AppendEvent writes one event with the next sequence number for its session and returns it. The number is chosen by
// the statement and the unique index is the backstop, so a resume cannot replay an event twice.
func (s *Store) AppendEvent(ctx context.Context, sessionID, kind string, payload []byte) (domain.SessionEvent, error) {
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	now := s.Now().UTC()
	id := s.NewID()
	var out domain.SessionEvent
	err := s.InTx(ctx, func(q *db.Queries) error {
		head, err := q.HeadSequence(ctx, sessionID)
		if err != nil {
			return fmt.Errorf("store: head sequence: %w", err)
		}
		if err := q.AppendSessionEvent(ctx, db.AppendSessionEventParams{
			ID: id, SessionID: sessionID, SessionID_2: sessionID, Kind: kind,
			PayloadJson: string(payload), CreatedAt: now.Format(timeLayout),
		}); err != nil {
			return fmt.Errorf("store: append event: %w", err)
		}
		out = domain.SessionEvent{
			ID: id, SessionID: sessionID, Seq: int(asInt(head)) + 1, Kind: kind,
			Payload: json.RawMessage(payload), CreatedAt: now,
		}
		return nil
	})
	return out, err
}

// EventsSince replays the log after a client's last seen sequence number.
func (s *Store) EventsSince(ctx context.Context, sessionID string, seq int) ([]domain.SessionEvent, error) {
	rows, err := s.ReadQueries().ListSessionEventsSince(ctx, db.ListSessionEventsSinceParams{
		SessionID: sessionID, Seq: int64(seq),
	})
	if err != nil {
		return nil, fmt.Errorf("store: list events: %w", err)
	}
	out := make([]domain.SessionEvent, 0, len(rows))
	for _, row := range rows {
		created, _ := time.Parse(timeLayout, row.CreatedAt)
		out = append(out, domain.SessionEvent{
			ID: row.ID, SessionID: row.SessionID, Seq: int(row.Seq), Kind: row.Kind,
			Payload: json.RawMessage(row.PayloadJson), CreatedAt: created,
		})
	}
	return out, nil
}

// HeadSequence is the highest sequence number in a session, which hello reports.
func (s *Store) HeadSequence(ctx context.Context, sessionID string) (int, error) {
	head, err := s.ReadQueries().HeadSequence(ctx, sessionID)
	if err != nil {
		return 0, fmt.Errorf("store: head sequence: %w", err)
	}
	return int(asInt(head)), nil
}

// CompactTextDeltas removes the streamed chunks a finished turn has already collapsed into the stored message. The
// log is for resume only, so this loses nothing a client can ask for.
func (s *Store) CompactTextDeltas(ctx context.Context, sessionID string, beforeSeq int) error {
	return s.InTx(ctx, func(q *db.Queries) error {
		return q.DeleteCompactedEvents(ctx, db.DeleteCompactedEventsParams{
			SessionID: sessionID, Seq: int64(beforeSeq),
		})
	})
}

// --- helpers -------------------------------------------------------------------------------------------

func (s *Store) entryParams(e domain.Entry) (db.CreateEntryParams, error) {
	spans, err := json.Marshal(e.BodySpans)
	if err != nil {
		return db.CreateEntryParams{}, fmt.Errorf("store: encode spans: %w", err)
	}
	status := string(e.Status)
	if status == "" {
		status = string(domain.StatusDraft)
	}
	now := s.Now().UTC().Format(timeLayout)
	return db.CreateEntryParams{
		ID: e.ID, WorkID: e.WorkID, RatingQ: int64(e.Rating), RatingScale: domain.RatingScale,
		Favourite: boolToInt(e.Favourite), Season: nullableInt(e.Season), Verdict: e.Verdict, Body: e.Body,
		BodyOrigin: string(e.BodyOrigin), ImportedFrom: e.ImportedFrom, BodySpansJson: string(spans),
		Format: e.Format, Completion: string(e.CompletionState()), Progress: e.Normalized().Progress,
		ExternalRef: e.ExternalRef, FinishedOn: nullableString(e.FinishedOn), Status: status,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func workFromRow(row db.Work) domain.Work {
	w := domain.Work{
		ID: row.ID, Medium: row.Medium, Title: row.Title, OriginalTitle: row.OriginalTitle, Year: int(row.Year),
		CoverPath: row.CoverPath, CoverSource: row.CoverSource,
		PrimaryProvider: row.PrimaryProvider, PrimaryID: row.PrimaryID, Verified: row.Verified == 1,
	}
	_ = json.Unmarshal([]byte(row.CreatorJson), &w.Creators)
	_ = json.Unmarshal([]byte(row.DetailsJson), &w.Details)
	return w
}

func entryFromRow(row db.Entry) domain.Entry {
	e := domain.Entry{
		ID: row.ID, WorkID: row.WorkID, Rating: int(row.RatingQ), RatingScale: row.RatingScale,
		Favourite: row.Favourite == 1, Season: intPtr(row.Season), Verdict: row.Verdict, Body: row.Body,
		BodyOrigin: domain.BodyOrigin(row.BodyOrigin), ImportedFrom: row.ImportedFrom,
		ExternalRef: row.ExternalRef, Format: row.Format, FinishedOn: derefString(row.FinishedOn),
		Status:     domain.Status(row.Status),
		Completion: domain.Completion(row.Completion), Progress: row.Progress,
		Deleted: row.DeletedAt != nil,
	}
	_ = json.Unmarshal([]byte(row.BodySpansJson), &e.BodySpans)
	e.CreatedAt, _ = time.Parse(timeLayout, row.CreatedAt)
	e.UpdatedAt, _ = time.Parse(timeLayout, row.UpdatedAt)
	// A soft delete's timestamp is read the same way as the others, so the Deleted list can say when.
	if row.DeletedAt != nil {
		e.DeletedAt, _ = time.Parse(timeLayout, *row.DeletedAt)
	}
	return e
}

func sessionFromRow(row db.Session) domain.Session {
	out := domain.Session{
		ID: row.ID, Kind: domain.SessionKind(row.Kind), Title: row.Title,
		EntryID: derefString(row.EntryID), State: domain.SessionState(row.State),
		DraftVersion: int(row.DraftVersion),
		Messages:     json.RawMessage(row.MessagesJson),
	}
	if row.SeedJson != "" && row.SeedJson != "{}" {
		_ = json.Unmarshal([]byte(row.SeedJson), &out.Seed)
	}
	out.CreatedAt, _ = time.Parse(timeLayout, row.CreatedAt)
	out.UpdatedAt, _ = time.Parse(timeLayout, row.UpdatedAt)
	return out
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullableInt(i *int) *int64 {
	if i == nil {
		return nil
	}
	v := int64(*i)
	return &v
}

func intPtr(i *int64) *int {
	if i == nil {
		return nil
	}
	v := int(*i)
	return &v
}

// asInt reads a value sqlc could not type, such as COALESCE(MAX(...)). SQLite returns integers as int64.
func asInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

// clampLimit keeps a page bounded whatever the caller asks for (docs/STANDARDS.md 4a: 50 default, 100 max).
func clampLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 100 {
		return 100
	}
	return limit
}

// ShelfCounts is how many entries each shelf holds, in one read. It is not a LibraryCount with three shelves: the
// tabs' numbers ignore every filter, so a medium chip cannot make the Finished tab disagree with the list under it.
func (s *Store) ShelfCounts(ctx context.Context) (domain.ShelfCounts, error) {
	row, err := s.ReadQueries().CountShelves(ctx)
	if err != nil {
		return domain.ShelfCounts{}, fmt.Errorf("store: count shelves: %w", err)
	}
	return domain.ShelfCounts{
		Finished: int(row.Finished), Abandoned: int(row.Abandoned), WantTo: int(row.WantTo),
	}, nil
}

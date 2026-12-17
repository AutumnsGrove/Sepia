package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AutumnsGrove/sepia/internal/contract"
	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/session"
)

// The REST half from api/openapi.yaml: the pages that refresh, the lists, and the actions that must survive a
// reload. Every one sits behind the same guard as the socket, carries the same envelope on failure, and is paged
// with an opaque cursor, never an offset (docs/STANDARDS.md 4).

// Limits from docs/STANDARDS.md 4a. A body over maxJSONBody is refused, and a list page is capped rather than
// quietly shortened.
const (
	maxJSONBody  = 64 << 10
	defaultLimit = 50
	maxLimit     = 100
)

// writeJSON is the one success shape: JSON, no cache, and the status the contract names.
func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong. Try again.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// needEngine answers the "the service is still starting" state without a panic.
func (s *Server) needEngine(w http.ResponseWriter) bool {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Sepia is still starting. Try again in a moment.")
		return false
	}
	return true
}

// decodeJSON reads one bounded JSON body strictly. A wrong content type, a body over the limit, an unknown field
// and trailing data are all refused with their own stable code.
func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	if strings.TrimSpace(mediaType) != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "bad_content_type", "Send that as JSON.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody+1)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "That is too big to send.")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_value", "That request could not be read.")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_value", "That request had more than one object in it.")
		return false
	}
	return true
}

// queryLimit reads ?limit, caps it and refuses a value that is not a number.
func queryLimit(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return defaultLimit, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, false
	}
	if value > maxLimit {
		value = maxLimit
	}
	return value, true
}

// encodeCursor packs the parts of a cursor into one opaque string.
func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "\x1f")))
}

func decodeCursor(raw string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, false
	}
	parts := strings.Split(string(decoded), "\x1f")
	for _, part := range parts {
		if strings.ContainsRune(part, 0) {
			return nil, false
		}
	}
	return parts, true
}

// cursorSignature names the query a cursor was made under: the list, its sort and its filters. The cursor carries
// it, so one handed to a different query is refused instead of answering a page from somewhere else.
func cursorSignature(list string, fields ...string) string {
	sum := sha256.Sum256([]byte(list + "\x1f" + strings.Join(fields, "\x1f")))
	return hex.EncodeToString(sum[:8])
}

// boundCursor splits a cursor and refuses one that was made for another query. keys is how many key parts the list's
// order has, and a cursor that is not the whole thing is refused rather than half-read.
func boundCursor(raw, signature string, keys int) ([]string, bool) {
	parts, ok := decodeCursor(raw)
	if !ok {
		return nil, false
	}
	if len(parts) == 0 {
		return nil, true
	}
	if len(parts) != keys+1 || parts[0] != signature {
		return nil, false
	}
	return parts[1:], true
}

// restError maps an engine or store failure to the contract's code and status. An unrecognised failure is internal
// and logged, never described to the client.
func (s *Server) restError(w http.ResponseWriter, err error) {
	if session.IsNotFound(err) {
		writeError(w, http.StatusNotFound, "not_found", "There is nothing here.")
		return
	}
	if errors.Is(err, session.ErrClosed) {
		writeError(w, http.StatusConflict, "session_closed", "This conversation is finished. Start a new one.")
		return
	}
	if code, message, ok := refusalOf(err); ok {
		status := contract.Status(contract.ErrorCode(code))
		writeError(w, status, code, message)
		return
	}
	s.log.Error("request failed", "err", err.Error())
	writeError(w, http.StatusInternalServerError, "internal", "Something went wrong. Try again.")
}

// --- sessions -------------------------------------------------------------------------------------------

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	if r.Method == http.MethodPost {
		s.createSession(w, r)
		return
	}
	s.listSessions(w, r)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string       `json:"kind"`
		Title string       `json:"title"`
		Seed  *domain.Seed `json:"seed"`
	}
	if !s.decodeJSON(w, r, &body) {
		return
	}
	if len(body.Title) > 300 {
		writeError(w, http.StatusBadRequest, "invalid_value", "That title is too long.")
		return
	}
	// The seed is work metadata a doorway hands over: validated at the edge, then stored on the session. Nothing is
	// saved by the seed itself, and no unknown seed field could have survived the strict decoder.
	var seed *domain.Seed
	if body.Seed != nil {
		normalized, seedErr := body.Seed.Normalize()
		if seedErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_value", domain.SeedMessage(seedErr))
			return
		}
		if domain.SessionKind(body.Kind) != domain.SessionEntry {
			writeError(w, http.StatusBadRequest, "invalid_value", "Only an entry session takes a seed.")
			return
		}
		seed = &normalized
	}
	ctx := r.Context()
	var (
		sess domain.Session
		err  error
	)
	switch domain.SessionKind(body.Kind) {
	case domain.SessionEntry:
		if seed != nil {
			sess, err = s.engine.CreateEntrySeeded(ctx, *seed)
		} else {
			sess, err = s.engine.CreateEntry(ctx)
		}
	case domain.SessionGeneral:
		sess, err = s.engine.CreateGeneral(ctx, body.Title)
	default:
		writeError(w, http.StatusBadRequest, "invalid_value", "A session is either an entry or a chat.")
		return
	}
	if err != nil {
		s.restError(w, err)
		return
	}
	waiting := ""
	if sess.Kind == domain.SessionEntry {
		waiting = string(session.WaitingPickWork)
	}
	writeJSON(w, http.StatusCreated, wireSessionOf(sess, waiting))
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	state := domain.SessionState(query.Get("state"))
	kind := domain.SessionKind(query.Get("kind"))
	switch state {
	case "", domain.SessionActive, domain.SessionSaved, domain.SessionDiscarded:
	default:
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a session state.")
		return
	}
	switch kind {
	case "", domain.SessionEntry, domain.SessionGeneral:
	default:
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a kind of session.")
		return
	}
	limit, ok := queryLimit(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a page size.")
		return
	}
	signature := cursorSignature("sessions", string(state), string(kind))
	parts, ok := boundCursor(query.Get("cursor"), signature, 1)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a cursor Sepia gave you.")
		return
	}
	before := ""
	if len(parts) == 1 {
		before = parts[0]
	}
	ctx := r.Context()
	sessions, err := s.engine.Sessions(ctx, state, kind, before, limit+1)
	if err != nil {
		s.restError(w, err)
		return
	}
	var next *string
	if len(sessions) > limit {
		sessions = sessions[:limit]
		last := sessions[len(sessions)-1]
		cursor := encodeCursor(signature, instant(last.UpdatedAt)+"|"+last.ID)
		next = &cursor
	}
	items := make([]wireSession, 0, len(sessions))
	for _, sess := range sessions {
		waiting := ""
		if sess.Kind == domain.SessionEntry {
			reason, title, waitErr := s.engine.WaitingAndTitle(ctx, sess.ID)
			if waitErr != nil {
				s.restError(w, waitErr)
				return
			}
			waiting = string(reason)
			// The row's title for an entry session is the work it is about, which is what the Drafts list shows.
			if title != "" {
				sess.Title = title
			}
		}
		items = append(items, wireSessionOf(sess, waiting))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (s *Server) serveSession(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	id := r.PathValue("id")
	sess, err := s.engine.Session(r.Context(), id)
	if err != nil {
		s.restError(w, err)
		return
	}
	waiting := ""
	if sess.Kind == domain.SessionEntry {
		reason, title, waitErr := s.engine.WaitingAndTitle(r.Context(), sess.ID)
		if waitErr != nil {
			s.restError(w, waitErr)
			return
		}
		waiting = string(reason)
		if title != "" {
			sess.Title = title
		}
	}
	writeJSON(w, http.StatusOK, wireSessionOf(sess, waiting))
}

// deleteSession throws an in-progress review away. The row stays in the database and is marked deleted, so it leaves
// every list without anything being erased. A saved session is not a draft and is refused.
func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	if err := s.engine.DeleteSession(r.Context(), r.PathValue("id")); err != nil {
		s.restError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// replaceAnswers is the Edit on an answered Describe card. It replaces only the tag answers she was offered, and
// the old rows are superseded rather than deleted.
func (s *Server) replaceAnswers(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	var body struct {
		Categories map[string][]string `json:"categories"`
	}
	if !s.decodeJSON(w, r, &body) {
		return
	}
	if body.Categories == nil {
		writeError(w, http.StatusBadRequest, "invalid_value", "Send the chips she picked.")
		return
	}
	if err := s.engine.ReplaceTagAnswers(r.Context(), r.PathValue("id"), body.Categories); err != nil {
		s.restError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadMedia is S18. Refusing with a stable code is honest; a 201 with nowhere to put the file is not.
func (s *Server) uploadMedia(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	if _, err := s.engine.Session(r.Context(), r.PathValue("id")); err != nil {
		s.restError(w, err)
		return
	}
	s.notBuilt(w, r)
}

// --- entries --------------------------------------------------------------------------------------------

// shelfCounts is the number on each of the Library's three tabs. It is its own route rather than a field on the list
// because it can fail on its own: a screen whose tabs have no number still has its list, and a list that failed to
// load leaves numbers counting nothing.
func (s *Server) shelfCounts(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	counts, err := s.engine.ShelfCounts(r.Context())
	if err != nil {
		s.restError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

func (s *Server) listEntries(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	query := r.URL.Query()
	medium := query.Get("medium")
	if medium != "" {
		switch medium {
		case "film", "tv", "book", "game", "album", "podcast", "website", "theatre", "other":
		default:
			writeError(w, http.StatusBadRequest, "invalid_value", "That is not a medium Sepia knows.")
			return
		}
	}
	var favourite *bool
	if raw := query.Get("favourite"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_value", "favourite is true or false.")
			return
		}
		favourite = &value
	}
	deleted := false
	if raw := query.Get("deleted"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_value", "deleted is true or false.")
			return
		}
		deleted = value
	}
	sort, ok := domain.ParseLibrarySort(query.Get("sort"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not an order Sepia sorts by.")
		return
	}
	work := query.Get("work")
	if len(work) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a work Sepia knows.")
		return
	}
	externalRef := query.Get("external_ref")
	if externalRef != "" && !domain.ValidExternalRef(externalRef) {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a reference Sepia can look up.")
		return
	}
	if externalRef != "" && deleted {
		writeError(w, http.StatusBadRequest, "invalid_value", "A reference lookup is not the Deleted list.")
		return
	}
	// An unnamed shelf is the library proper: everything she has reviewed, not the list of things she means to read.
	var shelf domain.Completion
	if raw := query.Get("completion"); raw != "" {
		parsed, known := domain.ParseCompletion(raw)
		if !known {
			writeError(w, http.StatusBadRequest, "invalid_value", "That is not a shelf Sepia knows.")
			return
		}
		shelf = parsed
	}
	ratingMin, ok := queryRating(query.Get("rating_min"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "A rating filter is between 1 and 20.")
		return
	}
	ratingMax, ok := queryRating(query.Get("rating_max"))
	if !ok || (ratingMin > 0 && ratingMax > 0 && ratingMin > ratingMax) {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a rating range Sepia knows.")
		return
	}
	finishedFrom, ok := queryDate(query.Get("finished_from"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a date Sepia knows.")
		return
	}
	finishedTo, ok := queryDate(query.Get("finished_to"))
	if !ok || (finishedFrom != "" && finishedTo != "" && finishedFrom > finishedTo) {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a date range Sepia knows.")
		return
	}
	limit, ok := queryLimit(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a page size.")
		return
	}
	// The order decides how many keys the cursor carries, and the filters are part of what it was made for.
	keys := 2
	if sort == domain.SortRating && !deleted {
		keys = 4
	}
	signature := cursorSignature("entries", medium, boolText(favourite), work, externalRef, string(shelf), string(sort),
		strconv.FormatBool(deleted), strconv.Itoa(ratingMin), strconv.Itoa(ratingMax), finishedFrom, finishedTo)
	parts, ok := boundCursor(query.Get("cursor"), signature, keys)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a cursor Sepia gave you.")
		return
	}
	cursor := domain.Cursor{}
	if len(parts) == keys {
		switch {
		case deleted:
			cursor = domain.Cursor{DeletedAt: parts[0], ID: parts[1]}
		case sort == domain.SortRating:
			rank, rankErr := strconv.Atoi(parts[0])
			rating, err := strconv.Atoi(parts[1])
			if rankErr != nil || (rank != 0 && rank != 1) {
				writeError(w, http.StatusBadRequest, "invalid_value", "That is not a cursor Sepia gave you.")
				return
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_value", "That is not a cursor Sepia gave you.")
				return
			}
			cursor = domain.Cursor{Rating: rating, CreatedAt: parts[2], ID: parts[3], CompletionRank: rank}
		case shelf == domain.CompletionWantTo:
			// A wish has no finish date, so its page is resumed from when it was added (S22.2).
			cursor = domain.Cursor{CreatedAt: parts[0], ID: parts[1]}
		default:
			cursor = domain.Cursor{FinishedOn: parts[0], ID: parts[1]}
		}
	}
	ctx := r.Context()
	filters := domain.LibraryQuery{
		Medium: medium, Favourite: favourite, Work: work, ExternalRef: externalRef, Shelf: shelf, Sort: sort,
		Deleted: deleted, RatingMin: ratingMin, RatingMax: ratingMax, From: finishedFrom, To: finishedTo,
	}
	entries, next, err := s.engine.Library(ctx, filters, cursor, limit)
	if err != nil {
		s.restError(w, err)
		return
	}
	// The total is the filters', not the page's: it is what the tool row says, and it does not move as she scrolls.
	total, err := s.engine.LibraryCount(ctx, filters)
	if err != nil {
		s.restError(w, err)
		return
	}
	items := make([]wireEntry, 0, len(entries))
	for _, entry := range entries {
		view, viewErr := s.engine.EntryView(ctx, entry.ID)
		if viewErr != nil {
			s.restError(w, viewErr)
			return
		}
		items = append(items, wireEntryOf(view))
	}
	var cursorOut *string
	if !next.Empty() {
		var encoded string
		switch {
		case deleted:
			encoded = encodeCursor(signature, next.DeletedAt, next.ID)
		case sort == domain.SortRating:
			encoded = encodeCursor(signature, strconv.Itoa(next.CompletionRank), strconv.Itoa(next.Rating),
				next.CreatedAt, next.ID)
		case shelf == domain.CompletionWantTo:
			encoded = encodeCursor(signature, next.CreatedAt, next.ID)
		default:
			encoded = encodeCursor(signature, next.FinishedOn, next.ID)
		}
		cursorOut = &encoded
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": cursorOut, "total": total})
}

// queryRating reads a quarter-star bound. Zero is "not filtered", because a stored rating is 1 to 20 and the one value
// that cannot be a rating is the one that means no bound.
func queryRating(raw string) (int, bool) {
	if raw == "" {
		return 0, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 20 {
		return 0, false
	}
	return value, true
}

// queryDate reads a finish-date bound, inclusive, as a plain YYYY-MM-DD day. A nonsense date is refused rather than
// parsed loosely: "31 Feb" silently becoming March is a filter she did not ask for.
func queryDate(raw string) (string, bool) {
	if raw == "" {
		return "", true
	}
	if _, err := time.Parse("2006-01-02", raw); err != nil {
		return "", false
	}
	return raw, true
}

// boolText keeps "not filtered" apart from "filtered to false" in a cursor's signature, so the two lists cannot share
// a cursor by accident.
func boolText(value *bool) string {
	if value == nil {
		return "any"
	}
	return strconv.FormatBool(*value)
}

func (s *Server) serveEntry(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	view, err := s.engine.EntryView(r.Context(), r.PathValue("id"))
	if err != nil {
		s.restError(w, err)
		return
	}
	// The REST entry is the library's: a draft is reached through its session and the socket, and its rating may be
	// zero, which the entry contract does not allow. A deleted entry is answered, because following a stale link is
	// how she reaches Restore.
	if view.Entry.Status != domain.StatusSaved {
		writeError(w, http.StatusNotFound, "not_found", "There is nothing here.")
		return
	}
	writeJSON(w, http.StatusOK, wireEntryOf(view))
}

func (s *Server) listRevisions(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	entryID := r.PathValue("id")
	limit, ok := queryLimit(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a page size.")
		return
	}
	signature := cursorSignature("revisions", entryID)
	parts, ok := boundCursor(r.URL.Query().Get("cursor"), signature, 1)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a cursor Sepia gave you.")
		return
	}
	before := 0
	if len(parts) == 1 {
		before, _ = strconv.Atoi(parts[0])
	}
	ctx := r.Context()
	view, err := s.engine.EntryView(ctx, entryID)
	if err != nil {
		s.restError(w, err)
		return
	}
	revisions, next, err := s.engine.RevisionsPage(ctx, entryID, before, limit)
	if err != nil {
		s.restError(w, err)
		return
	}
	items := make([]wireRevision, 0, len(revisions))
	for _, revision := range revisions {
		items = append(items, wireRevisionOf(revision, view.Work, view.Answers))
	}
	var cursorOut *string
	if next > 0 {
		encoded := encodeCursor(signature, strconv.Itoa(next))
		cursorOut = &encoded
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": cursorOut})
}

func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	ctx := r.Context()
	if _, err := s.engine.EntryView(ctx, r.PathValue("id")); err != nil {
		s.restError(w, err)
		return
	}
	if err := s.engine.DeleteEntry(ctx, r.PathValue("id")); err != nil {
		s.restError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// restoreEntry is the way back out of the Deleted list. Nothing was erased, so nothing is rebuilt: the row is
// un-marked and the entry appears in the library exactly where it was.
func (s *Server) restoreEntry(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	if err := s.engine.RestoreEntry(r.Context(), r.PathValue("id")); err != nil {
		s.restError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- settings -------------------------------------------------------------------------------------------

// settings reads and writes the few switches the Settings screen holds. It is the whole object either way, so a
// partial write cannot leave a switch showing something that is not in force.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var body struct {
			Preread *bool `json:"preread"`
		}
		if !s.decodeJSON(w, r, &body) {
			return
		}
		if body.Preread == nil {
			writeError(w, http.StatusBadRequest, "invalid_value", "Say whether the pre-read is on.")
			return
		}
		updated, err := s.engine.SetSettings(ctx, session.Settings{Preread: *body.Preread})
		if err != nil {
			s.restError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"preread": updated.Preread})
		return
	}
	current, err := s.engine.Settings(ctx)
	if err != nil {
		s.restError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preread": current.Preread})
}

// --- works, search, export, version and services -----------------------------------------------------------

func (s *Server) serveWork(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	view, err := s.engine.WorkView(r.Context(), r.PathValue("id"))
	if err != nil {
		s.restError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wireWorkDetailOf(view))
}

// search finds her own words: the work's title, the review body and the answers she gave. The text never reaches
// FTS5's syntax raw (domain.ParseSearchText), and a search that is too long or too many words is refused with plain
// copy rather than quietly cut.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	query := r.URL.Query().Get("q")
	if strings.TrimSpace(query) == "" {
		writeError(w, http.StatusBadRequest, "invalid_value", "Type something to search for.")
		return
	}
	if _, err := domain.ParseSearchText(query); err != nil {
		switch {
		case errors.Is(err, domain.ErrSearchTooLong):
			writeError(w, http.StatusBadRequest, "invalid_value", "That search is too long.")
		case errors.Is(err, domain.ErrSearchTooManyWords):
			writeError(w, http.StatusBadRequest, "invalid_value", "Try fewer words.")
		default:
			writeError(w, http.StatusBadRequest, "invalid_value", "Type something to search for.")
		}
		return
	}
	limit, ok := queryLimit(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_value", "That is not a page size.")
		return
	}
	hits, total, err := s.engine.Search(r.Context(), domain.SearchQuery{Text: query, Limit: limit})
	if err != nil {
		s.restError(w, err)
		return
	}
	items := make([]wireSearchHit, 0, len(hits))
	for _, hit := range hits {
		items = append(items, wireSearchHitOf(hit))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) exportStub(w http.ResponseWriter, r *http.Request) {
	if !s.needEngine(w) {
		return
	}
	s.notBuilt(w, r)
}

func (s *Server) serveVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.update.VersionInfo(s.cfg.Deployment()))
}

// serveServices reports what is configured. It never makes a live call: a screen that needs one answers slowly,
// and this is the screen that explains why something is slow.
func (s *Server) serveServices(w http.ResponseWriter, r *http.Request) {
	state := func(configured bool) string {
		if configured {
			return "ok"
		}
		return "not_configured"
	}
	// "ok" means configured, not probed: this route never makes a live call, so the screen that explains a slow
	// dependency never becomes one. The panel's words say so ("Ready", not "Reachable").
	keyed := state(s.cfg.OpenRouterKey != "")
	services := []map[string]any{
		{"name": "main_model", "state": keyed, "detail": s.cfg.Model},
		{"name": "decisions", "state": keyed, "detail": "Quick pre-read and routing"},
		{"name": "tmdb", "state": state(s.cfg.TMDBKey != ""), "detail": "Films and TV"},
		{"name": "open_library", "state": "ok", "detail": "Books"},
		{"name": "musicbrainz", "state": "ok", "detail": "Albums"},
		{"name": "applepodcasts", "state": "ok", "detail": "Podcasts"},
		{"name": "polaris", "state": state(s.cfg.PolarisURL != ""), "detail": "Web lookups"},
		{"name": "database", "state": state(s.engine != nil), "detail": "Your entries and drafts"},
		s.backupsService(r.Context()),
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": services})
}

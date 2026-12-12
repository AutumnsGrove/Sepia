package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/store"
)

// draftSession makes an active entry session with a draft linked to a saved work, which is the state every draft
// operation starts from.
func draftSession(t *testing.T) (*Engine, *store.Store, domain.Session) {
	t.Helper()
	e, db := newEngine(t)
	ctx := context.Background()
	if err := db.SaveWork(ctx, domain.Work{ID: "w1", Medium: "book", Title: "The Lantern Keeper", Verified: true}); err != nil {
		t.Fatalf("SaveWork: %v", err)
	}
	return e, db, draftFor(t, e, db, "w1")
}

func patch(kv map[string]any) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(kv))
	for key, value := range kv {
		body, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		out[key] = body
	}
	return out
}

// --- edit -----------------------------------------------------------------------------------------------

func TestEditDraftBumpsTheVersionAndKeepsTheCardWhole(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()

	draft, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{
		"rating": 17, "body": "A quiet book about light and memory.", "verdict": "Lovely",
		"finished_on": "2026-10-30", "favourite": true,
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if draft.Version != 1 {
		t.Errorf("version = %d, want 1", draft.Version)
	}
	entry := draft.Entry
	if entry.Rating != 17 || entry.Body != "A quiet book about light and memory." || entry.Verdict != "Lovely" ||
		entry.FinishedOn != "2026-10-30" || !entry.Favourite {
		t.Errorf("entry = %+v", entry)
	}
	if entry.BodyOrigin != domain.BodyTyped || len(entry.BodySpans) != 0 {
		t.Errorf("origin = %q, spans = %v; a typed body is hers, with no spans", entry.BodyOrigin, entry.BodySpans)
	}

	// The snapshot event carries the new card, which is what a resuming client redraws.
	events, err := e.store.EventsSince(ctx, sess.ID, 0)
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	if len(events) != 1 || events[0].Kind != store.EventDraftSnapshot {
		t.Fatalf("events = %+v", events)
	}
	var snapshot struct {
		Version int          `json:"version"`
		Draft   domain.Entry `json:"draft"`
	}
	if err := json.Unmarshal(events[0].Payload, &snapshot); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Version != 1 || snapshot.Draft.Rating != 17 {
		t.Errorf("snapshot = %+v", snapshot)
	}
}

// A stale version is refused and changes nothing, which is the whole point of the version.
func TestEditDraftRefusesAStaleVersion(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	if _, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{"rating": 12})}); err != nil {
		t.Fatalf("first edit: %v", err)
	}
	_, staleErr := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{"rating": 4})})
	var refusal *Refusal
	if !errors.As(staleErr, &refusal) || refusal.Code != CodeStaleVersion {
		t.Fatalf("stale edit = %v, want a stale_version refusal", staleErr)
	}
	draft, err := e.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if draft.Entry.Rating != 12 || draft.Version != 1 {
		t.Errorf("the stale edit changed the card: %+v", draft)
	}
}

func TestEditDraftRefusesUnknownFieldsAndBadValues(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	cases := map[string]struct {
		set  map[string]json.RawMessage
		code string
	}{
		"unknown field":   {patch(map[string]any{"colour": "blue"}), CodeUnknownField},
		"rating too high": {patch(map[string]any{"rating": 21}), CodeInvalidValue},
		"rating negative": {patch(map[string]any{"rating": -1}), CodeInvalidValue},
		"body too long":   {patch(map[string]any{"body": strings.Repeat("a", domain.MaxBodyLength+1)}), CodeInvalidValue},
		"season zero":     {patch(map[string]any{"season": 0}), CodeInvalidValue},
		"rating as text":  {map[string]json.RawMessage{"rating": json.RawMessage(`"five"`)}, CodeInvalidValue},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: tc.set})
			var refusal *Refusal
			if !errors.As(err, &refusal) || refusal.Code != tc.code {
				t.Fatalf("edit = %v, want %s", err, tc.code)
			}
		})
	}
}

// --- confirm --------------------------------------------------------------------------------------------

func TestConfirmSavesOnce(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	draft, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{
		"rating": 17, "body": "A quiet book about light and memory.",
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}

	entry, version, events, err := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: draft.Version, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if entry.Status != domain.StatusSaved || entry.Rating != 17 {
		t.Errorf("entry = %+v", entry)
	}
	if version != draft.Version+1 {
		t.Errorf("version = %d, want %d", version, draft.Version+1)
	}
	if len(events) != 2 || events[0].Kind != store.EventDraftSnapshot || events[1].Kind != store.EventSaved {
		t.Errorf("events = %+v", events)
	}

	// One save: a second confirm cannot find an active session or a matching version.
	if _, _, _, secondErr := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: version, ClientMsgID: "m2"}); secondErr == nil {
		t.Fatal("a second confirm saved again")
	}
	closed, err := db.Session(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if closed.State != domain.SessionSaved || closed.EntryID != entry.ID {
		t.Errorf("session = %+v", closed)
	}
	if _, err := db.Entry(ctx, entry.ID); err != nil {
		t.Fatalf("the saved entry is not readable: %v", err)
	}
}

// The guard runs before anything is written: no rating, no body, or a body that is not hers is refused, and the
// draft is untouched.
func TestConfirmRefusesWhatTheGuardRefuses(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	draft, err := e.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if _, _, _, unratedErr := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: draft.Version}); unratedErr == nil {
		t.Fatal("a draft with no rating was saved")
	} else {
		var guard *domain.GuardError
		if !errors.As(unratedErr, &guard) || guard.Code != domain.CodeRatingRequired {
			t.Fatalf("error = %v, want rating_required", unratedErr)
		}
	}

	// A rating is enough for a finish: the body is optional (decided 2026-11-22), because a rated work with
	// nothing written about it is a real entry, and an imported library is made of them.
	if _, editErr := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{"rating": 12})}); editErr != nil {
		t.Fatalf("EditDraft: %v", editErr)
	}
	saved, _, _, err := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1})
	if err != nil {
		t.Fatalf("a rated finish with no body was refused: %v", err)
	}
	if strings.TrimSpace(saved.Body) != "" {
		t.Errorf("body = %q, want empty", saved.Body)
	}
}

// An extracted body has to be found in her messages. The engine passes them to the guard, which does the proving.
func TestConfirmProvesAnExtractedBody(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	source := "I loved the lantern keeper, it stayed with me for days."
	entry, err := db.Entry(ctx, "e-"+sess.ID)
	if err != nil {
		t.Fatalf("Entry: %v", err)
	}
	entry.Rating = 16
	entry.Body = "it stayed with me for days"
	entry.BodyOrigin = domain.BodyExtracted
	spans := []domain.Span{{Start: strings.Index(source, "it stayed"), End: strings.Index(source, "days") + len("days"), Text: entry.Body}}
	entry.BodySpans = spans
	if err := db.CreateDraft(ctx, entry); err == nil {
		t.Fatal("the draft helper already created this entry")
	}
	// The draft exists; write the fields through the store's own draft update, then confirm with her words.
	if _, _, _, err := e.store.UpdateDraft(ctx, store.UpdateDraft{
		SessionID: sess.ID, BaseVersion: 0, EntryID: entry.ID,
		Mutate: func(e *domain.Entry) {
			e.Rating = 16
			e.Body = entry.Body
			e.BodyOrigin = domain.BodyExtracted
			e.BodySpans = spans
		},
	}); err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}
	if _, _, _, err := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1, SourceText: "something else entirely"}); err == nil {
		t.Fatal("a body that is not in her words was saved")
	}
	if _, _, _, err := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1, SourceText: source}); err != nil {
		t.Fatalf("Confirm with the real words: %v", err)
	}
}

// A rating she types into an empty card fills the stars. It never overwrites a rating she already set: a "3/5" in
// a review body can be about a season, a chapter or something else entirely.
func TestATypedBodyFillsTheStars(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	draft, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{
		"body": "I read it over 2-3 days, an easy 3/5",
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if draft.Entry.Rating != 12 {
		t.Errorf("rating = %d, want 12 quarters from the typed 3/5", draft.Entry.Rating)
	}
	kept, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: draft.Version, Set: patch(map[string]any{
		"body": "Actually, on a second look, 4/5",
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if kept.Entry.Rating != 12 {
		t.Errorf("rating = %d, want the stored 12 kept when the body changes", kept.Entry.Rating)
	}
	without, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: kept.Version, Set: patch(map[string]any{
		"body": "No number in this one.",
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if without.Entry.Rating != 12 {
		t.Errorf("rating = %d, want the existing 12 when the body states none", without.Entry.Rating)
	}
}

// A body edit cannot overwrite a rating, and the result cannot depend on which field the patch map visits first.
func TestAnExplicitRatingWinsOverTheBody(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	version := 0
	for i := 0; i < 50; i++ {
		draft, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: version, Set: patch(map[string]any{
			"rating": 20,
			"body":   "Season 3/5 was weak but I loved it",
		})})
		if err != nil {
			t.Fatalf("EditDraft: %v", err)
		}
		if draft.Entry.Rating != 20 {
			t.Fatalf("rating = %d on run %d, want the explicit 20", draft.Entry.Rating, i)
		}
		version = draft.Version
	}
}

// --- discard and limits ---------------------------------------------------------------------------------

func TestDiscardClosesAndMarksTheDraftDeleted(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	if err := e.Discard(ctx, sess.ID, "m-discard"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	closed, err := db.Session(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if closed.State != domain.SessionDiscarded {
		t.Errorf("state = %q", closed.State)
	}
	// The row stays, because nothing is ever hard-deleted, but it is marked deleted so no list shows it.
	draft, err := db.Entry(ctx, "e-"+sess.ID)
	if err != nil {
		t.Fatalf("the discarded draft is gone: %v", err)
	}
	if !draft.Deleted {
		t.Errorf("the discarded draft was not marked deleted: %+v", draft)
	}
	if err := e.Discard(ctx, sess.ID, "m-discard-2"); !errors.Is(err, ErrClosed) {
		t.Errorf("second discard = %v, want ErrClosed", err)
	}
}

// DeleteSession is the list's delete: an active draft closes and disappears, a saved session is refused, and a
// discarded one is already gone, so a retried tap is not an error.
func TestDeleteSession(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	if err := e.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	closed, err := db.Session(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if closed.State != domain.SessionDiscarded {
		t.Errorf("state = %q, want discarded", closed.State)
	}
	draft, err := db.Entry(ctx, "e-"+sess.ID)
	if err != nil {
		t.Fatalf("Entry: %v", err)
	}
	if !draft.Deleted {
		t.Errorf("the deleted draft was not marked deleted: %+v", draft)
	}
	if deleteErr := e.DeleteSession(ctx, sess.ID); deleteErr != nil {
		t.Errorf("a repeated delete = %v, want nil", deleteErr)
	}

	saved := draftFor(t, e, db, "w1")
	set := map[string]json.RawMessage{
		"rating": json.RawMessage("16"),
		"body":   json.RawMessage(`"A quiet book about light and memory."`),
	}
	edited, err := e.EditDraft(ctx, saved.ID, Edit{BaseVersion: 0, Set: set})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if _, _, _, err := e.Confirm(ctx, saved.ID, ConfirmRequest{BaseVersion: edited.Version}); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := e.DeleteSession(ctx, saved.ID); !errors.Is(err, ErrClosed) {
		t.Errorf("deleting a saved session = %v, want ErrClosed", err)
	}
}

func TestMessageLimits(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()

	if _, err := e.AppendUserMessage(ctx, sess.ID, strings.Repeat("a", MaxMessageLength+1), "m-long"); err == nil {
		t.Fatal("an oversized message was stored")
	} else {
		var refusal *Refusal
		if !errors.As(err, &refusal) || refusal.Code != CodeMessageLong {
			t.Fatalf("error = %v, want message_too_long", err)
		}
	}
	if _, err := e.AppendUserMessage(ctx, sess.ID, "   ", "m-empty"); err == nil {
		t.Fatal("an empty message was stored")
	}

	event, err := e.AppendUserMessage(ctx, sess.ID, "I finished it last night.", "m1")
	if err != nil {
		t.Fatalf("AppendUserMessage: %v", err)
	}
	if event.Kind != store.EventUserMessage {
		t.Errorf("event = %+v", event)
	}
	// A retry of the same client message is a duplicate, not a second message.
	if _, err := e.AppendUserMessage(ctx, sess.ID, "I finished it last night.", "m1"); !errors.Is(err, store.ErrDuplicateClientMessage) {
		t.Errorf("retry = %v, want the ledger to refuse it", err)
	}
}

// --- accepting a web field ------------------------------------------------------------------------------

// webField attaches one unverified source to the draft's work and returns its id, the shape a web lookup leaves.
func webField(t *testing.T, db *store.Store, workID string) string {
	t.Helper()
	id, err := db.AddSource(context.Background(), workID, domain.Source{
		Provider: "web", ProviderID: "w-1", Trust: domain.TrustUnverified,
		Title: "The Lantern Keeper", Year: 1999,
	})
	if err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	return id
}

func TestAcceptFieldsMakesAWebFactCanonical(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	field := webField(t, db, "w1")

	draft, err := e.AcceptFields(ctx, sess.ID, 0, []string{"web|w-1"}, "m-accept")
	if err != nil {
		t.Fatalf("AcceptFields: %v", err)
	}
	if draft.Version != 1 {
		t.Errorf("version = %d, want 1", draft.Version)
	}
	sources, err := db.Sources(ctx, "w1")
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	accepted := false
	for _, source := range sources {
		if source.Provider == "web" && source.Trust == domain.TrustAccepted {
			accepted = true
		}
	}
	if !accepted {
		t.Errorf("sources = %+v, want the web field accepted", sources)
	}
	if field == "" {
		t.Error("the fixture did not store a source")
	}

	// The snapshot event is there, and so is the ledger row.
	events, err := db.EventsSince(ctx, sess.ID, 0)
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	if len(events) != 1 || events[0].Kind != store.EventDraftSnapshot {
		t.Fatalf("events = %+v", events)
	}
	if msg, seen, err := e.Seen(ctx, sess.ID, "m-accept"); err != nil || !seen || msg.Seq != events[0].Seq {
		t.Errorf("ledger = %+v, seen=%v, err=%v", msg, seen, err)
	}
}

func TestAcceptFieldsRefusesTheSecondTap(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	webField(t, db, "w1")
	if _, err := e.AcceptFields(ctx, sess.ID, 0, []string{"web|w-1"}, "m1"); err != nil {
		t.Fatalf("first accept: %v", err)
	}
	_, err := e.AcceptFields(ctx, sess.ID, 1, []string{"web|w-1"}, "m2")
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != CodeAlreadyAccepted {
		t.Fatalf("second accept = %v, want already_accepted", err)
	}

	// A stale version and a field that is not on this work are refused before anything is touched.
	if _, err := e.AcceptFields(ctx, sess.ID, 0, []string{"web|w-1"}, "m3"); !errors.As(err, &refusal) || refusal.Code != CodeStaleVersion {
		t.Errorf("stale accept = %v, want stale_version", err)
	}
	if _, err := e.AcceptFields(ctx, sess.ID, 1, []string{"tmdb|movie:101"}, "m4"); !errors.As(err, &refusal) || refusal.Code != CodeInvalidValue {
		t.Errorf("foreign field = %v, want invalid_value", err)
	}
	if _, err := e.AcceptFields(ctx, sess.ID, 1, nil, "m5"); !errors.As(err, &refusal) || refusal.Code != CodeInvalidValue {
		t.Errorf("empty accept = %v, want invalid_value", err)
	}
}

// --- putting a left-out passage back ---------------------------------------------------------------------

// extractedDraft writes an extracted draft through the store, which is the state the card offers left-out passages
// from. It returns the session and the two passages her message contains.
func extractedDraft(t *testing.T) (*Engine, domain.Session, string, domain.Span, domain.Span) {
	t.Helper()
	e, db, sess := draftSession(t)
	ctx := context.Background()
	source := "I loved the lantern keeper. It stayed with me for days."
	first := "It stayed with me for days"
	second := "I loved the lantern keeper"
	spans := []domain.Span{{
		Start: strings.Index(source, first), End: strings.Index(source, first) + len(first), Text: first,
	}}
	if _, _, _, err := e.store.UpdateDraft(ctx, store.UpdateDraft{
		SessionID: sess.ID, BaseVersion: 0, EntryID: "e-" + sess.ID,
		Mutate: func(entry *domain.Entry) {
			entry.Rating = 15
			entry.BodyOrigin = domain.BodyExtracted
			entry.BodySpans = spans
			entry.Body = domain.Compose(source, spans)
		},
	}); err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}
	leftOut := domain.Span{
		Start: strings.Index(source, second), End: strings.Index(source, second) + len(second), Text: second,
	}
	if _, err := db.Session(ctx, sess.ID); err != nil {
		t.Fatalf("Session: %v", err)
	}
	return e, sess, source, spans[0], leftOut
}

func TestIncludeLeftOutPutsHerPassageBack(t *testing.T) {
	e, sess, source, _, leftOut := extractedDraft(t)
	draft, err := e.IncludeLeftOut(context.Background(), sess.ID, 1, source, leftOut, "m-include")
	if err != nil {
		t.Fatalf("IncludeLeftOut: %v", err)
	}
	if len(draft.Entry.BodySpans) != 2 {
		t.Fatalf("spans = %+v", draft.Entry.BodySpans)
	}
	// In source order, so the body reads the way she wrote it even though the second passage was added first.
	if draft.Entry.BodySpans[0].Start != leftOut.Start {
		t.Errorf("spans = %+v, want the earlier passage first", draft.Entry.BodySpans)
	}
	if draft.Entry.Body != domain.Compose(source, draft.Entry.BodySpans) {
		t.Errorf("body = %q, want the composed spans", draft.Entry.Body)
	}
	if draft.Version != 2 {
		t.Errorf("version = %d, want 2", draft.Version)
	}
}

func TestIncludeLeftOutRefusesWhatIsNotHers(t *testing.T) {
	e, sess, source, _, _ := extractedDraft(t)
	ctx := context.Background()

	// A passage that is not in her message is refused, and the card is untouched.
	foreign := domain.Span{Start: 0, End: 10, Text: "something else"}
	var refusal *Refusal
	if _, err := e.IncludeLeftOut(ctx, sess.ID, 1, source, foreign, "m1"); !errors.As(err, &refusal) || refusal.Code != CodeInvalidValue {
		t.Fatalf("foreign passage = %v, want invalid_value", err)
	}
	// A typed body has nothing left out of it.
	e2, _, sess2 := draftSession(t)
	if _, err := e2.EditDraft(ctx, sess2.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{"body": "my own words"})}); err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if _, err := e2.IncludeLeftOut(ctx, sess2.ID, 1, source, foreign, "m2"); !errors.As(err, &refusal) || refusal.Code != CodeNotExtracted {
		t.Errorf("typed body = %v, want not_extracted", err)
	}
	// A stale version changes nothing.
	if _, err := e.IncludeLeftOut(ctx, sess.ID, 0, source, foreign, "m3"); !errors.As(err, &refusal) {
		t.Errorf("stale include = %v, want a refusal", err)
	}
}

// The offsets of an include come from the client, so a range that overlaps a kept passage would repeat her words
// in the body, and one that cuts a character in half would store broken text.
func TestIncludeLeftOutRefusesOverlapAndSplitCharacters(t *testing.T) {
	e, sess, source, kept, leftOut := extractedDraft(t)
	ctx := context.Background()
	var refusal *Refusal

	overlap := domain.Span{Start: kept.Start, End: kept.End, Text: source[kept.Start:kept.End]}
	if _, err := e.IncludeLeftOut(ctx, sess.ID, 1, source, overlap, "m-overlap"); !errors.As(err, &refusal) || refusal.Code != CodeInvalidValue {
		t.Fatalf("overlapping passage = %v, want invalid_value", err)
	}

	const accented = "café is good" // the e-acute is two bytes
	cut := domain.Span{Start: 4, End: 8, Text: accented[4:8]}
	if _, err := e.IncludeLeftOut(ctx, sess.ID, 1, accented, cut, "m-split"); !errors.As(err, &refusal) || refusal.Code != CodeInvalidValue {
		t.Fatalf("split character = %v, want invalid_value", err)
	}
	// The passage that really was left out is still accepted afterwards.
	if _, err := e.IncludeLeftOut(ctx, sess.ID, 1, source, leftOut, "m-ok"); err != nil {
		t.Fatalf("a real left-out passage was refused: %v", err)
	}
}

// A card built before her answers arrive must not be confirmed while a question is still open: the answer she gave
// would be left in the log and the entry saved without it (issue #46). She answers or skips first, then saves.
func TestConfirmRefusedWhileAQuestionIsOpen(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	if _, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{
		"rating": 18, "body": "A quiet book about light and memory.",
	})}); err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if _, err := e.Ask(ctx, sess.ID, "describe", map[string]any{
		"categories": []any{map[string]any{"id": "feel", "label": "Feel", "tags": []any{}}},
	}); err != nil {
		t.Fatalf("Ask: %v", err)
	}
	_, _, _, err := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1})
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != CodeAnswerPending {
		t.Fatalf("Confirm = %v, want a %s refusal", err, CodeAnswerPending)
	}
	entry, err := e.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if entry.Entry.Status != domain.StatusDraft {
		t.Errorf("status = %q, want the card left as a draft", entry.Entry.Status)
	}
}

// Answering is not the same as the answer being on the card. The agent applies her answers when it writes the card, so
// a confirm in that gap would save the card built before she tapped. The card has to wait for the write, not the tap.
func TestConfirmWaitsForHerAnswerToReachTheCard(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	if _, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: 0, Set: patch(map[string]any{
		"rating": 18, "body": "A quiet book about light and memory.",
	})}); err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	question, err := e.Ask(ctx, sess.ID, "describe", map[string]any{
		"categories": []any{map[string]any{"id": "feel", "label": "Feel", "tags": []any{}}},
	})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, answerErr := e.Answer(ctx, sess.ID, question.ID,
		json.RawMessage(`{"selected":{"feel":["moving"]},"skip_all":false}`), "a1"); answerErr != nil {
		t.Fatalf("Answer: %v", answerErr)
	}
	// She has answered, but the card has not been written since: saving now would drop her pick.
	if _, _, _, pendingErr := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1}); !isRefusal(pendingErr, CodeAnswerPending) {
		t.Fatalf("Confirm = %v, want a %s refusal", pendingErr, CodeAnswerPending)
	}
	// The agent writes the answered card, which is where her answers land.
	draft, err := e.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if addErr := db.AddAnswers(ctx, draft.Entry.ID, []domain.Answer{
		{QuestionID: "feel", Category: "feel", Type: domain.AnswerTags, Values: []string{"moving"}},
	}); addErr != nil {
		t.Fatalf("AddAnswers: %v", addErr)
	}
	entry, _, _, confirmErr := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: 1})
	if confirmErr != nil {
		t.Fatalf("Confirm after the card was written: %v", confirmErr)
	}
	answers, err := db.Answers(ctx, entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 1 || answers[0].QuestionID != "feel" {
		t.Errorf("answers = %+v, want her pick on the saved entry", answers)
	}
}

// isRefusal reports whether err is a refusal with the given code.
func isRefusal(err error, code string) bool {
	var refusal *Refusal
	return errors.As(err, &refusal) && refusal.Code == code
}

// The event is what tells the client her answer is still on its way, so the flag has to be on it: a real answer sets
// it, a skip does not (issue #46). The server cannot see AddAnswers from outside, so this event is the notice.
func TestResolutionSaysWhetherAnAnswerIsPending(t *testing.T) {
	e, _, sess := draftSession(t)
	ctx := context.Background()
	answer := func(value string) map[string]any {
		t.Helper()
		question, err := e.Ask(ctx, sess.ID, "describe", map[string]any{
			"categories": []any{map[string]any{"id": "feel", "label": "Feel", "tags": []any{}}},
		})
		if err != nil {
			t.Fatalf("Ask: %v", err)
		}
		before, err := e.HeadSequence(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, answerErr := e.Answer(ctx, sess.ID, question.ID, json.RawMessage(value), "a-"+question.ID); answerErr != nil {
			t.Fatalf("Answer: %v", answerErr)
		}
		events, err := e.EventsSince(ctx, sess.ID, before)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != "interaction_resolved" {
				continue
			}
			var payload map[string]any
			if unmarshalErr := json.Unmarshal(event.Payload, &payload); unmarshalErr != nil {
				t.Fatalf("payload: %v", unmarshalErr)
			}
			return payload
		}
		t.Fatal("no interaction_resolved event")
		return nil
	}

	picked := answer(`{"selected":{"feel":["moving"]},"skip_all":false}`)
	if picked["answers_pending"] != true {
		t.Errorf("payload = %+v, want answers_pending on a real answer", picked)
	}
	skipped := answer(`{"selected":{},"skip_all":true}`)
	if _, present := skipped["answers_pending"]; present {
		t.Errorf("payload = %+v, want no answers_pending on a skip", skipped)
	}
}

// Editing the chips is checked against the Describe card she was shown, and the old answers are superseded.
func TestReplaceTagAnswersChecksTheOfferedCard(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	payload := map[string]any{"categories": []any{map[string]any{
		"id": "feel", "label": "Feel", "tags": []any{
			map[string]any{"value": "moving", "label": "moving"},
			map[string]any{"value": "cozy", "label": "cozy"},
		},
	}}}
	question, err := e.Ask(ctx, sess.ID, "describe", payload)
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, answerErr := e.Answer(ctx, sess.ID, question.ID, map[string]any{
		"selected": map[string][]string{"feel": {"moving"}},
	}, "c1"); answerErr != nil {
		t.Fatalf("Answer: %v", answerErr)
	}
	if replaceErr := e.ReplaceTagAnswers(ctx, sess.ID, map[string][]string{"feel": {"cozy"}}); replaceErr != nil {
		t.Fatalf("ReplaceTagAnswers: %v", replaceErr)
	}
	card, err := e.Card(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	var got []string
	for _, answer := range card.Answers {
		if answer.Category == "feel" {
			got = answer.Values
		}
	}
	if len(got) != 1 || got[0] != "cozy" {
		t.Fatalf("feel answers = %v, want the edited cozy", got)
	}
	// Clearing every chip leaves an empty answer row, so the old chips cannot come back through AddAnswers from a
	// turn that read the describe answer before the edit.
	if clearErr := e.ReplaceTagAnswers(ctx, sess.ID, map[string][]string{}); clearErr != nil {
		t.Fatalf("ReplaceTagAnswers(clear): %v", clearErr)
	}
	card, err = e.Card(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	for _, answer := range card.Answers {
		if answer.Category == "feel" && len(answer.Values) > 0 {
			t.Fatalf("answers after clearing = %+v, want no chips", card.Answers)
		}
	}
	if addErr := db.AddAnswers(ctx, card.Draft.Entry.ID, []domain.Answer{{
		EntryID: card.Draft.Entry.ID, QuestionID: "feel", Category: "feel",
		Type: domain.AnswerTags, Values: []string{"moving"},
	}}); addErr != nil {
		t.Fatalf("AddAnswers: %v", addErr)
	}
	card, err = e.Card(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	for _, answer := range card.Answers {
		if answer.Category == "feel" && len(answer.Values) > 0 {
			t.Fatalf("the cleared chips came back: %+v", card.Answers)
		}
	}
	if err := e.ReplaceTagAnswers(ctx, sess.ID, map[string][]string{"feel": {"not a chip"}}); err == nil {
		t.Error("a chip the card never offered was accepted")
	}
	if err := e.ReplaceTagAnswers(ctx, sess.ID, map[string][]string{"ghost": {"moving"}}); err == nil {
		t.Error("a category the card never offered was accepted")
	}
}

// AnswersWaiting is what the server asks before it applies a tap whose turn is gone. It has to say yes only where an
// answer could land: an active card with her answer still off it, and no on a skip, on a general session with no card,
// and on a closed one, where writing an answer would be a write to a saved entry (issue #65).
func TestAnswersWaitingOnlyWhereAnAnswerCouldLand(t *testing.T) {
	e, db, sess := draftSession(t)
	ctx := context.Background()
	question, err := e.Ask(ctx, sess.ID, "describe", map[string]any{
		"categories": []any{map[string]any{"id": "feel", "label": "Feel", "tags": []any{}}},
	})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if _, answerErr := e.Answer(ctx, sess.ID, question.ID,
		json.RawMessage(`{"selected":{"feel":["moving"]},"skip_all":false}`), "a1"); answerErr != nil {
		t.Fatalf("Answer: %v", answerErr)
	}
	waiting, err := e.AnswersWaiting(ctx, sess.ID)
	if err != nil || !waiting {
		t.Fatalf("AnswersWaiting = %v, %v; want her unapplied tap", waiting, err)
	}

	// Once the answer is on the card nothing is waiting, and applying it again is not a second write.
	draft, err := e.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if addErr := db.AddAnswers(ctx, draft.Entry.ID, []domain.Answer{
		{QuestionID: "feel", Category: "feel", Type: domain.AnswerTags, Values: []string{"moving"}},
	}); addErr != nil {
		t.Fatalf("AddAnswers: %v", addErr)
	}
	if waiting, err = e.AnswersWaiting(ctx, sess.ID); err != nil || waiting {
		t.Fatalf("AnswersWaiting after the card was written = %v, %v", waiting, err)
	}

	// A closed session has no card to apply an answer to.
	edited, err := e.EditDraft(ctx, sess.ID, Edit{BaseVersion: draft.Version, Set: patch(map[string]any{
		"rating": 18, "body": "A quiet book about light and memory.",
	})})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	if _, _, _, confirmErr := e.Confirm(ctx, sess.ID, ConfirmRequest{BaseVersion: edited.Version}); confirmErr != nil {
		t.Fatalf("Confirm: %v", confirmErr)
	}
	if waiting, err = e.AnswersWaiting(ctx, sess.ID); err != nil || waiting {
		t.Errorf("AnswersWaiting on a saved session = %v, %v; want nothing to apply", waiting, err)
	}

	// Neither does a session whose work has not been picked.
	general, err := e.CreateGeneral(ctx, "what should i read next")
	if err != nil {
		t.Fatalf("CreateGeneral: %v", err)
	}
	if waiting, err = e.AnswersWaiting(ctx, general.ID); err != nil || waiting {
		t.Errorf("AnswersWaiting on a session with no card = %v, %v", waiting, err)
	}
}

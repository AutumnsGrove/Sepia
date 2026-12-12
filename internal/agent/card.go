package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/session"
	"github.com/AutumnsGrove/sepia/internal/store"
)

// The card is a shared surface. The model builds it, and she is looking at it at the same time: accepting a field,
// tapping a chip, setting the stars, fixing the date. Every write used to name the version the turn read at its start,
// so her first tap refused every write after it with stale_version and the turn could only repeat the same doomed call
// until the step cap ended it (issue #64). A write now names the card as it is, and a field she has set is hers.

// hersError is a write the card refused because her tap had already set that field. It is not a failure of the card: it
// is her number, her words, her date, and the newer of the two wins.
type hersError struct {
	// Fields are the patch names her tap moved.
	Fields []string
}

func (e *hersError) Error() string {
	return "agent: the card moved under the turn: " + strings.Join(e.Fields, ", ")
}

// fieldWords names a card field the way the model is told about it, so a refusal reads as a sentence rather than as a
// column name.
func fieldWords(field string) string {
	switch field {
	case "rating":
		return "the rating"
	case "body":
		return "her words"
	case "verdict":
		return "the verdict"
	case "completion":
		return "the shelf"
	case "progress":
		return "how far she got"
	case "format":
		return "the format"
	case "finished_on":
		return "the date"
	case "favourite":
		return "the favourite mark"
	default:
		return field
	}
}

// cardFields is the writable card, for asking which fields her taps moved under the turn. The values are comparable so
// two readings of the same card can be diffed.
func cardFields(e domain.Entry) map[string]any {
	return map[string]any{
		"rating":      e.Rating,
		"body":        e.Body,
		"verdict":     e.Verdict,
		"completion":  string(e.CompletionState()),
		"progress":    e.Progress,
		"format":      e.Format,
		"finished_on": e.FinishedOn,
		"favourite":   e.Favourite,
	}
}

// movedFields lists the card fields whose value differs between two readings of it. It keeps patch names, so a caller
// can ask whether a particular field moved; the sentence about them is wordsOf's job.
func movedFields(before, now domain.Entry, names []string) []string {
	was, is := cardFields(before), cardFields(now)
	var moved []string
	for _, name := range names {
		if was[name] != is[name] {
			moved = append(moved, name)
		}
	}
	return moved
}

// staleVersion reports whether a write was refused because the card had moved. Both the refusal the engine returns and
// the store's own error count: which one arrives depends on how far the write got.
func staleVersion(err error) bool {
	var refusal *session.Refusal
	if errors.As(err, &refusal) && refusal.Code == session.CodeStaleVersion {
		return true
	}
	return errors.Is(err, store.ErrStaleVersion)
}

// writeCard applies a card write against the card as it is now, not as the turn read it at its start.
//
// fields is the patch it is about to write. If any of them has moved since the turn last read the card, her tap got
// there first and the write is refused with hersError rather than overwriting what she set. A refusal from the store is
// retried once against a fresh read, because her tap can also land between the read and the write.
func (s *RunState) writeCard(ctx context.Context, fields []string, apply func(base int) (session.Draft, error),
) (session.Draft, error) {
	fresh, err := s.Agent.session.Draft(ctx, s.SessionID)
	if err != nil {
		return session.Draft{}, err
	}
	if s.Draft != nil {
		if moved := movedFields(s.Draft.Entry, fresh.Entry, fields); len(moved) > 0 {
			s.Draft = &fresh
			return session.Draft{}, &hersError{Fields: moved}
		}
	}
	s.Draft = &fresh
	draft, err := apply(fresh.Version)
	if err == nil {
		s.Draft = &draft
		return draft, nil
	}
	if !staleVersion(err) {
		return session.Draft{}, err
	}
	// One more look: something moved the card between the read and the write, which is either her tap or another
	// screen's save. The same guard decides, so the retry cannot overwrite a value that arrived in the meantime.
	again, readErr := s.Agent.session.Draft(ctx, s.SessionID)
	if readErr != nil {
		return session.Draft{}, readErr
	}
	if moved := movedFields(fresh.Entry, again.Entry, fields); len(moved) > 0 {
		s.Draft = &again
		return session.Draft{}, &hersError{Fields: moved}
	}
	s.Draft = &again
	draft, err = apply(again.Version)
	if err != nil {
		return session.Draft{}, err
	}
	s.Draft = &draft
	return draft, nil
}

// cardFieldOrder is the card's writable fields in the order the card lists them, so a sentence about two of them reads
// the same way twice.
var cardFieldOrder = []string{"rating", "body", "verdict", "completion", "progress", "format", "finished_on", "favourite"}

// storeAnswers writes her answers onto the card and republishes it, so Save is never waiting for something she already
// tapped. AddAnswers keeps the first answer she gave for a question, so a turn that remembers an answer it already
// stored writes nothing twice. The answers stay in the turn on failure, so the next attempt is the same list.
func (s *RunState) storeAnswers(ctx context.Context) error {
	if len(s.Answers) == 0 {
		return nil
	}
	if s.Draft == nil || s.Draft.Entry.ID == "" {
		return nil
	}
	for i := range s.Answers {
		s.Answers[i].EntryID = s.Draft.Entry.ID
	}
	if err := s.Agent.store.AddAnswers(ctx, s.Draft.Entry.ID, s.Answers); err != nil {
		return err
	}
	s.Answers = nil
	// The client keeps Save off until a card written after her answer arrives, and the answer rows are that answer.
	if err := s.Agent.session.PublishAnswers(ctx, s.SessionID); err != nil {
		s.Agent.log.Warn("answers stored but the card was not re-published", "session", s.SessionID, "err", err.Error())
	}
	return nil
}

// ApplyAnswers carries the answers she has already given onto the card, with no model and no turn: the same mapping
// a live turn uses, so a label she tapped becomes the option's stable value and a question the bank no longer offers
// keeps what it was given. A tap normally reaches the card while the turn that asked is still waiting on it; when
// there is no such turn (it ended, the service restarted while it was parked, or she came back to the draft days
// later) nothing is left to write it and Save waits on an answer that is never coming (issue #65). The server calls
// this when a tap finds nobody waiting, and when a session is opened with one still pending. Nothing waiting is a
// no-op, so it is safe to call on every connection.
func (a *Agent) ApplyAnswers(ctx context.Context, sessionID string) error {
	waiting, err := a.session.AnswersWaiting(ctx, sessionID)
	if err != nil || !waiting {
		return err
	}
	draft, err := a.session.Draft(ctx, sessionID)
	if errors.Is(err, session.ErrNoDraft) {
		return nil
	}
	if err != nil {
		return err
	}
	state := &RunState{Agent: a, SessionID: sessionID, Draft: &draft}
	state.rememberAnswers(ctx)
	return state.storeAnswers(ctx)
}

// flushAnswers writes what she tapped onto the card as the turn ends, whatever the turn managed to do. An answer that
// outlives the turn that asked leaves Save off with no way back (issue #65), so this runs on every ending, including a
// failure and a step cap. The turn's context may already be cancelled, and her words are not the turn's to lose.
func (a *Agent) flushAnswers(ctx context.Context, state *RunState) {
	if len(state.Answers) == 0 {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := state.storeAnswers(writeCtx); err != nil {
		a.log.Error("her answers could not be stored at the end of the turn",
			"session", state.SessionID, "err", err.Error())
	}
}

// refresh adopts the card as it is now and reports the fields her taps moved, so a decision the turn makes about the
// card (which field is missing, what the shelf is) is made about the card she is looking at rather than the one the
// turn read at its start. The caller decides what to do with a field that is hers; adopting without that would let the
// next write overwrite it unnoticed.
func (s *RunState) refresh(ctx context.Context) ([]string, error) {
	draft, err := s.Agent.session.Draft(ctx, s.SessionID)
	if err != nil {
		return nil, err
	}
	var moved []string
	if s.Draft != nil {
		moved = movedFields(s.Draft.Entry, draft.Entry, cardFieldOrder)
	}
	s.Draft = &draft
	return moved, nil
}

// patchCard is writeCard for the ordinary field patch, which is what most of the tools write.
func (s *RunState) patchCard(ctx context.Context, set map[string]json.RawMessage) (session.Draft, error) {
	return s.writeCard(ctx, patchNames(set), func(base int) (session.Draft, error) {
		return s.Agent.session.EditDraft(ctx, s.SessionID, session.Edit{BaseVersion: base, Set: set})
	})
}

// patchNames lists a patch's fields in card order.
func patchNames(set map[string]json.RawMessage) []string {
	names := make([]string, 0, len(set))
	for _, field := range cardFieldOrder {
		if _, ok := set[field]; ok {
			names = append(names, field)
		}
	}
	return names
}

// wordsOf names a patch's fields for a sentence: names in, "the rating and the date" out.
func wordsOf(names []string) []string {
	words := make([]string, 0, len(names))
	for _, name := range names {
		words = append(words, fieldWords(name))
	}
	return words
}

// cardProblem turns a refused card write into the sentence the model reads: what she did, or what failed, and what to do
// instead. No code travels with it (issues #64, #67).
func cardProblem(err error, what string) string {
	var hers *hersError
	if errors.As(err, &hers) {
		return "She changed " + fieldList(wordsOf(hers.Fields)) + " on the card herself while you were working, " +
			"so I left hers as it is. Do not change it again; tell her what is left."
	}
	if staleVersion(err) {
		return "The card moved while you were writing, so I did not change " + what +
			". Read the card again and tell her what is left."
	}
	return "I could not change " + what + " on the card: " + plainError(err) + "."
}

// fieldList names fields as one phrase: "the shelf and how far she got".
func fieldList(fields []string) string {
	if len(fields) == 0 {
		return "the card"
	}
	return strings.Join(fields, " and ")
}

// hers reports whether a refusal was her tap on one of these fields.
func hers(err error, fields ...string) bool {
	var moved *hersError
	if !errors.As(err, &moved) {
		return false
	}
	worth := make(map[string]bool, len(fields))
	for _, field := range fields {
		worth[field] = true
	}
	for _, movedField := range moved.Fields {
		if !worth[movedField] {
			return false
		}
	}
	return true
}

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/AutumnsGrove/sepia/internal/decisions"
	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/session"
	"github.com/AutumnsGrove/sepia/internal/store"
)

// preread runs the decisions call before the model sees the message. It never blocks a turn: an unconfigured,
// failing or slow backend becomes one notice and the deterministic parse still runs
// (docs/BUILD.md invariant 13, docs/TESTING.md 5).
func (a *Agent) preread(ctx context.Context, state *RunState) error {
	if a.decisions == nil {
		return a.notice(ctx, state.SessionID, "info", "preread_off",
			"The reading step is not set up. That only changes the hints, not your review.")
	}
	on, settingErr := a.session.PrereadOn(ctx)
	if settingErr != nil {
		return a.notice(ctx, state.SessionID, "warn", "preread_unavailable",
			"I could not read this message first. That only changes the hints, not your review.")
	}
	state.Reading = on
	if !on {
		// Her switch, her choice: no call, and no notice about it either. A line on every turn would be nagging.
		return nil
	}

	reading := decisions.Reading{Message: state.Text}
	bias := decisions.Session{Active: true, Intent: "log_review"}
	if draft, err := a.session.Draft(ctx, state.SessionID); err == nil {
		bias.Medium = ""
		if work, workErr := a.store.Work(ctx, draft.Entry.WorkID); workErr == nil {
			reading.WorkTitle = work.Title
			bias.Medium = work.Medium
			// The work on the card is canonical: a cue in a later message must not turn a film into a book.
			state.Medium = work.Medium
		}
	} else if !errors.Is(err, session.ErrNoDraft) {
		return err
	}

	// A reply to a card is read with the card in view. Without this the pre-read sees "I read it" with no context
	// and cannot tell it from a new review. The question is data, like the message itself.
	if open, openErr := a.session.OpenQuestions(ctx, state.SessionID); openErr == nil && len(open) > 0 {
		reading.PendingQuestion = pendingQuestionText(open[0])
		bias.Intent = "answer_pending"
	}

	start := a.now()
	result, err := a.decisions.Run(ctx, reading, bias)
	latency := int(a.now().Sub(start).Milliseconds())
	if err != nil {
		code := "preread_unavailable"
		if errors.Is(err, decisions.ErrNotConfigured) {
			code = "preread_off"
		}
		return a.notice(ctx, state.SessionID, "warn", code,
			"I could not read this message first. That only changes the hints, not your review.")
	}

	state.PreRead = result.Outcome
	if state.Medium == "" {
		state.Medium = result.Outcome.Medium
	}
	wire := wireOdds(result.Odds)
	if _, appendErr := a.session.Append(ctx, state.SessionID, store.EventPreread, map[string]any{
		"odds": wire, "fired": result.Outcome.Fired, "cost_usd": result.Usage.CostUSD,
	}); appendErr != nil {
		return appendErr
	}

	odds, err := json.Marshal(wire)
	if err != nil {
		return fmt.Errorf("agent: encode odds: %w", err)
	}
	// A ledger write is a receipt, not a gate: if it fails, the review still goes on and the failure is logged.
	if ledgerErr := a.store.RecordDecisionCall(ctx, domain.DecisionCall{
		SessionID: state.SessionID, MessageIndex: state.MessageIndex, Backend: "openrouter", Model: result.Model,
		Odds: odds, Fired: result.Outcome.Fired, CostUSD: result.Usage.CostUSD,
		CostSource: result.Usage.CostSource, AllowanceUSD: result.Usage.AllowanceUSD, LatencyMS: latency,
	}); ledgerErr != nil {
		a.log.Error("decision ledger write failed", "session", state.SessionID, "err", ledgerErr.Error())
	}
	return nil
}

// pendingQuestionText is the question the session is waiting on, in plain words, so the pre-read can tell a reply
// from a new review. The payload is data; only the prompt and the kind are read.
func pendingQuestionText(q domain.Interaction) string {
	switch q.Kind {
	case "choose_medium":
		return "Which kind of work is it? The book, a film, or something else."
	case "choose_candidate":
		return "Which one of the candidates is the work?"
	case "describe":
		return "Which words describe it? The person is picking chips."
	case "question_form":
		var payload struct {
			Questions []struct {
				Prompt string `json:"prompt"`
			} `json:"questions"`
		}
		if err := json.Unmarshal(q.Payload, &payload); err == nil {
			prompts := make([]string, 0, len(payload.Questions))
			for _, item := range payload.Questions {
				if item.Prompt != "" {
					prompts = append(prompts, item.Prompt)
				}
			}
			if len(prompts) > 0 {
				return "The app asked: " + strings.Join(prompts, " ")
			}
		}
		return "A short question about the work."
	case "fill_gap":
		var payload struct {
			Prompt string `json:"prompt"`
		}
		if err := json.Unmarshal(q.Payload, &payload); err == nil && payload.Prompt != "" {
			return payload.Prompt
		}
		return "One detail is missing."
	case "revisit_choice":
		return "A new entry on this work, or editing the old one?"
	case "same_work_choice":
		return "Is this the same work already in the library?"
	case "lookup_failed":
		return "The metadata service did not answer. Retry, ask Polaris, or log it without details?"
	default:
		return "The app asked a question and is waiting for the answer."
	}
}

// wireOdds is the probability vector the protocol's preread event carries: one map per check, option to odds.
func wireOdds(in map[string]decisions.Odds) map[string]map[string]float64 {
	out := make(map[string]map[string]float64, len(in))
	for check, odds := range in {
		options := make(map[string]float64, len(odds.Probabilities))
		for option, p := range odds.Probabilities {
			options[option] = p
		}
		out[check] = options
	}
	return out
}

// applyParsed fills the card's empty fields from this message. A later message that says "4.5" or "last night"
// updates the card it belongs to, rather than being read and dropped.
func (a *Agent) applyParsed(ctx context.Context, state *RunState) error {
	if state.Draft == nil {
		return nil
	}
	patch := make(map[string]json.RawMessage, 3)
	if state.Draft.Entry.Rating == 0 {
		if quarters := state.Parsed.RatingQuarters(); quarters != 0 {
			patch["rating"] = mustJSON(quarters)
		}
	}
	if state.Draft.Entry.FinishedOn == "" {
		if date := state.Parsed.DateString(); date != "" {
			patch["finished_on"] = mustJSON(date)
		}
	}
	if state.Draft.Entry.Format == "" {
		if format := state.MediumFormat(); format != "" {
			patch["format"] = mustJSON(format)
		}
	}
	// The shelf is set whenever she names one, not only on a fresh card, because "actually i couldn't get into it"
	// is a later message that changes the answer. A message that names no shelf leaves it alone.
	if state.Parsed.CompletionFound && state.Parsed.Completion != state.Draft.Entry.CompletionState() {
		patch["completion"] = mustJSON(string(state.Parsed.Completion))
	}
	if len(patch) == 0 {
		return nil
	}
	draft, err := a.session.EditDraft(ctx, state.SessionID, session.Edit{
		BaseVersion: state.Draft.Version, Set: patch,
	})
	if err != nil {
		return err
	}
	state.Draft = &draft
	return nil
}

// resolveMedium asks the one question that comes before a lookup: when the pre-read read two real media, she picks
// one rather than the agent guessing (PLAN.md 5, step 4).
func (a *Agent) resolveMedium(ctx context.Context, state *RunState) error {
	if state.Medium != "" || len(state.PreRead.Ambiguous) < 2 {
		return nil
	}
	values := append([]string(nil), state.PreRead.Ambiguous...)
	if a.responder == nil {
		// No one to ask: take the first option the pre-read offered. The model can still change its mind before
		// the lookup.
		state.Medium = values[0]
		return nil
	}
	options := make([]map[string]string, 0, len(values))
	for _, medium := range values {
		options = append(options, map[string]string{"value": medium, "label": mediumLabel(medium)})
	}
	resolution, err := state.ask(ctx, "choose_medium", map[string]any{"options": options})
	if err != nil {
		if errors.Is(err, session.ErrTooManyRounds) {
			state.Medium = values[0]
			return nil
		}
		return err
	}
	choice, err := decodeChoice(resolution)
	if err != nil {
		return nil
	}
	for _, option := range values {
		if strings.EqualFold(choice, option) {
			state.Medium = option
			return nil
		}
	}
	return nil
}

// mediumLabel is the plain words the choose_medium card shows.
func mediumLabel(medium string) string {
	switch medium {
	case "book":
		return "The book"
	case "film":
		return "A film"
	case "tv":
		return "A TV series"
	case "game":
		return "A game"
	case "album":
		return "An album"
	case "podcast":
		return "A podcast"
	case "website":
		return "A website"
	case "theatre":
		return "A play"
	default:
		return medium
	}
}

// decodeChoice accepts the two shapes a client answer can take: a bare JSON string, or an object with value or
// choice. Anything else is not an answer, and the caller falls back to the first option.
func decodeChoice(raw json.RawMessage) (string, error) {
	var bare string
	if err := json.Unmarshal(raw, &bare); err == nil && bare != "" {
		return bare, nil
	}
	var object struct {
		Value  string `json:"value"`
		Choice string `json:"choice"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return "", err
	}
	if object.Value != "" {
		return object.Value, nil
	}
	if object.Choice != "" {
		return object.Choice, nil
	}
	return "", errors.New("agent: the answer names no choice")
}

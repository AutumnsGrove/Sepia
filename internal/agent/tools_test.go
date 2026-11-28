package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/AutumnsGrove/nova/tool"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/session"
)

// A draft on a saved work, which is where the rating and suggestion tools start.
func toolRig(t *testing.T) (*rig, *RunState) {
	t.Helper()
	r := newRig(t, rigOptions{})
	ctx := context.Background()
	if err := r.store.SaveWork(ctx, domain.Work{ID: "w1", Medium: "book", Title: "The Lantern Keeper", Verified: true}); err != nil {
		t.Fatalf("SaveWork: %v", err)
	}
	sess, err := r.session.CreateEntry(ctx)
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	draft, err := r.session.StartDraft(ctx, sess.ID, domain.Entry{WorkID: "w1"})
	if err != nil {
		t.Fatalf("StartDraft: %v", err)
	}
	return r, &RunState{
		Agent: r.agent, SessionID: sess.ID, Draft: &draft,
		Text: "I read it over 2-3 days, an easy 3/5", SourceText: "I read it over 2-3 days, an easy 3/5",
	}
}

func TestSetRatingReadsHerQuote(t *testing.T) {
	r, state := toolRig(t)
	ctx := context.Background()
	result, err := setRating(ctx, json.RawMessage(`{"rating_quote":"3/5"}`), &tool.Context{Data: state})
	if err != nil {
		t.Fatalf("setRating: %v", err)
	}
	if result.IsError {
		t.Fatalf("setRating refused: %s", result.Content)
	}
	if state.Draft.Entry.Rating != 12 {
		t.Errorf("rating = %d, want 12 quarters", state.Draft.Entry.Rating)
	}

	// The model cannot invent a quote, and a vague phrase is still a question.
	if refused, _ := setRating(ctx, json.RawMessage(`{"rating_quote":"4/5"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("a quote that is not in her words was accepted")
	}
	state.SourceText = "a four and a bit"
	state.Draft.Entry.Rating = 0
	if refused, _ := setRating(ctx, json.RawMessage(`{"rating_quote":"a four and a bit"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("a vague phrase was turned into a rating")
	}
	state.SourceText = "I gave it 5/5 stars then 2/5 stars"
	if refused, _ := setRating(ctx, json.RawMessage(`{"rating_quote":"5/5 stars then 2/5 stars"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("a quote with two different ratings was accepted")
	}
	_ = r
}

func TestSetMediumIsRoutingAndStopsAtTheCard(t *testing.T) {
	r, state := toolRig(t)
	ctx := context.Background()
	state.Draft = nil
	state.SourceText = "I read it"
	state.Text = "I read it"
	result, err := setMedium(ctx, json.RawMessage(`{"medium":"book","quote":"I read it"}`), &tool.Context{Data: state})
	if err != nil {
		t.Fatalf("setMedium: %v", err)
	}
	if result.IsError || state.Medium != "book" {
		t.Fatalf("setMedium = %s, medium = %q", result.Content, state.Medium)
	}
	if refused, _ := setMedium(ctx, json.RawMessage(`{"medium":"film","quote":"not her words"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("a quote that is not in her words was accepted")
	}
	state.Draft = &session.Draft{Entry: domain.Entry{ID: "e1", WorkID: "w1"}}
	if refused, _ := setMedium(ctx, json.RawMessage(`{"medium":"film"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("the medium was changed after the work was chosen")
	}
	_ = r
}

func TestListChipsReturnsTheClosedVocabulary(t *testing.T) {
	r, state := toolRig(t)
	ctx := context.Background()
	result, err := listChips(ctx, json.RawMessage(`{"medium":"book"}`), &tool.Context{Data: state})
	if err != nil {
		t.Fatalf("listChips: %v", err)
	}
	if result.IsError {
		t.Fatalf("listChips refused: %s", result.Content)
	}
	if !strings.Contains(result.Content, "gripping") || !strings.Contains(result.Content, "plot") {
		t.Errorf("chips did not include the plot vocabulary: %s", result.Content)
	}
	if refused, _ := listChips(ctx, json.RawMessage(`{"medium":"nonsense"}`), &tool.Context{Data: state}); !refused.IsError {
		t.Error("an unknown medium was accepted")
	}
	_ = r
}

// The describe card carries the model's confident picks separately from its guesses, so the client can circle the
// first and dash the second.
func TestAskReviewerCarriesSuggestions(t *testing.T) {
	r, state := toolRig(t)
	ctx := context.Background()
	r.responder.script("describe", map[string]any{"selected": map[string][]string{"feel": {"moving"}}})
	r.responder.script("question_form", map[string]any{"skip_all": true})
	result, err := askReviewer(ctx, json.RawMessage(`{"suggestions":{"feel":["moving"]},"hints":{"plot":["slow-paced"]}}`), &tool.Context{Data: state})
	if err != nil {
		t.Fatalf("askReviewer: %v", err)
	}
	if result.IsError {
		t.Fatalf("askReviewer refused: %s", result.Content)
	}
	var describe domain.Interaction
	for _, seen := range r.responder.seen {
		if seen.Kind == "describe" {
			describe = seen
		}
	}
	if describe.ID == "" {
		t.Fatal("no describe card was offered")
	}
	var payload struct {
		Categories []struct {
			ID          string   `json:"id"`
			Hints       []string `json:"hints"`
			Suggestions []string `json:"suggestions"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(describe.Payload, &payload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	for _, category := range payload.Categories {
		switch category.ID {
		case "feel":
			if len(category.Suggestions) != 1 || category.Suggestions[0] != "moving" {
				t.Errorf("feel suggestions = %v, want moving", category.Suggestions)
			}
		case "plot":
			if len(category.Hints) != 1 || category.Hints[0] != "slow_paced" {
				t.Errorf("plot hints = %v, want slow_paced", category.Hints)
			}
		}
	}
}

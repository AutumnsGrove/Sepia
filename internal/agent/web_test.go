package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/providers"
	"github.com/AutumnsGrove/sepia/internal/world"
)

// The web fallback's tests. The fake Polaris answers with one invented play (world.ScriptSamplePolaris), because a play
// is the kind of work no metadata API knows and the whole point of the fallback.

const playMessage = "saw the lantern keeper at the alhambra last night, 4/5, the second act dragged but the ending landed"

// seenInteractions is the questions the turn asked, for a test that asserts on a payload.
func (r *scriptedResponder) seenInteractions() []domain.Interaction {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.Interaction, len(r.seen))
	copy(out, r.seen)
	return out
}

// Happy: a work no API knows is found, and everything it says waits for her accept tap.
func TestWebLookupPutsProposedFieldsOnTheCard(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre","creator":"Ada Voss","year":1955}`)}},
		{Text: "The archive has it."},
	}})
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft == nil {
		t.Fatal("no card: a web answer must build one")
	}

	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Title != "The Lantern Keeper" || work.Year != 1955 || work.Medium != "theatre" {
		t.Errorf("work = %+v, want the play the web named", work)
	}
	if work.Verified {
		t.Error("the work is marked verified; nothing from the web is verified (docs/BUILD.md invariant 7)")
	}
	if work.PrimaryProvider != providers.ProviderPolaris {
		t.Errorf("primary provider = %q, want %q", work.PrimaryProvider, providers.ProviderPolaris)
	}
	if work.CoverPath == "" {
		t.Error("no cover was stored for a work no API knows, which is where the web's thumbnail earns its place")
	} else if info, statErr := os.Stat(filepath.Join(r.dataDir, work.CoverPath)); statErr != nil || info.Size() == 0 {
		t.Errorf("the cover file is not on disk: %v", statErr)
	}

	sources, err := r.store.Sources(ctx, work.ID)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("work has %d sources, want one web source", len(sources))
	}
	source := sources[0]
	if source.Trust != domain.TrustUnverified {
		t.Errorf("trust = %q, want unverified until she taps", source.Trust)
	}
	if source.PolarisThreadID != "polaris-dev-1" {
		t.Errorf("thread id = %q, want the one Polaris returned", source.PolarisThreadID)
	}
	if len(source.Citations) < 2 {
		t.Errorf("source carries %d citations, want one per cited page", len(source.Citations))
	}
	for _, citation := range source.Citations {
		if !strings.HasPrefix(citation.URL, "http") || citation.Snippet == "" {
			t.Errorf("citation = %+v, want a URL and the page's title", citation)
		}
	}

	// Her tap is what makes it canonical, and the database allows exactly one.
	if _, acceptErr := r.session.AcceptFields(ctx, sess.ID, out.Draft.Version, []string{source.Provider + "|" + source.ProviderID}, "m2"); acceptErr != nil {
		t.Fatalf("AcceptFields: %v", acceptErr)
	}
	accepted, err := r.store.Sources(ctx, work.ID)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if accepted[0].Trust != domain.TrustAccepted {
		t.Errorf("trust after the tap = %q, want accepted", accepted[0].Trust)
	}
	if _, twiceErr := r.session.AcceptFields(ctx, sess.ID, out.Draft.Version+1, []string{source.Provider + "|" + source.ProviderID}, "m3"); twiceErr == nil {
		t.Error("the same field was accepted twice")
	}
}

// Bad: the request carries the title, the creator, the medium and the year, and none of her words.
func TestWebLookupSendsNoReviewText(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre","creator":"Ada Voss"}`)}},
		{Text: "Found it."},
	}})
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	if _, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"}); err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}

	prompts := r.web.Prompts()
	if len(prompts) != 1 {
		t.Fatalf("Polaris got %d prompts, want one", len(prompts))
	}
	prompt := prompts[0]
	for _, must := range []string{"The Lantern Keeper", "Ada Voss", "theatre"} {
		if !strings.Contains(prompt, must) {
			t.Errorf("the prompt does not carry %q", must)
		}
	}
	// The distinctive words of her review must not be in a structured request (docs/BUILD.md invariant 5).
	for _, mustNot := range []string{"alhambra", "dragged", "ending landed", playMessage} {
		if strings.Contains(prompt, mustNot) {
			t.Errorf("the prompt carries %q, which is her review, not metadata", mustNot)
		}
	}
	if ask := r.web.LastAsk(); ask.Source != providers.PolarisSource || !ask.Anonymous || !ask.QuickMode {
		t.Errorf("ask = %+v, want source %q, anonymous and quick", ask, providers.PolarisSource)
	}
}

// Bad: an uncited value never becomes a proposed field, so it cannot reach the card.
func TestWebLookupDropsWhatItCannotCite(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre"}`)}},
		{Text: "Found it."},
	}})
	r.web.SetAnswer(world.PolarisAnswer{
		ThreadID: "polaris-dev-2",
		Answer:   `{"title": "The Lantern Keeper", "year": 1955, "sources": {"title": "https://archive.example.test/lantern"}}`,
	})
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft == nil {
		t.Fatal("no card")
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Year == 1955 {
		t.Error("the year reached the work with no page behind it; an uncited field is dropped")
	}
	if work.Title != "The Lantern Keeper" {
		t.Errorf("title = %q, want the cited one", work.Title)
	}
}

// Sad: the web is unreachable, so she gets the one failed-lookup card, and asking the web is not offered again.
func TestWebLookupFailureOffersLogWithoutDetails(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the second act dragged"]}`)}},
		{Text: "Logged it without details."},
	}})
	r.web.SetFault("/api/ask", world.FaultError)
	r.responder.script("lookup_failed", "log_without_details")

	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}

	seen := r.responder.seenInteractions()
	found := false
	for _, interaction := range seen {
		if interaction.Kind != "lookup_failed" {
			continue
		}
		found = true
		var payload struct {
			CanAskPolaris bool `json:"can_ask_polaris"`
		}
		if decodeErr := json.Unmarshal(interaction.Payload, &payload); decodeErr != nil {
			t.Fatalf("payload is not JSON: %v", decodeErr)
		}
		if payload.CanAskPolaris {
			t.Error("the card offered to ask the web after the web had just failed")
		}
	}
	if !found {
		t.Fatal("no failed-lookup card was asked")
	}
	if out.Draft == nil {
		t.Fatal("no card after logging without details")
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Verified || work.Title != "The Lantern Keeper" {
		t.Errorf("manual work = %+v, want her title and no verification", work)
	}
}

// Sad: Polaris is not set up at all, which is a normal state rather than a failure. The card says so and asking it is
// not offered.
func TestWebLookupWithNoPolarisShowsNoAskButton(t *testing.T) {
	r := newRig(t, rigOptions{webOff: true, script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre"}`)}},
		{Text: "The web is not set up."},
	}})
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	if _, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"}); err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if len(r.web.Prompts()) != 0 {
		t.Error("a call reached Polaris with no Polaris configured")
	}
	seen := r.responder.seenInteractions()
	if len(seen) != 1 {
		t.Fatalf("the turn asked %d questions, want the one failed-lookup card", len(seen))
	}
	interaction := seen[0]
	if interaction.Kind != "lookup_failed" {
		t.Fatalf("kind = %q, want lookup_failed", interaction.Kind)
	}
	var payload struct {
		CanAskPolaris bool   `json:"can_ask_polaris"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal(interaction.Payload, &payload); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
	if payload.CanAskPolaris {
		t.Error("the card offered Ask Polaris on a machine with no Polaris")
	}
	if payload.Reason == "" {
		t.Error("the card gave no reason; off is a state she can read")
	}
}

// The failure card's Ask Polaris runs the web lookup, which is what makes the button a way on rather than a message.
func TestAskPolarisOnTheFailureCardRunsTheWebLookup(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"book"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the second act dragged"]}`)}},
		{Text: "The web had it."},
	}})
	r.ol.SetFault("/search.json", world.FaultError)
	r.responder.script("lookup_failed", "ask_polaris")

	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if len(r.web.Prompts()) != 1 {
		t.Fatalf("Polaris got %d prompts, want the one the tap asked for", len(r.web.Prompts()))
	}
	if out.Draft == nil {
		t.Fatal("no card")
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	sources, err := r.store.Sources(ctx, work.ID)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 1 || sources[0].Provider != providers.ProviderPolaris {
		t.Fatalf("sources = %+v, want the web answer on the card", sources)
	}
	if sources[0].Trust != domain.TrustUnverified {
		t.Errorf("trust = %q, want unverified", sources[0].Trust)
	}
}

// The escape hatch answers a question and writes nothing: no work, no field, no card.
func TestFreeformAskReturnsQuotedText(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "ask_polaris_freeform", `{"prompt":"When did The Lantern Keeper play open?"}`)}},
		{Text: "In 1955, according to the archive."},
	}})
	r.web.SetAnswer(world.PolarisAnswer{
		ThreadID:  "polaris-dev-3",
		Answer:    "It opened in 1955 and ran for nine nights.",
		CostUSD:   0.002,
		Citations: []world.PolarisCitation{{Title: "County archive", URL: "https://archive.example.test/lantern"}},
	})

	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: "when did that play open?", ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft != nil {
		t.Error("a freeform question built a card; it fills no field")
	}
	asks := r.web.Asks()
	if len(asks) != 1 || asks[0].Content != "When did The Lantern Keeper play open?" {
		t.Fatalf("asks = %+v, want her question as the whole prompt", asks)
	}
}

// --- games, which no metadata API serves ------------------------------------------------

const gameMessage = "played the lantern keeper on my switch last night, 4/5, the puzzles were clever but the ending dragged"

// Autumn's decision (2026-12-15): a medium no metadata service covers goes straight to the web when Polaris is set
// up, rather than showing a failure card for an API that was never asked.
func TestGameLookupGoesStraightToTheWeb(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"game"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the puzzles were clever but the ending dragged"]}`)}},
		{Text: "The web had it."},
	}})
	scriptGame(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: gameMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft == nil {
		t.Fatal("no card: a game lookup through the web must build one")
	}
	// No failure card was raised on the way: the medium having no provider is not an outage.
	for _, interaction := range r.responder.seenInteractions() {
		if interaction.Kind == "lookup_failed" {
			t.Fatalf("a game lookup raised the failed-lookup card: %s", interaction.Payload)
		}
	}
	prompts := r.web.Prompts()
	if len(prompts) != 1 {
		t.Fatalf("Polaris got %d prompts, want the one the lookup ran on its own", len(prompts))
	}
	if !strings.Contains(prompts[0], "The Lantern Keeper") || !strings.Contains(strings.ToLower(prompts[0]), "game") {
		t.Errorf("the prompt does not name the work and the medium: %q", prompts[0])
	}
	if strings.Contains(prompts[0], "switch") || strings.Contains(prompts[0], "dragged") {
		t.Errorf("the prompt carries her words: %q", prompts[0])
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Medium != "game" || work.Title != "The Lantern Keeper" {
		t.Errorf("work = %+v, want the web's answer as a game", work)
	}
	if work.Verified {
		t.Error("the work is marked verified; nothing from the web is verified")
	}
	sources, err := r.store.Sources(ctx, work.ID)
	if err != nil || len(sources) != 1 || sources[0].Provider != providers.ProviderPolaris ||
		sources[0].Trust != domain.TrustUnverified {
		t.Errorf("sources = %+v, %v, want one unverified web source", sources, err)
	}
	// The model only called media_lookup: the web lookup ran inside it, not as a second tool call.
	if got := toolNames(t, r, sess.ID); !strings.Contains(strings.Join(got, ","), "media_lookup") ||
		strings.Contains(strings.Join(got, ","), "lookup_web") {
		t.Errorf("tools = %v, want media_lookup alone for the lookup", got)
	}
}

// Sad: no Polaris means no web fallback, so the card says honestly that no metadata service covers this kind of
// work, and does not claim an API failed to answer.
func TestGameLookupWithNoPolarisSaysNoServiceCoversIt(t *testing.T) {
	r := newRig(t, rigOptions{webOff: true, script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"game"}`)}},
		{Text: "No service for that."},
	}})
	scriptGame(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	if _, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: gameMessage, ClientMsgID: "m1"}); err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if len(r.web.Prompts()) != 0 {
		t.Error("a call reached Polaris with no Polaris configured")
	}
	seen := r.responder.seenInteractions()
	if len(seen) != 1 {
		t.Fatalf("the turn asked %d questions, want the one failed-lookup card", len(seen))
	}
	interaction := seen[0]
	if interaction.Kind != "lookup_failed" {
		t.Fatalf("kind = %q, want lookup_failed", interaction.Kind)
	}
	var payload struct {
		CanAskPolaris bool   `json:"can_ask_polaris"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal(interaction.Payload, &payload); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
	if payload.CanAskPolaris {
		t.Error("the card offered Ask Polaris with no Polaris configured")
	}
	if payload.Reason != "No metadata service covers this kind of work yet." {
		t.Errorf("reason = %q, want the honest unsupported sentence", payload.Reason)
	}
}

// When the web is the work's only provider, Retry on the failure card asks the web again rather than the metadata
// API that never served it.
func TestRetryAfterAWebFailureAsksTheWebAgain(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"game"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the puzzles were clever but the ending dragged"]}`)}},
		{Text: "Logged it without details."},
	}})
	scriptGame(r.fake)
	r.web.SetFault("/api/ask", world.FaultError)
	r.responder.script("lookup_failed", "retry")
	r.responder.script("lookup_failed", "log_without_details")

	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: gameMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if asks := len(r.web.Asks()); asks != 2 {
		t.Errorf("Polaris was asked %d times, want the first ask and the retry", asks)
	}
	if out.Draft == nil {
		t.Fatal("no card after logging without details")
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Verified || work.Title != "The Lantern Keeper" {
		t.Errorf("manual work = %+v, want her title and no verification", work)
	}
}

// Off is a stable state: Retry on the card that says Polaris is not set up must not ask the card again.
func TestRetryWithNoPolarisDoesNotOpenACardAgain(t *testing.T) {
	r := newRig(t, rigOptions{webOff: true, script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "lookup_web", `{"title":"The Lantern Keeper","medium":"theatre"}`)}},
		{Text: "The web is not set up."},
	}})
	r.responder.script("lookup_failed", "retry")
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	if _, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: playMessage, ClientMsgID: "m1"}); err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if len(r.web.Prompts()) != 0 {
		t.Error("a call reached Polaris with no Polaris configured")
	}
	if seen := r.responder.seenInteractions(); len(seen) != 1 {
		t.Fatalf("the turn asked %d questions, want the one failed-lookup card and no repeat", len(seen))
	}
}

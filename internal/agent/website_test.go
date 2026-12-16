package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/providers"
	"github.com/AutumnsGrove/sepia/internal/world"
)

// scriptWebsite is a confident website pre-read: log, a website, no other medium.
func scriptWebsite(fake *world.Decisions) {
	fake.Set("intent", map[string]float64{"log_review": 0.93, "chitchat": 0.02})
	fake.Set("medium", map[string]float64{"website": 0.90, "book": 0.03, "unknown": 0.02})
	fake.Set("format", map[string]float64{"not_stated": 0.85})
	fake.Set("revisit", map[string]float64{"no": 0.92, "yes": 0.04})
	fake.Set("mentions_writing", map[string]float64{"yes": 0.86, "no": 0.14})
	fake.Set("mentions_visuals", map[string]float64{"yes": 0.80, "no": 0.20})
	fake.Set("extract_fidelity", map[string]float64{"faithful": 0.92, "drops_opinion": 0.05})
}

const websiteMessage = "loved this website HTTPS://Example.com/page?utm_source=news&b=2#top, 4.5/5, the writing was clear and the layout was lovely"

// Happy: a website page has no metadata provider, so the web fallback runs, and the canonical page URL is the work's
// identity (PLAN.md 7, docs/slices/S23-websites.md S23.4).
func TestWebsiteLookupUsesTheCanonicalPageAsItsIdentity(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website","url":"HTTPS://Example.com/page?utm_source=news&b=2#top"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the writing was clear and the layout was lovely"]}`)}},
		{Text: "The card is ready."},
	}})
	scriptWebsite(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: websiteMessage, ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft == nil {
		t.Fatal("no card: a website lookup must build one")
	}

	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Medium != "website" {
		t.Errorf("medium = %q, want website", work.Medium)
	}
	if work.PrimaryProvider != providers.ProviderURL {
		t.Errorf("primary provider = %q, want %q", work.PrimaryProvider, providers.ProviderURL)
	}
	if want := "https://example.com/page?b=2"; work.PrimaryID != want {
		t.Errorf("primary id = %q, want %q", work.PrimaryID, want)
	}
	if work.Details["url"] != work.PrimaryID || work.Details["domain"] != "example.com" {
		t.Errorf("details = %+v, want the canonical url and host", work.Details)
	}
	if work.Title != "The Lantern Keeper" {
		t.Errorf("title = %q, want the cited web title", work.Title)
	}
	if work.Verified {
		t.Error("the work is marked verified; nothing from the web is verified")
	}

	sources, err := r.store.Sources(ctx, work.ID)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 1 || sources[0].Provider != providers.ProviderPolaris || sources[0].Trust != domain.TrustUnverified {
		t.Errorf("sources = %+v, want one unverified polaris source", sources)
	}

	prompts := r.web.Prompts()
	if len(prompts) != 1 {
		t.Fatalf("Polaris got %d prompts, want one", len(prompts))
	}
	if !strings.Contains(prompts[0], "website") {
		t.Errorf("the prompt does not name the medium: %q", prompts[0])
	}
	for _, mustNot := range []string{"writing was clear", "layout was lovely", websiteMessage} {
		if strings.Contains(prompts[0], mustNot) {
			t.Errorf("the prompt carries her review text %q", mustNot)
		}
	}
}

// A page saved twice with only tracking, case or fragment differences stays one work.
func TestWebsiteLookupMatchesTheSameCanonicalPage(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website","url":"https://example.com/page?utm_source=one"}`)}},
		{Text: "Found it."},
	}})
	scriptWebsite(r.fake)
	ctx := context.Background()
	first, _ := r.session.CreateEntry(ctx)
	out1, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: first.ID, Text: "loved this website https://example.com/page?utm_source=one, 4/5, lovely", ClientMsgID: "m1"})
	if err != nil || out1.Draft == nil {
		t.Fatalf("first turn: %v, draft %v", err, out1.Draft)
	}

	r.chat.Script(
		world.ChatTurn{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website","url":"https://EXAMPLE.com/page?utm_source=two#part"}`)}},
		world.ChatTurn{Text: "Found it."},
	)
	second, _ := r.session.CreateEntry(ctx)
	out2, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: second.ID, Text: "loved this website https://EXAMPLE.com/page?utm_source=two#part, 4/5, lovely", ClientMsgID: "m1"})
	if err != nil || out2.Draft == nil {
		t.Fatalf("second turn: %v, draft %v", err, out2.Draft)
	}
	if out2.Draft.Entry.WorkID != out1.Draft.Entry.WorkID {
		t.Errorf("the same canonical page made two works: %q and %q", out1.Draft.Entry.WorkID, out2.Draft.Entry.WorkID)
	}
}

// Sad: Polaris is off, so the lookup fails in the ordinary way, and "log without details" still makes a website work
// carrying the canonical URL identity.
func TestWebsiteLookupWithoutPolarisLogsAManualWorkWithThePageIdentity(t *testing.T) {
	r := newRig(t, rigOptions{webOff: true, script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"https://example.com/lantern?utm_source=x","medium":"website","url":"https://example.com/lantern?utm_source=x"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["the writing was clear"]}`)}},
		{Text: "Logged without details."},
	}})
	scriptWebsite(r.fake)
	r.responder.script("lookup_failed", "log_without_details")
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: "loved this website https://example.com/lantern?utm_source=x, 4/5, the writing was clear", ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft == nil {
		t.Fatal("no card after logging without details")
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.Verified || work.Medium != "website" {
		t.Errorf("manual work = %+v, want an unverified website", work)
	}
	if work.PrimaryProvider != providers.ProviderURL || work.PrimaryID != "https://example.com/lantern" {
		t.Errorf("identity = %q|%q, want url|canonical", work.PrimaryProvider, work.PrimaryID)
	}
	if work.Details["url"] != "https://example.com/lantern" || work.Details["domain"] != "example.com" {
		t.Errorf("details = %+v", work.Details)
	}
	if work.Title != "example.com" {
		t.Errorf("title = %q, want the host when the model passed the URL as the title", work.Title)
	}
}

// A page with no URL in her message cannot take a URL identity; the web answer's own identity is used rather than
// inventing one.
func TestWebsiteLookupWithoutAURLUsesTheWebAnswerIdentity(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website"}`)}},
		{Text: "Found it."},
	}})
	scriptWebsite(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: "loved this website the lantern keeper, 4/5, the writing was clear", ClientMsgID: "m1"})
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
	if work.Medium != "website" {
		t.Errorf("medium = %q, want website", work.Medium)
	}
	if work.PrimaryProvider != providers.ProviderPolaris || work.PrimaryID == "" {
		t.Errorf("identity = %q|%q, want the web answer", work.PrimaryProvider, work.PrimaryID)
	}
}

// Bad: a URL that is not an http(s) page is refused and no work is stored.
func TestWebsiteLookupRefusesARURLThatIsNotAPage(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"Example","medium":"website","url":"ftp://example.com/page"}`)}},
		{Text: "That address cannot be used."},
	}})
	scriptWebsite(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: "loved this website https://example.com/page, 4/5, clear writing", ClientMsgID: "m1"})
	if err != nil {
		t.Fatalf("HandleMessage: %v", err)
	}
	if out.Draft != nil {
		t.Fatalf("a bad URL still built a card on work %q", out.Draft.Entry.WorkID)
	}
}

// A site's stored OG cover is refreshed from its own web source once it is older than 180 days; the url provider is
// not a metadata service, so Fetch cannot be the way back to the image.
func TestWebsiteCoverRefreshUsesTheStoredWebSource(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website","url":"https://example.com/lantern"}`)}},
		{Text: "Found it."},
	}})
	scriptWebsite(r.fake)
	ctx := context.Background()
	sess, _ := r.session.CreateEntry(ctx)
	out, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: sess.ID, Text: "loved this website https://example.com/lantern, 4/5, lovely", ClientMsgID: "m1"})
	if err != nil || out.Draft == nil {
		t.Fatalf("turn: %v, draft %v", err, out.Draft)
	}
	work, err := r.store.Work(ctx, out.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if work.CoverPath == "" || work.CoverSource == "" {
		t.Fatalf("no stored web cover to refresh: %+v", work)
	}
	file := filepath.Join(r.dataDir, filepath.FromSlash(work.CoverPath))
	old := r.clock.Now().Add(-providers.CoverMaxAge - 24*time.Hour)
	if timeErr := os.Chtimes(file, old, old); timeErr != nil {
		t.Fatalf("Chtimes: %v", timeErr)
	}
	before := r.webSrvRequests("/cover.png")

	refreshed, err := r.agent.RefreshCover(ctx, work)
	if err != nil {
		t.Fatalf("RefreshCover: %v", err)
	}
	if refreshed.CoverPath == "" {
		t.Fatal("the refreshed work has no cover path")
	}
	if after := r.webSrvRequests("/cover.png"); after <= before {
		t.Errorf("cover requests = %d, want more than %d: the stale web cover was not fetched again", after, before)
	}
}

// webSrvRequests counts the requests a test made to the fake Polaris HTTP listener's path. The listener is the
// httptest server; world.Polaris records paths through its embedded Service on its own routes, and the cover is
// served by that same handler.
func (r *rig) webSrvRequests(path string) int {
	n := 0
	for _, req := range r.web.Requests() {
		if req.Path == path {
			n++
		}
	}
	return n
}

// The URL identity is checked before the title, so a page whose web answer names a slightly different title is still
// one work.
func TestWebsiteLookupMatchesTheSameURLWithADifferentTitle(t *testing.T) {
	r := newRig(t, rigOptions{script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern Keeper","medium":"website","url":"https://example.com/lantern?utm_source=one"}`)}},
		{Text: "Found it."},
	}})
	scriptWebsite(r.fake)
	r.web.SetAnswer(world.PolarisAnswer{
		ThreadID:  "polaris-a",
		Answer:    `{"title":"The Lantern Keeper","sources":{"title":"https://example.com/a"}}`,
		Citations: []world.PolarisCitation{{Title: "Page", URL: "https://example.com/a"}},
	})
	ctx := context.Background()
	first, _ := r.session.CreateEntry(ctx)
	out1, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: first.ID, Text: "loved this website https://example.com/lantern?utm_source=one, 4/5, lovely", ClientMsgID: "m1"})
	if err != nil || out1.Draft == nil {
		t.Fatalf("first turn: %v, draft %v", err, out1.Draft)
	}

	r.chat.Script(
		world.ChatTurn{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"Lantern Keeper","medium":"website","url":"https://example.com/lantern?utm_source=two#z"}`)}},
		world.ChatTurn{Text: "Found it."},
	)
	r.web.SetAnswer(world.PolarisAnswer{
		ThreadID:  "polaris-b",
		Answer:    `{"title":"Lantern Keeper","sources":{"title":"https://example.com/b"}}`,
		Citations: []world.PolarisCitation{{Title: "Page", URL: "https://example.com/b"}},
	})
	second, _ := r.session.CreateEntry(ctx)
	out2, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: second.ID, Text: "loved this website https://example.com/lantern?utm_source=two#z, 4/5, lovely", ClientMsgID: "m1"})
	if err != nil || out2.Draft == nil {
		t.Fatalf("second turn: %v, draft %v", err, out2.Draft)
	}
	if out2.Draft.Entry.WorkID != out1.Draft.Entry.WorkID {
		t.Errorf("the same canonical URL with a different title made two works: %q and %q", out1.Draft.Entry.WorkID, out2.Draft.Entry.WorkID)
	}
	// Two answers on one work still need distinct source identities, or accepting the second field updates both
	// rows and the confirm reports already_accepted.
	sources, err := r.store.Sources(ctx, out2.Draft.Entry.WorkID)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want one per web answer", len(sources))
	}
	if sources[0].ProviderID == sources[1].ProviderID {
		t.Errorf("two web answers share source identity %q", sources[0].ProviderID)
	}
	if _, err := r.session.AcceptFields(ctx, second.ID, out2.Draft.Version, []string{"polaris|polaris-b"}, "m2"); err != nil {
		t.Fatalf("AcceptFields on the second answer: %v", err)
	}
}

// Logging the same page twice through the outage path reuses the work its canonical URL already identifies.
func TestWebsiteManualLookupReusesTheSameCanonicalPage(t *testing.T) {
	r := newRig(t, rigOptions{webOff: true, script: []world.ChatTurn{
		{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern","medium":"website","url":"https://example.com/lantern?utm_source=one"}`)}},
		{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["clear writing"]}`)}},
		{Text: "Logged it."},
	}})
	scriptWebsite(r.fake)
	r.responder.script("lookup_failed", "log_without_details")
	r.responder.script("lookup_failed", "log_without_details")
	ctx := context.Background()
	first, _ := r.session.CreateEntry(ctx)
	out1, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: first.ID, Text: "loved this website https://example.com/lantern?utm_source=one, 4/5, clear writing", ClientMsgID: "m1"})
	if err != nil || out1.Draft == nil {
		t.Fatalf("first turn: %v, draft %v", err, out1.Draft)
	}

	r.chat.Script(
		world.ChatTurn{ToolCalls: []world.ChatToolCall{toolCall("c1", "media_lookup", `{"title":"The Lantern","medium":"website","url":"https://example.com/lantern?utm_source=two"}`)}},
		world.ChatTurn{ToolCalls: []world.ChatToolCall{toolCall("c2", "save_entry", `{"body_quotes":["clear writing"]}`)}},
		world.ChatTurn{Text: "Logged it."},
	)
	second, _ := r.session.CreateEntry(ctx)
	out2, err := r.agent.HandleMessage(ctx, TurnInput{SessionID: second.ID, Text: "loved this website https://example.com/lantern?utm_source=two, 4/5, clear writing", ClientMsgID: "m1"})
	if err != nil || out2.Draft == nil {
		t.Fatalf("second turn: %v, draft %v", err, out2.Draft)
	}
	if out2.Draft.Entry.WorkID != out1.Draft.Entry.WorkID {
		t.Errorf("logging the same URL twice made two works: %q and %q", out1.Draft.Entry.WorkID, out2.Draft.Entry.WorkID)
	}
}

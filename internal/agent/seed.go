package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AutumnsGrove/nova/tool"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/providers"
	"github.com/AutumnsGrove/sepia/internal/store"
)

// HandleSeed applies a doorway's work metadata once, when a seeded session first opens
// (docs/slices/S24-the-harbor-link.md S24.3). It is a server-started step, not a fabricated user message: nothing is
// appended to her messages, the seed never becomes source text and it never feeds a body span. For a website the
// seed's proposed fields become an unverified work identified by its canonical URL; for every other medium the seed
// pre-fills the ordinary lookup so the candidate card appears and she still picks the work.
func (a *Agent) HandleSeed(ctx context.Context, sessionID string, seed domain.Seed) (Outcome, error) {
	sess, err := a.session.Session(ctx, sessionID)
	if err != nil {
		return Outcome{}, err
	}
	state := &RunState{
		Agent: a, SessionID: sessionID, Medium: seed.Medium, SeedRef: seed.Ref,
	}
	// A reconnect or an already started card never applies a seed a second time.
	if sess.EntryID != "" {
		return a.finish(ctx, state, "seed")
	}
	if seed.Medium == "website" {
		if applyErr := a.applyWebsiteSeed(ctx, state, seed); applyErr != nil {
			return Outcome{}, applyErr
		}
		return a.finish(ctx, state, "seed")
	}
	args, err := json.Marshal(lookupArgs{
		Title: seed.Title, Medium: seed.Medium, Creator: seed.Creator, Year: seed.Year, URL: seed.URL,
	})
	if err != nil {
		return Outcome{}, err
	}
	tctx := &tool.Context{Data: state}
	if seed.Title == "" {
		// Nothing to look up: the normal failure card is the honest state, with the ways on it always has.
		if _, failed := state.lookupFailed(ctx, lookupArgs{Medium: seed.Medium}, &providers.Error{
			Op: "lookup", Reason: providers.ReasonNotFound, Err: errors.New("no title in the seed"),
		}); failed != nil {
			return Outcome{}, failed
		}
		return a.finish(ctx, state, "seed")
	}
	if _, err := mediaLookup(ctx, args, tctx); err != nil {
		return Outcome{}, err
	}
	// mediaLookup asked her to pick a candidate and left s.Chosen set. In a normal turn the model reads the tool
	// result and calls merge_candidates; here the seed step does that deterministically, with no model and no words.
	if state.Chosen != nil {
		mergeArgs, marshalErr := json.Marshal(map[string]string{"candidate_id": state.Chosen.Provider + "|" + state.Chosen.ProviderID})
		if marshalErr != nil {
			return Outcome{}, marshalErr
		}
		if _, mergeErr := mergeCandidates(ctx, mergeArgs, tctx); mergeErr != nil {
			return Outcome{}, mergeErr
		}
	}
	return a.finish(ctx, state, "seed")
}

// applyWebsiteSeed turns a website seed into an unverified work identified by its canonical page URL, with the
// seed's title, creator, year and cover as proposed fields and the page as their source. Nothing becomes canonical
// until her Accept tap.
func (a *Agent) applyWebsiteSeed(ctx context.Context, state *RunState, seed domain.Seed) error {
	pageURL := seed.URL
	title := pageTitle(seed.Title, pageURL)
	details := map[string]string{"url": pageURL, "domain": domain.PageHost(pageURL)}
	var creators []domain.Creator
	if seed.Creator != "" {
		creators = append(creators, domain.Creator{Role: "creator", Name: seed.Creator})
	}
	coverPath, coverSource := a.seededWebsiteCover(ctx, state, seed, title)

	workID := ""
	existing, err := a.store.WorkByProvider(ctx, providers.ProviderURL, pageURL)
	switch {
	case err == nil:
		workID = existing.ID
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	if workID == "" {
		work := domain.Work{
			ID: a.newID(), Medium: "website", Title: title, Year: seed.Year, Creators: creators,
			Details: details, CoverPath: coverPath, CoverSource: coverSource,
			Verified: false, PrimaryProvider: providers.ProviderURL, PrimaryID: pageURL,
		}
		if err := a.store.SaveWork(ctx, work); err != nil {
			return err
		}
		workID = work.ID
		source := domain.Source{
			Provider: providers.ProviderURL, ProviderID: pageURL, Trust: domain.TrustUnverified,
			Title: title, Year: seed.Year, Creators: creators, Details: details,
			CoverPath: coverPath, CoverSource: coverSource,
			Citations: []domain.Citation{{URL: pageURL}},
		}
		if _, err := a.store.AddSource(ctx, workID, source); err != nil {
			return err
		}
	}
	return state.startCard(ctx, workID)
}

// seededWebsiteCover downloads the seed's public https OG image as a proposed cover. When it is absent or refused,
// the question goes to the Polaris web fallback the same way a typed website's does; with neither the work keeps
// its placeholder rather than failing the seed. The fallback is quiet: it never opens a failure card for a work the
// seed already identified.
func (a *Agent) seededWebsiteCover(ctx context.Context, state *RunState, seed domain.Seed, title string) (string, string) {
	if a.finder == nil {
		return "", ""
	}
	try := func(raw string) (string, string) {
		if raw == "" {
			return "", ""
		}
		cover, err := a.finder.WebCover(ctx, raw)
		if err != nil {
			return "", ""
		}
		return cover.Path, raw
	}
	if path, source := try(seed.CoverURL); path != "" {
		return path, source
	}
	if state.webTried {
		return "", ""
	}
	web := a.finder.Web()
	if !web.Configured() {
		return "", ""
	}
	state.webTried = true
	answer, err := web.Ask(ctx, providers.WebQuery{
		Medium: "website", Title: title, Creator: seed.Creator, Year: seed.Year,
	})
	if err != nil {
		return "", ""
	}
	return try(answer.CoverURL)
}

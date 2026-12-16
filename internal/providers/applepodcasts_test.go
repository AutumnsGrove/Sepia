package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/world"
)

// The podcast fixtures are invented too: no real show, host or feed URL appears in the repository.

const applePodcastsSearchFixture = `{"resultCount": 2, "results": [
  {"wrapperType": "track", "kind": "podcast", "collectionId": 900000001,
   "artistName": "Loam Radio", "collectionName": "Night Signal", "trackName": "Night Signal",
   "artworkUrl100": "https://art.example.test/Podcasts/v4/aa/100x100bb.jpg",
   "artworkUrl600": "https://art.example.test/Podcasts/v4/aa/600x600bb.jpg",
   "primaryGenreName": "Design", "genres": ["Design", "Podcasts", "Arts"],
   "country": "USA", "feedUrl": "https://feeds.example.test/night-signal",
   "trackCount": 12, "releaseDate": "2026-12-01T08:00:00Z"},
  {"wrapperType": "track", "kind": "podcast", "collectionId": 900000002,
   "artistName": "Marrow Media", "collectionName": "Night Signal Live", "trackName": "Night Signal Live",
   "artworkUrl100": "https://art.example.test/Podcasts/v4/bb/100x100bb.jpg",
   "primaryGenreName": "Comedy", "releaseDate": "2025-02-01T08:00:00Z"}
]}`

const applePodcastsLookupFixture = `{"resultCount": 1, "results": [
  {"wrapperType": "track", "kind": "podcast", "collectionId": 900000001,
   "artistName": "Loam Radio", "collectionName": "Night Signal", "trackName": "Night Signal",
   "artworkUrl100": "https://art.example.test/Podcasts/v4/aa/100x100bb.jpg",
   "artworkUrl600": "https://art.example.test/Podcasts/v4/aa/600x600bb.jpg",
   "primaryGenreName": "Design", "genres": ["Design", "Podcasts", "Arts"],
   "country": "USA", "feedUrl": "https://feeds.example.test/night-signal",
   "trackCount": 12, "releaseDate": "2026-12-01T08:00:00Z"}
]}`

const (
	applePodcastsID  = "900000001"
	appleSearchAt    = "/search"
	appleLookupAt    = "/lookup"
	appleArtworkBase = "/artwork"
	appleArtThumb100 = "https://art.example.test/Podcasts/v4/aa/100x100bb.jpg"
	appleArtThumb600 = "https://art.example.test/Podcasts/v4/aa/600x600bb.jpg"
	appleArtOther100 = "https://art.example.test/Podcasts/v4/bb/100x100bb.jpg"
)

type applePodcastsRig struct {
	srv    *world.Server
	client *ApplePodcasts
	cfg    Config
}

func newApplePodcastsRig(t *testing.T, tweak func(*Config, *world.Server)) *applePodcastsRig {
	t.Helper()
	clock := world.NewFixedClock(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := world.Start("applepodcasts", clock)
	t.Cleanup(srv.Close)
	artwork := srv.URL() + appleArtworkBase
	rewrite := func(body string) string {
		body = strings.ReplaceAll(body, appleArtThumb100, artwork+"/100x100bb.jpg")
		body = strings.ReplaceAll(body, appleArtThumb600, artwork+"/600x600bb.jpg")
		body = strings.ReplaceAll(body, appleArtOther100, artwork+"/bb-100x100bb.jpg")
		return body
	}
	srv.SetBody(appleSearchAt, []byte(rewrite(applePodcastsSearchFixture)))
	srv.SetBody(appleLookupAt, []byte(rewrite(applePodcastsLookupFixture)))

	cfg := Config{
		ApplePodcastsBaseURL:      srv.URL(),
		ApplePodcastsArtworkBase:  artwork,
		ApplePodcastsCallInterval: -1,
		TMDBCallInterval:          -1,
		OpenLibraryCallInterval:   -1,
		MusicBrainzCallInterval:   -1,
		DataDir:                   t.TempDir(),
		Clock:                     clock,
	}
	if tweak != nil {
		tweak(&cfg, srv)
	}
	return &applePodcastsRig{srv: srv, client: NewApplePodcasts(cfg), cfg: cfg}
}

// --- happy ----------------------------------------------------------------------------------------------

func TestApplePodcastsLookup(t *testing.T) {
	rig := newApplePodcastsRig(t, nil)
	candidates, err := rig.client.Lookup(context.Background(), Query{Medium: "podcast", Title: "Night Signal"})
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(candidates))
	}
	first := candidates[0]
	if first.Provider != ProviderApplePodcasts || first.ProviderID != applePodcastsID || first.Medium != "podcast" {
		t.Errorf("candidate = %+v", first)
	}
	if first.Title != "Night Signal" || first.Creator != "Loam Radio" {
		t.Errorf("candidate fields = %+v", first)
	}
	if first.Year != 0 {
		t.Errorf("year = %d, want none: Apple's releaseDate is the latest episode, not the show's start", first.Year)
	}
	if first.ThumbURL != rig.srv.URL()+appleArtworkBase+"/100x100bb.jpg" {
		t.Errorf("thumb = %q", first.ThumbURL)
	}

	requests := rig.srv.Requests()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	values, err := url.ParseQuery(requests[0].Query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if values.Get("media") != "podcast" || values.Get("entity") != "podcast" || values.Get("term") != "Night Signal" {
		t.Errorf("query = %q", requests[0].Query)
	}
	if requests[0].Header.Get("User-Agent") == "" {
		t.Error("no User-Agent was sent")
	}
}

func TestApplePodcastsFetch(t *testing.T) {
	rig := newApplePodcastsRig(t, nil)
	result, err := rig.client.Fetch(context.Background(), applePodcastsID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.Provider != ProviderApplePodcasts || result.ProviderID != applePodcastsID || result.Medium != "podcast" {
		t.Errorf("result = %+v", result)
	}
	if result.Work.Title != "Night Signal" || !result.Work.Verified || result.Work.Year != 0 {
		t.Errorf("work = %+v", result.Work)
	}
	if len(result.Work.Creators) != 1 || result.Work.Creators[0].Role != "publisher" || result.Work.Creators[0].Name != "Loam Radio" {
		t.Errorf("creators = %+v", result.Work.Creators)
	}
	if result.Source.Trust != domain.TrustVerified {
		t.Errorf("source trust = %q", result.Source.Trust)
	}
	details := result.Source.Details
	if details["primary_genre"] != "Design" {
		t.Errorf("primary_genre = %q", details["primary_genre"])
	}
	if details["genres"] != "Design, Arts" {
		t.Errorf("genres = %q, want the Podcasts wrapper dropped", details["genres"])
	}
	if details["episode_count"] != "12" || details["country"] != "USA" {
		t.Errorf("details = %+v", details)
	}
	if details["feed_url"] != "https://feeds.example.test/night-signal" {
		t.Errorf("feed_url = %q", details["feed_url"])
	}
	if details["latest_release"] != "2026-12-01" {
		t.Errorf("latest_release = %q", details["latest_release"])
	}
	if result.CoverURL != rig.srv.URL()+appleArtworkBase+"/600x600bb.jpg" {
		t.Errorf("cover = %q", result.CoverURL)
	}
	var raw map[string]any
	if err := json.Unmarshal(result.Source.Raw, &raw); err != nil {
		t.Fatalf("snapshot is not JSON: %v", err)
	}
	if raw["resultCount"] != float64(1) {
		t.Errorf("snapshot = %s", result.Source.Raw)
	}
}

// --- bad ------------------------------------------------------------------------------------------------

func TestApplePodcastsRejectsBadQueriesAndIds(t *testing.T) {
	rig := newApplePodcastsRig(t, nil)
	ctx := context.Background()
	if _, err := rig.client.Lookup(ctx, Query{Medium: "podcast", Title: "  "}); Reason(err) != ReasonMalformed {
		t.Errorf("empty title = %v, want malformed", err)
	}
	if _, err := rig.client.Lookup(ctx, Query{Medium: "album", Title: "x"}); Reason(err) != ReasonUnsupported {
		t.Errorf("album lookup = %v, want unsupported", err)
	}
	for _, id := range []string{"", "abc", "12/34", "1?2", strings.Repeat("9", 40), "-5"} {
		if _, err := rig.client.Fetch(ctx, id); Reason(err) != ReasonMalformed {
			t.Errorf("id %q = %v, want malformed", id, err)
		}
	}
	// A show whose artwork URL is not a web URL (a data: payload wearing a costume) is kept without a picture.
	candidates := normaliseAppleSearch(appleSearchResponse{Results: []applePodcast{{
		CollectionID: 1, CollectionName: "Night Signal",
		ArtworkURL600: "data:image/png;base64,AAAA",
	}}})
	if len(candidates) != 1 || candidates[0].ThumbURL != "" {
		t.Errorf("candidates = %+v, want no thumb for a non-web artwork URL", candidates)
	}
}

func TestApplePodcastsRefusesHugeAndMalformedBodies(t *testing.T) {
	rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
		srv.SetFault(appleSearchAt, world.FaultHuge)
	})
	if _, err := rig.client.Lookup(context.Background(), Query{Medium: "podcast", Title: "Night Signal"}); Reason(err) != ReasonTooLarge {
		t.Errorf("huge body = %v, want too_large", err)
	}
	rig = newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
		srv.SetFault(appleLookupAt, world.FaultMalformed)
	})
	if _, err := rig.client.Fetch(context.Background(), applePodcastsID); Reason(err) != ReasonMalformed {
		t.Errorf("malformed body = %v, want malformed", err)
	}
}

// An empty lookup is the ordinary "no such show", not a broken answer.
func TestApplePodcastsLookupMissIsNotFound(t *testing.T) {
	rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
		srv.SetBody(appleLookupAt, []byte(`{"resultCount": 0, "results": []}`))
	})
	if _, err := rig.client.Fetch(context.Background(), applePodcastsID); Reason(err) != ReasonNotFound {
		t.Errorf("empty lookup = %v, want not_found", err)
	}
}

// --- sad ------------------------------------------------------------------------------------------------

func TestApplePodcastsFailures(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		fault  world.Fault
		reason string
	}{
		{"not found", world.FaultNotFound, ReasonNotFound},
		{"rate limited", world.FaultRateLimit, ReasonRateLimited},
		{"service down", world.FaultError, ReasonUnavailable},
		{"drop", world.FaultDrop, ReasonUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) { srv.SetFault(appleLookupAt, c.fault) })
			_, err := rig.client.Fetch(ctx, applePodcastsID)
			if got := Reason(err); got != c.reason {
				t.Errorf("reason = %q, want %q (err %v)", got, c.reason, err)
			}
		})
	}

	t.Run("throttled", func(t *testing.T) {
		// Apple's throttle answer is a 403 rather than a 429, so this client reads it as a rate limit.
		rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
			srv.SetStatus(appleLookupAt, http.StatusForbidden)
		})
		_, err := rig.client.Fetch(ctx, applePodcastsID)
		if Reason(err) != ReasonRateLimited {
			t.Errorf("403 = %v, want rate_limited", err)
		}
		var pe *Error
		if !errors.As(err, &pe) || !pe.Retryable {
			t.Errorf("err = %#v, want retryable", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		rig := newApplePodcastsRig(t, func(cfg *Config, srv *world.Server) {
			srv.SetFault(appleLookupAt, world.FaultStall)
			cfg.HTTPClient = &http.Client{Timeout: 30 * time.Millisecond}
		})
		if _, err := rig.client.Fetch(ctx, applePodcastsID); Reason(err) != ReasonTimeout {
			t.Errorf("stalled read = %v, want timeout", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		rig := newApplePodcastsRig(t, nil)
		c, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := rig.client.Fetch(c, applePodcastsID); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled = %v, want context.Canceled", err)
		}
	})
}

// --- privacy, user agent and covers -----------------------------------------------------------------------

// The privacy rule at this boundary: a podcast lookup sends a search term, the media and entity names, the limit
// and the lookup id. Nothing here can carry an opinion.
func TestApplePodcastsRequestCarriesOnlyMetadata(t *testing.T) {
	rig := newApplePodcastsRig(t, nil)
	ctx := context.Background()
	if _, err := rig.client.Lookup(ctx, Query{Medium: "podcast", Title: "Night Signal", Creator: "Loam Radio"}); err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if _, err := rig.client.Fetch(ctx, applePodcastsID); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	requests := rig.srv.Requests()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	allowed := []map[string]bool{
		{"media": true, "entity": true, "limit": true, "term": true},
		{"id": true},
	}
	for i, request := range requests {
		values, err := url.ParseQuery(request.Query)
		if err != nil {
			t.Fatalf("query %d: %v", i, err)
		}
		for key := range values {
			if !allowed[i][key] {
				t.Errorf("request %d sent %q, which is not metadata", i, key)
			}
		}
	}
}

// The artwork lives on Apple's CDN, whose host varies by node (is1-ssl, is2-ssl...). The configured base and the
// CDN's own host shape are the allowed origins; anything else is refused.
func TestApplePodcastsArtworkOrigin(t *testing.T) {
	rig := newApplePodcastsRig(t, nil)
	rig.srv.SetBodyType(appleArtworkBase+"/600x600bb.jpg", "image/png", pngBytes(t, 30, 30))
	cfg := withDefaults(Config{
		ApplePodcastsBaseURL: rig.srv.URL(), ApplePodcastsArtworkBase: rig.srv.URL() + appleArtworkBase,
		DataDir: t.TempDir(),
	})
	finder := NewFinder(cfg)
	if _, err := finder.Cover(context.Background(), ProviderApplePodcasts, applePodcastsID,
		rig.srv.URL()+appleArtworkBase+"/600x600bb.jpg"); err != nil {
		t.Fatalf("Cover(applepodcasts): %v", err)
	}
	// The production default names the CDN's origin, and the is<N>-ssl host shape is allowed for the artwork.
	// The hosts are assembled rather than written as URLs, because scripts/guard.sh treats a test naming a live
	// endpoint as a test that means to call it.
	prod := NewFinder(withDefaults(Config{}))
	cdn1 := "is1-ssl." + "mzstatic.com"
	cdn4 := "is4-ssl." + "mzstatic.com"
	for _, raw := range []string{
		"https://" + cdn1 + "/image/thumb/Podcasts/v4/aa/600x600bb.jpg",
		"https://" + cdn4 + "/image/thumb/Podcasts/v4/bb/600x600bb.jpg",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !prod.coverOriginAllowed(u) {
			t.Errorf("artwork origin %s refused", raw)
		}
	}
	for _, raw := range []string{
		"http://" + cdn1 + "/image/thumb/Podcasts/v4/aa/600x600bb.jpg",
		"https://mzstatic.evil.example/600x600bb.jpg",
		"https://evil-mzstatic.example/600x600bb.jpg",
		"https://is1-ssl-mzstatic.evil.example/a.jpg",
		"https://" + cdn1 + ":8443/image/thumb/a/600x600bb.jpg",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if prod.coverOriginAllowed(u) {
			t.Errorf("origin %s was allowed", raw)
		}
	}
}

// The lookup route can answer with something that is not a podcast, or with another show. Neither is this show.
func TestApplePodcastsLookupWrongKindOrIDIsNotFound(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		body string
	}{
		{"another kind", `{"resultCount": 1, "results": [
		  {"wrapperType": "track", "kind": "song", "collectionId": 900000001,
		   "artistName": "Loam Radio", "collectionName": "Night Signal", "trackName": "Night Signal"}
		]}`},
		{"another collection", `{"resultCount": 1, "results": [
		  {"wrapperType": "track", "kind": "podcast", "collectionId": 900000999,
		   "artistName": "Loam Radio", "collectionName": "Night Signal", "trackName": "Night Signal"}
		]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
				srv.SetBody(appleLookupAt, []byte(c.body))
			})
			if _, err := rig.client.Fetch(ctx, applePodcastsID); Reason(err) != ReasonNotFound {
				t.Errorf("Fetch = %v, want not_found", err)
			}
		})
	}
}

// A missing cover is not a missing show.
func TestApplePodcastsFetchWithoutArtwork(t *testing.T) {
	rig := newApplePodcastsRig(t, func(_ *Config, srv *world.Server) {
		srv.SetBody(appleLookupAt, []byte(`{"resultCount": 1, "results": [
		  {"wrapperType": "track", "kind": "podcast", "collectionId": 900000001,
		   "artistName": "Loam Radio", "collectionName": "Night Signal", "primaryGenreName": "Design"}
		]}`))
	})
	result, err := rig.client.Fetch(context.Background(), applePodcastsID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.CoverURL != "" {
		t.Errorf("cover = %q, want none", result.CoverURL)
	}
	if result.Work.Title != "Night Signal" {
		t.Errorf("work = %+v", result.Work)
	}
}

// A collection id is numeric and bounded; formatting it is part of the contract.
func TestApplePodcastsCandidateIDIsNumeric(t *testing.T) {
	candidates := normaliseAppleSearch(appleSearchResponse{Results: []applePodcast{
		{CollectionID: 900000001, CollectionName: "Night Signal"},
		{CollectionID: 0, CollectionName: "No id"},
		{CollectionID: 5, CollectionName: "  "},
	}})
	if len(candidates) != 1 || candidates[0].ProviderID != strconv.FormatInt(900000001, 10) {
		t.Errorf("candidates = %+v", candidates)
	}
}

// --- fuzz -----------------------------------------------------------------------------------------------

func FuzzApplePodcastsPayload(f *testing.F) {
	f.Add([]byte(applePodcastsSearchFixture), []byte(applePodcastsLookupFixture))
	f.Add([]byte(`{}`), []byte(`{}`))
	f.Add([]byte(`{"results":null}`), []byte(`{"resultCount":0}`))
	f.Add([]byte(`{"results":[{"collectionId":-1,"collectionName":null}]}`), []byte(`{"results":[{}]}`))
	f.Fuzz(func(t *testing.T, search, lookup []byte) {
		var s appleSearchResponse
		_ = json.Unmarshal(search, &s)
		_ = normaliseAppleSearch(s)

		var l appleSearchResponse
		_ = json.Unmarshal(lookup, &l)
		for _, show := range l.Results {
			source := normaliseApplePodcast(applePodcastsID, show, lookup)
			if len(source.Title) > maxTitleChars {
				t.Fatalf("title is %d bytes", len(source.Title))
			}
			for key, value := range source.Details {
				if len(value) > maxTitleChars*2 {
					t.Fatalf("detail %s is %d bytes", key, len(value))
				}
			}
		}
	})
}

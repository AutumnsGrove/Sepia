package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/world"
)

// The album fixtures are invented too: no real album, artist or label appears in the repository.

const mbSearchFixture = `{"count": 2, "offset": 0, "release-groups": [
  {"id": "11111111-2222-3333-4444-555555555555", "title": "Night Signal", "primary-type": "Album",
   "first-release-date": "2025-03-14", "score": 100,
   "artist-credit": [{"name": "Loam", "joinphrase": "", "artist": {"id": "a1", "name": "Loam"}}]},
  {"id": "11111111-2222-3333-4444-666666666666", "title": "Night Signal Live", "primary-type": "Album",
   "first-release-date": "2026-01-09", "score": 64,
   "artist-credit": [{"name": "Loam", "joinphrase": "", "artist": {"id": "a1", "name": "Loam"}}]}
]}`

const mbGroupFixture = `{
  "id": "11111111-2222-3333-4444-555555555555", "title": "Night Signal",
  "primary-type": "Album", "secondary-types": ["Live"], "first-release-date": "2025-03-14",
  "artist-credit": [{"name": "Loam", "joinphrase": " & ", "artist": {"id": "a1", "name": "Loam"}},
                    {"name": "Marrow", "joinphrase": "", "artist": {"id": "a2", "name": "Marrow"}}],
  "releases": [
    {"id": "r1", "title": "Night Signal", "status": "Bootleg", "date": "2024-01-01", "country": "XX"},
    {"id": "r2", "title": "Night Signal", "status": "Official", "date": "2025-03-14", "country": "GB"},
    {"id": "r3", "title": "Night Signal (Deluxe)", "status": "Official", "date": "2025-09-01", "country": "US"}
  ]
}`

const (
	mbGroupID  = "11111111-2222-3333-4444-555555555555"
	mbSearchAt = "/ws/2/release-group"
	mbGroupAt  = "/ws/2/release-group/" + mbGroupID
)

type mbRig struct {
	srv    *world.Server
	client *MusicBrainz
	cfg    Config
}

func newMBRig(t *testing.T, tweak func(*Config, *world.Server)) *mbRig {
	t.Helper()
	clock := world.NewFixedClock(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := world.Start("musicbrainz", clock)
	t.Cleanup(srv.Close)
	srv.SetBody(mbSearchAt, []byte(mbSearchFixture))
	srv.SetBody(mbGroupAt, []byte(mbGroupFixture))

	cfg := Config{
		MusicBrainzBaseURL:      srv.URL(),
		MusicBrainzCoverBase:    srv.URL() + "/covers",
		MusicBrainzCallInterval: -1,
		TMDBCallInterval:        -1,
		OpenLibraryCallInterval: -1,
		DataDir:                 t.TempDir(),
		Clock:                   clock,
	}
	if tweak != nil {
		tweak(&cfg, srv)
	}
	return &mbRig{srv: srv, client: NewMusicBrainz(cfg), cfg: cfg}
}

// --- happy ----------------------------------------------------------------------------------------------

func TestMusicBrainzLookup(t *testing.T) {
	rig := newMBRig(t, nil)
	candidates, err := rig.client.Lookup(context.Background(), Query{Medium: "album", Title: "Night Signal", Creator: "Loam"})
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(candidates))
	}
	first := candidates[0]
	if first.Provider != ProviderMusicBrainz || first.ProviderID != mbGroupID || first.Medium != "album" {
		t.Errorf("candidate = %+v", first)
	}
	if first.Title != "Night Signal" || first.Year != 2025 || first.Creator != "Loam" {
		t.Errorf("candidate fields = %+v", first)
	}
	if first.ThumbURL != rig.srv.URL()+"/covers/release-group/"+mbGroupID+"/front-250" {
		t.Errorf("thumb = %q", first.ThumbURL)
	}

	// The request carries the title, the artist and the response format, and nothing else: no message, no review.
	requests := rig.srv.Requests()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	query := requests[0].Query
	if !strings.Contains(query, "releasegroup") || !strings.Contains(query, "Night") || !strings.Contains(query, "artist") {
		t.Errorf("query = %q", query)
	}
	if requests[0].Header.Get("User-Agent") == "" {
		t.Error("no User-Agent: MusicBrainz asks for a contactable one and blocks clients without it")
	}
}

func TestMusicBrainzArtistCreditJoinsNames(t *testing.T) {
	candidates := normaliseMBSearch(mbSearchResponse{ReleaseGroups: []mbReleaseGroup{{
		ID: mbGroupID, Title: "Night Signal", FirstReleaseDate: "2025-03-14",
		ArtistCredit: []mbArtistCredit{{Name: "Loam", JoinPhrase: " & "}, {Name: "Marrow"}},
	}}}, func(string) string { return "" }, func(string) string { return "" })
	if len(candidates) != 1 || candidates[0].Creator != "Loam & Marrow" {
		t.Errorf("creator = %+v", candidates)
	}
}

func TestMusicBrainzFetch(t *testing.T) {
	rig := newMBRig(t, nil)
	result, err := rig.client.Fetch(context.Background(), mbGroupID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.Provider != ProviderMusicBrainz || result.ProviderID != mbGroupID || result.Medium != "album" {
		t.Errorf("result = %+v", result)
	}
	if result.Work.Title != "Night Signal" || result.Work.Year != 2025 || !result.Work.Verified {
		t.Errorf("work = %+v", result.Work)
	}
	if len(result.Work.Creators) != 2 || result.Work.Creators[0].Role != "artist" || result.Work.Creators[0].Name != "Loam" {
		t.Errorf("creators = %+v", result.Work.Creators)
	}
	if result.Source.Trust != domain.TrustVerified || result.Source.Provider != ProviderMusicBrainz {
		t.Errorf("source = %+v", result.Source)
	}
	// The earliest official release names the details: a bootleg dated earlier does not win the year's facts.
	if got := result.Source.Details["primary_type"]; got != "Album" {
		t.Errorf("primary_type = %q", got)
	}
	if got := result.Source.Details["release"]; got != "Night Signal" {
		t.Errorf("release = %q", got)
	}
	if got := result.Source.Details["release_country"]; got != "GB" {
		t.Errorf("release_country = %q", got)
	}
	if got := result.Source.Details["secondary_types"]; got != "Live" {
		t.Errorf("secondary_types = %q", got)
	}
	wantCover := rig.srv.URL() + "/covers/release-group/" + mbGroupID + "/front-500"
	if result.CoverURL != wantCover {
		t.Errorf("cover = %q, want %q", result.CoverURL, wantCover)
	}
	var raw map[string]any
	if err := json.Unmarshal(result.Source.Raw, &raw); err != nil {
		t.Fatalf("snapshot is not JSON: %v", err)
	}
	if raw["title"] != "Night Signal" {
		t.Errorf("snapshot title = %v", raw["title"])
	}
}

// --- bad ------------------------------------------------------------------------------------------------

func TestMusicBrainzRejectsBadQueriesAndIds(t *testing.T) {
	rig := newMBRig(t, nil)
	ctx := context.Background()
	if _, err := rig.client.Lookup(ctx, Query{Medium: "album", Title: "   "}); Reason(err) != ReasonMalformed {
		t.Errorf("empty title = %v, want malformed", err)
	}
	if _, err := rig.client.Lookup(ctx, Query{Medium: "book", Title: "x"}); Reason(err) != ReasonUnsupported {
		t.Errorf("book lookup = %v, want unsupported", err)
	}
	for _, id := range []string{"", "  ", "a/b", "a?b", "a#b", strings.Repeat("x", 200)} {
		if _, err := rig.client.Fetch(ctx, id); Reason(err) != ReasonMalformed {
			t.Errorf("id %q = %v, want malformed", id, err)
		}
	}
	// A quote in the title must not break out of the Lucene phrase and become new query syntax.
	got := mbQuery("Night \"Signal\" AND artist:x", "")
	if strings.Count(got, `"`)%2 != 0 || strings.Contains(got, "artist:x") {
		t.Errorf("query = %q", got)
	}
}

func TestMusicBrainzRefusesHugeAndMalformedBodies(t *testing.T) {
	rig := newMBRig(t, func(_ *Config, srv *world.Server) {
		srv.SetFault(mbSearchAt, world.FaultHuge)
	})
	if _, err := rig.client.Lookup(context.Background(), Query{Medium: "album", Title: "Night Signal"}); Reason(err) != ReasonTooLarge {
		t.Errorf("huge body = %v, want too_large", err)
	}
	rig = newMBRig(t, func(_ *Config, srv *world.Server) {
		srv.SetFault(mbGroupAt, world.FaultMalformed)
	})
	if _, err := rig.client.Fetch(context.Background(), mbGroupID); Reason(err) != ReasonMalformed {
		t.Errorf("malformed body = %v, want malformed", err)
	}
}

// --- sad ------------------------------------------------------------------------------------------------

func TestMusicBrainzFailures(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		fault  world.Fault
		reason string
	}{
		{"not found", world.FaultNotFound, ReasonNotFound},
		{"rate limited", world.FaultRateLimit, ReasonRateLimited},
		{"service down", world.FaultError, ReasonRateLimited}, // MusicBrainz answers 503 when outpaced
		{"drop", world.FaultDrop, ReasonUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newMBRig(t, func(_ *Config, srv *world.Server) { srv.SetFault(mbGroupAt, c.fault) })
			_, err := rig.client.Fetch(ctx, mbGroupID)
			if got := Reason(err); got != c.reason {
				t.Errorf("reason = %q, want %q (err %v)", got, c.reason, err)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		rig := newMBRig(t, func(cfg *Config, srv *world.Server) {
			srv.SetFault(mbGroupAt, world.FaultStall)
			cfg.HTTPClient = &http.Client{Timeout: 30 * time.Millisecond}
		})
		if _, err := rig.client.Fetch(ctx, mbGroupID); Reason(err) != ReasonTimeout {
			t.Errorf("stalled read = %v, want timeout", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		rig := newMBRig(t, nil)
		c, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := rig.client.Fetch(c, mbGroupID); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled = %v, want context.Canceled", err)
		}
	})

	t.Run("retry-after is kept", func(t *testing.T) {
		rig := newMBRig(t, func(_ *Config, srv *world.Server) {
			srv.SetFault(mbGroupAt, world.FaultRateLimit)
			srv.SetRetryAfter(5 * time.Second)
		})
		_, err := rig.client.Fetch(ctx, mbGroupID)
		var pe *Error
		if !errors.As(err, &pe) || pe.RetryAfter < time.Second || !pe.Retryable {
			t.Errorf("err = %#v, want a retryable rate_limited with a delay", err)
		}
	})
}

// --- fuzz -----------------------------------------------------------------------------------------------

func FuzzMusicBrainzPayload(f *testing.F) {
	f.Add([]byte(mbSearchFixture), []byte(mbGroupFixture))
	f.Add([]byte(`{}`), []byte(`{}`))
	f.Add([]byte(`{"release-groups":null}`), []byte(`null`))
	f.Add([]byte(`{"release-groups":[{"id":"","title":null,"artist-credit":null}]}`), []byte(`{"releases":[{}]}`))
	f.Fuzz(func(t *testing.T, search, group []byte) {
		var s mbSearchResponse
		_ = json.Unmarshal(search, &s)
		_ = normaliseMBSearch(s, func(string) string { return "thumb" }, func(string) string { return "cover" })

		var g mbReleaseGroup
		_ = json.Unmarshal(group, &g)
		source := normaliseMBGroup("mbid", g, group)
		if len(source.Title) > maxTitleChars {
			t.Fatalf("title is %d bytes", len(source.Title))
		}
		for key, value := range source.Details {
			if len(value) > maxTitleChars*2 {
				t.Fatalf("detail %s is %d bytes", key, len(value))
			}
		}
	})
}

// --- privacy, user agent and covers -----------------------------------------------------------------------

// The privacy rule at this boundary: an album lookup sends the title and artist as a MusicBrainz query and the
// response format, and a fetch sends the id and what to include. Nothing here can carry an opinion.
func TestMusicBrainzRequestCarriesOnlyMetadata(t *testing.T) {
	rig := newMBRig(t, nil)
	ctx := context.Background()
	if _, err := rig.client.Lookup(ctx, Query{Medium: "album", Title: "Night Signal", Creator: "Loam"}); err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if _, err := rig.client.Fetch(ctx, mbGroupID); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	requests := rig.srv.Requests()
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	allowed := []map[string]bool{
		{"query": true, "fmt": true, "limit": true},
		{"inc": true, "fmt": true},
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
	if agent := requests[0].Header.Get("User-Agent"); !strings.Contains(agent, "sepia") {
		t.Errorf("User-Agent = %q", agent)
	}
}

// The cover archive is an origin the default config names, and the cover of an album is stored through the same
// download as a poster: the archive's image is served from archive.org after a redirect, which the policy allows.
func TestMusicBrainzCoverOrigin(t *testing.T) {
	rig := newMBRig(t, nil)
	rig.srv.SetBodyType("/covers/release-group/"+mbGroupID+"/front-500", "image/png", pngBytes(t, 30, 30))

	cfg := withDefaults(Config{
		MusicBrainzBaseURL: rig.srv.URL(), MusicBrainzCoverBase: rig.srv.URL() + "/covers", DataDir: t.TempDir(),
	})
	if _, err := NewFinder(cfg).Cover(context.Background(), ProviderMusicBrainz, mbGroupID,
		rig.srv.URL()+"/covers/release-group/"+mbGroupID+"/front-500"); err != nil {
		t.Fatalf("Cover(musicbrainz): %v", err)
	}

	// The production default names the Cover Art Archive, and nothing else, as a cover origin.
	prod := withDefaults(Config{})
	origins := coverOriginsFrom(prod.MusicBrainzCoverBase)
	parsed, err := url.Parse(prod.MusicBrainzCoverBase)
	if err != nil {
		t.Fatalf("default cover base: %v", err)
	}
	if len(origins) != 1 || parsed.Host != "coverartarchive.org" || origins[0] != prod.MusicBrainzCoverBase {
		t.Fatalf("default musicbrainz cover origins = %v (%s)", origins, prod.MusicBrainzCoverBase)
	}
	policy := redirectPolicy(prod)
	for _, raw := range []string{
		prod.MusicBrainzCoverBase + "/release-group/" + mbGroupID + "/front-500",
		"https://ia800000.us.archive.org/1/front.jpg",
	} {
		u, parseErr := url.Parse(raw)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		if redirectErr := policy(&http.Request{URL: u}, make([]*http.Request, 1)); redirectErr != nil {
			t.Errorf("redirect to %s refused: %v", raw, redirectErr)
		}
	}
}

// A missing cover is not a missing album: the archive's 404 leaves the work with no cover, and the fetch stands.
func TestMusicBrainzPeriodAlbumStillFetches(t *testing.T) {
	rig := newMBRig(t, func(_ *Config, srv *world.Server) {
		srv.SetFault("/covers/release-group/"+mbGroupID+"/front-500", world.FaultNotFound)
	})
	result, err := rig.client.Fetch(context.Background(), mbGroupID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.CoverURL == "" {
		t.Fatal("the fetched work lost its remote cover URL")
	}
	finder := NewFinder(withDefaults(Config{
		MusicBrainzBaseURL: rig.srv.URL(), MusicBrainzCoverBase: rig.srv.URL() + "/covers",
		MusicBrainzCallInterval: -1, DataDir: t.TempDir(),
	}))
	if _, err := finder.Cover(context.Background(), ProviderMusicBrainz, mbGroupID, result.CoverURL); Reason(err) != ReasonNotFound {
		t.Errorf("missing cover = %v, want not_found", err)
	}
	if result.Work.Title != "Night Signal" {
		t.Errorf("work = %+v", result.Work)
	}
}

// Two official releases in the same year must be decided by their dates, not by the order MusicBrainz sent
// them: a deluxe edition listed first would otherwise name the work.
func TestMusicBrainzReleaseChoiceIsByDate(t *testing.T) {
	deluxe := mbRelease{Title: "Night Signal (Deluxe)", Status: "Official", Date: "2025-09-01"}
	original := mbRelease{Title: "Night Signal", Status: "Official", Date: "2025-03-14"}
	for name, releases := range map[string][]mbRelease{
		"original first": {original, deluxe},
		"deluxe first":   {deluxe, original},
	} {
		got, ok := mbReleaseID(releases)
		if !ok || got.Title != "Night Signal" || got.Date != "2025-03-14" {
			t.Errorf("%s: picked %q (%s), want the original (2025-03-14)", name, got.Title, got.Date)
		}
	}
	// A bootleg dated earlier never wins while an official release exists, and an undated release loses to a
	// dated one.
	bootleg := mbRelease{Title: "Night Signal (Bootleg)", Status: "Bootleg", Date: "2024-01-01"}
	undated := mbRelease{Title: "Night Signal (Undated)", Status: "Official"}
	if got, _ := mbReleaseID([]mbRelease{undated, bootleg, original}); got.Title != "Night Signal" {
		t.Errorf("picked %q, want the dated official release", got.Title)
	}
	// A year-only date sorts before the same year's dated release, and a missing date loses to a dated one.
	yearOnly := mbRelease{Title: "Night Signal (Year only)", Status: "Official", Date: "2025"}
	if got, _ := mbReleaseID([]mbRelease{original, yearOnly}); got.Title != "Night Signal (Year only)" {
		t.Errorf("picked %q, want the year-only release as the same year's earliest", got.Title)
	}
	if got, _ := mbReleaseID([]mbRelease{undated, yearOnly}); got.Title != "Night Signal (Year only)" {
		t.Errorf("picked %q, want the dated release over the undated one", got.Title)
	}
	if !mbEarlier("2025-03-14", "2025-09-01") || mbEarlier("2025-09-01", "2025-03-14") || mbEarlier("", "2025") {
		t.Error("mbEarlier ordered dates wrongly")
	}
}

// The details are the ones the docs name: types, first release date and the chosen release's facts.
func TestMusicBrainzDetailsAreTheDocumentedFacts(t *testing.T) {
	rig := newMBRig(t, nil)
	result, err := rig.client.Fetch(context.Background(), mbGroupID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	for _, key := range []string{"primary_type", "secondary_types", "first_released", "release", "release_status", "release_date", "release_country", "releases"} {
		if result.Source.Details[key] == "" {
			t.Errorf("details[%q] is empty", key)
		}
	}
	for _, key := range []string{"label", "track_count", "format"} {
		if _, present := result.Source.Details[key]; present {
			t.Errorf("details[%q] is present, but the docs say it is not fetched", key)
		}
	}
}

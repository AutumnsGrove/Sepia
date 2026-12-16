package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
)

// ApplePodcasts is the podcast client, over Apple's Podcasts Search API (the iTunes Search API): one plain JSON
// GET with no key. A work is the show, not an episode (PLAN.md 7, decided 2026-12-15).
//
// Apple's terms for the API are written for promoting store content, and it throttles at about twenty calls a
// minute per address, which is why the client paces at one call every three seconds. A throttle comes back as a
// 403 rather than a 429, so a 403 here is read as a rate limit: this API has no key and no login, so there is no
// other way for it to say no.
type ApplePodcasts struct {
	client *client
}

// The routes and bounds the client uses.
const (
	applePodcastsSearchRoute = "/search"
	applePodcastsLookupRoute = "/lookup"
	applePodcastsSearchLimit = "5"
	// applePodcastsMaxIDLen bounds a collection id before it is used as a query value: Apple's ids are 6 to 10
	// digits today, and a longer value is not one of theirs.
	applePodcastsMaxIDLen = 20
)

// NewApplePodcasts builds the client. It is always built: the API needs no key.
func NewApplePodcasts(cfg Config) *ApplePodcasts {
	cfg = withDefaults(cfg)
	return &ApplePodcasts{
		client: &client{
			provider:  ProviderApplePodcasts,
			baseURL:   cfg.ApplePodcastsBaseURL,
			http:      cfg.HTTPClient,
			limiter:   &limiter{interval: cfg.ApplePodcastsCallInterval},
			userAgent: cfg.UserAgent,
		},
	}
}

// Name is the provider name stored on a source.
func (a *ApplePodcasts) Name() string { return ProviderApplePodcasts }

// Mediums are the media Apple's directory serves.
func (a *ApplePodcasts) Mediums() []string { return []string{"podcast"} }

// applePodcast is one show in Apple's answer. The same shape answers both routes; the search leaves the details
// the lookup fills out.
type applePodcast struct {
	WrapperType      string   `json:"wrapperType"`
	Kind             string   `json:"kind"`
	CollectionID     int64    `json:"collectionId"`
	ArtistName       string   `json:"artistName"`
	CollectionName   string   `json:"collectionName"`
	TrackName        string   `json:"trackName"`
	ArtworkURL100    string   `json:"artworkUrl100"`
	ArtworkURL600    string   `json:"artworkUrl600"`
	PrimaryGenreName string   `json:"primaryGenreName"`
	Genres           []string `json:"genres"`
	Country          string   `json:"country"`
	FeedURL          string   `json:"feedUrl"`
	TrackCount       int      `json:"trackCount"`
	ReleaseDate      string   `json:"releaseDate"`
}

// appleSearchResponse is both routes' answer: a count and a list of shows.
type appleSearchResponse struct {
	ResultCount int            `json:"resultCount"`
	Results     []applePodcast `json:"results"`
}

// Lookup searches shows by a free-text term: the title, plus the host or publisher she named.
func (a *ApplePodcasts) Lookup(ctx context.Context, q Query) ([]Candidate, error) {
	title := cleanTitle(q.Title)
	if title == "" {
		return nil, &Error{Provider: ProviderApplePodcasts, Op: "lookup", Reason: ReasonMalformed, Err: errors.New("no title")}
	}
	if q.Medium != "" && q.Medium != "podcast" {
		return nil, &Error{
			Provider: ProviderApplePodcasts, Op: "lookup", Reason: ReasonUnsupported,
			Err: fmt.Errorf("apple podcasts does not serve %q", q.Medium),
		}
	}
	term := title
	if creator := cleanTitle(q.Creator); creator != "" {
		term += " " + creator
	}

	var payload appleSearchResponse
	_, err := a.client.getJSON(ctx, applePodcastsSearchRoute, map[string]string{
		"media":  "podcast",
		"entity": "podcast",
		"limit":  applePodcastsSearchLimit,
		"term":   term,
	}, &payload)
	if err != nil {
		return nil, applePodcastsClassify(err)
	}
	return normaliseAppleSearch(payload), nil
}

// normaliseAppleSearch turns a search document into candidates. It is pure, so the fuzzer drives it with anything
// a provider could send.
func normaliseAppleSearch(payload appleSearchResponse) []Candidate {
	out := make([]Candidate, 0, len(payload.Results))
	for _, show := range payload.Results {
		if show.Kind != "" && show.Kind != "podcast" {
			continue
		}
		if show.CollectionID <= 0 {
			continue
		}
		title := appleShowTitle(show)
		if title == "" {
			continue
		}
		thumb := cleanArtworkURL(show.ArtworkURL100)
		if thumb == "" {
			thumb = cleanArtworkURL(show.ArtworkURL600)
		}
		out = append(out, Candidate{
			Provider:   ProviderApplePodcasts,
			ProviderID: strconv.FormatInt(show.CollectionID, 10),
			Medium:     "podcast",
			Title:      title,
			// No year: Apple's releaseDate on a podcast is the latest episode's date, not the show's start.
			Creator:  cleanTitle(show.ArtistName),
			ThumbURL: thumb,
		})
	}
	return out
}

// Fetch reads one show by its Apple collection id.
func (a *ApplePodcasts) Fetch(ctx context.Context, id string) (Result, error) {
	id = strings.TrimSpace(id)
	if !isAppleCollectionID(id) {
		return Result{}, &Error{
			Provider: ProviderApplePodcasts, Op: "fetch", Reason: ReasonMalformed,
			Err: fmt.Errorf("id %q is not a collection id", id),
		}
	}
	var payload appleSearchResponse
	raw, err := a.client.getJSON(ctx, applePodcastsLookupRoute, map[string]string{"id": id}, &payload)
	if err != nil {
		return Result{}, applePodcastsClassify(err)
	}
	// The lookup route can answer with another kind of media (a song, a film, an episode) or with a different
	// collection than the one asked for. Only the podcast whose id matches is this show; anything else is "not
	// found" rather than a mislabelled work.
	show, ok := applePodcastResult(id, payload)
	if !ok {
		return Result{}, &Error{Provider: ProviderApplePodcasts, Op: "fetch", Reason: ReasonNotFound}
	}
	source := normaliseApplePodcast(id, show, raw)
	merged := domain.Merge("podcast", []domain.Source{source})
	coverURL := cleanArtworkURL(show.ArtworkURL600)
	if coverURL == "" {
		coverURL = cleanArtworkURL(show.ArtworkURL100)
	}
	return Result{
		Provider:   ProviderApplePodcasts,
		ProviderID: id,
		Medium:     "podcast",
		Source:     source,
		Work:       merged.Work,
		Conflicts:  merged.Conflicts,
		CoverURL:   coverURL,
	}, nil
}

// applePodcastResult picks the result that answers for id: the result must be a podcast (no kind means the
// lookup did not say, which is accepted) and its collection id must be the id that was asked for.
func applePodcastResult(id string, payload appleSearchResponse) (applePodcast, bool) {
	want, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return applePodcast{}, false
	}
	for _, show := range payload.Results {
		if show.Kind != "" && show.Kind != "podcast" {
			continue
		}
		if show.CollectionID != want {
			continue
		}
		return show, true
	}
	return applePodcast{}, false
}

// isAppleCollectionID reports whether id is a plain decimal collection id: digits only, bounded length, no sign.
func isAppleCollectionID(id string) bool {
	if id == "" || len(id) > applePodcastsMaxIDLen {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// normaliseApplePodcast turns one show into one source. It is pure and defensive about every field.
func normaliseApplePodcast(id string, show applePodcast, raw json.RawMessage) domain.Source {
	title := appleShowTitle(show)
	if title == "" {
		title = id
	}
	var creators []domain.Creator
	if name := cleanTitle(show.ArtistName); name != "" {
		creators = append(creators, domain.Creator{Role: "publisher", Name: name})
	}
	return domain.Source{
		Provider:    ProviderApplePodcasts,
		ProviderID:  id,
		Trust:       domain.TrustVerified,
		Title:       title,
		Creators:    creators,
		Details:     applePodcastDetails(show),
		CoverSource: ProviderApplePodcasts,
		Raw:         raw,
	}
}

// appleShowTitle is the show's name, falling back to the track name Apple sometimes repeats.
func appleShowTitle(show applePodcast) string {
	if name := cleanTitle(show.CollectionName); name != "" {
		return name
	}
	return cleanTitle(show.TrackName)
}

// applePodcastDetails keeps the show's facts as plain strings. The serialised feed and the latest episode date
// are kept; the show's start year is not something this API says, so it stays out of the work.
func applePodcastDetails(show applePodcast) map[string]string {
	details := map[string]string{}
	put := func(key, value string) {
		if value = strings.TrimSpace(value); value != "" {
			details[key] = cleanTitle(value)
		}
	}
	put("primary_genre", show.PrimaryGenreName)
	genres := make([]string, 0, len(show.Genres))
	for _, genre := range show.Genres {
		cleaned := cleanTitle(genre)
		if cleaned == "" || strings.EqualFold(cleaned, "podcasts") {
			continue
		}
		genres = append(genres, cleaned)
	}
	if len(genres) > 0 {
		put("genres", strings.Join(firstN(genres, 4), ", "))
	}
	put("country", show.Country)
	if shows := cleanArtworkURL(show.FeedURL); shows != "" {
		put("feed_url", shows)
	}
	if show.TrackCount > 0 {
		put("episode_count", strconv.Itoa(show.TrackCount))
	}
	if len(show.ReleaseDate) >= 10 {
		put("latest_release", show.ReleaseDate[:10])
	}
	return details
}

// cleanArtworkURL keeps an http(s) URL from a provider answer (artwork, a feed) or returns "" so the caller can
// fall back. The fetch itself still checks the origin against the allow-list, where every production origin is
// https, so a plain-http URL only survives in the dev world that names one; this drops what can never be right:
// another scheme, a credential in the URL, an impossible length or a control character.
func cleanArtworkURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxCitationURL {
		return ""
	}
	if strings.ContainsAny(raw, " \t\r\n\x00") {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return parsed.String()
}

// applePodcastsClassify reads Apple's throttle: it answers 403 where other services send 429, and this API has no
// key, so an unauthorized answer is a throttle rather than a bad credential.
func applePodcastsClassify(err error) error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) && pe.Reason == ReasonUnauthorized && pe.Status == http.StatusForbidden {
		return &Error{
			Provider: pe.Provider, Op: pe.Op, Reason: ReasonRateLimited, Status: pe.Status,
			RetryAfter: time.Minute, Retryable: true, Err: pe.Err,
		}
	}
	return err
}

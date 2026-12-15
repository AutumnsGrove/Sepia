package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
)

// MusicBrainz is the album client. A work is the release group: an album, EP or single is one work, and a
// remaster, a deluxe edition, a reissue or a regional pressing is a different release of the same work
// (PLAN.md 7, decided 2026-12-15).
//
// MusicBrainz needs no key. It asks for a meaningful User-Agent and at most one call a second, and it answers
// 503 with no retry header when a client outpaces it, so that status is read as a rate limit rather than an
// outage: the two are the same to a client that is simply too fast.
type MusicBrainz struct {
	client    *client
	coverBase string
}

// The routes the client uses. Search and the per-id read share one path prefix; fmt=json asks for JSON.
const (
	mbReleaseGroupRoute = "/ws/2/release-group"
	mbSearchLimit       = "5"
	// mbMaxIDLen bounds an id before it is put in a URL path. MusicBrainz ids are 36-character UUIDs; a longer
	// value is not one of theirs and is refused rather than escaped.
	mbMaxIDLen = 64
)

// NewMusicBrainz builds the client. It is always built: without a key there is nothing to switch off.
func NewMusicBrainz(cfg Config) *MusicBrainz {
	cfg = withDefaults(cfg)
	return &MusicBrainz{
		client: &client{
			provider:  ProviderMusicBrainz,
			baseURL:   cfg.MusicBrainzBaseURL,
			http:      cfg.HTTPClient,
			limiter:   &limiter{interval: cfg.MusicBrainzCallInterval},
			userAgent: cfg.UserAgent,
		},
		coverBase: cfg.MusicBrainzCoverBase,
	}
}

// Name is the provider name stored on a source.
func (m *MusicBrainz) Name() string { return ProviderMusicBrainz }

// Mediums are the media MusicBrainz serves.
func (m *MusicBrainz) Mediums() []string { return []string{"album"} }

// mbArtistCredit is one name in a release group's credit. A collaboration is a list of these joined by each
// entry's join phrase ("Loam & Marrow").
type mbArtistCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     *struct {
		Name string `json:"name"`
	} `json:"artist"`
}

// artistName is the credited name, falling back to the artist's own name when the credit leaves it out.
func (c mbArtistCredit) artistName() string {
	if name := cleanTitle(c.Name); name != "" {
		return name
	}
	if c.Artist != nil {
		return cleanTitle(c.Artist.Name)
	}
	return ""
}

// mbRelease is one release of a release group: the pressing, edition or reissue.
type mbRelease struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Date    string `json:"date"`
	Country string `json:"country"`
}

// mbReleaseGroup is both a search result and a fetched release group; the search fills fewer fields.
type mbReleaseGroup struct {
	ID               string           `json:"id"`
	Title            string           `json:"title"`
	PrimaryType      string           `json:"primary-type"`
	SecondaryTypes   []string         `json:"secondary-types"`
	FirstReleaseDate string           `json:"first-release-date"`
	ArtistCredit     []mbArtistCredit `json:"artist-credit"`
	Releases         []mbRelease      `json:"releases"`
}

// mbSearchResponse is the search route's answer.
type mbSearchResponse struct {
	ReleaseGroups []mbReleaseGroup `json:"release-groups"`
}

// mbQuery builds the Lucene query: the title as a release-group phrase and, when she named one, the artist as
// an artist phrase. Quotes and backslashes are dropped rather than escaped, so no title can break out of its
// phrase and add syntax of its own; the title is cleaned and bounded like every other provider-bound string.
func mbQuery(title, creator string) string {
	phrase := func(value string) string {
		cleaned := cleanTitle(value)
		cleaned = strings.NewReplacer(`"`, " ", `\`, " ", `:`, " ").Replace(cleaned)
		cleaned = strings.Join(strings.Fields(cleaned), " ")
		if cleaned == "" {
			return ""
		}
		return `"` + cleaned + `"`
	}
	query := "releasegroup:" + phrase(title)
	if artist := phrase(creator); artist != "" {
		query += " AND artist:" + artist
	}
	return query
}

// Lookup searches release groups by title and an optional artist.
func (m *MusicBrainz) Lookup(ctx context.Context, q Query) ([]Candidate, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, &Error{Provider: ProviderMusicBrainz, Op: "lookup", Reason: ReasonMalformed, Err: errors.New("no title")}
	}
	if q.Medium != "" && q.Medium != "album" {
		return nil, &Error{
			Provider: ProviderMusicBrainz, Op: "lookup", Reason: ReasonUnsupported,
			Err: fmt.Errorf("musicbrainz does not serve %q", q.Medium),
		}
	}

	var payload mbSearchResponse
	_, err := m.client.getJSON(ctx, mbReleaseGroupRoute, map[string]string{
		"query": mbQuery(q.Title, q.Creator),
		"fmt":   "json",
		"limit": mbSearchLimit,
	}, &payload)
	if err != nil {
		return nil, mbClassify(err)
	}
	return normaliseMBSearch(payload, m.coverURL("front-250"), m.coverURL("front-500")), nil
}

// normaliseMBSearch turns a search document into candidates. It is pure, so the fuzzer drives it with anything a
// provider could send. The release-group score MusicBrainz sends is dropped: Finders rank on Sepia's own title
// similarity, a year and a creator, so the provider's ordering cannot make an unrelated title look like a match.
func normaliseMBSearch(payload mbSearchResponse, thumb, _ func(string) string) []Candidate {
	out := make([]Candidate, 0, len(payload.ReleaseGroups))
	for _, group := range payload.ReleaseGroups {
		id := strings.TrimSpace(group.ID)
		title := cleanTitle(group.Title)
		if id == "" || title == "" || len(id) > mbMaxIDLen {
			continue
		}
		out = append(out, Candidate{
			Provider:   ProviderMusicBrainz,
			ProviderID: id,
			Medium:     "album",
			Title:      title,
			Year:       yearFromDate(group.FirstReleaseDate),
			Creator:    mbCreator(group.ArtistCredit),
			ThumbURL:   thumb(id),
		})
	}
	return out
}

// mbCreator joins an artist credit into one name: the names with their join phrases, as MusicBrainz writes it.
func mbCreator(credit []mbArtistCredit) string {
	var b strings.Builder
	for _, entry := range credit {
		name := entry.artistName()
		if name == "" {
			continue
		}
		b.WriteString(name)
		b.WriteString(" ")
		if phrase := cleanTitle(entry.JoinPhrase); phrase != "" {
			b.WriteString(clipToBytes(phrase, 12))
			b.WriteString(" ")
		}
	}
	return cleanTitle(b.String())
}

// mbClassify reads MusicBrainz's own failure quirks. It answers 503 Service Unavailable when a client goes over
// one request a second, with no Retry-After to say so, so a 503 is a rate limit here and not an outage; a 429
// stays what it is.
func mbClassify(err error) error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) && pe.Reason == ReasonUnavailable && pe.Status == http.StatusServiceUnavailable {
		return &Error{
			Provider: pe.Provider, Op: pe.Op, Reason: ReasonRateLimited, Status: pe.Status,
			RetryAfter: time.Second, Retryable: true, Err: pe.Err,
		}
	}
	// A 429 is already rate_limited; MusicBrainz's Retry-After, when it sends one, is kept by the shared status
	// reader, and the one-second minimum matches its published pace.
	if errors.As(err, &pe) && pe.Reason == ReasonRateLimited && pe.RetryAfter == 0 {
		return &Error{
			Provider: pe.Provider, Op: pe.Op, Reason: ReasonRateLimited, Status: pe.Status,
			RetryAfter: time.Second, Retryable: true, Err: pe.Err,
		}
	}
	return err
}

// mbReleaseID is the release the details come from: the earliest official release, or the earliest release of
// any kind when none is official. Bootlegs and unofficial pressings are listed by MusicBrainz first sometimes,
// and the work's facts should come from the record. Within the same status the full date decides, not the order
// MusicBrainz listed the releases in, so a deluxe edition later in the same year cannot win by arriving first.
func mbReleaseID(releases []mbRelease) (mbRelease, bool) {
	best := mbRelease{}
	found := false
	bestOfficial := false
	for _, release := range releases {
		official := strings.EqualFold(strings.TrimSpace(release.Status), "Official")
		if !found {
			best, found, bestOfficial = release, true, official
			continue
		}
		switch {
		case official && !bestOfficial:
			best, bestOfficial = release, true
		case official == bestOfficial && mbEarlier(release.Date, best.Date):
			best = release
		}
	}
	return best, found
}

// mbEarlier reports whether date a comes before date b. A date is YYYY, YYYY-MM or YYYY-MM-DD and may be missing
// or partial: a missing year sorts after every dated release (so an undated pressing never wins over a dated
// one), and a missing month or day sorts before the same year's dated releases, which keeps the choice stable
// whatever order the provider sent.
func mbEarlier(a, b string) bool {
	ay, am, ad := mbDate(a)
	by, bm, bd := mbDate(b)
	if ay != by {
		return ay < by
	}
	if am != bm {
		return am < bm
	}
	return ad < bd
}

// mbDate splits a MusicBrainz date into a comparable triple. An unreadable year becomes the largest value so an
// undated release loses to every dated one.
func mbDate(date string) (year, month, day int) {
	parts := strings.Split(strings.TrimSpace(date), "-")
	num := func(i int) int {
		if i >= len(parts) {
			return 0
		}
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	year, month, day = num(0), num(1), num(2)
	if year < 1000 {
		year = 9999
	}
	return year, month, day
}

// Fetch reads one release group: its title, its artist credit and its releases.
func (m *MusicBrainz) Fetch(ctx context.Context, id string) (Result, error) {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > mbMaxIDLen || strings.ContainsAny(id, "/?# \t") {
		return Result{}, &Error{
			Provider: ProviderMusicBrainz, Op: "fetch", Reason: ReasonMalformed,
			Err: fmt.Errorf("id %q is not a release group id", id),
		}
	}
	var group mbReleaseGroup
	raw, err := m.client.getJSON(ctx, mbReleaseGroupRoute+"/"+id, map[string]string{
		"inc": "artist-credits+releases",
		"fmt": "json",
	}, &group)
	if err != nil {
		return Result{}, mbClassify(err)
	}
	source := normaliseMBGroup(id, group, raw)
	merged := domain.Merge("album", []domain.Source{source})
	return Result{
		Provider:   ProviderMusicBrainz,
		ProviderID: id,
		Medium:     "album",
		Source:     source,
		Work:       merged.Work,
		Conflicts:  merged.Conflicts,
		CoverURL:   m.coverURL("front-500")(id),
	}, nil
}

// normaliseMBGroup turns a release group document into one source. It is pure and defensive about every field.
func normaliseMBGroup(id string, group mbReleaseGroup, raw json.RawMessage) domain.Source {
	title := cleanTitle(group.Title)
	if title == "" {
		title = id
	}
	creators := make([]domain.Creator, 0, len(group.ArtistCredit))
	seen := map[string]bool{}
	for _, entry := range group.ArtistCredit {
		name := entry.artistName()
		if name == "" {
			continue
		}
		if seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		creators = append(creators, domain.Creator{Role: "artist", Name: name})
	}
	return domain.Source{
		Provider:    ProviderMusicBrainz,
		ProviderID:  id,
		Trust:       domain.TrustVerified,
		Title:       title,
		Creators:    creators,
		Details:     mbDetails(group),
		Year:        yearFromDate(group.FirstReleaseDate),
		CoverSource: ProviderMusicBrainz,
		Raw:         raw,
	}
}

// mbDetails keeps the medium-specific facts of an album as plain strings: its type, and the release the artist
// facts are read from.
func mbDetails(group mbReleaseGroup) map[string]string {
	details := map[string]string{}
	put := func(key, value string) {
		if value = strings.TrimSpace(value); value != "" {
			details[key] = cleanTitle(value)
		}
	}
	put("primary_type", group.PrimaryType)
	if len(group.SecondaryTypes) > 0 {
		put("secondary_types", strings.Join(firstN(group.SecondaryTypes, 4), ", "))
	}
	put("first_released", group.FirstReleaseDate)
	if release, ok := mbReleaseID(group.Releases); ok {
		put("release", release.Title)
		put("release_status", release.Status)
		put("release_date", release.Date)
		put("release_country", release.Country)
	}
	if len(group.Releases) > 0 {
		put("releases", strconv.Itoa(len(group.Releases)))
	}
	return details
}

// coverURL builds the Cover Art Archive URL for a release group at one size, or "" for an empty id. A missing
// cover answers 404 from the archive, and the card draws its stand-in.
func (m *MusicBrainz) coverURL(size string) func(string) string {
	base := strings.TrimRight(m.coverBase, "/")
	return func(id string) string {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > mbMaxIDLen {
			return ""
		}
		return base + "/release-group/" + id + "/" + size
	}
}

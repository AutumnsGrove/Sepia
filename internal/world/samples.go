package world

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// The sample world `sepia-dev` runs against. The fixtures are invented and deliberately dull so that a frontend test
// can type a fixed sentence and get a card, without a key, a network or a real review (docs/BUILD.md invariant 10).
//
// The chat script quotes one sentence of that message, so the same words must appear in what the frontend types:
//
//	finished the lantern keeper last night, 4.5, the ending landed but it was too long
//
// The dev stack prints that sentence at startup; the end-to-end suite types it.

// SampleMessage is the sentence the dev stack's script is written for.
const SampleMessage = "finished the lantern keeper last night, 4.5, the ending landed but it was too long"

// SampleTMDB is a small, invented film and TV library.
func SampleTMDB() map[string][]byte {
	return map[string][]byte{
		"/search/movie": []byte(`{"page": 1, "results": [
	  {"id": 101, "title": "The Lantern Keeper", "original_title": "The Lantern Keeper",
	   "release_date": "2019-03-08", "poster_path": "/lantern.jpg"}
	], "total_results": 1}`),
		"/movie/101": []byte(`{"id": 101, "imdb_id": "tt0000101",
	  "title": "The Lantern Keeper", "original_title": "The Lantern Keeper",
	  "release_date": "2019-03-08", "runtime": 118, "original_language": "en",
	  "poster_path": "/lantern.jpg", "genres": [{"id": 18, "name": "Drama"}],
	  "credits": {"cast": [{"name": "Ilse Marrow"}], "crew": [{"job": "Director", "name": "Ada Voss"}]},
	  "external_ids": {"imdb_id": "tt0000101"}}`),
		"/search/tv": []byte(`{"page": 1, "results": [
	  {"id": 202, "name": "The Quarry Line", "original_name": "The Quarry Line",
	   "first_air_date": "2016-06-02", "poster_path": "/quarry.jpg"}
	], "total_results": 1}`),
		"/tv/202": []byte(`{"id": 202, "name": "The Quarry Line", "original_name": "The Quarry Line",
	  "first_air_date": "2016-06-02", "number_of_seasons": 3, "number_of_episodes": 24,
	  "status": "Ended", "original_language": "en", "poster_path": "/quarry.jpg",
	  "genres": [{"id": 9648, "name": "Mystery"}],
	  "created_by": [{"name": "Nell Farrier"}],
	  "credits": {"cast": [{"name": "Ruth Okafor"}], "crew": []},
	  "external_ids": {"imdb_id": "tt0000202", "tvdb_id": 500202}}`),
		"/configuration": []byte(`{"images": {"secure_base_url": "https://img.example/t/p/",
	  "poster_sizes": ["w92", "w342", "original"]}}`),
	}
}

// SampleMusicBrainz is the same invented library on MusicBrainz's shape: one album as a release group, with its
// releases. The ids are invented UUIDs in the shape MusicBrainz uses.
func SampleMusicBrainz() map[string][]byte {
	return map[string][]byte{
		"/ws/2/release-group": []byte(`{"count": 2, "offset": 0, "release-groups": [
	  {"id": "11111111-2222-3333-4444-555555555555", "title": "Night Signal", "primary-type": "Album",
	   "first-release-date": "2025-03-14", "score": 100,
	   "artist-credit": [{"name": "Loam", "joinphrase": "", "artist": {"id": "a1", "name": "Loam"}}]},
	  {"id": "11111111-2222-3333-4444-666666666666", "title": "Night Signal Live", "primary-type": "Album",
	   "first-release-date": "2026-01-09", "score": 64,
	   "artist-credit": [{"name": "Loam", "joinphrase": "", "artist": {"id": "a1", "name": "Loam"}}]}
	]}`),
		"/ws/2/release-group/11111111-2222-3333-4444-555555555555": []byte(`{
	  "id": "11111111-2222-3333-4444-555555555555", "title": "Night Signal",
	  "primary-type": "Album", "first-release-date": "2025-03-14",
	  "artist-credit": [{"name": "Loam", "joinphrase": "", "artist": {"id": "a1", "name": "Loam"}}],
	  "releases": [
	    {"id": "r2", "title": "Night Signal", "status": "Official", "date": "2025-03-14", "country": "GB"}
	  ]}`),
	}
}

// SampleApplePodcasts is the same invented library on the Apple Podcasts Search API's shape. The artwork URLs
// are absolute in Apple's answers, so the artwork base is passed in: the fake does not know its own address when
// the fixtures are built.
func SampleApplePodcasts(artworkBase string) map[string][]byte {
	base := strings.TrimRight(artworkBase, "/")
	show := func(name, publisher, id, artwork string) string {
		return `{"wrapperType": "track", "kind": "podcast", "collectionId": ` + id + `,
		  "artistName": "` + publisher + `", "collectionName": "` + name + `", "trackName": "` + name + `",
		  "artworkUrl100": "` + base + `/100x100bb.jpg", "artworkUrl600": "` + base + `/600x600bb.jpg",
		  "primaryGenreName": "` + artwork + `", "genres": ["` + artwork + `", "Podcasts", "Arts"],
		  "country": "USA", "feedUrl": "https://feeds.example.test/night-signal",
		  "trackCount": 12, "releaseDate": "2026-12-01T08:00:00Z"}`
	}
	return map[string][]byte{
		"/search": []byte(`{"resultCount": 2, "results": [` +
			show("Night Signal", "Loam Radio", "900000001", "Design") + `, ` +
			show("Night Signal Live", "Marrow Media", "900000002", "Comedy") + `]}`),
		"/lookup": []byte(`{"resultCount": 1, "results": [` + show("Night Signal", "Loam Radio", "900000001", "Design") + `]}`),
	}
}

// SamplePoster is a small, valid image for the invented posters the fixtures name. The fixtures say JPEG because
// the real ones do; the bytes are PNG and the content type says so, because the cover rule trusts the header and
// never the file name.
func SamplePoster() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 92, 138))
	for y := range 138 {
		for x := range 92 {
			img.Set(x, y, color.RGBA{R: 0x2a, G: 0x33, B: 0x2c, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic("world: the sample poster cannot be encoded: " + err.Error())
	}
	return buf.Bytes()
}

// LoadCovers gives every invented poster path an image, so a cover download in the sample world gets an image
// instead of the JSON echo. It is how `sepia-dev` shows a real cover and how the agent tests exercise the
// download without a network.
func (s *Server) LoadCovers() {
	poster := SamplePoster()
	for _, path := range []string{
		"/t/p/w92/lantern.jpg", "/t/p/w342/lantern.jpg",
		"/t/p/w92/quarry.jpg", "/t/p/w342/quarry.jpg",
		"/covers/b/id/123-L.jpg", "/covers/b/id/123-M.jpg",
		"/covers/release-group/11111111-2222-3333-4444-555555555555/front-250",
		"/covers/release-group/11111111-2222-3333-4444-555555555555/front-500",
		"/artwork/100x100bb.jpg", "/artwork/600x600bb.jpg",
	} {
		s.SetBodyType(path, "image/png", poster)
	}
}

// SampleOpenLibrary is the same invented library on Open Library's shape.
func SampleOpenLibrary() map[string][]byte {
	return map[string][]byte{
		"/search.json": []byte(`{"numFound": 2, "docs": [
	  {"key": "/works/OL1W", "title": "The Lantern Keeper", "author_name": ["Ada Voss"],
	   "first_publish_year": 1999, "cover_i": 123, "edition_key": ["OL1M"]},
	  {"key": "/works/OL2W", "title": "Lantern Keepers at Sea", "author_name": ["Tomas Reed"],
	   "first_publish_year": 2004}
	]}`),
		"/works/OL1W.json": []byte(`{"key": "/works/OL1W", "title": "The Lantern Keeper",
	  "first_publish_date": "1999", "covers": [123], "subjects": ["Lighthouses", "Memory"],
	  "authors": [{"author": {"key": "/authors/OL9A"}}]}`),
		"/works/OL1W/editions.json": []byte(`{"entries": [
	  {"title": "The Lantern Keeper", "publish_date": "1999", "publishers": ["Northlight Press"],
	   "number_of_pages": 312, "isbn_13": ["9780000000001"], "series": ["Lantern"], "covers": [123]}
	]}`),
		"/authors/OL9A.json": []byte(`{"name": "Ada Voss"}`),
	}
}

// SampleChatScript is one whole review, scripted: look the work up, take the one match, quote one sentence of the
// sample message and finish. It never asks a question, so the dev stack finishes a turn without a tap and the
// frontend can watch a card appear.
func SampleChatScript() []ChatTurn {
	return []ChatTurn{
		{ToolCalls: []ChatToolCall{{
			ID: "c1", Name: "media_lookup",
			Arguments: `{"title":"The Lantern Keeper","medium":"book"}`,
		}}},
		{ToolCalls: []ChatToolCall{{
			ID: "c2", Name: "merge_candidates",
			Arguments: `{"candidate_id":"openlibrary|OL1W"}`,
		}}},
		{ToolCalls: []ChatToolCall{{
			ID: "c3", Name: "save_entry",
			Arguments: `{"body_quotes":["the ending landed but it was too long"],"verdict_quote":"the ending landed"}`,
		}}},
		{Text: "Ready."},
	}
}

// ScriptSampleDecisions gives the pre-read a confident answer for the sample message: a book, a print read, no
// revisit and nothing the quiet options would leave open.
func ScriptSampleDecisions(d *Decisions) {
	d.Set("intent", map[string]float64{"log_review": 0.95, "chitchat": 0.02})
	d.Set("medium", map[string]float64{"book": 0.90, "film": 0.03, "unknown": 0.02})
	d.Set("format", map[string]float64{"print": 0.10, "not_stated": 0.80})
	d.Set("revisit", map[string]float64{"no": 0.94, "yes": 0.03})
	d.Set("mentions_story", map[string]float64{"yes": 0.90, "no": 0.10})
	d.Set("mentions_pacing", map[string]float64{"yes": 0.88, "no": 0.12})
	d.Set("extract_fidelity", map[string]float64{"faithful": 0.94, "drops_opinion": 0.04})
}

// LoadBodies installs a fixture set on a running fake.
func (s *Server) LoadBodies(bodies map[string][]byte) {
	for path, body := range bodies {
		s.SetBody(path, body)
	}
}

// SampleSplitChatScript is the same invented review as SampleChatScript, but the pre-read cannot tell the book from
// the film, so the flow asks one card after another: which medium, which candidate, Describe, the questions, the
// card. It is what the end-to-end suite drives when it wants the whole logging screen, offline and without a key.
func SampleSplitChatScript() []ChatTurn {
	return []ChatTurn{
		{ToolCalls: []ChatToolCall{{
			ID: "c1", Name: "media_lookup",
			Arguments: `{"title":"The Lantern Keeper"}`,
		}}},
		{ToolCalls: []ChatToolCall{{
			ID: "c2", Name: "merge_candidates",
			Arguments: `{"candidate_id":"openlibrary|OL1W"}`,
		}}},
		{ToolCalls: []ChatToolCall{{
			ID: "c3", Name: "ask_reviewer",
			Arguments: `{"hints":{"plot":["drags in the middle"]},"suggestions":{"setting":["immersive"]}}`,
		}}},
		{ToolCalls: []ChatToolCall{{
			ID: "c4", Name: "save_entry",
			Arguments: `{"body_quotes":["the ending landed but it was too long"],"verdict_quote":"the ending landed"}`,
		}}},
		{Text: "Ready."},
	}
}

// ScriptSplitDecisions reads the sample message as two real media, which is the split rule: the runner-up is not
// negligible and the leader is not clearly ahead, so she is asked rather than guessed at (PLAN.md 5, mockups 01).
func ScriptSplitDecisions(d *Decisions) {
	d.Set("intent", map[string]float64{"log_review": 0.94, "chitchat": 0.03})
	d.Set("medium", map[string]float64{"book": 0.55, "film": 0.40, "unknown": 0.02})
	d.Set("format", map[string]float64{"print": 0.10, "not_stated": 0.80})
	d.Set("revisit", map[string]float64{"no": 0.94, "yes": 0.03})
	d.Set("mentions_story", map[string]float64{"yes": 0.91, "no": 0.09})
	d.Set("mentions_pacing", map[string]float64{"yes": 0.87, "no": 0.13})
	d.Set("extract_fidelity", map[string]float64{"faithful": 0.94, "drops_opinion": 0.04})
}

// SamplePolaris is the invented record the dev stack's web fallback answers with. It is a play, because a play is the
// kind of work no metadata API knows and the whole point of the fallback; the sources, the cover and the price are
// invented too (docs/BUILD.md invariant 10).
const samplePolarisAnswer = `The county archive lists it as a three-act play.

{"title": "The Lantern Keeper", "original_title": null, "year": 1955,
 "creators": ["Ada Voss"], "cover_url": "%s/cover.png",
 "sources": {"title": "%s/lantern", "year": "%s/lantern", "creators": "%s/lantern/credits"}}`

// ScriptSamplePolaris gives the fake Polaris its one record and a cover to serve from its own origin, so the dev stack
// and the end-to-end suite can drive a web answer all the way to her Accept tap.
func ScriptSamplePolaris(p *Polaris, baseURL string) {
	p.SetBodyType("/cover.png", "image/png", SamplePoster())
	p.SetBody("/lantern", []byte(`{"page": "The county archive, entry 1955-11"}`))
	p.SetBody("/lantern/credits", []byte(`{"page": "The county archive, credits"}`))
	p.SetAnswer(PolarisAnswer{
		ThreadID: "polaris-dev-1",
		Answer:   fmt.Sprintf(samplePolarisAnswer, baseURL, baseURL, baseURL, baseURL),
		CostUSD:  0.0031,
		Citations: []PolarisCitation{
			{Title: "County archive", URL: baseURL + "/lantern", SiteName: "Archive"},
			{Title: "Credits", URL: baseURL + "/lantern/credits"},
		},
	})
}

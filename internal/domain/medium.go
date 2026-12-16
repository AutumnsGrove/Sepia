package domain

import "strings"

// mediums is every kind of work Sepia holds. A medium is data, not a column: the facts that differ between a film and
// a book live in the work's details JSON, validated per medium (PLAN.md 6).
var mediums = []string{"book", "film", "tv", "game", "album", "podcast", "website", "theatre", "other"}

// Mediums returns the known mediums, in the order the Library's chips show them.
func Mediums() []string { return append([]string(nil), mediums...) }

// ParseMedium reads a medium a client or a tool sent. The value is returned lowercased, and ok is false for anything
// that is not one of the nine, so a caller refuses rather than searching a medium that cannot exist.
func ParseMedium(raw string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	for _, known := range mediums {
		if value == known {
			return value, true
		}
	}
	return "", false
}

// mediumCues are the phrases that name one medium clearly enough for code to set it. Ambiguous verbs are left out:
// "watched it" could be a film or a TV series, and "listened to it" an album or a podcast, so those stay questions.
// The pre-read still gets its own read; this is the floor when it is off, slow or unsure.
var mediumCues = []struct {
	medium  string
	phrases []string
}{
	{medium: "book", phrases: []string{"read it", "reading it", "finished reading", "the book", "this book", "novel", "hardback", "paperback", "audiobook", "kindle"}},
	{medium: "film", phrases: []string{"watched the film", "watched the movie", "saw the film", "the film", "the movie", "at the cinema", "on the big screen"}},
	{medium: "tv", phrases: []string{"watched the show", "the show", "the series", "this series", "the season", "binged"}},
	{medium: "game", phrases: []string{"played it", "played through", "the game", "this game", "on my switch", "on steam"}},
	{medium: "album", phrases: []string{"the album", "this album", "the record", "listened to the album"}},
	{medium: "podcast", phrases: []string{"the podcast", "this podcast", "the episode"}},
	{medium: "website", phrases: []string{"this website", "the website", "this web page", "the web page", "this site", "the site", "this page"}},
	{medium: "theatre", phrases: []string{"the play", "this play", "the musical", "on stage", "at the theatre"}},
}

// MediumCue reads the medium her own words name, in a stable order, without a model. An empty result means the
// message did not say, which is normal: the pre-read may know, or she can pick it on the card.
func MediumCue(text string) (string, bool) {
	if len(text) > maxDateScan {
		return "", false
	}
	s := strings.ToLower(text)
	for _, cue := range mediumCues {
		for _, phrase := range cue.phrases {
			if containsWord(s, phrase) {
				return cue.medium, true
			}
		}
	}
	return "", false
}

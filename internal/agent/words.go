package agent

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AutumnsGrove/sepia/internal/session"
)

// plural puts a count in front of the right form of a word: "1 quote", "2 quotes". The activity lines are shown to
// her as written, so "1 quotes" reads as a mistake.
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// plainError turns a service error into the sentence a tool hands the model and the transcript shows her. A refusal's
// own message is already written for her; the code in front of it is the service's name for the failure, not hers
// (issue #67). Anything else keeps its text, because an unexpected failure is a sad route that says so.
func plainError(err error) string {
	var refusal *session.Refusal
	if errors.As(err, &refusal) {
		return strings.TrimSuffix(strings.TrimSpace(refusal.Message), ".")
	}
	return strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
}

// note puts a short instruction after a sentence without doubling its full stop: the tool that appends "Quote her exact
// words" used to produce "refreshed.. Quote her exact words." (issue #67).
func note(text, instruction string) string {
	text = strings.TrimSuffix(strings.TrimSpace(text), ".")
	if text == "" {
		return instruction
	}
	return text + ". " + instruction
}

// providerLabel is the name a person knows a metadata service by. The id is what the code stores; it is not what
// the activity line should say.
func providerLabel(provider string) string {
	switch provider {
	case "tmdb":
		return "TMDB"
	case "openlibrary":
		return "Open Library"
	case "musicbrainz":
		return "MusicBrainz"
	case "applepodcasts":
		return "Apple Podcasts"
	case "polaris":
		return "Polaris"
	case "manual":
		return "your own details"
	case "url":
		return "the page"
	default:
		return provider
	}
}

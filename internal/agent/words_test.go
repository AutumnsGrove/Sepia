package agent

import (
	"errors"
	"strings"
	"testing"

	"github.com/AutumnsGrove/sepia/internal/session"
)

// The service's vocabulary is not hers (issue #67): a refusal reaches her as its own sentence, with no code in front
// of it, and a sentence that already ends in a full stop does not get a second one.
func TestAFailureIsASentenceWithNoCode(t *testing.T) {
	refusal := &session.Refusal{Code: "stale_version", Message: "The card changed on another screen; it has been refreshed."}
	if got, want := plainError(refusal), "The card changed on another screen; it has been refreshed"; got != want {
		t.Errorf("plainError = %q, want %q", got, want)
	}
	if got := plainError(errors.New("store: bump draft version: no such row")); strings.Contains(got, "stale_version") {
		t.Errorf("plainError invented a code: %q", got)
	}

	got := note(plainError(refusal), "Quote her exact words.")
	if strings.Contains(got, "..") {
		t.Errorf("note doubled the full stop: %q", got)
	}
	if want := "The card changed on another screen; it has been refreshed. Quote her exact words."; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

func TestPluralAndProviderWords(t *testing.T) {
	cases := map[string]string{
		plural(0, "quote", "quotes"):   "0 quotes",
		plural(1, "quote", "quotes"):   "1 quote",
		plural(2, "quote", "quotes"):   "2 quotes",
		plural(1, "match", "matches"):  "1 match",
		providerLabel("openlibrary"):   "Open Library",
		providerLabel("musicbrainz"):   "MusicBrainz",
		providerLabel("applepodcasts"): "Apple Podcasts",
		providerLabel("tmdb"):          "TMDB",
		providerLabel("url"):           "the page",
		providerLabel("something-new"): "something-new",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

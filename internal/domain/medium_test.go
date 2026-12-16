package domain

import "testing"

// The floor when the pre-read is off, slow or unsure: her own words name the medium.
func TestMediumCue(t *testing.T) {
	cases := map[string]string{
		"I read it last week":      "book",
		"just finished reading it": "book",
		"watched the film":         "film",
		"we saw the movie":         "film",
		"watched the show":         "tv",
		"played it on my switch":   "game",
		"listened to the album":    "album",
		"the podcast was good":     "podcast",
		"saw the play":             "theatre",
		"the audiobook was great":  "book",
		"this website is great":    "website",
		"the site is lovely":       "website",
		"i read this page":         "website",
	}
	for in, want := range cases {
		got, ok := MediumCue(in)
		if !ok || got != want {
			t.Errorf("MediumCue(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "watched it", "listened to it", "read about it", "finished it"} {
		if got, ok := MediumCue(in); ok {
			t.Errorf("MediumCue(%q) guessed %q", in, got)
		}
	}
}

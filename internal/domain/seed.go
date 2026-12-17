package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The seed a doorway (Harbor) hands to a new entry session is metadata only: it never holds a review, never becomes
// one of her messages and never feeds a body span (docs/slices/S24-the-harbor-link.md). These are the same bounds
// the contract names in api/openapi.yaml.
const (
	// MaxSeedTextLength is the bound on a seed's title and creator.
	MaxSeedTextLength = 300
	// MaxExternalRefLength is the bound on a namespaced ref such as harbor:<item-uuid>.
	MaxExternalRefLength = 160
)

// externalRefRE is the ref shape: a lowercase namespace of 1 to 32 characters, a colon, then 1 to 127 characters of
// the doorway's own id. It is anchored so a substring never passes for a ref.
var externalRefRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}:[A-Za-z0-9._:-]{1,127}$`)

// ValidExternalRef reports whether ref is one exact namespaced reference.
func ValidExternalRef(ref string) bool {
	return len(ref) <= MaxExternalRefLength && externalRefRE.MatchString(ref)
}

// Seed is the work metadata a doorway hands over with a browser URL seed. Every field is optional except Medium;
// a website seed needs a valid URL, and CoverURL is https only.
type Seed struct {
	Medium   string `json:"medium"`
	Title    string `json:"title,omitempty"`
	Creator  string `json:"creator,omitempty"`
	Year     int    `json:"year,omitempty"`
	URL      string `json:"url,omitempty"`
	CoverURL string `json:"cover_url,omitempty"`
	Ref      string `json:"ref,omitempty"`
}

// SessionSeed is a Seed as a session stores it, with the one bit of state the store keeps: whether the seed step
// has already been applied. A reconnect or a restart reads this and never applies the seed twice.
type SessionSeed struct {
	Seed
	Applied bool `json:"applied,omitempty"`
}

// SeedError is a seed refusal with the plain sentence the API shows. Error keeps a lowercase diagnostic form so a
// log line or a wrapped error reads like every other error; Sentence is the operator-facing copy.
type SeedError struct {
	// Sentence is the plain sentence the refusal carries, with no em dash and ending in a full stop.
	Sentence string
}

func (e *SeedError) Error() string {
	return "seed refused: " + strings.ToLower(strings.TrimSuffix(e.Sentence, "."))
}

// SeedMessage returns the plain sentence for a seed refusal, or a general sentence for anything else.
func SeedMessage(err error) string {
	var seedErr *SeedError
	if errors.As(err, &seedErr) {
		return seedErr.Sentence
	}
	return "That item could not be read."
}

func seedRefusal(sentence string) error { return &SeedError{Sentence: sentence} }

// Normalize validates a seed and returns its canonical form. It accepts only what the contract names, so a seed
// that would put an unusable value on a work is refused at the edge with a plain sentence. The error carries the
// operator-facing sentence, never an internal code.
func (s Seed) Normalize() (Seed, error) {
	medium, ok := ParseMedium(s.Medium)
	if !ok {
		return Seed{}, seedRefusal("That is not a kind of work Sepia knows.")
	}
	out := s
	out.Medium = medium
	out.Title = strings.TrimSpace(s.Title)
	out.Creator = strings.TrimSpace(s.Creator)
	if utf8.RuneCountInString(out.Title) > MaxSeedTextLength {
		return Seed{}, seedRefusal("That title is too long.")
	}
	if utf8.RuneCountInString(out.Creator) > MaxSeedTextLength {
		return Seed{}, seedRefusal("That creator is too long.")
	}
	if out.Year < 0 || out.Year > 9999 {
		return Seed{}, seedRefusal("That is not a year.")
	}
	if s.URL != "" {
		canonical, urlOK := CanonicalPageURL(strings.TrimSpace(s.URL))
		if !urlOK {
			return Seed{}, seedRefusal("That link is not a web page address Sepia can use.")
		}
		out.URL = canonical
	}
	if out.Medium == "website" && out.URL == "" {
		return Seed{}, seedRefusal("A website needs its page address.")
	}
	if s.CoverURL != "" {
		canonical, coverOK := CanonicalPageURL(strings.TrimSpace(s.CoverURL))
		if !coverOK || !strings.HasPrefix(canonical, "https://") {
			return Seed{}, seedRefusal("A cover image has to be an https link.")
		}
		out.CoverURL = canonical
	}
	if s.Ref != "" && !ValidExternalRef(s.Ref) {
		return Seed{}, seedRefusal("That reference is not one Sepia can store.")
	}
	return out, nil
}

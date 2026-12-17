package domain

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSeedNormalizeAcceptsMetadata(t *testing.T) {
	seed := Seed{
		Medium: "Website", Title: "  The Lantern Keeper ", Creator: "A. Person", Year: 2026,
		URL: "HTTPS://Example.com/page?utm_source=news&b=2#top", CoverURL: "https://cdn.example.com/og.png",
		Ref: "harbor:550e8400-e29b-41d4-a716-446655440000",
	}
	got, err := seed.Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if got.Medium != "website" {
		t.Errorf("medium = %q, want website", got.Medium)
	}
	if got.Title != "The Lantern Keeper" {
		t.Errorf("title = %q", got.Title)
	}
	if got.URL != "https://example.com/page?b=2" {
		t.Errorf("url = %q, want the canonical page URL", got.URL)
	}
	if got.Ref != seed.Ref {
		t.Errorf("ref = %q", got.Ref)
	}

	book := Seed{Medium: "book", Title: "Dune", Creator: "Frank Herbert", Year: 1965}
	if _, err := book.Normalize(); err != nil {
		t.Fatalf("a book with no url or cover should be accepted: %v", err)
	}
}

// Bad: every field outside the seed's bounds is refused, with a plain sentence naming what is wrong.
func TestSeedNormalizeRefusesBadSeeds(t *testing.T) {
	longURL := "https://example.com/" + strings.Repeat("a", MaxPageURLLength)
	cases := map[string]Seed{
		"unknown medium":            {Medium: "scroll"},
		"empty medium":              {Medium: ""},
		"title too long":            {Medium: "book", Title: strings.Repeat("a", MaxSeedTextLength+1)},
		"creator too long":          {Medium: "book", Creator: strings.Repeat("a", MaxSeedTextLength+1)},
		"negative year":             {Medium: "book", Year: -1},
		"year past the bound":       {Medium: "book", Year: 10000},
		"url not http":              {Medium: "book", URL: "ftp://example.com/book"},
		"url with credentials":      {Medium: "book", URL: "https://user:pass@example.com/book"},
		"url too long":              {Medium: "book", URL: longURL},
		"website without a url":     {Medium: "website", Title: "The Lantern Keeper"},
		"website with a bad url":    {Medium: "website", Title: "The Lantern Keeper", URL: "not a url"},
		"cover not https":           {Medium: "website", URL: "https://example.com", CoverURL: "http://example.com/og.png"},
		"cover not a url":           {Medium: "website", URL: "https://example.com", CoverURL: "og.png"},
		"cover with credentials":    {Medium: "website", URL: "https://example.com", CoverURL: "https://u:p@example.com/og.png"},
		"ref without a namespace":   {Medium: "book", Ref: "item-uuid"},
		"ref with an empty id":      {Medium: "book", Ref: "harbor:"},
		"ref with an upper case ns": {Medium: "book", Ref: "Harbor:item-1"},
		"ref with a bad character":  {Medium: "book", Ref: "harbor:item/1"},
		"ref too long":              {Medium: "book", Ref: "harbor:" + strings.Repeat("a", 128)},
	}
	for name, seed := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := seed.Normalize(); err == nil {
				t.Fatalf("seed %+v was accepted", seed)
			}
		})
	}
}

func TestValidExternalRef(t *testing.T) {
	good := []string{
		"harbor:550e8400-e29b-41d4-a716-446655440000",
		"harbor:item_1.2:3",
		"a:b",
		strings.Repeat("a", 32) + ":" + strings.Repeat("b", 127),
	}
	for _, ref := range good {
		if !ValidExternalRef(ref) {
			t.Errorf("ValidExternalRef(%q) = false, want true", ref)
		}
	}
	bad := []string{
		"", "harbor", ":item", "harbor:", "Harbor:item", "1harbor:item", "harbor:item/1",
		"harbor:item 1", "harbor:" + strings.Repeat("a", 128), strings.Repeat("a", 33) + ":b",
		"harbor:\n", " harbor:b", "harbor:b ",
	}
	for _, ref := range bad {
		if ValidExternalRef(ref) {
			t.Errorf("ValidExternalRef(%q) = true, want false", ref)
		}
	}
}

// refMatchesRules is an independent oracle for the ref shape, written out from the rules rather than sharing the
// validator's regular expression: a namespace of 1 to 32 lowercase letters, digits, underscore or dash starting with
// a letter, a colon, then 1 to 127 of A-Z, a-z, 0-9, dot, underscore, colon or dash, and 160 bytes in all.
func refMatchesRules(ref string) bool {
	if len(ref) < 3 || len(ref) > MaxExternalRefLength {
		return false
	}
	ns, id, ok := strings.Cut(ref, ":")
	if !ok || len(ns) < 1 || len(ns) > 32 || len(id) < 1 || len(id) > 127 {
		return false
	}
	if ns[0] < 'a' || ns[0] > 'z' {
		return false
	}
	for i := 1; i < len(ns); i++ {
		switch c := ns[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	for i := 0; i < len(id); i++ {
		switch c := id[i]; {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '.', c == '_', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}

func FuzzValidExternalRef(f *testing.F) {
	for _, seed := range []string{"harbor:item-1", "a:b", "", "harbor:", ":x", "harbor:/x", "A:b", "a:b\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, ref string) {
		got := ValidExternalRef(ref)
		want := refMatchesRules(ref)
		if got != want {
			t.Fatalf("ValidExternalRef(%q) = %v, want %v from the rules", ref, got, want)
		}
	})
}

func FuzzSeedNormalize(f *testing.F) {
	f.Add("website", "Title", "Creator", "https://example.com/a", "https://example.com/a.png", "harbor:1")
	f.Add("book", "", "", "http://example.com", "", "")
	f.Fuzz(func(t *testing.T, medium, title, creator, page, cover, ref string) {
		seed := Seed{Medium: medium, Title: title, Creator: creator, Year: len(title), URL: page, CoverURL: cover, Ref: ref}
		normalized, err := seed.Normalize()
		if err != nil {
			return
		}
		// Every accepted seed must be accepted again unchanged and stay inside the bounds.
		again, err := normalized.Normalize()
		if err != nil {
			t.Fatalf("an accepted seed was refused on the second pass: %v", err)
		}
		if again != normalized {
			t.Fatalf("Normalize is not idempotent: %+v then %+v", normalized, again)
		}
		if again.URL != "" && len(again.URL) > MaxPageURLLength {
			t.Fatalf("url length %d over the bound", len(again.URL))
		}
	})
}

// Fuzz: arbitrary bytes decoded as a seed JSON object either fail to decode, fail validation, or yield a seed that
// is accepted again unchanged. It must always terminate and never panic.
func FuzzSeedJSON(f *testing.F) {
	f.Add([]byte(`{"medium":"website","url":"https://example.com/a","ref":"harbor:1"}`))
	f.Add([]byte(`{"medium":"book","title":"Dune","body":"not allowed"}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"medium":`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		var seed Seed
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&seed); err != nil {
			return
		}
		normalized, err := seed.Normalize()
		if err != nil {
			return
		}
		again, err := normalized.Normalize()
		if err != nil || again != normalized {
			t.Fatalf("accepted seed did not round-trip: %+v then %+v (%v)", normalized, again, err)
		}
	})
}

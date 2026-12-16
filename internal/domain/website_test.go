package domain

import (
	"strings"
	"testing"
)

// The canonical form is the website work's identity (PLAN.md 7, docs/slices/S23-websites.md). Every rule in the plan
// has a row here, so changing one is a deliberate edit to the test too.
func TestCanonicalPageURL(t *testing.T) {
	cases := map[string]string{
		// Scheme and host are lowercased, path case is not.
		"HTTPS://Example.COM/Some/Path": "https://example.com/Some/Path",
		// Default ports go; other ports stay.
		"http://example.com:80/a":       "http://example.com/a",
		"https://example.com:443/a":     "https://example.com/a",
		"https://example.com:8443/a":    "https://example.com:8443/a",
		"https://example.com:/a":        "https://example.com/a",
		"https://[2001:DB8::1]:443/a":   "https://[2001:db8::1]/a",
		"https://[2001:DB8::1]:8443/a":  "https://[2001:db8::1]:8443/a",
		"https://example.com":           "https://example.com/",
		"https://example.com?":          "https://example.com/",
		"https://example.com#section":   "https://example.com/",
		"https://example.com/a#section": "https://example.com/a",
		// Tracking parameters are dropped, and the rest keep their order and spelling.
		"https://example.com/p?utm_source=x&a=1&utm_medium=y&b=2": "https://example.com/p?a=1&b=2",
		"https://example.com/p?UTM_Campaign=x&gclid=1&fbclid=2":   "https://example.com/p",
		"https://example.com/p?b=2&a=1&b=3":                       "https://example.com/p?b=2&a=1&b=3",
		"https://example.com/p?a=1&utm_content=x":                 "https://example.com/p?a=1",
		"https://example.com/p?a=":                                "https://example.com/p?a=",
		// Path trailing slashes are left alone: /a and /a/ can be two pages.
		"https://example.com/a/": "https://example.com/a/",
	}
	for in, want := range cases {
		got, ok := CanonicalPageURL(in)
		if !ok {
			t.Errorf("CanonicalPageURL(%q) refused; want %q", in, want)
			continue
		}
		if got != want {
			t.Errorf("CanonicalPageURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCanonicalPageURLRefusesWhatIsNotAPage(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"/relative/path",
		"example.com/page",
		"ftp://example.com/page",
		"javascript:alert(1)",
		"mailto:someone@example.com",
		"https:///no-host",
		"https://user:pass@example.com/p",
		"https://user@example.com/p",
		"https://example.com/pa th",
		"https://example.com/pa\nge",
		"https://example.com/\x00",
		"https://example.com/%zz",
		"https://example.com/" + strings.Repeat("a", 2048),
	}
	for _, in := range bad {
		if got, ok := CanonicalPageURL(in); ok {
			t.Errorf("CanonicalPageURL(%q) = %q, ok; want refused", in, got)
		}
	}
}

func TestCanonicalPageURLIsIdempotent(t *testing.T) {
	inputs := []string{
		"HTTPS://Example.COM:443/Path?utm_source=x&a=1#frag",
		"http://example.com",
		"https://[2001:DB8::1]:8443/a?b=2",
	}
	for _, in := range inputs {
		once, ok := CanonicalPageURL(in)
		if !ok {
			t.Fatalf("CanonicalPageURL(%q) refused", in)
		}
		twice, ok := CanonicalPageURL(once)
		if !ok || twice != once {
			t.Errorf("CanonicalPageURL(%q) = %q then %q, %v; want idempotent", in, once, twice, ok)
		}
	}
}

func FuzzCanonicalPageURL(f *testing.F) {
	for _, seed := range []string{
		"https://example.com/a?utm_source=x&b=2#f",
		"HTTP://Example.COM:80",
		"https://[::1]:443/",
		"not a url",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, ok := CanonicalPageURL(raw)
		if !ok {
			return
		}
		if len(got) == 0 || len(got) > 2048 {
			t.Fatalf("CanonicalPageURL(%q) = %q with length %d", raw, got, len(got))
		}
		again, againOK := CanonicalPageURL(got)
		if !againOK || again != got {
			t.Fatalf("CanonicalPageURL not idempotent on %q: %q then %q (%v)", raw, got, again, againOK)
		}
	})
}

// A page address in her own message is the one thing a website lookup gets from her words: her rating and opinion
// stay out of it. The first valid http(s) URL wins, with the trailing punctuation people type after a link.
func TestFindPageURL(t *testing.T) {
	cases := map[string]string{
		"loved this website https://Example.com/page?utm_source=x.": "https://example.com/page",
		"see (https://example.com/a), it is great":                  "https://example.com/a",
		"first http://example.com/one then https://example.com/two": "http://example.com/one",
		"no link here": "",
		"example.com is not a URL without a scheme":                   "",
		"javascript:alert(1) and https://example.com/ok":              "https://example.com/ok",
		"wow https://example.com/a?b=1!;.":                            "https://example.com/a?b=1",
		"https://? no host, then https://example.com/ok":              "https://example.com/ok",
		"loved https://en.wikipedia.org/wiki/Mercury_(planet), great": "https://en.wikipedia.org/wiki/Mercury_(planet)",
	}
	for text, want := range cases {
		got := testFindPageURL(text)
		if got != want {
			t.Errorf("FindPageURL(%q) = %q, want %q", text, got, want)
		}
	}
}

func testFindPageURL(text string) string {
	got, _ := FindPageURL(text)
	return got
}

func FuzzFindPageURL(f *testing.F) {
	for _, seed := range []string{
		"loved https://Example.COM/p?utm_source=x, 4/5",
		"no url",
		"(https://example.com/a)",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got, ok := FindPageURL(text)
		if !ok {
			return
		}
		canonical, again := CanonicalPageURL(got)
		if !again || canonical != got {
			t.Fatalf("FindPageURL(%q) = %q, which is not canonical (%q, %v)", text, got, canonical, again)
		}
	})
}

func TestPageHost(t *testing.T) {
	cases := map[string]string{
		"https://Example.com/page":     "example.com",
		"https://example.com:8443/a":   "example.com:8443",
		"https://[2001:DB8::1]:8443/a": "[2001:db8::1]:8443",
		"not a url":                    "",
		"https:///no-host":             "",
	}
	for in, want := range cases {
		if got := PageHost(in); got != want {
			t.Errorf("PageHost(%q) = %q, want %q", in, got, want)
		}
	}
}

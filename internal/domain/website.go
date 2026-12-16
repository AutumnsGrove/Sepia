package domain

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxPageURLLength is the bound on both a page URL she gives and its canonical form (docs/STANDARDS.md 4a).
const MaxPageURLLength = 2048

// trackingParams are the query parameters that never identify a page: campaign tags and click ids. The known ones are
// dropped from the canonical form so the same page reached from two places is one work.
func isTrackingParam(key string) bool {
	lower := strings.ToLower(key)
	return lower == "gclid" || lower == "fbclid" || strings.HasPrefix(lower, "utm_")
}

// CanonicalPageURL returns the form that identifies a website page as one work (PLAN.md 7). It accepts http and https
// only, lowercases the scheme and host, drops a default port, the fragment and tracking parameters, makes an empty
// path "/", and leaves everything else as written. ok is false for anything that is not a bounded, credential-free
// http(s) URL with a host.
func CanonicalPageURL(raw string) (string, bool) {
	if raw == "" || len(raw) > MaxPageURLLength || !utf8.ValidString(raw) {
		return "", false
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return "", false
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host += ":" + port
	}
	u.Scheme = scheme
	u.Host = host
	if u.Path == "" {
		u.Path = "/"
		u.RawPath = ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = stripTrackingParams(u.RawQuery)
	u.ForceQuery = false
	out := u.String()
	if len(out) == 0 || len(out) > MaxPageURLLength {
		return "", false
	}
	return out, true
}

// stripTrackingParams removes the tracking parameters from a raw query string and keeps every other parameter in
// its original order and spelling, duplicates included.
func stripTrackingParams(raw string) string {
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "&")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		key := part
		if before, _, found := strings.Cut(part, "="); found {
			key = before
		}
		decoded, err := url.QueryUnescape(key)
		if err == nil && isTrackingParam(decoded) {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&")
}

// PageHost returns the canonical host of a page URL, for the details a website work keeps. It is empty when the
// input is not a URL with a host.
func PageHost(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return ""
	}
	if strings.Contains(hostname, ":") {
		hostname = "[" + hostname + "]"
	}
	port := u.Port()
	if port != "" {
		hostname += ":" + port
	}
	return hostname
}

// pageURLRE finds an http or https address in a message. It stops at whitespace and the delimiters a link is
// usually wrapped in; trailing punctuation and unmatched closing brackets are trimmed after the match, so a
// parenthesised path like Mercury_(planet) is kept whole.
var pageURLRE = regexp.MustCompile(`(?i)https?://[^\s<>"']+`)

// FindPageURL reads the first valid http(s) page address out of her message and returns its canonical form. It
// returns false when there is none, and never invents a scheme.
func FindPageURL(text string) (string, bool) {
	for _, match := range pageURLRE.FindAllString(text, -1) {
		for _, candidate := range []string{trimURLTail(match), match} {
			if canonical, ok := CanonicalPageURL(candidate); ok {
				return canonical, true
			}
		}
	}
	return "", false
}

// trimURLTail removes the punctuation people put after a link (a full stop, comma, semicolon, colon, exclamation
// mark or question mark) and unmatched closing brackets. A closing bracket that pairs with one inside the link is
// part of it, so a path like Mercury_(planet) survives while the bracket around (https://example.com/a) goes.
func trimURLTail(raw string) string {
	out := raw
	for len(out) > 0 {
		switch out[len(out)-1] {
		case '.', ',', ';', ':', '!', '?':
			out = out[:len(out)-1]
		case ')', ']', '}':
			if !bracketUnmatched(out) {
				return out
			}
			out = out[:len(out)-1]
		default:
			return out
		}
	}
	return out
}

// bracketUnmatched reports whether the last byte of s is a closing bracket with more closings than openings in s.
func bracketUnmatched(s string) bool {
	last := s[len(s)-1]
	var open byte
	switch last {
	case ')':
		open = '('
	case ']':
		open = '['
	case '}':
		open = '{'
	default:
		return false
	}
	return strings.Count(s, string(last)) > strings.Count(s, string(open))
}

package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoadReadOrigins(t *testing.T) {
	got, err := Load([]string{"SEPIA_READ_ORIGINS=https://lepotato.taild95077.ts.net:8897"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{"https://lepotato.taild95077.ts.net:8897"}
	if !reflect.DeepEqual(got.ReadOrigins, want) {
		t.Fatalf("ReadOrigins = %v, want %v", got.ReadOrigins, want)
	}
	empty, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if len(empty.ReadOrigins) != 0 {
		t.Fatalf("ReadOrigins defaulted to %v; CORS must be off by default", empty.ReadOrigins)
	}
	off, err := Load([]string{"SEPIA_READ_ORIGINS="})
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if len(off.ReadOrigins) != 0 {
		t.Fatalf("ReadOrigins with an empty value = %v, want disabled", off.ReadOrigins)
	}
}

// Bad: an origin that is not exactly scheme://host:port stops the service at startup.
func TestLoadRejectsUnusableReadOrigins(t *testing.T) {
	cases := map[string]string{
		"wildcard":           "*",
		"wildcard host":      "https://*.example.com:8897",
		"a path":             "https://harbor.example:8897/app",
		"a trailing slash":   "https://harbor.example:8897/",
		"a query":            "https://harbor.example:8897?x=1",
		"a fragment":         "https://harbor.example:8897#x",
		"credentials":        "https://user:pass@harbor.example:8897",
		"no port":            "https://harbor.example",
		"non-canonical port": "https://harbor.example:08897",
		"no scheme":          "harbor.example:8897",
		"wrong scheme":       "ftp://harbor.example:8897",
		"unparseable":        "https://[::1",
		"blank entry":        "https://harbor.example:8897, ,https://other.example:8897",
		"a space inside":     "https://harbor example:8897",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]string{"SEPIA_READ_ORIGINS=" + value}); err == nil {
				t.Fatalf("Load accepted SEPIA_READ_ORIGINS=%q", value)
			}
		})
	}
}

func TestParseReadOriginsNormalisesCase(t *testing.T) {
	got, err := ParseReadOrigins("HTTPS://Harbor.Example:8897")
	if err != nil {
		t.Fatalf("ParseReadOrigins: %v", err)
	}
	if len(got) != 1 || got[0] != "https://harbor.example:8897" {
		t.Fatalf("origins = %v", got)
	}
}

// Fuzz: arbitrary bytes must terminate, never panic, and either be refused or yield exact origins.
func FuzzParseReadOrigins(f *testing.F) {
	for _, seed := range []string{"https://harbor.example:8897", "http://localhost:8897", "*", "https://x:1/a", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		origins, err := ParseReadOrigins(raw)
		if err != nil {
			return
		}
		for _, origin := range origins {
			rest, ok := strings.CutPrefix(origin, "http://")
			if !ok {
				rest, ok = strings.CutPrefix(origin, "https://")
			}
			if !ok {
				t.Fatalf("origin %q is not http(s)", origin)
			}
			if rest == "" || strings.ContainsAny(rest, "/?#*@ ") {
				t.Fatalf("an unsafe origin slipped through: %q", origin)
			}
		}
	})
}

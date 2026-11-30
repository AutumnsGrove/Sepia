package config

import (
	"reflect"
	"strings"
	"testing"
)

// The three routes for the only thing in S00 that reads the outside world: the environment.

func TestLoadDefaults(t *testing.T) {
	got, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if got.Addr != "127.0.0.1:8893" {
		t.Errorf("Addr = %q, want the reserved loopback address", got.Addr)
	}
	for _, want := range []string{"localhost:8893", "127.0.0.1:8893", "[::1]:8893", "lepotato.taild95077.ts.net:8893"} {
		if !contains(got.AllowedHosts, want) {
			t.Errorf("AllowedHosts %v is missing %q", got.AllowedHosts, want)
		}
	}
	if got.Dev {
		t.Error("Dev defaulted to true; the zero value must be the safe one")
	}
}

func TestLoadOverrides(t *testing.T) {
	got, err := Load([]string{
		"PATH=/usr/bin",
		"SEPIA_ADDR=127.0.0.1:9000",
		"SEPIA_ALLOWED_HOSTS=localhost:9000, box.lan:9000",
		"SEPIA_DEV=1",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Addr != "127.0.0.1:9000" {
		t.Errorf("Addr = %q", got.Addr)
	}
	if want := []string{"localhost:9000", "box.lan:9000"}; !reflect.DeepEqual(got.AllowedHosts, want) {
		t.Errorf("AllowedHosts = %v, want %v", got.AllowedHosts, want)
	}
	if !got.Dev {
		t.Error("Dev = false, want true")
	}
}

// Bad: a typo in a key must not be ignored, because the operator would then believe a setting took effect.
func TestLoadRejectsUnknownKey(t *testing.T) {
	_, err := Load([]string{"SEPIA_ADDRX=127.0.0.1:8893"})
	if err == nil {
		t.Fatal("Load accepted an unknown SEPIA_ key")
	}
	if !strings.Contains(err.Error(), "SEPIA_ADDRX") {
		t.Errorf("error %q does not name the key", err)
	}
}

// Bad: a value that cannot be used must be refused at load, not at the first request.
func TestLoadRejectsUnusableValues(t *testing.T) {
	cases := map[string][]string{
		"empty addr":        {"SEPIA_ADDR="},
		"no port":           {"SEPIA_ADDR=localhost"},
		"public interface":  {"SEPIA_ADDR=0.0.0.0:8893"},
		"empty host list":   {"SEPIA_ALLOWED_HOSTS="},
		"blank host entry":  {"SEPIA_ALLOWED_HOSTS=localhost:8893, ,box:1"},
		"not a bool":        {"SEPIA_DEV=yes"},
		"host with a path":  {"SEPIA_ALLOWED_HOSTS=http://localhost:8893"},
		"host with a slash": {"SEPIA_ALLOWED_HOSTS=localhost:8893/path"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env); err == nil {
				t.Fatalf("Load(%v) succeeded, want an error", env)
			}
		})
	}
}

// Bad: 0.0.0.0 is refused outright, because the tailnet is the whole security boundary.
func TestLoadRefusesWildcard(t *testing.T) {
	_, err := Load([]string{"SEPIA_ADDR=0.0.0.0:8893"})
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("err = %v, want a refusal that mentions loopback", err)
	}
}

// Bad: duplicate keys are ambiguous, so they are refused rather than last-one-wins.
func TestLoadRejectsDuplicateKey(t *testing.T) {
	_, err := Load([]string{"SEPIA_DEV=0", "SEPIA_DEV=1"})
	if err == nil {
		t.Fatal("Load accepted a duplicate key")
	}
}

func contains(hay []string, needle string) bool {
	for _, h := range hay {
		if strings.EqualFold(h, needle) {
			return true
		}
	}
	return false
}

// The derived origin list and the consistency check are small, but they are the seam between the two header
// checks, so they are tested rather than trusted.

func TestOriginHostsDeriveFromAllowedHosts(t *testing.T) {
	cfg := Config{AllowedHosts: []string{"localhost:8893", "box.lan:9000"}}
	got := cfg.OriginHosts()
	want := []string{
		"http://localhost:8893", "https://localhost:8893",
		"http://box.lan:9000", "https://box.lan:9000",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("OriginHosts = %v, want %v", got, want)
	}
}

func TestLoadAcceptsLocalhostAsAHostname(t *testing.T) {
	cfg, err := Load([]string{"SEPIA_ADDR=localhost:9001", "SEPIA_ALLOWED_HOSTS=localhost:9001"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "localhost:9001" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
}

func TestLoadRejectsHostsWithoutTheListenPort(t *testing.T) {
	// A health probe would be refused by our own guard, so this is a startup error, not a surprise later.
	_, err := Load([]string{"SEPIA_ADDR=127.0.0.1:9001", "SEPIA_ALLOWED_HOSTS=box.lan:9000"})
	if err == nil || !strings.Contains(err.Error(), "9001") {
		t.Fatalf("err = %v, want a refusal naming the listen port", err)
	}
}

func TestLoadAcceptsHostnamesAndIPv6(t *testing.T) {
	cfg, err := Load([]string{
		"SEPIA_ADDR=[::1]:8893",
		"SEPIA_ALLOWED_HOSTS=[::1]:8893, localhost:8893",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AllowedHosts) != 2 {
		t.Errorf("AllowedHosts = %v", cfg.AllowedHosts)
	}
}

func TestLoadRejectsMalformedEnvironment(t *testing.T) {
	if _, err := Load([]string{"NO_EQUALS_SIGN"}); err == nil {
		t.Fatal("Load accepted a malformed entry")
	}
	// A non-SEPIA_ entry that is malformed is still a malformed entry: the environment is not ours to trust.
	if _, err := Load([]string{"SEPIA_ADDR"}); err == nil {
		t.Fatal("Load accepted a key with no value")
	}
}

// A provider key and the data directory are settings like any other: read here, never logged, and absent means
// "off" rather than "broken" (docs/BUILD.md invariant 13).
func TestLoadProviderSettings(t *testing.T) {
	got, err := Load([]string{
		"SEPIA_TMDB_API_KEY=test-key", "SEPIA_DATA_DIR=/srv/sepia/data",
		"SEPIA_OPENROUTER_API_KEY=test-or-key", "SEPIA_MODEL=vendor/model-pinned",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TMDBKey != "test-key" {
		t.Errorf("TMDBKey = %q", got.TMDBKey)
	}
	if got.DataDir != "/srv/sepia/data" {
		t.Errorf("DataDir = %q", got.DataDir)
	}
	if got.OpenRouterKey != "test-or-key" {
		t.Errorf("OpenRouterKey = %q", got.OpenRouterKey)
	}
	if got.Model != "vendor/model-pinned" {
		t.Errorf("Model = %q", got.Model)
	}

	defaults, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if defaults.TMDBKey != "" {
		t.Errorf("TMDBKey defaulted to %q; a missing key must mean off", defaults.TMDBKey)
	}
	if defaults.OpenRouterKey != "" {
		t.Errorf("OpenRouterKey defaulted to %q; a missing key must mean off", defaults.OpenRouterKey)
	}
	if defaults.Model != DefaultModel {
		t.Errorf("Model = %q, want the pinned default %q", defaults.Model, DefaultModel)
	}
	if defaults.DataDir != DefaultDataDir {
		t.Errorf("DataDir = %q, want %q", defaults.DataDir, DefaultDataDir)
	}
}

// Bad: an alias would move under us, so it is a startup error. A role name without a slash is refused too, because
// it cannot name a provider's model.
func TestLoadRejectsAMovingModel(t *testing.T) {
	cases := map[string]string{
		"latest alias":     "SEPIA_MODEL=vendor/model-latest",
		"tilde alias":      "SEPIA_MODEL=~vendor/model",
		"no provider part": "SEPIA_MODEL=model",
		"empty":            "SEPIA_MODEL=",
		"with a space":     "SEPIA_MODEL=vendor/model name",
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]string{entry}); err == nil {
				t.Fatalf("Load(%q) succeeded, want a refusal", entry)
			}
		})
	}
}

func TestLoadRejectsUnusableProviderSettings(t *testing.T) {
	cases := map[string]string{
		"empty data dir":            "SEPIA_DATA_DIR=",
		"key with newline":          "SEPIA_TMDB_API_KEY=abc\ndef",
		"key with space":            "SEPIA_TMDB_API_KEY=abc def",
		"openrouter key newline":    "SEPIA_OPENROUTER_API_KEY=sk-or-abc\ndef",
		"openrouter key with space": "SEPIA_OPENROUTER_API_KEY=sk-or-abc def",
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]string{entry}); err == nil {
				t.Fatalf("Load(%q) succeeded", entry)
			}
		})
	}
}

// The update signal directory is the one setting that makes a deployment a container. Unset is the bare, offline
// story: the panel says there is no updater rather than pointing at a directory nobody mounted.
func TestLoadUpdateDir(t *testing.T) {
	bare, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if bare.UpdateDir != "" {
		t.Errorf("UpdateDir = %q, want empty for a bare deployment", bare.UpdateDir)
	}
	if got := bare.Deployment(); got != "bare" {
		t.Errorf("Deployment() = %q, want bare", got)
	}

	got, err := Load([]string{"SEPIA_UPDATE_DIR=/update-signal"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.UpdateDir != "/update-signal" {
		t.Errorf("UpdateDir = %q", got.UpdateDir)
	}
	if dep := got.Deployment(); dep != "docker" {
		t.Errorf("Deployment() = %q, want docker", dep)
	}

	// Bad: an empty value is a typo, not "bare". Otherwise a mis-mounted container looks like a bare install.
	if _, err := Load([]string{"SEPIA_UPDATE_DIR="}); err == nil {
		t.Fatal("Load accepted an empty SEPIA_UPDATE_DIR")
	}
	// Bad: a NUL byte would cut the path short somewhere below us.
	if _, err := Load([]string{"SEPIA_UPDATE_DIR=/sign\x00al"}); err == nil {
		t.Fatal("Load accepted a NUL byte in SEPIA_UPDATE_DIR")
	}
}

// Polaris is optional and has no auth of its own, so its URL is a loopback address or nothing. A missing one is
// the normal state: web lookups answer a typed off and a review still logs without details.
func TestLoadPolarisURL(t *testing.T) {
	off, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if off.PolarisURL != "" {
		t.Errorf("PolarisURL defaulted to %q; a missing URL must mean off", off.PolarisURL)
	}

	// An empty value is off, not an error: the compose file passes every key through, so a blank one is how a
	// machine without Polaris says so.
	blank, err := Load([]string{"SEPIA_POLARIS_URL="})
	if err != nil {
		t.Fatalf("Load with a blank URL: %v", err)
	}
	if blank.PolarisURL != "" {
		t.Errorf("PolarisURL = %q, want off", blank.PolarisURL)
	}

	accepted := map[string]string{
		"SEPIA_POLARIS_URL=http://127.0.0.1:8899":    "http://127.0.0.1:8899",
		"SEPIA_POLARIS_URL=http://localhost:8899/":   "http://localhost:8899",
		"SEPIA_POLARIS_URL=http://[::1]:8899":        "http://[::1]:8899",
		"SEPIA_POLARIS_URL=https://127.0.0.1:8899":   "https://127.0.0.1:8899",
		"SEPIA_POLARIS_URL=http://127.0.0.1:8899/  ": "http://127.0.0.1:8899",
	}
	for entry, want := range accepted {
		t.Run(entry, func(t *testing.T) {
			cfg, err := Load([]string{entry})
			if err != nil {
				t.Fatalf("Load(%q): %v", entry, err)
			}
			if cfg.PolarisURL != want {
				t.Errorf("PolarisURL = %q, want %q", cfg.PolarisURL, want)
			}
		})
	}
}

// Bad: anything that is not a loopback HTTP endpoint is refused at startup, because Polaris has no auth of its own
// and a public URL would hand a web-search proxy to whatever answers it.
func TestLoadRejectsAUnusablePolarisURL(t *testing.T) {
	cases := map[string]string{
		"public host":   "SEPIA_POLARIS_URL=http://example.test:8899",
		"lan address":   "SEPIA_POLARIS_URL=http://192.168.1.10:8899",
		"wildcard bind": "SEPIA_POLARIS_URL=http://0.0.0.0:8899",
		"no port":       "SEPIA_POLARIS_URL=http://127.0.0.1",
		"not a URL":     "SEPIA_POLARIS_URL=127.0.0.1:8899",
		"wrong scheme":  "SEPIA_POLARIS_URL=ftp://127.0.0.1:8899",
		"with userinfo": "SEPIA_POLARIS_URL=http://user:pass@127.0.0.1:8899",
		"with a path":   "SEPIA_POLARIS_URL=http://127.0.0.1:8899/api/ask",
		"with a query":  "SEPIA_POLARIS_URL=http://127.0.0.1:8899?x=1",
		"newline":       "SEPIA_POLARIS_URL=http://127.0.0.1:8899\nx",
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]string{entry}); err == nil {
				t.Fatalf("Load(%q) succeeded, want a refusal", entry)
			}
		})
	}
}

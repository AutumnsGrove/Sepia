package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AutumnsGrove/sepia/internal/config"
)

const harborOrigin = "https://lepotato.taild95077.ts.net:8897"

func readCORSConfig() config.Config {
	cfg := testConfig()
	cfg.ReadOrigins = []string{harborOrigin}
	return cfg
}

// Happy: a GET from the configured Harbor origin carries the CORS header and Vary: Origin.
func TestReadCORSGrantsTheConfiguredOrigin(t *testing.T) {
	h := newTestServer(t, readCORSConfig(), assets())
	rec := do(t, h, http.MethodGet, "/api/version", "localhost:8893", harborOrigin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != harborOrigin {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, harborOrigin)
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Origin") {
		t.Errorf("Vary = %q, want it to name Origin", rec.Header().Get("Vary"))
	}
	head := do(t, h, http.MethodHead, "/api/version", "localhost:8893", harborOrigin, nil)
	if got := head.Header().Get("Access-Control-Allow-Origin"); got != harborOrigin {
		t.Errorf("HEAD Access-Control-Allow-Origin = %q, want %q", got, harborOrigin)
	}
}

// Bad: an unlisted origin, a missing Origin and the literal null get no CORS header.
func TestReadCORSRefusesEveryOtherOrigin(t *testing.T) {
	h := newTestServer(t, readCORSConfig(), assets())
	for _, origin := range []string{"", "null", "https://lepotato.taild95077.ts.net:8893", "https://evil.example:8897"} {
		rec := do(t, h, http.MethodGet, "/api/version", "localhost:8893", origin, nil)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("Origin %q got Access-Control-Allow-Origin %q", origin, got)
		}
	}
}

// Bad: the allow-list never applies outside /api/ reads, never adds credentials, and a write from the Harbor origin
// is still refused by the Origin guard.
func TestReadCORSIsNarrow(t *testing.T) {
	h := newTestServer(t, readCORSConfig(), assets())
	static := do(t, h, http.MethodGet, "/", "localhost:8893", harborOrigin, nil)
	if got := static.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("a static read got Access-Control-Allow-Origin %q", got)
	}
	write := do(t, h, http.MethodPost, "/api/sessions", "localhost:8893", harborOrigin, strings.NewReader(`{"kind":"entry"}`))
	if write.Code != http.StatusForbidden {
		t.Fatalf("write status = %d, want 403 bad_origin", write.Code)
	}
	if got := write.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("a write got Access-Control-Allow-Origin %q", got)
	}
	rec := do(t, h, http.MethodGet, "/api/version", "localhost:8893", harborOrigin, nil)
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Access-Control-Allow-Credentials = %q, want none ever", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != harborOrigin {
		t.Errorf("Access-Control-Allow-Origin = %q, want the exact configured origin (never *)", got)
	}
	// A socket upgrade is a state-changing GET, so the Origin guard still refuses it.
	req := upgradeRequest("localhost:8893", harborOrigin)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Errorf("socket upgrade from Harbor = %d, want 403", rec2.Code)
	}
}

// upgradeRequest builds a WebSocket upgrade GET with a chosen Origin.
func upgradeRequest(host, origin string) *http.Request {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ws/sessions/s1", nil)
	req.Host = host
	req.Header.Set("Origin", origin)
	req.Header.Set("Connection", "upgrade")
	req.Header.Set("Upgrade", "websocket")
	return req
}

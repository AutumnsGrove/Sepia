package world

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// startFake mounts a fake that was built by hand, which is what Polaris needs: its own constructor, then a listener.
func startFake(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// The fake Polaris is what every web-fallback test drives, so the fake itself is tested: what it records, what it
// answers, and that a fault on the ask route is a fault like any other.

func polarisClock() *FixedClock {
	return NewFixedClock(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
}

func postAsk(t *testing.T, url, body string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/ask", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return (&http.Client{Timeout: 2 * time.Second}).Do(req)
}

func TestPolarisRecordsTheAskAndAnswers(t *testing.T) {
	fake := NewPolaris(polarisClock())
	srv := startFake(t, fake)

	fake.SetAnswer(PolarisAnswer{
		ThreadID: "thread-1",
		Answer:   `{"title": "The Lantern Keeper"}`,
		CostUSD:  0.01,
		Citations: []PolarisCitation{
			{Title: "Archive", URL: "https://archive.example.test/lantern"},
		},
	})

	ask := PolarisAsk{Content: "Which play?", Source: "sepia", QuickMode: true, Anonymous: true}
	body, err := json.Marshal(ask)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postAsk(t, srv.URL, string(body))
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var reply PolarisAnswer
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatalf("the answer is not the configured one: %v", err)
	}
	if reply.ThreadID != "thread-1" || reply.CostUSD != 0.01 || len(reply.Citations) != 1 {
		t.Errorf("answer = %+v, want the configured thread, cost and citation", reply)
	}

	asks := fake.Asks()
	if len(asks) != 1 {
		t.Fatalf("recorded %d asks, want one", len(asks))
	}
	if asks[0] != ask {
		t.Errorf("recorded %+v, want %+v", asks[0], ask)
	}
	if last := fake.LastAsk(); last.Content != "Which play?" {
		t.Errorf("LastAsk = %+v", last)
	}
	if prompts := fake.Prompts(); len(prompts) != 1 || prompts[0] != "Which play?" {
		t.Errorf("Prompts = %v", prompts)
	}
}

func TestPolarisWithoutAnAnswerStillRecords(t *testing.T) {
	fake := NewPolaris(polarisClock())
	srv := startFake(t, fake)

	resp, err := postAsk(t, srv.URL, `{"content":"anything"}`)
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Unconfigured answers the echo, which is not a Polaris answer but is not a crash either: a test that forgot
	// SetAnswer should see that, not a hang.
	raw, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(raw, []byte("polaris")) {
		t.Errorf("body = %q, want the fake's own echo", raw)
	}
	if len(fake.Asks()) != 1 {
		t.Errorf("the ask was not recorded")
	}
	if last := fake.LastAsk(); last.Content != "anything" {
		t.Errorf("LastAsk = %+v", last)
	}
	if len(fake.Prompts()) != 1 {
		t.Errorf("Prompts = %v", fake.Prompts())
	}
}

func TestPolarisForgetsAMalformedBody(t *testing.T) {
	fake := NewPolaris(polarisClock())
	srv := startFake(t, fake)

	resp, err := postAsk(t, srv.URL, `{"content": not json`)
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	// A body that is not an ask is not recorded as one, so a test cannot read a half-decoded prompt as a real one.
	if len(fake.Asks()) != 0 {
		t.Errorf("recorded %+v, want nothing", fake.Asks())
	}
	if fake.LastAsk() != (PolarisAsk{}) {
		t.Errorf("LastAsk = %+v, want the zero ask", fake.LastAsk())
	}
}

func TestPolarisFaultsOnTheAskRoute(t *testing.T) {
	fake := NewPolaris(polarisClock())
	srv := startFake(t, fake)
	fake.SetFault("/api/ask", FaultError)

	resp, err := postAsk(t, srv.URL, `{"content":"anything"}`)
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want the fault's 503", resp.StatusCode)
	}
	// The ask is recorded even when it failed: a test asks "what did we send" during an outage too.
	if len(fake.Asks()) != 1 {
		t.Errorf("a failed ask was not recorded")
	}
}

func TestPolarisHealthIsTheFakesOwnAnswer(t *testing.T) {
	fake := NewPolaris(polarisClock())
	srv := startFake(t, fake)

	resp, err := get(t, srv.URL+"/healthz")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), `"status":"ok"`) {
		t.Errorf("health body = %q", raw)
	}
}

func TestNothingListeningRefuses(t *testing.T) {
	url := NothingListening()
	if url == "" {
		t.Fatal("no URL came back")
	}
	resp, err := postAsk(t, url, `{"content":"anything"}`)
	if err == nil {
		_ = resp.Body.Close()
		t.Error("a closed port accepted a request")
	}
}

func TestScriptSamplePolarisAnswersWithItsOwnOrigin(t *testing.T) {
	fake := NewPolaris(polarisClock())
	ScriptSamplePolaris(fake, "http://127.0.0.1:9999")

	body, _, ok := fake.body("/api/ask")
	if !ok {
		t.Fatal("the sample set no answer")
	}
	if !bytes.Contains(body, []byte("The Lantern Keeper")) {
		t.Errorf("answer = %s, want the invented record", body)
	}
	if !bytes.Contains(body, []byte("http://127.0.0.1:9999/cover.png")) {
		t.Errorf("answer = %s, want the cover on the fake's own origin", body)
	}
	if _, _, ok := fake.body("/cover.png"); !ok {
		t.Error("the sample serves no cover, so a web cover would fall back to the placeholder in dev")
	}
	if _, _, ok := fake.body("/lantern"); !ok {
		t.Error("the sample serves no cited page")
	}
	if _, _, ok := fake.body("/lantern/credits"); !ok {
		t.Error("the sample serves no credits page")
	}
}

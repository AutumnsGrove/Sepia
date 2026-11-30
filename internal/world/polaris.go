package world

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
)

// Polaris is the fake web-lookup service: one ask route, a recorder that keeps the prompt, and the same fault
// vocabulary every other fake has.
//
// It keeps request bodies, which the shared Service recorder deliberately does not (a recorder must never become a
// copy of the operator's review text). This one has to: the whole privacy rule of a structured Polaris call is
// "the prompt carries only a title, a creator and a medium", and the only way to assert that is to read what was
// sent. The bodies are held in memory for one test and never written anywhere.
type Polaris struct {
	*Service
	mu   sync.Mutex
	asks []PolarisAsk
}

// PolarisAsk is one recorded call: exactly the fields a caller can send.
type PolarisAsk struct {
	Content   string `json:"content"`
	Source    string `json:"source,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	QuickMode bool   `json:"quick_mode,omitempty"`
	Anonymous bool   `json:"anonymous,omitempty"`
}

// PolarisCitation is one source the fake cites.
type PolarisCitation struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	SiteName string `json:"site_name,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// PolarisAnswer is the whole reply the fake gives to an ask.
type PolarisAnswer struct {
	ThreadID  string            `json:"thread_id"`
	Answer    string            `json:"answer"`
	Citations []PolarisCitation `json:"citations"`
	CostUSD   float64           `json:"cost_usd"`
	Duration  int64             `json:"duration_ms,omitempty"`
}

// NewPolaris builds the fake with a fixed clock when the caller gives none. It is mounted with
// httptest.NewServer, like every other fake.
func NewPolaris(clock Clock) *Polaris {
	p := &Polaris{Service: NewService("polaris", clock)}
	p.SetBody("/healthz", []byte(`{"status":"ok","version":"fake"}`))
	return p
}

// SetAnswer is what the next asks are answered with, as the real service answers: one JSON object carrying the
// thread, the answer text, the citations and the cost.
func (p *Polaris) SetAnswer(a PolarisAnswer) {
	if a.ThreadID == "" {
		a.ThreadID = "polaris-thread-1"
	}
	body, err := json.Marshal(a)
	if err != nil {
		panic("world: polaris answer is not encodable: " + err.Error())
	}
	p.SetBody("/api/ask", body)
}

// Asks returns every ask the fake received, oldest first.
func (p *Polaris) Asks() []PolarisAsk {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]PolarisAsk, len(p.asks))
	copy(out, p.asks)
	return out
}

// LastAsk returns the most recent ask, or a zero one.
func (p *Polaris) LastAsk() PolarisAsk {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.asks) == 0 {
		return PolarisAsk{}
	}
	return p.asks[len(p.asks)-1]
}

// Prompts is every prompt the fake was sent, which is what the privacy tests read.
func (p *Polaris) Prompts() []string {
	asks := p.Asks()
	out := make([]string, len(asks))
	for i, ask := range asks {
		out[i] = ask.Content
	}
	return out
}

// ServeHTTP records an ask and then behaves, or misbehaves, exactly like every other fake.
func (p *Polaris) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/ask" {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var ask PolarisAsk
		if err := json.Unmarshal(body, &ask); err == nil {
			p.mu.Lock()
			p.asks = append(p.asks, ask)
			p.mu.Unlock()
		}
	}
	p.Service.ServeHTTP(w, r)
}

// NothingListening is a URL that refuses every connection: the "Polaris is not installed" and "its container is
// down" cases are the same failure, and this produces it deterministically by closing the listener before the URL
// is handed out.
func NothingListening() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	return url
}

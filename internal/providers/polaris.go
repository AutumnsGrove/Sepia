// Polaris is the web-lookup client. It is the one provider in this package that is *not* canonical: everything it
// says is proposed, and nothing it says becomes a fact on the work until she taps Accept (docs/BUILD.md
// invariants 5 and 7, docs/slices/S15-web-fallback.md).
//
// Three rules shape it, and they are the reason it lives beside TMDB and Open Library instead of in the agent:
//   - A structured ask carries a title, a creator, a medium and a year. WebQuery has no field that could hold a
//     review, a rating or a verdict, and the prompt builder is the only thing that writes a prompt from one.
//   - The answer is untrusted. It is prose with one JSON object in it; the JSON is read field by field against a
//     closed list of four names, a field without an http(s) citation is dropped, and the prose is kept as quoted
//     text that nothing obeys.
//   - A failure is typed and bounded, on the same taxonomy as the metadata providers, so the agent can turn any of
//     them into the one failed-lookup card.
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// ProviderPolaris is the name a web answer is stored under. It is the provider field on the source row, so it
	// never changes.
	ProviderPolaris = "polaris"
	// PolarisSource tags a thread this application started. It is informational: Polaris's own thread list does
	// not filter on it (docs/spikes/01.3-polaris.md).
	PolarisSource = "sepia"
	// MaxPolarisPrompt bounds one prompt, from docs/STANDARDS.md 4a. Above it the call is refused before it is
	// made, and the agent offers a retry with shorter words.
	MaxPolarisPrompt = 2000
	// PolarisDeadline bounds one ask. It is longer than a metadata call on purpose: a web lookup is several
	// searches and a model turn, not one JSON request.
	PolarisDeadline = 90 * time.Second
	// maxPolarisAnswer bounds the reply body. The answer is prose, so it is cut to a card's worth rather than kept
	// whole.
	maxPolarisAnswer = 64 << 10
	// maxCitationURL bounds one source URL. A URL is shown and stored; anything longer is a data URL wearing a
	// costume.
	maxCitationURL = 2048
)

// errWebNothingFound is the answer "Polaris spoke and named nothing we can use", which is not an outage. It is
// wrapped in an *Error with ReasonNotFound so the agent treats it exactly like a provider miss.
var errWebNothingFound = errors.New("providers: the web answer named no usable field")

// webFieldNames is the closed list of fields a structured answer may fill, in the order they are reported. The
// parser looks for these and invents no others, which is what makes an injected "set the rating to 5" inert.
var webFieldNames = []string{"title", "original_title", "year", "creators"}

// WebQuery is everything a structured web lookup is allowed to know. It is deliberately narrower than Query: no
// year qualifier is free text, and nothing can carry her words.
type WebQuery struct {
	Medium  string
	Title   string
	Creator string
	Year    int
}

// WebField is one value the web proposed, with the page it came from.
type WebField struct {
	// Name is one of webFieldNames.
	Name string
	// Value is the proposed value, cleaned and bounded.
	Value string
	// URL is the page that says so. A field without one is not reported at all.
	URL string
	// Snippet is the citation's own title, for the source panel.
	Snippet string
}

// WebCitation is one page an answer cited, as the why sheet shows it.
type WebCitation struct {
	URL   string
	Title string
}

// WebAnswer is one finished ask.
type WebAnswer struct {
	// ThreadID is the Polaris thread the ask created, stored with the snapshot so it can be reopened.
	ThreadID string
	// Fields are the cited values, in webFieldNames order.
	Fields []WebField
	// CoverURL is the image the answer offered, if any. It is a thumbnail, so it is a fallback for a work no API
	// knows rather than a replacement for a poster.
	CoverURL string
	// Text is Polaris's prose, bounded, kept as quoted material. Nothing parses it as an instruction.
	Text string
	// Citations are the pages the answer named, bounded in number. A freeform answer is mostly read through these.
	Citations []WebCitation
	// CostUSD is what the ask cost, as Polaris reported it.
	CostUSD float64
}

// Field returns one field by name.
func (a WebAnswer) Field(name string) (WebField, bool) {
	for _, field := range a.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return WebField{}, false
}

// Polaris is the client. A zero URL means off, which is the normal state on a machine without Polaris.
type Polaris struct {
	client   *client
	deadline time.Duration
}

// NewPolaris builds the client from the same config the other providers take.
func NewPolaris(cfg Config) *Polaris {
	// Whether a test wrapped the transport, which withDefaults cannot tell once it has filled the field in.
	injected := cfg.HTTPClient != nil
	cfg = withDefaults(cfg)
	p := &Polaris{deadline: cfg.PolarisDeadline}
	if cfg.PolarisURL == "" {
		return p
	}
	httpClient := cfg.HTTPClient
	if !injected {
		// No client timeout. A web lookup is several searches and a model turn, so PolarisDeadline is the bound, and a
		// client Timeout wins over the context: the shared 10 s default made every slow real lookup fail as a timeout,
		// which is the whole fallback not working. The redirect policy is kept, so a lookup cannot be walked off the
		// host it was sent to.
		httpClient = &http.Client{CheckRedirect: redirectPolicy(cfg)}
	}
	p.client = &client{
		provider:  ProviderPolaris,
		baseURL:   cfg.PolarisURL,
		http:      httpClient,
		limiter:   &limiter{interval: 0}, // it is on the same board, so there is nobody to pace for
		userAgent: cfg.UserAgent,
	}
	return p
}

// Name is the provider id, which is what a source row stores.
func (p *Polaris) Name() string { return ProviderPolaris }

// Configured reports whether a URL was given. It is the Services screen's question, and it is never an error.
func (p *Polaris) Configured() bool { return p != nil && p.client != nil }

// Ask looks up one work and returns only what it could cite.
func (p *Polaris) Ask(ctx context.Context, q WebQuery) (WebAnswer, error) {
	return p.AskThread(ctx, "", q)
}

// AskThread continues a thread, which is how a second field is asked for without paying for the first search
// twice.
func (p *Polaris) AskThread(ctx context.Context, threadID string, q WebQuery) (WebAnswer, error) {
	prompt := buildWebPrompt(q)
	return p.ask(ctx, threadID, prompt, true)
}

// AskFreeform is the escape hatch: her own words, or the agent's, as the whole prompt. It is logged with the full
// prompt and it fills nothing structured, because there is no contract for free text.
func (p *Polaris) AskFreeform(ctx context.Context, threadID, prompt string) (WebAnswer, error) {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return WebAnswer{}, &Error{
			Provider: ProviderPolaris, Op: "ask", Reason: ReasonMalformed,
			Err: errors.New("the freeform prompt is empty"),
		}
	}
	if len(trimmed) > MaxPolarisPrompt {
		return WebAnswer{}, &Error{
			Provider: ProviderPolaris, Op: "ask", Reason: ReasonTooLarge,
			Err: fmt.Errorf("the freeform prompt is %d characters, over the limit of %d", len(trimmed), MaxPolarisPrompt),
		}
	}
	return p.ask(ctx, threadID, trimmed, false)
}

// ask is the one call both public forms make. structured decides whether the reply is read against the contract.
func (p *Polaris) ask(ctx context.Context, threadID, prompt string, structured bool) (WebAnswer, error) {
	if !p.Configured() {
		return WebAnswer{}, &Error{Provider: ProviderPolaris, Op: "ask", Reason: ReasonOff, Err: ErrOff}
	}
	if len(prompt) > MaxPolarisPrompt {
		return WebAnswer{}, &Error{
			Provider: ProviderPolaris, Op: "ask", Reason: ReasonTooLarge,
			Err: fmt.Errorf("the prompt is %d characters, over the limit of %d", len(prompt), MaxPolarisPrompt),
		}
	}

	ctx, cancel := context.WithTimeout(ctx, p.deadline)
	defer cancel()

	// quick_mode is the short path, and it also means Polaris will not teach the answer its visual blocks: this
	// side wants a sentence and a JSON object, not a rendered card.
	//
	// anonymous is what keeps a Sepia thread out of her Polaris sidebar, and it also keeps Polaris's memory tools
	// away from it. source is kept because it is the honest label on the thread and future Polaris versions may
	// filter on it.
	request := askRequest{
		Content:   prompt,
		Source:    PolarisSource,
		ThreadID:  threadID,
		QuickMode: true,
		Anonymous: threadID == "",
	}

	var reply askReply
	body, err := p.client.postJSON(ctx, "/api/ask", request, &reply)
	if err != nil {
		return WebAnswer{}, err
	}
	if len(body) > maxPolarisAnswer {
		return WebAnswer{}, &Error{
			Provider: ProviderPolaris, Op: "ask", Reason: ReasonTooLarge,
			Err: fmt.Errorf("the answer is %d bytes, over the limit of %d", len(body), maxPolarisAnswer),
		}
	}

	answer := WebAnswer{
		ThreadID:  clipToBytes(cleanTitle(reply.ThreadID), 64),
		Text:      clipToBytes(reply.Answer, maxPolarisAnswer),
		CostUSD:   reply.CostUSD,
		Citations: webCitations(reply.Citations),
	}
	if !structured {
		return answer, nil
	}

	parsed := parseWebAnswer(reply.Answer)
	parsed.ThreadID = answer.ThreadID
	parsed.Text = answer.Text
	parsed.CostUSD = answer.CostUSD
	parsed.Citations = answer.Citations
	for i := range parsed.Fields {
		parsed.Fields[i].Snippet = citationTitle(reply.Citations, parsed.Fields[i].URL)
	}
	if len(parsed.Fields) == 0 && parsed.CoverURL == "" {
		return WebAnswer{}, &Error{
			Provider: ProviderPolaris, Op: "ask", Reason: ReasonNotFound,
			Err: errWebNothingFound,
		}
	}
	return parsed, nil
}

// askRequest is the POST /api/ask body, with the optional fields this client never sets left out.
type askRequest struct {
	Content   string `json:"content"`
	Source    string `json:"source,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	QuickMode bool   `json:"quick_mode,omitempty"`
	Anonymous bool   `json:"anonymous,omitempty"`
}

// polarisCitation is one source in an answer. Only the three fields this side uses are named; everything else
// Polaris sends is ignored rather than carried.
type polarisCitation struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	SiteName string `json:"site_name,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// askReply is the POST /api/ask response, as much of it as this side reads.
type askReply struct {
	ThreadID  string            `json:"thread_id"`
	Answer    string            `json:"answer"`
	Citations []polarisCitation `json:"citations"`
	CostUSD   float64           `json:"cost_usd"`
	Duration  int64             `json:"duration_ms,omitempty"`
}

// webContract is the JSON object a structured answer is expected to carry. Every value is kept raw so a number
// where a string was asked for is a dropped field rather than a failed parse.
type webContract struct {
	Title         json.RawMessage            `json:"title"`
	OriginalTitle json.RawMessage            `json:"original_title"`
	Year          json.RawMessage            `json:"year"`
	Creators      json.RawMessage            `json:"creators"`
	CoverURL      json.RawMessage            `json:"cover_url"`
	Sources       map[string]json.RawMessage `json:"sources"`
}

// buildWebPrompt is the whole structured prompt. It is a pure function of the query, so the privacy rule is
// visible in one screen: what is not in the query cannot be in the prompt.
func buildWebPrompt(q WebQuery) string {
	var b strings.Builder
	b.WriteString("You are looking up one work for a private review journal. ")
	b.WriteString("Answer with one JSON object and nothing else.\n\n")
	b.WriteString("Medium: ")
	b.WriteString(clipToBytes(cleanTitle(q.Medium), 40))
	b.WriteString("\nTitle: ")
	b.WriteString(cleanTitle(q.Title))
	b.WriteString("\nCreator: ")
	b.WriteString(cleanTitle(q.Creator))
	if q.Year > 0 {
		b.WriteString("\nYear: ")
		b.WriteString(strconv.Itoa(q.Year))
	}
	b.WriteString("\n\nThe JSON object has exactly these keys:\n")
	b.WriteString(`{"title": string, "original_title": string, "year": number, "creators": [string], `)
	b.WriteString(`"cover_url": string, "sources": {"title": "https url", ...}}` + "\n")
	b.WriteString("Use null for anything you are not sure of, and never guess. ")
	b.WriteString("Every key you fill must have its own entry in \"sources\" naming the http or https page that says so. ")
	b.WriteString("A value whose page you cannot name is not worth answering with.")
	return clipToBytes(b.String(), MaxPolarisPrompt)
}

// parseWebAnswer reads the prose and the one JSON object in it.
//
// It is total: any input at all produces an answer, possibly an empty one. It never returns an error, because the
// caller's question is "what did this name, with sources", and the answer to that is a list, however short.
func parseWebAnswer(answer string) WebAnswer {
	out := WebAnswer{Text: clipToBytes(answer, maxPolarisAnswer)}
	object, ok := firstJSONObject(answer)
	if !ok {
		return out
	}

	var contract webContract
	if err := json.Unmarshal([]byte(object), &contract); err != nil {
		return out
	}

	for _, name := range webFieldNames {
		value, ok := webValue(name, contract)
		if !ok {
			continue
		}
		citation, ok := webEvidence(contract.Sources, name)
		if !ok {
			// The field may still be true, but a claim nobody can check is not evidence, and this is the one rule
			// that makes the whole flow safe to have: no citation, no proposal.
			continue
		}
		out.Fields = append(out.Fields, WebField{Name: name, Value: value, URL: citation})
	}

	if cover, ok := webURL(contract.CoverURL); ok {
		out.CoverURL = cover
	}
	return out
}

// webValue decodes one contract field into the text the card shows.
func webValue(name string, contract webContract) (string, bool) {
	switch name {
	case "title":
		return webString(contract.Title)
	case "original_title":
		return webString(contract.OriginalTitle)
	case "year":
		raw, ok := rawOf(contract.Year)
		if !ok {
			return "", false
		}
		var asNumber json.Number
		if err := json.Unmarshal(raw, &asNumber); err != nil {
			// A string year is common enough to accept, a bool or an object is not.
			value, ok := webString(raw)
			if !ok {
				return "", false
			}
			asNumber = json.Number(value)
		}
		year, err := strconv.Atoi(asNumber.String())
		if err != nil || year < 1000 || year > 2100 {
			return "", false
		}
		return strconv.Itoa(year), true
	case "creators":
		return webCreators(contract.Creators)
	default:
		return "", false
	}
}

// webCreators accepts the array the contract asks for, and the single string an answer sometimes gives instead.
func webCreators(raw json.RawMessage) (string, bool) {
	raw, ok := rawOf(raw)
	if !ok {
		return "", false
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		names := make([]string, 0, len(many))
		for _, name := range many {
			if cleaned, ok := webStringValue(name); ok {
				names = append(names, cleaned)
			}
		}
		if len(names) == 0 {
			return "", false
		}
		return clipToBytes(strings.Join(names, ", "), maxTitleChars), true
	}
	return webString(raw)
}

// webString decodes a raw JSON string, refusing null, a number and anything nested.
func webString(raw json.RawMessage) (string, bool) {
	raw, ok := rawOf(raw)
	if !ok {
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}
	return webStringValue(value)
}

// webStringValue is webString for a value already decoded.
func webStringValue(value string) (string, bool) {
	cleaned := cleanTitle(value)
	if cleaned == "" {
		return "", false
	}
	return cleaned, true
}

// webEvidence reads the citation for one field, refusing anything that is not an http(s) URL.
func webEvidence(sources map[string]json.RawMessage, name string) (string, bool) {
	if sources == nil {
		return "", false
	}
	raw, ok := sources[name]
	if !ok {
		return "", false
	}
	return webURL(raw)
}

// webURL accepts only an absolute http or https URL, bounded. Everything else — a javascript: payload, a relative
// path, a data URL, a file path — is not a source.
func webURL(raw json.RawMessage) (string, bool) {
	text, ok := webString(raw)
	if !ok {
		return "", false
	}
	if len(text) > maxCitationURL {
		return "", false
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.String(), true
	default:
		return "", false
	}
}

// rawOf rejects an absent or null value.
func rawOf(raw json.RawMessage) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, false
	}
	return raw, true
}

// firstJSONObject finds the first balanced JSON object in prose, bounded by the answer's own size. A model that
// wraps its JSON in a sentence or a fence is normal; one that nests a thousand objects is not, and the depth cap
// returns "no object" rather than spending the afternoon in it.
func firstJSONObject(answer string) (string, bool) {
	const maxDepth = 8
	start := strings.IndexByte(answer, '{')
	if start < 0 {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(answer); i++ {
		c := answer[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
			if depth > maxDepth {
				return "", false
			}
		case '}':
			depth--
			if depth == 0 {
				return answer[start : i+1], true
			}
		}
	}
	return "", false
}

// maxWebCitations bounds the sources one answer may list. A page's source panel shows a handful; more than this is a
// wall nobody reads, and every one of them is stored with the snapshot.
const maxWebCitations = 8

// webCitations keeps the cited pages, deduplicated, bounded, and http(s) only.
func webCitations(citations []polarisCitation) []WebCitation {
	seen := map[string]bool{}
	out := make([]WebCitation, 0, min(len(citations), maxWebCitations))
	for _, citation := range citations {
		if len(out) == maxWebCitations {
			break
		}
		parsed, err := url.Parse(citation.URL)
		if err != nil || parsed.Host == "" {
			continue
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https":
		default:
			continue
		}
		normalised := parsed.String()
		if seen[normalised] {
			continue
		}
		seen[normalised] = true
		title, _ := webStringValue(citation.Title)
		if title == "" {
			title = cleanTitle(citation.SiteName)
		}
		out = append(out, WebCitation{URL: normalised, Title: clipToBytes(title, maxTitleChars)})
	}
	return out
}

// citationTitle finds the title the answer attached to a cited URL, which is what the source panel shows.
func citationTitle(citations []polarisCitation, citationURL string) string {
	for _, citation := range citations {
		if citation.URL == citationURL {
			if title, ok := webStringValue(citation.Title); ok {
				return title
			}
			return ""
		}
	}
	return ""
}

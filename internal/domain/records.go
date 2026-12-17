package domain

import (
	"encoding/json"
	"time"
)

// The remaining shapes the data layer stores. They live here because they are plain data about a review, and the
// store, the session engine and the exporter all have to agree on them.

// AnswerType is the shape of an answer.
type AnswerType string

const (
	// AnswerTags is a set of descriptor chips, stored by stable value.
	AnswerTags AnswerType = "tags"
	// AnswerChoice is one of a question's options.
	AnswerChoice AnswerType = "choice"
	// AnswerText is a short free-text answer.
	AnswerText AnswerType = "short_text"
)

// Answer is one blank the agent asked about. The prompt is stored with the answer on purpose: the question set will
// change, and an old review must still make sense (PLAN.md 6).
type Answer struct {
	ID         string     `json:"id"`
	EntryID    string     `json:"entry_id"`
	QuestionID string     `json:"question_id"`
	Category   string     `json:"category,omitempty"`
	Prompt     string     `json:"prompt"`
	Type       AnswerType `json:"answer_type"`
	Values     []string   `json:"values"`
	Skipped    bool       `json:"skipped"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Tag is a genre from a provider or a tag she added herself. The descriptor chips she picked are answers, not tags
// (docs/ENTRY_CARD.md 1).
type Tag struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// Revision is one previous version of an entry, kept forever and never changed.
type Revision struct {
	ID        string    `json:"id"`
	EntryID   string    `json:"entry_id"`
	Number    int       `json:"revision"`
	Snapshot  Entry     `json:"snapshot"`
	CreatedAt time.Time `json:"created_at"`
}

// SessionKind is what a session is for.
type SessionKind string

const (
	// SessionEntry is one short session per entry.
	SessionEntry SessionKind = "entry"
	// SessionGeneral is the library chat.
	SessionGeneral SessionKind = "general"
)

// SessionState is where a session is in its life.
type SessionState string

const (
	// SessionActive is a session that may still be resumed.
	SessionActive SessionState = "active"
	// SessionSaved is a session whose entry was confirmed.
	SessionSaved SessionState = "saved"
	// SessionDiscarded is a session whose draft was thrown away.
	SessionDiscarded SessionState = "discarded"
)

// Session is the app's own conversation. Nova's sessions are not importable, so this is ours to store and resume
// (PLAN.md 2).
type Session struct {
	ID      string       `json:"id"`
	Kind    SessionKind  `json:"kind"`
	Title   string       `json:"title,omitempty"`
	EntryID string       `json:"entry_id,omitempty"`
	State   SessionState `json:"state"`
	// DraftVersion increments on every change to the card, in the transaction that makes the change. A client
	// edit that names an older version is rejected without changing anything (docs/PROTOCOL.md 6).
	DraftVersion int             `json:"draft_version"`
	Messages     json.RawMessage `json:"messages,omitempty"`
	// Seed is the validated work metadata a doorway opened this session with, and whether it has been applied.
	Seed      SessionSeed `json:"seed,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// ResolvedBy says who answered an interaction.
type ResolvedBy string

const (
	// ResolvedByUser is her tap.
	ResolvedByUser ResolvedBy = "user"
	// ResolvedByServer is the service withdrawing a question that no longer applies.
	ResolvedByServer ResolvedBy = "server"
)

// Interaction is one question the service asked. It is written when opened, resolved once, and never deleted: the
// record of what was asked is part of the review's history.
type Interaction struct {
	ID          string          `json:"id"`
	SessionID   string          `json:"session_id"`
	Kind        string          `json:"kind"`
	Payload     json.RawMessage `json:"payload"`
	OpenedSeq   int             `json:"opened_seq"`
	OpenedAt    time.Time       `json:"opened_at"`
	ResolvedSeq *int            `json:"resolved_seq,omitempty"`
	ResolvedBy  ResolvedBy      `json:"resolved_by,omitempty"`
	Resolution  json.RawMessage `json:"resolution,omitempty"`
}

// Open reports whether the interaction is still waiting.
func (i Interaction) Open() bool { return i.ResolvedSeq == nil }

// Cost sources are nova's vocabulary for where a dollar figure came from, not Sepia's. A call's CostUSD is what it
// consumed either way; the source says whose dollars they were, so a number the provider reported is never shown as
// a spend that only a price list estimated, and an allowance is not shown as money spent.
const (
	// CostSourceProvider is a figure the provider itself reported. It is the strongest word, and real spend.
	CostSourceProvider = "provider"
	// CostSourceAllowance is a figure the provider reported as consumed from a plan's allowance.
	CostSourceAllowance = "allowance"
	// CostSourceCatalog is Sepia's own price-list estimate, because the provider reported no figure at all.
	CostSourceCatalog = "catalog"
)

// CostSummary is money a session spent, with the part a plan's allowance covered split out. Covered is part of Total,
// never in addition to it, so Spent plus Covered is the whole. Estimated is true when any of that money came from a
// price-list estimate rather than a provider's own report.
type CostSummary struct {
	Total     float64 `json:"total_usd"`
	Covered   float64 `json:"covered_usd"`
	Estimated bool    `json:"estimated,omitempty"`
}

// Spent is the money that left an account: the total minus what an allowance covered.
func (c CostSummary) Spent() float64 { return c.Total - c.Covered }

// Add sums two summaries, which is how a session's total is built from per-call rows.
func (c CostSummary) Add(other CostSummary) CostSummary {
	c.Total += other.Total
	c.Covered += other.Covered
	c.Estimated = c.Estimated || other.Estimated
	return c
}

// CostOf turns one ledger row's money into a summary, so the caller does not repeat the same three lines.
func CostOf(total, covered float64, source string) CostSummary {
	return CostSummary{Total: total, Covered: covered, Estimated: source == CostSourceCatalog}
}

// DecisionCall is one recorded decisions call: the odds, what fired, what it cost. It holds no text, so the
// ledger can never become a copy of her message (docs/BUILD.md invariant 5).
type DecisionCall struct {
	ID           string          `json:"id"`
	SessionID    string          `json:"session_id,omitempty"`
	MessageIndex int             `json:"message_index"`
	Backend      string          `json:"backend"`
	Model        string          `json:"model"`
	Odds         json.RawMessage `json:"odds"`
	Fired        []string        `json:"fired"`
	CostUSD      float64         `json:"cost_usd"`
	// AllowanceUSD is the part of CostUSD a plan's allowance paid for, and CostSource is where the figure came from.
	AllowanceUSD float64   `json:"allowance_usd,omitempty"`
	CostSource   string    `json:"cost_source,omitempty"`
	LatencyMS    int       `json:"latency_ms"`
	CreatedAt    time.Time `json:"created_at"`
}

// Cost is the row's money as a summary, which is what the "why" sheet and the running total want.
func (d DecisionCall) Cost() CostSummary { return CostOf(d.CostUSD, d.AllowanceUSD, d.CostSource) }

// TurnCall is one recorded model turn: the tokens and money it cost and how it ended. It holds no text either.
type TurnCall struct {
	ID               string  `json:"id"`
	SessionID        string  `json:"session_id,omitempty"`
	TurnIndex        int     `json:"turn_index"`
	Model            string  `json:"model"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	// AllowanceUSD is the part of CostUSD a plan's allowance paid for, and CostSource is where the figure came from.
	AllowanceUSD float64   `json:"allowance_usd,omitempty"`
	CostSource   string    `json:"cost_source,omitempty"`
	LatencyMS    int       `json:"latency_ms"`
	Reason       string    `json:"reason,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Cost is the row's money as a summary.
func (t TurnCall) Cost() CostSummary { return CostOf(t.CostUSD, t.AllowanceUSD, t.CostSource) }

// ClientMessage is one row of the idempotency ledger: the first outcome of one client_msg_id.
type ClientMessage struct {
	SessionID   string    `json:"session_id"`
	ClientMsgID string    `json:"client_msg_id"`
	Seq         int       `json:"seq"`
	Status      string    `json:"status"`
	Reason      string    `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// SessionEvent is one entry in the per-session log a reconnecting client resumes from.
type SessionEvent struct {
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	Seq       int             `json:"seq"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// Cursor is an opaque position in a list. It is never an offset: a list that shifts under a reader must not repeat or
// skip rows (docs/STANDARDS.md 4). Each list uses the keys its own order is built from, and the id always breaks the
// tie.
type Cursor struct {
	// FinishedOn is the last row's local finish date on the newest-first library. It is empty when that row had no
	// date, which is also where the undated tail of the list begins.
	FinishedOn string
	// Rating and CreatedAt are the first two keys of the rating-sorted library after CompletionRank. CreatedAt rather
	// than FinishedOn, because a saved entry may have no finish date and a cursor comparison against null skips a row.
	Rating    int
	CreatedAt string
	// CompletionRank is 1 for a finished entry and 0 for one she stopped or only wants to read. It leads the rating
	// order, because an unfinished entry has no rating to rank by and follows the rated ones instead of sitting in
	// among them at zero. Its zero is a real key, so only an empty ID means "no key at all".
	CompletionRank int
	// DeletedAt is the first key of the Deleted list, newest deletion first.
	DeletedAt string
	// ID is the last row's id, which breaks ties on every list.
	ID string
}

// Empty reports whether this is the first page.
func (c Cursor) Empty() bool { return c.ID == "" }

// LibrarySort is the order of a library page. Both orders are total, so a page can never repeat or skip a row.
type LibrarySort string

const (
	// SortNewest is finished_on descending, then id: what she finished most recently, first.
	SortNewest LibrarySort = "newest"
	// SortRating is rating_q descending, then created_at and id. A saved entry may have no finish date, so the tie
	// inside one rating is broken by when it was logged rather than by a column that can be null.
	SortRating LibrarySort = "rating"
)

// LibraryQuery is one read of the library: the filters the API exposes, and the order it asks for. It lives here
// rather than in the store so the server can name it without importing the database (docs/BUILD.md 4).
type LibraryQuery struct {
	// Medium is a provider's medium name, empty for every medium.
	Medium string
	// Favourite is nil when the list is not filtered by it, so "not set" and "only favourites" stay distinct.
	Favourite *bool
	// Work is the timeline of one work, empty for every work.
	Work string
	// ExternalRef is the doorway reference an entry was born with, empty when not filtered. It is an exact match
	// and the list's own rules still keep drafts and deleted entries out.
	ExternalRef string
	// Shelf is the completion the list is filtered to. Empty is the library proper: everything she has reviewed,
	// which is finished and abandoned but not a wish, because a wish is not a review and has no finish date to
	// group by. A named shelf shows exactly that one.
	Shelf Completion
	// RatingMin and RatingMax are the quarter-star bounds, inclusive. Zero is unset, because a stored rating is 1
	// to 20: the one value that cannot be a real rating is the one that means "no bound".
	RatingMin int
	RatingMax int
	// From and To bound the finish date, inclusive, as YYYY-MM-DD. Empty is unset. An entry with no finish date
	// is outside a date filter, because it has nothing to be inside it with.
	From string
	To   string
	Sort LibrarySort
	// Deleted switches the list from the library to the Deleted one, which holds only the soft-deleted rows.
	Deleted bool
}

// SearchQuery is one search of the library: the text she typed and the filters that narrow it. It is text rather
// than parsed terms so the store owns the one call to ParseSearchText, and a caller cannot pass FTS5 syntax by
// accident with a prebuilt expression.
type SearchQuery struct {
	Text      string
	Medium    string
	Favourite *bool
	RatingMin int
	RatingMax int
	From      string
	To        string
	Limit     int
}

// SearchHit is one entry her words found. Kind is "entry" today; the contract keeps room for a work or a past chat,
// and carries the entry and its work so a result row draws without a second request per hit.
type SearchHit struct {
	Kind    string  `json:"kind"`
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
	// Entry and Work are the row behind the hit. They are not part of the wire shape: the API sends the entry, and
	// the server renders it with wireEntryOf.
	Entry Entry `json:"-"`
	Work  Work  `json:"-"`
}

// ParseLibrarySort reads the API's sort value. An empty value is the default.

// ParseLibrarySort reads the API's sort value. An empty value is the default.
func ParseLibrarySort(raw string) (LibrarySort, bool) {
	switch LibrarySort(raw) {
	case "", SortNewest:
		return SortNewest, true
	case SortRating:
		return SortRating, true
	default:
		return "", false
	}
}

// ShelfCounts is how many entries each shelf holds. The Library's three tabs show one number each, and they are the
// shelf totals whatever the medium chip says: three counts that move as she filters would not be counts.
type ShelfCounts struct {
	Finished  int `json:"finished"`
	Abandoned int `json:"abandoned"`
	WantTo    int `json:"want_to"`
}

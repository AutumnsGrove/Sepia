# S23. Websites

## Purpose

Sepia reviews any medium, and websites have no home yet. A link saved in Harbor (or one she has in mind)
is a page she wants to say something about, and the medium list stops at `other` with no bank, no identity
and no flow. This slice makes **a single web page** a real work: a `website` medium with a canonical URL as
its identity, a question bank of its own, a proposed cover from the page's own image, and the web fallback
where there is no metadata provider.

It follows S17's checklist for a new medium, with one difference: there is no provider to choose. Websites
have no equivalent of TMDB or Open Library, so the page's URL is the identity and its facts are proposed
from the seed, the web fallback or her own edits.

## Depends on

S03 (domain), S04 (data layer), S05 (banks), S06 and S15 (the provider interface and the Polaris web
fallback), S07 and S08 (session engine and agent), S09 and S12 (contract and frontend). All are built. It can
run before or alongside S19.

## Where we start

`internal/domain/medium.go` lists `book, film, tv, game, album, podcast, theatre, other`, and the `works`
table's `CHECK` has the same list. `other` is a schema catch-all with no bank, no provider and no place in
the medium picker (`banks.Mediums()` returns the media with banks). Games and theatre already go through the
Polaris web fallback when no provider serves the medium; `log_without_details` creates a manual work when
Polaris is off or comes back empty. S17 says what counts as one work lives in [`../../PLAN.md`](../../PLAN.md)
section 7. The issue is [#105](https://github.com/AutumnsGrove/Sepia/issues/105).

## Settled

Answered by Autumn on 2026-12-16, before the slice started.

- **A single page is the work.** Not the whole site. A blog, a publication, a tool or a webcomic is not one
  work; the page she read is. Two saves of the same page are one work.
- **The canonical page URL is the work's identity.** The canonical form is a pure function in `domain`
  (`CanonicalPageURL`): http and https only, no credentials, scheme and host lowercased, default port and
  fragment dropped, empty path becomes `/`, known tracking parameters (`utm_*`, `gclid`, `fbclid`) removed,
  other query parameters left in their order, and no other rewriting. The stored work is
  `primary_provider = "url"` and `primary_id` the canonical URL, with `details_json` holding the canonical
  URL and its host. The canonical form is in `PLAN.md` 7.
- **No metadata provider.** A page typed into Sepia goes through the Polaris web fallback like a game or a
  play, or is logged as a manual work when Polaris is off or does not know it. A page handed over from
  Harbor arrives already identified by its URL (S24).
- **Cover: the page's OG image, with Polaris as the fallback.** The seed carries the page's public https OG
  image URL when Harbor has one; Sepia downloads it through the existing cover fetcher as a proposed cover.
  When it is absent or refused, the question goes to the Polaris web lookup the same way a game's does. With
  neither, the work keeps the placeholder.
- **Page facts stay proposed.** Title, creator, year and cover from the web or a seed are unverified until
  she accepts them, exactly like any other web-derived field (rule 4 / invariant 7). The URL is the work's
  identity, not an opinion.
- **The bank is written fresh and reviewed by Autumn.** `config/questions/websites.yaml` is drafted in this
  slice (categories, a few single questions, and the shared vocabularies as she cuts them), following S17's
  pattern.

## Scope

Each stage is one sitting and leaves `make check` passing.

The medium list is written out by hand in several places the contract generator does not cover; every one must
accept `website` in this slice, or the medium half-works:

- `internal/domain/medium.go` and `internal/banks/banks.go` (the bank loader's closed set; without it a
  `medium: [website]` bank fails to load);
- `config/decisions/wording.yaml` (the preamble and the `medium` check's options);
- `internal/agent/prompts/system.txt`, `tool_set_medium.txt` and `tool_media_lookup.txt`;
- `internal/agent/pipeline.go` (the medium label), `internal/agent/words.go` and its frontend mirror
  `web/src/lib/session/format.ts` (`providerText`) for the `url` provider's name, and the corpus's group list
  in `internal/agent/corpus.go`;
- `internal/server/rest.go` (the `GET /api/entries?medium=` filter) and `internal/server/wire.go`
  (`wireMedium`, which would otherwise send `website` as `other`);
- the frontend's own lists: `web/src/lib/session/format.ts` (`mediumText`), the Library's medium chips in
  `web/src/routes/library/+page.svelte`, and `web/src/lib/components/Cover.svelte` (`byMedium`);
- `api/openapi.yaml` and `api/events.schema.json`, then regenerate the Go and TypeScript contract with
  `make gen`.

1. **S23.1 Domain.** Add `website` to `domain.Mediums()`, `ParseMedium`, the medium display name ("A
   website", "Websites") and the deterministic cues ("this website", "this page", "the site") with the
   usual ambiguous phrases left out. Add `CanonicalPageURL(raw string) (string, bool)` with the exact rules
   above, bounded at 2,048 characters, rejecting control characters, credentials, non-http(s) schemes and a
   missing host. Tests are the rule table; a property asserts idempotence and that equivalent URLs land on
   one identity. Add the `url` provider display name ("the page") and the website `details_json` shape
   (`url`, `domain`). The medium label and the cues are in `domain`; `internal/agent/pipeline.go`'s
   `mediumLabel`, `internal/agent/words.go`'s `providerLabel` and its frontend mirror `providerText` in
   `web/src/lib/session/format.ts` (otherwise an accepted website card falls back to "Matched") are updated
   with them.
2. **S23.2 Data.** The next migration rebuilds `works` to allow `website` in its `CHECK` (SQLite cannot
   alter a `CHECK`; copy every row the way 0004 rebuilt `entries`, recreate indexes, keep foreign keys and
   triggers intact). Regenerate sqlc. A migration test from a populated database proves every existing work
   and entry is unchanged and a website row is accepted. Add the `website` medium to the contract's `Medium`
   enum in `api/openapi.yaml` and `api/events.schema.json`, regenerate the Go and TypeScript contract with
   `make gen`, and update the two server-side closed sets (`rest.go`'s medium filter and `wire.go`'s
   `wireMedium`); existing golden examples stay valid.
3. **S23.3 Bank, card, decisions and prompts.** Add `website` to the bank loader's `mediums` set
   (`internal/banks/banks.go`) and write `config/questions/websites.yaml` for Autumn to cut: its own
   categories, a few single questions, and the shared vocabularies it includes (adding `website` to a shared
   category's `media` list only where the bank includes it). Add `website` to `config/decisions/wording.yaml`
   (the preamble and the `medium` check's options), and to the agent's prompts (`system.txt`,
   `tool_set_medium.txt`, `tool_media_lookup.txt`), which currently list the media by hand. Add a `website`
   corpus group. The card shows the page's host and source link and the published year when known, with a
   landscape cover slot for the OG image's shape. Render the card and row at phone width, compare with the
   mockups and add frames if the layout changes.
4. **S23.4 Agent and session.** A `website` lookup runs the Polaris web lookup on its own when Polaris is
   configured, exactly like a game; a URL in her message becomes the page identity (the title is what she
   said, what the web answer gives, or the host). Polaris off or empty opens the normal `lookup_failed`
   card whose "log without details" creates a manual website work that still carries the canonical URL. The
   site source snapshot stores the page URL and the proposed fields as `unverified`. No new decision checks
   and no new interaction kind. Extend the fixture corpus.
5. **S23.5 Frontend and contract.** Update the frontend's hand-written medium and provider lists
   (`mediumText` and `providerText` in `web/src/lib/session/format.ts`, the Library's medium chips in
   `web/src/routes/library/+page.svelte`, and `byMedium` in `web/src/lib/components/Cover.svelte`), the
   Library row, the card's website facts, the entry
   page's source link and details, the openapi examples, and any copy that lists the media. Render and look
   at it on a phone viewport.
6. **S23.6 Docs.** `PLAN.md` 7 (already written with this plan), `STANDARDS.md` limits (a page URL is 2,048
   characters in and out), `slices/README.md`, and a `BUILD-LOG.md` line when built.

## Tests and exit

| Route | Cases |
|---|---|
| Happy | A message with a page URL builds an unverified website work identified by its canonical URL; her Accept tap writes the fields, she rates and confirms, and the Library's Website chip shows it |
| Happy | A page with no URL in the message goes through the Polaris web fallback and comes back as proposed fields with the page as the source |
| Happy | Two URLs that differ only by fragment, tracking parameters, host case or default port land on one work |
| Bad | A non-http(s) URL, one with credentials, a control character or over 2,048 characters is refused with a stable code and nothing is stored |
| Bad | An unserialisable or overlong `details_json` for a website is refused by the domain/schema; an unknown medium is still refused |
| Bad | A quote from the seed or the web answer can never become her body or verdict (privacy assertion against the world's request log) |
| Sad | Polaris is off or finds nothing: the lookup_failed card names the reason, and "log without details" saves a manual website work carrying the canonical URL |
| Sad | The OG image is absent or refused by the cover fetcher: the work keeps its placeholder and the review still saves |
| Fuzz | `CanonicalPageURL` over arbitrary bytes: always terminates, never panics, returns false or a bounded canonical URL |
| Property | `CanonicalPageURL` is idempotent; running it twice changes nothing |
| Visual | The website card and Library row are checked by eye against the mockups at 390 px |

## Gates

None. No live provider, no new dependency, no new threshold. The bank is drafted here and Autumn cuts it
before it ships, as S17a–c did. The operator's live check is one real website page logged on the potato.

## Open questions

- The website bank's categories and single questions: drafted fresh in S23.3 for Autumn to cut. No existing
  medium's words are copied.

## Decisions

Answered by Autumn on 2026-12-16, before the slice started.

1. **A single page is the work.** The URL is the identity, not a site's name or domain; this is what maps a
   Harbor saved link onto a Sepia work without a guess.
2. **No metadata provider.** The Polaris fallback already carries an unknown medium, so a website does not
   need a new API or key. A seeded page from Harbor does not need a lookup at all.
3. **Cover from the page's OG image, with the Polaris fallback.** The page's own preview image is what a
   reader recognises, and it is already in Harbor's saved metadata; the web fallback covers the rest.

**S23 is built (2026-12-16).** `internal/domain/website.go` holds `CanonicalPageURL`, `FindPageURL` and `PageHost`
with their rule table and fuzz targets; migration 0012 rebuilds `works` to allow `website`; the contract's
`Medium` enum and the server's medium sets include it; `config/questions/websites.yaml` ships as drafted for
Autumn to cut; the media, decisions and prompt vocabularies were updated together; a website lookup goes through
Polaris or logs a manual work carrying the canonical URL identity, with `url`/`domain` in `details_json`; and the
card, entry page, Library chip and cover show it. The mockups gained frame 02/F and the real entry page and
Library were looked at on a phone viewport. Its live check is Autumn's: log one real website page on the potato,
accept its proposed fields, and see it under Websites.

## Done when

- A real website page is logged end to end on the potato (metadata proposed and accepted, rating and words
  saved, the Library shows it under Websites) and the operator has confirmed it.
- Equivalent URLs land on one work, and the canonical-URL rules and website details have their tests and
  fuzz target.
- `make check` is green, the contract's `Medium` enum and golden examples include `website`, and `PLAN.md`,
  `STANDARDS.md`, `slices/README.md` and `BUILD-LOG.md` agree with the code.

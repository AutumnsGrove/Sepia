# S24. The Harbor link

## Purpose

Harbor saves links to books, films, videos, podcasts and pages; Sepia is where the review lives. Today the
two do not know about each other: a saved work has to be typed into Sepia again, and once the review is
written Harbor still shows only the link. This slice is Sepia's half of
[Harbor#116](https://github.com/AutumnsGrove/Harbor/issues/116) and answers
[Sepia#100](https://github.com/AutumnsGrove/Sepia/issues/100): a Harbor item hands its work metadata to a
new Sepia entry session, the saved entry remembers where it came from, and Harbor's page can read the saved
review directly. The review itself never leaves Sepia.

## Depends on

S23 (the website medium, so a saved page is a work Harbor can hand over), S04 (data layer), S09 (server and
contract), S12 (reading screens). All except S23 are built; S23 can land first or in the same release. The
Harbor side is built in Harbor#116, not here.

## Where we start

- `POST /api/sessions` takes `{kind, title?}` only; a new entry session opens with no work and waits for her
  to say something.
- `/new` already forwards `?reopen=`, `?mode=` and `?revision=` in memory and then replaces the URL with
  `/s/<id>`, so nothing typed on Home sits in browser history.
- An entry has `imported_from` (used for `fable`, an import of another app's library) but no external
  reference; there is no lookup by one.
- The server checks `Host` on every request and `Origin` on state-changing requests and the socket
  (`docs/PROTOCOL.md` 1). It sends no CORS headers, so another origin cannot read a reply in a browser.
- Harbor is served at `https://lepotato.taild95077.ts.net:8897`; Sepia at `:8893`. Both are tailnet-only.

## Settled

Answered by Autumn on 2026-12-16, before the slice started.

- **The seed travels in the browser URL.** Harbor opens Sepia `/new` with work metadata only: `medium`,
  `title`, `creator`, `year`, `url`, `cover_url` and `ref`. Nothing she wrote travels in the seed: no note,
  no review text, no summary. Sepia's access log records path only, so the seed never reaches the logs; it
  is in browser history, which already holds the Harbor link it came from. `/new` reads those parameters
  and posts them to `POST /api/sessions` as the session's `seed`; it never sends anything else from the
  query.
- **The seed is metadata, never her words.** It is stored on the session, is never inserted as one of her
  messages, and is never a source for a body span or a verdict. Nothing is saved by the seed itself: the
  confirm tap is still the only commit.
- **How a seeded session starts.** Opening it applies the seed once, without a user message. A seeded
  website becomes an unverified draft work identified by its canonical URL (title, creator, year and cover
  proposed with the page as the source, accepted by her tap). A seeded book, film, TV, game, album or
  podcast pre-fills the normal lookup so the candidate card appears and she still picks the work; when the
  lookup finds nothing the normal failure card is there. A reconnect never applies the seed a second time.
- **The saved entry remembers the ref.** The seed carries a namespaced `ref` (for Harbor,
  `harbor:<item-uuid>`). The draft and saved entry carry it as `external_ref`. It is not `imported_from`:
  the review was written in Sepia, not imported from another library. `GET /api/entries` gains an exact
  `external_ref` filter; the list's existing rules keep drafts and deleted entries out, so Harbor sees a
  review only after her confirm and stops pointing at it if she deletes it. The saved entry remains the
  single source of truth; Harbor stores no review text and no copy of the link needs to live in Harbor.
- **Harbor reads the review from its own page through a narrow read-only CORS allow-list.** A configured
  list of exact origins (`SEPIA_READ_ORIGINS`, empty by default) receives
  `Access-Control-Allow-Origin: <that origin>` and `Vary: Origin` on `GET`/`HEAD` `/api/` reads. There is no
  `*`, no credentials, no CORS on a state-changing route or the socket, and the existing Origin check on
  writes is untouched. This is the one exception to `PLAN.md` 11 rule 10, and that rule is amended in the
  same plan change. No proxy, no server-to-server call, no new secret, no change to Harbor's container
  network.
- **Harbor's action is for every saved link.** Any item with a URL gets Review in Sepia, quirks of Harbor's
  AI kind included. An item with no URL (a note, an image with none) has no work to review. It starts a
  review only; "Add to wanted" is deferred to a later change.
- **The website cover travels as a URL, not an image.** When the seed is a website and Harbor has a public
  https OG image URL, it is in `cover_url`; Sepia downloads it through the existing cover fetcher as a
  proposed cover, with the Polaris web fallback when it is absent or refused (S23).

## Scope

Each stage is one sitting and leaves `make check` passing.

1. **S24.1 Contract.** `POST /api/sessions` accepts an optional `seed` object with exactly `medium`, `title`,
   `creator`, `year`, `url`, `cover_url` and `ref` (unknown fields refused, the strict decoder as it is).
   Bounds: title and creator 300 characters each, year 0 to 9999, URL and cover URL 2,048 characters, ref
   160 characters shaped `^[a-z][a-z0-9_-]{0,31}:[A-Za-z0-9._:-]{1,127}$` (Harbor sends `harbor:<uuid>`).
   A `website` seed needs a valid `url`; `cover_url` is https only; every other field is optional except
   `medium`. `Entry` gains optional `external_ref`; `GET /api/entries` gains the `external_ref` query
   filter. Update `api/openapi.yaml`, the error codes and the golden examples.
2. **S24.2 Data.** The next migration adds `sessions.seed_json TEXT NOT NULL DEFAULT '{}'` and
   `entries.external_ref TEXT NOT NULL DEFAULT ''`, a partial index for the ref lookup, and regenerates
   sqlc. A draft born from a seeded session gets the ref, and the saved entry and its revisions keep it.
   A migration test from a populated database proves existing rows are empty-ref and unchanged, and an
   `EXPLAIN QUERY PLAN` test proves the lookup uses the index.
3. **S24.3 Session and agent.** Store the validated seed on the session at creation. Apply it once when
   the session first opens: a server-started seed step, not a fabricated user message and not an entry
   event attributed to her. For `website`, create the unverified work from the canonical URL and the
   proposed fields (cover included) and let the normal card flow run. For a provider-backed medium, run
   the normal `media_lookup` with the seed's title, creator, year and medium so the candidate card
   appears. The seed never reaches the pre-read as her text and never feeds span extraction; a test asserts
   her body cannot contain seed text. A reconnect or a restart resumes without re-applying it.
4. **S24.4 `/new` frontend.** Read `medium`, `title`, `creator`, `year`, `url`, `cover_url` and `ref` from
   the query string, drop every other parameter, and post the seed with `createSession`. An invalid seed is
   refused with its stable code and a plain sentence, and no session is created. After creation the URL is
   replaced with `/s/<id>` as today. The seeded website card opens with its proposed work and the normal
   composer; nothing is prefilled as her words.
5. **S24.5 Read-only CORS.** Add `SEPIA_READ_ORIGINS` to `config` (strict: exact `scheme://host:port`
   origins, http or https only, no path, query, fragment, credentials or `*`; a bad entry is a startup
   error; empty disables CORS). On `GET`/`HEAD` under `/api/`, when the request's `Origin` matches an entry
   exactly, set `Access-Control-Allow-Origin` and add `Vary: Origin`; never on writes or `/ws/`. No
   `Access-Control-Allow-Credentials`. Add the variable to the compose passthrough and the install notes.
   Tests cover the allowed origin, an unlisted one, a missing origin, `null`, a wildcard config and a write
   from the Harbor origin still refused by the Origin guard.
6. **S24.6 Docs and companion.** Update `PLAN.md` (2, 6, 7, 9, 11), `PROTOCOL.md` 1 (session seed and the
   read-only CORS exception), `ENTRY_CARD.md` 5 (seeded proposed fields), `STANDARDS.md` limits and
   config, `slices/README.md`, and a `BUILD-LOG.md` line when built. Harbor#116 carries the Harbor side:
   the action on every saved link, the review strip fetched from the browser by the ref and entry id,
   calm states for no review yet and Sepia unreachable, and a link to `/entry/<id>`. No link storage or
   schema change is needed in Harbor.

## Tests and exit

| Route | Cases |
|---|---|
| Happy | A seeded website from `/new` opens as an unverified work with its canonical URL as identity; she confirms an entry, `external_ref` is stored, and `GET /api/entries?external_ref=harbor:...` returns it |
| Happy | A seeded book pre-fills the lookup, she picks a candidate, saves, and the ref lookup finds the saved entry; an edit keeps the ref |
| Happy | A GET from the configured Harbor origin gets the entry with `Access-Control-Allow-Origin` and `Vary: Origin`; a GET with no Origin or another origin gets no CORS header |
| Bad | An unknown seed field, an oversized title or URL, a bad year, a non-http page URL, a cover URL that is not https, or a ref without a namespace is refused with a stable code and no session starts |
| Bad | A malformed `external_ref` filter is a 400, not an empty list; the strict seed decoder never accepts a review-text field |
| Bad | `SEPIA_READ_ORIGINS=*`, an origin with a path, or an unparseable origin stops the service at startup |
| Bad | A write or socket upgrade carrying the Harbor origin is still refused by the existing Origin check; a Cookie-bearing cross-origin request gets no credentials allowance |
| Sad | A seeded session that is discarded leaves no saved entry and the ref lookup returns empty; a deleted entry is hidden from the ref lookup; a provider outage on a seeded book still shows the normal lookup_failed card |
| Sad | Sepia being down leaves the Harbor item page with its calm unavailable state (checked in Harbor#116) |
| Fuzz | Seed parsing, `external_ref` parsing and read-origin parsing over arbitrary bytes: always terminate, never panic, refuse what does not match exactly |
| Property | A seed applied twice (reconnect, restart) produces the same single draft and never a second work or entry |
| Visual | The seeded website card in Sepia and the Harbor review strip are rendered and checked by eye on a phone viewport |

## Gates

None. The contract change goes through a pull request, as contract changes always do. Live checks are the
operator's: a real Harbor item handed to Sepia, confirmed, and read back on the potato with Sepia then
stopped.

## Open questions

None outstanding. The product calls are in Decisions below; the Harbor-side button placement and strip
layout stay in Harbor#116.

## Decisions

Answered by Autumn on 2026-12-16, before the slice started.

1. **Browser URL seed, not a server-to-server call.** It needs no network change to Harbor's container and
   no secret between the apps. The seed is metadata only, Sepia's access log is path-only, and the work
   title and link are already in browser history from Harbor.
2. **The ref lookup replaces a stored link in Harbor.** A namespaced ref carried by the seed and stored on
   the entry lets Harbor find the review without a second database that can go stale, and without a Harbor
   schema change.
3. **Browser reads Sepia directly under a read-only CORS allow-list.** The browser is already the
   authenticated party, so no proxy and no secret is needed. The allow-list is exact, read-only and
   configured, and `PLAN.md` 11 rule 10 is amended for reads only; writes keep the single-origin rule.
4. **Every saved link gets the action, and it starts a review only.** With websites as single pages, any
   URL can be a work; "Add to wanted" is a later change.

## Done when

- From a Harbor item on the tailnet, the action opens Sepia on that work, she confirms a review, and the
  Harbor item shows its shelf, rating, date and a link to `/entry/<id>`, with no review text stored in
  Harbor.
- With Sepia stopped, the Harbor item page stays calm and usable.
- The seed, the ref lookup and the read-only CORS allow-list have their happy, bad and sad tests and fuzz
  targets; `make check` is green; and `PLAN.md`, `PROTOCOL.md`, `ENTRY_CARD.md`, `STANDARDS.md`,
  `slices/README.md` and `BUILD-LOG.md` agree with the code.

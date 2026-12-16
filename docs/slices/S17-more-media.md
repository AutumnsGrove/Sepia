# S17. More media (a repeatable template)

## Purpose

Add one medium at a time without changing the architecture. This file is the **template**: each medium becomes a
small sub-slice (S17a, S17b, ...) that follows the checklist below. Which media come first, and in what order, is
the operator's call; the plan names the candidates but commits to none.

## Depends on

S06 (the provider interface), S05 (banks), S15 (the web fallback covers the gaps meanwhile). Phase 2.

## Where we start

Books and film and TV exist. Theatre and other are logged today through the web fallback or as a manual work,
with no provider and no tailored questions. (Albums, games and podcasts were added by S17a, S17b and S17c;
theatre is parked — Autumn doubts she will use it. Websites are [S23](S23-websites.md), not S17d: a page has
no provider and its URL is the work's identity.)

## Settled

- The schema is already media-agnostic: a medium is a value plus medium-specific `details_json`, validated per
  medium in code.
- Candidates and their constraints are known: MusicBrainz (albums; needs a user agent and one request per
  second), IGDB (games; needs Twitch OAuth, and was declined in favour of the web fallback on 2026-12-15),
  Apple's Podcasts Search API (podcasts, no key, S17c) and theatre (no obvious single source, so Polaris covers
  it while it stays parked).
- A new medium may add a Describe vocabulary; content warnings already apply to games.

## The checklist for one medium

1. **Choose and confirm** the provider with the operator, including key handling and any cost (an
   open-question batch before starting).
2. **Client and normalisation** behind the provider interface, with a raw snapshot, a size-capped decoder, rate
   limiting and a fuzz target.
3. **What counts as one work** for the medium, written into [`../../PLAN.md`](../../PLAN.md) section 7 (an
   album versus a single, a game and its remaster, a podcast show versus an episode).
4. **The bank:** a `categories` and `questions` file, written fresh, reviewed by the operator, validated by the
   loader, plus the `mentions_*` topic links.
5. **Medium-specific facts** for the card and the entry page, and the cover shape (square for an album, tall for a
   game or book).
6. **The world fake** and fixtures made of invented or public metadata.
7. **Tests** on the three routes, the privacy assertion, and the fixture corpus extended with messages for it.
8. **Mockup check:** render the card and library row for the medium and add frames to the mockups if the
   layout changes.
9. **Docs:** the plan, the bank, the status table.

## Tests and exit

The standard three routes for a provider ([`S06`](S06-providers.md)), plus a corpus extension and a mockup
check. No change to the session engine, the protocol or the contract should be needed; if one is, stop and ask
(trigger T10).

## Gates

An open-question batch with the operator per medium, and **G4** for any new thresholds.

## Open questions

- Which medium comes after albums, and its provider (the operator decides).

## Decisions (2026-12-15, Autumn, before S17a started)

1. **Albums first, through MusicBrainz.** No key, no OAuth: a meaningful `User-Agent` (Sepia already sends one)
   and at most one request a second. Covers come from the Cover Art Archive, which is on
   `coverartarchive.org` and redirects to `archive.org`; both are on the redirect allow-list, and the cover
   base is added to the configured cover origins. The first sub-slice is **S17a**.
2. **What counts as one work: the release group.** An album, EP or single is one release group; a remaster, a
   deluxe edition, a regional pressing or a reissue is the same work with a different release. The release
   group's first release year is the work's year; `details_json` stores the primary and secondary types, the
   first release date, and the earliest official release's title, status, date and country with the release
   count (labels and track counts would need a second per-release request, so they are not fetched). Written
   into [`../../PLAN.md`](../../PLAN.md) 7.
3. **One medium, end to end**, in this round: provider, bank, card facts, world fake, corpus, mockup check and
   docs. The fourth-medium gate closes when S17a ships.
4. **Season-level TV stays parked** ([`S20-parked.md`](S20-parked.md)); series is still the work.
5. **The card needs no new shape for an album.** The artist is the creator with role `artist`, and the cover is
   square (S17 checklist 5). Any medium-specific facts that are not on the card today stay in `details_json`
   rather than adding a new card layout in this slice.
6. **MusicBrainz joins the Services screen** (asked 2026-12-15): `musicbrainz` is added to `ServiceStatus` in
   `api/openapi.yaml` and the contract is regenerated, so the screen lists it as Ready like Open Library.
7. **The album bank ships as drafted** (asked 2026-12-15): four categories of its own plus the shared `feel`
   and `content_warnings`, and four questions. The operator can still cut it in `config/questions/albums.yaml`.

## S17b: Games (through Polaris, no provider)

**Decided 2026-12-15 (Autumn).** Games do **not** get a metadata provider. A Twitch app (2FA, a client secret and
a token to refresh) is more setup than the medium earns, so games stay on the web fallback:

- `media_lookup` for a medium no provider serves (games and theatre) now runs the web lookup on its own
  when Polaris is configured, instead of opening a failure card for an API that was never asked. The answer's
  fields stay proposed, behind her Accept tap, exactly as a `lookup_web` call's do. If Polaris is off, the card
  says in plain words that no metadata service covers this kind of work.
- Retry on the failure card re-asks the web when the web was the work's only provider, rather than the metadata
  API that never served it.
- `config/questions/games.yaml`: Gameplay and controls, Story and characters, Art and visuals, Sound and music,
  Performance and bugs, plus shared Feel and Content warnings, with four questions (difficulty, recommend,
  length, what stayed with you).
- IGDB stays unbuilt; if games become a regular thing it can be added later as a normal S17c without touching
  anything this slice changes.

**S17a is built (2026-12-15).** The client, the world fake, `sepia-dev` wiring, the bank, the square album cover
and the four album corpus cases are in; the operator's live check is a real album looked up and its cover stored
on the potato.

**S17b is built (2026-12-15): games go through the web fallback, with the games bank.** Its live check is one real
game logged on the potato, with Polaris answering and her Accept tap keeping the fields.

## S17c: Podcasts (Apple Podcasts Search API)

**Decided 2026-12-15 (Autumn).** The show is the work (episodes live in her own words; episode-level reviews
would be a later parked idea like TV seasons), and the provider is **Apple's Podcasts Search API** (the iTunes
Search API) rather than Polaris or Podcast Index:

- **No key at all**: a plain JSON GET at `itunes.apple.com`, so nothing to register or store on the potato. It
  paces at one call every three seconds (Apple documents about twenty calls a minute per address and throttles
  with a 403, which this client reads as `rate_limited`).
- **Verified metadata with a picker**: candidate search returns 3–5 shows with their artwork, fetch returns the
  show's publisher, primary genre, genre list, country, feed URL, episode count and latest-episode date, all in
  `details_json`. A show Apple has never heard of falls through the existing lookup_failed card to Polaris.
- **Year stays unset**: Apple's `releaseDate` on a podcast is the latest episode's date, not the show's start.
- **Artwork** comes from Apple's CDN (`is<N>-ssl.mzstatic.com`), whose node varies. The configured artwork base
  plus that host shape are allowed origins and redirect hosts; any other origin is still refused.
- `config/questions/podcasts.yaml`: Hosts and guests, Topics and research, Sound and production, Pacing and
  length, plus shared Feel and Content warnings (added to that category's media), with four questions. The
  length question is tied to pacing so the short-text question has a slot.
- `applepodcasts` joins `ServiceStatus` and the Services screen, approved before the change.
- **Theatre stays parked** ([`S20-parked.md`](S20-parked.md)): she does not expect to use it.

**S17c is built (2026-12-15).** Its live check is one real podcast logged on the potato with its artwork stored.

## S17a: Albums (MusicBrainz)

- `internal/providers/musicbrainz.go`: search release groups, fetch one release group with its artist credit
  and its releases, build the cover URL (`.front-500` on the Cover Art Archive). Rate-limited at 1 req/s, the
  cover archive download goes through the existing cover client and its allow-list.
- MusicBrainz answers `503` with no `Retry-After` when a client outpaces it, so a `503` with a `Retry-After`
  header is read as `rate_limited`, not as `unavailable`.
- `config/questions/albums.yaml`: its own categories (production, lyrics and writing, songs) plus the shared
  `feel` and `content_warnings`, and a few single questions. Drafted for the operator to cut.
- The world fake: `SampleMusicBrainz` fixtures of invented albums, a `musicbrainz` fake in the agent rig and
  `sepia-dev`, the lookup fault wired.
- The corpus gains an `album` group; the existing counts are updated in the same commit.

## Done when

For each medium: it can be logged end to end with verified metadata, tailored chips and a correct cover, and the
library shows four media coexisting once enough have shipped (the phase's exit).

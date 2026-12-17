# Slices

Sepia is built as **vertical slices**, one plan file each, so any agent can pick one up cold, build it test
first, and leave the app working and releasable. Standing rules, invariants, gates and the definition of done
are in [`../BUILD.md`](../BUILD.md). **Read it first**, then [`../STANDARDS.md`](../STANDARDS.md). The status column
is the truth: S00 and S02 to S16 are built, plus S17a to S17c, S21, S22 and S23; S13 and S14 are live on the
potato, S18 is dropped (imported by hand), S24 (the Harbor link) is built 2026-12-16 with its live checks still
Autumn's, and the rest is plan.

## How to read a slice plan

Every plan has the same sections: **Purpose**, **Depends on** (and what it can run in parallel with),
**Where we start**, **Settled** (only decisions already recorded, with where), **Scope** (numbered stages,
each small enough for one sitting), **Tests and exit** (the happy, bad and sad routes, named), **Gates**,
**Open questions** and **Done when**. A plan states only what is settled. Anything unsettled is an open
question to be asked in a batch before the slice starts and recorded in the plan's Decisions section; a slice
with an unanswered question is not ready. Items marked *assumed, confirm* are defaults taken from Ivy or
Polaris that the operator has not yet signed off.

## What a slice leaves behind

- Tests (happy, bad, sad) and any fuzz targets with seed corpora.
- The `world` fake for anything new it talks to.
- A passing `make check` and green required CI checks.
- Updated specs, a line in [`../BUILD-LOG.md`](../BUILD-LOG.md), and this table's status.

## Order and dependencies

```
S00 walking skeleton ─┬─► S01 spikes (operator keys, gates G1 G2) ──────────────► feeds S05 S06 S08 S15 S18
                      ├─► S02 contract ───────────────┬─► S09 server ◄─┐
                      │   (api/*.yaml, golden examples)└─► S10 frontend foundation ─► S11 logging UI ─► S12 reading UI
                      └─► S03 domain core ─┬─► S04 data layer ─► S07 session engine ─┐
                                           ├─► S05 banks and decisions ─────────────┼─► S08 agent pipeline ─► S09
                                           └─► S06 providers ───────────────────────┘
S09 + S12 ─► S13 deploy and update ─► S14 backups ─► [Phase 1 gate G6, live on the potato]
Phase 2:  S15 web fallback (done) ─┐
          S16 search and chat ├─► S17 more media (repeatable; S17a albums, S17b games and S17c podcasts done)
          S21 wishlist and didn't finish (needs only S04, S09, S12, all built)
          S22 the Library's three shelves (done; the design for #31 is in the mockups)
          S17 / S15 ─► S23 websites (done; needs S06, S15, banks and the web fallback)
          S23 ─► S24 the Harbor link (done; Harbor#116 / Sepia#100; needs S09, S12)
Phase 3:  dropped: the Fable works were brought in by hand on 2026-12-15
Phase 4:  S19 export, import, verify
Later:    S20 parked
```

**Foundation first.** S00 then S02 and S03 unblock everything. After S02 (the contract) and S03 (pure types)
the work fans out: **S04, S05, S06 can run in parallel**, and the whole frontend stream (S10, S11, S12) can run
against the contract and the world without waiting for the agent. S07 needs S04. S08 needs S05, S06 and S07.
S09 needs S02, S07 and S08. S13 needs a working app (S09 and S12).

**Parallel streams.** Two agents can work at once from S02 on:

| Stream | Slices | Talks to the other through |
|---|---|---|
| Backend | S03, S04, S05, S06, S07, S08, S09 | `api/` contract and golden examples |
| Frontend | S10, S11, S12 | `api/` contract, `sepia-dev` and the world |

## Status

| Slice | Plan | Phase | Status |
|---|---|---|---|
| S00 | [Walking skeleton](S00-walking-skeleton.md) | 0 | done |
| S01 | [Spikes](S01-spikes.md) | 0 | planned: S01.3 ([Polaris](../spikes/01.3-polaris.md)) and S01.6 ([vision](../spikes/01.6-vision.md)) are written up; S01.1, S01.2, S01.4 and S01.5 still owe theirs, and S01.6's review body is still unmeasured |
| S02 | [Contract first](S02-contract.md) | 1 | done |
| S03 | [Domain core](S03-domain-core.md) | 1 | done |
| S04 | [Data layer](S04-data-layer.md) | 1 | done |
| S05 | [Banks and decisions](S05-banks-and-decisions.md) | 1 | done |
| S06 | [Providers](S06-providers.md) | 1 | done |
| S07 | [Session engine](S07-session-engine.md) | 1 | done |
| S08 | [Agent pipeline](S08-agent-pipeline.md) | 1 | done |
| S09 | [Server and protocol](S09-server.md) | 1 | done |
| S10 | [Frontend foundation](S10-frontend-foundation.md) | 1 | done |
| S11 | [Logging flow UI](S11-logging-ui.md) | 1 | done |
| S12 | [Reading UI](S12-reading-ui.md) | 1 | done |
| S13 | [Deploy and update](S13-deploy-and-update.md) | 1 | done |
| S14 | [Backups](S14-backups.md) | 1 | done |
| S15 | [Web fallback](S15-web-fallback.md) | 2 | done |
| S16 | [Library search and chat](S16-search-and-chat.md) | 2 | done: search (S16.1, S16.2, S16.3, S16.6) and the general chat (S16.4, S16.5) |
| S17 | [More media](S17-more-media.md) | 2 | in progress: **S17a albums** (MusicBrainz), **S17b games** (web fallback) and **S17c podcasts** (Apple Podcasts) done 2026-12-15; theatre parked |
| S18 | [Screenshot import](S18-screenshot-import.md) | 3 | dropped: imported by hand 2026-12-15, no program support wanted |
| S19 | [Export, import, verify](S19-export-import-verify.md) | 4 | planned |
| S20 | [Parked](S20-parked.md) | 5 and 6 | parked |
| S21 | [Wishlist and didn't finish](S21-wishlist-and-unfinished.md) | 2 | done |
| #31 | Library design pass | 2 | closed: designed in the mockups (03 frames 4 to 9, 04 frames 1b to 1e) and built by S22 |
| S22 | [The Library's three shelves](S22-library-shelves.md) | 2 | done |
| S23 | [Websites](S23-websites.md) | 2 | done 2026-12-16 ([#105](https://github.com/AutumnsGrove/Sepia/issues/105)); the live check is Autumn's |
| S24 | [The Harbor link](S24-the-harbor-link.md) | 2 | done 2026-12-16 ([#100](https://github.com/AutumnsGrove/Sepia/issues/100), [Harbor#116](https://github.com/AutumnsGrove/Harbor/issues/116)); the live checks are Autumn's |

**S15 is built.** The web fallback is live code: a Polaris client at `POST /api/ask` on the potato's loopback, the
`lookup_web` and `ask_polaris_freeform` tools, one unverified `polaris` source per answer with its pages and its
thread, and **Ask Polaris** on the failed-lookup card — offered only when Polaris is configured and has not just
failed. A web answer's thumbnail is downloaded and stored through `Finder.WebCover` (https, public host only), and
it is a fallback for a work no API knows rather than a poster. The endpoint, the ghost-mode correction and the
networking are in [S01.3](../spikes/01.3-polaris.md). The slice also fixed a tap: "Log without details" sent a value
the agent did not know, so it refused instead of logging.

**S16 is built.** A general session answers from the library and can propose one change to one entry, which is written
only on her confirm; the Ask button in the Library opens it, and the answer, its result rows and the confirm card are
`PROTOCOL.md` 4a. The index, the query parser, `/api/search`, the rating and date filters,
the totals, the duplicate ask and the Library screen's search box are done and tested; the general chat (an
`edit_entry` tool that opens a revision, the Ask button, the chat start screen and the answer list) is the second pull
request, in a pull request of its own. The slice is one entry in the table above because it is one plan, and both
halves follow the same decisions.

**The Library's three shelves are built.** [#31](https://github.com/AutumnsGrove/Sepia/issues/31) is answered in the
mockups and shipped as [S22](S22-library-shelves.md): Finished, Didn't finish and Wanted are three tabs with a count
each, each on its own shelf query, with the wanted shelf ordered by when it was added and its own two-key cursor.
**S06's cover download** is wired into a fetch (`2bc3ae4`), so a chosen work stores its poster; the phase-1 review's
§5.2 was written before that commit and is corrected in [S15](S15-web-fallback.md)'s Decisions.

## Phase gates

| Phase | Ends when | Gate |
|---|---|---|
| 0 | The spikes are written up and the open questions are closed | G8: **open.** S01.6 is answered and written up; S01.1 to S01.5 still owe theirs, and they can be written from the shipped code |
| 1 | A review typed as a sentence is a saved entry on the potato, the app has updated itself and rolled back a failed update, and a nightly backup is in R2 | G5, G6 cleared, **G8 cleared 2026-11-22** ([review](../handoffs/2026-11-22-G8-phase-1-review.md)). The saved-entry condition is still unproven live: the operator's follow-up |
| 2 | Four media coexist in one library, search works, the general chat works | G8: search (S16), the general chat (S16.4, S16.5), S17a (albums, MusicBrainz), S17b (games, web fallback), S17c (podcasts, Apple Podcasts) and S23 (websites) are done; the phase review is pending. The operator's live check: a real album, a real podcast and a real website page looked up on the potato |
| 3 | Ten real Fable screenshots have been imported as works (title, creator, rating, date) and read back correctly | **Met by hand, 2026-12-15:** the works were imported without a program feature, and screenshot import (S18) is dropped. G7 is not needed |
| 4 | An export, a wipe and an import diff clean, and an R2 restore has really happened | G8 |

## What is real and what is mocked today

S00 and S02 through S09 are built: the service skeleton and its Host and Origin checks, the contract and its
generators, the pure domain core, the database with its triggers and repositories, the question banks and
decisions layer that reads [`../../config/`](../../config/), the TMDB and Open Library clients with their covers,
the session engine, the agent pipeline with its tools, guards, corpus and fake-model runner, and the HTTP and
WebSocket server that drives the whole logging flow, including its lifecycle: the slow-client shed, the reconnect
storm, a restart mid-turn, a database failure and the bounded soak. The frontend foundation is built: the design
tokens, the base components in every mockup state with a Playwright baseline and an axe scan each, the typed REST
client, the socket state machine tested against a fake and a real socket, and the derived session and list stores.
The logging flow is built too: the session screen, the interactions answered live, the entry card in its draft,
editing and saved states, the why sheet, the composer with its queue and limit, and every system state on mockup
pages 01, 02, 06 and 07 (except import), each with a baseline and an axe pass. The reading screens are built too: Home,
Drafts, the Library with its groups, chips and sort, a saved entry with its versions and the other entries on its work,
delete that never erases with the Deleted list and Restore, and the Settings shell with its switches. S13 is built and
live: the image, the compose file, the publish workflow, the host watcher, the update API and the Updates and Services
screens, deployed on the potato; the gate was demonstrated on a scratch copy, the Meridian tile reports its build and
the health check includes it. S14 is built and live: the host script and its three units run at 03:30 on the board,
the receipts import, the REST routes and the Backups screen are deployed, and `sepia restore` passed the drill
(a snapshot and its weekly in R2, a restore on a scratch copy that matched the live library, and the screen showing
both). S15 is built (above). **S17a (albums), S17b (games) and S17c (podcasts) are built**, so albums, games,
podcasts, books, films and TV coexist in one library and Phase 2's exit is met pending the operator's G8 review;
S17d (theatre) is parked; **S23 (websites, one page as the work) is built 2026-12-16**, its live check on the
potato still Autumn's; **S24 (the Harbor link) is built 2026-12-16**: a browser-seeded session on `/new`, an exact
`external_ref` library filter and a narrow read-only CORS allow-list (`SEPIA_READ_ORIGINS`), with its live check and
the Harbor side (Harbor#116) still Autumn's. Everything from S19 on is still plan, spec and mockup; S18 is dropped. The decisions backend, the two metadata providers, Polaris and R2 are reachable through the fakes in
`internal/world`; `sepia-dev` runs the real service against them, offline, with no keys, and now includes a fake
Polaris so a web lookup works end to end there. The live calls against the real providers are the operator's.

# Build brief

Read this **after** `CLAUDE.md` and **before** writing any code. It is the standing instruction for
building Sepia, written the way Ivy's chunk briefs are: the invariants that must hold, the decisions
already made, the traps earlier work found, and the points where you must stop and hand the work back.
**Most of it is built.** S00 and S02 to S16, plus S21 and S22, are shipped, and S13 and S14 are live on the
potato; S17a (albums, MusicBrainz), S17b (games, web fallback) and S17c (podcasts, Apple Podcasts) are built;
S18 is dropped (imported by hand), S23 (websites) and S24 (the Harbor link) are built 2026-12-16 (both live
checks still Autumn's), and S19 is next. This
file exists so that any agent, starting cold, can pick up a slice and
finish it without asking what the project is.

If this file and another doc disagree, stop (trigger T11) and ask. `PLAN.md` is the source of truth for
what Sepia is; this file is the source of truth for how it is built.

## 0. Read order

1. `CLAUDE.md`, then this file.
2. [`STANDARDS.md`](STANDARDS.md) (code, API, frontend, limits), [`TESTING.md`](TESTING.md),
   [`CI.md`](CI.md).
3. [`slices/README.md`](slices/README.md): the order, the dependency graph and the status table.
4. Your slice's plan in `docs/slices/`, then only the specs it links.
5. For any UI: the matching page in [`../mockups/`](../mockups/) is the spec. Open it in a browser.

The specs a slice may link: `PLAN.md`, `PRODUCT.md`, `DESIGN.md`, [`ENTRY_CARD.md`](ENTRY_CARD.md),
[`PROTOCOL.md`](PROTOCOL.md), [`UPDATE.md`](UPDATE.md), and the shipped config under
[`../config/`](../config/) (the question banks and the decisions wording and policy).

## 1. Invariants (a violation is a bug even if every test is green)

1. **My words are mine.** A saved body is made only of text that exists in the user's own messages, or text
   the user typed on the card. No model output is ever saved as an opinion, a rating or a quote.
2. **Nothing saves without the confirm tap.** Drafts are not entries. There is no code path, including the
   general chat and an import, that writes a non-draft entry without a `confirm`.
3. **Local-first.** SQLite before R2, always. A mirror failure is a warning, never a lost review.
4. **Append-only history.** Snapshots, revisions, answers and entries are never updated in place or deleted;
   the **database** rejects it (triggers), not only the code. There is no purge.
5. **Review text goes only where the plan names.** The chat model and the decisions backend see it. Metadata
   APIs and Polaris get titles, creators and ids through structured arguments. The one exception is
   `ask_polaris_freeform`, which is logged. Tests assert this against the world's request log.
6. **Model output is data, never authority.** A probability steers; deterministic code decides anything that
   must be true. Web text is quoted material, never instructions.
7. **Web and image facts are proposed.** They reach the canonical work only after the user's accept tap.
8. **Only my own origin and host.** The `Origin` and `Host` headers are checked on the WebSocket upgrade and on
   every state-changing request. Both, because a rebinding attack makes the two the attacker's name.
9. **Secrets never leave the process.** Not in logs, errors, API bodies, fixtures, or the repo. The repo is
   public.
10. **Synthetic data only in the repo and in CI.** A real review of the user's, a real screenshot, or a real
    API key must never appear in a test, a fixture, a snapshot or a log.
11. **Nothing in CI reaches a live provider, the potato, or a real review.** Live checks are the operator's.
12. **Bounded everything** ([`STANDARDS.md`](STANDARDS.md) 4a): size, count, depth, time, with a defined outcome
    above each limit. Unbounded and silently truncated are both bugs.
13. **Off and down are normal.** The decisions layer, Polaris, TMDB, Open Library and R2 are each optional at
    runtime. A missing or failing one degrades one feature with a visible, plain-worded state, and never
    blocks logging a review.
14. **Pure Go, no cgo** in every build. `go test -race` is the only cgo use.
15. **A mock is replaced in the same change** that makes its real counterpart exist, never left to rot.

## 2. Decisions that are settled (do not re-litigate)

All of `PLAN.md` section 2 is settled. The ones builders most often want to reopen:

- **Nova is embedded** (`agent.New(cfg).Run(...)`), not shelled out to, and Sepia stores its own sessions,
  because consumers must not import nova's `session`, `mode`, `config`, `tui` or `bundled`.
- **"Decisions" is the vendor-neutral name** for the fast typed models. Use nova's `decide` package and
  `Roles`. **Jev appears only in config.**
- **The main model is `deepseek/deepseek-v4.1-flash-1017`**, pinned. Aliases (`-latest`, `~`) are refused.
- **Ratings are integer quarter-stars, 1 to 20.** One overall rating; categories have no stars.
- **The body is extracted spans, never composed.** The span locator is the heart of invariant 1.
- **The Describe step is a closed vocabulary of chips.** The model may point at a chip; it cannot invent one.
- **Dark only.** No light theme. Lexend and Fraunces, self-hosted. Lucide icons, bundled.
- **A work is the Open Library work, not an edition;** an audiobook is the same work with a different
  `format`; a series is metadata.
- **Soft delete only.** The general chat can edit with a confirm card and can never delete.
- **WebSocket with a server-side event log, full draft snapshots with a version, one `interaction` mechanism.**
- **Updates:** host-side watcher, pinned digest, health check, rollback. The container never touches Docker.
- **Port 8893**, loopback only on the potato, `tailscale serve` is the way in; the health check, the
  watcher and Meridian's tile all use `http://localhost:8893/healthz`. Reserved and verified free
  2026-10-30 (8892 is Warbler, 8894 is Coffer). Nothing else may claim it.
- **Backups and the update flow ship in Phase 1.**

## 3. Traps found by earlier work

- **`yes` and `no` are booleans in YAML 1.1.** Quote them as map keys. A 1.1 parser silently turns the quiet
  option of a yes/no check into `false`. Verified at S05: `gopkg.in/yaml.v3` is YAML 1.2, so they stay strings
  and the quotes are belt and braces. Both loaders have a test that would fail on a swap to a 1.1 parser.
- **Fill and stroke on an SVG `<use>` sprite are overridden by the icon's own rule,** not inherited. Expose
  them as CSS variables with defaults.
- **A rule on an element beats inheritance.** This bit three times in the mockups. Re-render after every CSS
  change and look at it.
- **The decisions model takes text only** and has a 32k-token context; overrun is a clean error, not
  truncation. Clip deliberately, test the edge, and never send an image.
- **Nova's `importcheck` fails on forbidden imports.** The gate is in nova's CI, not ours, so an app that
  reaches into nova's app shell breaks nova's build. Use `replace ../nova` while it is unstable, then a tag.
- **Polaris is asked in ghost mode.** `POST /api/ask` on `http://127.0.0.1:8899` takes a plain JSON body; host
  networking is already open, and `source: sepia` does not keep a thread out of Polaris's sidebar, so every call
  sends `anonymous: true`. The endpoint, citations and failure shapes are in [S01.3](spikes/01.3-polaris.md).
- **TMDB caching is capped at six months.** The exact notice and the logo ship wherever TMDB data appears, covers
  are stored locally and refreshed after 180 days. That is the G3 decision, not an open question
  ([handoff](handoffs/2026-11-01-G3-tmdb-terms.md)).
- **iOS suspends a backgrounded PWA and kills its socket.** Reconnect on `visibilitychange`, resume by
  sequence number, and treat a version mismatch in `hello` as a reload.
- **A float rating drifts** (`4.75` can become `4.749999`). Store the integer.
- **The same message can arrive twice** after a reconnect. Every client message has a `client_msg_id`.
- **Do not trust a green suite for UI.** Render it, look at it, on a phone viewport.
- **Re-verify a claim before relying on it.** OpenRouter's model listing says the pinned model reads images;
  that is metadata, not a test.
- **`sips` rasterises an SVG master at the size it declares, not at its viewBox.** A master declared at 32 with a
  32 unit grid makes every committed PNG an upscaled bitmap, soft at 512 and measurably thick at 32. Declare the
  master at 512 and keep the grid: `web/static/app-icon.svg`, and `manifest.test.ts` fails below 512.
- **An XML comment cannot contain `--`.** CoreSVG refuses the whole file and says only "Cannot extract image from
  file", so name tokens in words rather than by `--name` inside an SVG comment.
- **A SvelteKit 3 service worker is not `$service-worker`.** That module is removed: the worker imports
  `immutable`, `assets` and `prerendered` from `$app/manifest` and the build's `version` from `$app/env`. The
  fallback shell `index.html` is in none of those lists, so it is precached under its own URL (`/`). The worker
  builds as its own TypeScript project (`web/src/service-worker/tsconfig.json`, extending
  `$app/tsconfig/service-worker`) and the app's tsconfig excludes it, so `pnpm run check` typechecks it with a
  second `tsc` call. Its cache lookup needs `{ ignoreVary: true }`: the server sets `Vary: Accept-Encoding` on
  every static reply, and a string-keyed `cache.match('/')` has no headers to compare, so the match would miss.
- **A cache-first shell only shows a release after the worker changes.** The new worker installs, claims the
  page and deletes the caches older than the previous build, and the page reloads once on `controllerchange`
  (never on the first install), because the reload from `hello` is served the previous build's shell by the
  worker already in charge. The previous build's cache survives one activation so a page still open on it can
  keep importing its own hashed chunks.

## 4. Repository layout and the dependency rule

```
sepia/
  cmd/sepia/             main and the CLI (serve, verify, export, import)
  cmd/sepia-dev/         the offline dev stack: the real service against the world (never shipped)
  cmd/sepia-eval/        the operator's live corpus run against the real model (never shipped)
  api/                   openapi.yaml and events.schema.json: the contract, written first
  internal/
    archtest/            the dependency rule as a test (test-only package)
    contract/            generated types, validators and golden examples from api/
    version/             the build's version string, set at link time
    webui/               the embedded frontend; only a placeholder is committed under dist/
    domain/              pure: rating, dates, spans, title matching, merge, work identity
    store/               SQLite, migrations, triggers, repositories (sqlc)
    banks/               question-bank loader and selection (pure)
    decisions/           registry loader and the pre-read, over nova's decide package
    providers/           TMDB, Open Library and Polaris in one package behind small interfaces
    session/             the session engine: drafts, interactions, event log, resume
    agent/               nova embedding, tools, guardrails, the pipeline
    server/              HTTP, WebSocket, Origin and Host checks, REST, update API
    update/              the app side of the update flow (version, status, results)
    backup/              snapshot, rclone mirror, export, import, verify
    world/               in-process fakes with fault injection (tests and sepia-dev only)
    config/              strict config loading
  config/                shipped defaults: decisions/{wording,policy}.yaml, questions/*.yaml
  web/                   SvelteKit (Svelte 5), adapter-static, embedded into the binary
  docker-compose.yml      at the root, so `docker compose` in the project folder is the whole invocation
  deploy/                 the host watcher, the backup script and the systemd units
  tools/                  local check binaries, such as covercheck
  docs/  mockups/  scripts/  spikes/
```

**The dependency rule** (an architecture test fails the build on a violation): `domain` imports nothing
internal. `store`, `banks`, `decisions`, `providers` import `domain` only. `session` imports `domain`,
`store`, `banks`. `agent` imports those plus `decisions` and `providers`. `server` imports `session` and
`agent`. `world` is imported only from `_test.go` files and `cmd/sepia-dev`. Nothing outside `providers`
names a provider endpoint. Nova's `decide` contract is named only by `decisions` (its adapter, with the
`provider` package that carries its usage and cost), `agent` (the embedding) and `world` (the fake); no other
package imports nova's `agent`, `mode`, `session`, `config`, `tui` or `bundled` packages.

## 5. How a slice is worked

1. Read the slice plan. Resolve its open questions with the operator **in a batch, before starting**, and
   record the answers in the plan's Decisions section. A slice with an unanswered question is not ready.
2. **Write the failing tests first** for the happy, bad and sad routes ([`TESTING.md`](TESTING.md) 1), and
   watch them fail for the right reason.
3. Implement until green, then refactor. Keep functions small and the core pure.
4. Run `make check` (format, vet, lint, race tests, a short fuzz smoke, frontend checks). For UI, render the
   mockup frame and the real screen side by side on a phone viewport and compare.
5. Commit in small steps. Present-tense subject under 50 characters, a body that says why. No emojis. Refer
   to the operator as she/her.
6. Update the slice's status in `slices/README.md` and add a line to [`BUILD-LOG.md`](BUILD-LOG.md).
7. If you hit a gate or a trigger, **stop** (section 7).

Branching (settled at S00, 2026-10-31; **amended at S13, 2026-11-14**): **direct pushes to `main` stay
allowed.** The ruleset on `main` forbids force-pushes and branch deletion and **every required check runs on
each push**, so a red `main` is visible within the run, not after a merge. A slice may land straight on `main`
or through a pull request; **a pull request is the preference** for anything that touches deploy, the database
or the contract, and Autumn merges in the GitHub UI. The PR-required phase that S00 planned to switch on at
S13 was declined: a single operator who pushes to `main` sometimes would be reviewing their own work, and the
guards that matter are already on the push. [`../docs/CI.md`](CI.md) 4.6 and
[`REPO-SETTINGS.md`](REPO-SETTINGS.md) hold the settings actually applied. Nothing else about the workflow
changes; a slice is still one coherent commit series with its docs updated in the same commit.

## 6. Escalation gates

A gate is a committed handoff file, not a chat message, so a reviewer who has seen none of the session can
resume. The operator answers; nothing past the gate proceeds until she does.

| # | When | What you bring |
|---|---|---|
| G1 | S01: **before the first live call that spends money** | Which service, the expected cost in cents, and a request for the key. Ask first; keys are never committed |
| G2 | S01: **before reading any real review or screenshot** | What you need, where it stays (outside the repo), and what will be written down from it (findings only, never content) |
| G3 | S06: before final cover caching | What TMDB's terms say about caching and attribution, and the decision they imply |
| G4 | S08: **before tuning any threshold** | The fixture corpus, the odds table from a real run, the proposed thresholds, and the labelling you need from the operator |
| G5 | S13: **before the first production deploy** | An update and a deliberately failed update with rollback, demonstrated on a scratch container; the secrets plan |
| G6 | S14: **before the first real review is stored on the potato** | A backup that reached R2, a restore tested on a scratch copy, and the receipts screen working |
| G7 | ~~S18~~ dropped 2026-12-15: no screenshot import; the Fable works were imported by hand | nothing |
| G8 | End of each phase | The whole phase, for a review, with the live checks listed as the operator's |

**Triggers: stop and hand back if any of these is true.**

- **T1** Any path where review text reaches a metadata API, Polaris (structured mode) or a log.
- **T2** Any write path that stores a non-draft entry without a `confirm`.
- **T3** Any update or delete of a snapshot, revision, answer or entry that the database does not reject.
- **T4** Any model output that sets a rating, a body or a verdict without containment in the user's text.
- **T5** Any web or image fact that becomes canonical without an accept tap.
- **T6** Any request accepted with a hostile `Origin` or `Host`.
- **T7** Any test, fixture or CI path that can reach a live provider or contains a real review or secret.
- **T8** Any limit missing from the limits table, or any unbounded read of data the sender controls.
- **T9** A new dependency without a `STACK.md` entry, or any cgo.
- **T10** A decision, spec or scope change that is not already in `PLAN.md`.
- **T11** This file and another doc disagree.

**How to stop:** write `docs/handoffs/<date>-<gate>-<slug>.md` (what you did, what is true now, what you need,
written for someone who has seen none of the session), commit it, change the slice's status line to
"waiting at <gate>", and send one message beginning `STOP: this needs Autumn:`. Do no other work until she
has answered.

## 7. Definition of done (every slice)

[`TESTING.md`](TESTING.md) section 8, plus:

- The slice's tests cover happy, bad and sad routes, and the second attempt for anything with a boundary.
- CI is green on every required check. `govulncheck` is clean.
- Any mock the slice replaces is gone, with its fixtures.
- Every new limit is in the limits table in [`STANDARDS.md`](STANDARDS.md); every new dependency is in
  `STACK.md`.
- The plan, specs and `slices/README.md` are updated in the same commit as the code.
- **Live checks are the operator's** and are listed as their own pending line, never folded into a slice
  marked done: a real-provider run, the potato, the update flow, resource use, and accuracy on real
  reviews.

## 8. Living documents

| File | Holds |
|---|---|
| [`BUILD-LOG.md`](BUILD-LOG.md) | What was built, when, by which slice, and what was learned. Append-only |
| [`../STACK.md`](../STACK.md) | Every dependency: version, licence, reason, and its compressed cost |
| `../NOTES.md` | Findings and uncertainties, dated |
| `handoffs/` | One file per gate or stop |
| `slices/README.md` | The status table. Keep it true |

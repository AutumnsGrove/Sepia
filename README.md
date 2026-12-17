# Sepia

<img align="right" width="96" height="96" src="web/static/icon-512.png" alt="Sepia's icon: three ruled lines, the middle one set in, closed by a full stop">

A private review journal for every medium: films, TV, books, games, albums, podcasts, websites, theatre,
whatever comes next. Not a catalogue of what exists — a record of what *I* thought.

I type what I thought, the way I'd say it out loud. An agent does the data entry: finds the work, pulls the
title, year, creators and cover from the right library, merges them into one card, and asks a few short
questions to fill the rest. I fix anything by tapping it and confirm. Star ratings and reviews are mine;
providers only ever look things up.

It replaces a mix of apps with one thing on my own hardware — a Le Potato on my tailnet, port **8893**,
reached through `tailscale serve` — with its own nightly backups to R2 and plain JSON export, still readable
in ten years.

## How it works

```
phone (PWA over Tailscale) → Go service on the potato
  1. decisions model reads the message (intent, medium, format)
  2. Nova agent loop → OpenRouter, with lookup and merge tools
     (TMDB · Open Library · MusicBrainz · Apple Podcasts · Polaris web fallback)
  3. one draft entry card → I fix or confirm
  4. SQLite → nightly rclone mirror to R2
```

## Status

**Built and live on the potato.** S00 and S02 to S16, S17a to S17c, S21 to S24 are shipped; S19 (export,
import, verify) is next, theatre is parked, and S18 (screenshot import) is dropped. The status table lives in
[`docs/slices/README.md`](docs/slices/README.md); [`PLAN.md`](PLAN.md) is the source of truth.

## Read this first

- [`PLAN.md`](PLAN.md) — what gets built, in what order, and every decision made so far
- [`mockups/index.html`](mockups/index.html) — every screen and state, clickable, in a browser
- [`PRODUCT.md`](PRODUCT.md) and [`DESIGN.md`](DESIGN.md) — who it is for and how it looks
- [`docs/`](docs/) — the entry card, the session protocol, updating, testing and CI, the question banks
- [`docs/BUILD.md`](docs/BUILD.md) and [`docs/slices/`](docs/slices/README.md) — how it gets built, in slices another agent can pick up
- [`docs/INSTALL.md`](docs/INSTALL.md) — the potato: compose, `.env`, the update units, `tailscale serve` and the doctor

## Non-negotiables

- Private by default: tailnet-only, no accounts, no passwords.
- No review is lost to a failed save — local-first writes, mirrored after.
- Nothing saves without my confirm tap, and nothing is ever hard-deleted.
- Only deterministic code and I decide what is true; a classifier or search can suggest.
- Everything exports as JSON. No vendor gets a monopoly on the data.

## Licence

MIT — same as Polaris, Meridian and Warbler.

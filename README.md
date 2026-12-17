<div align="center">

<img width="200" height="200" src="web/static/icon-512.png" alt="Sepia's icon: three ruled lines, the middle one set in, closed by a full stop">

# Sepia

[![ci](https://github.com/AutumnsGrove/Sepia/actions/workflows/ci.yml/badge.svg)](https://github.com/AutumnsGrove/Sepia/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![MIT licence](https://img.shields.io/badge/licence-MIT-6b4f3a)](LICENSE)

</div>

Sepia is the ink a cuttlefish keeps, and the warm tone a print was once given so it would outlast the paper.
This is that, for everything I finish: one private place to review any medium.

Films, TV, books, games, albums, podcasts, websites, theatre, whatever comes next. Not a catalogue of what
exists — a record of what *I* thought.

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

## Licence

MIT — same as Polaris, Meridian and Warbler.

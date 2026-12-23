# Updating Sepia

Sepia updates itself the way Polaris, Ivy and Warbler do. The page asks, a host-side watcher does the
work, and a failed update rolls back on its own. The state machine below is modelled on Warbler's
`update/view.ts`, which has the most careful version of it. The screens are in
[`mockups/05-settings-and-updates.html`](../mockups/05-settings-and-updates.html).

## How it works

1. **The container never controls Docker.** There is no socket mount. The panel calls Sepia's own REST API,
   and Sepia writes a signal file that a **host-side watcher** (a systemd path unit, `sepia-update.path`)
   picks up.
2. **The watcher snapshots the database first.** It runs `sepia snapshot` inside the running container, which
   copies `data/sepia.db` into `data/backups/pre-update.db` with SQLite's `VACUUM INTO`. Migrations only go
   forward, so this is what makes an image rollback safe: without it, an older binary would read a newer
   schema. A snapshot that fails (or writes no file) refuses the update before anything has moved, and says
   "nothing was changed". The one exception is an image that predates the command, which is the update that
   installs it.
3. **The watcher updates.** It resolves the latest published image digest from GHCR, fast-forwards the host
   checkout so `docker-compose.yml` and the bind-mounted config land with the image, pins the new digest in
   `.env`, recreates the container, and checks `GET http://localhost:8893/healthz` (port 8893, loopback only —
   see `PLAN.md` section 8). Every external step is bounded, and systemd's start timeout is above their sum, so
   the script always gets to write its result.
4. **A failed health check rolls back** to the previous digest and puts the database snapshot back with it, in
   one of three sentences: the previous version is running again; it is running again but the database could
   not be restored, so the database may be newer than that version; or it did not come back either and the
   board may be down. The container is stopped before anything is copied, and the `-wal` and `-shm` beside the
   database are removed, because a database cannot be replaced under an open connection and SQLite would
   replay a stale WAL over the restored file. The snapshot is copied to a temp file and renamed over the
   database, so a copy that fails part way cannot leave half a database under the live name.
5. **The database being replaced is kept.** The app keeps serving between the snapshot and the new
   container's start, so a review saved in that window exists only in the live file. Before the snapshot goes
   back, the live `data/sepia.db` and its `-wal` are copied to `data/backups/pre-rollback.db`, and the result
   says so. If that copy cannot be made, the snapshot is **not** restored: the live database stays, and the
   result says the database could not be restored. An older schema that needs a hand on the potato is a worse
   outcome than losing her words, but not worse than both.
6. **The checkout only moves forward.** A rollback restores the image and the database, not the working tree:
   the pull is `--ff-only` from `main`, so the checkout is always a shipped state, and reverting it with a
   `git reset --hard` would throw away the operator's own edits for a file the old image usually reads the
   same way. What a rollback must protect is the database, and that is the snapshot's job.
7. **The watcher keeps a heartbeat**, so the app can tell "no updater installed" from "the updater has gone
   quiet". Three missed minutes is quiet; a heartbeat from more than a minute in the future is treated the same
   way, because two clocks that disagree that much are not both telling the truth.

## The handshake, exactly

Everything is a file in the signal directory (`/update-signal` in the container, `./update-signal` on the host,
mounted from the same place). Both sides write through a temp file and a rename, so neither can read the other
half way through.

| File | Written by | Content |
|---|---|---|
| `requested` | app | `action=check`, `action=update` with `target=<digest reference>`, or `action=restart` |
| `last-request` | app | The same lines plus `at=<RFC 3339>`; kept after the request is cleared so a result can be judged against it |
| `available` | watcher | `{latest, latest_digest, checked_at, update_available}`, or `{checked_at, update_available: false, error}` when the check could not finish |
| `result` | watcher | `{status: ok\|failed\|skipped, detail, target, finished_at}` |
| `heartbeat` | watcher | One RFC 3339 instant, every minute and at the start and end of every run |
| `backup-requested` | app | `action=backup`; the host's `sepia-backup.path` fires the backup script, which removes the file when the run is done (S14) |

Three rules follow from that, and each is a test in `internal/update`:

- **A result belongs to a request.** It is shown only when the helper is alive, a request is on record, nothing
  new is pending, and `finished_at` is not more than a minute older than the request's `at`. That allowance is
  the phone's clock and the potato's; anything further apart is a leftover file, not this update's answer.
- **A result without a heartbeat is not trusted.** A write in the directory is not proof that a watcher ran.
- **A failed check is not "up to date".** It reports an error, and the panel says it could not look.

## REST

| Endpoint | Purpose |
|---|---|
| `GET /api/version` | `{version, deployment: docker\|bare, updater: {state: ready, not_installed, stale; heartbeat_at}}` |
| `POST /api/update/check` | Ask the watcher to look for a newer image. Answers `202 {pending: true}` |
| `GET /api/update/available` | `{available: {current, latest, latest_digest, checked_at, update_available, error?}, check_pending}` |
| `POST /api/update/start` | Install the digest the page was shown. Answers `202 {pending: true}`. Refused with `reply_in_progress` while a reply is being written |
| `GET /api/update/status` | `{pending, result: {status: ok, failed, skipped; detail; target; finished_at}}` |
| `POST /api/restart` | Restart only: no pull, no rebuild. Refused while a reply is being written |
| `GET /api/services` | Reachability of each dependency, for the Services screen |

All state-changing requests go through the same Origin check as everything else
([`PROTOCOL.md`](PROTOCOL.md) section 1).

## The panel's states

A pure function from what the page knows to one of these views, so every state is testable without a
browser:

| View | Shows |
|---|---|
| loading | Nothing yet |
| no updater | "Updates are not working on this server", the helper's state (not installed, or gone quiet), and the command to run on the potato |
| checking | A check was asked for and the watcher has not answered |
| up to date | The version, "Last checked ...", and Check for updates |
| available | The new version and Update now |
| updating | An indeterminate bar, "This takes a minute. Sepia will reload when it is done.", and a longer-than-expected line after 90 s |
| done | "Updated to ...", then the page reloads |
| failed | The reason in plain text. If the rollback worked: "the previous version is running again" and Try again. If the rollback also failed: "Sepia may not be running properly. Check the potato." with no button |

## Rules that are specific to Sepia

- **Update is refused while a reply is being written,** and the panel says "Finish the reply first". A turn in
  flight would be killed by the restart. Drafts, sessions and entries are in SQLite and are untouched.
- **A turn waiting on her answer does not block an update.** The clock stops while she decides, so such a turn would
  otherwise never end and no update could run until she answered — on the very screen the update refreshes (issue
  #47). The restart kills nothing she is reading, her answer is stored if she taps it afterwards, and the next turn
  reads it ([`PROTOCOL.md`](PROTOCOL.md) section 6) — which #39 provides.
- **A parked turn with a message queued behind it does block an update.** That message lives only in memory and was
  already acknowledged, so the client has dropped it from its outbox; a restart would lose her words.
- **Open sessions reconnect on their own.** The WebSocket drops, the client reconnects with its last
  sequence number ([`PROTOCOL.md`](PROTOCOL.md) section 6), and the update never loses a draft.
- **A snapshot is taken for every update, not only when a migration is expected.** The image cannot tell the
  watcher which of its releases carried a migration, and a few megabytes of copy is cheaper than a board that
  cannot start.
- **A rollback replaces the database, not just the image,** so anything written between the snapshot and the
  new container's start ends up in `data/backups/pre-rollback.db` rather than the live database. That window is
  the image pull, seconds on the board, and the panel already says the update takes a minute and reloads. The
  copy is what makes "my words are mine" true on this path: the alternative was losing a review to a failed
  update.
- **The host side lives in `deploy/`.** The units installed before 2026-12-07 name `compose/`, and
  `compose/watcher/update.sh` and `compose/backup/backup.sh` are now shims that forward to `deploy/`, so those
  installed units keep working until they are re-rendered ([`INSTALL.md`](INSTALL.md) section 4). Re-render them
  once, then the shims are dead weight to delete.
- **The old image is what takes the snapshot.** `docker compose exec` runs the binary that is already running,
  so the first update after this landed ran an image without the subcommand. That one case is allowed to
  proceed without a snapshot and says so in the journal; every update after it is required to have one.
- **The new server may carry a new embedded frontend.** `hello` includes the server's version, and a client
  that sees a different one than it was loaded with reloads itself, so an old UI never talks to a new server.
- **The shell is a cache, and the worker is what makes a release land in it.** The service worker precaches the
  build's own files and serves the shell cache-first, so a Home Screen launch paints without a round trip. Each
  build's worker is named for the build's version: on a release the new worker installs, claims the page and
  deletes the caches older than the previous build, and the page reloads once when the worker changes, so the
  reload from `hello` cannot leave an installed app painting the previous build (issue 96). The previous
  build's cache is kept so a page still open on it can keep importing its own hashed chunks.
- **"Rollback also failed" cannot always be shown,** because if no version is running there is no app to
  draw the message. The panel covers the case where the app is up and the watcher says so; otherwise the
  fix is on the potato (`journalctl -u sepia-update.service`).
- **Restart is separate from Update.** It does no pull and no rebuild, and is for when something is simply
  stuck.

## Installing and checking it

[`INSTALL.md`](INSTALL.md) has the install: the checkout, `.env`, the five systemd units, `tailscale serve`, the
Meridian tile and the health-check line, and the scratch-copy recipe for the G5 demonstration.

`sepia doctor`, run as `docker compose exec sepia /sepia doctor`, checks the install rather than the app: the bound
address is loopback, the data directory is writable, `.env` is mode 0600 and owned by the container's uid, every key
line is present (never its value), the database's protections are present and refuse a forbidden write, and whether
the helper's heartbeat is fresh.

The snapshot can be taken by hand, which is how a rollback is checked without breaking an update:
`docker compose exec -T sepia /sepia snapshot`, then `ls -l data/backups/pre-update.db`. The file is replaced every
time; a failed run leaves the previous one alone.

## Fixture cases to write

- the page derives each view above from synthetic inputs, including a result older than the update that was
  just started (the phone's clock and the potato's differ by up to a minute);
- an update requested while a reply is streaming is refused;
- an update during which the socket drops and resumes loses no draft text;
- a client loaded with an older frontend reloads after `hello` reports a newer server version.
- a failed update reports whether the database snapshot came back with the image, because that is the
  difference between the old version working and the old version reading a newer schema.

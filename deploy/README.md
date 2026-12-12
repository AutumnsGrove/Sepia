# Host side (`deploy/`)

Sepia's container never touches Docker. Everything in this folder runs on the potato, as the operator, outside the
container.

| File | What it is |
|---|---|
| `watcher/update.sh` | The update watcher. Checks GHCR, asks the app for a database snapshot, fast-forwards the checkout, pins the digest in `.env`, recreates the container, health-checks it, and rolls the image and the database back on failure |
| `systemd/sepia-update.path` | Fires the watcher when the app writes `update-signal/requested` |
| `systemd/sepia-update.service` | One run of the watcher, as the operator, bounded at 1800 s |
| `systemd/sepia-update.timer` | Hourly backstop: retries a leftover request, otherwise refreshes `available.json` |
| `systemd/sepia-heartbeat.timer` / `.service` | Writes the heartbeat every minute, so the app can tell "not installed" from "gone quiet" |
| `backup/backup.sh` | The nightly backup: SQLite's online snapshot, its integrity check, rotation, `rclone sync` to `r2sepia:sepia-backups`, and one receipt per target in `data/backups/receipts.jsonl` |
| `systemd/sepia-backup.timer` / `.service` | 03:30 daily, `Persistent=true` so a night the board was off is caught up, one bounded run as the operator |
| `systemd/sepia-backup.path` | Fires the same script when the app writes `update-signal/backup-requested` (the Back up now button) |

## The pre-update snapshot

A rollback that restored only the image would hand the older binary a database the newer migrations have already
moved, and the older binary cannot read it. So the watcher runs `docker compose exec -T sepia /sepia snapshot` first,
which copies `data/sepia.db` into `data/backups/pre-update.db` with SQLite's `VACUUM INTO`: one consistent read while
the app keeps serving, and one file, because a snapshot with a `-wal` beside it is two files to restore.

| When | What happens |
|---|---|
| The app is running | `sepia snapshot` is required. If it fails, or writes no file, the update is refused and nothing at all has changed |
| The app is stopped | There is no database to copy, and the update may be what fixes it, so the update runs without a snapshot |
| The image predates the command | The first update after this landed ran such an image. Refusing would leave the board unable to update itself, so that one update proceeds and says so in the journal |

A rollback stops the container, keeps the live database aside, copies the snapshot back over `data/sepia.db`,
removes `sepia.db-wal` and `sepia.db-shm`, then starts the previous image. The kept copy is
`data/backups/pre-rollback.db` plus its `-wal`: the app keeps serving between the snapshot and the new container's
start, so a review saved in that window exists only there, and the result names the path. If the copy cannot be
made, the snapshot is **not** restored and the honest "could not be restored" sentence is written instead: the live
database stays. A snapshot that fails to copy back is reported the same way rather than pretending the rollback was
clean. The **checkout** is not reverted: the pull is `--ff-only` from `main`, and a
`git reset --hard` on the board would throw away the operator's own edits (docs/UPDATE.md step 5).

## The handshake

All of it is files in `@INSTALL_DIR@/update-signal/`, which compose mounts at `/update-signal` in the container.
The app writes, the watcher reads.

| File | Written by | Content |
|---|---|---|
| `requested` | app | `action=check\|update\|restart` and, for an update, `target=ghcr.io/autumnsgrove/sepia@sha256:...` |
| `last-request` | app | The same plus `at=<RFC 3339>`; kept so a result can be compared with the request that asked for it |
| `available` | watcher | `{latest, latest_digest, checked_at, update_available}` or `{checked_at, update_available: false, error}` |
| `result` | watcher | `{status: ok\|failed\|skipped, detail, target, finished_at}` |
| `heartbeat` | watcher | One RFC 3339 instant, refreshed every minute and at the start of every run |
| `backup-requested` | app | `action=backup`; `sepia-backup.path` fires the backup script, which removes the file when it is done |

Every write on both sides is a temp file plus a rename, so neither side can read the other half way through.

The compose file also mounts `./.env` read-only at `/run/sepia/env`. Nothing loads it as configuration (the values
arrive through the environment); it exists so `sepia doctor` can check the file's mode and owner without the host
involved.

## Installing the units

A board installed before the `compose/` to `deploy/` rename has units in `/etc/systemd/system` that name the old
paths; re-run this loop and `systemctl daemon-reload` once. The `compose/watcher/update.sh` and
`compose/backup/backup.sh` shims forward to this folder's scripts in the meantime, so an un-re-rendered board keeps
updating and backing up rather than failing silently. Delete the shims once the units point here.

`@INSTALL_DIR@` and `@USER@` are placeholders. `docs/INSTALL.md` has the substitutions and the enable commands;
briefly:

```bash
INSTALL_DIR="$HOME/Sepia"
USER_NAME="$(id -un)"
for f in deploy/systemd/sepia-*.path deploy/systemd/sepia-*.service deploy/systemd/sepia-*.timer; do
  sed -e "s|@INSTALL_DIR@|$INSTALL_DIR|g" -e "s|@USER@|$USER_NAME|g" "$f" |
    sudo tee "/etc/systemd/system/$(basename "$f")" >/dev/null
done
sudo systemctl daemon-reload
sudo systemctl enable --now sepia-update.path sepia-update.timer sepia-heartbeat.timer
```

## Trying it without waiting for a release

```bash
# A check only: writes available.json and installation files, changes nothing
systemctl start sepia-update.service

# What the app would ask for, by hand
printf 'action=check\n' > ~/Sepia/update-signal/requested
systemctl start sepia-update.service
cat ~/Sepia/update-signal/available

# The journal, which is where a failed run explains itself
journalctl -u sepia-update.service -n 50 --no-pager
```

The script is tested against scripted fakes of Docker, git and the registry in
`internal/archtest/watcher_test.go`, including the snapshot, its refusal and the rollback that restores it, so a
failure in the field can be reproduced without a board. `bash deploy/watcher/test.sh` runs those tests. The backup script is tested the same way, with fakes of
`sqlite3` and `rclone`, in `internal/archtest/backup_test.go`; the backup directory itself is
`~/.config/rclone/rclone.conf` on the host, never inside the container.

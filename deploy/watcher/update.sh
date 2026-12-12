#!/usr/bin/env bash
#
# Sepia's update watcher. It runs on the potato, never inside the container: the container has no Docker socket,
# it only writes a request into update-signal/ (docs/UPDATE.md). This script is the other side of that handshake.
#
# Triggered by sepia-update.path the moment update-signal/requested appears, and by sepia-update.timer hourly as a
# backstop: a leftover request is retried, and otherwise the timer refreshes available.json without installing
# anything. sepia-heartbeat.timer runs it with --heartbeat every minute so the app can tell "no updater installed"
# from "the updater has gone quiet".
#
# Everything here is bounded. A stalled git remote, registry or Docker daemon must end as a recorded failure, not
# as a lock held forever and a panel that says "Updating" for the rest of the week.
#
# Two rules are specific to this script. The app cannot name an image: the target must be a digest of the repository
# .env already pins. And the database is snapshotted before anything moves, then restored with the image when the
# update rolls back: the migrations only go forward, so an image without its database is a broken install (issue #88).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# The checkout is two levels above this script (deploy/watcher/). SEPIA_INSTALL_DIR exists for the tests, which
# copy this script into a temporary tree rather than run it against the repository.
INSTALL_DIR="${SEPIA_INSTALL_DIR:-$(cd "$SCRIPT_DIR/../.." && pwd)}"
ENV_FILE="$INSTALL_DIR/.env"
SIGNAL_DIR="${SEPIA_UPDATE_DIR:-$INSTALL_DIR/update-signal}"
REQUESTED_FILE="$SIGNAL_DIR/requested"
# The app writes last-request too; the watcher never removes it, so a result can be compared with the request that
# produced it even after requested is gone.
HEARTBEAT_FILE="$SIGNAL_DIR/heartbeat"
AVAILABLE_FILE="$SIGNAL_DIR/available"
RESULT_FILE="$SIGNAL_DIR/result"
LOCK_FILE="$INSTALL_DIR/.update-watcher.lock"
CMD_LOG="$SIGNAL_DIR/.last-command.log"
HEALTH_URL="${SEPIA_HEALTH_URL:-http://127.0.0.1:8893/healthz}"

# The database snapshot taken before an update, and the file it is restored from. Both live under the mounted data
# directory, so the container's /data/backups/pre-update.db and this path are the same file.
DATA_DIR="$INSTALL_DIR/data"
SNAPSHOT_FILE="$DATA_DIR/backups/pre-update.db"
# Before the snapshot goes back, the database as it is at that moment is kept under this name. The app keeps serving
# between the snapshot and the new container's start, so a review saved in that window is only in the live file; a
# restore that threw it away would lose her words (docs/UPDATE.md, invariant 1).
KEPT_DB="$DATA_DIR/backups/pre-rollback.db"
# Bounded like every other outside step: a snapshot of a few megabytes takes seconds, and a stuck one must end as a
# recorded failure rather than a lock held all night.
SNAPSHOT_TIMEOUT="${SEPIA_SNAPSHOT_TIMEOUT:-120}"

# Whether this run has a snapshot to restore. A board updating from an image older than the snapshot command, or with
# the app stopped, has none, and a rollback then restores the image alone.
SNAPSHOT_TAKEN=no

# Set when a rollback brought the image back but could not put the database with it, which is a different sentence
# from "the rollback failed".
ROLLBACK_DB_FAILED=no

# Set when a rollback kept the database it replaced, so the result can say where it is.
ROLLBACK_DB_KEPT=no

# Contract bounds (api/openapi.yaml): detail is at most 1000 characters and target at most 200.
MAX_DETAIL=1000
MAX_TARGET=200

# The health poll is bounded and its pace is settable, because a test must not wait two minutes to see a failure.
HEALTH_TRIES="${SEPIA_HEALTH_TRIES:-40}"
HEALTH_DELAY="${SEPIA_HEALTH_DELAY:-3}"

log() { printf '%s update.sh: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" >&2; }

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }

# json_escape escapes the two characters that break a JSON string and drops newlines and control characters.
# Every value written below is built here, from a status word, our own sentences, a digest reference or truncated
# command output, so this does not need the full JSON escape table.
json_escape() {
	printf '%s' "$1" | tr -d '\000-\037\177' | sed 's/\\/\\\\/g; s/"/\\"/g'
}

# truncate_detail keeps the failure text readable and inside the contract's limit. Only the tail matters: the last
# lines of a docker failure are the error.
truncate_detail() {
	local text="$1" max="${2:-$MAX_DETAIL}"
	if [ "${#text}" -gt "$max" ]; then
		printf '...%s' "${text: -$max}"
	else
		printf '%s' "$text"
	fi
}

# write_atomically writes a file the app may read at any moment: a rename is the only way to publish content the
# reader cannot catch half-written.
write_atomically() {
	local target="$1" body="$2"
	local tmp="$target.tmp.$$"
	printf '%s\n' "$body" >"$tmp"
	mv -f "$tmp" "$target"
}

write_heartbeat() {
	write_atomically "$HEARTBEAT_FILE" "$(now)"
}

# write_result is the update's outcome. status is ok, failed or skipped; detail is plain text for the panel.
write_result() {
	local status="$1" detail="$2" target="${3:-}"
	detail="$(truncate_detail "$detail")"
	target="$(truncate_detail "$target" "$MAX_TARGET")"
	write_atomically "$RESULT_FILE" "$(printf '{"status":"%s","detail":"%s","target":"%s","finished_at":"%s"}' \
		"$(json_escape "$status")" "$(json_escape "$detail")" "$(json_escape "$target")" "$(now)")"
}

# write_available records what the last check found. current is the app's own version, which the app fills in when
# it serves the response; the watcher only knows what GHCR holds and what .env has pinned.
write_available() {
	local latest="$1" digest="$2" update="$3" error="${4:-}"
	if [ -n "$error" ]; then
		write_atomically "$AVAILABLE_FILE" "$(printf '{"checked_at":"%s","update_available":false,"error":"%s"}' \
			"$(now)" "$(json_escape "$(truncate_detail "$error" 300)")")"
		return
	fi
	write_atomically "$AVAILABLE_FILE" "$(printf '{"latest":"%s","latest_digest":"%s","checked_at":"%s","update_available":%s}' \
		"$(json_escape "$latest")" "$(json_escape "$digest")" "$(now)" "$update")"
}

current_pinned_image() {
	grep '^SEPIA_IMAGE=' "$ENV_FILE" 2>/dev/null | head -1 | cut -d= -f2- || true
}

# set_pinned_image rewrites the one line the compose file interpolates, preserving the file's mode. A temp file and
# a rename mean a crash never leaves .env half written.
set_pinned_image() {
	local value="$1"
	local tmp
	tmp="$(mktemp "$ENV_FILE.XXXXXX")"
	chmod 600 "$tmp"
	grep -v '^SEPIA_IMAGE=' "$ENV_FILE" >"$tmp" || true
	printf 'SEPIA_IMAGE=%s\n' "$value" >>"$tmp"
	mv -f "$tmp" "$ENV_FILE"
}

# image_repo is the image without a tag or digest: ghcr.io/autumnsgrove/sepia.
image_repo() {
	local ref="$1"
	ref="${ref%@*}"
	ref="${ref%:*}"
	printf '%s' "$ref"
}

valid_ref() {
	local ref="$1" repo="$2"
	[ -n "$repo" ] && [[ "$ref" == "$repo@sha256:"* ]] && [[ "${ref##*@}" =~ ^sha256:[0-9a-f]{64}$ ]]
}

# resolve_latest asks GHCR for the digest behind :latest and the version annotation the publish workflow puts on
# the index. It sets RESOLVED_REF and RESOLVED_VERSION, or returns non-zero with RESOLVE_ERROR set.
resolve_latest() {
	RESOLVED_REF=""
	RESOLVED_VERSION=""
	RESOLVE_ERROR=""

	local image repo slug token digest body version
	image="$(current_pinned_image)"
	if [ -z "$image" ]; then
		RESOLVE_ERROR="SEPIA_IMAGE is not set in .env, so there is nothing to compare against."
		return 1
	fi
	repo="$(image_repo "$image")"
	if [[ "$repo" != ghcr.io/* ]]; then
		RESOLVE_ERROR="SEPIA_IMAGE does not name a GHCR image: $repo"
		return 1
	fi
	slug="${repo#ghcr.io/}"

	if ! token="$(timeout 20 curl -fsS --max-time 20 \
		"https://ghcr.io/token?service=ghcr.io&scope=repository:${slug}:pull" 2>"$CMD_LOG")"; then
		RESOLVE_ERROR="GHCR is unreachable: $(truncate_detail "$(cat "$CMD_LOG")" 300)"
		return 1
	fi
	token="$(printf '%s' "$token" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')"
	if [ -z "$token" ]; then
		RESOLVE_ERROR="GHCR returned no token; the image may not be public."
		return 1
	fi

	if ! digest="$(timeout 20 curl -fsSI --max-time 20 \
		-H "Authorization: Bearer $token" \
		-H 'Accept: application/vnd.oci.image.index.v1+json' \
		"https://ghcr.io/v2/${slug}/manifests/latest" 2>"$CMD_LOG" |
		tr -d '\r' | sed -n 's/^[Dd]ocker-[Cc]ontent-[Dd]igest: *//p' | head -1)"; then
		RESOLVE_ERROR="Could not read the latest digest: $(truncate_detail "$(cat "$CMD_LOG")" 300)"
		return 1
	fi
	if ! [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
		RESOLVE_ERROR="GHCR answered without a usable digest."
		return 1
	fi

	# The annotation is a nicety: without it the panel names the build by its short digest instead of its version.
	body="$(timeout 20 curl -fsS --max-time 20 \
		-H "Authorization: Bearer $token" \
		-H 'Accept: application/vnd.oci.image.index.v1+json' \
		"https://ghcr.io/v2/${slug}/manifests/latest" 2>/dev/null || true)"
# GHCR serves the index pretty-printed, with a space after the colon. Both shapes are accepted; the fallback already
	# names the build by its short digest if neither matches.
	version="$(printf '%s' "$body" | sed -n 's/.*"org\.opencontainers\.image\.version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -1)"

	RESOLVED_REF="${repo}@${digest}"
	RESOLVED_VERSION="${version:-sha256:${digest#sha256:}}"
	RESOLVED_VERSION="${RESOLVED_VERSION:0:40}"
	return 0
}

do_check() {
	if ! resolve_latest; then
		log "check failed: $RESOLVE_ERROR"
		write_available "" "" false "$RESOLVE_ERROR"
		return 1
	fi
	local current update=false
	current="$(current_pinned_image)"
	if [ "$current" != "$RESOLVED_REF" ]; then
		update=true
	fi
	write_available "$RESOLVED_VERSION" "$RESOLVED_REF" "$update"
	log "check: $RESOLVED_VERSION at $RESOLVED_REF, update available: $update"
}

# wait_healthy polls the service's own health check. The app is up only when it answers by itself; a running
# container is not the same thing.
wait_healthy() {
	local tries="${1:-$HEALTH_TRIES}" delay="${2:-$HEALTH_DELAY}" i
	for ((i = 0; i < tries; i++)); do
		if timeout 6 curl -fsS --max-time 5 "$HEALTH_URL" 2>/dev/null | grep -q '"status":"ok"'; then
			return 0
		fi
		sleep "$delay"
	done
	return 1
}

# rollback re-pins the previous image, restores its database and tries to bring it back. A false return means the
# board may be down, and the result says so in its own words rather than pretending the old version returned.
rollback() {
	local previous="$1"
	ROLLBACK_DB_FAILED=no
	ROLLBACK_DB_KEPT=no
	if [ -z "$previous" ]; then
		return 1
	fi
	set_pinned_image "$previous"
	if ! restore_snapshot; then
		ROLLBACK_DB_FAILED=yes
	fi
	if ! timeout 60 docker compose up -d --force-recreate --no-deps sepia 2>&1 | tee "$CMD_LOG"; then
		return 1
	fi
	wait_healthy
}

# service_running asks Docker whether the app is up. A container that exists but has stopped is not running: there is
# no live database to snapshot, and the update may be what fixes it.
service_running() {
	local id
	id="$(timeout 20 docker compose ps -q sepia 2>/dev/null | head -1 || true)"
	[ -n "$id" ] && [ "$(timeout 20 docker inspect --format '{{.State.Running}}' "$id" 2>/dev/null || echo false)" = "true" ]
}

# snapshot_before_update asks the running app to copy its database for a rollback to restore. Every failure is a
# refusal that changed nothing, with two exceptions where nothing could be copied in the first place.
snapshot_before_update() {
	SNAPSHOT_TAKEN=no
	if ! service_running; then
		log "sepia is not running, so there is no database to snapshot before the update"
		return 0
	fi
	if ! timeout "$SNAPSHOT_TIMEOUT" docker compose exec -T sepia /sepia snapshot 2>&1 | tee "$CMD_LOG"; then
		if grep -qi 'unknown command' "$CMD_LOG"; then
			# The image running here predates the snapshot command, so refusing would mean the board could never
			# update itself again. This one update installs the command; after it, the snapshot is a requirement.
			log "the installed image has no snapshot command, so this update runs without a snapshot"
			return 0
		fi
		return 1
	fi
	if [ ! -s "$SNAPSHOT_FILE" ]; then
		log "the app reported a snapshot but $SNAPSHOT_FILE is missing or empty"
		printf 'the snapshot command wrote no file at %s\n' "$SNAPSHOT_FILE" >>"$CMD_LOG"
		return 1
	fi
	SNAPSHOT_TAKEN=yes
	log "snapshot taken: $SNAPSHOT_FILE"
	return 0
}

# keep_current_database copies the live database aside before a restore replaces it, so nothing written since the
# snapshot is lost. The WAL is copied with it, because a commit that never reached the database file lives there and
# a copy without it is older than the file it claims to be. The container must already be stopped: a copy of a
# database another process is writing to is not a backup.
keep_current_database() {
	local tmp="$KEPT_DB.tmp.$$"
	# A directory under the file's name is a broken backups directory, and a rename into it would move the copy inside
	# rather than over it, which would look like success.
	if [ -d "$KEPT_DB" ]; then
		return 1
	fi
	if ! cp -p "$DATA_DIR/sepia.db" "$tmp" 2>>"$CMD_LOG"; then
		rm -f "$tmp" 2>/dev/null || true
		return 1
	fi
	if ! mv -f "$tmp" "$KEPT_DB" 2>>"$CMD_LOG"; then
		rm -f "$tmp" 2>/dev/null || true
		return 1
	fi
	if [ -f "$DATA_DIR/sepia.db-wal" ] && ! cp -p "$DATA_DIR/sepia.db-wal" "$KEPT_DB-wal" 2>>"$CMD_LOG"; then
		return 1
	fi
	chmod 600 "$KEPT_DB" 2>/dev/null || true
	return 0
}

# restore_snapshot puts the database back as it was before the update. The container is stopped first: a database
# cannot be replaced under an open connection, and SQLite would replay a leftover WAL over the restored file. The
# snapshot is written to a temp file and renamed over the database, so a copy that fails part way cannot leave a half
# database under the live name.
restore_snapshot() {
	[ "$SNAPSHOT_TAKEN" = "yes" ] || return 0
	if [ ! -f "$SNAPSHOT_FILE" ]; then
		log "the snapshot taken before this update is gone: $SNAPSHOT_FILE"
		return 1
	fi
	timeout 60 docker compose stop sepia >/dev/null 2>&1 || true
	if [ -f "$DATA_DIR/sepia.db" ]; then
		if ! keep_current_database; then
			log "the database as it is now could not be kept at $KEPT_DB, so the snapshot was not restored: the live database is still hers"
			return 1
		fi
		ROLLBACK_DB_KEPT=yes
	fi
	local restored="$DATA_DIR/sepia.db.restoring"
	if ! cp "$SNAPSHOT_FILE" "$restored" 2>>"$CMD_LOG"; then
		rm -f "$restored" 2>/dev/null || true
		log "the snapshot could not be copied back over $DATA_DIR/sepia.db"
		return 1
	fi
	if ! mv -f "$restored" "$DATA_DIR/sepia.db"; then
		rm -f "$restored" 2>/dev/null || true
		return 1
	fi
	chmod 600 "$DATA_DIR/sepia.db" 2>/dev/null || true
	rm -f "$DATA_DIR/sepia.db-wal" "$DATA_DIR/sepia.db-shm"
	log "the database snapshot taken before this update is back in place; the database it replaced is at $KEPT_DB"
	return 0
}

# report_failure writes the failed result, having first put the previous image and its database back. The caller's
# sentence says what went wrong; this adds what the rollback managed.
report_failure() {
	local details="$1" target="$2" previous="$3"
	if rollback "$previous"; then
		if [ "$ROLLBACK_DB_FAILED" = "yes" ]; then
			write_result failed "$details The previous version is running again, but its database could not be restored, so the database may be newer than that version. Check the potato." "$target"
		elif [ "$ROLLBACK_DB_KEPT" = "yes" ]; then
			write_result failed "$details The previous version is running again. The database from before the rollback is kept at data/backups/pre-rollback.db." "$target"
		else
			write_result failed "$details The previous version is running again." "$target"
		fi
	else
		write_result failed "$details The previous version did not come back either; Sepia may be down." "$target"
	fi
}

do_update() {
	local target="$1" previous details
	if ! valid_ref "$target" "$(image_repo "$(current_pinned_image)")"; then
		write_result failed "That is not a digest of this image, so it was refused." "$target"
		return 1
	fi
	previous="$(current_pinned_image)"
	if [ "$previous" = "$target" ]; then
		write_result skipped "That version is already installed." "$target"
		return 0
	fi

	# The migrations only go forward, so a rollback that restores the image and not the database leaves the older binary
	# reading a newer schema. The snapshot comes first, before the checkout, the pin or the container has moved: if it
	# fails, this update changed nothing at all.
	if ! snapshot_before_update; then
		write_result failed "Could not take a database snapshot before updating, so nothing was changed: $(truncate_detail "$(cat "$CMD_LOG")")" "$target"
		return 1
	fi

	# The image alone is not the deployment: the compose file, the config tree and this script all live in the
	# checkout, so a release has to land there too. --ff-only refuses a diverged checkout rather than inventing a
	# merge on the board.
	if ! timeout 60 git -C "$INSTALL_DIR" pull --ff-only origin main 2>&1 | tee "$CMD_LOG"; then
		write_result failed "Could not update the checkout: $(truncate_detail "$(cat "$CMD_LOG")")" "$target"
		return 1
	fi

	set_pinned_image "$target"
	if ! timeout 300 docker compose pull sepia 2>&1 | tee "$CMD_LOG"; then
		set_pinned_image "$previous"
		write_result failed "Could not pull the image: $(truncate_detail "$(cat "$CMD_LOG")")" "$target"
		return 1
	fi

	if ! timeout 60 docker compose up -d --force-recreate --no-deps sepia 2>&1 | tee "$CMD_LOG"; then
		report_failure "Sepia did not start: $(truncate_detail "$(cat "$CMD_LOG")")" "$target" "$previous"
		return 1
	fi

	if ! wait_healthy; then
		details="$(timeout 20 docker compose logs --no-color --tail=30 sepia 2>&1 || true)"
		details="The new version did not pass its health check: $(truncate_detail "$details" 500)"
		report_failure "$details" "$target" "$previous"
		return 1
	fi

	write_result ok "Updated to $(basename "$target")." "$target"
	log "updated to $target"
}

do_restart() {
	if ! timeout 60 docker compose up -d --force-recreate --no-deps sepia 2>&1 | tee "$CMD_LOG"; then
		write_result failed "Sepia did not restart: $(truncate_detail "$(cat "$CMD_LOG")")" "$(current_pinned_image)"
		return 1
	fi
	if ! wait_healthy; then
		write_result failed "Sepia restarted but did not answer its health check." "$(current_pinned_image)"
		return 1
	fi
	write_result ok "Restarted." "$(current_pinned_image)"
}

# read_request fills REQUEST_ACTION and REQUEST_TARGET from the key=value file, ignoring anything else. A malformed
# file is a failed request, not a reason to guess.
read_request() {
	REQUEST_ACTION=""
	REQUEST_TARGET=""
	local key value
	while IFS='=' read -r key value || [ -n "$key" ]; do
		case "$key" in
		action) REQUEST_ACTION="$value" ;;
		target) REQUEST_TARGET="$value" ;;
		esac
	done <"$REQUESTED_FILE"
	[[ "$REQUEST_ACTION" =~ ^(check|update|restart)$ ]]
}

main() {
	case "${1:-}" in
	--heartbeat)
		mkdir -p "$SIGNAL_DIR"
		write_heartbeat
		return 0
		;;
	"" | --check) ;;
	*)
		log "unknown argument: $1"
		return 2
		;;
	esac

	mkdir -p "$SIGNAL_DIR"
	cd "$INSTALL_DIR"
	write_heartbeat

	# A second trigger while an update is in flight is a no-op, not a queued duplicate.
	exec 200>"$LOCK_FILE"
	if ! flock -n 200; then
		log "an update is already running; this run is skipped"
		return 0
	fi

	if [ ! -f "$REQUESTED_FILE" ]; then
		# The timer's backstop with nothing waiting: refresh what is available and stop. The path unit never
		# reaches here, because it fires only when the file exists.
		if ! do_check; then
			write_heartbeat
			return 1
		fi
		write_heartbeat
		return 0
	fi

	if ! read_request; then
		rm -f "$REQUESTED_FILE"
		write_result failed "The update request could not be read." ""
		write_heartbeat
		return 1
	fi

	log "request: $REQUEST_ACTION${REQUEST_TARGET:+ $REQUEST_TARGET}"
	# A failed run exits non-zero so systemd records it as failed and the journal has the reason; the request is
	# still cleared and the heartbeat still written, because leaving either behind is worse than the failure.
	local status=0
	case "$REQUEST_ACTION" in
	check) do_check || status=1 ;;
	update)
		if [ -z "$REQUEST_TARGET" ]; then
			if resolve_latest; then
				REQUEST_TARGET="$RESOLVED_REF"
			else
				write_result failed "$RESOLVE_ERROR" ""
				rm -f "$REQUESTED_FILE"
				write_heartbeat
				return 1
			fi
		fi
		do_update "$REQUEST_TARGET" || status=1
		;;
	restart) do_restart || status=1 ;;
	esac
	rm -f "$REQUESTED_FILE"
	write_heartbeat
	return "$status"
}

main "$@"

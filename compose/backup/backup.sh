#!/usr/bin/env bash
#
# A shim, not the backup. The units installed on the potato before the compose/ -> deploy/ rename still name this
# path, and a unit whose ExecStart is missing writes no receipt at all: the board would stop backing up silently.
# This forwards to the real script so those installed units keep working until they are re-rendered
# (docs/INSTALL.md section 4), and it is deleted once they are.
#
# Nothing in the repository calls this. `internal/archtest/backup_test.go` exercises the real script, not the shim.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "$HERE/../../deploy/backup/backup.sh" "$@"

#!/usr/bin/env bash
#
# A shim, not a watcher. The units installed on the potato before the compose/ -> deploy/ rename still name this path,
# and a unit whose ExecStart is missing writes no result at all: the board would stop updating and stop backing up
# silently, with nothing on the screen to say why. This forwards to the real script so those installed units keep
# working until they are re-rendered (docs/INSTALL.md section 4), and it is deleted once they are.
#
# Nothing in the repository calls this. `bash deploy/watcher/test.sh` exercises the real script, not the shim.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "$HERE/../../deploy/watcher/update.sh" "$@"

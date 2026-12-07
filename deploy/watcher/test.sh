#!/usr/bin/env bash
#
# The watcher's tests. They are Go, not shell: internal/archtest/watcher_test.go drives this script against scripted
# fakes of docker, git and GHCR, which is how every route is exercised without a board (the house pattern named
# deploy/watcher/test.sh, and this is that file's answer). The snapshot, its refusal and the rollback that restores
# the database are among them.
#
#   bash deploy/watcher/test.sh
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
exec go test -count=1 -v -run '^TestWatcher' ./internal/archtest

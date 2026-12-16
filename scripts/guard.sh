#!/usr/bin/env bash
# Guard: the checks that keep a public, CI-gated repository honest.
#
#   scripts/guard.sh embed   only the placeholder may be committed under the embed directory
#   scripts/guard.sh seeds   every fuzz target has a seed corpus
#   scripts/guard.sh live    no test can reach a live provider
#   scripts/guard.sh actions every action is pinned by full commit SHA
#   scripts/guard.sh reviewer the reviewer's guidance is read from the base commit
#   scripts/guard.sh all     all of the above
#
# The secret scan is not here: CI runs the gitleaks action on the pushed range and `make gitleaks` runs it
# locally. One scanner in one place, so the two can never disagree about the version or the rules.
#
# Run from the repository root. Exits non-zero on the first failure, with the name of the rule that broke.

set -euo pipefail

EMBED_DIR="internal/webui/dist"
fail() { printf 'guard: FAIL %s\n' "$*" >&2; exit 1; }

check_embed() {
  # The embed directory is built into the binary. Committing a build there would hide a stale bundle in the
  # repo and let a build artifact drift from its source, so only the placeholder may be tracked.
  local tracked
  tracked="$(git ls-files -- "$EMBED_DIR")"
  local extra
  extra="$(printf '%s\n' "$tracked" | grep -v -x -e "$EMBED_DIR/.gitkeep" -e "" || true)"
  if [ -n "$extra" ]; then
    printf 'tracked files that must not be committed under %s:\n%s\n' "$EMBED_DIR" "$extra" >&2
    fail "embed placeholder"
  fi
  if [ ! -f "$EMBED_DIR/.gitkeep" ]; then
    fail "embed placeholder: $EMBED_DIR/.gitkeep is missing"
  fi
  echo "guard: embed placeholder ok"
}

check_seeds() {
  # A brand-new fuzz target without a corpus spends its first minutes rediscovering the obvious. Every target
  # must ship seeds, either as f.Add calls in the test or as files under testdata/fuzz/<Name>.
  local missing=0
  while IFS= read -r target; do
    [ -n "$target" ] || continue
    local file pkg dir
    file="$(grep -rlE "^func ${target}\(" --include='*_test.go' . | head -1)"
    [ -n "$file" ] || { echo "guard: cannot find ${target}" >&2; missing=1; continue; }
    pkg="$(dirname "$file")"
    dir="$pkg/testdata/fuzz/$target"
    if grep -qE '^\s*f\.Add\(' "$file" || { [ -d "$dir" ] && [ -n "$(ls -A "$dir")" ]; }; then
      echo "guard: seed corpus ok for $target"
    else
      echo "guard: no seed corpus for $target ($file)" >&2
      missing=1
    fi
  done < <(grep -rhoE '^func (Fuzz[A-Za-z0-9_]+)' --include='*_test.go' . | awk '{print $2}' | sort -u)
  [ "$missing" -eq 0 ] || fail "fuzz seed corpora"
}

check_live() {
  # Nothing in a test may reach a live provider: the world's fakes are the only allowed peer. This looks for
  # the three shapes a live call takes, not for the words, so a fixture may still name a host.
  local hits
  hits="$(grep -rnE \
      -e '\bhttp\.(Get|Post|Head)\(' \
      -e 'http\.DefaultClient' \
      -e 'net\.Dial\(|net\.DialTimeout\(' \
      --include='*_test.go' . || true)"
  if [ -n "$hits" ]; then
    printf 'tests that dial the network directly:\n%s\n' "$hits" >&2
    fail "live provider in tests"
  fi
  # A test that names a real endpoint is almost always a test that means to call it.
  local hosts
  hosts="$(grep -rnE \
      -e 'https://(api\.themoviedb\.org|openlibrary\.org|openrouter\.ai|musicbrainz\.org|coverartarchive\.org|itunes\.apple\.com|([a-z0-9-]+\.)*mzstatic\.com)' \
      --include='*_test.go' . | grep -v 'internal/world' || true)"
  if [ -n "$hosts" ]; then
    printf 'tests naming a live endpoint:\n%s\n' "$hosts" >&2
    fail "live provider in tests"
  fi
  echo "guard: no live provider in tests"
}

check_actions() {
  # `CI.md` 4.3: a third-party action is pinned by full commit SHA with its version beside it, because a
  # moved tag hands whatever it points at a job's token. The one exception is `pi-review`'s reusable
  # workflow, which is first-party and deliberately runs from `@main` so a fix reaches this repository
  # without a commit here (`pi-review.yml` says so in its header).
  local bad
  bad="$(grep -rnE '^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]' --include='*.yml' --include='*.yaml' .github/workflows/ \
    | grep -v 'AutumnsGrove/pi-extensions/.github/workflows/pi-review-reusable.yml@main' \
    | grep -vE '@[0-9a-f]{40}[[:space:]]+#[[:space:]]*v?[0-9]' || true)"
  if [ -n "$bad" ]; then
    printf 'actions that are not pinned by full commit SHA with a version comment:\n%s\n' "$bad" >&2
    fail "actions pinned by SHA"
  fi
  echo "guard: every action is pinned by SHA"
}

check_reviewer() {
  # The reviewer is pi-review, and this repository commits only its caller: the job body lives in
  # AutumnsGrove/pi-extensions, called at @main, and that workflow lifts .github/REVIEW.md and CLAUDE.md out of
  # the pull request's base commit before the review starts. A pull request that could rewrite its own
  # reviewer's instructions would be reviewing itself, so a fetch of the base is the protection, not the copy
  # in the checkout. The fetch is not in this repository, so what is asserted here is that the caller still
  # points at it, is still the generator's output, and that no second reader has appeared beside it.
  local caller=".github/workflows/pi-review.yml" settings=".github/pi-review.json"
  [ -f "$caller" ] || fail "reviewer: $caller is missing, so nothing reads a pull request"
  [ -f "$settings" ] || fail "reviewer: $settings is missing, so the caller has nothing to be generated from"
  grep -qF -- 'uses: AutumnsGrove/pi-extensions/.github/workflows/pi-review-reusable.yml@main' "$caller" \
    || fail "reviewer: the caller does not call the pi-review job"
  grep -qF -- "settings-path: '.github/pi-review.json'" "$caller" \
    || fail "reviewer: the job is not pointed at this repository's settings"
  # The header is what a hand-edit breaks, and regenerating is the only supported way to change the caller.
  grep -qF -- 'Generated by pi-review from .github/pi-review.json' "$caller" \
    || fail "reviewer: the caller is not the generated file"
  local others
  others="$(ls .github/workflows/claude*.yml 2>/dev/null || true)"
  [ -z "$others" ] || fail "reviewer: a Claude workflow is back, so two readers would review every pull request: $others"
  echo "guard: the reviewer is pi-review, and its caller is the generated one"
}

case "${1:-all}" in
  embed)    check_embed ;;
  seeds)    check_seeds ;;
  live)     check_live ;;
  actions)  check_actions ;;
  reviewer) check_reviewer ;;
  all)
    check_embed
    check_seeds
    check_live
    check_actions
    check_reviewer
    echo "guard: all green"
    ;;
  *) echo "usage: $0 [embed|seeds|live|actions|reviewer|all]" >&2; exit 2 ;;
esac

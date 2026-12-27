#!/bin/sh
# Run the checks the repository declares in .tsune/checks.yaml. When one
# fails, one agent gets its output and one round to fix it, and the second run
# decides. tsune check gets the base branch from the forge, and passes when the
# branch has no commits beyond it.
set -e
# Git that asks the forge for nothing gets no token.
without_token() (
  for name in $(env | LC_ALL=C sed -n 's/^\(TSUNE_FORGE_READ_TOKEN_[0-9]*\)=.*/\1/p'); do unset "$name"; done
  unset TSUNE_FORGE_TOKEN GH_TOKEN GITHUB_TOKEN TSUNE_FORGE_AGENT_TOKEN
  "$@"
)
status=0
tsune check || status=$?
[ "$status" != 0 ] || exit 0
# Without checks.json no check ran to its end, such as when checks.yaml does not
# parse, and an agent has nothing to fix.
[ -f "$TSUNE_DIR/checks.json" ] || exit "$status"
tsune agent fix-checks
# Only commits are pushed, so a fix left uncommitted would pass here and fail
# in CI.
if ! without_token git diff --quiet HEAD; then
  echo "check: files still have uncommitted changes after fix-checks" >&2
  exit 1
fi
tsune check

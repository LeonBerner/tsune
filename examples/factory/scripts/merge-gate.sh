#!/bin/sh
# Judge whether the pull request is safe to auto-merge under the merge policy.
# The judge runs without forge tokens, so it cannot push, comment or merge as
# Tsune. It still has the network access its runner gives it, such as to its
# model provider.
# Skips branches with no commits beyond the base branch or unaccepted reviews.
set -e
# Git that asks the forge for nothing gets no token.
without_token() (
  for name in $(env | sed -n 's/^\(TSUNE_FORGE_READ_TOKEN_[0-9]*\)=.*/\1/p'); do unset "$name"; done
  unset TSUNE_FORGE_TOKEN GH_TOKEN GITHUB_TOKEN TSUNE_FORGE_AGENT_TOKEN
  "$@"
)
rm -f "$TSUNE_DIR/merge-gate.json"
base_ref="${TSUNE_BASE_REF:-refs/remotes/origin/HEAD}"
ahead=$(without_token git rev-list --count "$base_ref..HEAD")
if [ "$ahead" = 0 ]; then
  exit 0
fi
if [ -f "$TSUNE_DIR/review.json" ] && [ "$(tsune verdict)" != accepted ]; then
  exit 0
fi
env -u TSUNE_FORGE_TOKEN -u GH_TOKEN -u GITHUB_TOKEN -u TSUNE_FORGE_AGENT_TOKEN tsune agent merge-gate
tsune gate --tripwire --base "$base_ref"

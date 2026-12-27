#!/bin/sh
# Judge whether the pull request is safe to auto-merge under the merge policy.
# The judge runs without forge tokens, so it cannot push, comment or merge as
# Tsune. It still has the network access its runner gives it, such as to its
# model provider.
# Skips a pull request whose review was not accepted. The tripwire then looks at
# the change since the base branch, which tsune gate gets from the forge.
set -e
rm -f "$TSUNE_DIR/merge-gate.json"
if [ -f "$TSUNE_DIR/review.json" ] && [ "$(tsune verdict)" != accepted ]; then
  exit 0
fi
env -u TSUNE_FORGE_TOKEN -u GH_TOKEN -u GITHUB_TOKEN -u TSUNE_FORGE_AGENT_TOKEN tsune agent merge-gate
tsune gate --tripwire

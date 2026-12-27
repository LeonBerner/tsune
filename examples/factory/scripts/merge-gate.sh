#!/bin/sh
# Judge whether the pull request is safe to auto-merge under the merge policy.
# The judge runs without forge tokens, so it cannot push, comment or merge as
# Tsune. It still has the network access its runner gives it, such as to its
# model provider.
#
# Skips a pull request whose review was not accepted, or whose branch has no
# commits beyond the base branch. Then no merge-gate.json is left, so
# tsune merge --require-gate holds the merge.
#
# The judge reads the change since the commit of the base branch, and the merge
# policy at the commit of the default branch. tsune base gets both from the forge.
set -e
rm -f "$TSUNE_DIR/merge-gate.json"
if [ -f "$TSUNE_DIR/review.json" ] && [ "$(tsune verdict)" != accepted ]; then
  exit 0
fi
status=0
base=$(tsune base) || status=$?
# Exit code 3 means only that there is no work beyond the base branch.
[ "$status" != 3 ] || exit 0
[ "$status" = 0 ] || exit "$status"
policy=$(tsune base --default-branch)
# An earlier step can write replacements and grafts for a commit, so git of the
# judge uses none.
env -u TSUNE_FORGE_TOKEN -u GH_TOKEN -u GITHUB_TOKEN -u TSUNE_FORGE_AGENT_TOKEN \
  TSUNE_BASE_REF="$base" TSUNE_POLICY_REF="$policy" \
  GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null/none \
  tsune agent merge-gate
tsune gate --tripwire

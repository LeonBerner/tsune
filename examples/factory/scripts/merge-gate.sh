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
# An earlier step can write the settings and the history of the repository, so these
# variables decide what git shows to the judge.
(
  for name in TSUNE_FORGE_TOKEN GH_TOKEN GITHUB_TOKEN TSUNE_FORGE_AGENT_TOKEN \
    $(env | LC_ALL=C sed -n 's/^\(TSUNE_FORGE_READ_TOKEN_[0-9]*\)=.*/\1/p'); do unset "$name"; done
  count=${GIT_CONFIG_COUNT:-0}
  for setting in core.commitGraph=false core.useReplaceRefs=false core.quotePath=true \
    diff.relative=false diff.noprefix=false diff.mnemonicPrefix=false diff.srcPrefix=a/ diff.dstPrefix=b/ \
    diff.submodule=short diff.statNameWidth=0; do
    export "GIT_CONFIG_KEY_$count=${setting%%=*}" "GIT_CONFIG_VALUE_$count=${setting#*=}"
    count=$((count + 1))
  done
  export GIT_CONFIG_COUNT="$count" GIT_NO_REPLACE_OBJECTS=1 GIT_GRAFT_FILE=/dev/null/none GIT_SHALLOW_FILE=
  export TSUNE_BASE_REF="$base" TSUNE_POLICY_REF="$policy"
  tsune agent merge-gate
)
tsune gate --tripwire

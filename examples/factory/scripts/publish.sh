#!/bin/sh
# Push the branch, have agents/publish.md write the pull request's title and
# body, then open it. The agent gets a token that only reads, so this script,
# not the agent, opens the pull request. A push the forge rejects fails the
# step with the forge's answer, so the job fails and the merge step never runs.
# A branch with no commits beyond the base branch needed no change, so nothing
# is pushed.
set -e
# Git that asks the forge for nothing gets no token.
without_token() (
  for name in $(env | sed -n 's/^\(TSUNE_FORGE_READ_TOKEN_[0-9]*\)=.*/\1/p'); do unset "$name"; done
  unset TSUNE_FORGE_TOKEN GH_TOKEN GITHUB_TOKEN TSUNE_FORGE_AGENT_TOKEN
  "$@"
)
base_ref="${TSUNE_BASE_REF:-refs/remotes/origin/HEAD}"
ahead=$(without_token git rev-list --count "$base_ref..HEAD")
if [ "$ahead" = 0 ]; then
  [ -s "$TSUNE_DIR/result.md" ] || echo "The work needed no change." > "$TSUNE_DIR/result.md"
  exit 0
fi
tsune push
rm -f "$TSUNE_DIR/pr-title.txt" "$TSUNE_DIR/pr-body.md"
tsune agent publish
for file in pr-title.txt pr-body.md; do
  if [ ! -s "$TSUNE_DIR/$file" ]; then
    echo "publish: the agent wrote no $file" >&2
    exit 1
  fi
done
url=$(tsune pr open --title "$(head -n 1 "$TSUNE_DIR/pr-title.txt")" --body-file "$TSUNE_DIR/pr-body.md")
echo "Opened: $url" > "$TSUNE_DIR/result.md"

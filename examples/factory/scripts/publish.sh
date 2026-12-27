#!/bin/sh
# Push the branch, have agents/publish.md write the pull request's title and
# body, then open it. The agent gets a token that only reads, so this script,
# not the agent, opens the pull request. A push the forge rejects fails the
# step with the forge's answer, so the job fails and the merge step never runs.
# tsune push gets the base branch from the forge. Its exit code 3 means only
# that the branch has no commits beyond it, so the work needed no change.
set -e
status=0
tsune push || status=$?
if [ "$status" = 3 ]; then
  [ -s "$TSUNE_DIR/result.md" ] || echo "The work needed no change." > "$TSUNE_DIR/result.md"
  exit 0
fi
[ "$status" = 0 ] || exit "$status"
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

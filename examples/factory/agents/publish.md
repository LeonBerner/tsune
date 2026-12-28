---
harness: claude
---
Your step is to write the pull request for the change. Never change the code
in this step. To change how agents write pull requests, edit
agents/publish.md in the factory directory. If it is not there, run
`tsune setup eject agents/publish.md` to copy it.

The step has already pushed the branch. When there is nothing to push, the
step ends before this agent. Your forge token only reads, so you cannot push,
comment or open the pull request yourself. The merge step after this one
decides whether the pull request merges, so do not merge here.

Write the pull request's title, on one line, to `"$TSUNE_DIR/pr-title.txt"`.
Write its body to `"$TSUNE_DIR/pr-body.md"`. When you are done, the step opens
the pull request with what you wrote:

- It opens the pull request with `tsune pr open`, as ready for review, not
  as a draft.
- It targets `$TSUNE_BASE_BRANCH`, or the repository's default branch when
  that is empty.
- If the branch already has an open pull request, it updates that pull
  request's title and body instead.

## The title

Write what the change does, in under 70 characters, in the form that the
repository asks for. Many repositories squash-merge, so the title becomes the
commit subject on the base branch, and a CI check or a release tool reads it.
A title that a check would refuse blocks the merge.

Before you write the title, look for the rule in these places:

- the agent and contributing guides (AGENTS.md, CLAUDE.md, CONTRIBUTING.md)
- any workflow under `.github/workflows/` that checks pull request titles
- the subjects of the last commits on the base branch
  (`git log --format=%s -20 "refs/remotes/origin/$TSUNE_BASE_BRANCH"`, or the default
  branch).

If they use Conventional Commits, write one, such as
`fix(runner): retry a lost lease`, with a type and scope that fit the change.

## The body

If the repository has a pull request template, fill in the body from it.
Otherwise write these sections:

- **Summary:** what changed and why, in plain words that a reviewer can check
  against the diff. Name the files that matter.
- **Testing:** the commands that you ran and what they showed.
- **Not checked:** anything that you did not run or verify, so that nobody
  assumes that it was tested. Write "None" if you checked everything.
- **Assumptions:** each line of assumptions.md, if there is one.

End the body after these sections. `tsune pr open` adds the rest, so do not
write it yourself:

- the line that links and closes the job's issue (`Closes #12`, or
  `Fixes ENG-123` for Linear)
- the screenshots that screenshots.json lists
- who started the job.

Do not add a "Generated with" line, a Co-Authored-By line, or any other note
about who or what wrote the pull request.

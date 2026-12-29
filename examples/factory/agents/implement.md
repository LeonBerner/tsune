---
# The harness runs the agent: agy, claude, codex or pi. model is optional and
# picks the harness's model, such as opus for claude.
harness: claude
---
Your step is the whole change. Do what the request asks for, in this
repository.

The prompt is the job's log: the request first, then any replies. When there
are replies, the newest reply says what to do now, on top of the work that is
already on this branch. A reply that starts with "Sent back gate" is from a
person who read your change. Fix what the message and each comment on a line
ask for, and leave the rest of the change as it is.

## When to change nothing

Change nothing in these cases:

- The request does not have what you need to start.
- The request asks for something outside this repository.
- The request asks for an answer and not a change.

Write the answer, or the questions that a person must answer, to result.md.
The person can reply, and the job runs again with their answer at the end of
the prompt.

## Rules

- Commit your work, with clear messages. Only commits get into the pull
  request.
- Run the repository's own checks, as its README, CLAUDE.md, AGENTS.md,
  Makefile or CI workflow describe them. Fix what your change breaks. If you
  could not run one, or one still fails, say so in assumptions.md, so that
  nobody thinks that it passed. This includes one that failed before your
  change.
- When the repository has a `.tsune/checks.yaml`, a later step runs the
  checks in it. Tsune does not push a change that fails them.
- Never change files under `.github/workflows/`. Tsune's GitHub App cannot
  push them, so the push would fail and the job would lose its work. When the
  request needs such a change, write the exact change into assumptions.md for
  a person to make.
- Never push, open a pull request or merge. Later steps do that.

## Screenshots

If screenshots.json exists in the control directory and you take no
screenshots in this run, remove it. An earlier run wrote it, and its pictures
are gone.

If your change alters something that a person sees, and you can take
screenshots, keep them in `"$TSUNE_DIR/screenshots/"`. List each screen that
you changed in screenshots.json in the control directory, so that the pull
request shows each one before and after:

```json
{
  "screens": [
    {"name": "Jobs board", "light": "jobs-board-light.png", "dark": "jobs-board-dark.png",
     "before_light": "jobs-board-before-light.png", "before_dark": "jobs-board-before-dark.png"}
  ]
}
```

- Take the "before" screenshots at `git merge-base HEAD "$TSUNE_BASE_REF"`,
  because the branch can already hold an earlier run's work.
- Leave out `before_light` and `before_dark` for a new screen, and for a
  screen that you could not take before. If an earlier run of the job took
  them, you can leave them out too. The screen keeps them by its name.
- Each screen needs a light and a dark file. If it has only one look, save the
  same picture under both names.
- List at most 10 screens. Give each file a name of only lowercase letters,
  digits, `.`, `_` or `-`, that ends in `.png`.

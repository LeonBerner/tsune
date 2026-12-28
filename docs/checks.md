# Checks

A repository can declare two kinds of checks of its own. A **repository check**, such as a linter or
the unit tests, runs on every change before the push. A **formal check** covers every case of one
property, and runs only when a change touches the code that it covers. A repository check that fails
stops the push, and a formal check that fails holds the [merge](merging.md).

## Add repository checks

A repository declares the checks that every change must pass, such as its linter and its unit
tests. Tsune runs them after `implement` and before the push, so a change that fails one never
reaches the forge.

1. Write `.tsune/checks.yaml` in the repository, with the keys from
   [Repository check keys](#repository-check-keys):

   ```yaml
   checks:
     - name: lint
       command: just lint
     - name: unit
       command: go test ./...
       timeout: 10m
   ```

2. Install the tools that the checks need on every runner. Declare what runs there and leave the
   rest to CI, which still runs on the pull request.
3. Commit the file to the base branch. The push guard holds this change, and the tripwire sends it
   to a person. The file decides what later changes must pass.

## Add a formal check

A formal check covers every case in a stated scope, such as every order of steps in a model. A
test covers only the cases that someone wrote down. Agents can write and maintain the checks. The `core`
skill has a [playbook](../skills/core/playbooks/formal-verification.md) for that, and an agent follows it if
[its step names the skill](agents-and-skills.md#use-our-way-of-working).

1. Make the folder `.tsune/verify/<name>/` in the repository.
2. Put what the check depends on in the folder: the model, its constants, and a script for
   `command` to run. The tripwire covers no file of the check outside `.tsune/`.
3. Write `.tsune/verify/<name>/SKILL.md`, with front matter that has the keys from
   [Formal check keys](#formal-check-keys):

   ```markdown
   ---
   name: outbox-delivery
   description: Use when changing how outbox rows are claimed, sent or marked.
   tool: tlc
   command: just verify-outbox
   covers:
     - internal/engine/outbox.go
     - internal/jobs/store/outbox.go#claim
   sync_commit: 4f2c9e1
   ---
   Property: a row written in a committed transaction is eventually sent at least once.
   Harm if broken: a webhook or tracker update is silently lost.
   ```

4. Commit the folder to the base branch.

Then make a pipeline run the checks.

**Caution:** Do all of these steps before you rely on a formal check. The `default` pipeline does not
run formal checks. It merges without them, and it gives no warning.

1. Install the [`formal-verify` recipe](recipes.md#formal-checks-before-the-merge).
2. Set `server.default_pipeline: formal-verify` in `config.yaml`, or name `formal-verify` in a job. If a
   tracker has a `pipeline` setting of its own, change that setting too.
3. Run `tsune reload`.

The recipe is the `default` pipeline with a `verify` step in its merge gate run, after `merge-gate`
and last before `merge`. No agent runs between the checks and the merge. In a repository with no
formal checks, it merges as `default` does.

## Repository check keys

| Key | Value |
| --- | --- |
| `name` | A name of its own: at most 40 lowercase letters, digits, `-` and `_` |
| `command` | What to run, with `sh -c` from the repository's root. The check passes when it exits 0 |
| `timeout` | Stop the check after this long, which fails it. Optional: without it only the step's timeout counts |

A file lists 1 to 20 checks. A file that does not parse, has another key or lists no checks fails
the step, so a broken file never passes as no file. A repository without the file runs nothing.

## Formal check keys

| Key | Value |
| --- | --- |
| `name` | The name of the check's folder |
| `description` | When an agent should read the check |
| `tool` | What the check runs on, such as `tlc` |
| `command` | The one command that runs the check, from the repository's root. The check passes when it exits 0 |
| `covers` | The files and folders the check describes, from the repository's root. `path#symbol` narrows a Go file to one top-level declaration: a function, a method as `Type.Method` or `Method`, a type, a constant or a variable. In any other file, and in a Go file that does not parse, the whole file counts |
| `sync_commit` | The commit at which the check last described the code it covers. Name a commit on the base branch, so that every clone has it |

## Formal check results

| Result | When |
| --- | --- |
| `fail` | `command` failed, or the check cannot be read. A check that cannot be read, such as a folder with no `SKILL.md`, fails on every change, because nothing says what it covers |
| `drift` | `command` passed, but the covered code is not what it was at `sync_commit`, and the change updates nothing in the check's folder. A `sync_commit` that is not in the repository drifts too |
| `pass` | `command` passed, and the check still describes the code |

## How it works

### Repository checks

`tsune check` gets the base branch from the forge and reads `.tsune/checks.yaml` there, never from the
change. [The base of the checks](#the-base-of-the-checks) has the details. It runs every check in order,
even after one fails. It runs them without the step's forge token, because a check runs the change's own
code. It writes [`checks.json`](step-reference.md#control-files) and fails when a check failed. Its last
line names the checks that failed, so the job's result does too.

`HEAD` names the commit that gets checked and pushed, so a check must not move it. If a check moves
`HEAD` to another commit, the step fails at once and leaves no `checks.json`.

The default pipeline's `check` step runs `scripts/check.sh`. When a check fails, the `fix-checks`
agent gets its output and one round to fix it and commit. Then the checks run again, and the second
run decides. A check that still fails fails the job before anything is pushed, and its output is in
the step's log.

The step also fails when the agent leaves tracked files with uncommitted changes,
because only commits are pushed. When the branch has no commits beyond the base branch, `tsune check` runs
nothing and passes. A [PR Steward](pr-steward.md) run goes through the same step.

### Formal checks

A [repository check](#repository-checks) runs on every change and fails the job before the push. A
formal check runs only when a change touches the code that it covers, and it holds the merge. Tsune
runs the checks, and Go code decides whether a result holds the merge.

`tsune verify` gets the base branch from the forge and reads the checks there, never from the change.
[The base of the checks](#the-base-of-the-checks) has the details. For each check whose covered code the
change touches since the merge base, it runs `command` and records one result. The results go to
`verify.json` in the control directory, with the head commit that they are for. Each command runs
without the step's forge token, because it runs the change's own code.

The step fails only when it cannot read the repository or get the base branch. A failed check holds the pull request and
does not fail the job. `tsune merge` reads `verify.json` when there is one. A check that failed or
drifted leaves the pull request open, and the merge gate's comment says why.

The tripwire sends any change under `.tsune/verify/` to a person. It does this in
`tsune gate --tripwire` and again in the control plane's check of the forge's diff. No change
weakens a check without a person seeing it. Together these rules send every change to covered code
to a person. Such a change drifts unless it updates its check, and an update to the check trips the
tripwire.

### The base of the checks

`tsune check` and `tsune verify` ask the forge for the base branch each time that they run. The base branch is
`$TSUNE_BASE_BRANCH`, or the default branch of the forge when that is empty. No ref of the workspace decides
if the checks run, and which ones. The log has a line such as `▸ Get origin/main from the forge`. Only an
[eval job](evals.md#try-a-factory-change-on-past-jobs) has a fixed commit instead, `$TSUNE_BASE_SHA`.

When the forge does not give the base branch in 5 minutes, or refuses it, nothing is checked and the step
fails. A `checks.json` or `verify.json` of an earlier step is then gone, so no script reads an old result.
Run the job again from the step when the forge answers.

## Limits

- The command of a repository check comes from the base branch, but it runs files of the change, such as the
  `justfile`. To hold a change to such a file, add it to `protect` in the
  [push guard](push-guard.md#change-the-push-guard). A list there replaces the default one, so name the
  default paths too.
- The tripwire covers the files of a formal check only in `.tsune/`. It does not cover a file outside it, such as a
  recipe in the repository's `justfile`.
- Repository checks need their tools on the runner. CI still runs everything on the pull request.

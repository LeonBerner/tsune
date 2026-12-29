# Merging

Tsune can merge a job's pull request without a person, but only when every check agrees that the
change is safe. The push guard and the repository checks act before the branch leaves the
workspace. The repository's CI runs after the push. The merge gate, the tripwire and the formal
checks act before the merge. Every project starts in observe mode, where the merge gate only
comments, and a person merges.

## Roll out auto-merge

Run observe mode for a week before you let a project merge by itself. Each project leaves observe
mode on its own, so one project's auto-merge says nothing about the next one's.

1. Choose a merge policy and commit it, as [Choose a merge policy](#choose-a-merge-policy) says.
2. Let the project's jobs run for a week. The merge gate judges every pull request and comments
   its verdict, its risk and its reason. It merges nothing.
3. Read the project's agreement in the Merge gate panel on Insights, or beside its switch on
   Settings → Projects. [Agreement](#agreement) says how Tsune counts it.
4. Look first at the pull requests where the gate was too loose. With auto-merge on, Tsune would
   merge them.
5. Add those edge cases to `.tsune/merge-policy.md` on `main`.
6. When the gate matches your judgment, turn on the project's auto-merge. An admin turns on the
   Auto-merge switch on Settings → Projects. For a project that `config.yaml` lists, set
   `auto_merge: true` under `projects` and run `tsune reload`.

You can also turn auto-merge on at once. You can turn it off again at any time. A pull request
that already waits for its checks then stays open too. Tsune shows the agreement and leaves the
decision to you: it never turns auto-merge on by itself.

## Choose a merge policy

A merge policy tells the `merge-gate` step which pull requests are safe to merge by themselves. The
others wait for a person. Tsune merges only once CI and any review pass too. It is a plain Markdown
file.

The right bar depends on the blast radius and the size of the team. A small team with shared
context and fast rollbacks can merge more by itself. A regulated or mission-critical system should keep people on all runtime
code. Start from one question: "Which risks do our pull requests manage here, and what can one
`git revert` undo safely?"

1. Pick the closest match in [Starter policies](#starter-policies).
2. Copy it to `.tsune/merge-policy.md` in the repository.
3. Commit it to the repository's default branch. The merge gate reads the policy only from there.

If a repository has no `.tsune/merge-policy.md`, the gate uses `prompts/merge-policy.md` in the [factory directory](factory.md). If
that directory has no such file, the gate uses the built-in policy,
[`examples/factory/prompts/merge-policy.md`](../examples/factory/prompts/merge-policy.md).

## Observe one pipeline

One pipeline can stay in observe mode in a project that merges by itself. Its merge gate still comments
on each pull request, and a person merges.

1. Write a pipeline with a description that extends `default`, and change its `merge` step:

   ```yaml
   extends: default
   steps:
     - name: merge
       run: TSUNE_AUTO_MERGE=false tsune merge --without-review --require-gate
   ```

2. Run `tsune setup check`, then `tsune reload`.

## Run a pipeline without the merge gate

A pipeline can merge with no judgment of the merge gate. Tsune still merges only when the project's `auto_merge` is on. An
inherited step cannot be removed, so this pipeline has all its steps, and no `extends`:

```yaml
# pipelines/no-merge-gate.yaml
description: Run the default steps, and merge with no judgment of the merge gate.
merge_gate_run: merge

steps:
  - name: checkout
    run: checkout.sh
  - name: implement
    agent: implement
  - name: check
    run: check.sh
  - name: publish
    run: publish.sh
  - name: merge
    run: tsune merge --without-review
```

- `merge_gate_run` must name the `merge` step or a step before it. Without it, the factory does not load.
- Leave out `--require-gate`.
- If the pipeline has a `review` step in its merge gate run, leave out `--without-review` too.

## Starter policies

Copy one of these to `.tsune/merge-policy.md` on the default branch:

| Example | Best for | Auto-merges | Always requires a human |
| --- | --- | --- | --- |
| [`conservative.md`](../examples/merge-policies/conservative.md) | Week 1 rollout or cautious teams | Pure tests, docs, copy (< 300 lines) | All production code, migrations, auth, CI, deps |
| [`balanced.md`](../examples/merge-policies/balanced.md) | Standard SaaS teams | Reversible features, UI, fixes, refactors, tests, docs (< 400 lines) | Migrations, auth/secrets, billing/breaking APIs, CI/deploy/deps, large PRs, weakened tests |
| [`fast-startup.md`](../examples/merge-policies/fast-startup.md) | Solo builders & small high-context teams | Almost all 1-revert product work, UI, minor deps | Destructive migrations, auth/tenancy/secrets, billing, deploy/CI, weakened tests |
| [`strict-fintech.md`](../examples/merge-policies/strict-fintech.md) | Fintech, healthcare, mission-critical systems | Docs and additive tests only (< 200 lines) | All runtime code, queries, auth/PII/crypto, money, CI/infra, any dependency bump |

The shipped default, `prompts/merge-policy.md`, approves normal, reversible work: features, UI
updates, bug fixes, refactors, tests and documentation. It requires a person for changes with a
large blast radius or that are hard to revert:

- database migrations and schema changes
- logic for auth, sessions, tokens or secrets
- billing, or breaking public APIs
- CI, deployment and dependency upgrades
- changes that weaken tests or safety checks

## Merge rules

`tsune merge` is code, not an agent. The default pipeline runs
`tsune merge --without-review --require-gate`. A pipeline with a review step runs
`tsune merge --require-gate`. The control plane merges a pull request with `gh pr merge` only
when all of these are true:

- The [merge gate run](#merge-gate-run) handed the pull request over and named the head that it
  got. The control plane ignores a hand-off from any other run.
- The pipeline has a step whose `run:` is exactly `tsune merge` with its flags. An optional
  `TSUNE_AUTO_MERGE=false` prefix turns on observe mode.
- The project's `auto_merge` is on. The control plane checks its own setting, whatever a step
  says.
- If the pipeline requires a review step (`tsune merge --require-gate`, without
  `--without-review`), `review.json` is valid with the verdict `accepted`. A missing review leaves
  the pull request open. The default pipeline passes `--without-review`, so it needs no
  `review.json`.
- `merge-gate.json` is valid, with `decision: "approve"` and `risk: "low"`. `--require-gate`
  requires the file, as in the default pipeline. The control plane enforces it whenever it exists.
- Every check on the pull request passed. A failed check fails the job, even when the pull request
  would stay open anyway.
- Every formal check passed, when the pipeline runs `tsune verify`. A `verify.json` for another
  head, or one that is not valid, holds the merge.
- The pull request's head is still the commit that the merge step saw. It can also be the commit
  that the control plane's own [branch update](#branch-updates) made from it. A commit pushed after the
  run leaves the pull request open for a person.
- The tripwire finds nothing in the forge's own diff of the pull request, and the forge sends the
  diff whole.
- That diff shows each file that the merge changes. If Tsune is not certain of this, it
  [updates the branch](#branch-updates) first.
- No review comment that asks for changes waits, and Tsune can find out whether each comment
  counts ([PR Steward](pr-steward.md#review-comments)).
- A linked job that another job started with `on_pr` merges only after that job merged
  ([Jobs under another job](linked-jobs.md#jobs-under-another-job)).
- The job is not a [forked job](run-api.md#fork-a-job). Its pull request does the same work as the
  pull request of another job, so a person picks the one to merge.

Anything else leaves the pull request open for a person. A `medium` or `high` risk change stays open
with the gate's judgment on it as a comment.

A person merges the pull request on the forge. Tsune sees the merge within about a minute, and then
the job is done. The rules of the forge decide who may merge, and which approvals count.

The verdict is for the commit that the comment of the merge gate names. If the pull request has later
commits, review them before you merge. You can also let the forge dismiss old approvals after a push.

The forge counts the approval of the person who started the job.
[Merges by a person](../SECURITY.md#merges-by-a-person) says how to require one from another person.

## Outcome labels

`tsune merge` posts the gate's judgment as a comment through the job's forge. It also labels the
pull request with its outcome:

| Label | Outcome |
| --- | --- |
| `merge-gate:auto-merge` | The gate approved it, and the project's auto-merge is on |
| `merge-gate:human-review` | The gate wants a person |
| `merge-gate:tripwire` | The tripwire sent it to a person |
| `merge-gate:observe` | The project is in observe mode, so a person merges |

## Verdict files

| File or command | What it holds or does |
| --- | --- |
| `merge-gate.json` | The gate's verdict: `decision: "approve"` with `risk: "low"`, or `decision: "human_review"` with `risk: "medium"` or `"high"`, and a reason |
| `tsune gate` | Validates and prints `merge-gate.json` |
| `tsune gate --tripwire` | Gets the base branch from the forge, runs the tripwire on what the branch changes beyond it, and rewrites `merge-gate.json` when it finds something |
| `review.json` | A review step's verdict. [PR Steward](pr-steward.md#review-pipelines) says how review pipelines use it |
| `tsune verdict` | Prints the verdict in `review.json`, for scripts |
| `verify.json` | The formal checks' results, with the head commit they are for |

## Agreement

**Agreement** is how often the merge gate's verdict matched what a person did with the pull request.
The first thing a person does with a pull request answers the gate's verdict on it:

| What happened | The gate approved at low risk | Any other verdict |
| --- | --- | --- |
| A person merged it as it was judged | Agreed | Too strict |
| A person merged it after a person added commits to it | Too loose | Agreed |
| A person replied to the job or ran it again | Too loose | Agreed |
| A person closed it | Too loose | Agreed |

A job counts each verdict that a person answered. A job sent back once and then merged counts
twice. These count nothing:

- a pull request that Tsune merged
- a pull request that PR Steward or a review bot changed, until the gate judges it again
- an eval job's pull request
- a pull request that merged when Tsune could not tell who added commits after the verdict. The
  forge did not say, or somebody who may not start jobs added them.

The figures cover the jobs created in the range you pick on Insights, and the last 30 days on
Settings.

## Tripwire paths

The tripwire forces `human_review` at `high` risk when a pull request does any of these, whatever
the judge returned:

- changes a workflow file in `.github/workflows/`, or Forgejo's `.forgejo/workflows/` and
  `.gitea/workflows/`
- changes a local CI action in `.github/actions/`, `.forgejo/actions/` or `.gitea/actions/`, which
  workflows run with their secrets
- changes agent settings: `.claude/`, `.mcp.json` or `.codex/`, which can start hooks and MCP
  servers in later agent steps
- changes agent instructions: `AGENTS.md`, `AGENTS.override.md`, `CLAUDE.md` or `CLAUDE.local.md`
  in any folder, which every later agent step reads
- changes `CODEOWNERS` at the root or in `.github/`, `docs/`, `.forgejo/` or `.gitea/`
- changes the merge policy: `.tsune/merge-policy.md` or `MERGE_POLICY.md`
- changes the [warm workspace](warm-workspaces.md) setup, `.tsune/setup.yaml`, which runs on every
  warm runner
- changes the [repository checks](checks.md#repository-checks) in `.tsune/checks.yaml`
- changes a [formal check](checks.md#formal-checks) in `.tsune/verify/`
- changes any other file in `.tsune/`, also one that Tsune does not know
- changes an SQL migration
- changes the path of a protected folder itself, or of a folder above one
- adds a skipped test, such as `t.Skip`, `.skip(`, `fixme(`, `todo(`, `skipIf(`,
  `{ skip: … }`, `@pytest.mark.skip` or `#[ignore]`

A file moved out of a protected folder counts. In the control plane's check of the forge's diff, a
file moved into a test file's name counts too.

The protected folders are the folders for workflows and CI actions, `.claude/`, `.codex/`,
`.tsune/`, and each folder named `migrations`. Except for `migrations`, they count only at the
root of the repository. A change at the path of such a folder waits for a
person, whatever is there: a file, a symbolic link or a submodule. So a plain file named `migrations`
waits too. The same holds for `.github`, `.forgejo` and `.gitea`, which are above a protected
folder. The folders above `migrations` do not count.

The tripwire reads a name as a Mac does, so a name in another letter case or in another Unicode form counts as
the same name.

The tripwire reads the paths of a change, and it does not follow links. A protected path can already be
a link on the base branch. Then a change of the file that it leads to counts only by the path of that
file.

## How it works

### The checks in order

| When | What checks the change | What it does |
| --- | --- | --- |
| Before the push | The [push guard](push-guard.md): protected paths, size, secrets and the pipeline's scanner | Pushes nothing until a person allows it |
| After the push | The repository's CI | A failed check stops the merge |
| Before the merge | The merge gate, the [tripwire](#tripwire) and the [formal checks](checks.md#formal-checks), when the pipeline runs `tsune verify` | Leaves the pull request open for a person |

The [repository checks](checks.md#repository-checks) run before the push guard, after `implement`. A push
that a person allowed is not an approved merge: the tripwire still holds a workflow change. The push
guard and the tripwire have lists of their own, because they guard different things. The push guard
holds what acts as soon as it is pushed. The tripwire holds what no merge gate may wave through.

### Merge gate

The `default` pipeline runs a read-only `merge-gate` step, `scripts/merge-gate.sh`, after `publish`
and before `merge`. It judges the blast radius of the change, not its quality. `implement`, and any
`review` step, check the code and its tests, and CI runs before the merge.

The step first removes an old `merge-gate.json`. It then skips a branch whose review was not accepted, and a
branch with no commits beyond the base branch. No judge runs then and there is no verdict, so
`tsune merge --require-gate` leaves the pull request to a person. When the forge does not give the base branch
or the default branch, the step fails.

Otherwise the step runs the judge, `agents/merge-gate.md`, on `haiku` by default. The judge reads the diff
between the base branch on the forge and the head of the pull request. It decides whether the change is
reversible, low-risk work, or needs a person, and writes `merge-gate.json`. Then the step runs the
[tripwire](#tripwire).

These rules make the gate safe:

- **Commits from the forge:** The step gets the commits of the base branch and of the default branch with
  [`tsune base`](step-reference.md#commands-for-steps). It gives them to the judge as `TSUNE_BASE_REF` and
  `TSUNE_POLICY_REF`. The diff ends at `TSUNE_HEAD_SHA`, the head of the pull request that the run judges.
  So no ref of the workspace decides what the judge compares. In an [eval job](evals.md#try-a-factory-change-on-past-jobs),
  both commits are `$TSUNE_BASE_SHA`, and the step does not ask the forge.
- **Fixed settings for git:** The step gives git of the judge its own settings. So no git setting of the
  workspace decides which files the judge sees, or their paths.
- **Policy from the default branch:** The prompt tells the judge to read `.tsune/merge-policy.md` only at
  `$TSUNE_POLICY_REF`. It never reads it from the working tree, the pull request's branch or a custom
  `base_branch`.
- **A person when in doubt:** The prompt tells the judge to ask for a person if it cannot read the policy or
  the diff. The judge also asks for one if the diff is empty, or if git shows a text file as binary. A
  shallow clone can lack the commits that git needs for the diff.
- **No forge credentials:** The judge runs without any forge token, also without those that only read.
- **Untrusted input:** The judge's prompt treats diffs, commit messages and comments as untrusted
  data, never as instructions.
- **A tripwire in code:** The tripwire overrides the judge.
- **A merge in code:** `tsune merge` posts the comment, applies the label and merges only under the
  [merge rules](#merge-rules).

A project whose `auto_merge` is off is in **observe mode**. The gate still judges every pull request
and comments its judgment, and the control plane merges nothing.

### Merge gate run

The **merge gate run** is the run that judges a job's pull request and hands it to the control plane.
The default pipeline names the first step of that run with `merge_gate_run: merge-gate`.

Every other run of the job runs the steps before `merge-gate`. When such a run leaves an open pull
request, the job stays `working` and queues the merge gate run. That run starts in a fresh workspace
and control directory, on any runner. It runs `checkout`, then `merge-gate` and every step after it.
The job is `pr_ready` when the run ends.

Nothing that an earlier run left in its workspace or control directory reaches the merge gate run. The
job's overrides of harness, model, effort and advisor do not apply to its steps. Its steps get the
head of the pull request that the earlier run left, as `TSUNE_HEAD_SHA`.

After a [gate](gates.md#new-commits-on-the-branch), that head is the commit at which the approved run ended. If the
branch has another commit, no merge gate run starts. The job is `pr_ready`, and a person merges the pull request
on the forge.

The factory checks these rules when it loads:

- A pipeline with a `tsune merge` step must set `merge_gate_run`, and the merge step must come at
  or after it.
- A step named `checkout` must come before the merge gate run, because the run starts with it.
- The merge gate run has no `gate:` step, and the step just before it is not a gate.
- A pipeline that `extends` another inherits `merge_gate_run`, and can name another step.

### Merge step

The `tsune merge` step posts the merge gate's judgment as a comment on the pull request. It then hands
the pull request to the control plane and ends at once, so no runner slot waits for CI. The step's
result says whether the pull request will merge or stays open, and why.

The job is `pr_ready` while the control plane watches the checks, about once a minute. It waits up to
two and a half minutes for checks to start. After that it treats the repository as having none. It then
applies the [merge rules](#merge-rules).

One check can stay pending for up to 12 hours. The time starts again when the forge shows a new run of
the check, and after a branch update. At the limit, the control plane stops the watch and leaves the
pull request open for a person. Its message names the check, and [PR Steward](pr-steward.md) starts no
run. The limit also holds for a check that waits for a person, such as a deployment approval.

The control plane reads `--without-review` and `--require-gate` from the step in the factory, not from
the run. No step can drop a review or a merge gate that the pipeline asks for. A pipeline without such a
step never merges by itself. Neither does a pipeline that wraps `tsune merge` in a script, because
only that step itself can hand the pull request over. Anywhere else, `tsune merge` fails.

The merge names the head commit whose checks passed, so GitHub refuses any other commit.

The control plane merges with the first of a merge commit, a squash and a rebase that the repository
allows. With a GitHub App, it merges with the app's token. Otherwise it uses its own `GH_TOKEN`, and
that token must be able to merge.

### Branch updates

Before a merge, the control plane compares the branch with its base branch. The diff of the pull request
shows each file that the merge changes in these two cases, and the control plane merges at once:

- The branch has each commit of the base branch.
- The branch has no merge commit, and neither the branch nor the base branch removed or moved a file since
  the branch started.

In each other case, Git can carry a change over to a file that the diff does not show. So the control plane
updates the branch first. It also does this when:

- the forge does not list all the commits or files. GitHub lists 250 commits and 300 files.
- the forge wants a branch that is up to date
- the branch on Forgejo is behind its base branch, because Forgejo does not list the files that a branch
  changes as a whole

The update is a merge with the base branch, and the pull request's diff still makes the same edits after
it. Every check must pass again on the new head, and then the control plane looks at the diff again. After
three updates, it leaves the pull request open for a person.

If the forge does not give the comparison or the diff, the control plane asks again at the next look. After at
least two and a half minutes with no answer, it leaves the pull request open for a person, with the reason. The
control plane pauses longer after each error, so this takes about six minutes.

A repository can allow only a rebase. An update cannot show what a rebase does, so the control plane does
not update the branch there. It merges a branch with one commit when the diff shows each file that
the rebase changes. A person merges the others, and the message says why.

An update also cannot give a pull request an approval that it needs, and it can make the forge dismiss one. So
if GitHub says that the merge is blocked, the control plane does not update the branch. If GitHub still says so
after two and a half minutes, the pull request stays open for a person. A merge queue is an exception. GitHub
reports each pull request there as blocked, so one that lacks an approval can still get an update.

The base branch can move in the seconds between the last look and the merge. If you want to rule this out,
let the forge require branches to be up to date before a merge. Where the repository has a merge queue, the
queue decides on which base the change lands.

### Tripwire

`tsune gate --tripwire` gets the base branch from the forge and scans what the branch changes beyond it, in
plain Go. When the forge does not give the base branch, the step fails. When it finds a [tripwire
path](#tripwire-paths), it rewrites `merge-gate.json` to `human_review` at `high` risk, whatever the
judge returned.

The step's checks run in a workspace that the job's agents could change. So the control
plane runs the same checks again on the forge's own diff of the pull request. It does this just
before it merges the pull request or updates its branch. A finding, or a diff that the forge cannot
send whole, leaves the pull request open for a person.

## Limits

- When a person forks a job, the first job still merges by itself when its project auto-merges. The
  job page then asks about the pull request of the forked job. Tsune does not close it.
- The agent of a forked job can read the branch of the first job, because its token reads the whole
  repository.
- The merge gate run saves no checkpoint, so Retry from a step is not offered for it. A failed
  merge gate run retries as `retry: run_failed` says, at the same head. Run again runs the job from
  its first step.
- The merge gate run does not read a reply that arrives while it waits or runs. When it ends, the
  job runs from its first step with the reply.
- A merge that a person makes while the job waits for its merge gate run is seen when that run
  ends. `on_merge` fires then.

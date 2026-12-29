# Step reference

A step talks to Tsune through three things: `tsune` commands, `TSUNE_*` variables, and files in the
control directory, `$TSUNE_DIR`. You need them when you write a script or an agent prompt of your
own. The steps of the [built-in pipeline](pipelines.md#shipped-pipelines) use them already.

## Wait out a usage limit from a step

`tsune agent` waits out the usage limit of its harness by itself. Any other step can ask for the
same wait.

1. Write the time to try again, as an RFC 3339 time, to `$TSUNE_DIR/retry-at`.
2. Exit with status `75`.
   The job waits until that time, then resumes at this step. Status `75` with no time, or with
   a time in the past, is a plain failure.

Do not write a new `result.md` in that step. The job then fails and does not wait.

[Usage limits](pipelines.md#usage-limits) describes the wait.

## Show live output from a command

`tsune agent` prints one line for each message and action of an agent. To get the same lines
from another command in a `run` step, wrap the command:

```sh
tsune agent-log -- <command>
```

[Live output from an agent](#live-output-from-an-agent) shows the lines. Output that is not the
stream of Claude Code passes through unchanged.

## Commands for steps

The shipped factory never calls the CLI of a forge, so it works on any forge that Tsune
supports. Steps reach the forge of the job through `tsune`, with the token of the step:

| Command | What it does |
| --- | --- |
| `tsune checkout` | Clone `$TSUNE_REPO` from its forge into the current directory, which must be empty. If the directory already holds a clone of `$TSUNE_REPO`, as a warm workspace does, fetch and switch. In an [eval job](evals.md#try-a-factory-change-on-past-jobs), the clone then ends at `$TSUNE_BASE_SHA`: the default branch, `origin/HEAD` and `$TSUNE_BASE_BRANCH` point at it, the branch of the job stays, and no other branch, tag, reflog or object is left. It clones the [home repository](home-repository.md) too |
| `tsune checkout --read <repository>...` | In a job whose repository is a home repository, clone the named [projects](home-repository.md#the-projects-of-a-home-repository) under `$TSUNE_DIR`, to read, and print the path of each. It clones nothing of the repository of the job |
| `tsune checkout --read --all` | Clone every project that the run can read, several at a time. `--max` (50) is how many there can be |
| `tsune checkout --read <repository> --branch <branch>` | In a linked job of work that a home repository planned, clone the branch of [another linked job of the work](home-repository.md#the-other-linked-jobs-of-the-same-work) whose pull request is open. Print its path and the commit it is at |
| `tsune base` | Get the base branch from the forge, and print the commit that it has there. If the branch has no commits beyond it, print none and end with [exit code 3](#exit-code-3-of-tsune-push-and-tsune-base). With `--default-branch`, print the commit of the default branch, and do not look for commits beyond it |
| `tsune check` | Get the base branch from the forge, run the [repository checks](checks.md#repository-checks) that it declares, and write `checks.json`. If the branch has no commits beyond the base branch, run nothing and pass |
| `tsune verify` | Get the base branch from the forge, run its [formal checks](checks.md#formal-checks) that the change touches, and write `verify.json` |
| `tsune gate --tripwire` | Get the base branch from the forge, run the [tripwire](merging.md#tripwire) on the change, and print the decision in `merge-gate.json`. Without `--tripwire`, only print the decision |
| `tsune push` | Get the base branch from the forge. If the branch has no commits beyond it, push nothing and end with [exit code 3](#exit-code-3-of-tsune-push-and-tsune-base). Else name the [starter of the job](people.md#who-started-the-job) as co-author on the new commits, check the change against the [push guard](push-guard.md), and push the commit that it checked to `$TSUNE_BRANCH` on `origin`. If that branch is not checked out, [push nothing](push-guard.md#pushes-that-nobody-can-allow). If the branch moved during the run, [rebase the new commits and push once more](push-guard.md#pushes-and-failed-steps). Behind a [gate](gates.md#new-commits-on-the-branch), name no co-author and do not rebase. Save `change.patch` when the guard holds the push, the forge rejects it, or the command pushes nothing for another reason |
| `tsune pr open --title T --body-file F` | Open a ready pull request from the current branch into `$TSUNE_BASE_BRANCH`, or into the default branch when that is empty, and print its URL. [Pull request body](#pull-request-body) says what it adds. If the branch already has an open pull request into that base, update its title and body. A pull request from the same branch into another base is left as it is, unless it is the one in `$TSUNE_PR`. `--body-file -` reads the body from stdin. A refusal fails the step with the answer of the forge |
| `tsune merge` | Comment the judgment of the merge gate and label the pull request, then give it to the control plane |
| `tsune agent <name>` | Run [an agent](agents-and-skills.md) of the factory on the prompt of the job. In a [work step](pipelines.md#work-part), an agent of the repository comes first. An `agent:` step does the same |
| `tsune agent-log -- <command>` | [Show live output from a command](#show-live-output-from-a-command) |
| `tsune verdict` | Print the verdict in `review.json` |
| `tsune holdout -- <command>` | In an eval job, run the [held-out tests](evals.md#held-out-tests) |

### Exit code 3 of tsune push and tsune base

Exit code 3 of `tsune push` and `tsune base` means only that the branch has no commits beyond the base branch. Every other
failure has another code. A step with a plain `run: tsune push` fails then. If a job of your pipeline can end
with no change, handle the code in a script, as the shipped `publish.sh` does:

```sh
status=0
tsune push || status=$?
if [ "$status" = 3 ]; then
  echo "The work needed no change." > "$TSUNE_DIR/result.md"
  exit 0
fi
[ "$status" = 0 ] || exit "$status"
```

### The credential helper

`git` works too. The credential helper of the step gives a token only for these repositories, on
their own host:

- the repository of the job
- its [home repository](home-repository.md), when it has one
- the [projects](home-repository.md#the-projects-of-a-home-repository) that a run in a home
  repository can read

It gives nothing for any other path. On GitHub, `GH_TOKEN`, `GITHUB_TOKEN` and `GH_HOST` are set,
so a factory of your own that calls `gh` keeps working.

### The git settings that count

A step can write the git settings of its repository. The runner and these commands therefore use git
with settings of their own: `tsune checkout`, `base`, `check`, `verify`, `holdout`, `push`, `pr open`, `gate`,
`merge` and `blame`.

- **The address.** They use the repository of the job, `$TSUNE_REPO`, and not the address of `origin`.
  They send the token of the forge only there.
- **What still counts.** These settings of the repository count: `core.fileMode`, `ignoreCase`,
  `precomposeUnicode`, `symlinks`, `autocrlf`, `eol` and `sparseCheckout`. The branches that
  `remote.origin.fetch` names and the settings of a partial clone count too.
- **What does not count.** No other setting of the repository counts, and no hook runs. What
  `git replace`, a commit-graph or a bitmap says does not count.
- **The programs.** They look for `git` and `gh` only in folders of `PATH` with an absolute path. They leave out
  `$TSUNE_DIR`, the `HOME` of the run, each folder below them and each link to one. A program that is not in the
  other folders is not found. The `git` that `gh` starts comes from the same folders. `gh` runs in an empty folder, and not in the workspace.
- **The log.** `tsune checkout` and `tsune push` name the `http.*`, `url.*` and `filter.*` settings of the
  repository that they do not use, without the values. The runner does the same after the `checkout` step. The
  log does not name `remote.origin.*`, such as another address of `origin`.
- **Your own git.** Git of a `run:` line reads all settings of the repository. No step reads the
  `~/.gitconfig` of the runner's user or `/etc/gitconfig`. Tsune looks in `/etc/gitconfig` only to learn if
  `git lfs install --system` ran.

| If you have this | Do this |
| --- | --- |
| A proxy or a certificate in the git settings | Set `HTTPS_PROXY` or `GIT_SSL_CAINFO` [for the runner](runners.md#what-a-local-step-gets) |
| Another address for the forge, such as a mirror, in `url.<address>.insteadOf` | Fetch from the mirror with `git` in the `checkout` step. The commands of Tsune always use the address of the job |
| A git hook that checks the change | Run the check as a step before `tsune push`, or as a [repository check](checks.md#repository-checks) |
| Signed commits | Sign them in the step that commits. A commit that `tsune push` makes again has no signature |
| Git LFS | Run `git lfs install --local && git lfs pull` after `tsune checkout` in the `checkout` step. In a warm workspace, `tsune checkout` then fills the files with `git-lfs`, and so does `tsune holdout` |
| Another git filter, such as git-crypt | Run it in a step of its own after `tsune checkout` |
| Files that the job added with Git LFS | Run `git lfs push origin HEAD` in a step before `tsune push`, which does not upload them |
| A submodule | Run `git submodule update --init` in a step of its own |

## Pull request body

`tsune pr open` adds these lines to the body that a step gives it:

- **Issue.** If `$TSUNE_ISSUE` is set and the body does not close that issue yet, it adds a
  `Closes #12` line, or `Fixes ENG-123` for Linear. The issue then shows the pull request, and
  closes when it merges.
- **Other base branch.** GitHub ignores a closing keyword in a pull request into a
  `$TSUNE_BASE_BRANCH` that is not the default branch. There, an issue on the forge gets
  `Part of #12` instead.
- **Part of a larger piece of work.** If `$TSUNE_PART_OF` names an issue, the line is
  `Part of acme/home#12`. A closing keyword before that issue in the body becomes `Part of` too.
  See [Work across repositories](linked-jobs.md#work-across-repositories-as-one-piece-of-work).
- **Parent job.** If `$TSUNE_PARENT_JOB_URL` is set, the last line of the body links the job that
  started this one.
- **Screenshots.** If `screenshots.json` lists screens, the body shows them. See
  [Screenshots](#screenshots).
- **Job.** Then comes a line that names the job and the
  [starter of the job](people.md#who-started-the-job). If `$TSUNE_JOB_URL` is set, the line links
  the job. A new pull request is assigned to the starter. The pull request of an eval job has no
  such line.

## Variables

| Variable | Value |
| --- | --- |
| `TSUNE_REPO` | The repository of the job: `owner/name` on GitHub, `host/owner/name` on any other forge |
| `TSUNE_FORGE_HOST` | The host of the forge of the job, such as `github.com` |
| `TSUNE_FORGE_KIND` | The kind of forge: `github` or `forgejo` |
| `TSUNE_FORGE_API_URL` | The API root of the forge, on [Forgejo](forgejo.md) |
| `TSUNE_FORGE_TOKEN` | The token of the step for the repository of the job, for `tsune` and `git`. An agent gets the token that only reads here |
| `TSUNE_FORGE_AGENT_TOKEN` | The token that only reads the repository of the job. `tsune agent` gives it to its agent in place of `TSUNE_FORGE_TOKEN`, `GH_TOKEN` and `GITHUB_TOKEN`. Unset when the forge cannot make one, and in an `agent:` step, which already has it in their place |
| `TSUNE_HOME_REPO` | The [home repository](home-repository.md) of the project. Unset, like the next two, when it has none, and in a merge gate run |
| `TSUNE_HOME_REPO_DIR` | Where `tsune checkout` clones it, to read |
| `TSUNE_HOME_REPO_SHA` | The commit that it is cloned at |
| `TSUNE_READ_REPOS` | The [projects](home-repository.md#the-projects-of-a-home-repository) that the run can read, with a space between them. Set in a job whose repository is a home repository, and in a [linked job of work that one planned](home-repository.md#the-other-linked-jobs-of-the-same-work). Unset when there are none |
| `TSUNE_UNREADABLE_REPOS` | The projects that are left out of `TSUNE_READ_REPOS`, because the person the job acts for cannot read them, or Tsune got no token for them |
| `TSUNE_SIBLINGS` | In a linked job of work that a home repository planned, the [other linked jobs of the work](home-repository.md#the-other-linked-jobs-of-the-same-work) as a JSON list: `job_id`, `repository`, `title`, `state`, `pull_request`, `pull_request_state`, and `branch` while the pull request is open. Empty when there are none |
| `TSUNE_FORGE_READ_TOKEN_<N>` | The token for each other repository that the run can read, counted from 0, for the credential helper of `git`. `merge-gate.sh` gives its agent none |
| `TSUNE_BRANCH` | `tsune/<job id>`, the branch for the work of the job |
| `TSUNE_BASE_BRANCH` | The optional base branch of the job, such as `develop` or `release/1.2`. Empty when the job targets the default branch of the repository |
| `TSUNE_BASE_REF` | `$TSUNE_BASE_SHA` when it is set, else `refs/remotes/origin/<base_branch>` when `base_branch` is set, else `refs/remotes/origin/HEAD`. It is a full name, because git takes a tag before a branch of the same short name. For the name of the branch, use `TSUNE_BASE_BRANCH`. `tsune base`, `check`, `verify`, `gate` and `push` do not read this variable. The [scanner](push-guard.md#the-scanner) of `tsune push` does not get it, and `merge-gate.sh` gives its agent a commit here |
| `TSUNE_BASE_SHA` | The commit that an [eval job](evals.md#try-a-factory-change-on-past-jobs) starts from. Set only on eval jobs. `tsune checkout` ends the clone there. `tsune base`, `check`, `verify`, `gate` and `push` take it as the base and do not ask the forge for one. `tsune base --default-branch` prints it too. A checkout script branches from it and fetches nothing later, as the shipped `checkout.sh` does |
| `TSUNE_START_SHA` | The commit that the branch of a [forked job](run-api.md#fork-a-job) starts from. Set only on forked jobs. A checkout script makes the new branch there, as the shipped `checkout.sh` does. `TSUNE_BASE_REF` stays the base branch, so the diff of the job shows only its own change |
| `TSUNE_HEAD_SHA` | The head of the pull request that a [merge gate run](merging.md#merge-gate) judges. Set only in that run. A checkout script switches the branch of the job to it, as the shipped `checkout.sh` does. The shipped `merge-gate` agent reads the diff up to it |
| `TSUNE_PR` | The number of the pull request that the job recorded. Not set while the job has none. `tsune pr open` and `tsune merge` keep to that pull request after a person changes its base |
| `TSUNE_FAILED_CHECK` | The check that failed, in a run that [PR Steward](pr-steward.md) starts to fix it |
| `TSUNE_REPLAY_PR` | The number of the merged pull request of the job that an eval job replays. Set only in the merge gate run of the eval job. `tsune holdout` fetches its [held-out tests](evals.md#held-out-tests) from it |
| `TSUNE_JOB_ID` | The ID of the job |
| `TSUNE_JOB_URL` | The page of the job, when `server.public_url` is set. Not set for an [eval job](evals.md). `tsune pr open` reads it |
| `TSUNE_ISSUE` | The issue that the job works on, as its pull request names it. See [Issue forms](#issue-forms). `tsune pr open` reads it |
| `TSUNE_STARTED_BY` | The login, on the forge of the repository, of the [starter of the job](people.md#who-started-the-job). Unset, like the next two, when nobody is named. `tsune push` and `tsune pr open` read them |
| `TSUNE_STARTED_BY_EMAIL` | The no-reply address of the forge for that account |
| `TSUNE_STARTED_FROM` | How the starter started the job, such as `from the web app` or `with an automation` |
| `TSUNE_PIPELINE` | The name of the pipeline |
| `TSUNE_DIR` | The control directory, outside the workspace |
| `TSUNE_INPUT_<NAME>` | The value of each declared input, with `<NAME>` in upper case, such as `TSUNE_INPUT_ENVIRONMENT` |
| `TSUNE_PARENT_JOB_ID` | The ID of the parent job, when a `trigger` step or `on_merge` started the job |
| `TSUNE_PARENT_JOB_URL` | The page of the parent job, when the job has a parent and `server.public_url` is set. `tsune pr open` reads it |
| `TSUNE_PART_OF` | The issue that the work of the job is one part of, in the forms of `TSUNE_ISSUE`. See [Issue forms](#issue-forms). `tsune pr open` reads it |
| `TSUNE_MERGE_SHA` | The merge commit on the base branch, when `on_merge` started the job |
| `TSUNE_HARNESS` | The harness for the step, when the pipeline or the step sets one. `tsune agent` reads it |
| `TSUNE_MODEL` | The model for the step, when the pipeline or the step sets one. `tsune agent` reads it |
| `TSUNE_EFFORT` | The effort for the step, set and read the same way |
| `TSUNE_ADVISOR` | The advisor for the step, set and read the same way |
| `TSUNE_SKILLS` | The [skills](agents-and-skills.md#how-agents-use-skills) of the step, with a space between them. `tsune agent` gives their text to the agent. Unset when the step names none |
| `TSUNE_REPOSITORY_WORK` | Only in a [work step](pipelines.md#work-part) of a job that uses the files of its repository. `tsune agent` then takes the agent and the skills from the repository first. It is `step` when the repository gave the step, and `files` otherwise |
| `TSUNE_PUSH_GUARD` | The [push guard](push-guard.md) of the pipeline as JSON, for `tsune push` |
| `TSUNE_PRICES` | The [prices](budgets.md#prices) of the factory as JSON, or empty when it has none, for `tsune agent` |
| `TSUNE_BUDGET` | What the step can still spend as JSON, such as `{"tokens":400000}`, for `tsune agent`. Unset when no [budget](budgets.md) caps it |
| `TSUNE_SECRET_NAMES` | The names in the `env` list of the runner, with a comma between them. `tsune push` holds a change that carries the value of one |
| `TSUNE_WRITE_FOLDERS` | The paths of [`sandbox.write`](sandbox.md#the-paths-in-sandboxwrite), one to a line. The runner gives it to each step, so an earlier step cannot change it. The commands of `tsune` that use the forge token then start no program that an earlier step left there. A step can change it for its own commands, but that step already has the token. Empty or unset when there is none |
| `TSUNE_PUSH_ALLOWED_BY` | Who allowed the held push. Set only on the step that the job resumes from |
| `TSUNE_APPROVED_GATE` | The first gate before the step. Unset when there is none. `tsune push` reads it |
| `TSUNE_AUTO_MERGE` | `"true"` or `"false"`, from the `auto_merge` of the project when the run starts. Always `"false"` on an eval job |
| `GH_TOKEN`, `GITHUB_TOKEN`, `GH_HOST` | On GitHub only: the same token and host, for `gh` |
| `GIT_AUTHOR_*`, `GIT_COMMITTER_*` | The name and email of the bot |

A step also gets the variables in the `env` list of the runner. See
[Runners](runners.md#what-a-local-step-gets).

The prompt is the request of the job. It is on stdin and in `$TSUNE_DIR/prompt.md`. A step does
not have to read it.

### Issue forms

`TSUNE_ISSUE` and `TSUNE_PART_OF` name an issue in one of these forms:

| Form | Issue |
| --- | --- |
| `#12` | An issue of the repository of the job, from [GitHub Issues](github-issues.md), [Forgejo](forgejo.md) or a job with an `issue_number` |
| `owner/repo#12` | An issue of another repository |
| `ENG-123` | The identifier of an issue from [Linear](linear.md) |

`TSUNE_ISSUE` is unset in these jobs:

- a job from a prompt, a schedule or a trigger
- a job whose pipeline starts linked jobs from a file, which gets `TSUNE_PART_OF` in its place
- an eval job

`TSUNE_PART_OF` is the issue of the job that planned a linked job. In a planning job, it is the
issue of that job, which then has no `TSUNE_ISSUE`. It is unset when the repository of the job is
public and the repository of the planning job is not.

## Control files

Steps talk to Tsune through files in `$TSUNE_DIR`. The directory is outside the workspace, so a
commit never picks them up. Each file must be a regular file of at most 64 KiB, if its row gives no other limit.

| File | Effect |
| --- | --- |
| `prompt.md` | The request of the job and the replies, which Tsune writes |
| `result.md` | When every step passes, its text is the result of the job. Without it, the result is "Every step passed." When a step fails after it wrote this file, the text says why the job failed |
| `assumptions.md` | The choices that the agent made with nobody to ask. The publish step adds the list to the pull request under **Assumptions** |
| `review.json` | What a review step found: its `verdict`, a `summary` and its `findings`. The runner reads it after each step and reports each review when the run ends, for the [reviews of later runs](pr-steward.md#repeat-reviews) |
| `prompts/review-history.json` | The [reviews of earlier runs](pr-steward.md#repeat-reviews), which Tsune writes |
| `merge-gate.json` | The [judgment of the merge gate](merging.md#merge-gate): its `decision`, its `risk` and a `reason` |
| `check-cause.json` | Why a [failed check](pr-steward.md#what-the-agent-learns-about-a-failed-check) failed, from the agent that had to fix it |
| `first-review.json` | A review that a step set aside before another review, with what was done about each finding. The `revise.sh` of [our template](agents-and-skills.md#use-our-way-of-working) writes it |
| `screenshots.json` | The screens that the change touched, at most 10. See [Screenshots](#screenshots) |
| `screenshots/` | The PNG screenshots that `screenshots.json` lists, named like `jobs-board-light.png`. At most 5 MiB a file. See [Screenshots](#screenshots) |
| `push-held.json` | What the [push guard](push-guard.md) found, from `tsune push`, when it held the push. When the step fails, the job shows as **Push held** |
| `change.patch` | The change that `tsune push` could not push, at most 4 MiB. The run keeps it as its [saved patch](run-api.md#apply-a-saved-patch) |
| `retry-at` | When to try again, an RFC 3339 time, from a step that exits with status `75` because a [usage limit](pipelines.md#usage-limits) stopped it. The job waits until then and resumes at that step |
| `checks.json` | What `tsune check` found. See [Checks file](#checks-file). The `fix-checks` agent reads it |
| `verify.json` | What `tsune verify` found: `head`, the commit that it ran on, and `checks`. Each check is a [formal check](checks.md#formal-checks) that the change touches, with its `name`, its `result` (`pass`, `fail` or `drift`) and a `detail` that says why it failed or drifted. `tsune merge` leaves the pull request open unless every check passed at its head |
| `jobs.json` | The linked jobs that a [trigger step with `from`](linked-jobs.md#start-linked-jobs-from-a-file) starts, usually from a planning step. Each entry is a [linked job entry](linked-jobs.md#linked-job-entries) |
| `holdout.json` | What `tsune holdout` found in the merge gate run of an eval job: the `pull_request` that its [held-out tests](evals.md#held-out-tests) came from, the `files`, the `command`, its `exit_code`, whether it `passed`, and the end of its `output`. The run reports it, and the eval report and comparison read it |

### Screenshots

`screenshots.json` is an object with the list `screens`. Each screen has these fields:

| Field | Value |
| --- | --- |
| `name` | The name of the screen, at most 80 characters |
| `light`, `dark` | The file names of its screenshots in `screenshots/`, taken after the change |
| `before_light`, `before_dark` | Optional, both or neither. The file names of its screenshots at the commit that the change starts from. A screen without them is new |

`tsune pr open` force-pushes the screenshots as one commit to the ref
`refs/tsune/screenshots/<job id>`. The commit holds only the screenshots and a `screens.json` that
lists them. Its message has `[skip ci]`.

- The pull request shows them in a **Screenshots** section, by their URL on the forge. Each
  screen shows in light and dark, with its "before" beside its "after". A screen with no "before" shows
  **New screen**.
- A screen listed without a "before" keeps the "before" that the ref held for a screen with the
  same name. A later run of the job does not have to take it again.
- A reader who can read the repository sees them.
- If `screenshots.json` is not valid or the screenshots cannot be pushed, the section shows the
  reason, and the pull request still opens. A "before" that is missing or not valid shows its
  reason in its place, beside the "after".
- The ref is not a branch, so it stays out of the branch list and out of default clones. Nothing
  deletes it, so the images still show after the pull request merges.

### Checks file

`checks.json` has `head`, the commit that `tsune check` ran on, and `checks`. Each check is a
[repository check](checks.md#repository-checks) with these fields:

| Field | Value |
| --- | --- |
| `name` | The name of the check |
| `command` | The command that it ran |
| `result` | `pass` or `fail` |
| `exit_code` | The exit code, or `-1` when the check was stopped or could not run |
| `output` | The end of what it printed, with the secrets that Tsune knows masked |
| `output_cut` | `true` when the start of the output is missing |

Each check keeps at most 16 KiB of output. A check keeps less when the file would be over 64 KiB,
and the passing checks lose theirs first.

## How it works

### Factory files on the runner

Each run carries the `agents/`, `prompts/` and `scripts/` of the factory to the runner, so they work on any
runner, local or Kubernetes. From `skills/`, it carries only the skills that a step of its pipeline names. The
runner writes them under `$TSUNE_DIR`.
`$TSUNE_DIR/scripts` is first on `PATH` after `tsune` itself, so a step runs a script by its
file name. Nothing that a step writes can stand in for `tsune`. Under the
[local sandbox](sandbox.md), steps can read these files but not change them.

A run also carries the agents and skills of the repository that its work steps use, in `$TSUNE_DIR/repository/`. Each run
has this folder, also when it is empty. So do not use this name for a file of your own. Only the work steps look there. Another
step can list the files, but nothing that Tsune gives it names the folder.

A step of a repository can also name a skill of yours that none of your steps names. Each run of the job then carries
that skill, also the merge gate run.

### Live output from an agent

`tsune agent` turns the event stream of each harness into one line for each message or action, as
it happens:

```
Claude Code started with <model>
▸ Read internal/server.go
▸ Run go test ./...
Finished after 12 turns in 3m10s, $0.42
```

- Lines that start with `▸` are actions. The job page shows the latest one as the current action
  of a `running` job.
- Through ACP, the last line reads `Finished in 3m10s, $0.42`, because ACP counts no turns. It reads
  `Finished in 3m10s, cost unknown` when the agent reported no cost. When the turn fails, the step
  log ends with what the adapter wrote to stderr.
- An agent with no `model:` shows the model that its harness said it started with.

`tsune agent` also records the tokens and cost that the agent reports, so the job page and
Insights can count them. Codex and agy report tokens but no cost, and so do Claude Code and Pi for a model that
they have no price for. An [`acp` agent](agents-and-skills.md#run-any-agent-that-speaks-acp) can report neither.
`tsune agent` prices the tokens of such an agent from [`prices.yaml`](budgets.md#prices), if it has a price for the model.
If not, its step shows the cost as not reported, and a total that leaves it out ends in `+`.

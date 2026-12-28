# Evals

An **eval** replays past jobs with a changed factory, and compares what each job did with what its
replay does. Use an eval before you reload a change to a prompt, an agent's model or a pipeline.
The changed factory is the **candidate factory**. Each replay is an **eval job**.

## Try a factory change on past jobs

1. Edit the factory directory. Leave the control plane as it is.
2. Start an eval:

   ```sh
   tsune eval start
   tsune eval report --wait <eval>
   ```

   `eval start` prints the eval's name. `eval report --wait` waits until no eval job is queued or
   running, then prints the report.
3. Read the report, and decide whether to
   [reload](configuration.md#apply-a-change-without-a-restart) the change.

To replay jobs that you choose, name them:
`tsune eval start j_3f9a2c1d7b6e4a00 j_8c1d0e2f4a5b6c7d`. To replay each job more than once, add
`--trials 3`. To read the candidate from another directory, add `--factory <dir>`.

### Start an eval from the web app

1. Select **Run eval** above the Factory pages.
   It starts an eval of the factory directory, with the changes that the control plane has not
   reloaded.
2. Open **Evals**.
   It shows the eval that runs, each job beside its replay, and the evals before it.

## Compare candidates

1. Start an eval of each candidate over the same jobs, with the same `--trials`.
2. Compare them:

   ```sh
   tsune eval compare --wait router=<eval> baseline=<eval>
   ```

   It prints one column for each eval, over the jobs that every eval replayed, and a verdict for
   each pair.

## Run held-out tests

1. Add a last step to the candidate's pipeline, after the merge step. It runs in the merge gate
   run:

   ```yaml
     - name: holdout
       run: tsune holdout -- go test ./...
   ```

2. Start the eval.
   The report shows each eval job's held-out tests, and the candidate's total.

## Commands

| Command | What it does |
| --- | --- |
| `tsune eval start [JOB_ID...]` | Read and check the candidate, start an eval job for each trial of each job, and print the eval's name |
| `tsune eval report <eval>` | Print the report of one eval |
| `tsune eval compare [LABEL=]<eval> [LABEL=]<eval>...` | Compare two or more evals over the jobs that every one of them replayed. `LABEL=` names a column and is optional |
| `tsune holdout -- <command>` | Run the held-out tests in an eval job's merge gate run. Outside an eval job, it does nothing |

| Flag | Command | Default | What it does |
| --- | --- | --- | --- |
| `--factory <dir>` | `eval start` | the factory of `config.yaml` | The candidate factory directory. Its files lie over the built-in files of the `tsune` program that you run |
| `--count` | `eval start` | `20` | With no job named, how many jobs to replay, from 1 to 100 |
| `--trials` | `eval start` | `1` | How many times to replay each job, from 1 to 5. The jobs times the trials is at most 100 |
| `--dry-run` | `eval start` | off | Check that the candidate loads, say what it holds, and start nothing |
| `--wait` | `eval report`, `eval compare` | off | Wait until no eval job of the evals is queued or running |
| `--json` | every `eval` command | off | Print the answer as [JSON](commands.md#json) |
| `--url`, `--token` | every `eval` command | `$TSUNE_URL` and `$TSUNE_TOKEN`, or [the files of the configuration directory](configuration.md#how-a-command-finds-the-control-plane) | Reach another control plane, or one with PostgreSQL |
| `--timeout` | `holdout` | 10 minutes | Stop the command after this long. It then counts as failed |

[Commands](commands.md#exit-codes) has the exit codes of the `eval` commands.

Starting an eval needs a full operator token (`tsune.v1.EvalService/StartEval`), because the
candidate's scripts run on your runners as a reload would let them. Reading a report needs a read
token.

### Held-out files

| Language | Held out |
| --- | --- |
| Go | `*_test.go`, and any file under `testdata/` |
| Python | `test_*.py` and `*_test.py` |
| JavaScript, TypeScript and others | `*.test.*` and `*.spec.*`, and a JavaScript or TypeScript file under `__tests__/` |

A Rust file holds its tests beside the code that they test, so Tsune never holds it out.

### The report

`eval report` prints one row for each eval job. Each figure shows the original's value, an arrow,
and the eval job's value. Then it prints each side's totals:

```text
Eval 9c1e0d…: 3 eval jobs, 3 ended

JOB                  TRIAL   EVAL JOB             OUTCOME             TOKENS            COST            DIFF                                     HELD-OUT TESTS
j_3f9a2c1d7b6e4a00   1       j_51d2a8e09c3b7f41   done → pr_ready     48210 → 31877     $1.92 → $1.10   +88 -12 in 3 files → +61 -4 in 2 files   passed
j_3f9a2c1d7b6e4a00   2       j_c2e9a4f07b1d3e58   done → failed       48210 → 40112     $1.92 → $1.71   +88 -12 in 3 files → +12 -0 in 1 file    -
j_8c1d0e2f4a5b6c7d   1       j_a07e44b1d9026c3e   failed → pr_ready   102400 → 88310    $4.10 → $3.52   +0 -0 in 0 files → +140 -9 in 5 files    -

Live factory (2 jobs) → candidate (3 eval jobs that ended):
  Succeeded               1/2 → 2/3
  Merge gate allows       0/2 → 1/3
  Median run time         14m10s → 11m2s
  Spend per job           $3.01 → $2.11
  Held-out tests passed   - → 1/2
```

The held-out tests column shows `passed`, `failed` or `-`.

### The comparison

```text
Over the 5 jobs every eval replayed:

                                   router         baseline
Eval                               9c1e0d4a7b2e   77ab0125e9c3
Eval jobs ended                    15/15          15/15
Merge gate allows, per trial       4/5 3/5 4/5    1/5 2/5 1/5
Succeeded, per trial               5/5 4/5 5/5    3/5 4/5 3/5
Held-out tests passed, per trial   3/4 4/4 3/4    1/4 2/4 1/4
Spend per job                      $2.10          $1.20
Cost per allowed job               $2.86          $4.50
Median run time                    12m30s         9m0s

router vs baseline: router is better on held-out tests. Held-out tests pass a trial 75%–100% against 25%–50%; merge gate allows a trial 60%–80% against 20%–40%; cost per allowed job $2.86 against $4.50.
```

| Row | What it means |
| --- | --- |
| Per trial | Each trial is shown apart, so the noise between trials shows |
| Spend per job | The mean cost of the eval jobs that ended |
| Cost per allowed job | What the eval jobs that ended cost in all, for each one that the merge gate would allow. It is printed beside the verdict, whatever the verdict |

## How it works

### Which jobs an eval replays

`eval start` reads the factory directory as it is on disk, lays its files over the built-in files,
and checks the result. With no job named, the control plane replays the 20 newest jobs of the
pipelines that the change touches. It takes jobs that are done, have a pull request ready, or failed.

- A change touches a pipeline when it changes the pipeline's definition, or an agent or a script
  that one of its steps uses.
- A change under `prompts/`, `skills/` or `projects/` touches every pipeline with an agent step.
- A change to automations alone touches no pipeline, so there is nothing to replay.

### Trials

One replay of a job is one data point: the same agent on the same job can pass one day and fail
the next. With `--trials 3`, the control plane replays each job three times. Each replay is a
**trial** of its own, numbered from 1.

### What an eval job is

The control plane starts one eval job for each trial of each job. An eval job has the same prompt,
repository, pipeline, inputs, overrides and `TSUNE_MERGE_SHA` as its job. It has no
`TSUNE_PARENT_JOB_ID`, because an eval job is not a linked job. It uses the candidate factory for
every run, and starts from the commit that the job started from (`TSUNE_BASE_SHA`).

The control plane checks every job first, and starts none when one cannot be replayed:

- a job whose pipeline the candidate does not have
- an eval job
- a job with no run that got as far as a checkout, or whose checkout has no base branch

A candidate changes what runs, not where it runs. Take the pipeline of the same name that the
control plane runs now. The candidate's pipeline must ask for at least its `isolation` and every one
of its `runs_on` labels. A pipeline that the control plane no longer has cannot be replayed.

If you start the same eval again, it starts no second eval job for a trial that it already has. A
rerun with more trials starts only the new ones. The eval's name is the hash of the candidate's
snapshot.

### What an eval job reaches

An eval job is a normal job with source `eval` that reaches nothing outside Tsune:

- Tsune never merges its pull request, whatever its project's `auto_merge` says. Every step sees
  `TSUNE_AUTO_MERGE=false`.
- PR Steward never runs it again.
- It starts no linked job, so its gates show none. It sends no `notify.webhook` post and tells no tracker.

It does push its branch, and its pipeline can open a pull request. `tsune pr open` leaves the
route and the screenshots out of that pull request. A review or merge gate that reads it cannot
tell which factory made the change. When the eval job ends, Tsune comments on that pull request to
say why, closes it and deletes its branch. If a person closed the pull request first, Tsune still
deletes its branch. An eval leaves nothing open, and the change stays on the eval job's page.

### What an eval job's agent can see

An eval job's agent must not find the change that the replayed job made. Its workspace holds no
history after the base commit:

- `tsune checkout` ends the clone at the base commit. The default branch, `origin/HEAD` and
  `$TSUNE_BASE_BRANCH` point at it.
- The eval job's own branch stays. No other branch, tag, reflog entry or object is left.
- An `agent:` step, such as `implement`, runs without the forge token. Its agent cannot fetch
  later commits with git, or read the original's pull request with `gh`.
- The runs start without a [warm workspace](warm-workspaces.md), which the runner builds at the
  default branch's tip.

Steps that push, open the pull request or merge keep the token.

### How the report counts

The totals count only the eval jobs that ended. The candidate's side counts each of them. The
live side counts each job that they replay once, whatever its number of trials. Each count is a
fraction of its own side's jobs.

- A job succeeded when it is done or has a pull request ready.
- The merge gate allows a job when it approved it with low risk.
- Tokens, cost, run time and the merge gate count only a job's first turn, until the job was first
  no longer working or waiting. An eval job never gets PR Steward or a reply, so the report leaves
  out a later run of the job that it replays.
- A job that ran before Tsune measured changes shows `-` for its diff.

After the control plane answers once, `--wait` keeps asking. A look that the control plane does not
answer within 30s, or that cannot reach it, says so on stderr and asks again 10s later. After 10
minutes with no report, the command exits with 5. Each report starts the 10 minutes again. So a wait of
hours outlasts a restart. If the control plane or a proxy refuses the token, the wait ends at once.

### How the comparison judges

The verdict follows one rule, fixed in code. An eval is better only when its lowest per-trial rate
is above the other eval's highest. Anything closer is a tie, because one eval's trials spread that
far by chance.

The rate is the share of eval jobs that passed their held-out tests, when both evals ran held-out
tests for the same jobs. Otherwise it is the share that the merge gate would allow. The verdict
says which rate it judged by. The merge gate rates how far a change reaches and how easily a person
can undo it, not whether its code is right. Held-out tests are the better measure where there are
some.

### Held-out tests

**Held-out tests** are the tests that a replayed job's merged pull request added. In an eval job's
merge gate run, `tsune holdout` takes these steps:

- It fetches `refs/pull/<n>/head` of the replayed job's merged pull request with the step's own
  token. GitHub and Forgejo keep that ref after the branch is deleted. Only that run learns the
  number (`TSUNE_REPLAY_PR`), so the agent that an eval tries cannot look the change up.
- It takes the test files that the pull request's own commits changed since the commit that the
  job started from. These are the commits on its first-parent line, without merges, so tests that
  its base branch brought in stay out.
- It copies each held-out file of the pull request over the eval job's work, and removes each one
  that the pull request deleted.
- It runs the command from the repository's root, without the step's forge token. The files, one
  to a line, are in `$TSUNE_HOLDOUT_FILES`.
- It writes `holdout.json` in `$TSUNE_DIR`. The file holds the pull request, the files, the
  command and its exit code. It also holds whether the command passed, and the last 16 KiB of its
  output, with secrets masked.

A replayed job whose pull request did not merge, or changed no test file, has no held-out tests,
and nothing runs. The step exits 0 whatever the tests do, so it never changes how the eval job
ends. It fails only when it cannot fetch the pull request or write `holdout.json`.

When any of a job's eval jobs ran held-out tests, every one of its eval jobs that ended counts.
An eval job that never got to run them did not pass them, such as one that failed before its merge
gate run. A candidate that does less work never looks better for it.

### Candidates on the server

`eval start` sends every file of the candidate, the built-in ones too. The control plane adds no
built-in file to them. A caller of the API can set `candidate_on_disk` in place of the files. The
control plane then reads its own factory directory over its built-in files, with the changes that no
reload applied yet. `ListEvals` lists the newest 20 evals with their totals.

## Limits

- A job that ran before Tsune measured changes cannot be replayed, because Tsune does not know
  the commit that it started from.
- With `candidate_on_disk`, the control plane refuses when the directory did not change after it
  loaded it. It also refuses on a control plane that runs as
  [separate processes](adr/0016-control-plane-roles.md), which apply factory changes only when they
  restart.
- A step that calls `gh pr merge` itself is not stopped by an eval. Branch protection stays what
  limits a step.
- Held-out tests can leak. The eval job's clone holds the default branch as it is now, which can
  already contain the replayed job's fix. An agent that reads the history can find it. Tsune does
  not close that yet.

### Ways to later history

Some ways to history after the base commit stay open:

- A repository that anyone can read, such as a public one, needs no token. The agent can fetch it,
  or read the original's pull request, over whatever network its runner allows.
- An agent that a `run:` step starts keeps the token. These are the publish agent in `publish.sh`,
  which opens the pull request with it, and the review and revise agents in `review.sh` and
  `revise.sh`.
- Another process of the same OS user can hold the token in its environment. It can also hold the
  placeholder that a local or Docker runner's proxy turns into the token. A step can read that
  where the system allows it, as Linux does through `/proc/<pid>/environ`. Examples are the process
  that runs a Docker or Kubernetes run's steps, and a step of another run on the same runner.
- A local runner without the [sandbox](sandbox.md) lets a step read the user's own home, with its
  `gh` login and SSH keys. `login.copy` can copy them into a sandboxed run's home.

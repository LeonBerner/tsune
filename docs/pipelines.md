# Pipelines

A pipeline is a named list of shell steps in `~/.tsune/pipelines/<name>.yaml`. A job names one
pipeline, and Tsune runs its steps in order. A repository can replace the steps of one part, the
[work part](#work-part). Add a pipeline only when a job needs other steps than the
[shipped ones](#shipped-pipelines). Examples are a review by a second model, a separate test, an approval gate or a
deploy.
[Pipeline recipes](recipes.md) has pipelines to copy.

## Write your first pipeline

This pipeline has all steps of the built-in `default`, and adds two before `publish`. The first one fails if the change
has spaces at the end of a line. The second one is a [gate](gates.md), so `publish` opens no pull request before
you say yes. You need a Tsune that runs a job, as in the [quick start](quick-start.md).

1. Make the folder for your pipelines:

   ```sh
   mkdir -p ~/.tsune/pipelines
   ```

2. Save this as `~/.tsune/pipelines/ask-first.yaml`:

   ```yaml
   # pipelines/ask-first.yaml
   description: Run the default steps, and ask a person before the push.
   extends: default

   steps:
     - name: whitespace
       before: publish
       run: git diff --check "$TSUNE_BASE_REF...HEAD"

     - name: ask
       before: publish
       gate: Open a pull request with this change?
   ```

3. Check the file, and then load it into the control plane that runs:

   ```sh
   tsune setup check
   tsune reload
   ```

4. Start a job on it. Replace `owner/name` with your repository:

   ```sh
   tsune job start --repo owner/name --pipeline ask-first "Fix the toast position"
   ```

5. Wait for the job. The answer of the last command has its ID. The command ends when the job stops at the
   gate, and prints your question:

   ```sh
   tsune job wait <job>
   ```

6. Read what each step printed:

   ```sh
   tsune job log <job>
   ```

7. Answer the gate. The command shows the change, and then it asks:

   ```sh
   tsune job approve <job>
   ```

The job then opens the pull request. `tsune` with no command shows the same job and its gate in the
[terminal interface](terminal.md).

| If this happens | Do this |
| --- | --- |
| `tsune setup check` prints a problem | Correct the file. The problem names it |
| `tsune job wait` says that the job is queued | Read the reason in the same line, such as that no runner is online |
| `whitespace` fails, because the agent left a space | Tell the agent: `tsune job reply <job> "Leave no spaces at the ends of lines"`. The agent then does the work again from the start |
| A step fails, because its command is wrong | Correct the file, then use `tsune setup check` and `tsune reload`. Go on from that step with `tsune job rerun <job> --from <step>`, which keeps the change |

If a command gets long, save it as `~/.tsune/scripts/<name>`, and write only the name after `run:`. The
[step reference](step-reference.md) has the commands, variables and files that a step can use.

## Write a pipeline from the start

1. Create the file `~/.tsune/pipelines/<name>.yaml`.
2. Set `description` to one sentence about what a job on this pipeline does.
   `tsune setup check` refuses a pipeline without it.
3. Under `steps:`, add one entry for each step, in the order in which they must run.
   Give each step a `name` and one of `run`, `agent`, `gate` or `trigger`.
4. Add the [pipeline settings](#pipeline-settings) that the jobs need, such as `timeout`.
5. Run `tsune setup check`, then `tsune reload`.
   [Factory files](factory.md#check-the-factory) says what to do when the check fails.

```yaml
# pipelines/ours.yaml
description: Clone the repository, make the change, test it and open one pull request.
timeout: 60m          # all steps together; optional

steps:
  - name: checkout
    timeout: 5m       # this step; optional
    run: checkout.sh

  - name: implement
    agent: implement   # runs agents/implement.md

  - name: test
    idle_timeout: 30m # stop it after this long with no output; optional
    run: go test ./...

  - name: publish
    run: publish.sh   # pushes the branch and opens the pull request
```

`default_pipeline` in `config.yaml` picks the pipeline for a job that names none.

## Run the steps on another harness or model

Use `extends` to run the steps of another pipeline with another harness or model. You copy no
agent prompt and no script.

1. Create a pipeline file, and set `extends` to the name of the base pipeline.
2. Set `harness` and `model`. Set `effort` and [`advisor`](agents-and-skills.md#effort-and-advisor) the same
   way, if you need them.
3. Run `tsune setup check`, then `tsune reload`.

```yaml
# pipelines/neon.yaml
description: Default steps on Antigravity (Gemini 4 Neon).
extends: default
harness: agy
model: gemini-4-neon-high
```

To change one step only, set `harness`, `model`, `effort` or `advisor` on that step.
[Overrides](#overrides) says which value wins.

## Add steps to an inherited pipeline

1. In a pipeline that sets `extends`, add the new step under `steps:`.
2. Give the step `before: <step>` or `after: <step>`, with the name of a step of the base
   pipeline.
   Without either, the new step runs after the last step.
3. To change an inherited step, add a step with the same `name` and set only the fields to
   change. Do not give it `before:` or `after:`.

To plan the work first, [write an agent](agents-and-skills.md#write-an-agent) with the name `plan`. Its
prompt must tell it to change no file and to write the plan to `$TSUNE_DIR/plan.md`. This pipeline runs
that agent before `implement`, and adds a review and a revision after `implement`:

```yaml
# pipelines/feature.yaml
description: Plan the job, run the default steps, and review the change before publishing it.
extends: default

steps:
  - name: plan
    before: implement
    agent: plan
  - name: review
    after: implement
    skills: [core]
    run: review.sh
  - name: revise
    after: implement
    skills: [core]
    run: revise.sh
```

The built-in agents do not know of a plan, and Tsune has no built-in review. Copy
[our template](agents-and-skills.md#use-our-way-of-working) too. It has `review.sh`, `revise.sh` and the skill `core`,
and its `implement` and `publish` agents read the plan. If the
pieces of the plan have numbers, such as `## T1: Add the field`, `implement` makes one commit for each piece.
`publish` then lists the pieces in the pull request, so that a person can review it commit by commit.

In `feature`, the merge does not wait for the review. The
[cross-model review recipe](recipes.md#cross-model-review) is a whole pipeline that merges only after an
accepted review.

[Extends](#extends) lists what a pipeline inherits and the placement rules.

## Add inputs to a pipeline

An input is a named string value that a job gives to every step. `repo` is always there, and a
pipeline can declare more.

1. Under `inputs:`, add an entry for each input, with a `description`.
2. If the input is optional, give it a `default`.
   An input with no `default` is required.
3. In the steps, read each input as `TSUNE_INPUT_<NAME>`, such as `$TSUNE_INPUT_ENVIRONMENT`.

```yaml
# pipelines/deploy.yaml
description: Deploy a release to the environment that the job names.
runs_on: [deploy]
inputs:
  environment:
    description: Where to deploy first
    default: staging
  release_tag:
    description: Release tag to deploy
steps:
  - name: checkout
    run: checkout.sh
  - name: deploy
    run: ./deploy.sh "$TSUNE_INPUT_ENVIRONMENT" "$TSUNE_INPUT_RELEASE_TAG"
```

[Pipeline inputs](#pipeline-inputs) has the rules, and says where each kind of job gets its
values.

## Retry a job after a failure

A job runs again by itself after five kinds of failure. Each kind has a default, so a pipeline
needs a `retry:` block only to change one.

1. Add a `retry:` block to the pipeline.
2. Under it, add each kind of failure to change, with its `retries` and its `backoff` or
   `max_wait`.

```yaml
# pipelines/ours.yaml
description: Run the default steps, and retry a failed run once.
extends: default
retry:
  runner_lost:   { retries: 2, backoff: 10s }
  run_failed:    { retries: 1, backoff: 1m }
  checks_failed: { retries: 2 }
  review_requested: { retries: 2 }
  usage_limit:   { retries: 3, max_wait: 24h }
```

[Retries](#retries) lists the kinds, their defaults and the limits of each field.

## Pipeline settings

| Setting | Value | Default |
| --- | --- | --- |
| `description` | One sentence on what a job on this pipeline does. Required | none |
| `extends` | The name of a pipeline to inherit from. See [Extends](#extends) | none |
| `timeout` | The longest time that all steps of a run take together, such as `60m`. With a GitHub App, it has [a limit](github-app.md#limits) | `server.run_timeout`, else `60m` |
| `queue_timeout` | How long a run can wait for a runner, a duration such as `4h`. It overrides `server.queue_timeout` in `config.yaml` | `server.queue_timeout`, else no limit |
| `runs_on` | The [labels](runners.md#target-hosts-with-labels) that a runner must have to take the jobs | any runner |
| `isolation` | The least isolation that a runner must give to take the jobs: `none`, `process`, `container`, `gvisor` or `microvm`, weakest first. Any other value fails the load. [Isolation](sandbox.md#isolation-levels) says which runner gives which level | any runner |
| `harness`, `model`, `effort`, `advisor` | The values for every agent in the pipeline. See [Overrides](#overrides) | the agent file |
| `inputs` | The [inputs](#pipeline-inputs) that a job supplies | `repo` only |
| `on_merge` | The pipelines to start when the pull request merges. See [Linked jobs](linked-jobs.md#triggers-and-on_merge) | none |
| `retry` | How the job retries after each kind of failure. See [Retries](#retries) | the defaults |
| `push_guard` | What `tsune push` holds. See [Push guard](push-guard.md) | the defaults |
| `merge_gate_run` | The step where the [merge gate run](merging.md#merge-gate) starts | none |
| `budget` | What a run can spend. See [Budgets](budgets.md) | no limit |
| `work` | A list of the steps that a repository can replace, such as `[implement]`. See [Work part](#work-part) | none |
| `steps` | The list of steps | none |

## Step settings

| Setting | Value |
| --- | --- |
| `name` | Letters, digits, hyphens and underscores, with a letter or a digit first. Unique in the pipeline |
| `run` | Shell commands. Use `run: \|` for more than one line |
| `agent` | The name of a file in `agents/`. The step runs `tsune agent <name>` |
| `skills` | The skills of the step, as a list of folders in `skills/`, such as `[core]`. Each agent that the step starts gets their text. The built-in pipeline names none. A step that starts the `review` agent of [our template](agents-and-skills.md#use-our-way-of-working) must name `core`. See [How agents use skills](agents-and-skills.md#how-agents-use-skills) |
| `gate` | A question that pauses the job for a person. See [Gates](gates.md) |
| `trigger` | A pipeline to start as a linked job. See [Linked jobs](linked-jobs.md) |
| `timeout` | The longest time that this step takes, such as `5m` |
| `idle_timeout` | How long the step can print nothing before Tsune stops it. The default is 15 minutes |
| `harness`, `model`, `effort`, `advisor` | The values for an agent in this step. See [Overrides](#overrides) |
| `before`, `after` | Where a new step goes in an inherited pipeline. See [Extends](#extends) |
| `budget` | What this step can spend. See [Budgets](budgets.md) |

A step has exactly one of `run`, `agent`, `gate` or `trigger`. A `gate` or `trigger` step cannot
set `timeout`, `idle_timeout`, `harness`, `model`, `effort`, `advisor`, `skills` or `budget`. Put a gate's
timeout inside `gate:`.

## Work part

The **work part** is the steps that a repository can replace with steps of its own. A pipeline of yours names them:

```yaml
# pipelines/plan-first.yaml
description: Plan the job, and then run the default steps.
extends: default
work: [plan, implement]

steps:
  - name: plan
    before: implement
    agent: plan
```

This example needs an agent of your own in `agents/plan.md`.

The built-in pipeline has `work: [implement]`. A pipeline with no `work:`, or with `work: []`, has no work part. A
repository can then replace none of its steps.

A repository gives its steps in `.tsune/pipelines/<name>.yaml`, where `<name>` is the name of your pipeline:

```yaml
# .tsune/pipelines/default.yaml
steps:
  - name: write-tests
    agent: tester
    skills: [testing]
  - name: implement
    agent: implement
```

The agents are in `.tsune/agents/` and the skills in `.tsune/skills/`. A repository with only these two folders keeps
your steps, and your work steps use its files first. Each step outside the work part stays yours, with your agents and
skills.

[Give a repository its own agents and skills](repository-files.md) has an example that works, and says what these files
can have. [Check the files of a repository](factory.md#check-the-files-of-a-repository) says how to try them.

### When a job reads the files of its repository

Tsune reads the three folders before the first run of a job, always from the default branch and from one commit. A
change on the branch of the job counts only after its merge. The job keeps the files for its later runs. Tsune reads them
again if a person does one of these:

- reply to a job that ended
- run the job again from the first step
- ask for something in a comment on the pull request, such as `/tsune fix`

What happens when something is wrong:

- **A file that does not work** fails the job if the job uses it. The reason names the file.
- **A file that does not count** changes nothing. The output of the first step starts with a line for it:
  ``Note: `.tsune/pipelines/nightly.yaml` does not count, because the factory has no pipeline with this name``.
- **A forge that does not answer**, or that got too many requests, makes the job wait. The forge has 2 minutes to send
  all files. Tsune tries again 30 seconds after each try, and `tsune job show` says until when. If no try works for
  10 minutes, the job fails. Run it again later.
- **A login that GitHub does not take**, or a missing token, makes the job wait in the same way. The token of a GitHub App
  that just ran out gives the same error, and then the next try helps. If the job fails, check the login of Tsune.
- **A forge that refuses** fails the job at once. Give Tsune access to the repository first.

Some files stop each job of the repository, although no step uses them. This holds for a pipeline with `work: []` too,
because Tsune reads the three folders for each job:

- a link or a submodule in one of the three folders
- a file of more than 1 MiB
- more than 100 files in one of the three folders
- more than 4 MiB in the three folders together

The files that a job uses have a smaller limit. All agents and skills of the repository that one run carries must have at
most 1 MiB together. If they have more, the job fails.

### What a repository can do in a run

A person who can change the default branch chooses what the work steps do. Your sandbox, your limits and the steps outside
the work part still hold. But a process that a work step left running can change files for the next steps of the same
run. It can write in the workspace and in the control directory. This is so on macOS, in a
[container](runner-security.md#the-runner-in-a-container), and on a runner with no sandbox. Only
[the sandbox on Linux](sandbox.md#how-a-step-sees-the-sandbox-on-linux) ends each process of a step with the step.

If you do not trust a repository, start its jobs with a pipeline that has `work: []`. The repository can then still
[stop its own jobs](#when-a-job-reads-the-files-of-its-repository), but it changes no step.

### The rules for the list

The factory does not load if the list breaks one of these rules. The error names the pipeline and the step:

- Each step of the list is an `agent:` step. A step with `run:`, a gate or a trigger is refused, also if its command
  only starts an agent.
- The steps follow each other in the pipeline, and the list has them in the same order. Each step is in it once.
- All steps come before the [merge gate run](merging.md#merge-gate-run).
- The step `checkout` is not in the list.
- If a [gate](gates.md) sends a job back to a step of the list, the list does not start with the first step of the pipeline.

These rules keep your checks, gates and scripts out of the reach of a repository.
[ADR 0041](adr/0041-the-pipeline-is-tsunes-and-the-agents-are-yours.md#a-repository-fills-only-the-work-part) has the
reasons.

## Extends

A pipeline with `extends` inherits its steps from its base pipeline. It also inherits `timeout`,
`queue_timeout`, `harness`, `model`, `effort`, `advisor`, `runs_on`, `isolation`, `inputs`,
`on_merge`, `retry`, `push_guard`, `merge_gate_run`, `budget` and `work`. It inherits `description` too,
if it sets none. You can chain `extends` across pipelines.

| To | Set on the child pipeline |
| --- | --- |
| Replace the inherited labels | `runs_on:` with the new labels |
| Match any runner | `runs_on: []` |
| Replace the inherited isolation, even with a weaker level | `isolation:` with the new level |
| Match any runner, whatever its isolation | `isolation: none` |
| Replace the inherited merge triggers | `on_merge:` with the new triggers |
| Clear the inherited merge triggers | `on_merge: []` |
| Add an input, or change the `description` or `default` of an inherited one | `inputs:` |
| Replace the inherited [work part](#work-part) | `work:` with the whole new list |
| Let a repository replace no step | `work: []` |
| Change one field of `retry` | that field only. Each field and kind that the child leaves out keeps the inherited value |

Rules for new steps:

- `before:` and `after:` are only for a pipeline that uses `extends`. A step can have one of them,
  not both.
- They are only for a new step, not for a step that changes an inherited step by name. They must
  name a step of the base pipeline.
- New steps with the same anchor go in the order in which the file lists them. In
  [`pipelines/feature.yaml`](#add-steps-to-an-inherited-pipeline), `review` and `revise` go
  directly after `implement`, in that order. Two steps with `before: implement` go directly before
  `implement`, in their order.
- A new step is not in the inherited `work:` list by itself. If it is between two steps of the list, the factory does
  not load until you set a `work:` of your own.
- A new step must have `run`, `agent`, `gate` or `trigger`. It goes at its `before:` or `after:`
  anchor, or at the end.

Rules for a step that has the name of an inherited step:

- A command step keeps its `run` or `agent` and its timeouts, unless the new step sets them.
- It also keeps its `skills`. A new list replaces all of them, and `skills: []` removes them. A `skills:` with no
  value stops the load.
- A gate merges `message`, `timeout`, `details` and `send_back_to` into the inherited gate. A
  `send_back_to` with no value brings the default back.
- A trigger with the same target pipeline merges `vars`. A trigger with another `pipeline`
  replaces them.
- An override of a trigger step with `from` replaces the whole trigger.

## Overrides

`harness`, `model`, `effort` and `advisor` can come from four places. In this table, each place wins over the ones
below it.

| Place | Applies to |
| --- | --- |
| Job or automation | Every step, except the steps of the merge gate run |
| Step | That step only |
| Pipeline | Every agent in the pipeline, from an `agent: <name>` step or from a script such as `review.sh`, `revise.sh` or `publish.sh` |
| `agents/<name>.md` | That agent, when nothing above sets a value |

- The runner gives each step its values as `TSUNE_HARNESS`, `TSUNE_MODEL`, `TSUNE_EFFORT` and
  `TSUNE_ADVISOR`, and `tsune agent` reads them.
- A new `harness` drops the inherited model, effort and advisor, and any `command:` in the agent
  file, unless the same place names them too. If a place names a value together with a harness, the value never goes to
  another harness.
- An agent file of [the repository](repository-files.md) wins over the pipeline. The job and the step still win over it.
- Your pipeline can name a model, an effort or an advisor, and no `harness`. An agent of yours then gets them with each
  harness, if its step names none. An agent of the repository gets them only if it has the harness of your agents in the
  work part. If these agents have different harnesses, it gets none of them. A step of the repository that names a
  harness follows this rule too, also if it starts an agent of yours.
- A work step of yours that names its own harness gets none of these values, also if its agent comes from the repository.
  It does not count for the harness of your agents.
- An effort or advisor that the harness of an agent does not take stops the factory from loading.
  A job or automation that asks for one is refused.
- The web app, the choice of a runner and the model metrics of Insights use the `harness`
  and `model` that apply to each step. The web app also shows its `effort` and `advisor`.

## Pipeline inputs

| Rule | Detail |
| --- | --- |
| Name | Must match `^[a-z][a-z0-9_]*$`: lowercase letters, digits and underscores, starting with a letter. `repo` is reserved and cannot be in `inputs:` |
| Required input | An input with no `default:`. A request without a value that is not empty fails with `400 Bad Request` |
| Optional input | An input with a `default:`, even `default: ""`. A job that gives no value gets the default |
| Unknown input | A request that gives an input the pipeline does not declare fails with `400 Bad Request` |
| Value | Each default and each value must be valid UTF-8, with no NUL bytes, and at most `1024` bytes (`1 KiB`) |
| Environment | Each step gets each input as `TSUNE_INPUT_<UPPER(NAME)>`. `environment` becomes `TSUNE_INPUT_ENVIRONMENT`. The prefix keeps inputs apart from the other `TSUNE_*` variables |
| `extends` | A child pipeline inherits the inputs of its base. It can add inputs and change the `description` or `default` of an inherited input |

Every input of the pipelines in `server.default_pipeline`, `linear.pipeline` and
`github_issues.pipeline` must be optional. [GitHub Issues](github-issues.md) and
[Linear](linear.md) cannot give a job custom `vars`.

| Job source | Where its inputs come from |
| --- | --- |
| Web app | The **New job** form shows one field for each input of the selected pipeline, with its default, and marks the required ones. The job page shows each input that is not empty |
| `tsune job start` | `--input name=value`, once for each input |
| Run API | `inputs` on `JobService/CreateJob`. The repository is a field of its own |
| File automation | An optional `vars:` map in the front matter of `automations/*.md`. The control plane checks it at load and reload |
| Automation in the web app or the database | The `vars` that the automation stores. A run that starts from the web app or from `tsune.v1.AutomationService/RunAutomation` can override them |
| Trigger | A `trigger:` step or `on_merge:` passes the parent's inputs that the child declares, and its own `vars:` |

## Retries

| Kind | The job retries when | Default |
| --- | --- | --- |
| `runner_lost` | its runner stopped heartbeating for 10 minutes, stopped the run by itself, or started again after a crash and [reported the run lost](runners.md#when-a-runner-is-lost) | `retries: 2`, `backoff: 10s` |
| `run_failed` | a step failed, or the run timed out | `retries: 0`, `backoff: 1m` |
| `checks_failed` | the checks of its pull request failed, or the branch conflicts with its base ([PR Steward](pr-steward.md)) | `retries:` `github.steward_retries`, `backoff: 0s` |
| `review_requested` | a review bot that `review_bots` lists asked for changes on its pull request ([Review comments and commands](pr-steward.md#review-comments)) | `retries: 2`, `backoff: 0s` |
| `usage_limit` | a harness hit its [usage limit](#usage-limits), such as the session or weekly limit of Claude Code | `retries: 3`, `max_wait: 24h` |

| Field | Value |
| --- | --- |
| `retries` | How many times the job runs again after its first try, from `0`, which never retries, to `5` |
| `backoff` | The wait before the first retry, from `0s` to `1h`. It doubles for each retry after that, up to an hour |
| `max_wait` | For `usage_limit` only: how far ahead a reset can be, from `1s` to `168h` |

A kind or a field that the `retry:` block leaves out keeps its default. With no `retry:` block, a
job whose runner keeps getting lost runs three times in all.

## Shipped pipelines

The `tsune` program has one built-in pipeline:

| Pipeline | Steps |
| --- | --- |
| `default` | `checkout`, `implement`, `check`, `publish`, `merge-gate` and `merge`. The last two run in its [merge gate run](merging.md#merge-gate). Its `check` step runs the [repository checks](checks.md#repository-checks). A job that names no pipeline uses it |

To run the [formal checks](checks.md#formal-checks) of a repository before the merge, copy the
[`formal-verify` recipe](recipes.md#formal-checks-before-the-merge).

The pipeline uses these built-in files, among others:

- `prompts/rules.md` holds the rules for every agent: run headless, record guesses in
  `assumptions.md`, and follow the instructions of the repository.
- `scripts/checkout.sh` clones the repository with `tsune checkout` and switches to the branch of
  the job.

## How a run works

Each command step runs with `sh -e`, in one workspace on one runner. The workspace starts empty, so a
clone of the repository is a step like any other. The steps run in order. The first command that fails
ends its step and the job, and Tsune skips the steps after it.

Each step is a new process, so steps hand work on through files in the workspace. The
[step reference](step-reference.md) lists the commands, the variables and the control files that a
step can use. Steps run at a lower CPU priority, so a busy run cannot starve the control plane.

A pipeline that merges runs its last steps as a [merge gate run](merging.md#merge-gate), in a
workspace of their own.

Steps run headless, and nothing can answer a question in the middle of a step. `prompts/rules.md`
tells the agent to make the smallest reasonable choice, and to list each choice in `assumptions.md`
in the control directory. To pause between steps for a person, use a [gate](gates.md).

After a job ends, Tsune looks for an open pull request on `TSUNE_BRANCH`, and records its number on
the job.

### Timeouts

A run has three timeouts:

- **`timeout`** counts the time that the run runs, not the time that it waits.
- **`idle_timeout`** stops a step that prints nothing for that long, 15 minutes unless the step sets
  one. The job fails and says why. An agent prints a line for each message and action, so only a tool
  call that takes that long stays quiet. Give such a step a longer `idle_timeout`.
- **`queue_timeout`** is how long the run can wait for a runner. With neither it nor
  `server.queue_timeout` set, a run that no online runner can take stays queued for good.

Each of these timeouts, and the `timeout` of a step or a gate, must be `1s` or more. The factory does
not load with a shorter one.

A step that hits a timeout gets SIGTERM and five seconds to exit cleanly, then Tsune kills it.
Tsune keeps the usage that a harness reported before then. A harness that reports its cost only when
it finishes, such as Claude Code, shows none.

When a queue timeout passes, Tsune cancels the run and the job fails. The error names what no online
runner had, such as a label, a harness or the isolation. The job does not retry, because its run would
only wait again. The queue timeout holds for every run of a job, and a reload does not change it for a
run that is queued already.

### Loops

An agent in a loop keeps printing, so no timeout finds it early. While the step runs, the job page
shows a tool call that the agent keeps making with the same input and the same result:

- 3 failures in a row
- 10 successes in a row, because to read a file again or to poll is often fine

Other calls in between do not count, so a loop of several calls shows too. Tsune stops nothing.

### How retries work

- A retry runs the failed run again. A run that resumed after an approved gate resumes there again,
  with the same time left, so nobody approves twice. If
  [the pipeline changed](gates.md#when-the-pipeline-changes) up to that gate, the job fails and keeps its work.
- The job stays `working` while it waits for a retry. It posts why and when the retry starts, such as
  `Lint failed. Retry 1 of 2 starts in 1m.` Nobody is notified until the last retry fails.
- A reply, rerun or gate approval from a person, and a PR Steward run, count lost runners and failed
  runs from zero again. A rerun, a reply or a pull request comment from a person counts the retries of
  PR Steward from zero too.
- A run retries as the factory that it was queued with says, so a reload changes only the runs queued
  after it. PR Steward reads the current factory and `github.steward_retries` each time it looks.

These runs never retry:

- A run whose push was [held](push-guard.md). A person decides at once.
- A run that went over its [budget](budgets.md). A person runs it again with
  [a higher budget](budgets.md#run-an-over-budget-job-again).
- A run that the control plane refused: its pipeline is gone, its checkpoint cannot be read, or it has
  no token.
- A run after a gate that nobody [approved for its change](gates.md#when-the-pipeline-changes).
- An automated job that reached a gate with no timeout.

### Usage limits

A Claude Code or Codex subscription can run out of its session or weekly allowance in the middle of a
job. Tsune then keeps the work, waits until the limit resets, and resumes at the step that hit the
limit.

- **While it waits.** The job stays `working` and holds no runner. The job page says what it waits
  for, and nobody is notified. The next run starts a minute after the limit resets, at the step that
  hit it, with the run timeout that was left. When the harness names no time, Tsune tries again 15
  minutes later.
- **A limit at checkout.** A limit at or before `checkout` saved no checkpoint, so the run that
  ended runs again, as a retry does.
- **The project cap.** A job that waits longer than an hour gives up its place under the
  `max_running_jobs` cap of its project. It takes a place again when its run starts.
- **Too many waits.** `retries` is how often a job waits for a usage limit, and `max_wait` is how far
  ahead a reset can be. Past either, the job fails, and its message says when the limit resets.
- **Other retries.** The retries of a failed run never start for a usage limit, because they would
  only hit it again. A reply from a person counts the waits from zero, but keeps the wait.

## Limits

- A pipeline has no branches, loops or parallel steps. To review and then fix, write the review
  step and then the fix step.
- The factory files that a run carries must add up to less than 4 MiB. The files of the repository are not in this sum,
  and they have [a limit of 1 MiB](#when-a-job-reads-the-files-of-its-repository).
- Loop detection shows nothing for a harness whose stream holds no tool results. Examples are
  the stream of Pi, and the stream of Codex for a web search.
- A usage limit that needs a person to buy credits, or a spend cap, does not reset by itself. It
  fails the run as any failure does.

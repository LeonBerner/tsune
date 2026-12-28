# 0014: Pipelines stay a straight list of steps

*   **Status:** Accepted
*   **Date:** 2026-12-08
*   **Epic:** [#67](https://github.com/LeonBerner/jidoka/issues/67), issue [#93](https://github.com/LeonBerner/jidoka/issues/93)

## Context

A pipeline is a straight list of steps ([VISION.md](../../VISION.md)). Steps run in order in one workspace
on one runner, and the first that fails ends the run. [ADR 0013](0013-durable-execution-with-dbos.md) made
each job a DBOS workflow. A durable engine makes branching look cheap, so this record decides on purpose
whether pipelines gain conditions or fan-out.

The workflow does not run steps. Its one step is `Engine.Advance` (`internal/engine/advance.go`).
That step reads the job and acts on what the job waits for: a run, a person at a gate, or an
open pull request. A runner gets every step of the pipeline in one `RunRequest`
(`api/runner/v1/request.go`) and runs them one after another in one workspace. A branch inside
a run would be runner code and a change to the runner protocol. It would not use DBOS at all.

### What already branches

Jidoka already has conditions, loops and fan-out. None of them sit in the list of steps.

- **Conditions inside a step.** A script checks whether its step has work and ends with
  `exit 0` when it has none. `publish.sh` pushes nothing when the branch has no commits.
  `merge-gate.sh` skips the merge gate when there are no commits or the review was not
  accepted. `revise.sh` runs no agent unless the review's verdict is `revision_needed`.
- **Conditions in the control plane.** `jidoka merge` hands the pull request to the control
  plane. The control plane merges it only when `github.auto_merge` is on, the merge gate
  approved it and its checks passed.
- **A person at a gate.** A `gate:` step pauses the job. Approve resumes it from a checkpoint, Send back runs
  steps again with a comment, and Deny cancels it.
- **Loops across runs.** A retry policy runs the job again after a lost runner or a failed
  run. PR Steward queues a fix run when the pull request's checks fail. Each is a new run of the
  same steps.
- **Fan-out across jobs.** A `trigger:` step and an `on_merge:` rule start linked jobs. `on_merge:` takes a
  list, so one merge can start several. A `trigger:` step can also read its jobs from a file of an earlier step
  ([ADR 0026](0026-one-repository-per-job-and-a-home-repository.md)).

  Each linked job has its own workspace, branch, runner labels, timeout and workflow. The factory rejects
  unknown targets and cycles at load, after it expands `extends` (`internal/factory/triggers.go`). A step's
  trigger starts its linked job only when the run succeeds or pauses at a gate.

### What the factories need

Tsune ships four pipelines: `default`, which is built in, and three recipes.

| Pipeline | Steps | Needs more than today |
| --- | --- | --- |
| [`default`](../../examples/factory/pipelines/default.yaml) | checkout, implement, check, publish, merge-gate, merge | No. Publish and the merge gate skip in their scripts. |
| [`cross-model-review`](../../examples/pipelines/cross-model-review.yaml) | `default` with review and revise after implement, and a review before the merge gate | No. Revise reads the review's verdict, so the two cannot run at once. |
| [`formal-verify`](../../examples/pipelines/formal-verify.yaml) | `default` with verify before the merge | No. Verify runs after the merge gate on purpose, so that no agent runs between the checks and the merge. |
| [`plan-across-repos`](../../examples/pipelines/plan-across-repos.yaml) | checkout, projects, plan, gate, a trigger that reads `jobs.json` | No. The plan is a file, and each change is a linked job. |

Almost every step reads what the step before it left in the workspace or in `$TSUNE_DIR`: the clone,
the commits, `review.json`, `merge-gate.json`, `plan.md` or `jobs.json`. The merge gate and verify are the one
pair that read nothing from each other, and their order is a choice for safety. Every condition is a line or
two in a script, and it reads what an earlier step left.

## Options

| | Keep the straight list | `if:` on steps | Parallel steps in a run | Linked jobs and a wait for them |
| --- | --- | --- | --- | --- |
| What it adds | Nothing. Conditions stay in scripts, and fan-out stays in triggers. | A condition the runner checks before a step | Two or more steps at once in one run | A parent that waits for the linked jobs it started and reads their results |
| Need in the factories | Covers all four pipelines | Would replace a few `exit 0` lines | None that anybody measured | None. No parent reads a linked job's result. |
| Runner protocol | No change | A condition language the runner evaluates over the workspace | Processes at once, interleaved event logs, and a rule for the other steps when one fails | No change |
| Workspace and branch | One of each per job | One of each per job | One workspace and one branch that two agents write at once | One of each per job |
| Checkpoints and resume from a step | No change | Resume must know which earlier steps a condition skipped | A checkpoint taken while another step writes, and resume from a step that ran beside others | No change |
| Job page and traces | No change | A condition can skip a step | The list of steps becomes a graph, and `run_stages` rows and step spans lose their single position | The parent's page shows what it waits for |
| Uses DBOS | No | No. The runner evaluates it. | No. The runner runs it. | Yes. The parent's workflow waits for its children. |

An `if:` has to read the workspace, because that is where an earlier step left its verdict. It
would be a shell test that the runner runs before the step. That is what
`[ "$(jidoka verdict)" = revision_needed ] || exit 0` in `revise.sh` already is. The one thing
`if:` would add is that the job page shows the step as skipped, not succeeded.

With parallel steps in one workspace, two agents write one git tree and one branch at once.
If each step gets its own workspace, each is a separate run. A separate run with its own branch
is a linked job.

Jidoka runs headless steps that end in a pull request. A job is one branch and at most one pull
request, and a person reviews it by reading its steps from top to bottom. A graph of steps
makes that page harder to read for the person Jidoka is built for. `VISION.md` rules out a
general workflow engine.

## Decision

Pipelines stay a straight list of steps. Jidoka adds no `if:`, no parallel steps, no loops and
no graph syntax inside a pipeline.

- A condition belongs to the step that has it. A script that finds no work ends with `exit 0`,
  as `publish.sh`, `merge-gate.sh` and `revise.sh` do.
- Fan-out is a linked job, started by a `trigger:` step or an `on_merge:` rule. Each linked job
  has its own workspace, branch, runner and workflow.
- A choice a person makes is a gate.
- A trigger can choose its linked jobs at run time, from a file that an earlier step wrote
  ([ADR 0026](0026-one-repository-per-job-and-a-home-repository.md)). The pipeline still names what they can
  use and how many there can be.
- A loop is a retry policy or a PR Steward fix run. Each is a new run of the same steps.

## Consequences

- The runner protocol, checkpoints, resume from a step, `run_stages`, step spans and the job
  page's list of steps keep one position for each step.
- A step that skips its work in its script shows as succeeded on the job page. If people
  misread that, the smaller fix is a way for a step to report that it skipped. The job page
  already has a skipped state for the steps after a failure. That fix is not an `if:`.
- A trigger that names its pipeline starts its linked job whenever a successful run reaches it. If the start
  depends on something, the trigger reads its jobs from a file. Or the linked pipeline checks its own
  condition in its first step and ends early.
- A parent never waits for its linked jobs. That wait is the one form of fan-out the durable
  engine would make cheap. Nothing in the factories needs it yet.

### What would reopen this

Decide this again when a real factory shows one of these:

- Two steps in one pipeline that read nothing the other writes. A team has also measured the
  time that a run of one after the other costs. Weigh two linked jobs first.
- A parent that must act on its linked jobs' results, such as a release that waits for deploys
  to several regions. That is a wait in the parent's workflow, not a branch in its steps.
- Conditions that outgrow a line at the top of a script, or the same condition copied into many
  scripts.

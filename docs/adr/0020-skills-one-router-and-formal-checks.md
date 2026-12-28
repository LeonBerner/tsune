# 0020: Skills, one router and formal checks

*   **Status:** Accepted
*   **Date:** 2026-12-10
*   **Epic:** [#208](https://github.com/LeonBerner/tsune/issues/208), issues
    [#202](https://github.com/LeonBerner/tsune/issues/202) to
    [#206](https://github.com/LeonBerner/tsune/issues/206)

## Context

Before epic #208, an agent learned how to work from its agent file and `prompts/rules.md`.
Nothing asked it to find a root cause, to see a test fail before trusting it, or to back a claim.
The epic brings in the ideas behind [pstack](https://github.com/cursor/plugins/tree/main/pstack)
by Lauren Tan (MIT). They are a router skill and a playbook for each kind of work. They also
include principles that an agent reads only when their trigger fires, and checks that code
enforces instead of prompt text.

What shipped:

- **`skills/`.** A folder of skills. `skills/embed.go` puts it in the `tsune` binary, and it is in effect in
  every factory that does not replace it. The runner keeps `skills/` read-only in the sandbox.
  `internal/archtest/skills.go` rejects `TSUNE_` and `factory/` anywhere under `skills/`, so the
  skills work in any harness.
- **The router.** The `core` skill, with eight playbooks and nine principles (#226, #227, #239).
  The implement agent writes its route to `route.json`, and `tsune pr open` adds it to the pull
  request.
- **Formal checks.** `tsune verify` runs the checks under `.tsune/verify/` that a change
  touches, and `tsune merge` holds the pull request when one fails or drifted (#240). Four
  checks of Tsune's own core came first (#243, #244, #245, #246).

The epic set four defaults before the work started. This record says what the epic decided and
shipped for each. Two differ from the defaults: there are nine principles, not eight, and the
verify step stays out of `default`.

[ADR 0014](0014-pipelines-stay-a-straight-list.md) keeps pipelines a straight list of steps. The
router is a skill that an agent reads inside a step, so it adds no control flow to a pipeline.

[ADR 0041](0041-the-pipeline-is-tsunes-and-the-agents-are-yours.md) decides that the router leaves the program, but
nobody built that yet. This record describes the program of today. After the change, this is so:

| Part of this record | After ADR 0041 is built |
| --- | --- |
| The `core` skill with its playbooks and principles, and its two modes | They hold, in a template that a person can copy. The `tsune` program has no skill |
| `route.json`, and the closed sets of names in `internal/step/contract/route.go` | They go away. The screenshots get a file of their own |
| The merge gate and publish stay outside the router | This holds |
| The verify step is opt-in, and how Tsune checks `jobs.Decide` and its concurrent parts | This holds |
| The measurement of #207 | It measures the template |

## Decision

### 1. Nine principles, each a file that the router indexes in one line

The epic proposed about eight. `skills/core/references/principles/` holds nine:

- The five the epic named: `smallest-change`, `fix-root-causes`, `prove-it-works`,
  `model-the-domain` and `end-each-step-in-a-check`.
- `show-the-check-fails`, because the epic's risk table says a check that never failed
  proves nothing.
- `back-every-claim` and `decide-and-record`, because a headless agent has nobody to ask and its
  report is all a reviewer sees.
- `attack-the-premise` (#227), because a PR Steward fix run after a failed fix is its trigger.

A principle is a file under the `core` skill, not a skill of its own as in pstack. Every skill
costs each session a line of context in the harness, and the agent reaches a principle only
through the router (#226). The router's index has one line per principle, which names its
trigger.

`contract.ReadRoute` takes principle and playbook names from closed sets in `internal/step/contract/route.go`.
`TestRouteNamesMatchTheCoreSkill` holds those sets to the files under `skills/core`. A new
principle goes in only when the eval in #207 shows it helps. It adds its file, its line in the
router and its name in `route.go` in one change.

### 2. The verify step is opt-in, in the recipe `formal-verify`

The recipe `examples/pipelines/formal-verify.yaml` is `default` plus a `verify` step in the merge gate run,
after `merge-gate` and last before `merge`. A person copies it into the factory. A job then names it, or
`default_pipeline: formal-verify` sets it for each job. `tsune merge` reads `verify.json` only when the run
wrote one, so `default` holds no merge for a formal check. In a repository with no formal checks,
`formal-verify` merges as `default` does.

The epic planned to move the step into `default` after four checks of Tsune's own code passed, and failed on
each of their mutants. That condition holds, but the step does not move.
[ADR 0038](0038-first-a-tool-for-one-person.md) builds in one pipeline and makes `formal-verify` a recipe.

### 3. `jobs.Decide` is checked in Go by bounded search, and concurrent parts in TLA+

A check calls the real code when the code is a function that a test can call with every input
inside a bound. A check is a TLA+ model when the property depends on how processes interleave,
which a Go test cannot enumerate. A Go check cannot drift from the code that it calls, but a
person must update a model by hand with the code. Tsune therefore keeps TLA+ to the parts where
processes run at once.

| Check | Tool | What it searches |
| --- | --- | --- |
| `jobs-decide` | Go, `TestDecideHoldsOnEveryBoundedSequence` in `internal/jobs/search_test.go` | Every sequence of events a job can take, to a fixed point, against the real `jobs.Decide` |
| `merge-rule` | Go, `internal/ship/merge_rule_test.go` and `internal/engine/merge_rule_test.go` | Every hand-off and the pull request histories that it reaches through the real `NewWatch` and `LookOnce`, and job histories through `Complete` and `lookAt` |
| `outbox-delivery` | TLA+, `OutboxDelivery.tla` | Two outbox workers at once, as in a leader handover, with crashes between send and mark |
| `run-leases` | TLA+, `RunLeases.tla` | Runners that take and report on any run at any step, the leader's sweep, and a person who cancels or starts a new turn |

The `SKILL.md` of each check in `.tsune/verify/` has its bounds and its numbers.

The merge rule was not in the epic's decision. It follows the same rule, because the watch and
the hand-off are functions that a test can call with every answer the forge can give.

Every check proves that it can fail. `just verify-mutants` applies each patch in a check's
`mutants/` folder to a temporary worktree. It expects the check to fail with the name of the
property that the patch breaks. A check with no mutants fails. `scripts/tlc.sh` fails when TLC
prints no coverage or an action never ran, so a model that cannot reach a state passes nothing.

Each TLA+ check's `SKILL.md` lists where its model departs from the code. The Formal checks CI
job runs `just verify-mutants`, and the `check` job needs it.

Two checks found bugs in the code. The merge rule check found that PR Steward could queue a fix run
on a commit a person pushed. The cause was that the watch named the head the merge gate run
reported, instead of the head that the control plane gave it. #242 fixed it. The outbox model found
that a worker could send a row after its claim ran out (#248). #249 fixed it, and the model now
checks `OneHolder` and `NoLateTrackerRow`.

### 4. One router with two modes, and the merge gate and publish stay outside it

The `core` skill is the only router. An agent reads it first and takes one of two modes:

- **Implement mode.** The agent takes the first row of the playbook table that fits the work.
  The rows are investigation, authoring a skill, formal verification, frontend, bug fix, performance,
  refactoring and feature. The agent reports the playbook and why, the principles that changed a
  decision, and the checks it ran.
- **Review mode.** The agent judges a change and changes nothing. It follows no playbook. It
  looks for what the change breaks outside the diff and says how far it tested each fact that
  the change's safety rests on.

`agents/implement.md` reads the router and writes `route.json`. Text in the prompt cannot pick a
playbook or skip its steps. `agents/review.md` reads the router in review mode.

`agents/merge-gate.md` and `agents/publish.md` do not read the router. The merge gate rates risk
against the team's merge policy, and publish opens a pull request. Neither does a kind of work
that a playbook describes. `agents/revise.md` does not read the router either, because in a
review pipeline it would overwrite the route that implement wrote.

A separate review router would repeat the principle index and add a second line to every
session's context. One router also gives #207 one thing to measure.

The agent file names the router on purpose. In #231 the skills index alone did not route. A model
fixed a planted bug and opened no skill. With `implement.md` sending it to the router, the same
kind of run opened `skills/core/SKILL.md`, then `bug-fix.md`, and wrote a failing test before the
fix (#239). Tsune measured both, with one run each.

## Consequences

- A change to the playbooks or the principles touches the files under `skills/core` and the
  closed sets in `internal/step/contract/route.go` together. A playbook that a team adds to its own factory
  shows as not valid in the route until Tsune ships it.
- `skills` is a data-only package that `internal/factory` can import, like `examples`. A file in the factory of
  a person replaces the built-in one.
- With `formal-verify`, every change to code that a check covers goes to a person. The change
  drifts unless it updates its check, and an update to the check trips the tripwire (#240).
- The tripwire covers the files of a check only in `.tsune/`. Tsune's own Go checks keep their tests in
  `internal/` and their commands in the `Justfile`. A change that weakens one of those files and
  touches no covered code neither drifts nor trips the tripwire. A list of files that a
  check trusts (#205) would close that gap, and nobody built it.
- CI installs Java 21 and the pinned TLA+ tools. No shipped runner image does, and Tsune builds
  no image for the `formal` runner label. A TLA+ check in a job's `verify` step fails on a runner
  without them, and holds the change for a person.
- Whether the router earns its place is open. #207 measures it by merge rate, human touches and
  cost per merged pull request, and `scripts/measure_router.py` runs that measurement
  ([how](../dev/router.md)).

### What would reopen this

Decide this again when one of these happens:

- #207 shows that the router does not raise the merge rate or lower human touches, or that it
  costs more than it saves.
- A Go search cannot reach the states a property needs inside CI's time, or a property of
  sequential code depends on timing. Weigh a TLA+ model then.
- A third kind of agent needs the router, such as a merge gate that reads skills.

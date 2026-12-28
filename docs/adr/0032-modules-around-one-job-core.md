# 0032: Modules around one job core

*   **Status:** Accepted. The rules still count, and the code breaks them in two places. Nobody moved
    the code into the modules of the table.
    It is open whether that move is still a goal
*   **Date:** 2026-12-23
*   **Epic:** [#671](https://github.com/LeonBerner/tsune/issues/671)

## Context

The first layout expected that most changes touch one module and the contract. That did not happen.
`scripts/measure_spread.py` counts what each merged feature touched. The table shows the 103 features
from 2026-12-10 to 2026-12-23. The second layout is the one below, replayed on the same commits.

| | Median | Mean | 90th percentile |
| --- | --- | --- | --- |
| Production files | 13 | 17.0 | 32 |
| Modules, where each folder is a module | 5 | 6.7 | 14 |
| Modules in the layout below | 4 | 4.4 | 8 |

A production file is a hand-written Go, SQL, proto or TypeScript file that is not a test, a fake or a
tool.

The table also says that a move of the code is not enough. A feature stays at 13 files. Many of those
files copy one type from layer to layer, so the copies must go before the code moves.

A second measurement on 2026-12-25 said the same ([#743](https://github.com/LeonBerner/tsune/issues/743)). Five
typical features needed 12 files in the median, and it was 13 before. Each file that fell away belonged to a
feature that was removed.

The engine is where most features meet. It holds the workflow of a job, the pull request watch, the
queue and the leases in one struct. When this record was made, the workflow code and the pull request code
referred to each other 38 times.

## Decision

Keep one binary, one database and one contract in `api/`. Group the code around one core that owns the
life of a job.

### What the code has today

The modules of the table do not exist. The rules below still count for the packages of today, and the code
[breaks them in two places](#rules). `internal/` has about 50 folders, and they have the names of before,
such as `engine`, `controlplane` and `sources`. On 2026-12-25, after the second measurement, the parts of
[#727](https://github.com/LeonBerner/tsune/issues/727) that only move code were closed as not planned. These
parts happened:

- A job and its runs have one store, and the engine reaches it through a port of its own.
- The runners share one path that carries out a run.
- The web app is in `web/`.
- Each part gets its settings as values.

Nobody decided yet whether the move is dropped or only waits. Until then, new code goes into the packages of
today and keeps the rules. `ARCHITECTURE.md` describes the packages.

### The modules

This is the layout that the decision named, and the rules use its words.

| Module | What it holds |
| --- | --- |
| `workflow` | What a job does next, the results of runs, and the outbox |
| `shipping` | The pull request watch, PR Steward and the merge policy |
| `dispatch` | The queue, the leases, and the match of runs to runners |
| `job` | The pure rules in `job/decide`, the store with its migrations, access and linked jobs |
| `factory` | Pipelines, agents, live settings and projects |
| `intake` | The one path that creates a job, and the issue trackers |
| `automations`, `evals`, `insights` | One feature each |
| `runner` | The daemon, a run, the executors, the harnesses, the sandboxes and the egress proxy |
| `step` | The commands inside a step, and the files that they share with the control plane in `step/contract` |
| `server` | HTTP, sign-in, people and the list of runners |
| `cli` | The commands of an operator |
| `forge` | The `Forge` port, GitHub and Forgejo |
| `platform` | The database connection, metrics and the updater |

[`scripts/target-layout.txt`](../../scripts/target-layout.txt) maps the files to these modules, for the
measurement. It does not name the packages of the terminal interface yet, so the script stops at them.

### Rules

1. `job/decide` does no I/O.
2. The core calls downward only: `workflow`, then `shipping` and `dispatch`, then `job`, then
   `factory`. `shipping` and `dispatch` do not import each other.
3. A feature (`automations`, `evals`, `insights`) may use the core. The core never imports a feature.
4. Runner code and control plane code never import each other. They share `api`, `forge`,
   `step/contract` and a few packages that the list `shared` in `internal/archtest` names.
5. `server` and `cli` translate requests. They decide nothing.

`internal/archtest` checks the imports of the packages of today, with no list of exceptions. It checks rule
1, rule 4 and the direction from the core to its adapters. It cannot check the order of rule 2, because
`workflow`, `dispatch` and a part of `shipping` are one package, `internal/engine`.

The code breaks the rules in two places:

- **Rule 2.** The jobs store asks `internal/ship` whether a job waits for its checks.
- **Rule 3.** The engine makes its spans with the feature `internal/traces`
  ([ADR 0035](0035-domain-driven-and-hexagonal.md)).

### Why `workflow` is on top

The workflow asks the pull request code what to do, and the pull request code reads the settings of the
workflow and wakes its jobs. If the workflow were a part of `job`, then `job` would call `shipping`,
and `shipping` would write through `job`. That is a loop.

On top, `workflow` calls the other three, and none of them calls it. To get there, `shipping` returns its
answer, and `workflow` wakes the linked jobs.

### What stays from the first layout

- **One binary and one database.** The control plane stores jobs and runs no step. Runners dial out for work.
- **A pure core.** A lifecycle is a function from a state and an event to a state and effects. The
  store records what it returned.
- **Ports only at the edges.** An interface exists for an outside system, for a store, or for something that
  varies. A store knows its transactions, because a claim of a run and an answer at a gate depend on them. So no
  store hides behind a general port with `Save` and `Find`.
- **No folders by layer.** No folder with a name such as `domain/` or `adapters/` holds every feature.

## Alternatives considered

- **Separate services.** The API, the scheduler and the runners would each be a service. This costs every
  person who hosts Tsune a distributed system before there is load that needs one. The roles of one binary
  ([ADR 0016](0016-control-plane-roles.md)) keep it possible.
- **Clean or onion architecture.** It is the same idea with more layers. It adds code that maps between the
  layers, and separates nothing more.
- **A rewrite from an empty repository.** Many security rules live in small details, such as how a
  token is handled or a process is stopped. Few tests work from outside their package, so few would
  carry over.
- **Only tidy the packages of today.** The copied types stay, and so do the many small modules. This is closest
  to what happened, but the copied types of an agent's options went away.
- **One folder for each feature.** Most features change the lifecycle of the same job. Only evals,
  automations and insights are far enough from it.

## Consequences

- The work removed features and copied types first. The script then measured again, and that result stopped the
  move of the core.
- The aim was a median feature of about 8 production files. It was not reached. The estimate in #743 says that
  a move of the code would not reach it.
- To measure again, first give each new path a line in `scripts/target-layout.txt`. The script stops at a file
  that no line names.

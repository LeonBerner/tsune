# 0035: Domain-driven design and hexagonal architecture are the core principles

*   **Status:** Accepted. The code follows a part of the rules.
    [What the code does not follow yet](#what-the-code-does-not-follow-yet) lists the rest. It is open whether
    the code moves further
*   **Date:** 2026-12-24
*   **Epic:** [#727](https://github.com/LeonBerner/tsune/issues/727)

## Context

[ADR 0032](0032-modules-around-one-job-core.md) names modules and says which may import which. It
does not say what a module owns.

Without such a rule, the limits between the parts got weak. When this record was made, the core knew the SQL of
the jobs store, and 13 packages imported the code that reads `config.yaml`. A change of the wire could change
the rules of a job. General code sat inside the modules that used it, so nobody could test or reuse it alone.

## Decision

Two principles decide where code goes:

- **Domain-driven design.** A module is a bounded context. Inside it, each word has one meaning and
  each rule has one home.
- **Hexagonal architecture.** The core is inside. It says what it needs in ports. Everything
  outside, such as HTTP, a database, a forge or a runner, is an adapter. An adapter depends on the
  core, and the core never depends on an adapter.

When another rule and these principles disagree, change the other rule in a new record.

### What each module owns

The modules are the groups of ADR 0032. They are not folders, and the packages of today have other names.

| Module | What it decides | Tables that only it reads and writes |
| --- | --- | --- |
| `job` | The states of a job and its runs, who may have Tsune read or write, and the order of linked jobs | `jobs`, `job_events`, `job_entries`, `human_touches`, `outbox`, `runs` and each `run_*` table |
| `shipping` | When a pull request merges, and when PR Steward runs | None. It keeps its watch on the job |
| `dispatch` | Which runner gets which run, and what the run may read | None. It claims runs through `job` |
| `workflow` | What a job does next | None. It delivers the outbox through `job` |
| `factory` | Which pipelines, agents and settings are valid and live | `factory_snapshots`, `projects` |
| `intake` | Whether a request becomes a job | `source_cursors`, `tracker_label_names` |
| `automations` | When a saved job starts | `automations` |
| `evals`, `insights` | What the figures of past jobs say | None. They read through `job` |
| `traces` | What a trace of a job shows, and where it goes | None. It reads through `job` |
| `server` | Who a person is, what their role allows, and which runners exist | `users`, `invites`, `sessions`, `tokens`, `auth_state`, `oauth_transactions`, `sign_in_limits`, `forge_accounts`, `runners` |
| `platform` | Nothing about jobs | `leader_leases`, `server_identity` |

`runner`, `step`, `cli` and `forge` own no table. `traces` is one more module than ADR 0032 names.

### Rules

These rules add to the five of ADR 0032.

**Rule 1. One word, one meaning.** The pull request that adds a module also adds its name to [the
glossary](../../GLOSSARY.md). It also changes each entry that uses the word in another way. For example, a
workflow is the DBOS workflow of a job in the glossary, and a module in ADR 0032.

**Rule 2. The rules have types of their own.** In the end, `job/decide` imports nothing from `api/`.
The code that reads a request or a row converts it once.

**Rule 3. A job and its runs change together.** They are one aggregate. A change goes through
`job/decide`, in one transaction of the job store that locks the job. Other modules hold the ID of a
job, or a copy that they only read.

**Rule 4. One owner for each table.** Only the owner has SQL for a table. Another module calls a
function of the owner. The migrations stay one history ([ADR 0004](0004-schema-migrations.md)), so
the folder of a migration does not name an owner.

**Rule 5. Only `shipping` reads the watch.** The job keeps the watch as a value and does not look
inside. `shipping` has the type, and functions for what others ask, such as whether a job waits for
its checks.

**Rule 6. People and runners are packages of their own in `server`.** `identity` and `fleet` hold
their rules. A handler calls them, so rule 5 of ADR 0032 still holds.

**Rule 7. Only one building block imports OpenTelemetry.** It sends spans and knows nothing about jobs.
`traces` turns a job into spans. It is a feature, so the core never imports it.

`job/decide` has no word for a trace. The job keeps the trace ID as a value and does not look
inside. The outbox says that a run or a job ended, and `traces` makes the spans from that.
`workflow` and `dispatch` each have a small port for it, and `server` connects them.

### Layers

Dependencies point to the core. The building blocks are below everything.

| Layer | Modules | What it may know |
| --- | --- | --- |
| Adapters that call the core | `server`, `cli`, and the pollers of the trackers | The public functions of the core and the features. `server` also reads the settings and connects the parts |
| Features | `automations`, `evals`, `insights`, `traces` | The core, through its public functions |
| Core | `workflow`, `shipping`, `dispatch`, `intake`, `job`, `factory` | Its own ports, and never an adapter |
| Adapters that the core calls | The stores, GitHub, Forgejo and Linear | The port that it fills, and the types of the core in it |
| Runner | `runner`, `step` | The protocol. Its executors, sandboxes and egress proxy are adapters too |
| Building blocks | `platform` | Nothing of Tsune |

**Rule 8. A store is an adapter.** `job` has the types of a job and its runs. `job/store` has the
SQL, and turns rows into those types. Each module of the core names the few steps that it needs in a
port of its own.

A step of a port is one change in the words of the domain, such as "complete a run", and one
transaction. The store calls `job/decide` inside that transaction, so the locks stay in one place. A
port has no general `Save` or `Find`.

**Rule 9. A building block stands alone.** Each package of `platform` imports nothing else from
Tsune. It has its own types and its own tests. Another Go project could copy the folder and use it.

**Rule 10. Settings come in as values.** A building block, an adapter or a store gets the options
that it needs. It does not import the code that reads `config.yaml`.

These building blocks stand alone today, and `internal/archtest` checks it:

| Package | What it does |
| --- | --- |
| `internal/platform/mask` | Hides secrets in text |
| `internal/platform/redirect` | Says which redirects a client may follow |
| `internal/platform/termtext` | Filters the text of others for a terminal |
| `internal/platform/appletools` | Keeps the tools of Apple from a cache that a step can write |
| `internal/database/dsn` | Reads the address of a database |
| `internal/strictyaml` | Reads YAML and refuses what it does not know |
| `internal/triggers` | Says when a schedule is due |
| `internal/updater` | Installs a new version of the program |
| `internal/metrics` | Is the port through which a module records a metric |
| `internal/egress`, `internal/sandbox` | Keep a step away from the network and the files of the machine |

The decision also named these as building blocks. They do not stand alone today, and it is open whether they
move, as it is for the modules of [ADR 0032](0032-modules-around-one-job-core.md):

| What it does | Where the code is |
| --- | --- |
| Opens a database and applies the migrations that it gets | `internal/database`, which also has the migrations and the leases |
| Runs work in one process at a time, with a lease | `internal/controlplane/leader.go` and `internal/database/leases.go` |
| Claims rows, sends them, and tries again later | `internal/engine/outbox.go`, mixed with the senders |
| Sends spans to a collector | `internal/traces/otlp` |
| Shows how two texts differ | `internal/factory/diff.go` |

### How modules talk to the outside

| Between | How |
| --- | --- |
| The control plane and a runner | The protocol in `api/runner/v1` is the shared language. Each side converts it at its edge |
| The control plane and the web app, the CLI or an agent | The contract in `api/tsune/v1` |
| Tsune and a forge or a tracker | A port in Tsune's words. An adapter translates, so no word of GitHub or Linear gets into a rule |
| A step and the control plane | `step/contract` is a small shared kernel. A change to it needs both sides |

## Alternatives considered

- **Concrete stores in the core.** This saves the ports. But then each rule of the
  engine needs a database in its tests, and a change of a row reaches the workflow.
- **Folders by layer, such as `domain/` and `adapters/`.** ADR 0032 refuses them too. The import rules hold
  the layers. A folder is a module of the domain.
- **Wire types in the rules.** This saves a few conversions, and the first layout allowed it. But a field of
  the protocol then changes for the runner and for the rules at the same time.
- **A table of its own for the watch.** The watch and the state of the job change in one
  transaction, so a second table adds a lock and gives nothing.
- **Traces in `insights` or in `platform`.** `insights` answers questions of a person, and the core
  would import it. `platform` knows nothing about jobs, and a trace is made of jobs and runs.
- **One package for shared helpers.** A package such as `utils` gets a bit of everything, and each
  module then depends on it. A building block has one job and a name for it.
- **Types of its own for every layer.** Copied types make a feature large. So only the building blocks and
  `job/decide` have types of their own. The harnesses keep the types of the runner protocol.
- **Public packages in `pkg/`.** Nobody outside Tsune uses these packages, and a public package is
  a promise.
- **The OpenTelemetry API in each module.** ADR 0011 refused live spans, because a job is longer
  than a process.
- **A module for people.** A package inside `server` gives the same limit.

## Consequences

- To follow rule 2, `job/decide` needs types for the budget, the report and the cost of a run, and the
  store must convert the events. Each is one conversion, not a copy in every layer.
- Metrics are a building block behind the port of
  [ADR 0029](0029-metrics-are-scraped-from-a-listener-of-their-own.md). They use the format of Prometheus,
  and not OpenTelemetry.
- The ports cost some code.
- The engine names what it needs of the jobs store in one port, `engine.Store`. A split of the
  engine also splits the port. `internal/engine/example` runs a job on the core without the control plane.

### What the code follows

`internal/archtest` checks what is marked with *checked*.

- **Rule 3.** One store, `internal/jobs/store`, owns the tables of jobs and runs.
- **Rule 4.** One package has the SQL for each table. No test knows the owner of a table, but
  `internal/archtest` keeps the stores apart.
- **Rule 6.** `internal/identity` and `internal/fleet` are packages of their own (*checked*).
- **Rule 8, for the engine.** It does not import the jobs store (*checked*).
- **Rule 9.** The building blocks of the first table stand alone (*checked*).
- **Rule 10.** Only `internal/cli` and the control plane import `internal/config`, and only `internal/cli`
  imports `internal/runnerconfig` (*checked*).

### What the code does not follow yet

- **The modules.** None of them is a folder, and it is open whether the code moves
  ([ADR 0032](0032-modules-around-one-job-core.md)).
- **Rule 9, for the second table.** Those parts do not stand alone, and it is open whether they move.
- **The owner of three tables.** The jobs store has `source_cursors` and `tracker_label_names`, and the factory
  has `automations`.
- **Rule 2.** `jobs.Decide` returns the event bodies of `api/events/v1`, and it uses the report, the budget and
  the outcomes of `api/runner/v1`.
- **Rule 5.** `internal/ship` has the type of the watch. It also answers for the jobs store whether a job waits
  for its checks. But the engine still reads the stored text of the watch itself.
- **Rule 7.** Only `internal/traces/otlp` imports OpenTelemetry, and no test checks it. But `jobs.Decide`
  returns a `Trace` effect, and the engine makes the spans.
- **Rule 8, for the others.** `internal/sources`, `internal/insights` and the control plane use the jobs store
  itself. The engine uses the stores of the factory and the fleet.

`internal/archtest` checks a rule from the pull request that makes it true.

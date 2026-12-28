# 0012: Retention keeps each kind of data for its own time, and compacts what is large

*   **Status:** Accepted
*   **Date:** 2026-12-07
*   **Epic:** [#67](https://github.com/LeonBerner/jidoka/issues/67), issue [#84](https://github.com/LeonBerner/jidoka/issues/84)

## Context

The job event log ([ADR 0007](0007-job-event-log.md)) is append-only, so it grows without limit. But an
event holds only facts, and they are a few hundred bytes.

Runs grow faster. A run records up to 32 MiB of process output, in events of up to 128 KiB. Before this
decision, retention deleted all of it after 30 days. Until then a job page showed every byte, and
afterwards nothing.

## Decision

Retention ages out each kind of data on its own clock. `jobstore.Retention` lists the kinds, and
`Store.ApplyRetention` walks them every hour on the control plane leader:

| Data | Kept in full for | Then |
| --- | --- | --- |
| A finished run's process output | `server.output_retention_days`, 7 | compacted |
| The rest of its activity, its patch and progress | `server.retention_days`, 30 | deleted |
| A run's checkpoint | `server.checkpoint_retention_days`, 7 | deleted, unless its job resumes from it |

A run's data ages from when the run ended. A checkpoint ages from when the last run of its job ended. Some
jobs keep all of it:

- a job in the `working` or `waiting` state, or in review
- a job that waits at a gate
- a job with a queued or running run

Retention keeps jobs, runs, steps and the facts of every event for the job's life.

### Compaction

A step says how it ended at the end of its output. Compaction keeps that end. Each step's output,
stdout and stderr in the order they came, becomes one `process.output` event on stdout of at most
16 KiB. That event takes the place of the step's first output event.

When the step printed more, the event holds a line that says how much compaction dropped, such as
`[3.2 MiB of earlier output dropped after 7 days]`. Then it holds the last bytes, cut on a rune's
edge. Compaction deletes the step's other output events. Lifecycle events stay, so the job page and
`GetRunOutput` show each step as before, with less in it, and need no change.

Compaction leaves alone a step whose output is one event that fits, so a second compaction of a run
changes nothing. The jobs store marks a run it compacted (`runs.output_compacted`), and a partial
index holds the runs still to compact. The hourly pass finds them without reading any run's events,
and it reads each run once. If retention protected a run when it aged, the pass compacts it once the
protection ends. The pass compacts each run in a transaction of its own, so a backlog never holds
the database for longer than one run takes.

### Why job events are not deleted by type

The issue asked for a retention setting for each event type. A delete of events breaks the log's
promise. `seq` has no gap, and the log is the audit of how a job got where it is.

A delete would also save little, because a body is a few hundred bytes. The retention settings are
therefore for kinds of data, not for event types.

### Alternatives

- **Find the runs to compact by reading their events.** Every pass would scan every old run's
  output to learn that it is compact already. The flag costs one column and one index entry a
  run.
- **Remember the last cutoff that the pass compacted.** The pass would never compact a run that
  retention protected at that cutoff.
- **Keep the end of the run's output instead of each step's.** The job page shows output step by
  step, and each step's end says how that step went. A budget for the run would leave the early
  steps empty.

## Consequences

- A finished job holds what its runs printed in full for a week. Then it holds the end of each step's output
  until `server.retention_days`. After that it holds its log's facts. That is about 2 KiB a job in the
  store's long-running test, no matter how much its runs printed (`TestRetentionKeepsTheDatabaseBounded`).
- A run's event sequences have gaps once the pass compacts it. Readers page by cursor and never
  counted on them.
- Retention never changes or deletes an event of a job.
- Retention keeps delivered outbox rows ([ADR 0010](0010-transactional-outbox.md)) until
  their job is gone.

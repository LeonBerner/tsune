# 0010: What Tsune sends outside itself goes through a transactional outbox

*   **Status:** Accepted
*   **Date:** 2026-12-07
*   **Epic:** [#67](https://github.com/LeonBerner/tsune/issues/67), issue [#82](https://github.com/LeonBerner/tsune/issues/82)

## Context

Before this decision, Tsune sent messages to other systems four ways, each with its own code:

- Child-job triggers were rows in `pending_triggers`.
- Comments on issues were `job_entries` rows, posted and then marked as posted.
- A goroutine sent the `notify.webhook` post, so a crash lost it and nothing retried a
  failure.
- Tracker reports compared each job's state with `tracker_reports` on every poll.

A crash between the send and the record sent a message twice. A crash before the send could
lose one.

## Decision

The jobs store writes each outbound message as an `outbox` row, in the same transaction that appends the
event that causes it ([ADR 0007](0007-job-event-log.md)). A rolled-back event leaves no row, and a committed
event always has its rows.

`jobs.Decide` returns the effects that become rows. `Post` is for a comment on the issue, and `PRComment` for
one on the pull request. `StartLinked` is for triggers, `Notify` for the webhook and `Tell` for a tracker.
`Trace` is for the spans of a trace ([ADR 0011](0011-job-traces-from-the-outbox.md)).

Each row has a key that is unique and deterministic. The store builds the key from the job, the event's
`seq`, the kind and the effect's position. For a trigger, the key is the child's source key.

One message comes from no single event: the comment that says that all jobs of one piece of work are done.
When a linked job merges, the store writes a `work` row. Its sender looks at all jobs of the work. If they
are done, it writes the comment as a `message` row. The key of that row is made from the job that planned
the work, so Tsune writes it only once.

One worker in `internal/engine` delivers due rows. The leader runs it every second, and the store's
`OnChange` hook wakes it after each commit. Each kind has a pass of its own, so a slow target holds up only
its own kind. To claim rows, it moves `next_attempt_at` forward in one conditional update, so two processes
never send one row at once.

A success sets `delivered_at`. A failure counts the attempt and keeps `last_error`. The worker
then retries after a backoff that doubles from 1 second up to 1 hour. A failure that the target
calls permanent ends the row and keeps the error.

The key is the idempotency key wherever the target takes one:

| Kind | Target | After a crash between the send and the record |
| --- | --- | --- |
| `trigger` | the intake, keyed by the child's source key | no duplicate |
| `webhook` | the `notify.webhook` URL, with `Idempotency-Key` | at most one duplicate, unless the receiver honors the key |
| `message` | a comment on a GitHub or Forgejo issue or pull request | at most one duplicate, because comments take no key |
| `tracker` | the state, the labels and the comments of a tracker's issue | at most one duplicate of a comment, unless the tracker honors the key |
| `trace` | the OTLP collector | the same spans again, with the same IDs |
| `work` | the outbox itself: a `message` row, if all jobs of the work are done | no duplicate, because the key of the `message` row is the same |

The job page shows a delivery after its first failed try, or when Tsune gave up on it.

## Consequences

- A person can see why a delivery fails: the row stores `attempts`, `last_error` and `next_attempt_at`. Only the
  worker tries again, and no command does it.
- When a shutdown cuts off a send, the worker sends it again once its claim runs out, after at
  most two minutes.
- Delivered rows stay until Tsune deletes their job. Retention keeps them too
  ([ADR 0012](0012-retention-by-kind-of-data.md)).

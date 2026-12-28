# 0008: Live updates reach the web app over two Connect server streams

*   **Status:** Accepted
*   **Date:** 2026-12-06
*   **Epic:** [#67](https://github.com/LeonBerner/tsune/issues/67), issue [#81](https://github.com/LeonBerner/tsune/issues/81)

## Context

The web app polled before this decision. The board, the inbox and a job asked again every 2 to 10 seconds. A
running job's output asked again every 2 seconds. A change took up to 10 seconds to show, and an idle tab
still cost a request every few seconds.

Since [ADR 0007](0007-job-event-log.md), every change to a job appends an event to a gapless
log for that job. The control plane knows when a job changes and in what order.

## Decision

Two server-streaming procedures in the contract, `api/tsune/v1/jobs.proto`, carry changes.
The same protobuf as the rest of the API types them. The same Connect handlers and access
checks serve them. Tsune did not need plain SSE: Connect streams over HTTP/1.1 and
HTTP/2, and Connect-Web reads them in the browser with `fetch`.

- **`WatchJob(job_id, since_seq)`** sends the job's events after `since_seq`, in order and
  each once, then every new one. It also names a run each time the run enters the queue,
  starts, ends or sends output. A client that reconnects with the `seq` of the last message it read
  misses no event and sees none twice. The per-job `seq` makes this exact. ADR 0007 numbers a
  job's events under the job's row lock, so they commit in `seq` order.
- **`WatchJobs`** sends the ID of each job that changes. The jobs share no ordered sequence,
  and a global sequence on PostgreSQL commits out of order, so `WatchJobs` has no cursor.
  Its first message says that the stream now watches. A client reads its jobs again after that
  message and misses no change. The UI uses a change only to refresh queries, so a repeated
  change costs a request and never shows wrong data.

The jobs store calls a hook after a transaction commits, never on rollback. It calls it for each appended
event, each run queued, claimed or completed, and each deleted job. A second hook says that the output of a
run grew. The control plane fans the hooks out to its open streams in memory. With PostgreSQL, it also tells
its other processes ([ADR 0016](0016-control-plane-roles.md)).

The database stays the source of truth. A stream reads the log again after each wake-up, so two changes that
arrive as one wake-up lose nothing. A stream that has nothing to say sends a heartbeat, so that a proxy does
not close it. A stream sends at most one batch every 250 ms, so a burst of output costs a client at most
four refreshes a second.

In the web app, one `WatchJobs` stream serves the whole signed-in app. It refreshes the job
list, the board, the inbox, the stats and every cached job that names the changed job. The
job page adds one `WatchJob` stream for its job and the output of its runs.

Both streams close while the tab is hidden. A browser allows six HTTP/1.1 connections to one
host across all its tabs. `tsune start` serves HTTP/1.1 on localhost, so hidden tabs must
not hold connections.

The board, inbox, run output and dashboard queries do not poll. The queries that still poll are those that a
job change tells nothing. A queued job is one of them, because its wait depends on the runners
([ADR 0006](0006-server-state-in-query-cache.md)).

## Consequences

- A change reaches an open page in under a second. An idle page asks again only for what no stream announces,
  such as the runners.
- A parent's page shows a child's steps from the child's runs. Those steps move when the
  child's run enters the queue, starts or ends, not with each line of the child's output.
- The terminal interface follows jobs over the same streams.
- The web app calls a Connect client from an effect in one place, the live module that
  opens the streams. Everything else reads through `useQuery`, as ADR 0006 says.

# 0015: A runner talks to the control plane over one Connect stream, with a long-poll fallback

*   **Status:** Accepted
*   **Date:** 2026-12-08
*   **Epic:** [#67](https://github.com/LeonBerner/jidoka/issues/67), issue [#94](https://github.com/LeonBerner/jidoka/issues/94)

## Context

A runner used five JSON routes before this decision, and it polled for work. Each free slot polled every 2
seconds, so a queued run waited up to 2 seconds for a runner. An idle fleet of 10 runners with 4 slots each
sent 20 requests a second. A cancelled run kept going until its next heartbeat, up to 30 seconds later.

The control plane already knows when a run is queued or a job is cancelled. The jobs store reports every
commit to a feed that wakes the streams of the web app
([ADR 0008](0008-live-updates-over-connect-streams.md)).

## Decision

The runner protocol is one Connect service, `tsune.runner.v2.RunnerProtocol`, mounted under `/api`. The
number is the revision of the protocol, so two revisions never exchange a run.
[docs/runner-protocol.md](../runner-protocol.md) is its specification.

- **One stream per runner.** `Connect` is a bidirectional stream. The runner sends `hello`,
  then one `ready` for each free slot, and `heartbeat`, `events` and `completion` for its runs.
  The control plane sends `welcome`, a `run` for a `ready`, `cancel`, and an `ack` for each
  `events` and `completion`. The stream watches the feed, so the control plane assigns a queued
  run and pushes a cancel as soon as the commit lands.
- **A long-poll fallback.** A bidirectional stream needs HTTP/2, and an HTTP/1.1 proxy refuses
  it. Cloud Run without HTTP/2 end to end refuses it too. `Exchange` takes the same messages in
  a unary call. It holds a call that asks for a run for up to 25 seconds, until a run is queued.
  The runner tries the stream first, and falls back when the stream fails and `Exchange`
  succeeds.
- **The same messages on both paths.** One function on the control plane handles a runner
  message for both procedures, so the fallback cannot drift from the stream.
- **Plain Go types with a JSON codec.** The messages stay the plain Go structs in
  `api/runner/v1`, pinned by golden JSON files. Both sides pass `runnerv1.Codec`, which is
  `encoding/json`, to Connect. The wire is ordinary Connect JSON, which a runner in another
  language can speak.
- **h2c on the control plane.** `jidoka start` serves HTTP/1.1, HTTP/2 over TLS and HTTP/2
  with prior knowledge on a plain port. A runner on `http://` therefore gets the stream with no
  TLS.
- **A third procedure, `RefreshToken`**, gives a running step a new forge token.

## Alternatives considered

- **Protobuf messages for the runner protocol.** The public API is protobuf
  ([ADR 0003](0003-api-contract.md)). To move `RunRequest`, `Completion` and their dozen nested
  types to protobuf, we would change every line of the runner and the engine that reads them.
  The wire would change little, because Connect JSON is JSON either way. The JSON codec keeps
  that move open for later.
- **WebSockets.** A WebSocket also passes some HTTP/1.1 proxies. It would be a second RPC
  stack next to Connect, with its own framing, errors and auth.
- **Long polling only.** Long polling cuts the wait for a run. Each slot still holds its own
  request, and cancels still wait for a heartbeat.
- **Server streaming plus unary calls.** A server stream works over HTTP/1.1. The runner would
  still send heartbeats, events and completions as separate requests, so the request load stays.

## Consequences

- The control plane assigns a run when the run is queued, not at the next poll. A cancel
  reaches the runner when a person or the control plane makes it. An idle runner holds one open
  connection and sends nothing on it.
- The processes of a control plane share the feed over PostgreSQL ([ADR 0016](0016-control-plane-roles.md)).
  Each stream also checks for work every few seconds, so a run still starts when a wake gets lost.
- A runner behind an HTTP/1.1-only path still works and still gets runs as soon as they are
  queued, through the long poll. Its cancels wait for the next heartbeat.
- On Cloud Run, the stream needs the service deployed with `--use-http2`. The stream lives no
  longer than the service's request timeout, and the runner reconnects when the stream ends.
- A third-party runner implements three procedures over Connect JSON. The conformance suite
  ([ADR 0017](0017-runner-sdk-and-conformance-suite.md)) tests it against this specification.

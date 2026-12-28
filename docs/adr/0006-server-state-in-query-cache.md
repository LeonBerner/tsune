# 0006: The web app holds server state in a TanStack Query cache, through Connect-Query

*   **Status:** Accepted
*   **Date:** 2026-12-06
*   **Epic:** [#67](https://github.com/LeonBerner/jidoka/issues/67), issue [#113](https://github.com/LeonBerner/jidoka/issues/113)

## Context

Every screen loaded its data its own way before this decision. One used a `useEffect` with a `setTimeout`
poll loop. Others used a status loader, a hand-written cache for Settings, or a cursor poller for run
events. Each one handled cancellation, out-of-order replies, refetching after a change and the signed-out
state by itself, and the app cached nothing between screens. Coder and Argo CD put server state in TanStack
Query, and `@connectrpc/connect-query` turns each RPC of a service schema into typed hooks and query keys.

## Decision

- **One `QueryClient` and the Connect `TransportProvider`** wrap the app (`src/api/query.tsx`).
  Reads are `useQuery` and writes are `useMutation` (`useWrite`). Only the module that opens the live
  streams, `src/api/live.ts`, calls a Connect client from an effect.
- **Nothing is fresh, and the cache keeps unused answers for five minutes.** A screen shows the
  cached answer at once and asks again behind it. Five minutes covers a move between screens,
  and it is short enough that a screen opened after a long absence starts from a skeleton.
  The app does not retry a read. The screen says so and offers Retry, and a poll asks again.
- **The screens of a job do not poll.** The live streams refresh them
  ([ADR 0008](0008-live-updates-over-connect-streams.md)).
- **What no stream announces polls with `refetchInterval` on the query.** The runners, the automations, the
  setup and the evals that run do so, each at its own interval from 2 s to 60 s. A queued job also polls,
  because the reason why it waits depends on the runners.
- **Polling stops in a hidden tab.** Polling pauses while the tab is hidden
  (`refetchIntervalInBackground` stays false). Every read asks again when the tab becomes
  visible or the window regains focus, through the custom `focusManager` listener in
  `query.tsx`.
- **A write invalidates by key.** `useWrite` invalidates every read of the method's service, or the reads
  that the caller names (`invalidates`). It uses `createConnectQueryKey({ schema, cardinality: "finite" })`,
  always with the cardinality
  ([connect-query-es#449](https://github.com/connectrpc/connect-query-es/pull/449)). Then it waits for the
  reads on screen to answer. A write whose answer is the new state stores it instead (`useSeed`).
- **A run's events are one query that appends.** `ListRunEvents` is a cursor over an
  append-only log. `useInfiniteQuery` would ask again for every page on each poll. The
  query function reads the cached events instead, and asks only for what follows its cursor.
- **The cache routes a sign-out, once.** `SignedOutError` from any query or mutation reaches
  the `QueryCache` and `MutationCache` handlers. They end the session: the session read says
  nobody is signed in, and the cache drops every other answer. Screens show no
  error for it. A call that answers with it by design, such as a token that is no good,
  sets `meta: answersSignedOut`.

## Consequences

- The bundle grows by about 34 kB (13 kB gzipped).
- Tests get a fresh client per render (`src/testing/dom.ts`) and keep asserting through
  `mockApi`. A page that is left and shown again in one test finds its answers cached.
- A screen opened again shows its last answer for a moment, then the new one. Screens whose
  data a write changed while they were away show the old answer until the refetch on mount
  finishes.

# 0003: The public API is a protobuf contract served over Connect

*   **Status:** Accepted
*   **Date:** 2026-12-05
*   **Epic:** [#67](https://github.com/LeonBerner/tsune/issues/67), issue [#72](https://github.com/LeonBerner/tsune/issues/72)

## Context

[ADR 0032](0032-modules-around-one-job-core.md) asks for one contract in `api/`. Before this decision, the
public API was hand-written HTTP handlers, each with its own JSON shapes, and a hand-written `fetch` wrapper
in the web app. The same actions existed under several routes. Nothing failed when a handler renamed a field
that the web app read, and the screen broke at run time. A table in the server decided which role could call
a route, away from the types of the route.

## Decision

Define the API in protobuf and serve it with Connect.

- **Where it lives.** One [buf](https://buf.build) module rooted at `api/`. Each service is
  `api/tsune/v1/<service>.proto` in the proto package `tsune.v1`. The runner protocol in `api/runner/v1` is
  plain Go types and not protobuf ([ADR 0015](0015-runner-protocol-over-one-stream.md)).
- **What is generated.** `buf generate` writes the Go messages next to the protos, the
  Connect handler interfaces in `api/tsune/v1/tsunev1connect`, and the TypeScript
  messages and service descriptors in `web/src/gen`. The repository
  holds the generated files, and CI fails when `scripts/generate.sh` (`just generate`)
  changes them. The Go plugins are `tool` directives in `go.mod`. Buf and the TypeScript
  plugin are devDependencies of the web package, so `npm ci` is the only install step.
- **Access is part of the contract.** Every method names the access it needs with the `(tsune.v1.access)`
  option: `ACCESS_PUBLIC`, `ACCESS_READ`, `ACCESS_RUN`, `ACCESS_ADMIN` or `ACCESS_FORGE`. The last one is
  for a token that only reads a forge
  ([ADR 0031](0031-other-agents-read-as-their-owner-through-the-control-plane.md)). One interceptor reads
  the option from the method's descriptor. There is no table of routes to keep in step, and a Go test fails
  when a method has no `access`. A second option, `forge_permission`, says what the forge must allow the
  caller ([ADR 0024](0024-the-forge-decides-who-may-have-tsune-write.md)).
- **Where it is mounted.** The control plane mounts every service under `/api/`, so a
  procedure is at `/api/tsune.v1.RunnerService/ListRunners`. These stay outside the contract: the
  runner protocol, the GitHub sign-in, `/healthz`, the reads under `/forge/` and the files of the web app.
- **Reads are GET.** The control plane also serves a method with
  `idempotency_level = NO_SIDE_EFFECTS` as a GET, and the web client uses it. Reads are
  therefore cacheable, and fixtures can key on the URL.
- **Writes are POST.** Connect refuses a GET for any other method. A cookie-authenticated
  request that changes state is therefore always a POST with a JSON body. A browser cannot
  send that cross-origin without a preflight. The CSRF check in front of the API stays.
- **Errors.** Handlers return Connect errors with a code, such as `not_found` or
  `failed_precondition`. The web client turns `unauthenticated` into the signed-out state.
- **Types.** Closed sets are enums, times are `google.protobuf.Timestamp`, and an integer
  that can pass 2^31 is an `int64`, which TypeScript sees as a `bigint`.
- **Curl still works.** Connect speaks plain HTTP and JSON. A read:

  ```sh
  curl -H "Authorization: Bearer $TSUNE_TOKEN" \
    "http://127.0.0.1:7331/api/tsune.v1.RunnerService/ListRunners?encoding=json&message=%7B%7D"
  ```

  A call that changes something is a POST with the request as the JSON body:

  ```sh
  curl -X POST -H "Authorization: Bearer $TSUNE_TOKEN" -H "Content-Type: application/json" \
    -d '{"name": "old-laptop"}' \
    http://127.0.0.1:7331/api/tsune.v1.RunnerService/RemoveRunner
  ```

## Alternatives considered

- **OpenAPI 3.1.** The most familiar format, but the Go generators lag behind 3.1, and it has no
  streams, which the live updates need ([ADR 0008](0008-live-updates-over-connect-streams.md)). Access
  rules would also live in vendor extensions that no tool checks.
- **Plain gRPC.** The same schema without HTTP and JSON, so curl and browsers need a proxy.
- **Hand-written handlers with shared types.** This is what Tsune had. Nothing links a Go struct to
  the TypeScript that reads it.

## Consequences

- A renamed field in a `.proto` file fails the web build, and the error names the field.
- A change to the API is a change to `api/tsune/v1` first, then `just generate`.
- A new action is one method in a `.proto` file. The web app, the terminal interface and commands such as
  `tsune job` and `tsune project` call it. `tsune token`, `user`, `invite` and `admin` are the exception:
  they open the database ([ADR 0038](0038-first-a-tool-for-one-person.md)).

# 0022: Credentials stay in the runner's egress proxy

*   **Status:** Accepted
*   **Date:** 2026-12-16

## Context

A step's agent reads text that outsiders can write, such as issues, comments and repository files.
That text can steer the agent. Before this decision, every step held its forge token and the model keys as
ordinary variables. A steered agent could print, commit or send them. Masking hides an
accident, not a step that wants a secret out.

A tool needs a credential only in the requests it sends to one or two hosts. If something outside
the step puts it there, the step never has to hold it.

## Options

| | A proxy that reads bound hosts (chosen) | A base URL per tool | Short-lived credentials only |
| --- | --- | --- | --- |
| What it is | The step holds a placeholder. The runner's proxy ends TLS for the hosts a credential is bound to and fills the value in | The operator points each tool at a local address that adds the key | Every key is exchanged for one that expires soon |
| Claude Code, Codex, Pi, Antigravity, git | Works | Works, with a setting for each | Only where the vendor offers it |
| `gh` | Works | Has no such setting | GitHub App tokens only, for an hour |
| A tool we do not know | Works if it reads the proxy and certificate variables | Needs a setting of its own | Depends on the vendor |
| What a step can still do | Use the credential during the run | The same | The same, and take it away for its lifetime |
| Cost | A certificate authority for each runner process, which steps trust | Configuration for each tool and version | An exchange for each vendor |

[Which tools work behind the proxy](../credentials.md#which-tools-work-behind-the-proxy) lists the
tools that we tried.

## Decision

- **The runner keeps credentials, and a step holds placeholders.** `credentials:` in `runner.yaml`
  names each one and the hosts that can receive it. The runner always keeps the forge token, bound
  to the hosts of the job's forge. Each run gets its own random placeholders. An agent gets a
  second forge token that can only read, if the forge or the operator gives one.
- **The runner process serves the proxy**, in `internal/egress`, so credentials reach no other
  process. A local runner listens on `127.0.0.1`. A Docker runner listens on the gateway of its
  network on Linux, and on `127.0.0.1` behind `host.docker.internal` on macOS. `docker.allowed_hosts`
  limits the hosts that its runs reach through the proxy.
- **A Kubernetes runner's credentials stay in the cluster's egress proxy**, `tsune-egress`, which
  mounts their keys of the Secret. The runner registers each run with the proxy. So the proxy also holds the
  forge token of the run, and fills in the credentials of a run only for that run
  ([ADR 0028](0028-a-kubernetes-runner-registers-each-run-with-the-clusters-proxy.md)). Its certificate
  authority lives in memory, so a restart cuts off the active runs. A Secret that kept the authority's key
  would avoid that, and leave a key to steal.
- **It reads only the hosts a credential is bound to.** Every other connection is a tunnel it
  cannot see into.
- **The runner hides its own environment.** On macOS any process of the same user, a sandboxed
  step included, can read the environment that a process started with. No Seatbelt rule stops
  it, so `jidoka start` and `jidoka runner` pass their environment to themselves through a pipe
  and start over without it.

## Consequences

- A step can still use a credential while its run lasts: spend on the model key, or do with the
  forge whatever its token allows. It cannot take the credential away.
- The sandbox of a local runner is on by default, and the proxy is then the way out of a step. A step that
  runs as the runner's own user without a sandbox can read the runner's files and
  process. There the proxy protects against accidents only. The runner says so at start.
- A tool that pins certificates, or ignores the proxy variables, sends the placeholder and fails
  to sign in. Such a key must go in `env`.
- A runner whose steps have no way to its proxy cannot follow this record. Its steps would hold every
  credential.

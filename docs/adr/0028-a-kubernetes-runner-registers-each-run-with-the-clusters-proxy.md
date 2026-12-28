# 0028: A Kubernetes runner registers each run with the cluster's proxy

*   **Status:** Accepted
*   **Date:** 2026-12-19

## Context

[ADR 0022](0022-credentials-stay-in-the-runners-proxy.md) keeps the credentials of a Kubernetes
runner in the cluster's egress proxy, `tsune-egress`. At first, that proxy asked for no password and could
not tell runs apart. Each run has a forge token of its own, so the proxy could not hold it, and a step on
Kubernetes held its token. Any Pod that reached the proxy could also use every key it held.

## Options

| | Register each run (chosen) | A proxy for each run | Keep the token in the Pod |
| --- | --- | --- | --- |
| What it is | The runner tells the one proxy of each run's password, tokens and hosts before its Job starts, and removes the run when the Job is gone | A proxy container in each run's Pod holds that run's token | As before |
| The token in a step | A placeholder | A placeholder, but the token is in the Pod, which a gVisor escape reaches | The token |
| Who may use a key | A run with its password | The Pod's own steps | Any Pod that reaches the proxy |
| How the runner reaches it | `kubectl exec` into the proxy's Pod, to a port on its loopback | Through the Job | Not at all |
| Cost | Registrations live in the proxy's memory, so a restart ends the active runs | A Secret or an exec for each run, and a proxy and certificate for each Pod | None |

## Decision

- **The runner registers each run with the proxy** before its Job starts. It registers a random password,
  and each credential with a random placeholder, its hosts and its value. The run's forge token and the
  token of each repository that the run reads go with their values. So does the second token for its agents,
  which can only read, if the control plane gave one. Without it, the agents keep the token that writes.

  A token that the run came without is the Secret's `GH_TOKEN`, and a key in `credentials` is one of the
  Secret's keys. The proxy mounts both and the runner names them, so the runner still never reads the
  Secret.
- **Only the runner registers.** The proxy takes registrations on `127.0.0.1:3129` in its own Pod,
  which the runner reaches with `kubectl exec deploy/tsune-egress -- tsune kubernetes register`.
  A step reaches only port 3128.
- **The Pod gets the password and placeholders with its request**, never in the Job's spec and
  never a value.
- **The runner removes the run once its Job is gone.** Each registration also has a lifetime,
  the Job's deadline. If the runner never removes the registration, the proxy ends it after that
  deadline.
- **A restart fails the active runs.** The proxy keeps its registrations and its certificate
  authority in memory. A second registration would not help, because the run's Pod trusts the old
  certificate. The runner finds the run gone when it removes it, and a run that failed says that the
  proxy restarted.

## Consequences

- No step on Kubernetes holds a forge token, and the proxy fills in a run's credentials only for
  that run. A step can still use them while its run lasts, as on every runner.
- The proxy's port for steps asks for a password, so a Pod the network policy lets in by mistake
  can use nothing.
- The runner's role needs `pods/exec` on the proxy's Pod, which it has for its Jobs already. That
  Pod mounts the Secret, which the role could read anyway.
- A run keeps the GitHub App token that it started with, and the runner refuses a run that could last longer
  than the token. The runner could refresh the token in the proxy during the run, and nobody built that.


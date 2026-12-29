# Runner security

A runner executes the steps of a run, and an agent in a step can be steered by text that an outsider
wrote. The kind of runner decides what stands between that step and the host, and what does not.
[Security](../SECURITY.md#what-a-step-holds) says which credentials a step can use.

## Runner tokens

A runner token takes runs, and each run carries its forge token. A stolen runner token can take the
runs that its runner would take, and read their credentials. A runner names its own
[labels](runners.md#target-hosts-with-labels) and
[isolation](sandbox.md#isolation-levels), and the control plane takes both on trust. What a
runner token claims on its first contact is the most that it can ever claim. So a
stolen token cannot take runs meant for runners with other labels or stronger isolation.

Give each runner its own token, and keep it on the machine that the runner runs on. Revoke it when
the machine goes.

## Labels and isolation

`runs_on` chooses runners, and it is not a boundary of its own. A pipeline's `runs_on` labels always
apply. A job or an automation can add labels, but never drop the pipeline's. So a
pipeline with `runs_on: [deploy]` runs only on runners whose token first claimed `deploy`. It keeps
deploy credentials off other runners as long as only those machines hold such a token. A pipeline's
`isolation:` is a floor that no job can lower.

Each kind of runner keeps a run from its host differently:

| Runner | Isolation | What stands between a step and the host | What it does not stop |
| --- | --- | --- | --- |
| Local with `sandbox.enabled: false` | `none` | Nothing. A step reads and writes anything the runner's OS user can | Concurrent runs read each other's files and environments. The network is open |
| Local with `step_users` and `sandbox.enabled: false` (Linux) | `none` | Each concurrent run runs its steps as an OS user of its own, without the runner's token, data or logins, and cannot reach the other runs. The runner kills that user's processes before and after each run | Every process's command line, and files a tool leaves in `/tmp` rather than `TMPDIR`. The network is open |
| Local, with the sandbox on by default | `process` | Seatbelt on macOS, bubblewrap on Linux, around each step. See [The local sandbox](#the-local-sandbox) | The gaps listed there. A kernel exploit |
| [One container](docker.md) | `none`, or `process` with its sandbox | The container, and each concurrent run runs its steps as a `tsune-step-N` user of its own, which cannot read `/data`, the runner's token, the control plane's environment or another run | Steps share one container while they run. The network is open |
| Docker | `container` | A hardened container for each run, on the host's kernel | A kernel exploit. The network is open, a cloud metadata address included, unless you set `docker.network` ([Network](runners.md#network)) |
| Docker with `runtime: runsc` | `gvisor` | The same container under gVisor | The network is open, a cloud metadata address included, unless you set `docker.network` |
| Kubernetes | `gvisor` | A gVisor Job for each run, behind an egress proxy | Data that leaves through an allowed host or the cluster's DNS |

For repositories that you do not trust, use the Docker runner with `runtime: runsc` or the
Kubernetes runner. Set the pipeline's `isolation:` so that its jobs never run on less.

## The egress proxy

The egress proxy is not a firewall by itself. For a local runner it listens on `127.0.0.1`, and
for a Docker runner on the Docker network's gateway. It serves only a run that has its password.
On a Docker runner it refuses internal addresses, a cloud metadata address included. With
`docker.allowed_hosts`, it also refuses every host that the list does not name. A container on a
network that is not internal can go around it ([Network](runners.md#network)).

For a local runner with the sandbox on, it refuses each address that is not public, unless
[`sandbox.reach`](sandbox.md#let-steps-reach-a-private-address) names the host and port. That setting
never opens the address in `control_plane`, but the proxy does not check the hosts in `credentials`.
It is the only way out of a step, apart from the services of macOS that [the gaps](#the-local-sandbox) name. If the
runner itself uses a proxy, that proxy looks up the names, and the runner
[checks less](sandbox.md#limits). Without the sandbox, the proxy refuses no address.

## Local runners

Run a runner that you start on its own as a dedicated OS account. If a runner without the sandbox shares an OS
user with the control plane, an agent can read and change its database. It can also read
[the token for the commands](../SECURITY.md#the-token-for-the-commands). On your own machine, you can choose to run
`tsune start` as yourself, with the sandbox and [its gaps](#the-local-sandbox). The [VM setup](vm-deployment.md) runs the
runner as `tsune-runner`, apart from the control plane's `tsune`, and installs what the sandbox needs.

## The control plane and the steps on one machine

With SQLite, `tsune start` runs the control plane and [a runner](runners.md#the-runner-of-tsune-start) in one
process, as one OS user. The process that starts the steps then holds the secrets of the control plane in its
memory. These protections are always on:

- The token of this runner is new at each start, and stays in memory. It works only for the runner protocol.
- The runner reaches the control plane at a port of its own on `127.0.0.1`. That port answers only the runner
  protocol, and refuses a call from a web page.
- A step inherits no open file and no token of the process. It gets only the variables that `env` in
  `runner.yaml` names, and placeholders.

What else a step can reach depends on the sandbox:

| | With the sandbox, which is the default | With `sandbox.enabled: false` |
| --- | --- | --- |
| The files of the control plane: `state/`, the settings, the database, the keys of the GitHub App and TLS | Closed to each step, wherever `config.yaml` puts them | A step can read and change them |
| The addresses of the control plane | Closed to each step, and `sandbox.reach` cannot open them. [Limits](sandbox.md#limits) has the gaps | A step can connect, and it can take a token from the files |
| The memory of the process | A step cannot read it | A step runs as the same OS user, so it can read the memory where the operating system lets it |
| The login of the GitHub CLI and your other logins | Closed, but see the gaps of [the local sandbox](#the-local-sandbox) | A step can use them itself, also after a no to Tsune |

So without the sandbox, treat each step as a program that you run yourself. To keep the steps away from the
control plane, do one of these things:

- Remove `sandbox.enabled: false` from `runner.yaml`.
- Use a [Docker runner](runners.md#add-a-docker-runner) in `runner.yaml`.
- Start the control plane with `--no-runner`, and run the runner as another OS user.

Do not run `tsune start` as root without `--no-runner`, unless you set `step_users`. Its steps then run as root
too.

On macOS, a step in the sandbox can also read the environment that `gh` or the command in
`private_key_command` starts with, while that program runs. The first holds the GitHub token of Tsune. The second holds each variable of the
control plane.

One process also means that one crash ends both parts. The next start
[takes up the lost runs](runners.md#the-data-directory).

## Warm workspaces

A project's setup runs at its default branch, without secrets. A runner that keeps warm workspaces
runs a repository's [`.tsune/setup.yaml`](warm-workspaces.md). It keeps what the setup leaves
for the project's later runs.

- The control plane reads the setup only at the tip of the default branch. So neither a pull
  request nor a job's branch can change the setup that a run starts from.
- The setup runs with no forge token, and with nothing of `runner.yaml`'s `env` and
  `credentials`.
- Each run starts from its own copy, and two projects never share a warm workspace.
- Whoever can push to the default branch chooses what the setup runs, as they choose the code that
  each run builds.
- A dependency that the setup installs is in every later run of the project until the key changes,
  so protect the default branch.

## The local sandbox

A local runner runs every step under a Seatbelt profile on macOS, and under bubblewrap on Linux.
`sandbox.enabled: false` in `runner.yaml` turns this off. The [VM setup](vm-deployment.md) installs
bubblewrap, and the agents where no step can change them. See [Sandboxing local runs](sandbox.md) for what a step can read and write.

With the sandbox on, a step cannot do these things, apart from the gaps below and the
[limits of the sandbox](sandbox.md#limits):

- read or write a [protected path](sandbox.md#protected-paths), such as `~/.tsune`, `state/`, other runs or
  the runner's token, also when you allow a folder around it
- read your home directory, apart from the home directories on its `PATH` and the paths that you allow
- use the SSH agent of the runner, unless `sandbox.write` has [a folder around its socket](sandbox.md#limits) on Linux
- reach container engines
- write or make a [file of the factory](factory.md), such as one in `agents/` or `skills/`, beside the settings file, or
  write the `tsune` program
- replace a folder of `sandbox.write` with [another one](sandbox.md#the-paths-in-sandboxwrite), or open a folder
  with a link there
- give the runner a program or a certificate, because the runner takes none from `sandbox.write`
- on macOS, reach another Unix socket outside its run and its `sandbox.write` paths
- open a connection of its own to another machine without the runner's proxy
- connect to the port of the control plane on this machine, or take that port
- on Linux, reach a service on this machine that `sandbox.reach` does not name, or an abstract Unix socket

The sandbox has these gaps:

- **Data that leaves.** A step can send whatever it can read to any public host. The proxy refuses only
  private addresses.
- **Network on macOS.** A step reaches a service that starts on this machine after the step, except on 7331
  and the ports of the control plane. It can also reach a service that the list of macOS leaves out. Other machines
  can reach a server that a step starts on all addresses. While the control plane is off, a step can take its port, if
  that is 49152 or higher. [Limits](sandbox.md#limits) gives each gap with its remedy.
- **Certificates on macOS.** The services of macOS that check certificates run outside of the sandbox and can load a
  certificate from another machine.
- **Processes and metadata on macOS.** A step can list the host's processes with tools such as
  `pgrep` and `lsof`. It can also read the metadata of any path, such as its size and dates, even
  where it cannot read the contents. On Linux, a step sees only its own processes, and a path
  outside the sandbox is missing.
- **Environments on macOS.** A step can read the environment that most programs of the same user
  started with, and no Seatbelt rule stops it. `tsune start` and `tsune runner` hide their own:
  they take it through a pipe and start over without it. The shell, the service manager or another
  program that started them with a secret in its environment can still show it. On macOS, name a
  file with `file:` in `credentials` instead of exporting the key. Run the control plane as another
  user, with `--no-runner`.
- **Sockets on Linux.** A step can reach a Unix socket at any path that it can see, the paths in
  `sandbox.read` included. A program behind such a socket can connect to other machines for the step.
- **Sockets in `sandbox.write`.** A step can use each socket below a path in `sandbox.write`, apart from the SSH
  agent and the container engines. Do not name `/tmp` there.
- **Your own programs in `sandbox.write`.** A step can change each file there, also a program or a settings file
  that you use yourself. Do not name a folder of your `PATH` or a folder with settings, such as `~/.config`.
  `tsune start --no-runner` does not know the `runner.yaml` of a runner beside it, so this also holds for its `PATH`.
- **Denied paths on Linux.** The sandbox hides a denied path only if it exists when the step
  starts. A folder that was there from the start also hides each file that appears in it later.
- **Other names of a protected path.** The sandbox closes a protected path by its name. A hard link that
  already exists elsewhere stays open. [Limits](sandbox.md#limits) gives this gap, and those on Linux with
  their remedies.
- **Files of the control plane in other places.** The runner of `tsune start` protects them. A runner that
  starts on its own protects only the folder that `server.factory` names in the `config.yaml` beside its settings.
  If that `config.yaml` does not load, the runner still protects a folder with the name `factory`, but no other one.
  For such a runner, name a database, a key of a GitHub App or a TLS key outside `state/` in
  [`sandbox.deny`](sandbox.md#close-a-path-to-every-step). Keep the factory folder of another `config.yaml` out of
  `sandbox.write`.
- **A script for the key of the GitHub App.** The runner of `tsune start` keeps steps from a change to a script in
  `private_key_command` only if the command names it with an absolute path. With another name, or with a runner that
  starts on its own, keep the script out of `sandbox.write`.
- **Keychain on macOS.** The sandbox does not close off the keychain. The profile allows the macOS
  security services that TLS needs, and a step's keychain queries reach them. Do not rely on the
  sandbox to hide keychain items from a step.
- **Root.** A runner that runs as root gives its steps root's access to every file that they can
  see, unless it sets `step_users`. An example is `/etc/shadow` on Linux. Run the runner as its own
  unprivileged user.
- **Logins in the sandbox.** With `login: true` and the sandbox, a step can read and use the logins
  that the runner copied into its private home. It can also send them to any public host.
  The runner copies only the Codex and Pi login files and the paths that you list in `login.copy`.
  It never copies anything back, so a step cannot change your real home. A Codex or Pi login that
  refreshes inside a run can still invalidate your own copy
  ([Login mode](credentials.md#login-mode)).
- **Logins without the sandbox.** `login: true` without the sandbox gives a step your real home.
  The sandbox is what keeps a login run away from the rest of your home.

The sandbox protects against accidents, and against an agent that reads local secrets. It does not
protect against a kernel exploit.

## The runner in a container

In a Docker or Kubernetes run, `tsune inside` runs the steps in the container, and the steps run
as the same user. So these protections keep the run's result from the steps:

- **A signed result.** The connector makes a new key for each run. The runner in the container
  takes the key and removes it before any step starts. It signs `result.json` with the key. The
  connector refuses a result that the key did not sign.
- **A hidden runner.** The runner is the container's first process, and it is not dumpable. A
  step cannot trace it, kill it, or read its memory, descriptors or environment through `/proc`.
- **The merge step.** Before a `tsune merge` step, the runner ends every other process in the
  container. Then it runs its own `tsune` with no shell. The step's `PATH` leaves out `bin/` and
  `scripts/`. So no program that an earlier step wrote or left running gets the hand-off pipe.

These protections have gaps:

- **Control files.** A step can still change the files that later steps read, such as
  `agents/`, `prompts/`, `scripts/`, `skills/`, `repository/`, `review.json` and `usage.json`. The local
  sandbox keeps the five folders read-only, and a container does not. So an earlier step can change what a later
  step does, or report less usage. The control plane checks each pull request again before it
  merges it.
- **A late write.** A process that a step left running can change `result.json` after the runner
  writes it. The connector then refuses the result, and the run fails.

## Kubernetes runners

Each run is a gVisor Job with no service account token. An init container proves that the network
is locked down before any step runs, and before the keys in `env` enter the Pod. The run's forge
tokens and the keys in `credentials` never enter the Pod. The egress proxy holds them, and a step
gets placeholders.

- **Registration.** Before the Job starts, the runner registers the run with the proxy through
  `kubectl exec`. It registers a random password, and each token and key with a placeholder of its
  own and its hosts.
- **Filling in.** The proxy fills in the values only for a request with that run's password. It
  forgets the run once its Job is gone.
- **Ports.** Steps reach the proxy's port for runs, never the port that it takes registrations on.
- **Restarts.** A proxy that restarts forgets its runs and its certificate, so the active runs
  fail.
- **Hosts.** The egress proxy blocks every host that is not on its list. It does not stop data that
  leaves through an allowed service, such as a push to another repository on `github.com`. It also
  does not stop data in the names that a step looks up in the cluster's DNS.

See [Kubernetes runner](runners.md#add-a-kubernetes-runner).

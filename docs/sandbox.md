# Sandbox and isolation

**Isolation** is how strongly a runner keeps a run from the machine that it runs on and from other
runs. A local runner has two ways to keep them apart:

- **The sandbox**, which is on by default: the runner runs every step under a Seatbelt profile on macOS, or
  under bubblewrap on Linux. A sandboxed step can write only its own run and the paths that you allow.
- **Step users**: on Linux, a runner that runs as root runs each run's steps as an OS user of its
  own. A step cannot read another run's workspace or environment, or signal its processes.

A Docker or Kubernetes [runner](runners.md) gives a stronger level with containers. A pipeline
names the least level that its jobs may run under, and the control plane holds a job until a runner
gives that level. [Runner security](runner-security.md) says what each level does not stop.

## Prepare a Linux host for the sandbox

On Linux the sandbox uses bubblewrap, the `bwrap` that the runner finds on its `PATH` when it
starts. bwrap needs unprivileged user namespaces and network namespaces, and it mounts a fresh `/proc` for
each step.

1. Install the `bubblewrap` package, for example with `apt-get install bubblewrap`.
2. On Debian, if `kernel.unprivileged_userns_clone` is `0`, set it to `1`.
3. On Ubuntu 23.10 and later, add an AppArmor profile for bwrap in `/etc/apparmor.d/bwrap`:

   ```text
   abi <abi/4.0>,
   include <tunables/global>

   profile bwrap /usr/bin/bwrap flags=(unconfined) {
     userns,
     include if exists <local/bwrap>
   }
   ```

   These versions set `kernel.apparmor_restrict_unprivileged_userns` to `1`. It allows user
   namespaces only to a program whose AppArmor profile permits them, and Ubuntu 24.04 ships no
   such profile for bwrap.
4. On Ubuntu, load the profile with `apparmor_parser -r /etc/apparmor.d/bwrap`.
5. If `sysctl user.max_net_namespaces` shows a low number such as `0`, set a higher one. Each step and each
   Git command of the runner uses one network namespace while it runs.
6. If you use [step users](#run-steps-as-another-user), install `tsune` in a folder that each of them can open,
   such as `/usr/local/bin`. Each sandboxed step starts through `tsune`.
7. If you run the runner under a systemd unit of your own, leave out `ProtectKernelTunables`,
   `ProtectKernelLogs` and `ProtectHostname`. `deploy/systemd/tsune-runner.service` leaves all
   three out.

bwrap cannot mount `/proc` when parts of the runner's own `/proc` are covered. An unprivileged
container covers them, and so does each of the three systemd settings.

## Run steps in the sandbox

A local runner uses the sandbox without any setting. If the machine cannot run it, the runner does not start.

1. On Linux, [prepare the host](#prepare-a-linux-host-for-the-sandbox).
2. If steps need more than the sandbox opens, add a `sandbox:` block to `runner.yaml`:

   ```yaml
   control_plane: http://10.0.0.5:7331
   token_file: state/runner.token
   data_directory: state/runner
   slots: 2
   credentials:
     - name: ANTHROPIC_API_KEY
       hosts: [api.anthropic.com]

   sandbox:
     read: []    # extra paths steps may read
     write: []   # extra paths steps may read and write
     reach: []   # private addresses and services of this machine that steps may reach
     deny: []    # extra paths that no step may read or write
   ```

3. If the runner runs Claude Code, put `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` in
   `credentials`. A step with a private `HOME` does not find your keychain login.
4. On macOS, open an ordinary terminal for the runner, not one inside another sandbox. Seatbelt
   profiles do not nest.
5. Run `tsune runner check`. If the check fails, read
   [The startup check](#the-startup-check).
6. Run `tsune start`, or `tsune runner start` for a runner on its own. The Runners page shows the runner as
   `local (seatbelt)` on macOS and as `local (bubblewrap)` on Linux.

## Run steps without the sandbox

Steps that use Docker, OrbStack, Colima or Podman need this, such as `docker compose` or Testcontainers. No
setting of the sandbox opens the socket of a container engine.

**Warning:** Without the sandbox, a step can read and write everything that the runner's OS user can, such as
your SSH keys and your logins. The runner warns about this when it starts.

1. Set this in `runner.yaml`:

   ```yaml
   sandbox:
     enabled: false
   ```

2. Restart the runner.

## Turn the sandbox on for a runner that ran without it

The first contact of a runner sets the strongest isolation that its token can claim. So the control plane
refuses a runner that ran without the sandbox and comes back with it. This is not so for the runner of
`tsune start`: remove `enabled: false` and start Tsune again.

1. Stop the runner.
2. Wait 90 seconds, until the Runners page shows the runner as not responding. Then remove it there as an
   admin. Its token stays the same.
3. Remove `enabled: false` from `runner.yaml`, if it is there.
4. Start the runner.

## Let steps read or write a path

**Warning:** Name the narrowest folder that a step needs. `sandbox.read: [~]` also opens the logins of
agents, such as `~/.codex/auth.json`, and your SSH keys. `sandbox.write: [/tmp]` lets a step use the sockets
that other programs keep there. Do not name a folder of your own `PATH`, such as `~/.local/bin`. A step can put
a program there, and you start it later with your own rights.

1. Add the path to `sandbox.read` if steps only read it, or to `sandbox.write` if they also write
   it.
2. If the path is a file, or if the folder around it does not exist, create it. For a missing path, the runner
   makes a folder when it starts.
3. Restart the runner.

- **A settings file in your home**, such as `~/.npmrc`: a tool looks for it in its `HOME`, which is private in a
  step. With `login: true`, name the file in [`login.copy`](credentials.md#copy-more-login-files) and not in
  `sandbox.read`. A step can then read each token in the file.
- **SSH keys and the `gh` login**: do not open them. `git` over SSH cannot leave the sandbox. For the repository
  of the job, `git` in a step uses HTTPS and the token of the run, so you must do nothing. Another private
  repository, such as a submodule or a Go module, needs a token of its own.

[Sandbox settings](#sandbox-settings) says how the runner reads a path. Neither setting opens a
[protected path](#protected-paths).

## Close a path to every step

The runner protects its own files by itself. The runner of `tsune start` also protects the files that
`config.yaml` names. For a runner that you start on its own, those files need an entry:

- the database, when `server.database` names a file outside the `state/` folder beside `runner.yaml`
- the private key of the GitHub App and the key of `server.tls_key`, when the control plane is on the
  same machine

1. Add the path to `sandbox.deny`. If you can, name the folder and not one file:

   ```yaml
   sandbox:
     read: [~/projects]
     deny: [~/projects/secrets]
   ```

2. Restart the runner.

## Let steps reach a private address

With the sandbox on, the runner's proxy refuses each address that is not public, such as `localhost`
or a machine on your network. The proxy is also the only way out of a step, apart from
[the services of macOS](#the-ports-of-this-machine-on-macos). A refused step gets a
message like this one, and the runner's log has it too:

```text
a step cannot reach "forge.home:3000", because its address is not public. The setting sandbox.reach can open this host and port
```

A tool that does not use the proxy cannot connect:

- **On macOS**, some tools say `Operation not permitted`. If the step fails, its log says that the way out is
  only through the proxy.
- **On Linux**, a tool says `Network is unreachable` for another machine and `Connection refused` for this one.

1. Add the host and the port to `sandbox.reach`:

   ```yaml
   sandbox:
     reach: [forge.home:3000, localhost:11434]
   ```

2. Restart the runner.

The forge of a job and the hosts in `credentials` need no entry. A service on this machine, such as a database
on `localhost`, needs one. On Linux, its port must be 1024 or higher.
[What the proxy opens](#what-the-proxy-opens) gives the rules.

## Read what the sandbox denied on macOS

When a step fails or times out on macOS, the runner appends what the sandbox denied to that step's
output:

```text
tsune: sandbox denied 2 operations during this step:
  file-read-data /Users/me/.npmrc (node)
  file-write-create /Users/me/.cache/tool/index (tool)
Allow paths with sandbox.read / sandbox.write in runner.yaml.
```

File denials come first, because `sandbox.read` and `sandbox.write` can allow them. Every
sandboxed process is also denied a few harmless system lookups, which come after the file denials.
The block names at most 17 denials and counts the rest.

The last lines say so when no setting opens a denied path. They also say when the step tried to get out
without the proxy.

1. Read the file denials in the block.
2. [Allow each path](#let-steps-read-or-write-a-path) that the step needs.
3. If the block gives a `log stream` command in place of the denials, run that command.
4. Run the job again.

To watch every sandboxed step on the runner, run:

```sh
log stream --style compact --predicate 'senderImagePath ENDSWITH "/Sandbox" AND eventMessage CONTAINS "tsune-"'
```

macOS reports Seatbelt denials only to a live log stream, not to `log show`. If the runner cannot
read the stream, the block gives the exact `log stream` command for the step instead.

On Linux there is no such block. The step's own error names the path that was missing or read-only.

## Share caches between runs

Each run has a private `HOME`, so every run downloads its Go modules and npm packages again. A
cache in `sandbox.write` stops that, but every run shares it. A step in one run can then change
what a step in a later run builds with. Share a cache only between runs that you trust equally. A
[warm workspace](warm-workspaces.md) gives each run its own copy of a project's dependencies
instead, so no run can change what a later run builds with.

1. Add each cache directory to `sandbox.write`, and name the tools' variables in `env`:

   ```yaml
   env: [GOMODCACHE, npm_config_cache, XDG_CACHE_HOME]

   sandbox:
     write: [~/go/pkg/mod, ~/.npm, ~/.cache]
   ```

2. For a path in `sandbox.write`, the runner makes only the last folder. If the folder around it does not exist,
   such as `~/go/pkg`, create it.
3. Point the tools at the caches in the runner's environment:

   ```sh
   export GOMODCACHE=~/go/pkg/mod npm_config_cache=~/.npm XDG_CACHE_HOME=~/.cache
   ```

4. Start the runner.

A path in `sandbox.read` exposes a cache without that risk, but most tools fail when they cannot
write their cache.

## Run steps as another user

This works only on Linux, with a runner that runs as root.

**Warning:** Name only users that nothing else on the machine uses. The runner kills every process that
a step user runs.

1. Create one OS user without privileges for each slot.
2. In `runner.yaml`, set `data_directory` to a directory that each user can pass through, such as
   `/var/lib/tsune-runner`. The default is in `~/.tsune`, which only its owner can pass through. If a
   user cannot reach the directory, the runner refuses to start.
3. Make `token_file` readable only by the runner's user.
4. Name the users in `runner.yaml`, one for each slot:

   ```yaml
   slots: 2
   data_directory: /var/lib/tsune-runner
   step_users: [tsune-step-1, tsune-step-2]
   ```

5. Start the runner as root. The runner looks the users up when it starts.

[One container](docker.md) runs a local runner this way, with a step user for each slot.

## Require an isolation level

1. Set `isolation:` in the pipeline to the least level that its jobs may run under:

   ```yaml
   # pipelines/untrusted.yaml
   description: Work on issues that anyone can open.
   extends: default
   isolation: gvisor
   ```

2. Connect a runner that gives the level, such as a
   [Docker runner with `runtime: runsc`](runners.md#run-docker-steps-under-gvisor) for `gvisor`.

## Reference

### Isolation levels

A runner's level follows from its `runner.yaml`. No key sets it by hand. The levels are ordered,
weakest first:

| Level | Runner | What stands between a run and the host |
| --- | --- | --- |
| `none` | Local with `sandbox.enabled: false` | Nothing: steps run as processes of the runner's user |
| `process` | Local, with the sandbox on by default | The Seatbelt profile on macOS, or bubblewrap's namespaces on Linux, around each step |
| `container` | Docker with the default runtime, or any `runtime` but `runsc` | A hardened container on the host's kernel |
| `gvisor` | Docker with `runtime: runsc`, and every Kubernetes runner | A container under gVisor, whose own kernel handles the run's system calls |
| `microvm` | None of Tsune's own. A [runner of your own](runner-protocol.md) may report it | A virtual machine for each run |

`step_users` does not change a runner's level. A local runner with step users and no sandbox is
`none`.

### Sandbox settings

| Key | Meaning |
| --- | --- |
| `sandbox.enabled` | Run every step in the sandbox. Default `true` for a local runner |
| `sandbox.read` | More paths that steps can read |
| `sandbox.write` | More paths that steps can read and write |
| `sandbox.reach` | The private addresses that the runner's proxy opens, each as `host:port`. An entry for `localhost` also opens that port directly |
| `sandbox.deny` | More paths that no step can read or write, whatever the other settings say |
| `step_users` | One OS user for each slot. Linux only, and the runner must run as root |

The runner reads each path in `sandbox.read`, `sandbox.write` and `sandbox.deny` by these rules:

- A path can start with `~`.
- A relative path is read from the directory of `runner.yaml`.
- A path in `read` or `deny` does not have to exist when the runner starts. On Linux, a step sees a path in
  `read` only if it exists when the step starts.
- The runner resolves the symlinks in `read` and `write` once, when it starts, so on macOS `/tmp` becomes
  `/private/tmp`. A path in `deny` keeps its links, because a step could change one.
- If a path in `read` or `write` goes through a link, use its real path in a step. On macOS, the path with the link
  works too. On Linux, it works only if the step can also read the folder of the link.

### The paths in `sandbox.write`

A step can change what is in a folder of `sandbox.write`, but the folder itself stays the one that you named:

- A step cannot remove, move or replace a path that `sandbox.write` names. A tool that does so fails, such as an
  editor that replaces a file. Name the folder around that file.
- If a path does not exist, the runner makes an empty folder there when it starts, and says so. A file must exist
  before the start. If the folder around the path does not exist either, the runner makes nothing. It prints a
  warning, and the path stays closed. `tsune runner check` only says what the start would make.
- With `step_users`, make the folder yourself, and let the step users write there.
- A path in `sandbox.read` or `sandbox.write` must not go through a link that is in a folder of `sandbox.write`. A
  step can change that link, so the runner does not start. The message says where the link leads now. If that
  is the right place, name it in `runner.yaml`. A link in another place works.
- If you remove such a folder yourself, restart the runner.
- If you take a folder out of `sandbox.write`, the links that steps made there stay. Look at them before you name a
  path in that folder again.

Tsune itself does not trust what a step can change. It starts no program from a folder of `sandbox.write`, such as
`git`, `gh` or `ps`, also when that folder is on its `PATH`. It takes no certificates from a file there, which
`SSL_CERT_FILE`, `SSL_CERT_DIR` or `NODE_EXTRA_CA_CERTS` can name.

The runner starts, and one warning names these
folders and files. Another warning names each program that Tsune finds only there. Steps keep the whole `PATH`.
If `gh` or the program in `private_key_command` is on another folder of `PATH`, but leads to a folder of
`sandbox.write`, Tsune does not start.

### What a sandboxed step can read

- the system. On macOS, that is `/bin`, `/sbin`, `/usr`, `/System`, `/Library`, `/opt`,
  `/private/etc`, `/private/var/db` and `/dev`. On Linux, it is `/usr`, `/bin`, `/sbin`, the `/lib`
  directories, `/etc` and `/opt`.
- the file that `/etc/resolv.conf` links to. A step still has no DNS, because
  [the proxy looks up names](#what-a-sandboxed-step-can-reach)
- every directory on its `PATH`, and the install directory of each program linked from one. The
  exception is a directory that contains your home directory, the run or a
  [protected path](#protected-paths), or that is in a protected path. A link in a folder of `sandbox.write` opens
  no other folder. If a program there is a link, name its install directory in `sandbox.read`.
- the `tsune` binary, and on macOS the active Xcode or Command Line Tools directory
- the paths in `sandbox.read`

### What a sandboxed step can read and write

- its own run: the workspace, the control directory, the private `HOME` and a private `TMPDIR`
- the paths in `sandbox.write`

The step cannot change `bin/`, `agents/`, `prompts/`, `scripts/`, `skills/`, `repository/` and
`certificates/` in the control directory. A step that could change them could stand in for `tsune merge`, or tell a
later agent what to do.

### What a sandboxed step cannot read

- your home directory, other than its directories on `PATH` and the paths in `sandbox.read` and
  `sandbox.write`
- other runs, and the rest of the runner's `data_directory`
- the [protected paths](#protected-paths), such as the runner's token file
- the sockets and state of Docker Desktop, OrbStack, Colima, Lima, Rancher Desktop and Podman, and
  on Linux of Docker, containerd and Podman under `/run`. This holds even when `sandbox.read` or
  `sandbox.write` covers them. A step that reached one could start a container outside the
  sandbox.

On macOS, the sandbox does not hide the items in your keychain, such as a login of `gh`. A step can also read the
environment of most other programs of the same user, and the metadata of any path.
[Runner security](runner-security.md#the-local-sandbox) has these gaps.

### Protected paths

A **protected path** is a file or a folder that no sandboxed step can read or write, whatever
`sandbox.read` says. The list of the [push guard](push-guard.md) is another one. The runner protects:

- its settings file, and `config.yaml` and `state/` beside it, also when they do not exist yet
- `token_file`, and each `file` in `credentials`
- `data_directory`, except the folder of the step's own run
- the folder `~/.tsune`, and what a link directly in it leads to. A step can still read what a link leads to
  if its name is `factory` or that of a [factory file or folder](factory.md), such as `skills`
- each path in `sandbox.deny`

The runner looks for these links when it starts. If you add one, restart the runner.

| Setting | What the runner does |
| --- | --- |
| `sandbox.write` has a folder around a protected path, or a path in one | It does not start. Name another folder |
| `login.copy` has a folder around a protected path, or a path in one | It does not start, because a step can read the copy. Name another path |
| `login.copy` has a path in a folder of `sandbox.write`, or a folder around one | It does not start, because a step can change the path while the runner copies it. Remove one of the two |
| `login` is on, and `sandbox.write` has `~/.codex`, `~/.pi` or `~/.pi/agent`, or a login file in one | It does not start, for the same reason. Name a folder beside the login file |
| `sandbox.read` has a protected path, or a path in one | It starts and prints a warning. The path stays closed |
| `sandbox.read` has a folder around a protected path | It starts. A step can read the rest of the folder |

If an entry of `sandbox.deny` does not exist, the runner prints a warning, because the name can be wrong. It
closes the path if it appears later.

Do not install a program in a protected folder such as `~/.tsune`, because a step cannot run it from there.
If `tsune` itself is in such a folder, no step can run it. On Linux, each sandboxed step starts through `tsune`,
so the runner does not start. On macOS, the runner prints a warning. Install `tsune` in another folder.

The socket in the runner's `SSH_AUTH_SOCK` is closed too, but it does not stop the runner. For example,
`sandbox.write: [/tmp/my-cache]` and an SSH agent in `/tmp` work together. A step cannot use the socket, also
when `sandbox.write` has a folder around it. [Limits](#limits) has the exceptions on Linux. If `env` has
`SSH_AUTH_SOCK`, a step gets the variable, but it still cannot use the socket.

### Paths that a step can read but not write

Some files decide what Tsune does. The runner does not start when `sandbox.write` names one of these paths, a
folder around it, or a path in it:

- each [file and folder of the factory](factory.md), such as `agents/` and `prices.yaml`, beside the settings file and
  in `~/.tsune`. This is so also when it does not exist yet
- `factory/` in the same two places, because our guide for a [home repository](home-repository.md) uses this name
- the folder that `server.factory` names in the `config.yaml` beside the settings file. If that `config.yaml` does
  not load, only a folder with the name `factory` is closed, and one with another name stays open
- the `tsune` program that runs

A step can read them. The exception is a path in a protected folder, such as `~/.tsune`.

If the runner does not start after an update, look at the two paths in the message. Then name a narrower
folder in `sandbox.write`, such as `~/work/cache` in place of `~/work`. You can also move `tsune` out of
the folder.

### What a sandboxed step can reach

- **Other machines**: only through the runner's proxy, which
  [refuses private addresses](#what-the-proxy-opens). The services of macOS can make
  [a connection of their own](#the-ports-of-this-machine-on-macos).
- **This machine on macOS**: the [free ports](#the-ports-of-this-machine-on-macos).
- **This machine on Linux**: only the ports that `sandbox.reach` names. A step has
  [a network of its own](#the-network-of-a-step-on-linux).
- **Names**: a step itself finds only names in `/etc/hosts`, such as `localhost`. On some versions of macOS, it
  also finds the name of its own machine. Nobody tried a line that a person adds to `/etc/hosts`. The proxy looks
  up every other name.
- **Unix sockets on macOS**: no socket outside its run and its `sandbox.write` paths. A local tmux server or
  gpg agent stays out of reach only while no path in `sandbox.write` has its socket. Do not name `/tmp` there.
- **Unix sockets on Linux**: a socket at any path that the step can see, the paths in
  `sandbox.read` included. Keep the socket of a gpg agent or a tmux server out of them.
- **The SSH agent**: never the socket in the runner's `SSH_AUTH_SOCK`, in any path. The runner does not
  know the socket of another agent.
- **Abstract Unix sockets on Linux**: none of the host's. Such a socket has no path and belongs to a network,
  and a step has its own.

### The ports of this machine on macOS

A test can start a server on `127.0.0.1` and call it. A step connects to this machine only over IPv4, because
macOS does not tell `::1` apart from the address of another machine in each case. So a step does not reach
its own server on `::1`.

| Port | Connect | Listen |
| --- | --- | --- |
| The port in `control_plane`, also when the control plane is on another machine | Closed | Closed |
| 7331, the default port of a control plane | Closed | Closed |
| A port that another program uses when the step starts, over TCP or UDP | Closed, unless `sandbox.reach` names it with a loopback host | Closed |
| The port of the runner's proxy | Open | Closed |
| Each other port | Open over IPv4 | Open |

- **What is certain.** A step opens no connection of its own to another machine without the proxy. It neither
  connects to 7331 or the port in `control_plane`, nor listens there. The tests try this with plain sockets.
  With Apple's own network library, they try another machine and a server on a closed port.
- **What the services of macOS do.** macOS checks certificates in services outside of the sandbox. Such a
  service can load a certificate from an address that a certificate names. So the rule above is only about the
  connections of the step itself. Nobody tried more than that.
- **What is a second line.** The ports of other programs come from a list that macOS gives, and that list can
  lack a port. Do not rely on it to protect a service. Give the service a password.
- **When the runner looks.** It looks twice before each step, and closes each port that one of the looks shows.
  If a look fails, it tries once more. If that fails too, or if the list is too long to be whole, the step
  fails and says why.
- **TCP and UDP.** A program that uses a UDP port leaves the TCP port with the same number open. The ports of a
  control plane are closed for both.
- **A loopback host.** That is `localhost`, a name below it, or an address such as `127.0.0.1` or `::1`. The
  entry opens the port to connect, not to listen, and only over IPv4. An entry with another host opens the
  address only through the proxy.
- **An entry for a closed port.** The runner does not start when an entry names a loopback host with 7331 or
  the port in `control_plane`. Give the service another port.
- **With `tsune start`.** The ports of its control plane are closed in the same way as the port in `control_plane`.

### The network of a step on Linux

Each step has an empty network of its own, with only loopback addresses. So `localhost` in a step is not
`localhost` of this machine. A test can start a server on `127.0.0.1` or `::1` and call it, and nothing outside
of the step reaches that server.

| Port of `localhost` in a step | Connect | Listen |
| --- | --- | --- |
| The port of the runner's proxy | Goes to the proxy | Closed |
| A port that `sandbox.reach` names with a loopback host | Goes to the same port of this machine | Closed |
| Each other port from 1024 | Reaches only the step itself | Open |
| Each other port below 1024 | Reaches nothing | Closed |

- **How a connection gets out.** `tsune` starts inside the sandbox, opens these ports, passes them to the
  runner, and then becomes the command of the step. The command starts only after the runner has the ports.
  If that fails, the step fails.
- **A loopback host.** That is `localhost`, a name below it, or an address such as `127.0.0.1` or `::1`. The
  entry opens the port at each loopback address of this machine. An entry with another host opens the address
  only through the proxy.
- **Many connections.** One command has at most 256 open connections to the proxy and to the services in
  `sandbox.reach` together. The next one waits until another one closes.
- **An entry that the runner refuses.** The runner does not start when an entry names a loopback host with
  a port below 1024 or with 7331. A port of the control plane also stops it. Give the service another port.

### What the proxy opens

The runner sets the variables that send tools to its proxy
([What a local step gets](runners.md#what-a-local-step-gets)). With the sandbox on, the proxy
looks up each host. It connects only to an address that it checked:

| Destination | What the proxy does |
| --- | --- |
| A host with only public addresses | Opens it |
| A host with an address that is not public | Refuses it, unless `sandbox.reach` names this host and port |
| The forge of the run, and the hosts in `credentials` | Opens them at their own port, without a check of the address |
| The address in `control_plane` | Refuses it when it is private or on this machine, whatever `sandbox.reach` says |

- **One name.** An entry opens the name or the address that it gives, and no other name for the same
  machine. `localhost:11434` does not open `127.0.0.1:11434`.
- **`localhost`.** Most tools go to `localhost` without the proxy. An entry such as `localhost:11434` opens the
  port for them too. On macOS, that is only over IPv4.
- **The control plane.** The runner does not start when an entry shows the address in `control_plane`.
  For a name, the proxy compares the addresses at each connection. It takes all addresses of this
  machine as one.
- **Credentials.** The proxy does not check a host in `credentials`. Never name the control plane there.
- **The log.** The runner logs at most 20 different refusals for each run, and does not repeat one.

Some tools do not show why the proxy refused an HTTPS host, such as `curl`, `git` and `fetch` of Node.
Then read the runner's log.

## How it works

### The sandbox around a step

On macOS the runner runs each step under a Seatbelt profile through `/usr/bin/sandbox-exec`. On
Linux it runs the step under bwrap. The sandbox wraps the whole step: its `sh -c` process and every
process that the step starts. The runner saves and restores a checkpoint with git on the workspace,
and that git runs inside the same sandbox.

### How a step sees the sandbox on Linux

A step under bubblewrap starts on an empty root that holds only what it can read or write:

- A path that it cannot read is missing, so a tool reports `No such file or directory`.
- A path that it can only read is on a `Read-only file system`.
- A denied file or directory inside a path that it can read looks empty.
- A path is denied only if it exists when the step starts.

The step has its own process namespace. It sees only its own processes. When the runner stops it,
every process in the namespace stops too, including one that detached.

It also has [a network of its own](#the-network-of-a-step-on-linux).

### Logins in the sandbox

The sandbox is the same with and without `login: true`. With `login: true` and the sandbox, the
step keeps its private `HOME`. Before the first step, the runner copies files from your home into
it. It copies the Codex and Pi login files, and any paths that you list under `login.copy`. It
does this outside the sandbox. It copies contents only and never copies anything back.

If a login file, a path in `login.copy` or a folder above one of them is a symbolic link, each run fails before its first step. This is common
when a tool manages your dotfiles. Replace the link with the file itself, or use an API key without
`login: true`. If Codex keeps its login in the keychain, the runner copies nothing, so a step does not find it.

A step then reads the logins in its private `HOME`. It still cannot read or write anything in your
real home: not `~/.claude/settings.json`, `~/.claude.json`, `~/.ssh`, `~/.aws` or
`~/Library/Keychains`. Claude Code and Antigravity keep their logins in the keychain, so give them
a token in `credentials`. [Login mode](credentials.md#login-mode) says what the runner copies, and
what a token refresh inside a run costs.

### The agents' own sandboxes

Tsune starts Claude Code, Codex and Antigravity with their own permission checks and sandboxes
off. The Tsune sandbox is the one sandbox around the agent. On macOS
an agent's own sandbox could not run inside it anyway, because Seatbelt profiles do not nest.

### The startup check

`tsune start`, `tsune runner start` and `tsune runner check` run a trivial command in the sandbox before they
take any work. If the command fails, they stop and give the reason. The runner never runs
steps without the sandbox instead.

| Host | The check fails when |
| --- | --- |
| macOS | The runner already runs inside another sandbox, because Seatbelt profiles do not nest. Start the runner from an ordinary terminal |
| Linux | `bwrap` is not on the runner's `PATH`, or only in a folder of `sandbox.write`, user or network namespaces are blocked, bwrap cannot mount `/proc`, or `tsune` cannot open the ports of a step. An ordinary container blocks some of this, and so does a systemd unit with `ProtectKernelTunables`, `ProtectKernelLogs` or `ProtectHostname`. The message includes bwrap's own error. See [Prepare a Linux host for the sandbox](#prepare-a-linux-host-for-the-sandbox) |

With `step_users`, the check runs bwrap as each step user. It then fails when one of them cannot
make user namespaces, even where root can. It also fails when one of them cannot start `tsune`.

### Step users

Only root can start a process as another user. The kernel then clears every capability, so a step
keeps none. When the runner starts, it refuses `step_users` in each of these cases:

- `step_users` names fewer users than `slots`.
- It names a user twice, or two users with the same UID.
- A user does not exist, or is root.
- The runner does not run as root.
- A user cannot reach `data_directory`.

A run takes a user that no other running run holds, and gives it back when it ends. The run's steps
run as that user, with its primary group and no other groups. The git that the runner runs on the
run's workspace does too. The user owns its run's workspace, control directory, private home and
private `TMPDIR`, and nothing else that the runner writes.

Every user can read and write `/tmp`, so without the sandbox the runner points
`TMPDIR` at a directory in the run, as the sandbox does. The runner makes `data_directory` and
`data_directory/work` mode `0711`. A user can then reach its own run, but cannot list the others.

Before a run's first step, the runner kills every process of the run's user and waits until none is
left. It does the same again when the run ends, before it removes the run's directory. So
a process that a step detached does not outlive its run. A process that a crashed runner left
behind is gone before the next run starts. If a process of the user still runs after the kill, the
run fails and does not start beside it.

A step that runs as another user cannot read what the runner keeps to its own user. That is the
runner's token, its data, the control plane's files and the logins in the runner's home. Two runs
that go at the same time run as two users. A step in one run cannot:

- read or change the other run's workspace
- read the environment of the other run's processes, with its forge token and the values of `env`
- signal or trace the other run's processes

With the sandbox on, bwrap runs as each run's user and confines each step to its
own run. The sandbox leaves out any path to read that the run's user cannot reach.

### How a runner matches a pipeline's level

A runner takes a job only when its level is at least the pipeline's. So a `gvisor`
runner also takes `container` pipelines, but a `container` runner never takes a `gvisor` one. A
pipeline without `isolation:` runs on any runner. A runner of your own counts as `none` when it
leaves `isolation` out of its [hello](runner-protocol.md#hello). It also counts as `none` when it
names a level that the control plane does not know.

When no online runner gives the level that a queued job needs, the job waits, and does not run with
less. The Runners page says how many runs wait, and for which level:
"1 run is waiting for a runner with at least gVisor isolation". The job's page says it too.
Home's Needs you names each pipeline that no online runner can run. To start the jobs, connect a
runner that gives the level, or lower the pipeline's `isolation:`.

## Limits

- **Hard links**: a protected path is closed by its name. If a hard link to a protected file already
  exists in a folder that a step can read, the step can read the file there. A step cannot make such a
  link. A bind mount on Linux can give a protected file a second name in the same way. Remove the other name,
  or keep it out of `sandbox.read` and `sandbox.write`.
- **Protected paths that change on Linux**: a protected file or folder is hidden only if it exists when the
  step starts. If you make or replace it while a step runs, that step can possibly read the new one. Stop the
  runner first. A folder that was there from the start also hides each file that appears in it later.
- **The SSH agent on Linux**: the socket is not safe when `sandbox.write` has a folder around the path in
  `SSH_AUTH_SOCK`. The same holds for a folder around a link in that path. Keep the path out of `sandbox.write`.
- **Container engines on Linux**: the folder of an engine is hidden only if it exists when the step starts. If
  that folder is a link, or has a link above it, a step with `sandbox.write` around the link can replace it.
  If you install an engine, stop the runner first. If you can, keep `~/.local`, `~/.config` and other folders
  around an engine out of `sandbox.write`, and name a narrower folder.
- **Moves around a container engine or the SSH agent on Linux**: when `sandbox.write` has a folder around one of
  them, a step cannot rename a file from one side of that folder to the other. `mv` copies the file, but some
  tools fail. Name a narrower folder in `sandbox.write`, such as `~/.local/share/my-tool`.
- **A folder of `sandbox.write` in another one on Linux**: a step cannot rename a file from one to the other. `mv`
  copies the file, but some tools fail. Name only the outer folder.
- **Subvolumes of btrfs**: the sandbox possibly does not protect a path in a subvolume that a step can read
  as a whole. Name a narrower folder in `sandbox.read`.
- **A factory in another place**: a runner that starts on its own reads `server.factory` only from the `config.yaml`
  beside its settings. It does not close a factory folder that another `config.yaml` names. Each runner, also the one
  of `tsune start`, does not follow the links in the factory or deeper in `~/.tsune`. Keep these folders out of
  `sandbox.write`, and add a secret one to `sandbox.deny`.
- **A link to the factory that you move**: the runner of `tsune start` checks at its start that no step can write
  into the factory. `tsune reload` refuses a link that now leads to another place. But `tsune eval start` and the
  page with the changes of the factory read the new place at once. Do not move this link into `sandbox.write`.
- **A link that starts `tsune` on Linux**: the runner knows the program, but not the link that started it. Keep
  the folder of the link out of `sandbox.write`.
- **What the tests do not run on Linux**: they run the protected paths and the SSH agent in a real sandbox. For
  the folders of container engines, they check only the arguments of `bwrap`.
- **Reported levels**: the control plane takes the level that a runner reports on trust, as it
  takes its labels. Give runner tokens only to runners whose configuration you control.
- **`localhost` in a step**: tools do not use the proxy for `localhost`, the names below it,
  `127.0.0.1`, `0.0.0.0` and `::1`. So a test can call its own server.
- **Ports in `sandbox.reach`, on Linux**: a step cannot listen on a port that `sandbox.reach` names on this
  machine. Give the server of the test another port.
- **Ports below 1024, on Linux**: a step can neither listen on one nor reach a service of this machine there. Let
  the service or the server of the test use a port from 1024.
- **A service that is off, on Linux**: with an entry in `sandbox.reach`, a step connects, and then the connection
  closes at once. Without the sandbox, the tool gets `Connection refused` instead.
- **A service that stops sending, on Linux**: the step can go on to send for 10 seconds. Then the
  connection closes.
- **UDP services on this machine, on Linux**: `sandbox.reach` opens a port only for TCP.
- **The test server of a step, on Linux**: you cannot open it in a browser of this machine.
- **Tools that do not use a proxy**: they cannot leave the machine. Examples are a database client,
  `git` over SSH and `ping`. `sandbox.reach` helps such a tool only for a service on this machine. If the tool
  must reach another machine, use a tool that knows `HTTPS_PROXY`.
- **`::1` on macOS**: a step does not reach a server that listens only on `::1`. Some tools, such as Node,
  listen there when a test asks for `localhost`. Let the server listen on `127.0.0.1`. For Node, you can also
  set `NODE_OPTIONS=--dns-result-order=ipv4first` in the step.
- **All addresses in Go, on macOS**: `net.Listen("tcp", ":0")` gives an IPv6 address, and a call to that address
  fails. Listen on `127.0.0.1:0`.
- **`::ffff:127.0.0.1` on macOS**: this form of `127.0.0.1` uses an IPv6 socket, so it fails too.
- **Java and its own server, on macOS**: by default, Java opens an IPv6 socket also for `127.0.0.1`, so it does
  not reach its own server. Set `JAVA_TOOL_OPTIONS=-Djava.net.preferIPv4Stack=true` in the step. .NET and
  gRPC in C possibly have the same problem. Nobody tried them in a step.
- **Java and the proxy**: Java does not read `HTTPS_PROXY`, so it does not go through the proxy. Gradle and Maven need the host, the port, the user and the password of the proxy in their own
  settings. The password is new for each run, so the step must write these settings from `HTTPS_PROXY`. Nobody
  tried Gradle or Maven in a step. A program that uses Java's own client also sends no user and password to a
  proxy for HTTPS, until `jdk.http.auth.tunneling.disabledSchemes` allows it.
- **Certificates on macOS**: the tools of a step trust the certificates in `/etc/ssl/cert.pem`. macOS itself
  trusts more, so a few sites work outside of a step and fail in it. For such a site, make a file with the
  certificates of `/etc/ssl/cert.pem` and the missing root certificate. Then start the runner with
  `SSL_CERT_FILE` set to that file, because the file takes the place of `/etc/ssl/cert.pem`.
- **Multicast on macOS**: a step cannot join a multicast group. So a program that finds others in this way does
  not work, such as Bonjour or the discovery of a cluster.
- **Names on macOS**: most tools in a step find neither `app.localhost` nor a name that ends in `.local`. The one
  exception is the `.local` name of the machine itself: a step finds it on macOS 15, but not on macOS 27. Use
  `localhost`, or the address in `sandbox.reach`.
- **A port that was in use, on macOS**: it stays closed for the whole step, also when the other program stops.
  Let a test take a free port, with port 0. In rare cases, the system gives it a closed port, and the test
  fails. Then run the job again. A tool that tries the next port when one is in use can stop at a closed port,
  because it gets another error.
- **Port 443, on macOS**: with an `https://` address in `control_plane` that has no port, 443 of this machine is
  closed to a step.
- **Other runs, on macOS**: the test servers of other runs are ports in use, so they are closed if they run when
  the step starts. A program that a step left behind can still reach a server of a later run.
- **Too many connections, on macOS**: with about 2,500 connections on the machine, no sandboxed step starts. A
  program that an earlier step left behind can hold that many. Find that program, stop it, and run the job
  again. Activity Monitor shows the programs that use the network. In a terminal, this command shows the
  programs with the most connections:

  ```sh
  lsof -nP -i | awk 'NR>1 {print $1, $2}' | sort | uniq -c | sort -rn | head
  ```

- **A service that starts later, on macOS**: a step that already runs can reach it, except on 7331 and the port
  in `control_plane`. Start the services of the machine before the runner.
- **A server that a step starts, on macOS**: if it listens on all addresses, other machines can reach it while
  the step runs. Let it listen on `127.0.0.1`, or let the firewall of macOS block it.
- **A control plane on a high port, on macOS**: the system gives the ports from 49152 to programs that ask for
  any free port. While the control plane is off, a step can get its port in this way. Use a port below 49152.
- **A forge or a credential on this machine**: tools must ask the proxy for its host. So the proxy also
  refuses each other server at that host, such as one that a test starts. With a forge at `127.0.0.1`,
  use `localhost` in the test. With a forge at `localhost` or a name below it, use `127.0.0.1`.
- **A control plane behind another address**: the runner knows only the address in `control_plane`. If
  that is the name of a proxy in front of the server, the runner does not know where the server itself
  listens. Do not put that address in `sandbox.reach`. On macOS, the port of that server is closed to a step
  only if the server runs when the step starts. On Linux, it is always closed.
- **Sites beside the control plane**: when `control_plane` leads to this machine, the proxy refuses each
  site on this machine at the same port, such as a second site behind the same HTTPS proxy. When it leads
  to another machine, `sandbox.reach` cannot open another site at that same address and port. Give that
  site another port or address. The forge and the hosts in `credentials` still work there.
- **A proxy in front of the runner**: the runner sends each connection of a step through its own
  `HTTPS_PROXY`, also for plain HTTP, and does not use its `HTTP_PROXY`. That proxy then looks up the
  names. The runner then refuses only `localhost` and an address in the text of the request. That
  proxy decides if a name can lead to a private address or to the control plane. The runner checks a
  host in its own `NO_PROXY` itself. If the proxy cannot reach a host in `sandbox.reach`, add the host
  to the runner's `NO_PROXY`.
- **Public addresses in your network**: a machine at home can have a public IPv6 address. The proxy
  opens that address like each other public one.
- **DNS that gives private addresses**: some VPNs and network filters answer each name with a private
  address. The proxy then refuses almost every host, and the sandbox is nearly unusable. Turn that
  feature off for this machine, or name each host in `sandbox.reach`.
- **More gaps**: [Runner security](runner-security.md#the-local-sandbox) lists what else the sandbox
  does not stop.
- **Other runners**: the runner rejects `runner.yaml` when the sandbox is on together with a
  `docker:` or `kubernetes:` block. Those runners isolate steps in containers or pods.
- **Other hosts**: the runner rejects `runner.yaml` when the sandbox is on and the host is not
  macOS or Linux.
- **Step users and logins**: `step_users` cannot be combined with `login`, because a step that runs
  as another user cannot use the runner user's logins.
- **What step users do not stop**: without the sandbox, a step shares the machine's network with every other run. It
  can reach any service that listens on the machine, such as a control plane's API on `127.0.0.1`,
  which still asks for a token. It can read whatever its user can read on the machine, and the
  command line of every process.
- **`/tmp` with step users**: without the sandbox, a tool that writes to `/tmp` itself, and not to
  `TMPDIR`, leaves files there that outlive the run. Other runs can read them unless the tool makes
  them private.
- **Browsers on macOS**: a browser does not start in a step, such as Chromium for Playwright. Use a Linux
  runner for these jobs. Tsune never loosens the Seatbelt profile so that a browser can start in
  it. See [Runners with a browser](runners.md#runners-with-a-browser).

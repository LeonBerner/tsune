# Run Tsune on a VM

A trusted Linux VM can host the control plane and a runner, or only a runner. Each one runs as
its own unprivileged account: `tsune` for the control plane and `tsune-runner` for the runner.
Nothing on the VM needs to be reachable from the internet. The control plane listens on
`127.0.0.1`, you reach the web app over SSH, and Tsune polls GitHub and Linear and takes no
webhooks.

## Install with the script

> **Note:** No release of Tsune exists yet, so the script cannot install one. The version `v0.9.0`
> below is not a release of Tsune.

Until the first release, [build from source](#build-from-source-instead).

1. To keep the configuration in git, make the account `tsune` and a checkout of your repository in its
   home. Do this as root on a new VM, before you run the script. The script keeps files that exist:

   ```sh
   apt-get update
   apt-get install -y git
   useradd --create-home --shell /bin/bash tsune
   chmod 0700 /home/tsune
   env -i PATH="$PATH" HOME=/home/tsune runuser -P -u tsune -- git clone https://github.com/OWNER/REPOSITORY.git /home/tsune/.tsune
   ```

2. As root, on Ubuntu or Debian, download the setup script and run it. Replace `v0.9.0` with the published release tag that you want:<!-- x-release-please-version -->

   <!-- x-release-please-start-version -->
   ```sh
   apt-get update
   apt-get install -y ca-certificates curl
   export TSUNE_VERSION=v0.9.0
   curl -fsSLo setup-vm.sh "https://raw.githubusercontent.com/LeonBerner/tsune/$TSUNE_VERSION/scripts/setup-vm.sh" &&
     bash setup-vm.sh
   ```
   <!-- x-release-please-end -->

   The script prints the steps that remain. They are the steps in
   [Configure Tsune](#configure-tsune). On a new VM, the script does not start the control plane, because
   Tsune needs the name of its account first.

## Build from source instead

To run code from `main` that is not in a release yet, build Tsune on the VM. The runner does not start if
the VM cannot run the [sandbox](#the-sandbox-on-a-vm).

1. As root, with Go and Node.js installed at the versions in
   [`.tool-versions`](../.tool-versions), run these commands one at a time. If a command fails, stop there:

   ```sh
   apt-get install -y bubblewrap ca-certificates curl git gh
   git clone https://github.com/LeonBerner/tsune.git /usr/local/src/tsune
   cd /usr/local/src/tsune
   (cd web && npm ci && npm run build)
   go build -tags webapp -o /usr/local/bin/tsune ./cmd/tsune
   useradd --create-home --shell /bin/bash tsune
   useradd --create-home --shell /bin/bash tsune-runner
   chmod 0700 /home/tsune /home/tsune-runner
   install -d -m 0755 /opt/tsune-agents
   env -u SUDO_USER HOME=/opt/tsune-agents bash -o pipefail -c 'umask 022 && curl -fsSL https://claude.ai/install.sh | bash'
   env -i PATH="$PATH" HOME=/home/tsune runuser -P -u tsune -- tsune init
   env -i PATH="$PATH" bash -o pipefail -c '
     setsid --wait runuser -u tsune -- cat /home/tsune/.tsune/runner.yaml |
       setsid --wait runuser -u tsune-runner -- sh -c "umask 077 && mkdir /home/tsune-runner/.tsune && cat > /home/tsune-runner/.tsune/runner.yaml" &&
     setsid --wait runuser -u tsune -- cat /home/tsune/.tsune/state/runner.token |
       setsid --wait runuser -u tsune-runner -- env HOME=/home/tsune-runner tsune runner set-token &&
     setsid --wait runuser -u tsune -- rm /home/tsune/.tsune/runner.yaml /home/tsune/.tsune/state/runner.token
   ' </dev/null 2>&1 | cat
   install -d -m 0700 /etc/tsune
   install -m 0600 /dev/null /etc/tsune/control-plane.env
   install -m 0600 /dev/null /etc/tsune/runner.env
   install -m 0644 deploy/systemd/tsune-control-plane.service deploy/systemd/tsune-runner.service /etc/systemd/system/
   systemctl daemon-reload
   ```

2. On Ubuntu 23.10 and later, add the AppArmor profile for bubblewrap, as
   [Prepare a Linux host for the sandbox](sandbox.md#prepare-a-linux-host-for-the-sandbox) says. The script
   does this, and these commands do not.
3. Continue with [Configure Tsune](#configure-tsune).

## Configure Tsune

Each step runs in the sandbox with a private home. A Claude login saved in `~/.claude` does not
reach it, so the runner needs a key or a token for the agent.

1. Run `su -P - tsune`. The configuration is in `/home/tsune/.tsune`.
2. In `config.yaml`, set `github.handle`, and list the repositories that jobs can work on in
   `github.repositories`.
3. Set up a [GitHub App](github-app.md). Each run then gets a token for its own repository that
   lasts an hour.
4. Put the app's key at `/home/tsune/.tsune/state/github-app.pem`, and add `github.app` to
   `config.yaml`. The key can also come from a
   [password manager](github-app.md#read-the-key-from-a-password-manager).
5. Run `exit`, and then `su -P - tsune-runner`. The configuration is in `/home/tsune-runner/.tsune`.
6. In `runner.yaml`, keep `ANTHROPIC_API_KEY` in `credentials`. For a Claude subscription, run
   `/opt/tsune-agents/.local/bin/claude setup-token`, and name `CLAUDE_CODE_OAUTH_TOKEN` there
   instead.
7. Run `exit`. As root, put the key or the token in `/etc/tsune/runner.env`. The runner keeps
   it from the steps, as [Credentials](credentials.md) describes.
8. Without a GitHub App, put `GH_TOKEN` for the bot in both files that
   [Credential files](#credential-files) lists.
9. Without a GitHub App, check as root that the runner reaches a repository:

   ```sh
   env -i PATH="$PATH" bash -c 'set -a; . /etc/tsune/runner.env; HOME=/home/tsune-runner; cd / && exec runuser -P -u tsune-runner -- tsune runner check --repo owner/name'
   ```

10. Start both services and check them. If one of them ran before, use `systemctl restart` for it:

    ```sh
    systemctl enable --now tsune-control-plane tsune-runner
    systemctl status tsune-control-plane tsune-runner
    ```

## Reach the web app

1. On your own computer, open an SSH tunnel to the VM, and leave it open:

   ```sh
   ssh -N -L 7331:127.0.0.1:7331 USER@VM_HOST
   ```

   `-N` runs no command on the VM. `-L` sends `127.0.0.1:7331` on your computer to the same
   address on the VM.
2. On the VM, create a token for yourself. The command prints it once, so copy it:

   ```sh
   su -P - tsune -c 'tsune token create your-name'
   ```

3. Open `http://127.0.0.1:7331` and sign in with the token.

To make the tunnel command short, add the VM to `~/.ssh/config`:

```text
Host tsune
  HostName VM_HOST
  User root
  LocalForward 7331 127.0.0.1:7331
```

Then `ssh -N tsune` opens the tunnel.

## Check that it works

1. Open the Runners page. It shows the runner, with its free slots.
2. Run `systemctl status tsune-control-plane tsune-runner`. It shows both services as active.
3. To follow the runner as it works, run `journalctl -u tsune-runner -f`. For the control plane,
   run `journalctl -u tsune-control-plane -f`.
4. Select New job, pick a repository and give it a small prompt, such as "Add a sentence to the README". The job page
   shows each step as it runs. You can also start the job on the VM:

   ```sh
   su -P - tsune -c 'tsune job start --repo owner/name "Add a sentence to the README"'
   ```

5. Wait for the pull request at the end of the job. If the project's `auto_merge` is on, the pull
   request merges when its checks pass. Otherwise it waits for a person.

If the job fails, the job page and `tsune job show <job>` say which step failed and why.

## Apply a configuration change

1. Edit `config.yaml` or the [factory files](factory.md) beside it, such as those in `agents/`, as the `tsune` user.
2. Reload the control plane:

   ```sh
   su -P - tsune -c 'tsune reload'
   ```

   The reload does not restart the control plane or interrupt running jobs.
3. If the change is in a setting that
   [needs a restart](configuration.md#settings-that-need-a-restart), restart the service instead.
   `tsune reload` names any setting that needs one.
4. If you changed a file in `/etc/tsune/`, restart the service that reads it.

## Add a runner on another machine

**Warning:** With the address below, the control plane listens on each network of the VM. First let a firewall open port
`7331` only to the private network of the runner.

1. On the control plane, set `server.listen` to `0.0.0.0:7331`.
   With one private address there, Tsune does not listen on `127.0.0.1`. The SSH tunnel, `tsune reload` and
   the runner of this VM need that.
2. If you do not set `public_url`, also set `auth.allow_token_only_public: true`. To put HTTPS in
   front instead, read [Reach Tsune from another device](remote-access.md).
3. As root, run `systemctl restart tsune-control-plane`.
4. Create a token for the runner with `tsune token create <name> --runner`.
5. On the other machine, set `control_plane` and `token_file` in `runner.yaml`, and save the token with
   `tsune runner set-token`. If you set `public_url`, use its name or an IP address, because
   [another name gets 421](runners.md#the-address-of-the-control-plane).
   [Runners](runners.md) describes the other settings.

The runner dials out, so it needs no inbound route.

## Replace a lost runner token

Do this when the token file of the runner is missing, or when the control plane refuses the token in it. Do it
also when the setup script stops because a token is revoked, and then run the script again. If `control_plane` in the
`runner.yaml` of the runner names another machine, make the token there, as in
[Add a runner on another machine](#add-a-runner-on-another-machine).

The script and the commands here follow two rules. Root opens no file in the home of an account. A program of
another account gets no terminal of root.

1. As root, make a new token and save it for the runner. If a token already had the name `local-2`, take
   another name:

   ```sh
   env -i PATH="$PATH" bash -o pipefail -c '
     setsid --wait runuser -u tsune-runner -- test -e /home/tsune-runner/.tsune/runner.yaml &&
     setsid --wait runuser -u tsune -- env HOME=/home/tsune tsune token create local-2 --runner |
       setsid --wait runuser -u tsune-runner -- env HOME=/home/tsune-runner tsune runner set-token &&
     setsid --wait runuser -u tsune -- rm -f /home/tsune/.tsune/state/runner.token
   ' </dev/null 2>&1 | cat
   ```

   If this prints nothing, the runner has no `runner.yaml`, and no token changed. Run the setup script again, and
   then this step.

   `tsune runner set-token` saves the token in the file that `token_file` in `runner.yaml` names. The last
   command removes a token that `tsune init` made and that the script did not move yet. Else the next run of the
   script would put it in place of the new one.
2. If the setup script stopped, or the runner has no `runner.yaml`, do not restart the runner here. Run the
   script again in place of this step. Else, if the command printed `saved` and the path of the file, restart the runner:

   ```sh
   systemctl restart tsune-runner
   ```

3. Run `su -P - tsune -c 'tsune token list'`. If it shows the old token as active, revoke it with
   `su -P - tsune -c 'tsune token revoke <name>'`. The first token of the script has the name `local`.

## Update Claude Code and Codex

1. As root, run the installers again:

   ```sh
   env -u SUDO_USER HOME=/opt/tsune-agents bash -o pipefail -c 'umask 022 && curl -fsSL https://claude.ai/install.sh | bash'
   env HOME=/opt/tsune-agents bash -o pipefail -c 'umask 022 && curl -fsSL https://chatgpt.com/codex/install.sh | sh'
   ```

   If you use only one of them, run only its line.

Claude Code and Codex do not update themselves, because the runner's user cannot write where they
are installed.

## Upgrade Tsune

1. To install a GitHub release, keep a copy of the old binary as root, and update in place with
   `tsune update`:

   ```sh
   cp -p /usr/local/bin/tsune /usr/local/bin/tsune.previous
   tsune update
   ```

2. To install a binary that you built yourself instead, keep a copy of the old binary. Copy the
   new one in place with the same owner and mode:

   ```sh
   cp -p /usr/local/bin/tsune /usr/local/bin/tsune.previous
   install -o root -g root -m 0755 ./tsune /usr/local/bin/tsune
   ```

3. Install the systemd units of the same release. Keep a copy of the old units for a roll back:

   ```sh
   (
     set -e
     version=v1.2.3 # the release that you installed
     units=$(mktemp -d)
     for unit in tsune-control-plane.service tsune-runner.service; do
       curl -fsSLo "$units/$unit" "https://raw.githubusercontent.com/LeonBerner/tsune/$version/deploy/systemd/$unit"
     done
     for unit in tsune-control-plane.service tsune-runner.service; do
       cp -p "/etc/systemd/system/$unit" "/etc/systemd/system/$unit.previous"
       install -m 0644 "$units/$unit" /etc/systemd/system/
     done
     systemctl daemon-reload
   )
   ```

   For a binary that you built, install the units in `deploy/systemd` of its source instead. If you changed a
   unit, add your changes again.
4. When no job is `running`, restart both services. Check that `tsune version` prints the new version
   and that the control plane answers:

   ```sh
   systemctl restart tsune-control-plane tsune-runner
   tsune version
   curl -fsS http://127.0.0.1:7331/healthz
   ```

### Upgrade a build from source

1. Pull, build, install the systemd units and restart both services. If you changed a unit, add your changes
   again before the restart:

   ```sh
   cd /usr/local/src/tsune && git pull --ff-only
   (cd web && npm ci && npm run build)
   go build -tags webapp -o /usr/local/bin/tsune ./cmd/tsune
   install -m 0644 deploy/systemd/tsune-control-plane.service deploy/systemd/tsune-runner.service /etc/systemd/system/
   systemctl daemon-reload
   systemctl restart tsune-control-plane tsune-runner
   ```

### Roll back

1. Install the previous binary and the previous units, and restart both services:

   ```sh
   install -o root -g root -m 0755 /usr/local/bin/tsune.previous /usr/local/bin/tsune
   for unit in tsune-control-plane.service tsune-runner.service; do
     install -m 0644 "/etc/systemd/system/$unit.previous" "/etc/systemd/system/$unit"
   done
   systemctl daemon-reload
   systemctl restart tsune-control-plane tsune-runner
   ```

## Back up

1. Back up `/home/tsune/.tsune/state/jobs.db` with a consistent SQLite copy.
2. Back up `config.yaml`, and the [factory files](factory.md) beside it.

If you put the copy into a new `state/` folder, also write the line `*` in `state/.gitignore`. Without that
file, Tsune takes the folder for one of yours and stops.

GitHub holds the branches and the pull requests, but not the job history or the ledger.

## Credential files

Secrets go in two files that only root can read. systemd passes them to the services. Neither file
needs a GitHub token when a GitHub App is set. [Credentials](credentials.md) describes how the
runner keeps them from steps.

| File | Holds |
| --- | --- |
| `/etc/tsune/control-plane.env` | `GH_TOKEN` for the bot and for [GitHub Issues](github-issues.md), only without a GitHub App. `LINEAR_CLIENT_ID` and `LINEAR_CLIENT_SECRET`, to [start jobs from Linear](linear.md#set-it-up) |
| `/etc/tsune/runner.env` | The variables that `credentials` and `env` name in `runner.yaml`, such as `ANTHROPIC_API_KEY`. `GH_TOKEN` only without a GitHub App |

## How it works

### Accounts

Without the sandbox, an agent can read anything its account can read. A separate account for the
runner keeps the control plane's database, its environment and its GitHub App key out of the
agent's reach.

### What the setup script does

The script installs Tsune, Git and the GitHub CLI. It installs Claude Code and Codex as
root in `/opt/tsune-agents`, where `tsune-runner` can run them. It runs `tsune init` as the `tsune` user, which writes to
`/home/tsune/.tsune`. It moves `runner.yaml` and the runner's token to `/home/tsune-runner/.tsune`.
Then it installs the hardened systemd services, which read those directories.

You can run the script again, such as for an update. It downloads all that it needs first, so a failed
download changes no token. For the token of the runner, it asks `tsune runner set-token --check`:

| The runner | What the script does |
| --- | --- |
| Has no token | Runs `tsune init`, and moves the new token to the runner |
| Has a token | Keeps it, and does not run `tsune init`. The script cannot see if the token still works |
| Has no `runner.yaml`, also after `tsune init` | Stops and says what to do, because the runner would start without your `credentials` and your `sandbox.deny` |
| Has a `control_plane` in `runner.yaml` that is not a loopback address | Leaves the token alone, does not run `tsune init`, and says so. For a control plane on this VM too, run `tsune init` as `tsune` |

If a token waits in `/home/tsune/.tsune/state/runner.token`, the script moves it to the runner, also when the
runner has one. It does not do this for a `control_plane` on another machine.

### The sandbox on a VM

Each step runs under bubblewrap and can write only its own run. [Sandboxing local runs](sandbox.md) lists what a step can read and write. The script:

- installs bubblewrap
- on Ubuntu 23.10 and later, installs the AppArmor profile that lets bwrap create user
  namespaces ([What bubblewrap needs on Linux](sandbox.md#prepare-a-linux-host-for-the-sandbox))
- installs Claude Code and Codex as root under `/opt/tsune-agents`, where the runner's user can
  run them but not change them. No job can then replace what a later job runs.

The runner's unit leaves out the systemd settings that would stop bwrap from mounting `/proc` for a
step.

## Limits

- If bwrap cannot sandbox a step, the runner refuses to start. `journalctl -u tsune-runner`
  shows why.
- Run one control plane for each database.

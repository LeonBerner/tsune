# <picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/tsune-mark-dark.svg"><img src=".github/assets/tsune-mark-light.svg" alt="" width="32" align="top"></picture> Tsune

Tsune is a job runner for coding agents, on machines that you own. You describe a change in one line. An
agent does the work in a sandbox, checks run, and the result is a pull request. You work in the terminal, and
one inbox shows the jobs that need you. A team can share one Tsune too. Tsune is early-access, open-source
software.

Read the [guides](docs/README.md).

<picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/jobs-dark.png"><img src=".github/assets/jobs-light.png" alt="The list of jobs in the web app, with sample data. It has the groups Needs a person, Failed, On the line and Finished." width="640"></picture>

- **One inbox.** `tsune` opens it in your terminal. It shows one job at a time, with its steps and its question.
  Approve a gate there, or open the pull request.
- **A command for each action.** `tsune job` starts, follows and decides jobs, and prints JSON for a script or an
  agent. There is also a web app, and a [run API](docs/run-api.md) for other systems.
- **Steps you define.** A pipeline is a list of steps in a YAML file. Each step runs an agent (`claude`,
  `codex`, `pi` or `agy`, with its own model and prompt) or a shell command. A test step is a check that an agent
  cannot skip.
- **Jobs that finish.** Each job is a durable workflow, so Tsune does not lose it when it restarts. A lost
  runner, a failed run and failed checks start a new run, as the pipeline's `retry:` block says.
- **Your machines.** `tsune start` runs everything on one machine, with each step in a sandbox. You can add
  runners on a Mac, a Linux VM, Docker or Kubernetes. A runner dials out, so it needs no inbound route.
- **Any trigger.** A job starts from a command, the web app, a schedule, an issue tracker, or a call of the run
  API.
- **Code that you can trace.** `tsune blame` says which job each line of a file came from, and why
  that job ran.
- **Changes you can measure.** `tsune eval` replays past jobs with a changed prompt, model or pipeline before
  you use the change. **Insights** in the web app compares harnesses and models by success rate, cost
  per run and step time. Tsune can send each job to your OpenTelemetry collector as one trace.

**Supported harnesses:** <picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/harness-claude-dark.svg"><img src=".github/assets/harness-claude-light.svg" alt="Claude logo" height="20" align="top"></picture> Claude Code by Anthropic, <picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/harness-openai-dark.svg"><img src=".github/assets/harness-openai-light.svg" alt="OpenAI logo" height="20" align="top"></picture> Codex by OpenAI, <picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/harness-google-dark.svg"><img src=".github/assets/harness-google-light.svg" alt="Google logo" height="20" align="top"></picture> Antigravity by Google, and Pi. Logos belong to their owners. Tsune is not made by or tied to these companies.

[Vision](VISION.md) says what Tsune is for, and where it goes.

## Install

> **Note:** No release of Tsune exists yet. The install script and `tsune update` cannot install
> one, and the images in the guides do not exist. The version `v0.9.0` in the commands below is not
> a release of Tsune.

Until the first release, build Tsune from source. You need Git, and Go at the version in
[`.tool-versions`](.tool-versions):

```sh
git clone https://github.com/LeonBerner/tsune.git
cd tsune
mkdir -p ~/.local/bin
go build -o ~/.local/bin/tsune ./cmd/tsune
export PATH="$HOME/.local/bin:$PATH"
```

This build has no web app. The [quick start](docs/quick-start.md#install-tsune) says how to add it.

After the first release, install the latest stable release for Linux or macOS (`amd64` or `arm64`):

```sh
curl -fsSL https://raw.githubusercontent.com/LeonBerner/tsune/main/install.sh | sh
```

The script checks the download against the release's SHA-256 checksums. When the GitHub CLI is
signed in, it also checks the build provenance attestation.

### Check a download

Every release archive and container image carries a signed build provenance attestation. To check
that this repository's release workflow built a download, run:

<!-- x-release-please-start-version -->
```sh
gh attestation verify tsune_0.9.0_linux_amd64.tar.gz --repo LeonBerner/tsune
gh attestation verify oci://ghcr.io/leonberner/tsune:v0.9.0 --repo LeonBerner/tsune
```
<!-- x-release-please-end -->

### Upgrade

Upgrade an install in place:

<!-- x-release-please-start-version -->
```sh
tsune update                   # latest release
tsune update --version=v0.9.0  # a specific release
```
<!-- x-release-please-end -->

`tsune update` installs a release only when Tsune's release key signed its checksums. It refuses
an older release unless you pass `--allow-downgrade`.

## Quick start

You need Git, the GitHub CLI, signed in with `gh auth login`, and Claude Code on your `PATH`. On Linux,
[prepare the host](docs/sandbox.md#prepare-a-linux-host-for-the-sandbox) for the sandbox first.

1. Make a token for Claude Code, and export it:

   ```sh
   claude setup-token
   export CLAUDE_CODE_OAUTH_TOKEN=<the token>
   ```

2. Start Tsune. It asks if it can use your login of the GitHub CLI. After a yes, Tsune works on GitHub as you, and
   the agents can use the login too.

   ```sh
   tsune start
   ```

3. In another terminal, connect a repository and start a job:

   ```sh
   tsune project add owner/name
   tsune job start --repo owner/name "Add a sentence to the README that says hello"
   ```

4. Open the inbox. When it asks `Merge?`, press `o` to open the pull request on GitHub, and merge it there.

   ```sh
   tsune
   ```

The [quick start](docs/quick-start.md) explains each step. It also says how to use another agent.

## Use Tsune

Jobs start from these places:

- `tsune job start` on the [command line](docs/commands.md#start-a-job)
- the web app, with **New job**
- a schedule, as an [automation](docs/automations.md)
- the [run API](docs/run-api.md)
- [GitHub Issues](docs/github-issues.md),
  [Forgejo issues](docs/forgejo.md#5-take-work-from-issues-optional) or [Linear](docs/linear.md)
- a [`trigger:` or `on_merge:`](docs/linked-jobs.md#triggers-and-on_merge) step in another job's
  pipeline

Each job works on its own branch, and the default pipeline opens one pull request. Steps run
headless and never stop to ask a question. When an agent has to guess, it lists each guess under
**Assumptions** in the pull request. To have a job wait for you between steps, add a
[`gate:` step](docs/gates.md#pause-a-job-for-approval) to its pipeline.

### Control a job

- **See what needs you.** Run `tsune`. The [terminal interface](docs/terminal.md) shows each such job, and `w` shows
  the ones that work.
- **Look at a job.** Run `tsune job show <job>`, or `tsune job log <job>` for the output of its steps.
- **Stop a job.** Run `tsune job cancel <job>`.
- **Run an ended job again.** Run `tsune job rerun <job>`.
- **Apply a change.** After you edit `config.yaml` or `factory/`, run `tsune reload`. The change
  applies without a restart.
- **Get alerts.** To send a Slack-compatible webhook when a job needs a person or fails, set
  `notify.webhook` and `server.public_url` in `config.yaml`.

[Commands](docs/commands.md) has every command, with its exit codes and its JSON.

### Web app

Open the address of Tsune in your browser, and sign in with a token from `tsune token create <name>`.

- **Home** shows the jobs that need you, the jobs at work and what shipped today. Beside them are the runners, the last
  seven days and the next automations.
- **Jobs** lists every job, with views and filters. `J` and `K` move through the list, and Enter opens a job.
- **Insights** shows 7, 30 or 90 days: finished jobs, the success rate, merges without a person and the spend. Below
  them are the runs of each day, how often people agreed with the merge gate, and a comparison of the models.
- **Pipelines**, **Agents**, **Automations**, **Evals**, **Runners** and **Settings** show the rest.

On each page, <kbd>⌘</kbd> <kbd>K</kbd> (<kbd>Ctrl</kbd> <kbd>K</kbd> on Linux) finds a job, a page or a setting.

## How a job ships

Every job uses the `default` pipeline unless it names another.

| Step | What it does |
| --- | --- |
| `checkout` | Clones the repository onto the job's branch |
| `implement` | Plans briefly, writes tests, runs the repository's checks, and reviews its own diff |
| `check` | Runs the checks that the repository declares in `.tsune/checks.yaml`, if any. When one fails, an agent gets one round to fix it. Tsune never pushes a change that still fails ([repository checks](docs/checks.md#repository-checks)) |
| `publish` | Opens one pull request. The built-in agent file `agents/publish.md` says how to write it |
| `merge-gate` | Runs without GitHub credentials. It rates the risk of the change against `.tsune/merge-policy.md` on the default branch, or `prompts/merge-policy.md` of the factory when the repository has none |
| `merge` | Posts the merge-gate comment, and hands the pull request to the control plane so that the runner does not wait on CI |

- **Observe mode.** Every project starts in observe mode: the merge gate comments on every pull
  request, and a person merges it.
- **Auto-merge.** Turn on **Auto-merge** for a project on Settings → Projects. For a project that
  `config.yaml` lists, you can set `auto_merge: true` under
  [`projects`](docs/configuration.md#control-plane-configyaml) instead.
- **The merge rule.** With auto-merge on, the control plane merges a pull request once the merge
  gate rated it `low` risk and all checks pass. Go code applies that rule, not an agent. Branch
  protection still decides what can merge.
- **Review.** A pull request rated `medium` or `high` stays open in **Review** for a person. An
  auto-merging pull request that waits on checks shows `Waiting for CI`.
- **Fixes.** When CI fails or another merge causes a conflict, **PR Steward** starts a fix run on
  the same branch. It stops when a person pushed to the branch. It tries as often as the
  pipeline's `retry.checks_failed` says, or `github.steward_retries` times (`2` by default).
- **Reviewers.** Reviewers can send a job back to work from its pull request. They request
  changes, comment on the diff, or write `/tsune fix`, `/tsune stop` or `/tsune retry`
  ([PR Steward](docs/pr-steward.md#review-comments)).
- **Second model.** Opt-in pipelines such as
  [`cross-model-review.yaml`](examples/pipelines/cross-model-review.yaml) add `review` and
  `revise` steps on a second model family.

[Merging](docs/merging.md), [Retries](docs/pipelines.md#retries) and [Security](SECURITY.md) say
more. To check a change to a prompt, a model or a pipeline on past jobs before you reload, see
[Evals](docs/evals.md).

## Guides

- [Use Tsune](docs/README.md#use-tsune), alone or with a team
- [Build with Tsune](docs/README.md#build-with-tsune): pipelines, agents, scripts and the API
- [Change the code](docs/README.md#change-the-code), which starts with the [architecture](ARCHITECTURE.md)

## Work on Tsune

```sh
just test-unit   # seconds
just check       # most of what CI runs
```

The Go tests run whole jobs end to end, with fake `claude` and `gh` commands and a local Git
remote. See [Set up and contribute](docs/dev/setup.md).

Tsune does not accept outside contributions yet. Bug reports are welcome. Report a vulnerability
through [SECURITY.md](SECURITY.md), not a public issue.

Tsune uses the [MIT License](LICENSE).

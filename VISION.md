# Vision

Tsune is a job runner for coding agents, on machines that you own. A job is a prompt, an agent
and a host. You start it from the terminal, the web app, a schedule, an issue or the run API. An agent does the
work, and you decide on the result, which is usually a pull request.

Tsune is first a tool for one person. This person starts it with one command, works in the terminal, and answers
what needs them in one inbox. A team can share one Tsune, and the parts for a team stay.

The aim is a set of parts to build with, with few opinions about how you work.

## What holds today

- **Your machines, your data.** Tsune has no hosted service of ours and no account with us.
  Nobody but you holds your data. Tsune has no relay and no telemetry of ours.
- **One command.** `tsune start` runs Tsune on one machine, and needs no settings file.
- **The terminal first.** `tsune` opens the inbox, one list of what needs you. You approve or deny at a gate there,
  and open a pull request with one key. The web app stays.
- **A command for each action.** Each action on a job is a command that can print JSON. A script or an agent can
  then do what a person can do.
- **Any agent.** Claude Code, Codex, Antigravity, Pi or any other command. Each agent has a small
  adapter that takes the prompt and runs headless. Tsune is not an agent.
- **Any host.** A runner is a small daemon on a laptop, a VM or Kubernetes. It asks the control
  plane for work, so it needs no inbound route. Runners on several machines work today.
- **Any trigger.** A job starts from a command, the web app, a schedule, an issue, or a call of the run API. You can
  revoke each token that starts a job.
- **Parts, not a fixed workflow.** Tsune gives steps, agents, gates, triggers, events and an API. One pipeline,
  `default`, is built in. Other pipelines are [recipes](docs/recipes.md) in the docs.
- **Only your changes in your folder.** The defaults are in the program. Your folder holds only the files that you
  change, and `tsune setup show` says what is in effect and where it comes from.
- **Safe by default.** On a local runner, a step runs in a sandbox by default. The sandbox closes the controls of
  Tsune to the step, apart from [some gaps](docs/runner-security.md#the-local-sandbox), above all on macOS.
  [Security](SECURITY.md#runners) says what each runner stops. Safety is the one place
  where Tsune has a firm opinion. You can still change each default.

[The documentation](docs/README.md) describes each part.

## Design rules

These rules hold today.

- **A pipeline is a straight list of steps.** Steps run in order in one workspace, and the first
  step that fails ends the run. A pipeline has no loops, branches or parallel steps. A `gate` step
  can pause between steps for human approval. A `trigger` step or an `on_merge` rule can start a
  downstream pipeline as a linked child job.
- **Headless runs.** A step never stops to ask a question. An agent does the work, lists its
  assumptions, and ends with a result that a person reviews.
- **People decide when jobs merge.** Every project starts in observe mode, where a person merges.
  Branch protection and the permissions of the GitHub token are the real limits on a step.
- **Narrow credentials.** With a GitHub App, each run gets GitHub tokens for its own repository
  that expire after an hour. The model keys that you list stay in the proxy of the runner.
- **No rule comes from the workspace of a job.** An agent writes there. So Tsune takes the checks and the merge
  policy from the forge or from your folder.
- **Every interface uses the API.** The terminal interface, the web app and the commands for jobs call the same
  API, and hold no rules of their own.
- **Simple over clever.** Fewer settings, fewer pipelines, short docs.

## Out of scope

- An agent. Adapters run agents that already exist.
- A hosted service of ours, an account with us or a relay.
- A visual workflow editor, or a general workflow engine.
- A tracker or a code host.
- A terminal. Tsune needs no special one.

## The plan

Each point in this list is still to come.

- **The rest of the first version.** [#844](https://github.com/LeonBerner/tsune/issues/844) has the parts. One of
  them is a skill, which Tsune installs, that tells an agent how to use the commands.
- **A small promise.** A later decision names the small surface that Tsune keeps stable. The candidates are the
  commands that print JSON, their exit codes and a revision of the API.
- **The new look.** [#913](https://github.com/LeonBerner/tsune/issues/913) has
  the parts. The README and the landing page change with them.
- **Two weeks of use.** What they show decides the order of the rest.
- **The same program on each machine.** Later each machine runs the same program, and one of them
  has the main role. The first version targets one machine, and its design keeps more possible.
- **Ideas for later.** Each one has an issue with the label `later`. Among them are a plan that
  splits into small jobs, separate agents for separate roles in one job, scripts, and the phone.

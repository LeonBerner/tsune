# Agents and skills

An agent is a file in `~/.tsune/agents/` that tells a harness how to run a model. It names the
harness, the model, how hard the model thinks and what to tell it. A step runs an agent with
`agent:` or with `tsune agent <name>`. Skills in `~/.tsune/skills/` tell an agent how to work, in
any harness. A step names the skills of its agents. `server.factory` can name
[another directory](factory.md#a-directory-that-you-name) for both.

These files are yours, and they count for all repositories. A repository can
[bring agents and skills of its own](repository-files.md) in its `.tsune/`.

## Write an agent

1. Make sure that the harness is installed and signed in on each runner.
2. Write the agent file, `~/.tsune/agents/<name>.md`, with front matter and a prompt:

   ```markdown
   ---
   harness: codex        # agy, claude, codex, pi or acp
   model: gpt-5-codex    # optional; the harness's default otherwise
   effort: high          # optional; how hard the model thinks
   command: /opt/codex   # optional; the program to run, if it is not on PATH. acp needs one
   ---
   Review the change on this branch...
   ```

3. Name the agent in a step of a pipeline, with `agent: <name>`.
4. Run `tsune reload`.

To use a different agent for a step, change `harness` in its file. To change what a step asks
for, edit its prompt.

A separate review step finds the most when a different model family reviews the change than
the one that wrote it. [`cross-model-review.yaml`](../examples/pipelines/cross-model-review.yaml)
adds such a step. If Codex or agy is on your runners, set `harness: codex` or `harness: agy` on
the `review` step.

## Set the effort and an advisor

`effort:` says how hard the model thinks. `advisor:` names a second model, usually a stronger
one, that the agent can ask while it works. A mechanical step can run at `low`. A step that
decides something can run at `high` with an advisor.

1. Set `effort:` and, for `claude`, `advisor:` in the agent file:

   ```markdown
   ---
   harness: claude
   model: sonnet
   effort: high
   advisor: opus
   ---
   ```

2. Run `tsune reload`.

A pipeline, a step or a job can
[override](pipelines.md#overrides) both
settings, as it can the model. [Effort levels](#effort-levels) lists the levels for each harness.

## Run any agent that speaks ACP

`harness: acp` runs a coding agent that Tsune has no code for, if it speaks the
[Agent Client Protocol](https://agentclientprotocol.com) (ACP). The example uses OpenCode.

1. Install the program on the runner, and list it under
   [`acp:`](runners.md#which-jobs-a-runner-takes) in `runner.yaml`.
2. Give the program a key or a login on the runner, as
   [Sign-in for an ACP agent](#sign-in-for-an-acp-agent) says.
3. Write the agent file. Set `command:` to the program, then the arguments that make it speak
   ACP:

   ```markdown
   ---
   harness: acp
   command: opencode acp
   model: anthropic/claude-sonnet-4-5
   ---
   Review the change on this branch...
   ```

4. Run `tsune reload`.

### Sign-in for an ACP agent

Tsune never signs an agent in. An agent that needs a sign-in fails the step with `sign in to
<program> on the runner, or set its key in the runner's env`. Give it one of these:

- **A key.** Set the API key of the agent in the environment of the runner. Name the key in
  `env:` in `runner.yaml`, or in `docker.env` for a Docker runner.
- **The login of the runner.** Sign the program in on the runner, as the user of the runner, and
  set `login: true`. A sandboxed run gets a private home with only the login files of Codex and
  Pi. Add the folder below your home where the program keeps its login to `login.copy`.
  [Login mode](credentials.md#login-mode) says more.

## Add a skill

1. Make a folder in `~/.tsune/skills/` with a `SKILL.md`, and any files that it links to, at any
   depth:

   ```markdown
   ---
   name: core            # the folder's name
   description: Use at the start of any task that changes, reviews or explains code...
   ---
   Read this file first...
   ```

2. Name the skill in each step whose agents must follow it, with `skills: [<name>]`. A skill that no
   step names has no effect.
3. Run `tsune reload`. If a skill is broken, the factory does not load, and the error names the
   skill:

   ```text
   skill core: playbooks/bug-fix.md:12 links to ../nope.md, which is not in skills/: fix the link or add the file
   ```

[Broken skills](#broken-skills) lists what breaks a skill.

## Use our way of working

The built-in agents do not say how to plan, test or design, because that is your choice and the choice of the
repository. The template [`templates/playbooks/`](../templates/playbooks) has our own way of working. The `tsune`
program does not hold it, so you copy it:

1. If `~/.tsune` has links, look at them first, such as with `find ~/.tsune -type l`. Some versions of `cp` write new
   files to the place that a link leads to, and others print an error.
2. Run this command. It needs the network and `git`:

   ```sh
   new=$(mktemp -d)
   git clone -q --depth 1 https://github.com/LeonBerner/tsune "$new" &&
     mkdir -p -m 700 ~/.tsune &&
     cp -Rnv "$new/templates/playbooks/." ~/.tsune
   rm -rf "$new"
   ```

3. If you already have your own `agents/implement.md` or `agents/publish.md`, the command keeps it. Put the prompt of
   the template under your own front matter. A prompt that does not name `core` does not follow it.
4. If you have pipelines of your own with a step that starts `implement`, add `skills: [core]` to that step.
   A pipeline that inherits the step from `default` needs no change.
5. Run `tsune setup check`, then `tsune reload`.

The command never replaces a file of yours, also not through a link. It prints a line with `->` for each file that it
copies, so a file without such a line was there before. On macOS, it also prints `not overwritten` for that file. On
Linux, `cp` can print a warning about `-n`, which is harmless.

If the clone fails, the command copies nothing. If `cp` stops in the middle of a file, a second run keeps the broken
file, so delete that file and run the command again.

In two cases, change the command first:

- **A released version of Tsune.** Add `--branch v<version>` after `--depth 1`, with the version that `tsune version`
  prints. The template then fits your program. No release exists yet.
- **Another [factory directory](factory.md#a-directory-that-you-name).** Put it in place of `~/.tsune` in both lines.

The template has these parts:

| Part | What it does |
| --- | --- |
| `skills/core/` | The [router](#how-agents-use-skills), with its playbooks and principles |
| `agents/implement.md` | Replaces the built-in agent. It follows the router and a playbook, makes one commit for each piece of a plan, and reads its own diff |
| `agents/publish.md` | Replaces the built-in agent. It also shows the pieces of the plan and the verdict of a review in the pull request |
| `pipelines/default.yaml` | The built-in pipeline, but the step `implement` names the skill `core` |
| `agents/review.md` | For review pipelines that you add, such as `cross-model-review.yaml`. It reviews the branch in the review mode of the router, without changes, and runs the checks. It writes `review.json`: a verdict of `accepted`, `revision_needed` or `human_decision_needed`, and findings marked unambiguous or not. A repeat review checks what [earlier reviews](pr-steward.md#repeat-reviews) found |
| `agents/revise.md` | For review pipelines that you add. It fixes the unambiguous findings and marks them addressed, or gives a reason for each one it leaves |
| `scripts/review.sh` | Runs `review`, and fails if it writes no verdict |
| `scripts/revise.sh` | Runs `revise` only when the verdict is `revision_needed`, and then runs `review` again |

A pipeline that names an agent or a skill of the template does not load without it. The error names what is missing,
such as `agent "review" is not in agents/`.

The copies are your files, so an update of Tsune does not change them.

## Agent file fields

| Field | Required | What it sets |
| --- | --- | --- |
| `harness` | Yes | The harness that runs the agent: `agy`, `claude`, `codex`, `pi` or `acp` |
| `model` | No | The model to ask for. Without it, the harness uses its default |
| `effort` | No | How hard the model thinks. [Effort levels](#effort-levels) lists the levels |
| `advisor` | No | A second model that the agent can ask while it works. Only `claude` has one |
| `command` | For `acp` | The program to run, if it is not on `PATH`. For `acp`, the program and its arguments, split on spaces with no shell |

## Harnesses

Each harness must be installed and signed in on the runner.

| Harness | Runs |
| --- | --- |
| `claude` | `claude --print --output-format stream-json`, with the system prompt added to the one of Claude Code. [Claude Code through ACP](#claude-code-through-acp) says when the adapter runs it instead |
| `codex` | `codex exec --json`, with the system prompt first in the message, because Codex takes no separate one. Codex reports tokens but no cost |
| `pi` | `pi --print --mode json --no-session`, with the system prompt added to the one of Pi |
| `agy` | The Antigravity CLI of Google: `agy --print <prompt> --output-format stream-json --dangerously-skip-permissions`. The system prompt comes first in the prompt, because agy takes no separate one. It runs Gemini models such as `gemini-4-neon-high`. agy reports tokens but no cost |
| `acp` | Any agent that speaks the Agent Client Protocol, through the same client as the adapter of Claude Code. It runs the program and arguments that `command:` names, with the system prompt first in the prompt. [An agent through ACP](#an-agent-through-acp) says how Tsune runs it |

## Effort levels

| Harness | `effort` | Passed as | `advisor` |
| --- | --- | --- | --- |
| `claude` | `low`, `medium`, `high`, `xhigh`, `max` | `--effort` | yes, as `--advisor` |
| `codex` | `low`, `medium`, `high`, `xhigh`, `max`, `ultra` | `-c model_reasoning_effort=` | no |
| `pi` | `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max` | `--thinking` | no |
| `agy` | none | | no |
| `acp` | what the agent offers | the session's `thought_level` option | no |

## Shipped agents

These agents are built into the `tsune` program. To change one, copy it into the factory with
[`tsune setup eject`](factory.md#change-a-built-in-file), such as `tsune setup eject agents/publish.md`.

| Agent | What it does |
| --- | --- |
| `implement` | Does what the request asks for, runs the checks of the repository and commits. It names no skill. If the request is not clear enough to start, or wants an answer, it changes nothing and writes `result.md`. For a change that a person sees, it writes [`screenshots.json`](step-reference.md#screenshots). It never pushes, opens a pull request or merges |
| `fix-checks` | Fixes the [repository checks](checks.md#repository-checks) that failed, from their output in `checks.json`, and commits. `scripts/check.sh` runs it at most once, and only when a check failed. The script then runs the checks again |
| `publish` | Writes the title of the pull request to `pr-title.txt`, in the form the repository asks for. It writes the body to `pr-body.md`: a summary, testing, what nobody checked, and assumptions. Its token only reads. [The publish step](#the-publish-step) says what the script around it does |
| `merge-gate` | Judges the final diff against `.tsune/merge-policy.md` of the default branch, or `prompts/merge-policy.md` when that branch has none. It changes no file and has no forge credentials. It writes `merge-gate.json`: `approve` with `low` risk, or `human_review`. `scripts/merge-gate.sh` gets the commits to compare from the forge. It skips a branch whose review was not accepted, or with no commits beyond the base branch |

## How it works

### The system prompt

`tsune agent <name>` gives the agent a system prompt in four parts, in this order:

- Where the agent works: the repository, the branch, the control directory and, when it has one,
  its [home repository](home-repository.md#what-an-agent-is-told-of-the-home).
- `prompts/rules.md`, if there is one.
- The text of the [skills](#how-agents-use-skills) that the step names, and a list of the skills of the
  home repository.
- The prompt of the agent file.

The prompt of the job is the work. `tsune agent` runs the harness headless with every
permission, and prints the progress of the agent as it goes. It records the tokens and the cost
that the harness reports. The step fails when the agent exits with a status other than zero.

### Context tokens

`tsune agent` also records the context tokens of the agent. That is an estimate, at four bytes
a token, of what Tsune gives the agent before its task:

- the system prompt, with the text of the skills
- the `CLAUDE.md` and `AGENTS.md` at the root of the repository, which the rules tell the agent
  to follow, and those of the home repository

A `CLAUDE.md` that links to `AGENTS.md` counts once. Docs that an agent opens by itself do not
count. The job page shows the context tokens of each run. `tsune.v1.InsightsService/GetStats` gives them for all
runs of a time range, in `context`, so you can see there if your rules and skills grow. The page Insights does not
show them. The number is an estimate, because a harness counts tokens its own way and
adds its own instructions.

### What the web app shows

The web app shows which agent runs each step, with its harness, model, effort and advisor. It
shows them on the New job form, on the job page and on Home for the jobs on the line. Tsune
reads them from the `agent:` of the step, or from `tsune agent <name>` in its command or in a
script from `scripts/` that it runs. After a step runs, the web app shows what actually ran,
which `tsune agent` records.

### Claude Code through ACP

Claude Code can run through the adapter `claude-agent-acp`, over the Agent Client Protocol (ACP).
It does so when the adapter is on the `PATH` of the runner and the agent file sets no
`command:`. Tsune then sets the model, the effort and the advisor. It approves each permission
request once, and reads messages, tool calls, tokens and cost as typed updates. The log and the
recorded usage look the same either way.

### Effort and advisor

- **The model has the last word.** The levels that work depend on the model. Through ACP,
  including the adapter of Claude Code, the step fails when the agent offers no effort for its
  model, or not that level.
- **The environment of a runner can win.** Claude Code ignores the effort that Tsune asks for
  when `CLAUDE_CODE_EFFORT_LEVEL` is set. The log of the step then starts
  `effort high is overridden by CLAUDE_CODE_EFFORT_LEVEL=low in the runner's environment`.
- **Claude Code checks the advisor.** It exits with an error when the model cannot have an
  advisor, or the named model cannot be one. It does not use an advisor that is weaker than the
  model. The [advisor docs](https://code.claude.com/docs/en/advisor) list the pairs.
- **An advisor needs the right provider.** It needs the Anthropic API, Claude Platform on AWS or
  Claude Models on Google Cloud. It does not work on Bedrock, the Agent Platform of Google Cloud
  or Foundry. `DISABLE_TELEMETRY` and `CLAUDE_CODE_DISABLE_ADVISOR_TOOL=1` turn it off. Its
  tokens cost what its own model costs.
- **The adapter must be new enough.** `claude-agent-acp` before 0.97.0 fails a turn that asks its
  advisor. A step whose agent has an advisor fails at once on an older adapter.

### An agent through ACP

- **Its harness is its program.** After Tsune reads the file, the harness of the agent is
  `acp:` and the name of the program, here `acp:opencode`. The job page, `usage.json` and
  Insights show it as `opencode (ACP)`. Its log starts `opencode (ACP) started with <model>`.
- **Runner.** A run goes only to a runner that lists `opencode` under `acp:` and finds the
  program.
- **Model.** `model:` sets the model option of the agent. If the agent offers no choice of model,
  the step fails when the file names one. With no model in the file, the agent runs its own
  default. The step records the model that the agent says it runs.
- **Effort.** `effort:` sets the option of the agent for how hard the model thinks, its
  `thought_level`. It can be any level that the agent offers. If the agent offers none, the step
  fails when the file names one.
- **Permissions.** The agent runs headless. Tsune allows each call that it asks about once, and
  allows it always only when the agent offers nothing else. Tsune never rejects a call. It picks
  no mode, because each agent names its own. An agent that needs a flag to skip its prompts takes
  it in `command:`.
- **Tools.** The agent uses its own tools. Tsune offers it no files and no terminal of its own.
  When a turn fails after the agent asked for them, the error of the step names what it asked
  for.
- **Cost.** The step records the tokens that the agent reports, and the cost when it reports
  one. When it reports no cost, the last line of the log ends `cost unknown`. The step then gets
  a price from [`prices.yaml`](budgets.md#prices) when the file has the model. With no price, the
  job page and Insights show the cost as not reported, never as $0. The same holds for tokens at a cost of 0.
- **Stopping.** A step that is cancelled or times out asks the agent to cancel its turn. Tsune
  stops the process five seconds later if it still runs.
- **Overrides.** A pipeline, a step or a job can switch an `acp` agent to another harness, which
  drops its command.

### How agents use skills

Tsune has no built-in skill, and the built-in pipeline names none. [Our template](#use-our-way-of-working) has one,
`core`. It is the router: it sends the agent to a playbook for the kind of work, and to the principles that apply.

The playbooks of the router cover work inside a step: bug fix, feature, refactoring,
performance, investigation, frontend, formal verification and writing a skill. Work that
pipeline steps do, such as a push or a merge, has no playbook. The `implement` agent
of the template follows the router and a playbook. Its `review` agent follows the review mode of the
router. A step that starts one of these two agents must name `core`.

No step of the template gives the router to the `merge-gate` and `publish` agents. The merge gate reads untrusted
input, and its narrow prompt is part of its safety.

The skills come from three places:

- **The factory.** A step names skills in `~/.tsune/skills/`, with `skills:`. `tsune agent`
  puts the full `SKILL.md` of each one in the system prompt, after `prompts/rules.md`, with the path of its
  folder. The agent opens the other files of the skill there when it needs them.
- **The repository of the job.** In a [work step](pipelines.md#work-part), a skill in the `.tsune/skills/` of the
  [repository](repository-files.md) wins over a skill of the factory with the same name. The agent gets it in the same
  way.
- **The home repository.** When the project has a
  [home repository](home-repository.md), `tsune agent` lists the skills in its `skills/`, `.agents/skills/` and
  `.claude/skills/`. Each entry has the name, the description and the full path of the `SKILL.md`. The agent
  opens a `SKILL.md` when its description fits the task. A folder that two of them link to is listed once.

Each harness gets the same text, because Codex, Pi and agy load no skills of their own.

If the step names a skill, the list leaves out a skill of the home with the same name. If two
skills in the home have one name, the first one in the order above wins.

`skills:` chooses instructions, and it is not a wall:

- An agent can read each file in the clone of the repository, also a skill that no step names.
- A run carries the skills that any step of its pipeline names, so an agent can find those of another step.
- Claude Code itself can load the skills of the login of the runner, if the sandbox is off or
  [`login.copy`](credentials.md#login-mode) has them.

A skill holds no rule of Tsune's own. Those rules go in `prompts/rules.md` and in the agent
files. For example, a skill can say to record a choice, and the rules say that each choice goes in
`assumptions.md`.

### The publish step

`scripts/publish.sh` first pushes the branch with `tsune push`. When the branch has no
commits beyond the base branch, the step ends there and the job is done with no change. Else it runs the
`publish` agent. It then opens the pull request as ready with `tsune pr open`,
which adds the screenshots that `screenshots.json` lists.

The `publish` agent reads the form of the title from the contributing guides of the repository,
its title checks and its recent commit subjects. A Conventional Commit is one such form. Its
token only reads, so it never pushes, opens or merges.

### The merge gate run and the merge step

The `merge-gate` agent and the `tsune merge` step run in the merge gate run of the job.
[Merging](merging.md#merge-gate-run) says how that run works and when the step merges.

## Limits

### Skills of a step

- The `SKILL.md` files of one step can have at most 64 KiB together. Some harnesses take the system prompt as one
  argument of a command, and Linux takes at most 128 KiB for one argument.
- The rest of that argument must fit too, and no check at the load counts it. This is `prompts/rules.md`, the
  prompt of the agent and the text about the home repository. For `agy`, it is also the prompt of the job.
- If the system cannot give such a long text to a program, the harness does not start. The error of the step has the
  size and the limit. On macOS, all arguments and variables of a program have at most 1 MiB together. Pi takes the
  prompt of the job as one more argument. Codex and an agent that speaks ACP have no such limit.
- A name that is not in `skills/` stops the load.
- A skill can link to a file of another skill. If no step of the pipeline names that other skill, the link
  loads, but the file is not in the run.

### Broken skills

The factory does not load when a skill is broken:

- a folder without a `SKILL.md`
- front matter without a `description`, or with a `name` that is not the name of the folder
- a relative link to a file that is not in `skills/`

A `README.md` beside the skill folders is not part of the factory. Any other file there stops the
load.

A broken skill in the home repository does not stop the factory. A skill is broken there when
its `SKILL.md` does not read, or names another folder. The step leaves the skill out, names it
with a warning in its output, and goes on. A mistake in one repository then does not stop the
jobs of every project.

### ACP agents

- Nothing can switch an agent to `acp`, because an override has no command to give.
- An agent that needs a sign-in fails the step until it has a key or a login. See
  [Sign-in for an ACP agent](#sign-in-for-an-acp-agent).

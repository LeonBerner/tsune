# Budgets and prices

A **budget** caps what a job may spend, in tokens, US dollars or both. A job that runs with nobody
watching, such as an automation's job or PR Steward's runs, then costs at most one budget. A
**daily budget** caps what many jobs spend together in a UTC day. Prices let Tsune show a cost,
and hold a dollar cap, for an agent whose harness reports only tokens.

## Set a job budget

1. Add a `budget:` block to the pipeline, and a `budget:` to any step that needs its own cap:

   ```yaml
   # pipelines/ours.yaml
   description: Run the default steps with a budget.
   extends: default
   budget:
     tokens: 2000000     # every agent's input and output tokens
     usd: 10             # what the agents cost
   steps:
     - name: implement
       budget: { tokens: 500000 }   # this step, in one run
   ```

2. If the budget has only `usd`, check that each agent's cost is known. Its harness must report
   a cost, or `~/.tsune/prices.yaml` must price its model, as [Price a model](#price-a-model) says.
3. Run `tsune reload`.

An [automation](automations.md)'s `budget:` caps each job that it starts in place of the
pipeline's, unit by unit. A unit that it leaves out keeps the pipeline's.

## Set a daily budget

1. For a project that `config.yaml` lists, set `daily_budget` under
   [`projects`](configuration.md#control-plane-configyaml), such as `daily_budget: { usd: 50 }`.
   For a project added in the web app, set it on Settings → Projects.
2. For an automation, set `daily_budget:` in its file, or set it on the Automations page.
3. If you changed a file, run `tsune reload`.

## Price a model

Claude Code and Pi report what an agent cost, for each model that they have a price for. Codex and agy report only the
tokens. An [`acp` agent](agents-and-skills.md#run-any-agent-that-speaks-acp) reports a cost only if its
adapter does.

1. Add the model to `~/.tsune/prices.yaml`, under the model name that its harness reports:

   ```yaml
   # US dollars per million tokens, by the model name the harness reports.
   # A model left out has no price, so its cost stays unknown.
   prices:
     - model: gpt-5.2-codex
       input: 1.25
       cached_input: 0.125   # optional, defaults to input
       output: 10.00
   ```

   For a free or a local model, set `input` and `output` to 0. Its cost is then known, if
   the harness reports its tokens.

2. Run `tsune reload`. The job page and Insights then show the priced cost like any other.

## Run an over-budget job again

Run the job again with a higher budget, from the step that went over:

```sh
tsune job rerun j_5be2d863b6ca1daf --from implement --budget-tokens 4000000 --budget-usd 20
```

The new budget replaces the one that the job has, also for its later runs. If you give only one of the two flags, the
limit of the pipeline holds for the other unit, if it has one. You can also use the command for an ended job that is not
over its budget.

In the web app, choose **Run again** on the job page or on Home. Tsune offers twice the cap that the job hit.

A step's own budget comes from the pipeline, so only a change there raises it. Run again on a job
that a daily budget stopped offers no higher budget. The job's own budget was not the one spent.
Raise the daily budget, or wait for the next UTC day, and the job can run again.

## Budget settings

| Setting | Where | What it caps |
| --- | --- | --- |
| `budget:` | A pipeline | Everything the job's runs spend |
| `budget:` | A step | That step, in each run |
| `budget:` | An automation | Each job it starts, in place of the pipeline's budget |
| `daily_budget` | A project in `config.yaml`, or on Settings → Projects | Every run of the project's jobs in a UTC day |
| `daily_budget:` | An automation's file, or the Automations page | Every run of the automation's jobs in a UTC day |

Each takes `tokens`, `usd` or both. `tokens` counts every agent's input and output tokens. `usd`
counts what the agents cost.

## Price fields

| Field | Value |
| --- | --- |
| `model` | The model name that the harness reports |
| `input` | US dollars per million input tokens |
| `cached_input` | US dollars per million input tokens read from the provider's cache. Optional, and defaults to `input` |
| `output` | US dollars per million output tokens |

A model priced twice, a price below zero, or a row with no `input` or `output` stops the factory
from loading.

## How it works

### Job budgets

A pipeline's budget counts what the job spends from when it was created. When a person replies to
the job or runs it again, the count starts again. Retries and PR Steward's runs spend from the same
budget. A gate or a trigger runs no agent, so it takes no budget. A pipeline that `extends` another
inherits its budget, and each unit that it sets replaces the base's. A step that overrides a base
step inherits that step's budget the same way.

Before each step, the runner sets `TSUNE_BUDGET` to what the step may still spend. That is the
smaller of the step's budget and what is left of the job's. `tsune agent` stops an agent as soon as
its running total passes that, and prints `Stopped: over budget (2.1M tokens of 2M tokens)`.
How soon an agent stops depends on what its harness reports during a turn:

- Pi reports its tokens and its cost after each message, so it stops in the middle of a turn.
- Claude Code reports its tokens after each message, and its cost at the end of a turn. For a cap in dollars,
  `prices.yaml` can price the messages before that.
- An `acp` agent, and Claude Code through `claude-agent-acp`, can report only the cost during a turn. The tokens come at
  its end.
- Codex and agy report at the end of a turn.

If the report comes at the end of a turn, a step can go over its cap by one turn.

After each step, the runner adds up what the step spent. A step past either cap fails the run
there, even when its command succeeded. The runner saves the workspace, as for any failed step. The
job fails as over budget and never [retries](pipelines.md#retries). Its log and Home say what it
spent against which cap, such as `Over budget: implement spent 2.1M tokens of the job's 2M tokens.`

A job whose budget is already spent fails before its next run starts.

### Daily budgets

A daily budget counts in a UTC day, the day that Insights counts by. A run counts once it ends,
toward the day that it ended in. Every run of a project's jobs counts toward the project's daily
budget. Every run of an automation's jobs counts toward the automation's.

Before a run starts, the control plane adds up what the day's runs spent. A run that would start at
or past either cap does not start, and its job fails as over budget:
`Over budget: the project has spent $20.40 of its daily $20.00 today (UTC), so the run did not start.`

### Prices

When an agent ends with no cost of its own, `tsune agent` prices its tokens. It looks up the model
that its harness said it used, then the model that the agent asked for. It prices the input tokens
read from the provider's cache at `cached_input`, the rest of the input at `input`, and the output
at `output`. A cost above 0 that the harness reported always stands, and the table never changes it.
The step log's last line still says what the agent itself reported.

Claude Code, Pi and an `acp` agent can report a cost of 0 for a model that they have no price for. So tokens with a
total cost of 0 are an unknown cost, and `prices.yaml` applies. A cap in dollars then counts that price. If the total is
above 0, it stands. An `acp` agent that reports a cost of 0 and no tokens also has an unknown cost.

Prices are part of the factory that a run keeps when it is queued. A reload never reprices a run
that waits.

### The shared budget of the work steps

No job uses this yet. A repository can give the steps of the [work part](pipelines.md#work-part). In each run, these
steps together get at most what your own work steps have together. This holds for tokens, for dollars and for the time.
A step that goes past the shared budget fails the run, and the job says so:
`Over budget: the work steps spent $5.50 of the $5.00 that they have together in a run, and implement went past it.`

To raise it, raise the `budget:` of your own work steps in the pipeline. A higher budget of the job does not change it.

## Limits

- A dollar cap holds only an agent whose cost is known. `tsune agent` refuses to start an agent
  under a dollars-only budget when its harness reports no cost and
  [`prices.yaml`](#price-fields) has no price for its model. Price the model or add `tokens`.
- If the agent or the step comes from the repository, `tokens` beside the dollars is not enough. The agent starts only
  when its harness can report a cost or its model has a price. If its cost is still unknown at the end, the step fails.
  Pi stops at its first report with an unknown cost. The other harnesses can finish their work before the step fails.
- `prices.yaml` can price only an agent that reports its input and output tokens apart. If an `acp` agent reports only
  their sum and no cost above 0, its cost stays unknown, also for a free model. Under a cap in dollars, this agent then
  fails in a step of a repository.
- For your own agents, an unknown cost stops and fails nothing. The cap in dollars then does not count that agent.
- A cap acts on what the harness reports, and `usage.json` sits in a directory that a step can
  write. A budget stops runaway cost, not an agent that forges its own usage.
- Codex and agy can go over a cap by one turn. An `acp` agent, and Claude Code through `claude-agent-acp`, can do so for
  a cap in tokens.
- Runs that started before a daily cap was reached finish, so the day can end a run or two past it.

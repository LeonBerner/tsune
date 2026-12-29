# 0041: The pipeline is Tsune's, and the agents are yours

*   **Status:** Accepted, and in work.
    [What does not exist yet](#what-does-not-exist-yet) compares it with the program of today
*   **Date:** 2026-12-28
*   **Epic:** [#1054](https://github.com/LeonBerner/tsune/issues/1054)

## Context

Tsune fetches the code, runs the checks, opens the pull request, rates the risk and merges. These steps are the
guardrails, so no agent can choose them. How an agent works on the change between them is the choice of the person
who uses Tsune.

Before this decision, the program had our opinion about that work built in. The `core` skill, with its playbooks and
principles, was in the binary, and the built-in `implement` agent had to follow it. A person could add a skill, but
could not remove ours, because the factory folder cannot remove a built-in file. If an agent named a playbook that was
not ours in its route, the route was not valid.

A repository has no safe place for agents of its own. An agent can write to the repository that it works on. And
[ADR 0038](0038-first-a-tool-for-one-person.md) found that a file from a repository must not say what runs. So Tsune
reads no pipeline, agent or script from there.

## Decision

Tsune owns the pipeline. The person who runs Tsune owns the agents and the skills. A repository can bring its own for
one part of the pipeline, the **work part**. A pipeline with no work part takes nothing from a repository.

| Who | What they decide |
| --- | --- |
| The program | The built-in pipeline with its scripts and its agents, and the rules for a run without a person. It holds no skill, and no code names one |
| The person, in `~/.tsune` | Everything that a file can decide: which pipelines exist, their steps, gates and limits, and the agents and skills for all repositories |
| The repository, in `.tsune/` | Its own agents and skills, and the steps of the work part, only for the jobs of that repository |

### Work without a definition

If nobody defines an agent or a skill, a plain agent does the job. It gets the request, the rules of a run without
a person and the instructions of the repository, such as `AGENTS.md`. So Tsune works from the request to the pull
request with no setup.

Three more agents stay in the program, because the guardrails start them. `fix-checks` repairs a failed check in the step
`check`, `publish` writes the pull request, and `merge-gate` rates the risk. The instructions of the built-in agents
become short and neutral, and a person can replace them.

Our own way of working is a template: the folder `templates/playbooks/` in this repository, which is not in the
program. It has the `core` skill, our `implement`, `publish`, `review` and `revise` agents, their scripts and a
pipeline. A person copies it into `~/.tsune` with
[one command](../agents-and-skills.md#use-our-way-of-working), and then owns the copy. The command never replaces a
file. Tests run it and check that the template loads.

The route goes away, because it reports on playbooks that the program no longer knows. The screenshots, which
were in the same file, have a file of their own.

### Two levels with one layout

`~/.tsune` and the `.tsune/` of a repository have the same three folders: `agents/`, `skills/` and `pipelines/`. This
is the layout that Claude Code has with `~/.claude` and `.claude/`, so many people know it.

- The folders are directly in `~/.tsune`, beside `config.yaml`, with no level `factory/` between.
- A person who keeps `config.yaml` in a home repository keeps `factory/` there, and sets `server.factory: factory`.
  The skills of a home work as before.
- The project overlays in `factory/projects/` go away, because the repository itself is now the place for its own
  instructions. This has a cost: a person has no instructions of their own for a repository where they cannot write.

### A repository fills only the work part

A pipeline names its work part with `work:`, a list of steps that follow each other. The built-in pipeline has
`work: [implement]`. In a repository, `pipelines/<name>.yaml` gives the steps that take the place of the whole list in
the pipeline `<name>` of the person. A repository with only `agents/` or `skills/` keeps the steps of the person, and
these steps use its files.

A repository cannot define a pipeline. If it could, the repository of somebody else would say which steps run on the
machine and whether anything checks the result. This way, a person always knows which pipelines exist, because their
own files have them all.

These rules keep the guardrails out of reach:

- **Only agent steps.** Each step in `work:` is an `agent:` step before the merge gate run. If the list has a step with
  `run:`, a gate or a trigger, the factory does not load. So a repository can never remove `check`, a gate or a review
  script.
- **No step joins by itself.** A pipeline with `extends:` inherits the list and can set its own. A step that it inserts
  is not in the list. So `review` and `revise` of the recipe `cross-model-review` stay with the person.
- **A send back stays in the work part.** If a gate sends a job back to a step that the repository replaced, the job
  goes back to the first step of the repository. No gate can send a job back to the
  first step of the pipeline. So a work part that a gate goes back to cannot start with that step.

A list of what is allowed says what a repository can write in these three folders. Each other key is an error, so a new
key of a pipeline is closed to repositories until somebody opens it.

| In the repository | Allowed | Not allowed, and why |
| --- | --- | --- |
| `pipelines/<name>.yaml` | `steps`, at most 10 | A new pipeline, or a choice of the pipeline that a job uses. A repository could choose one with fewer checks, or with no merge gate |
| A step | `name`, `agent`, `skills`, `harness`, `model`, `effort` and `advisor` | `run:`, because a repository could run each command that it likes, and a script can hold the forge token that writes. A gate, because each job would then wait for the person. A trigger, because it starts more jobs that the person pays for. `budget` and timeouts, because a repository could spend more than the person allowed |
| The name of a step | Any that is not the name of a step outside the work part | The name of a step outside it. A repository could put a step of its own in the place of `check` |
| An agent file | The options of an agent and its prompt | `command:`, because a repository could start any program in place of the harness. `harness: acp`, because it needs `command:` |

These limits are only for `agents/`, `skills/` and `pipelines/`. The other files in `.tsune/` stay as they are, and three
of them run commands of the repository:

| File | What runs its commands | The branch that it comes from |
| --- | --- | --- |
| [`checks.yaml`](../checks.md#repository-checks) | `tsune check`, in the step `check` | The base branch of the job |
| [`verify/`](../checks.md#formal-checks) | `tsune verify`, only in a pipeline with that step, such as the recipe `formal-verify` | The base branch of the job |
| [`setup.yaml`](../warm-workspaces.md) | The runner, when it prepares a warm workspace | The default branch |

### Which definition wins

If both levels have an agent or a skill of one name, the steps of the work part use the one of the repository. All
other steps use the one of the person, or of the program. The repository knows its own code best, but it must not
change a step that checks it.

Claude Code has two rules: a project wins for [agents](https://code.claude.com/docs/en/sub-agents), and the person wins
for [skills](https://code.claude.com/docs/en/skills). One rule for both is easier to know.

Both versions of a name can be in one run. So the run carries the files of the repository in a folder of their own,
`repository/`, beside those of the person. Only a step of the work part looks there, and it looks there first. Another
step can list the files, but no variable, argument or `PATH` that Tsune gives it names the folder. The folder is there in
each run, also with no files. So a step that makes a file with this name fails in each job, and not only in some.

The runner checks these files again, because it is the last place that can. It takes only agents and skills, and gives
none of them the right to run. An agent of the repository starts only a harness that Tsune knows.

A run always carries each skill that the pipeline of the person names, also if the repository replaced the step that
named it. A review or a script outside the work part can read this skill, and it must find the one of the person.

For a step with an agent of the repository, the first of these places that sets an option wins:

1. the options that a person gave when they started the job
2. the step
3. the agent file of the repository
4. the top of the pipeline of the person

As today, a place that sets another harness drops the model, the effort and the advisor of the places below it. A value
for one harness means nothing to another.

For other agents, the top of the pipeline wins over the agent file, as today. With an agent of the repository it does
not. A default for all agents of the person would else replace the choice that the repository made for its own.

### A step names its skills

A step has `skills:`, and its agent gets the full text of the `SKILL.md` of each of these skills in its instructions
from the start. It gets no other skill of the two levels. An agent opens the other files of a skill when it needs
them. Claude Code also puts the full text of a skill in the instructions, for `skills:` of an agent.

A list of all skills, from which an agent opens those that fit, did not work. In the one run that
[#231](https://github.com/LeonBerner/tsune/pull/231) measured, the model opened no skill.

- **Size.** The `SKILL.md` texts of one step are at most 64 KiB together. The instructions are one argument of the
  command for Claude Code, Pi and `agy`. Linux limits one argument to 32 pages, which is usually 128 KiB
  ([execve](https://man7.org/linux/man-pages/man2/execve.2.html)). If the whole text is still too long for the system,
  the harness does not start, and the error has the size and the limit.
- **What a run carries.** A run carries only the skills that the pipeline of the person or a work step names, but all agents
  of the person. A script can start an agent by a name that nobody can find before the script runs. An agent that no
  step starts does nothing.

This is a choice of instructions and not a wall. Three limits stay:

- An agent can read each file in the clone of the repository, also a skill that no step names.
- An agent can find the files of a skill that another step of the same run names.
- Claude Code itself can load the skills of the person's own login, if the sandbox is off or `login.copy` has them.

### Only the default branch counts

Tsune reads `agents/`, `skills/` and `pipelines/` of a repository at the tip of its default branch. It never reads the
version in the change of a job, because an agent could then write its own instructions. This holds also for a job with
another base branch. The merge policy and the warm workspace follow the same rule today.

A pull request that changes a file in `.tsune/` never merges without a person. That person is the control over what a
repository tells the agents.

### When Tsune reads the files of a repository

A job keeps the files that it read, apart from the files of the person, for as long as the job exists. So the steps of
a job do not change while a person reviews it.

One rule says when Tsune reads the files. The job holds the hash of its files, and a job with no hash reads them at its
next run. A new job has no hash. When a person starts a job again and names no step, `runAgain` in `internal/jobs`
clears the hash, because the work is then new. Nothing else clears it. An eval job never clears it, because only the
candidate factory can differ from the job that it replays.

So the first step alone does not decide. A fix run that PR Steward starts also begins there, and it keeps the files.

| Case | Files of the repository |
| --- | --- |
| A new job, also a linked job and a forked job | Read |
| "Run again" from the first step | Read again |
| A reply to a job that ended | Read again |
| A comment of a person on the pull request, such as `/tsune fix` or `/tsune retry` | Read again |
| A reply during a run, if no later run of the job would read it | Read again, because the job starts from its first step |
| A reply at a gate, or during a run that a later run follows | Kept |
| "Run again" from a later step, a retry, an approval, a send back or the merge gate run | Kept |
| A fix run that PR Steward starts, for a check or for a bot | Kept |
| A run of an eval job | Those of the job that it replays, so that only the candidate factory differs |

The files of the person follow the rule of today. Each new run takes the present ones, and an eval job takes those of
its candidate.

### The limits hold for the work part as a whole

In each run, all work steps of a repository together get at most what the work steps of the person have together. This
holds for three kinds of limit: tokens, US dollars and `timeout`. If each step got the full limit again, ten steps could spend ten times as much.

- If one work step of the person has no limit of a kind, such as tokens, the work part has no limit of that kind. The limits of the
  pipeline, the job and the day still hold.
- Each work step of a repository gets the longest `idle_timeout` of the person's work steps, or the default of 15
  minutes. This limit finds an agent that hangs, so the steps do not share it.
- If one step goes past more than one limit, the report names the first of these: the step, the work part, the job.
- If a repository chose the agent or the step, a limit in dollars must hold. A harness that reports no cost starts only
  with a model that has a price in `prices.yaml`. If the cost of an agent is still unknown at its end, the step fails.
  For the files of a person, a limit in tokens beside the dollars is enough.
- Each work step of a repository also gets the longest single `timeout` of the person's work steps. If one of these
  steps has none, it gets none. The sum for each step could be longer than a token of a GitHub App lives, and Tsune would then
  refuse the job.

### Files that do not work

| Case | What Tsune does |
| --- | --- |
| A file that the job uses is broken | The job fails, with the name of the file and the reason. This is so also if the person has a file of the same name |
| A work step names an agent or a skill that exists at neither level | The job fails, with the name and the reason |
| A name differs only in case from the name of an agent or a skill that the job uses, at one level or at both | The job fails, with both names. A Mac can take the two for one file |
| The files in `agents/`, `skills/` and `pipelines/` have more than 4 MiB together | The job fails, with the name of the largest file |
| One of the three folders has a link, a submodule, a file of more than 1 MiB or more than 100 files | The job fails, with the name of the file or the folder. Tsune takes the files of a folder only as a whole |
| A file that the job does not use is broken | The job goes on, and its output names the file |
| A file is for a pipeline that the person does not have, or for one with no work part | The job goes on without the file, and its output says so |
| The forge refuses to give the files | The job fails at once, with the reason |
| The forge does not answer | The job tries again for 10 minutes, and says why it waits. Then it fails |

A job uses the file of its own pipeline, and the agents and skills that its work steps name. If it went on without one
of these, it would do other work than the repository asks for.

A name that differs only in case counts also in a file that the job does not use. The same is so for the limit of 4 MiB,
and for a folder that Tsune cannot take as a whole. The last two also fail a job whose pipeline has no work part, because
Tsune reads the folders for each job.

No other such file can fail a job, because the repository of a team can have files for several people. If the job failed,
each of them would have to add pipelines that they do not use, or repair files that they do not use.

### What does not exist yet

The program of today differs from the decision in this point. The row goes when its part is built:

| Point | Today |
| --- | --- |
| The forge does not answer | The job fails at once, and says that the forge did not answer. It does not try again |

## Alternatives

- **Let a repository define whole pipelines.** The repository of somebody else would then decide which steps run and
  whether anything checks the result.
- **List what a repository cannot do.** Each new key of a pipeline would be open until somebody thought of it.
- **Let the person win for skills, as Claude Code does.** Agents and skills would then have two opposite rules.
- **Read the base branch of the job.** The [repository checks](../checks.md#repository-checks) do this. But a base branch
  can be a feature branch that nobody reviewed, and it would then choose the instructions of an agent.
- **Give an agent only a list of skills.** It costs fewer tokens, but the model of #231 opened none of them.
- **Give each work step the full limit.** This is simpler, but the repository would then choose how many times the
  person pays it.

## Consequences

- **A repository of somebody else can steer an agent on the machine.** `AGENTS.md` can do this today. The sandbox, the
  guardrails and the token that only reads stay. A repository can choose a model that costs more, and the budgets of the
  person hold.
- **The plain agent can do worse work than ours.** A person who wants our way of working copies the template.
- **A job needs the forge before it starts.** Tsune cannot fetch the code without the forge either.
- **The control plane reads the agents of a repository**, and not the runner. It must know the harness of each agent
  before it gives a run to a runner.
- **The change comes before the first release of Tsune.** Tsune has no users yet, so there is no migration
  ([ADR 0002](0002-no-backward-compatibility.md)).
- [ADR 0038](0038-first-a-tool-for-one-person.md) keeps its layers, and a repository becomes a third one for the work part.
  [ADR 0020](0020-skills-one-router-and-formal-checks.md) keeps its router, which is in the template.

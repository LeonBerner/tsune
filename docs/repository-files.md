# Give a repository its own agents and skills

A repository can say how an agent works on it, with agents, skills and steps of its own in the folder `.tsune/`. The files
are beside the code, so each person who runs Tsune on the repository gets the same ones.

Tsune still fetches the code, runs the checks, opens the pull request and rates the risk. A repository changes only the
[work part](pipelines.md#work-part) of a pipeline, which is where an agent makes the change.

## Add an agent and a skill

This example gives a repository an agent, and a skill for its commit messages. It has three files, and it works in
any repository. If your repository has a rule for its commit messages, write that rule in the skill.

You need a Tsune that runs a job on this repository, as in the [quick start](quick-start.md). You also need a clone
of the repository, and the right to merge into its default branch.

1. In the clone, on the default branch, start a branch and make the folders:

   ```sh
   git switch -c repository-files
   mkdir -p .tsune/agents .tsune/pipelines .tsune/skills/commit-messages
   ```

2. Save this skill as `.tsune/skills/commit-messages/SKILL.md`. Its `name` must be the name of its folder:

   ```markdown
   ---
   name: commit-messages
   description: How this repository writes a commit message. Use it for each commit.
   ---
   Write each commit message in three parts, with an empty line between them:

   1. One line of at most 60 characters that says what the change does, such as `Add a retry to the upload`.
   2. Why the change is necessary, in one or two sentences.
   3. One line for each check that you ran, with its result, such as `Checked: make test, passed`. If you ran no
      check, write `Checked: nothing`, and the reason.
   ```

3. Save this agent as `.tsune/agents/developer.md`. If you use another [harness](agents-and-skills.md#harnesses) than
   Claude Code, name it in `harness`:

   ```markdown
   ---
   harness: claude
   ---
   Your step is the whole change. Do what the request asks for, and nothing more.

   - If the prompt has replies, the newest one says what to do now.
   - Run the tests of this repository, and fix what your change breaks.
   - Commit your work. Only commits get into the pull request.
   - Never push, open a pull request or merge. Later steps do that.
   - If you cannot start without an answer, change nothing, and write your question to result.md.
   ```

4. Save these steps as `.tsune/pipelines/default.yaml`. In a job on the pipeline `default`, they take the place of the
   step `implement`:

   ```yaml
   # .tsune/pipelines/default.yaml
   steps:
     - name: develop
       agent: developer
       skills: [commit-messages]
   ```

5. Check the files. You do not have to commit them first:

   ```console
   $ tsune setup check --repository .
   factory loads: 1 pipeline, 4 agents, 0 automations
   only the built-in files are in effect: /home/you/.tsune has no factory files

   The agents, skills and pipelines in /home/you/shop/.tsune, as they are on the disk now.
   A job reads them from the default branch, so a change counts after its merge.

   Pipeline default
     checkout                 your pipeline
     develop                  repository
       agent developer        repository
       skill commit-messages  repository
     check                    your pipeline
     publish                  your pipeline
     merge-gate               your pipeline
     merge                    your pipeline
     In each run, the steps of the repository share no limit
   ```

   The first two lines are about your own files, so yours can differ.
   [Check the files of a repository](factory.md#check-the-files-of-a-repository) explains the rest.

6. Commit the files, and push the branch:

   ```sh
   git add .tsune
   git commit -m "Give Tsune an agent and a skill for this repository"
   git push -u origin repository-files
   ```

7. On the forge, open a pull request for the branch, and merge it. Tsune reads the files only from the default branch.

## See that a job uses them

1. Start a job. Replace `owner/name` with your repository:

   ```sh
   tsune job start --repo owner/name "Add a section to the README that says how to report a bug"
   ```

2. Wait for the job. The answer of the last command has its ID:

   ```sh
   tsune job wait <job>
   ```

3. Show the job:

   ```console
   $ tsune job show <job>
   ...
   Runs, newest first
     run_bb2c2e763e685637b25080f7  succeeded  tsune/start  2026-12-29T15:21:44Z
     run_73ddd8a5edc7eb0491c2097f  succeeded  tsune/start  2026-12-29T15:21:41Z
   ```

   The first run, which is the last one in this list, made the change. The other one is the
   [merge gate run](merging.md#merge-gate-run).

4. Read what the step `develop` printed in the first run:

   ```console
   $ tsune job log <job> --run run_73ddd8a5edc7eb0491c2097f --step develop
   Claude Code started with <model>
   ▸ Edit README.md
   ▸ Run git commit -m "Say in the README how to report a bug"
   Finished after 3 turns in 4s, $0.02
   ```

   Your agent prints other lines, one for each message and action. Only the repository has a step with this name, so
   the output shows that the job used the steps of the repository.

5. Open the pull request of the job on the forge, and read the message of its commit. It has the three parts that the
   skill asks for, such as:

   ```text
   Say in the README how to report a bug

   A person who finds a bug did not know where to report it.

   Checked: nothing, because this repository has no tests
   ```

Tsune does not show which skills an agent got. The work itself shows whether the agent followed a skill, so give a skill
a result that you can see, such as the line `Checked:`. An agent can still ignore a skill. If a rule must always
hold, make it a [repository check](checks.md#repository-checks).

| If this happens | Do this |
| --- | --- |
| `tsune setup check` prints `a job would fail` | Correct the file that the line names |
| The job fails, and the reason names a file in `.tsune/` | Correct the file, merge the change, and start a new job |
| The first run has a step `implement`, and no step `develop` | Look if the files were on the default branch when the job started. Then compare the pipeline in `tsune job show <job>` with the name of the file in `.tsune/pipelines/`. They must be the same |

## What a repository can define

| File in `.tsune/` | What it can have | What it cannot have |
| --- | --- | --- |
| `skills/<name>/` | The same as [a skill of yours](agents-and-skills.md#add-a-skill) | |
| `agents/<name>.md` | A prompt, and `harness`, `model`, `effort` and `advisor` | `command`, and so also `harness: acp` |
| `pipelines/<name>.yaml` | `steps`, with 1 to 10 steps for the work part of your pipeline `<name>` | Each other [pipeline setting](pipelines.md#pipeline-settings), such as `work`, `timeout` and `budget` |
| A step in this file | `name`, `agent`, `skills`, `harness`, `model`, `effort` and `advisor` | `run`, `gate`, `trigger`, a timeout and a budget. The name of a step outside the work part |

In an agent file and in a pipeline file, each other key is an error, and a job that uses the file fails. A repository
also cannot do these things:

- add a pipeline, or choose the pipeline of a job
- change a step outside the work part, or the agents and skills of such a step
- raise a limit. The steps of a repository [share the limits](budgets.md#the-shared-budget-of-the-work-steps) of the steps
  that they replace

These rules are only for the three folders. Other files in `.tsune/` can name commands, such as `checks.yaml`.
[Files from a repository](factory.md#files-from-a-repository) lists them.

## How it works

### Which definition wins

- **Steps.** The steps of the repository take the place of the whole work part. If the repository has no file for the
  pipeline, your steps stay.
- **Agents and skills.** If you and the repository both have one of the same name, the work steps use the one of the
  repository. All other steps use yours, or the built-in one. A work step can also name an agent or a skill that only you
  have.
- **Harness, model, effort and advisor.** What you choose when you start the job wins over all files. Then the step
  counts, then the agent file of the repository, and last your pipeline. If your pipeline names a model but no harness,
  the model is for the harness of your work agents. An agent of the repository with another harness does not get it.
  [Overrides](pipelines.md#overrides) has the details.

### When Tsune reads the files

Tsune reads the files from the default branch for each new job, and the job keeps them.
[When a job reads the files of its repository](pipelines.md#when-a-job-reads-the-files-of-its-repository) says when it
reads them again, and which files stop a job.

### Trust

A person who can change the default branch chooses what the work steps do in your jobs, and which model you pay for. So
review a change of these files as you review code.

- Tsune never merges a pull request that changes a file in `.tsune/`. A person must merge it.
- If a job changes such a file, the default [push guard](push-guard.md) holds its push until you allow it.
- A job never takes these files from its own branch.
- Your sandbox, your limits and the steps outside the work part still hold.
  [What a repository can do in a run](pipelines.md#what-a-repository-can-do-in-a-run) has the gaps.
- If you do not trust a repository, start its jobs on a pipeline with `work: []`. It then takes no step, agent or skill
  from the repository. The step `check` still runs the commands in its [`checks.yaml`](checks.md#repository-checks).

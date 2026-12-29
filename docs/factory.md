# Factory files

The factory is the set of plain files that say how Tsune does work: pipelines, agents,
prompts, scripts, skills and automations. The `tsune` program has a built-in set of these files.
The factory directory is normally the directory of `config.yaml`, which is `~/.tsune`. It
needs only the files that you change or add. Tsune also works with none of them. `server.factory` in
`config.yaml` can [name another directory](#a-directory-that-you-name).

A file in the directory replaces the built-in file with the same path. To change what every job
does, change the files in the directory, then check them and reload the control plane.

```text
~/.tsune/
  pipelines/<name>.yaml     a list of steps
  agents/<name>.md          an agent: its harness, model, effort, advisor and prompt
  prompts/<name>.md         text every agent shares, such as rules.md
  scripts/<name>            shell scripts that steps run
  skills/<name>/SKILL.md    a skill: how an agent works, with the files it links to
  automations/<name>.md     YAML front matter and a prompt
  prices.yaml               what each model's tokens cost, for an agent that reports no cost
```

Keep what an agent is told in `agents/`, and shell in `scripts/`. Keep a pipeline to a short list
of steps that call them.

## See what is in effect

1. Run `tsune setup show`.
   It lists each file in effect, and where the file comes from.

   ```sh
   $ tsune setup show
   program           agents/implement.md
   folder (new)      pipelines/ours.yaml
   folder (changed)  prompts/merge-policy.md
   folder (equal)    prompts/rules.md
   ```

   This list is shortened. The [marks](#setup-commands) say how a file of your directory compares with
   the built-in one.
2. To read one file as it is in effect, run `tsune setup show <file>`, such as
   `tsune setup show prompts/merge-policy.md`.
3. To see how your files differ from the built-in ones, run `tsune setup diff`.
   Add a file to compare only that file.

The merge gate uses `prompts/merge-policy.md` only for a repository that has no
[`.tsune/merge-policy.md`](merging.md#choose-a-merge-policy) on its default branch.

## Change a built-in file

1. Run `tsune setup eject <file>`, such as `tsune setup eject prompts/merge-policy.md`.
   It copies the built-in file into the factory directory, and makes the folder of the file, such as `prompts/`.
2. Edit the copy.
3. [Check the factory](#check-the-factory), then run `tsune reload`.

The copy replaces the built-in file, so an update of Tsune does not change it. After an update, run
`tsune setup diff` to compare your files with the new built-in ones. To go back to the built-in file,
delete your file.

## Check the factory

Check the factory before each restart or reload, and in CI on each change to its files.

1. Run `tsune setup check`.

   ```sh
   $ tsune setup check
   factory loads: 2 pipelines, 4 agents, 0 automations
   2 files from /home/you/.tsune: replaces prompts/rules.md; adds pipelines/ours.yaml
   ```

   The first line counts the built-in files too. The second line says what the factory directory
   replaces and adds. `tsune start` and `tsune reload` write the same line to the log of the control
   plane.
2. If the factory does not load, fix each problem, and run the command again.
   Each problem starts on a line of its own, with the path of the file inside the factory. The
   command exits 1.
3. To check a `config.yaml` outside `~/.tsune`, add `--config <file>`.
4. To check another factory directory against that `config.yaml`, add `--dir <directory>`. In CI,
   use it to check the factory files of a pull request. The directory can hold
   [no other files](#names-that-stop-the-load) then.

The command also warns about each copy in the directory that is equal to the built-in file. Delete such a
copy to get updates of the file again. One more warning names all files and folders beside `config.yaml`
that [nothing reads](#names-beside-configyaml). A warning does not change the exit code.

The command loads `config.yaml` and the factory in the same way as `tsune start`. It needs no server,
no database and no network. It uses the built-in files of the `tsune` program that you run, and
`tsune reload` uses those of the control plane that runs. If you update Tsune, restart the control
plane, or the two can differ. `tsune eval start` also uses the built-in files of the program that you
run.

The web app shows the problems of a change to the factory on Pipelines, Agents, Automations
and Evals, before you press **Reload**.

## Check the files of a repository

A repository can bring agents, skills and the steps of the [work part](pipelines.md#work-part) in its `.tsune/`. Each
new job reads them from the default branch. [Give a repository its own agents and skills](repository-files.md) has an
example from the first file to the job. Check the files before you merge them.

1. In a clone of the repository, write the files in `.tsune/agents/`, `.tsune/skills/` and `.tsune/pipelines/`.
   [What a repository can define](repository-files.md#what-a-repository-can-define) says what they can have.
2. Run `tsune setup check --repository <clone>`. You do not need to commit the files first.

   ```sh
   $ tsune setup check --repository .
   factory loads: 1 pipeline, 4 agents, 0 automations
   only the built-in files are in effect: /home/you/.tsune does not exist

   The agents, skills and pipelines in /home/you/shop/.tsune, as they are on the disk now.
   A job reads them from the default branch, so a change counts after its merge.

   Pipeline default
     checkout           your pipeline
     write-tests        repository
       agent tester     repository
       skill testing    repository
     implement          repository
       agent implement  program
     check              your pipeline
     publish            your pipeline
     merge-gate         your pipeline
     merge              your pipeline
     In each run, the steps of the repository share no limit
   ```

3. If the command prints `a job would fail`, fix each problem, and run the command again.
   Each line names the pipeline, the file and the reason. The command exits 1.

The command shows each of your pipelines that has a work part, with the files of the clone:

- **A step** comes from `your pipeline` or from the `repository`.
- **An agent or a skill** of the work part comes from the `repository`, from your `folder` or from the `program`.
- **The limits** are what all steps of the repository have together in each run.
- **A note** names a file that does not count, such as a broken file that the job does not use. A note does not change
  the exit code.

`<clone>` can also be a folder inside the clone. The command leaves out each file that git ignores. It refuses what
Tsune does not read from a forge, such as a link, a submodule or a file of more than 1 MiB. Such a file
[stops each job](pipelines.md#when-a-job-reads-the-files-of-its-repository), so the command names it also if none of your
pipelines has a work part.

The command reads the disk and not the forge. If the forge does not answer when a job reads these files,
[the job waits up to 10 minutes](pipelines.md#when-a-job-reads-the-files-of-its-repository).

## Reload the factory

1. Run `tsune setup check`.
2. Run `tsune reload`.
   If the new factory is valid, the control plane uses it for each run queued after the reload.
   If it is not valid, the control plane keeps the factory that it has and reports the problem.
3. If `tsune reload` names a setting that
   [needs a restart](configuration.md#settings-that-need-a-restart), restart the control plane.

If you changed a step up to the last gate of a pipeline, its queued runs
[do not start](gates.md#when-the-pipeline-changes). Run each of their jobs again with
`tsune job rerun <job> --from <step>` and the step that its text names, which keeps the saved change. If the
text names no step, press **Run again**. It starts at the first step, without a saved change.

If the factory directory is in a git checkout, do not reload during a pull. Reload after it. A reload
during a pull can read some old files and some new ones.

A control plane that runs as separate processes, one for each role, cannot reload. Check its
factory, then restart it.

## Setup commands

These commands read the factory directory on the machine where you run them. They need no server and
no database. The directory is that of `config.yaml` in `~/.tsune`, or of the file that `--config` names. `server.factory`
in that file or `--dir <directory>` can name another one.

| Command | What it does | `--json` |
| --- | --- | --- |
| `tsune setup show [file]` | List the files in effect, or print one | Yes |
| `tsune setup diff [file]` | Show how your files differ from the built-in ones | Yes |
| `tsune setup check` | Load the factory, and print each problem. With `--repository <clone>`, also check [the files of a repository](#check-the-files-of-a-repository) | Yes |
| `tsune setup eject <file>` | Copy a built-in file into the directory | No |

`<file>` is the path in the factory directory, such as `agents/implement.md`.

| Mark | `origin` | `change` | Meaning |
| --- | --- | --- | --- |
| `program` | `program` | Not there | The built-in file |
| `folder (changed)` | `folder` | `changed` | Your file replaces a built-in file and differs from it |
| `folder (new)` | `folder` | `new` | Your file has no built-in file |
| `folder (equal)` | `folder` | `equal` | Your file is a copy of the built-in file, and gets no updates |

| Exit code | Meaning |
| --- | --- |
| 0 | The command did its work. For `diff`, this is so also when files differ |
| 1 | The factory has a problem that `check` finds, such as a file that does not parse or a wrong `default_pipeline` in `config.yaml`. Or a job would fail with the files that `--repository` names. Or `eject` could not read or write the directory |
| 2 | The command could not start: the name of a file is wrong, a directory or a `config.yaml` that you named does not exist, `--repository` names no clone, or `config.yaml` is not valid. Or `eject` refused to copy |

[Commands](commands.md#json) says how `--json` prints an error.

With `--json`, each command prints `folder`, as an absolute path, and `problems`. Each problem is a
text, and the list is empty when the factory loads. `show` and `diff` add `files`. Each file has
`path`, `origin` and `change`.

`show <file>` adds `content`, and `diff` adds `diff` for a changed file. `check` adds `warnings`, each
with a `path` and a `reason`. The reason is `equal` for a copy of a built-in file, and `unknown` for a name that
nothing reads.

`check --repository` adds `repository`, if the factory loads. It has `folder`, `problems` for files that Tsune does not
read, and `pipelines`. Each pipeline has these fields:

| Field | Value |
| --- | --- |
| `name` | The name of the pipeline |
| `problems` | Why a job would fail. If the list is not empty, `steps` and `notes` are empty |
| `notes` | The files that do not count, each with the reason |
| `steps` | The steps in their order. The `origin` of a step is `pipeline` or `repository`. A step of the work part also has its `agent` and its `skills`, each with a `name` and an `origin`: `repository`, `folder` or `program` |
| `limits` | Only if the repository has steps of its own: `tokens`, `usd` and `timeoutSeconds`. A limit that does not exist is not there |

JSON holds only UTF-8, so a byte that is not UTF-8 becomes the character U+FFFD. Without `--json`,
`show <file>` prints the exact bytes.

## Factory topics

| Topic | Page |
| --- | --- |
| Steps, inputs, retries and timeouts | [Pipelines](pipelines.md) |
| Gates | [Gates](gates.md) |
| Triggers and linked jobs | [Linked jobs](linked-jobs.md) |
| The commands, variables and files of a step | [Step reference](step-reference.md) |
| Pipelines to copy | [Pipeline recipes](recipes.md) |
| Agents, harnesses and skills | [Agents](agents-and-skills.md) |
| The agents, skills and steps that a repository brings | [Repository files](repository-files.md) |
| Jobs that start on a schedule or by hand | [Automations](automations.md) |
| The merge gate, merge policies and the tripwire | [Merging](merging.md) |
| The changes that Tsune holds before a push | [Push guard](push-guard.md) |
| Repository checks and formal checks | [Checks](checks.md) |
| Failed checks and review comments on an open pull request | [PR Steward](pr-steward.md) |
| Prices and budgets | [Budgets](budgets.md) |
| Workspaces that stay ready between jobs | [Warm workspaces](warm-workspaces.md) |
| Work across the projects of a home repository | [Home repository](home-repository.md) |

## How it works

### The built-in files and the directory

Tsune reads the built-in files, then lays the files of the factory directory over them:

- **A file with the path of a built-in file** replaces the whole built-in file. This is so for each
  kind of file, also for the agent of the merge gate and for `prompts/merge-policy.md`. A repository
  that has a merge policy of its own does not use that file. Tsune never merges two files line by
  line. A skill is a folder of files, so each file of a skill is replaced alone.
- **Any other factory file** is a new file beside the built-in ones. A new pipeline can name a
  built-in pipeline in `extends`. A file that replaces a built-in pipeline cannot extend the pipeline
  that it replaces.
- **A built-in file with no file in the directory** comes from the program. An update of Tsune can
  change it. The directory cannot remove a built-in file.

A copy of a built-in file counts as your file, even when nobody edited it. `tsune setup check` warns
about a copy that is equal to the built-in file. It cannot tell a copy of an older version from a file
that you edited, so `tsune setup diff` shows both as changed.

If `~/.tsune` does not exist or has no factory files, the built-in files are the whole factory. If
`server.factory`, `--dir` or `--factory` names a directory, it must exist.

### A directory that you name

`server.factory` can name another directory, such as `factory` beside `config.yaml` or a folder of a
repository. Tsune then reads factory files only there, and not beside `config.yaml`. In such a directory, each
[name that nothing reads](#names-that-stop-the-load) stops the load.

### Copies and terminals

`tsune setup eject` never replaces a file. It also refuses a file or a folder in the directory that is a
link, because the copy could then land in another place. The factory directory itself can be a link.

The copy gets its name only when it is complete. If something stops the command before that, a file whose
name starts with `.tsune-eject-` can stay. Tsune does not read it, and the next `eject` into the same
folder removes it. On a disk with no hard links, the copy has its name from the start.

A file can hold control characters that move the cursor or hide text. So `show` and `diff` print them as
text on a terminal, such as `\x1b`. A file or a pipe gets the exact bytes. `check` always prints them as
text.

### A factory that does not load

If the factory does not load, none of its files is in effect. `tsune setup show` and `diff` then print
each problem that `tsune setup check` finds, before the files. They still print the files that they can
read, so that you can find the mistake, and they exit with 1.

With `--dir`, `show`, `diff` and `eject` also work without a `config.yaml` in `~/.tsune`. `show` and
`diff` then cannot find a mistake that depends on it, such as a default pipeline that does not exist. `check`
uses the defaults in its place.

### Names that stop the load

A file with a wrong name would leave the built-in file in effect, such as the built-in merge policy.
So the factory does not load in these cases, and the error names each path:

- **A name that nothing reads** in a folder of the factory, such as `pipelines/default.yml`. In a directory that
  you name, this is also so at the top, such as for `prompt/rules.md` or a `docs/` folder.
- **A name with other characters.** In `scripts/`, `prompts/` and `skills/`, use only letters, digits, dots, `-` and `_`
  in each name. Start it with a letter or a digit, and never put two dots in a row. The name of an agent, a pipeline or
  an automation has no dot before its extension.
- **A name at the top that is right except for its case**, such as `Prompts/`.
- **Two paths that differ only in case**, such as `prompts/Rules.md` beside the built-in
  `prompts/rules.md`. On some disks, they are one file.
- **A file or a folder that Tsune cannot read.** Tsune never uses a built-in file in its place. The
  `skills/` directory cannot be a link or hold links.

Tsune leaves out these names, so you can keep them in the directory:

- a name with a dot at the start, such as `.git` or `.DS_Store`
- a `README.md` directly in the folder of a kind such as `agents/`. A `README.md` in a skill is a file
  of the skill
- at the top: `README` and `LICENSE` with any extension, `CODEOWNERS`, `AGENTS.md`, `CLAUDE.md` and `lost+found`,
  in any case

### Names beside `config.yaml`

The directory of `config.yaml` also holds files that are not of the factory. Tsune knows `config.yaml`,
`runner.yaml`, `state/` and each path that these two files name. If it finds another name, such as `notes/`
or `prompt/`, it still starts. `tsune start`, `tsune reload` and `tsune setup check` print one warning with all these
names, because one of them can be a mistake. If `runner.yaml` does not load, Tsune does not know the paths in it.

### Secrets and state stay outside

Each run gets the agents, prompts, scripts and skills of the factory. So Tsune refuses a setting that names a secret, a
database or the data of a runner where it reads factory files. The error names the setting and the folder. This is so
for:

- `config.yaml`, `runner.yaml` and `state/` themselves
- `server.tls_key` and `server.database`. For PostgreSQL, Tsune checks the files that `sslkey`, `passfile` and
  `servicefile` in the URL name, or `PGSSLKEY`, `PGPASSFILE` and `PGSERVICEFILE`
- `private_key_file` in `github.app`, and each word of `private_key_command` that is an absolute path. Put a script
  that prints the key outside the factory too. Tsune also finds the path in a word such as `--file=/home/me/app.pem`
- `data_directory`, `token_file`, `kubernetes.kubeconfig` and each `file` in `credentials` in `runner.yaml`
- the file of `--commands-token-file`. `tsune setup check` does not know this option, so only `tsune start` checks it

After a change of `config.yaml`, the paths that the running Tsune uses and the ones in the file both count, for
`tsune reload`, the factory page and an eval of the files on disk. If `config.yaml` does not load, the page and the eval
show no factory file.

In the default directory, this rule closes each folder of the factory, such as `skills/`. In a directory that you name, it
closes the whole directory, also a folder with a dot at the start.

A runner checks its paths against the factory of the `config.yaml` beside its `runner.yaml`, and of the one in `~/.tsune`.
If such a `config.yaml` does not load, the runner prints a warning and takes the folder of the file.

Tsune cannot see each secret. It does not find:

- a secret that no setting names, such as a key that you put in `scripts/`
- a hard link in the factory to a file with a secret
- a relative path or a shell line in `private_key_command`, or a word with two `=`, such as `-o=key=/home/me/app.pem`
- a file that changes between the check and the read. Only somebody who can write in the directory can do this
- a path in `sandbox.deny`. It closes the file to steps, but each run still gets a file that is in the factory
- a path in a `runner.yaml` that does not load, or that changed after the start. A restart finds it
- a path that only the running Tsune uses, for `tsune setup check` and `tsune eval start`. They read `config.yaml` as it is
  now
- a path in a `config.yaml` that does not load, for `tsune eval start --factory`. It prints a warning
- a path in the settings of another server on this machine, or of a runner whose settings are in another folder. That
  runner finds the path itself, as above, and the server does not
- a file that only another program knows, such as one that `KUBECONFIG` or a PostgreSQL service file names

### Files from a repository

Only the factory directory can replace a built-in file or add a factory file. Only a person can put that directory
under the control of a repository. The factory directory can be in a checkout of a repository. It can also be a link
into one, and so can a folder in it, such as `prompts/`. Whoever can change that checkout can then change the factory.

The repository that a job works on changes no factory file. These are the only files for Tsune that it can give:

| File | Where Tsune reads it | Why a change cannot use its own version |
| --- | --- | --- |
| [`.tsune/agents/`, `.tsune/skills/` and `.tsune/pipelines/`](repository-files.md) | The default branch | The control plane reads them from the forge, never from the change. They count only in the [work part](pipelines.md#work-part) |
| [`.tsune/checks.yaml`](checks.md#repository-checks) | The base branch of the job | `tsune check` never reads it from the change |
| [`.tsune/verify/`](checks.md#formal-checks) | The base branch of the job | `tsune verify` never reads it from the change |
| [`.tsune/setup.yaml`](warm-workspaces.md) | The default branch | The control plane reads it from the forge, never from the change |
| [`.tsune/merge-policy.md`](merging.md#choose-a-merge-policy) | The default branch | `merge-gate.sh` gets the commit of that branch from the forge, and the prompt of the `merge-gate` agent tells it to read the policy only there. No code enforces this for the agent |

The [tripwire](merging.md#tripwire-paths) sends each pull request that changes a file in `.tsune/` to a
person, also a file that is not in this table.

A [home repository](home-repository.md) can also give skills, from its default branch. A skill
of the factory that a step names wins over a skill of the home with the same name. The tripwire does not cover the
skills of a home.

### Loads and reloads

The control plane reads the factory when it starts. If the factory does not load, the start
stops: the process prints every problem and exits, and nothing else runs.

`tsune reload` reads the factory and `config.yaml` again, so a change to pipelines, agents,
prompts, scripts, skills, automations or a reloadable setting needs no restart. If the new
factory is not valid, the running control plane stays as it was.

Each run keeps the factory that it was queued with. A run that is queued or running when you
reload does not change.

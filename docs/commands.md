# Commands

`tsune` has one set of commands for a person, a script and an agent. A command that gives an answer can
print it as JSON, and its exit code says what to do next.

## Use a command in a script

1. Set `TSUNE_URL` and `TSUNE_TOKEN`, if the command calls a control plane on another machine.
   On the same machine, a command
   [finds the control plane itself](configuration.md#how-a-command-finds-the-control-plane) when that one
   runs from `~/.tsune`. For a control plane that runs from another directory, add
   `--config <directory>/config.yaml`.
2. Add `--json`, and read stdout.
3. Read the exit code. If it is not 0, read the last line of stderr. Only `tsune job wait` has
   [two more codes](#wait-for-a-job) for an answer, 8 and 9.

   ```console
   $ tsune eval report --json 9c1e
   {"error":{"code":"not_found","message":"there is no eval \"9c1e\"","exitCode":3}}
   $ echo $?
   3
   ```

A command with `--url` follows no redirect. So `TSUNE_URL` must be the final address, such as the one with
`https`.

## The terminal interface

`tsune` with no command, on a terminal, starts the terminal interface. It shows the jobs that need a person, one
at a time. The open job is at the top, with its steps and its question. The other jobs stand below it, one line
each:

```text
  Kit needs you.  2 jobs wait for your answer             http://127.0.0.1:7331

  Backfill the region column
  harbor/api   waits 14m   times out in 46m

  ━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ═════════════  ┄┄┄┄┄┄┄┄┄┄┄┄┄
  checkout       plan           check          approve        apply
  4s             6m 02s         1m 12s         waits          to come

  Approve?   An approval starts 2 jobs
  Changes the orders table. Read the migration before it runs.
  Enter shows the jobs and the change

  Then 2
  1  Merge?       Add CSV export                                            9m
  2  Failed       Speed up search                                          31m
  ────────────────────────────────────────────────────────────────────────────
  2 other jobs work or wait for a runner
  1-2 open  s skip  enter read  l output  w works  e ended  ? keys  q quit
```

Kit, the white fox, is large when no job needs you, and when there is no server yet. Kit sleeps when all is
done. In a window of at least 49 columns, a small Kit stands beside the headline, if no job loses its line. On
a light background, Kit is dark.

Press `w` for [the jobs that work](#the-working-and-the-ended-jobs), and `e` for the ones that ended. In a narrow window,
the last line names both keys as `w e lists`, or not at all. They work there too.

At a gate, you can [approve or deny](#answer-a-gate) there. If a pull request waits, [open it](#open-a-pull-request)
and merge it on the forge. Answer each other question with [a command](#decide-about-a-job) or in the web app.

The mark of a step shows its state, also without colors:

| Mark | State of the step |
| --- | --- |
| `━` | It passed, or a person approved it |
| `╍` | It works |
| `═` | It waits, or it is held |
| `╳` | It failed, a person denied it, or it timed out |
| `╌` | It was cancelled, or its state is unknown |
| `┄` | It is still to come, or it was skipped |
| `·` | Some steps with different states, in a window that is too narrow for them |

If the steps do not fit in one row, neighbours with the same state join, such as `4 passed`. An approved step
counts as passed there. The last step that waits, works or failed never joins. In a window with fewer than 35 columns,
some of the other steps can be missing. In a window with fewer than 14 lines, and in the whole question after Enter,
there are no steps. If Tsune cannot read the steps, it says so in their place and tries again.

Below the question stands its reason. For a failed job, it is the error of the step that failed. For a pull
request, it is the judgment of the merge gate and why Tsune left the pull request open. The screen shows at most
four lines of an error. Press Enter to read all of it, or `l` to read [what the step printed](#the-output-of-a-step).

At a gate, a line below the reason says what else Enter shows. If the window has no free line for it, the line of
the question says `Enter shows more`, if that fits. Before Tsune knows the jobs that an approval starts, the screen
says `The jobs are not known`.

### The jobs that an approval starts

After Enter, a gate shows the jobs that the server names for an approval, with the same parts as `tsune job approve`:

```text
  Approve?   An approval starts 1 job
  │ Read the plan of the move.

  The jobs   1 job, step spread
  │ harbor/ops
  │   title: Move the reports
  │   pipeline: deploy
  │   input: dry_run=false
  │   input: target=PRODUCTION
  │   > Move the reports to the new bucket.
  │   > Then delete the old bucket, also the reports of the last year that
  ┆   nobody read.
  │   when its pull request merges: harbor/docs
  │     pipeline: default
  │     > Describe the new bucket.
```

- A `>` stands before each line of the request.
- The jobs that follow stand below the job that they wait for, and say when they start.
- In the whole question, the title and each other text of the agent stand behind a bar too. A row of a job behind `┆`
  goes on with the line above it.
- The line `The jobs` is from Tsune, so it has no bar. It names the step that starts the jobs. If the step starts no
  job, the lines below say why.
- If a step after the gate writes the file, the gate cannot show its jobs. The line then says `not known`, and an
  approval starts the jobs that the file names later.
- An `input:` line stands for each input that the job gets, also for one from this job and for a default.
- A sign that hides shows as its code, such as `\u200b`. A line break in a title or an input shows as `\n`.
- While Tsune reads the jobs, or if it cannot read them, it says so in their place, with the reason. A gate with no line
  `The jobs` starts no job that the server names.

The jobs that start are [exactly these, or none](linked-jobs.md#the-jobs-after-a-gate). That page also names the three
things that no gate shows.

### The change at a gate

At a [gate](gates.md), Enter also shows the change that the question is about, below the question:

```text
  The change   2 files, +2 −1, 1 commit

  Commit 1 of 1   1a2b3c4   1 file, +1 −1
  │ Load the config once

  File 1 of 2   changed   +1 −1
  │ internal/config/config.go
  10   │ data, err := read()
  11 − │ return err
  11 + │ return parse(data)

  Not committed   1 file, +1 −0

  File 2 of 2   new   +1 −0
  │ docs/config.md
  1 + │ # Config
```

- The text of the repository and of the agent always stands behind a bar. A line with no bar is from Tsune. A
  long line goes on in the next row behind the bar `┆`, and no line is cut.
- A sign that hides or that changes the order of the text shows as its code, such as `\u202e`. An emoji in a subject
  keeps its sign.
- In a name, a tab shows as `\t`, and another odd blank as its code, such as `\u00a0`. A space at the start or the end of
  a name shows as `\x20`. At the end of a removed or an added line, blanks show in the same way. Elsewhere in a line, a
  tab shows as spaces.
- A removed and an added line can look the same, for example if only a tab or a line end differs. The wide space
  `U+3000` looks like two spaces. A sentence above the lines then says so. An empty line or a lone bracket beside another
  change counts only if the server gives two different texts for it.
  Letters that look alike have no such sentence, for example an accent that is written in two ways.
- The number beside a removed line is from the old file. Each other number is from the new file. A narrow window
  shows no numbers.
- A merge shows its change against each parent, so a file can stand there more than once. The counts then also
  count it more than once.
- If Tsune cannot read the change, it says why. A workspace with no Git repository has an unknown change.
- The gate cannot show everything. Read [what a gate does not show](gates.md#what-a-gate-does-not-show).

Tsune reads the change when you press Enter, and it reads it again after you opened another job. After a read, the first
screen shows the counts until you open another job. The place in the text stays when the window gets another size.

### Answer a gate

1. Press Enter to read the whole question.
2. Press `a` to approve or `d` to deny. Tsune reads the question again and shows a confirmation.
3. Read the confirmation. To send the answer, press `y`. To go back, press `n` or Esc.

```text
  Approve the gate of j_plan?

  │ Plan the move of the reports
  repo │ harbor/api
  The change   3 files, +12 −5, 1 commit

  step │ approve
  The job goes on with the step after the gate
  An approval starts 2 jobs
  ────────────────────────────────────────────────────────────────────────────
  y approve   esc back   q quit
```

- The answer counts only if the question stayed the same since you pressed Enter: its text, the jobs that start and
  the change. If a part was different at any time, `a` and `d` show `This job asks something new`, and nothing goes out.
  This is true also if the old question is back. Read the question from its start, then answer.
- After the confirmation shows, the server compares only the run of the gate.
- A `y` counts only if it stands alone. Wait 0.3 seconds after the confirmation shows, and press no other key directly
  before or after it. After Ctrl+Z and `fg`, wait again.
- A pasted text sends no answer if your terminal marks it as pasted. Most terminals do. If yours does not, Tsune cannot
  tell the text from keys, so paste nothing at a gate.
- `a` and `d` work only after Tsune read the job, the jobs that it starts and its change, and only with a connection.
  If they do not work, the screen says why.
- If the confirmation does not fit in the window, `a` and `d` do nothing, and the screen says that the window is too
  small. A window of 80 columns needs 11 lines for most jobs. Below 29 columns, no window takes an answer.
- In a window with fewer than 37 columns, the last line does not name `a` and `d`. They work there too.
- If nobody can approve the gate now, the screen shows the reason of the server. You can still deny it.
- Some gates need the web app, for example if nobody can know the change here. The screen then shows the address of
  the job there.
- If Tsune refuses the answer, the screen says why, and how the job stands now.
- If no answer comes back, or no clear one, the screen says so, and the terminal never sends yours again. Tsune may
  still act on it, so look at the state of the job before you answer once more.

### The output of a step

Press `l` to read what a step of the open job printed. It opens the step that failed. If none failed, it opens the step
that works, or else the last one that ran. It never opens a gate, because a gate prints nothing:

```text
  │ Speed up search
  Output of check   failed   step 3 of 4

  │ --- FAIL: TestTheSecondPage (0.02s)
  │ FAIL    shop/internal/search    0.512s
  │ make: *** [test] Error 1

  The output ends here.
  ────────────────────────────────────────────────────────────────────────────
  Lines 151 to 153 of 153
  b prev  ↑↓ move  g start  p prev step  esc back  ? keys  q quit
```

- You start at the end. `g` or Home goes to the start, and `G` or End goes back to the end. `n` and `p` go to the next and
  the previous step that ran.
- While the step works and you are at the end, the screen follows the output. If you go up, your lines stay, also when
  new output comes.
- The terminal keeps at most the last 1 MiB of a step, and less if it has many lines. It says so at the start of the
  text, with the `tsune job log` command that prints all that the control plane has of the run.
- Each line of the output stands behind a bar, and a line with no bar is from Tsune. A long line goes on behind `┆`. Colors
  and each other sequence that controls a terminal are left out. A line that the step writes over, such as a progress bar,
  shows as more than one line.
- Below the last line, the screen says if the output ends there, if more can come, or why Tsune could not read it. The
  control plane [cuts the output of an old run and later deletes it](configuration.md#retention). The screen then says so.
- Tsune reads the output only while you look at it. No key here answers a question. If the job leaves the inbox, you can
  read on, and Esc goes back.

### Open a pull request

You read, approve and merge finished work on the forge. If a pull request waits for you, the first screen says so.
Press `o` to open it in your browser. If the window is wide enough, the line names the host of the page:

```text
  Add CSV export
  harbor/web   #212   Medium risk   waits 9m

  Merge?   Press o to open #212 on github.com
  The file has only the orders that are loaded, so a long list can miss some.
```

- `o` works for each job with a pull request that has an address, also at a gate and after a failure. If there is none,
  the last line does not name the key.
- If you hold the key down, the page opens one time. To open it again, wait two seconds or press another key first.
- Tsune starts `open` on macOS and `xdg-open` on Linux. This program gets no token, and only a few variables of your
  shell.
- Over SSH, Tsune opens no browser, because the page would open on the other machine. The screen shows the whole
  address, so that you can copy it. It does the same if there is no display, or if the program is missing or fails. If the
  window is too small for the whole address, the screen says so. Press Esc to go back.
- Tsune opens only a plain `https` address of a page. It opens no address with a user, a password, a query or an unusual
  sign. The screen then shows the address behind a bar, and the first screen names no host.

### The working and the ended jobs

The first screen has only the jobs that need you. Press `w` for the jobs that work, and `e` for the jobs that ended:

```text
  Ended 20 of 134
  1  Done         Add a dark mode                                          20m
  2  Failed       Speed up search                                          31m
  3  Cancelled    Rename the bucket                                         2h
  and 17 more

  The newest 20 of 134 are here. For the rest: tsune job list --all
  ────────────────────────────────────────────────────────────────────────────

  1-3 open   ↑↓ move   w working   esc back   ? keys   q quit
```

- The working jobs are those that wait for a runner, run, or have a pull request that waits for its checks. The job that
  started first stands at the top, and the time says how long ago it started.
- The first screen says how many other jobs work or wait for a runner. It does not count a job whose pull request waits
  for its checks, but `w` shows it.
- The ended jobs are those that are done, failed or cancelled, also a failed one that the first screen has. The newest
  stands at the top. The list has at most 20, and a line below them names the command for the rest.
- Type the number of a job to open it. You see its steps and how it stands or ended. `l` and `o` work as on the first
  screen. No key here answers a question or starts a job again.
- Esc goes back to the list, and then to the job that you left on the first screen.
- Both lists follow the server while you look at them. If an open job ends, it stays on the screen with its new state.
- The lists show only the jobs that you may read, as `tsune job list` does.

### The keys

| Key | What it does |
| --- | --- |
| A number | Open the job with this number. If a longer number can follow, Enter ends the number |
| `s` | Skip the open job. It goes to the end of the line, on this screen only, until it asks something new |
| `↑` and `↓` | Move the short lines, the whole question or the output |
| Enter | Show the whole question, with the whole title. Esc goes back |
| `l` | Show [the output of a step](#the-output-of-a-step). Esc goes back |
| Space and Page Down | Show the next page of the whole question or the output |
| `b` and Page Up | Show the page before |
| `g` and Home, `G` and End | In the output, go to the start or to the end |
| `n` and `p` | In the whole question at a gate, go to the next or the previous file of the change. In the output, go to the next or the previous step |
| `o` | [Open the pull request](#open-a-pull-request) of the job in the browser |
| `w` and `e` | Show [the working jobs or the ended ones](#the-working-and-the-ended-jobs). Esc goes back |
| `a` and `d` | In the whole question at a gate, ask to approve or to deny it |
| `y` | In the confirmation, send the answer |
| `n` and Esc | In the confirmation, go back. Nothing goes out |
| `?` | Show the keys |
| Ctrl+Z | Pause. `fg` in the shell brings the screen back |
| `q` and Ctrl+C | End |

- It [finds the server](configuration.md#how-a-command-finds-the-control-plane) as each other command does, also
  with `--url`, `--token` and `--config`. Put these flags after `tsune`, with no command.
- It starts no server. If no server runs, start one with `tsune start` in another terminal. The screen looks
  again by itself, after 45 seconds at most.
- The screen follows the server, so it is up to date without a key. If the connection is lost, the last list
  stays, and the screen says how old it is. It says **Not connected** when a new try cannot help, such as after
  the server refused the token. Then start `tsune` again.
- If somebody answers the open job, or if it asks something new, the screen says so and keeps the job. The next
  key goes on and does nothing else. In the output of a step, the keys still work, and Esc goes back first.
- A window with fewer than 20 columns or 6 lines is too small to show a job. Only `q`, Ctrl+C and Ctrl+Z work then.
- A small window shows fewer of the other jobs, and then less of the question. A cut text ends with `…`. The
  screen keeps at most 4 KB of a reason for a lost connection. A command such as `tsune job list` prints all of it.
- If no shell with job control started it, Ctrl+Z does nothing, and the screen comes back after a moment.
- To turn off the colors, set `NO_COLOR` to any value.

If stdin or stdout is not a terminal, `tsune` prints the help. It also does so when `TERM` is `dumb`, empty or not
set. `tsune --help` always prints it.

The exit code is 0 after `q` and Ctrl+C, 130 after a signal and 1 after a fault in Tsune. It is also 1 if `tsune` ended
while an answer was on its way. The last line on stderr then names the job and the command that shows its state. It is 2 when the use is
wrong, such as a `--url` that is not a URL.

## Commands of a person

| Command | What it does | `--json` |
| --- | --- | --- |
| `tsune` | Start the [terminal interface](#the-terminal-interface) | No |
| `tsune init [directory]` | Create the default configuration in `~/.tsune`, or in the directory that you name | No |
| `tsune start` | Start the control plane | No |
| `tsune reload` | [Apply a change](configuration.md#apply-a-change-without-a-restart) to `config.yaml` or the factory without a restart | Yes |
| `tsune project list` | List the connected repositories | Yes |
| `tsune project add <repository>` | [Connect a repository](#connect-a-repository) | Yes |
| `tsune project remove <repository>` | Disconnect a repository, after a question | Yes |
| `tsune job start [prompt]` | [Start a job](#start-a-job) | Yes |
| `tsune job list` | List the [jobs](#look-at-jobs), first those that need a person | Yes |
| `tsune job show <job>` | Show how a job stands, why, and what you can do next | Yes |
| `tsune job log <job>` | Print the output of a run | Yes |
| `tsune job events <job>` | Print the [events of a job](#follow-the-events-of-a-job), one JSON object on each line | Yes |
| `tsune job wait <job>` | [Wait](#wait-for-a-job) until a job ends or needs a person | Yes |
| `tsune job approve <job>` | [Approve the gate](#decide-about-a-job) where a job waits, after a question | Yes |
| `tsune job deny <job>` | Deny the gate where a job waits, after a question. The job ends | Yes |
| `tsune job send-back <job>` | Send a job back from its gate with a message, after a question | Yes |
| `tsune job cancel <job>` | [Cancel a job](#change-a-job) | Yes |
| `tsune job rerun <job>` | Run a job that ended again, or [allow its held push](#decide-about-a-job) | Yes |
| `tsune job reply <job> <message>` | Send a message to a job, which its next run reads | Yes |
| `tsune job fork <job> [prompt]` | Start a new job that tries the same work another way | Yes |
| `tsune job delete <job>` | Delete a job with its logs and history, after a question | Yes |
| `tsune watch` | Print the jobs that need a person, failed or work, [again after each change](#watch-all-jobs) | Yes |
| `tsune setup show [file]` | List the [factory files in effect](factory.md#setup-commands), or print one | Yes |
| `tsune setup diff [file]` | Show how your factory files differ from the built-in ones | Yes |
| `tsune setup check` | Load the factory, and print each problem | Yes |
| `tsune setup eject <file>` | Copy a built-in factory file into your directory | No |
| `tsune eval start [JOB_ID...]` | Start an [eval](evals.md) of the factory on disk | Yes |
| `tsune eval report <eval>` | Compare each job of an eval with its replay | Yes |
| `tsune eval compare <eval> <eval>...` | Compare two or more evals | Yes |
| `tsune blame <file>` | Find [the job behind each line](blame.md) of a file | Yes |
| `tsune api list` | List the [methods of the API](#look-up-the-api), with who can call each | Yes |
| `tsune api describe <name>` | Describe a method, a service, a message or an enum of the API | Yes |
| `tsune runner start` | Start a [runner](runners.md) | No |
| `tsune runner check` | Run one step, to prove that the runner works | No |
| `tsune runner set-token` | [Save the token of the runner](#save-the-token-of-a-runner), which it reads from stdin | No |
| `tsune token create <name>` | Create a [token](people.md), and print it once | No |
| `tsune token list` | List the tokens | No |
| `tsune token revoke <name>` | Revoke a token | No |
| `tsune user list` | List the [people](people.md) | No |
| `tsune user set-role <person> <role>` | Change the role of a person | No |
| `tsune user disable <person>` | Disable a person, and end their sessions | No |
| `tsune user enable <person>` | Enable a disabled person | No |
| `tsune invite create` | Create an invite, and print its URL once | No |
| `tsune invite list` | List the open invites | No |
| `tsune invite revoke <id>` | Revoke an open invite | No |
| `tsune forge token` | Print a token that reads one repository, for [another agent](other-agents.md) | No |
| `tsune forge credential` | Answer git as a credential helper | No |
| `tsune admin export-events <job-id>...` | Write the [events of jobs](monitoring.md) as JSON lines | No |
| `tsune kubernetes install` | Install the namespace of the [Kubernetes runner](runners.md) | No |
| `tsune update` | Install the latest release, or the one that you name | No |
| `tsune version` | Print the version | No |

The [step reference](step-reference.md) has the commands that run inside a step.

### Flags of `tsune start`

| Flag | What it does |
| --- | --- |
| `--commands-token-file <file>` | With PostgreSQL, names [the file for the token of the commands](people.md#a-token-file-with-postgresql) |
| `--gh-login=yes` or `no` | Says if the control plane can use [the login of the GitHub CLI](credentials.md#the-login-of-the-github-cli). Tsune keeps the answer for the next start |
| `--role` | Runs [one part of the control plane](adr/0016-control-plane-roles.md). It needs PostgreSQL |

## Connect a repository

A job can only work on a connected repository. Only an admin can use these commands:

```console
$ tsune project add acme/shop
$ tsune project list
REPOSITORY  SOURCE  PROBLEM
acme/shop   app     -
```

`SOURCE` is `config` for a repository that `config.yaml` lists, and `app` for one that an admin added.
`PROBLEM` says why Tsune cannot reach the repository.

`tsune project add` also says what is missing before a job can run, such as a runner. When Tsune uses
`GH_TOKEN` and no [GitHub App](github-app.md), the command does not ask GitHub if the repository exists. So check
the name.

`tsune project remove` deletes the settings of the project. Its jobs stay and go on, but no new job starts in it.
The command asks first, and only `y` or `yes` with Enter goes on. Each other answer changes nothing and exits with 4. A script
must give `--yes`, and so must each call with `--json`. To disconnect a repository of `config.yaml`, remove it from
that file.

## Start a job

```sh
tsune job start --repo acme/shop "Fix the position of the toast"
tsune job start --file prompt.md
git diff | tsune job start -
tsune job start --issue 12
```

Give the prompt as one argument in quotes, with `--file`, or on stdin with `-`. Or name an issue. Without `-`, the
command does not read stdin. Put `--` before a prompt that starts with `-`.

| Flag | Meaning |
| --- | --- |
| `--file` | Read the prompt from this file |
| `--issue` | The number of an issue of the repository to work on, in place of a prompt |
| `--repo` | The repository. The default is the one that `origin` names in this directory |
| `--pipeline` | The [pipeline](pipelines.md) to run. The default is that of the repository |
| `--base` | The branch that the pull request goes to. The default is that of the repository |
| `--title` | The title of the job. The default is the first line of the prompt, or the title of the issue |
| `--input` | A value for an input of the pipeline, as `name=value`. You can repeat it |
| `--runs-on` | A label that the runner must have. You can repeat it |
| `--key` | A name for this start. The default is a random one |

**Caution:** Tsune stores the prompt, and each person who can read the repository can read it. Do not put a secret
in it. To give a secret to a step, use [credentials](credentials.md).

Each call starts a new job. If a script can run twice, give `--key` with a name of your own. A second call
with the same key starts no second job, also when its prompt is another one. It exits with 0 and names the first
job, and `created` in the JSON is `false`. An issue that already has an active job works the same way, with or
without a key.

**Caution:** A key counts apart for a prompt and for an issue. So one `--key` can start two jobs, if one call has a
prompt and the other one has `--issue`.

If the answer of the control plane gets lost, the job may exist. The error then has the key of the call. Use the
same command again with this `--key`, and you get that job and not a second one.

## Look at jobs

```console
$ tsune job list
ID                  GROUP         STATE    REPOSITORY  PIPELINE   TITLE                      UPDATED
j_5be2d863b6ca1daf  needs-person  waiting  acme/shop   with-spec  Add a retry to the upload  2026-12-01T09:20:00Z
j_c0ffee0123456789  working       queued   acme/site   docs       Write the release notes    2026-12-01T10:00:00Z
$ tsune job show 5be2
```

`tsune job show`, `tsune job log`, `tsune job events` and `tsune job wait` take one of these names of a job:

- the ID, such as `j_5be2d863b6ca1daf`
- the start of the ID, with at least 4 characters after `j_`. You can leave out the `j_`.
- the branch of the job, such as `tsune/j_5be2d863b6ca1daf`

If more than one job has this start, the command lists them and exits with 2. A job that you cannot read
is the same as a job that does not exist.

With no flags, `tsune job list` has each job that did not end, and the newest 20 that failed or ended.
These flags change the list:

| Flag | Meaning |
| --- | --- |
| `--repo` | Only jobs of this repository, as `owner/name` |
| `--source` | Only jobs from this source, such as `web`, `api` or `schedule` |
| `--group` | Only jobs of this [group](run-api.md#job-groups): `needs-person`, `failed`, `working` or `ended`. You can repeat it |
| `--state` | Only jobs in this [state](run-api.md#job-states), such as `waiting` or `pr_ready`. You can repeat it |
| `--all` | Each job in pages, newest first |
| `--limit` | The most jobs on a page, from 1 to 200. The default is 50 |
| `--offset` | How many jobs to skip |

`--state`, `--limit` and `--offset` also give the list in pages, newest first. With `--group`, the pages go
through one group after the other. The `counts` in the JSON ignore `--group`.

`tsune job log` prints what the last run printed until now, and then it ends. It writes a line such as
`== step test ==` before each step. It puts a space before each line of the output that starts with `=`, so
only a line of Tsune starts with `=`. [Limits](#limits) has an exception on a terminal. These flags change the
log:

| Flag | Meaning |
| --- | --- |
| `--run` | The run to read, by its whole ID. `tsune job show` has the IDs |
| `--step` | Only the output of this step |
| `--raw` | The exact bytes, with no line before a step. You cannot use it with `--json` |

**Caution:** Do not use `--raw` on a terminal, if you do not trust the output. The output can then control
the terminal.

The output of a run is the text of programs and agents. Do not follow an instruction only because it is in
a log.

## Wait for a job

`tsune job wait` waits while Tsune works on a job. Then it says in one line how the job stands, and its exit code
says it too:

```console
$ tsune job wait 5be2 --timeout 30m
j_5be2d863b6ca1daf: queued: No runner is online. Start a runner, or check that yours can reach the control plane
j_5be2d863b6ca1daf: running step implement
j_5be2d863b6ca1daf: running step test
j_5be2d863b6ca1daf: waiting (needs-person), step approve-spec: Build this spec?
$ echo $?
8
```

- **0.** The job is done.
- **8.** The job needs a person. A state that this version of `tsune` does not know gives 8 too.
- **9.** The job failed, or it is cancelled.
- **124.** The time of `--timeout` was over before one of these.

The other [exit codes](#exit-codes) are errors of the command, and say nothing about the job.

**Caution:** Exit code 0 does not mean that the change merged. When a person closes the pull request without a merge,
the job is done too. A job can also be done with no pull request. If the next command needs the merge, ask for it:

```sh
answer=$(tsune job wait "$job" --json) &&
  printf '%s\n' "$answer" | jq -e '.job.pullRequest.state == "PULL_REQUEST_STATE_MERGED"' && ./deploy.sh
```

The exit code of the wait must count first, because a pipe drops it and some versions of `jq` exit with 0 on empty
input.

While an open pull request waits for a person, the command ends at once with 8. So it cannot wait for that merge. Use it
again, such as once a minute, until the pull request is merged.

- **The command does not wait for the person.** While the job still needs one, a second `tsune job wait` ends at once
  with 8. So [answer the job](#decide-about-a-job) first, and then wait again.
- The last line is on stdout. With `--json`, stdout has a `GetJobResponse` instead, as from `tsune job show --json`.
- Each change before the end is one line on stderr, also with `--json`. It says what the job waits for in the queue,
  which step runs, or that the pull request waits for its checks. The command cuts a long line, but not the JSON.
  stderr can leave out a change that is over within a second.
- `--timeout` is a time such as `90s`, `30m` or `2h`. It counts from the start of the command. Without it, there is no
  limit. After 124, the job goes on, stdout is empty, and the error has the last state.
- The first connection must work, else the command exits with 5. After that, it says when it loses the connection, and
  it tries again until the control plane answers. It also finds a control plane of this machine that started again at
  another port.
- The command ends with an error when a new try cannot help. The control plane refuses the token (6), somebody deletes
  the job (3), or the control plane has another version (7) or another database (1).

## Follow the events of a job

`tsune job events` prints each change that Tsune recorded for a job, oldest first, one JSON object on each line:

```console
$ tsune job events 5be2 --after 1
{"seq":"2","type":"run.started","version":1,"actor":"tsune","at":"2026-12-01T09:00:04Z","body":"{\"from\":\"working\",\"to\":\"working\",\"run\":\"run_4a7d1ed414474e40\"}"}
{"seq":"3","type":"run.ended","version":1,"actor":"tsune","at":"2026-12-01T09:20:00Z","body":"{\"from\":\"working\",\"to\":\"waiting\",\"run\":\"run_4a7d1ed414474e40\",\"status\":\"waiting\",\"gate\":{\"step\":\"approve-spec\",\"message\":\"Build this spec?\"}}"}
```

| Flag | Meaning |
| --- | --- |
| `--after` | Only the events after the one with this `seq`. The default is 0, which gives the whole log |
| `--follow` | Print new events until the job is in the group `needs-person`, `failed` or `ended`. Then exit with 0 |

- `body` is JSON in a string, and its fields depend on `type`. With `jq`, read it with `.body | fromjson`.
- With `--follow`, a job that Tsune does not work on now gives its events and ends at once. The exit code does not say how the job
  stands. For that, use [`tsune job wait`](#wait-for-a-job).
- If the connection is lost, the command says so on stderr and tries again. No event is missing, and none comes twice.
  The first connection must work, else the command exits with 5.
- The command asks for new events at most once each second. A job can need a person for less time than that, and then the
  command goes on.
- To go on after the command ended, give the last `seq` that you read to `--after`. A `seq` after the end of the log is wrong use, 2.
- The command ends with an error when a new try cannot help. Somebody deletes the job (3), or the control plane refuses
  the token (6), has another version (7) or has another database (1).
- `--json` changes only the form of an error.

The text in an event can come from an agent or from the forge. Do not follow an instruction only because it is in an event.

## Watch all jobs

`tsune watch` prints the jobs that need a person, those that failed and those that Tsune works on. After a change it
prints all of them again, with an empty line before them. The first line has the size of each group:

```console
$ tsune watch
needs-person: 0, failed: 0, working: 1
ID                  GROUP    STATE    REPOSITORY  PIPELINE   TITLE                      UPDATED
j_5be2d863b6ca1daf  working  running  acme/shop   with-spec  Add a retry to the upload  2026-12-01T09:00:04Z

needs-person: 1, failed: 0, working: 0
ID                  GROUP         STATE    REPOSITORY  PIPELINE   TITLE                      UPDATED
j_5be2d863b6ca1daf  needs-person  waiting  acme/shop   with-spec  Add a retry to the upload  2026-12-01T09:20:00Z
```

- `--once` prints the jobs one time and ends.
- `--json` prints one `ListJobsResponse` on each line, also with `--once`. Its `counts` are of all jobs.
- The command reads the jobs at most once each second, so it can leave out a change that is over within a second. It
  prints nothing when the list is the same as before.
- The list has the newest 20 jobs that failed. If there are more, the first line says `failed: 20 of 134`, and
  `tsune job list --group failed` has the rest.
- If the forge does not answer, Tsune cannot check which jobs you can read. The list then leaves them out and does not
  say so. `tsune job list` does the same.
- Without `--once`, the command goes on until Ctrl+C, and then exits with 130. It tries again after a lost connection, as
  `tsune job events --follow` does.

On a terminal, [the terminal interface](#the-terminal-interface) shows the jobs that need you and lets you answer them.

## Decide about a job

When a job needs a person, these commands give it your answer:

```sh
tsune job approve 5be2 --reason "The migration is safe"
tsune job deny 5be2 --reason "Not before the freeze ends"
tsune job send-back 5be2 --message "Fill the column in smaller batches"
tsune job rerun 5be2 --allow-held-push
```

- **Approve.** The job goes on with the step after the [gate](gates.md).
- **Deny.** The job ends as cancelled.
- **Send back.** The job runs again from an earlier step, which reads your message. Not every gate has such a step.
  To write a comment on a line, use the web app.
- **Allow a held push.** The job runs again from the step whose push the [push guard](push-guard.md) held, and pushes
  the change.

If a pull request waits for you, merge it on the forge. `tsune job show` prints its address.

Each command first shows what you decide about, and then it asks. Only `y` or `yes` with Enter goes on. Each other
answer changes nothing and exits with 4:

```text
Title         Drop the legacy region column
Gate          approve-spec: Build this spec?
              | It drops a column that nothing reads.

Change        The files below. Read their lines in the web app
Commit        1a2b3c4 Write the spec
  | added     +42 -0  specs/drop-region.md

Job           j_5be2d863b6ca1daf
Run           run_4a7d1ed414474e40
Repository    harbor/api
Web app       http://127.0.0.1:7331/#/jobs/j_5be2d863b6ca1daf

If yes        The job goes on with the step after the gate

Approve the gate of j_5be2d863b6ca1daf? [y/N]
```

**Your answer counts only for the run that the command showed.** If the job moves on before you answer,
the control plane refuses the answer and nothing changes. The command then says what happened, such as who approved
the gate before you.

| Flag | Command | Meaning |
| --- | --- | --- |
| `--reason` | `approve`, `deny` | Why you decide this, at most 1024 bytes. The job keeps it |
| `--message` | `send-back` | What the job must change, at most 4096 bytes. `-` reads it from stdin |
| `--run` | `approve`, `deny`, `send-back`, `rerun --allow-held-push` | The run that you read, by its whole ID |
| `--allow-held-push` | `rerun` | Allow the push that the push guard held. You cannot use it with `--from` |
| `--yes` | All of them | Do not ask |

### Decide in a script

1. Read the job, and keep the run that you read:

   ```sh
   job=j_5be2d863b6ca1daf
   run=$(tsune job show "$job" --json | jq -r .job.gate.runId)
   ```

   For a held push, the run is `.job.heldPush.runId`.
2. Show the job to the person who decides. `.job.gate` has the question and the details. The lines of the change are only in
   the API, and [From start to result](#from-start-to-result) shows the call.
3. Send the answer with this run:

   ```sh
   tsune job approve "$job" --run "$run" --yes
   ```

If the job asks about another run now, the command sends nothing and exits with 4.

**Caution:** With `--yes` and without `--run`, the answer is for what the command finds at that moment.
Possibly nobody read that. The command prints on stderr what it decided about.

### When a command does not ask

| What the command says | What to do |
| --- | --- |
| It cannot show the change, or what the push guard found | Look at the job with `tsune job show`, because somebody else can be faster than you. If it still waits for you, decide in the web app. `--yes` does not help |
| [The pipeline changed](gates.md#when-the-pipeline-changes), so an approval does not count | Do what the text says. In most cases, you can send the job back, and it keeps its change |
| Nobody can allow the held push now | Run the job again with the command in the text. If the command has `--from`, it keeps the change. If not, nothing is saved that a run can start from, and the job starts from the beginning |
| The gate names no run | Decide in the web app |
| Tsune held the push before an update | Run the job again from that step, and read what the push guard finds |
| The server is too old, with exit code 7 | Update the server |

If the answer of the control plane gets lost, the command does not send the decision again. It does not
know if the decision counted, and says so. Look at the job with `tsune job show` before you decide again.

## Change a job

These commands take the same names of a job as `tsune job show`:

```sh
tsune job cancel 5be2
tsune job rerun 5be2 --from implement
tsune job reply 5be2 "Use the other API"
tsune job fork 5be2 "Fix it with no new dependency"
tsune job delete 5be2
```

- **Cancel.** The runner stops the work. The command does not ask first, because you can run the job again.
- **Rerun.** A job that ended runs again on the same branch. With no `--from`, it starts at its first step. If the push
  guard held its push, [allow the push](#decide-about-a-job) with `--allow-held-push`.
- **Reply.** The next run of the job reads the message. A job that ended runs again now. A job that waits at a gate
  still waits. The message is one argument in quotes, or `-` for stdin, and it has at most 4096 bytes.
- **Fork.** The new job starts from the same commit as the first job, on a branch of its own. With no prompt, it has the
  prompt of the first job. It keeps the pipeline, the inputs, the budget and the agent options, such as the model.
- **Delete.** Only an admin can delete a job, and only when the job ended or its pull request waits for a person. It asks
  first, as `tsune project remove` does, and a script must give `--yes`.

In a script, give the whole ID, because the start of an ID can later match another job.

**Caution:** You cannot get a deleted job back. Its runs, saved patches, logs and history go. If a push failed or the
[push guard](push-guard.md) held it, the saved patch can be the only copy of the change. What the job spent also goes:
from Insights, and from what counts for a [daily budget](budgets.md). The branch and the pull request stay as they are.
If the pull request is still open, Tsune does not look at it any more.

| Flag | Command | Meaning |
| --- | --- | --- |
| `--from` | `rerun` | The step to go on from, in the workspace that the job kept. It is after `checkout`, and not after the step where the run of that workspace stopped or after a gate that nobody [approved for its change](gates.md#when-the-pipeline-changes) |
| `--budget-tokens` | `rerun` | The most tokens that the job may use from now on |
| `--budget-usd` | `rerun` | The most US dollars that the job may cost from now on |
| `--file` | `fork` | Read the prompt from this file |
| `--key` | `fork` | A name for this fork. A second fork of the same job with the same key starts no second job |

The two budget flags replace the [budget](budgets.md#run-an-over-budget-job-again) that the job has. If you give only
one of them, the limit of the pipeline holds for the other unit, if it has one.

A second call can do something else than the first one:

| Command | What a second call does |
| --- | --- |
| `cancel` | It exits with 4, because the job ended |
| `rerun` | It exits with 4 while the job works. After that, it runs the job one more time |
| `reply` | It sends the message a second time |
| `fork` | It starts one more job, but not with the same `--key` |
| `delete` | It exits with 3, because the job does not exist any more |

If the answer of the control plane gets lost, the error names the change that is in doubt. Look at the job with
`tsune job show` before you use the command again. For a fork, use the same command with the `--key` in the error.

## From start to result

This script starts a job, asks at each gate, and prints the address of the pull request. It needs `bash`, `curl` and
`jq`. Put your own check in place of `./may-go-on`. It reads the job and the change of the gate, two JSON objects, from
stdin. The job goes on only if it exits with 0.

`curl` does not find the control plane by itself. So first set `TSUNE_URL` to the address that `tsune start` prints, and
`TSUNE_TOKEN` to a [token](people.md).

```bash
#!/bin/bash
started=$(tsune job start --repo acme/shop --pipeline with-spec --json "$1") || exit
job=$(jq -r .job.id <<< "$started")

while true; do
  answer=$(tsune job wait "$job" --json)
  code=$?
  [ "$code" = 8 ] && [ "$(jq -r .job.state <<< "$answer")" = JOB_STATE_WAITING ] || break

  change=$(curl -sSf -H @<(printf 'Authorization: Bearer %s' "$TSUNE_TOKEN") -H "Content-Type: application/json" \
    -d "{\"jobId\": \"$job\"}" "$TSUNE_URL/api/tsune.v1.JobService/GetGateChange") || exit
  printf '%s\n' "$answer" "$change" | ./may-go-on || exit
  tsune job approve "$job" --run "$(jq -r .job.gate.runId <<< "$answer")" --yes > /dev/null || exit
done

case $code in
  0 | 8) jq -r '.job.pullRequest.url // .job.state' <<< "$answer" ;;
  9) tsune job wait "$job"; tsune job log "$job" ;;
esac
exit "$code"
```

The script prints and exits like this:

- **0.** The job is done. The script printed the pull request, or `JOB_STATE_DONE` if there is none.
- **8.** The pull request is open and waits for a person. The script printed its address.
- **9.** The job failed or is cancelled. The script printed the reason in one line, and then the output of the last run.
- **Another one.** A command or `./may-go-on` stopped the script. The [table](#exit-codes) has the codes of `tsune`.

Exit code 8 has two meanings, a gate and an open pull request, and `.job.state` tells them apart.

This second script prints the events of all jobs, each with the ID of its job. The order is right within one job. It keeps its place in the folder `seen`, so you
can stop it and start it again:

```bash
#!/bin/bash
mkdir -p seen && touch seen/before
tsune watch --json | while IFS= read -r list; do
  jq -r '.jobs[] | "\(.id) \(.updatedAt)"' <<< "$list" | sort > seen/now
  comm -3 seen/before seen/now | tr -d '\t' | cut -d ' ' -f 1 | sort -u | while read -r job; do
    tsune job events "$job" --after "$(cat "seen/$job" 2> /dev/null || echo 0)" > seen/new
    jq -c --arg job "$job" '{job: $job} + .' seen/new
    [ -s seen/new ] && tail -n 1 seen/new | jq -r .seq > "seen/$job"
  done
  mv seen/now seen/before
done
```

It misses a job that starts and ends between two lists, and what happens to a job after it ended.

## Look up the API

A script can do more than the commands, because it can call each method of the [run API](run-api.md). These commands
show what exists. The text comes from the program itself, so they need no control plane, no token and no settings:

```sh
tsune api list
tsune api describe GetJob
tsune api describe JobState
```

To call a method, send its request as JSON to its path. This needs a [token](people.md), and the address of the
control plane.

**Caution:** If the machine has other users, write `-H @<(printf 'Authorization: Bearer %s' "$TSUNE_TOKEN")` in bash, in
place of the first `-H` below. Otherwise, the list of processes can show them the token.

```sh
curl -H "Authorization: Bearer $TSUNE_TOKEN" -H "Content-Type: application/json" -d '{"jobId": "j_5be2d863b6ca1daf"}' "$TSUNE_URL/api/tsune.v1.JobService/GetJob"
```

- `ACCESS` is the least [access](run-api.md#access) that the token needs. `FORGE` is the permission that its owner needs
  on the repository, on the forge. `tsune api describe Access` and `tsune api describe ForgePermission` have the
  meaning of each value.
- `tsune api describe` takes a full name, such as `tsune.v1.JobService.GetJob`, and also its end, such as
  `JobService.GetJob` or `GetJob`. The path of a method in a URL works too. If a name fits more than one thing, the
  command lists them and exits with 2. For an unknown name, it exits with 3 and names the near ones.
- A method comes with its request and its response. To see a type of a field, describe it by its name. A type of
  `google.protobuf` is not one of Tsune. [Requests and answers](run-api.md#requests-and-answers) says how it looks in
  JSON.
- A [stream](run-api.md#streams) needs another call than this one, as [Watch one job live](run-api.md#watch-one-job-live)
  shows.
- The API revision is that of the program. A control plane of another version can have other methods.
- The [runner protocol](runner-protocol.md) is not part of this, because only a runner uses it.

## Save the token of a runner

`tsune runner set-token` reads one token from stdin and saves it in the file that `token_file` in `runner.yaml`
names. The new token replaces the old one. If the command stops with an error, the old token stays. Restart the
runner after this command.

```sh
tsune runner set-token < token.txt
```

The command makes the folder of the file, and only your account can read the file. It never shows a token. It
refuses a `token_file` that is a link, and a folder on the way to it that is a link of another account. A link of
root is allowed.

With `--check`, the command does not read stdin and changes nothing. It prints one word:

| Word | Meaning |
| --- | --- |
| `present` | The runner has a token. The command does not ask the control plane if the token works |
| `missing` | The runner has no token |
| `elsewhere` | `control_plane` is not a loopback address, so only a token of that control plane works |

The exit code is 0, also for `missing` and `elsewhere`. It is 2 for each error, such as a `runner.yaml` that is not
valid or an empty token file.

## Exit codes

A command with `--json` in the table above uses these exit codes, also when you do not give the flag:

| Exit code | JSON code | Meaning |
| --- | --- | --- |
| 0 | | The command did its work |
| 1 | `failed` | The command failed for another reason, such as a fault in the control plane, an answer that it could not write or a program that is not installed. For `tsune setup`, the factory does not load |
| 2 | `usage` | The use is wrong: an unknown command or flag, a bad value, a `--config` that is empty or names a directory, or one that the command needs and that names no file. For `tsune setup`, `tsune reload` and `tsune eval start`, also a `config.yaml` that is not valid. For `tsune reload` and `tsune eval start`, also a factory that does not load. Correct it before you try again |
| 3 | `not_found` | The thing that you named does not exist, or you cannot read it |
| 4 | `refused` | The state does not allow it now. Look at the state again before you decide |
| 5 | `unreachable`, `unavailable` | There is no answer now. A later try can work |
| 6 | `not_allowed` | There is no token, the control plane refuses the token, or its owner does not have the right. Or a proxy in front of the control plane needs a sign-in |
| 7 | `revision` | The program or the control plane is too old. The message says which one to update. A URL that is not that of a control plane can give this code too |
| 8 | | `tsune job wait`: the job needs a person, or `tsune` does not know its state. This is an answer and not an error |
| 9 | | `tsune job wait`: the job failed, or it is cancelled. This is an answer and not an error |
| 124 | `timeout` | `tsune job wait`: the time of `--timeout` is over, and the job goes on |
| 130 | `interrupted` | Ctrl+C or a SIGTERM signal ended the command |

Exit code 5 has two JSON codes. With `unreachable`, no control plane answered at the address. With
`unavailable`, the control plane answered, but it cannot do the work now. For example, the forge does not
answer it.

**Caution:** After exit code 1, 5 or 130, check the state before you repeat a command that changes
something. The control plane can finish the work, and then the answer gets lost. For example, a second
`tsune eval start` with no job named can pick newer jobs and start more eval jobs.

`tsune reload` exits with 0 also when a change needs a restart. A script must read `restartNeeded` in the
JSON.

The terminal interface has [exit codes of its own](#the-terminal-interface). The other commands of a person exit
with 0, 1 or 2. The commands of a step have their own codes, because a
pipeline depends on them.

## Output

- stdout has the answer. stderr has the errors, the warnings and the progress. It also has what you decide about, with
  and without `--json`.
- A command that makes a new database says so on stderr. This is a note and not an error, so the exit code
  does not change. No command with `--json` makes a database.
- Without `--json`, an error is `tsune: ` and the message. If a message of the control plane has more
  lines, each later line starts with two spaces.
- A terminal and a pipe get the same text, with these exceptions:
  - `tsune setup show` and `tsune setup diff` give a pipe the exact bytes of a file. A terminal gets
    control characters as text.
  - `tsune job list`, `tsune watch`, `tsune job show`, `tsune api list` and `tsune api describe` fit their lines to the width of a
    terminal. A list cuts long titles and texts. On a narrow terminal, it also leaves out columns. A pipe gets each
    column and each whole text.
- Text from a job, an agent or the control plane cannot control your terminal. In an answer, a control
  character becomes a space. In an error, it becomes text, such as `\x1b`. `tsune job log` removes the
  sequences that control a terminal, but `--raw` keeps them.

## JSON

- An answer is one JSON object, with an indent of 2 spaces. These commands print one object on each line instead:
  `tsune job log` a `RunEvent` with its `data` in base64, `tsune job events` a `JobEvent`, and `tsune watch` a
  `ListJobsResponse`.
- The answer of the control plane has the fields of the [run API](run-api.md). So `tsune reload --json`
  prints a `ReloadResponse`. A 64-bit number is a string, and a time is in RFC 3339.
- An empty list is `[]`, and a value that is zero or false is there too. A field with no value is not
  there.
- A control character is an escape, such as `\u001b`, so a program reads the exact text.
- An error is one object on the last line of stderr, with `code`, `message` and `exitCode`. Warnings and
  progress can come before it, as text.
- After an error, stdout is empty. `tsune setup` is different: when the factory does not load, it prints
  the answer with its `problems` and also the error. `tsune job log`, `tsune job events` and `tsune watch` are different too: they keep the lines
  that they printed before the error, with and without `--json`. So check the exit code before you use them.

A new version of Tsune can add a field or a value. Ignore a field that you do not know. Without `--json`, a
state that the program does not know is `unknown` with its number.

These commands have an answer of their own:

| Command | Fields |
| --- | --- |
| `api list` | `apiRevision`, and `methods` with the whole comment of each |
| `api describe` | `apiRevision`, and the lists `services`, `methods`, `messages` and `enums` with what the name fits |
| `eval start --dry-run` | `folder`, and the numbers `pipelines`, `agents` and `skillFiles` |
| `blame` | [The fields of `blame`](blame.md#flags) |
| `setup` | [The fields of `setup`](factory.md#setup-commands) |

## Flags

| Flag | Commands | Meaning |
| --- | --- | --- |
| `--json` | Each one with Yes in the table | Print the answer and an error as JSON |
| `--yes` | `project remove`, `job delete`, and each command that [decides about a job](#decide-about-a-job) | Do not ask |
| `--url` | `tsune` with no command, `project`, `job`, `watch`, `reload`, `eval`, `blame` | The URL of the control plane |
| `--token` | `tsune` with no command, `project`, `job`, `watch`, `reload`, `eval`, `blame` | The token for the control plane |
| `--config` | Each one that reads `config.yaml` or `runner.yaml`, or that finds the control plane itself | The settings file. Its directory takes the place of [`~/.tsune`](configuration.md#set-up-the-configuration-directory) |

**Caution:** Set `TSUNE_TOKEN` in place of `--token`. The list of processes shows a token on the command
line to other users of the machine.

## Limits

- The commands that decide show the files that changed, but not their lines. A script can [read the lines of a
  gate](#from-start-to-result) from the API. A merge and a held push show no files.
- A call of `tsune job start` has at most 1 MiB, with the prompt and the flags.
- `tsune job log` does not wait for more output of a run that still goes. Run it again to see more.
- `tsune job log` does not break long lines. A terminal does, so a part of a long line can look like a line of
  Tsune there. If this matters, send the output to a file.
- `tsune job log` has no output of an old run, because the control plane
  [deletes it](configuration.md#retention).
- `tsune job show` shows the newest 5 runs, and it does not show their steps. Add `--json` to see each run and
  its steps.
- `tsune job list` and `tsune job show` count a wide character, such as a Japanese one, as two columns. A
  terminal that shows other characters wide too can break a line.
- The terminal interface, `tsune start`, `tsune runner` and `tsune eval start` hide their environment from
  other processes. They refuse an environment of more than 64 KiB. Start them with fewer variables.
- `tsune eval report --wait` and `tsune eval compare --wait` ask again after each error with exit code 5,
  when they got a report before. After 10 minutes with no report, they exit with 5. Each report starts the
  10 minutes again, so a wait on an eval that runs has no time limit.

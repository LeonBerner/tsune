# The terminal interface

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
and merge it on the forge. Answer each other question with [a command](commands.md#decide-about-a-job) or in the web app.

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

## The jobs that an approval starts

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

## The change at a gate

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

## Answer a gate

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

## The output of a step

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

## Open a pull request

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

## The working and the ended jobs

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

## The keys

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

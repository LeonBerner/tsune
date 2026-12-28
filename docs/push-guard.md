# Push guard

The **push guard** checks what a job changed before the branch leaves the workspace. It holds a push
that touches a protected path, is too large, or adds what looks like a secret. A held push sends
nothing until a person allows it. The guard holds a push, and the [merge gate](merging.md) holds a
merge.

## Allow a held push

The push guard holds a push when the change breaks one of its rules. A change can
touch a protected path, be too large, add what looks like a secret or fail the scanner. The job then
shows as Push held under Needs you on Home, for everyone who may run jobs.

1. Open the job and read the `Push held:` line in its log. It says what the guard found.
2. If the change must change, reply to the job with what to change.
3. If the change is right, choose Allow this push. The job runs again from the held step, in the
   workspace that it saved.

On the command line, `tsune job rerun <job> --allow-held-push` shows the findings and asks. It does not show
the change. [Commands](commands.md#decide-about-a-job) says more.

You allow only the push of the run whose findings you read. If the job ran again since then, Tsune
refuses and allows nothing. Then read the findings of the new run.

A push that was held before an update of Tsune can name no run. Nobody can allow it. The page then
shows no button, and the command says so. Run the job again from the step that held the push. If the guard
holds the push again, you can allow that one.

The same is true when [the pipeline changed](gates.md#when-the-pipeline-changes) and the held step is gone, or
nobody approved a gate before it for this change. `tsune job show <job>` then prints
`tsune job rerun <job> --from <step>`, which keeps the change. If the pipeline is gone, put it back first. If the
command still has no `--from`, no saved change is there to start from, and the job can only start from the beginning.

The guard still runs on the allowed push and logs what it finds, and the push goes through. The
job's log and the audit log (`job.push_allowed`) keep who allowed it. The allowance covers that
run's push only. A later run, such as one of [PR Steward](pr-steward.md)'s, is checked against the
whole change again.

A later [gate](gates.md) does not stop at a secret that you allowed. This is true only for a secret that
you saw in the findings: the same kind of secret, in the same file or commit message. If the change has more
secrets of that kind there than the findings name, the gate stops the job. The page shows at most 20
findings, so a secret after those also stops it. After a rebase or an amend, a secret in a commit message
stops the gate again. A secret in a path always stops it, because no finding names it.

## Change the push guard

A pipeline changes the push guard's rules in its `push_guard:` block.

1. Add a `push_guard:` block to the pipeline, with the fields from
   [Push guard settings](#push-guard-settings):

   ```yaml
   # pipelines/ours.yaml
   description: Run the default steps with other rules for the push.
   extends: default
   push_guard:
     allow: ["**/package-lock.json", "**/go.sum"]
     max_files: 200
     scanner: |
       { yes '' | head -n 40000; cat; } | gitleaks stdin --no-banner --redact --ignore-gitleaks-allow
   ```

2. If you name a `scanner`, install it on every runner that takes the pipeline's jobs, on the runner's `PATH`.
   A scanner that is not there holds every push.
3. Run `tsune reload`.

[The scanner](#the-scanner) says what a scanner gets and which settings are safe.

## Apply a saved change yourself

When the forge rejects a push or the push guard holds it, the change is saved as `change.patch`.
The job page shows it under the run's Changes.

1. Download `change.patch` from the job page.
2. Apply it with `git am`.
3. Push it yourself. The agent does not run again.

## Push guard settings

| Field | What it sets | Default |
| --- | --- | --- |
| `protect` | The protected paths. A list here replaces the default one, and `[]` protects none | See below |
| `allow` | Paths to take off the protected ones | None |
| `max_files` | The most files a change may touch | `100` |
| `max_bytes` | The largest diff, in bytes, binary files included | `1048576` (1 MiB) |
| `scanner` | A shell command that checks the change too | None |

A field that the block leaves out keeps its default, or what the pipeline it `extends` says. Paths
are Git glob patterns from the repository's root, matched in any case. `*` stays in one folder, and
`**/` is any folder or none. The default protects:

- every folder at the root whose name starts with a dot, such as `.github/`, `.claude/` and
  `.tsune/` (`.*/**`)
- the root's `.mcp.json`, `.npmrc`, `.yarnrc.yml` and `.gitlab-ci.yml`
- `AGENTS.md` and `CLAUDE.md` in any folder
- the dependency manifests and lockfiles of npm, Yarn, pnpm, Go, Cargo, Python, Bundler and
  Composer in any folder, such as `package.json`, `go.mod` and `requirements*.txt`

A symbolic link or a submodule can stand in the place of a protected folder. So the guard also protects the
folders of each pattern from a new or changed link or submodule. The folders of a pattern are its beginnings
that end before a `/`, without those that have only `**` parts:

| Pattern | Its folders |
| --- | --- |
| `.*/**` | `.*` |
| `infra/prod/**` | `infra` and `infra/prod` |
| `infra/**/*.tf` | `infra` and `infra/**` |
| `**/secrets/**` | `**/secrets` |
| `**/AGENTS.md` | None |

To let such a link through, put its exact path in `allow`. An ordinary file at that path, such as `.gitignore`,
goes through. The base branch can already have a link from a protected folder to a folder with another name. The
guard does not hold a change in that other folder.

No setting turns off the secret scan.

## Forge tokens of steps

| Step | Its forge token |
| --- | --- |
| A `run:` step, such as `publish.sh`, and so `tsune push` and `tsune pr open` | The run's, which writes |
| An `agent:` step, and an agent a script starts with `tsune agent` | One that only reads |
| An eval job's `agent:` step, and the merge gate's agent | None |

Some forges cannot make a token that only reads: [Forgejo](forgejo.md), and GitHub without a
[GitHub App](github-app.md) or the runner's `TSUNE_READ_TOKEN`. There, agents keep the run's token.
[Which token an agent gets](credentials.md#which-token-an-agent-gets) says more.

## How it works

### What the guard checks

A pushed branch acts before anyone reviews it. CI runs its workflows, and a secret in it stays in
the forge's history. So `tsune push` first gets the base branch of the job from the forge. Then it reads
what the branch changes beyond that commit, in plain code. It holds the push when the change:

- touches a protected path, including a file moved out of a protected folder
- changes more files or bytes than the limits allow
- adds what looks like a secret, in a line, in a commit message, or in a commit that a later one
  undoes. In a merge commit, only a line that no parent has counts
- does not pass the pipeline's own scanner, when it names one

A secret is a token of GitHub, Anthropic, OpenAI, AWS or Tsune, or a private key. The value of the
step's forge token, or of a variable in the runner's `env` list, is a secret too.

When the branch has no commits beyond the base branch, `tsune push` pushes nothing, runs no scanner and changes
no commit. It then ends with [exit code 3](step-reference.md#exit-code-3-of-tsune-push-and-tsune-base).

The base branch is `$TSUNE_BASE_BRANCH`, or the default branch of the forge when that is empty. No ref of
the workspace decides the base. Only an [eval job](evals.md#try-a-factory-change-on-past-jobs)
has a fixed commit instead, `$TSUNE_BASE_SHA`.

The change starts where the branch left the base branch. After some merges, a branch left it at more than one
commit. The guard then compares the protected paths with each of these commits. Only in this case, it does not hold a
file that is as the base branch has it now. It takes the limits and the patch for the scanner from one of them.

When the forge does not give the base branch in 5 minutes, or refuses it, `tsune push` sends nothing. The step
fails, and its last line says `pushed nothing, because the forge did not give the base branch`. The
change is saved as `change.patch`. Run the job again from the step when the forge answers.

A commit that a branch of the forge already has is not new, so a secret in it holds nothing. If a commit has
what looks like a secret, the guard asks the forge for the list of its branches. If the branch with that commit
moved on after the job fetched it, the guard can still hold the push. Then a person can allow it.

`tsune push` reads the commit of the job's branch once, checks that commit, and pushes that commit. The guard does
not trust the files that a step wrote in the workspace, also below `.git`:

- **Objects.** Git copies the commits, folders and files that the guard compares into an empty repository of
  Tsune. There, each object has the ID of its content. If the workspace has another content under an ID, the
  object is missing there, and Tsune pushes nothing.
- **History.** The guard needs each commit before the change. A list in the workspace that ends the history early
  does not count. For a shallow clone, `tsune push` gets the missing history from the forge, with its files. The
  workspace stays shallow.

[Pushes that nobody can allow](#pushes-that-nobody-can-allow) says what happens then.

A held push sends nothing. The step fails with `Push held:` and what was found, and saves the change
as `change.patch`.

The guard is in `tsune push`, and an agent that runs `git push` itself would go around it. For this
reason agents get a token that only reads, and the forge refuses their push whatever command makes
it. `tsune push` runs no program that the settings of the repository name, and it pushes to the
repository of the job, whatever `origin` says.
[The git settings that count](step-reference.md#the-git-settings-that-count) has the details.

### The scanner

The scanner runs with `sh -c` in `/`, and not in the workspace. It gets the change as a patch on stdin, with the
text of each file, also of a binary one. Exit status 0 passes the change. Any other status, or a command that is not
there, holds the push. The end of what the scanner prints goes to the step's log, with the secrets that Tsune knows
masked.

The scanner decides about the work of the steps. So it does not get everything that a step gets:

- **Programs.** The shell, the scanner and each other program of its command must be on the `PATH` of the runner.
  Install the scanner there, or write it in the pipeline with `scanner: |`. These entries of `PATH` do not count:
  - `$TSUNE_DIR` and each folder below it, so a name from the factory's `scripts/` does not work
  - the `HOME` of the run and each folder below it. With `login: true` and no sandbox, this is
    [the home of the runner's user](runners.md#what-a-local-step-gets)
  - a link to one of these folders
  - an empty entry and a relative folder
- **Folders.** `HOME`, `XDG_CONFIG_HOME`, `TMPDIR`, `TMP` and `TEMP` are one new empty folder. It goes away after the
  scan, so keep no programs, login or data there.
- **Variables.** Of the environment of the step, the scanner gets only the variables in the table below. Set
  another one, such as a path or a flag, in the command itself. A scanner in Node that needs the network sets
  `NODE_USE_ENV_PROXY=1` there.
- **Keys.** Never put a key into the command, because the command is in git and in the environment of the steps. Put
  the key into a [file on the runner](#a-file-for-the-scanner). A placeholder from
  [`credentials`](credentials.md#keep-keys-out-of-steps) and a variable from `env` do not reach the scanner.
- **Input.** Scan stdin, and do not go to the workspace. A command that scans the present folder scans `/`.
- **Settings.** Take settings only from a [file on the runner](#a-file-for-the-scanner), and never from the
  workspace. For rules of your own, add `--config` with the path of such a file to the example.
- **Pipes.** A pipe has the exit status of its last command. Put the scanner last, so that a missing one holds the
  push.

| Variables that the scanner gets | Use |
| --- | --- |
| `LANG`, `LANGUAGE`, `LC_*`, `TZ`, `TERM` | Language, time zone and terminal |
| `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, also in small letters | The proxy of the runner |
| `SSL_CERT_FILE`, `SSL_CERT_DIR`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, `GIT_SSL_CAINFO` | The certificates that the runner trusts |

The example puts empty lines before the change, because gitleaks can take the start of its input for a file type
that it skips. The line numbers in its output are higher for this reason. With `--ignore-gitleaks-allow`, a comment
in the change does not turn the scan off for its line.

#### A file for the scanner

A file with settings or a key must be where the scanner can read it. The scanner runs in the same sandbox or
container as the step:

| Runner | Where the file must be |
| --- | --- |
| Local, with the sandbox | In a path of [`sandbox.read`](sandbox.md#what-a-sandboxed-step-can-read), or in another place that a step can read |
| Local, without the sandbox | Where the user of the steps can read it |
| Docker or Kubernetes | In the image of the run |

**Caution:** Each step can read what the scanner can read, also a key. Use a key that can do nothing but the scan.
Let no step write the file.

### Pushes that nobody can allow

In these cases `tsune push` pushes nothing, and the step fails with `pushed nothing`, the reason and what to do
next. The job does not show as Push held, and an allowance does not count:

| The reason | What to do |
| --- | --- |
| The workspace is on another branch than `$TSUNE_BRANCH`, or on no branch | Change the step that leaves the branch of the job. Then run the job again from the start |
| The guard cannot check the change, for example because an object is missing, is damaged or has another content than its ID | Run the job again from the start |

The message says if `change.patch` has the work, and if not, why. If it has, you can also apply the patch in a new
clone, look at it and push it. For another branch, the patch has the commits of the branch that is checked out. If
that one has none, the patch has those of the job's branch.

### Pushes and failed steps

`tsune push` checks the change against the push guard, then pushes the commit that it checked to the job's branch.
It pushes to no other branch. When the forge
rejects the push, for example because the token cannot change workflow files, the step fails with
the forge's answer. The job fails, says why, and the merge step never runs. In the shipped pipelines, a job
whose branch has no commits pushes nothing and is done without a pull request.

The job's branch can move during the run. For example, a reviewer pushes a commit to it, or a person
clicks **Update branch** on the forge. Then `tsune push` does these steps once, and the step's log
shows each one:

1. Fetch the job's branch and the base branch.
2. Rebase the job's new commits onto the fetched branch.
3. Check the new change against the push guard.
4. Push again.

The guard keeps the base that it got before the first push.

Behind a gate, `tsune push` does none of these steps and names no co-author. The push fails, and the message names the
step to run the job again from. [New commits on the branch](gates.md#new-commits-on-the-branch) says what to do.

The commits of other people stay on the branch as they are. The push fails as above in each of these
cases, and the patch then holds the job's work as it was before the rebase:

- One of the job's new commits is a merge, is signed, or was made by someone else.
- The branch in the workspace is no longer at the commit that the guard checked.
- The job did not start from the branch on `origin`, or it changed a commit that was pushed already.
- The fetch fails.
- The rebase stops on a conflict, or a file that is not committed is in its way.

If the forge rejects the second push, the step fails with that answer, and the patch holds the
rebased work.

Tsune does not run the repository checks or the [formal checks](checks.md#formal-checks) again after a
rebase. CI runs on the new head. `verify.json` is for the head before the rebase, so a pull request
with formal checks then waits for a person.

The runner removes the workspace when the run ends, so a rejected or held push first saves the
change as `change.patch` in the control directory. It is a `git format-patch` of the commits beyond
the base branch that `tsune push` got from the forge. `format-patch` skips merge commits. When the
branch has one, the patch is one commit of everything that the branch changed since it forked. That
commit includes the merge's resolution. A job merges the base branch in, for example, to resolve a
conflict.

The control plane keeps the patch with the run. Any step can leave `change.patch` the same way. When
any step fails, the job's result is the step's error and the last line that the step wrote to
stderr.

## Limits

- The push guard does not close every path to the token that writes. A script holds that token
  while its agent runs, and the agent may be able to read it from that process. A later step runs
  whatever scripts and build files an agent changed in the workspace. Keep pushing out of your
  agents' prompts, as the shipped ones do. Let the tripwire and the forge's branch rules hold the
  merge.
- An `allow` pattern for a name, such as `.github`, also lets through what is below that name. This counts for later
  changes too, for example when a folder takes the place of the link.
- The guard does not see inside a submodule. It sees only that the commit of the submodule changed.
- A process that an earlier step left running can have the same rights as `tsune push`. The guard does not hold
  against such a process. [The sandbox on Linux](sandbox.md#how-a-step-sees-the-sandbox-on-linux) ends each
  process of a step with the step.
- The search for secrets reads the lines that the change adds to files, and the messages of its commits.
- A shallow clone of a large repository can need more than 5 minutes for its history. Then `tsune push` pushes
  nothing. Clone with the whole history in `checkout`, as the shipped `checkout.sh` does.
- A scanner that is missing from a runner holds every push of that runner's jobs.
- The scanner sees the change as a whole. It does not see a commit that a later commit takes back, and no commit
  message. The search for secrets sees both.
- Tsune gives the scanner no sandbox of its own. On a runner with no sandbox and no
  [step users](sandbox.md#run-steps-as-another-user), a step can replace programs and settings that the runner's
  user can write.
- A process that an earlier step left running as the same user can write in the empty folder of the scanner.
- A scanner that looks in the folders above its `TMPDIR` can find files that a step left there.
- If a scanner asks a server or loads its rules from one, it must fail when it gets no answer. A step can stop that
  connection.
- Tsune does not check if the scanner itself is a link into the home of the run. Install the program outside it.
- If the command of the scanner names a shared folder that steps can write, a step can change what is there.
- In a container, a step can replace [files of the run](runner-security.md#the-runner-in-a-container) that later
  steps use. A step that is root in its container can replace the scanner too. So the guard, with its scanner, is not
  complete there.
- A patch over 4 MiB is not kept. The step's log then says that the change was not saved.
- When the guard holds a push for a secret, the control plane still keeps the change, so that a
  person can allow the push. If the secret is real, revoke it.
- If a change not committed adds what looks like a secret, the run saves no checkpoint. Nobody can
  then allow its held push, but the page still shows `change.patch`.

# Security in the code

Read this page before you change who can do something, how a step runs, or what Tsune trusts. [SECURITY.md](../../SECURITY.md) tells a team what Tsune protects. This page
gives the rules that keep it true. A change can break most of them without a failed test.

## Who can read and write

The forge decides. Tsune never lets a person do more to a repository than the forge does
([ADR 0024](../adr/0024-the-forge-decides-who-may-have-tsune-write.md),
[ADR 0027](../adr/0027-the-forge-decides-who-may-read-a-repositorys-jobs.md)).

- **Declare it.** Each method of the API sets `(tsune.v1.access)` and
  `(tsune.v1.forge_permission)`. Add a call to `writeCalls` or `readCalls` in the access tests of
  `internal/controlplane`.
- **Check before you look.** Go through `JobAccess.Writable` or `Callers.ReadableJob` before you read
  any state. A caller who cannot read a job gets `NOT_FOUND`, so that they do not learn that it exists.
- **Filter in SQL.** Pass a `jobs.Repos` to each query that lists or counts jobs. Its zero value is no
  repository. A filter after the query shows wrong pages and totals.
- **Ask again.** Access can change while a job runs. The engine asks again before it starts a run,
  renews a token, merges, or runs a check again.
- **Fail closed.** No answer from the forge starts nothing and merges nothing. It also ends nothing
  that already started. Only a permanent refusal does.
- **Use IDs.** A login, an email or a name can move to another person. Store the account's ID, and
  compare that.
- **Two people.** Tsune asks the forge about `ActsFor`. `CreatedBy` is only a name to show.
- **Two kinds of read.** `Reads` decides what Tsune shows, and can be hours old. `ReadsAll` decides
  what leaves Tsune, and an admin is no exception. Never use `Reads` to give out a token.

A token of a role that Tsune does not know allows nothing. When a person loses a role or their account,
Tsune revokes the tokens that they own in the same transaction.

## Credentials

A step holds placeholders, not credentials. The [egress proxy](../../internal/egress) puts the value in
a request to a host that the credential is bound to
([ADR 0022](../adr/0022-credentials-stay-in-the-runners-proxy.md)).

- Never put a credential in an argument, a URL, a Git configuration file, `request.json` or an error.
  An error of a key command names the program and its exit status only.
- Never read a secret from `config.yaml` or `runner.yaml`. Its field is `yaml:"-"`.
- Put a rule for what a step may hold in `completeSteps` of `internal/agentrunner/settings.go`. Each runner runs
  these rules when it starts, so a program that fills the settings itself cannot skip them.
- The proxy fills in a header, a Basic pair or a key in a query. It never fills in a body or a path,
  because a host can publish those.
- Give a token as little as it needs. If you widen `githubapp.Permissions`, you widen what every run can
  do. A right that one call needs gets a token of its own, as `RerunPermissions` does.
- A token of the GitHub App is only for the owner that the caller named. GitHub follows a repository to its new
  owner, but Tsune checked the access of a person under the old one. So `internal/githubapp` checks the owner of
  the installation, and the owner of each repository in the answer with the token. It remembers an installation only after
  this check. It drops a token that fails the check, and names it in no error.
- An agent gets the token that only reads. `forgeauth.ForAgent` puts it in place of the one that
  writes. Without `TSUNE_FORGE_AGENT_TOKEN`, the agent keeps the token of its step.
- To remove the tokens of a step, ask `forgeauth.HoldsToken`. It is the only complete list of the
  variables.
- Only the host of a repository can get its token. The credential helper resets each broader helper
  first.
- On a VM, root opens no file in the home of an account. In `scripts/setup-vm.sh` and in
  `docs/vm-deployment.md`, each account reads, writes and deletes its own files. A program of another account gets
  no terminal of root. So start it with `as_account` in the script, and with `runuser -P`, `su -P` or
  `setsid --wait runuser` between pipes on the page. The token of the runner goes to
  `tsune runner set-token`, which runs as the account of the runner. No script reads
  `runner.yaml` itself.
- No command takes a setting, an address or a token from the present folder, because a repository can bring
  such a file. `settingsPath` in `internal/cli` is the one place that finds the folder.
- `state/commands.token` holds a full operator token. Send it only to the address that
  `readControlPlaneURL` gives, and only when that is a loopback address. That function trusts
  `control-plane.json` only while a control plane holds the lock on it. The revision check is no
  protection, because any program can answer it.
- The control plane holds the address that it writes there. For a wildcard in `server.listen`, that is
  `127.0.0.1`. macOS lets another program take that address beside the wildcard, so the control plane
  listens on it too, before it writes the file.
- `tsune start` releases that lock before it frees the port. Keep this order. One exception is left: if a
  listener fails by itself, its port is free for a moment before the lock goes.
- A command with `--url` sends its token only to the address that the person gave, and follows no redirect. So
  make each of its clients of the API with `newClient`.
- A runner also sends its token only to the address that it was given. It refuses each redirect in
  `bearer.RoundTrip` of `api/runner/sdk`, because `http.Client` can give back the redirect of a stream without a
  call of `CheckRedirect`.
- `http.Client` sends a body again on some redirects, and a token to each port of the same host. So the clients
  of Forgejo, of the GitHub App and of the webhook have `redirect.WithinAddress` as their `CheckRedirect`. So do
  those that send a client secret to Linear or GitHub. It follows a redirect only to the same scheme, host and
  port, and only with the same method. Give a new client with a credential the same rule.
- Report an error of such a client through `redirect.Cause`. Else it can show the whole address of a request or
  of a redirect.
- Read the token with `readCommandsToken`, which refuses a link and a file that other users can open.
- Only `tsune start` makes that token: with SQLite, or in the file of `--commands-token-file`. Never make a
  new one while the file exists, because a person who revokes it must stay in control. With SQLite,
  `tsune start` replaces only a full operator token with no owner and no end. With PostgreSQL it replaces none.
- If Tsune cannot write that file, it revokes the token that it made. No error may leave an active token that
  nobody knows of. Only a crash can, and `docs/people.md` says how to find such a token.
- The control plane and a runner give each call of `gh` its token as a value, and the call fails without one.
  Without this, `gh` uses the login that a person stored. Only `StoredToken` in `internal/forge/github` reads
  that login, and only `withGitHubLogin` calls it, after a yes. Before a part of Tsune gets the login that the
  question does not name, ask again, and keep that answer under another word in `state/gh-login`.
- `tsune start` runs a runner beside the secrets of the control plane. Its token stays in memory, so never
  write it to a file, a log or the database. Its port serves only `mountRunnerProtocol`.
- When `config.yaml` gets a setting that names a file with a secret or a folder that controls Tsune, add it to
  `ownPathSettings` in `internal/config`. A path with a secret in `runner.yaml` goes in `Settings.PrivatePaths` in
  `internal/agentrunner`. The sandbox, the loader of the factory and `tsune reload` read these two lists, so a path needs
  no other place. For an option of a command, call `Config.WithPlaces`.
- The loader refuses each path of these lists in a folder of the factory. A page shows only the setting and the name
  of that folder, because a reader must not see a path of the host. Use `factory.PageText` there.
- While the control plane runs, a path counts if the running settings or `config.yaml` on disk name it.
  `Config.LoadAgain` puts the two together. Code that reads factory files from the disk takes the folder from there, or
  from `Config.FactoryOnDisk`, and never from the settings that run.
- A reload applies no path that the start did not close, also when a link now leads to another place. It does
  not see a link inside the factory, or a script that `private_key_command` names without an absolute path.
  When the control plane gets another address, add it to
  `ServerOfRunner.Addresses`. Steps are closed off from both.
- The terminal interface takes `TSUNE_TOKEN` out of its environment before it starts, so that no program that it
  starts can get the token. Never import `lipgloss` or `bubbles`, because `lipgloss` runs `tmux` with the whole
  environment before `main`, in each command of `tsune`. Bubble Tea also runs `tmux` when a view has an image, or
  when it gets no color profile.
- The address of a pull request comes from the server. Only `PageHost` in `internal/tui` decides if a browser gets it. Start
  the browser with one argument and no shell, in `/`, in a session of its own, and with only the variables in
  `passedToBrowser`. Never add a variable there that can hold a secret.
- The output of a step can hold each sequence that controls a terminal. The terminal interface takes it only as `Printed`, which
  only the `Recorder` of `internal/tui` makes, with `termtext.Log`. Put a bar before each row of it, so that none looks like
  a line of Tsune.
- Bubble Tea prints a panic with each secret in it. So `internal/tui` catches a panic first, and `internal/cli`
  masks its text. `guarded` in `internal/tui` does not see a command inside `tea.Batch` or `tea.Sequence`. Put
  each of those behind `guarded` too. `guarded` also does not see another goroutine. So the goroutines behind
  `Follow` in `internal/cli` give a panic to `Follow`, which panics with it again.
- `tsune forge` reads no `config.yaml`, because Git runs it in the folder of any repository.

## What the control plane does not trust

A runner reports what its steps wrote, and an agent can write any of it. The control plane decides from
its own data:

| Input | What the control plane does |
| --- | --- |
| The hand-off to merge | Takes it only from a merge gate run, at the head that it gave that run. It reads the merge policy from the factory and asks `ship.Blocker` again. |
| A review, a diagnosis or held-out tests | Shows them or gives them to the next agent. They never merge anything. It keeps held-out tests only from the merge gate run of an eval. |
| The file of linked jobs | Checks each entry against the job's projects, the step's pipelines and `max`. One bad entry starts none. After a gate, it starts only the plan that it kept when the run paused. |
| The commit of a home repository, the warm setup, the checks | Reads them at a commit that it picks or on the base branch, never on the job's branch. |
| A runner's first hello | Takes it as the most that this token can claim. A later hello cannot add a label. |
| The steps, tools and times of a run | Bounds them, and reports a tool name that is not a name as `other`. |
| `Origin` and `Sec-Fetch-Site` | Refuses a call of another origin to the API, the runner protocol and `/forge/`, reads and valid tokens included. A new route that answers a caller belongs in `isCall`. |
| `Host` | With `server.public_url`, takes a token only at that name, a loopback name or an IP address, because DNS rebinding needs a name. |
| `X-Forwarded-For` | Reads it from the right, and only from `server.trusted_proxies`. |
| The header of the sign-in proxy | Removes it from every request, and counts it only with the proxy's secret. |
| Text on an issue, a comment or a label | Counts it only when its author can write to the repository. Agents get it as data. |

An agent never writes to a tracker, because it reads issue text that anyone can write.

## What the runner does not trust

An earlier step can write anything in the workspace, in `.git` and in the control directory:

- Run Git only through `openWorkspaceGit` in the runner, and through `OpenStepGit` in a command of a step.
  Both give Git settings that Tsune wrote, because a repository can name programs, addresses and files in
  its own. To let one more setting of the repository count, add it to `keptSettings`, if it can name none
  of these.
- In a command outside a step, run Git only through `gitClone` in `internal/cli`, as `tsune blame`, `tsune job start` and
  `tsune setup check --repository` do. It finds the clone by its `.git` with no Git, and runs plain Git at the root. The
  settings in `.git` count, because the clone is the person's own. A file of the repository gives no Git setting.
  A link leads to the clone that it points to, as in Git.
- Give each Git comparison `--ignore-submodules`: `none` for commits, and `all` for the files of a workspace.
  Use `dirty` to compare the commits of the submodules in a workspace. Without the flag, a comparison of
  commits does not show a submodule that changed.
- Take the address of the repository of a job only from the job, never from `origin` in the workspace.
- Show and apply a saved change only through `contract.ReadCheckpoint`. Read and apply it in a
  `cleanGit`, which uses no setting, attribute or ref that a step wrote. Compare the Git IDs before a
  step starts.
- Take the base of a gate only from `noteBase`, which runs right after `checkout`. In a
  command of a step, take the base only from `stepBase` or `baseOf` in `internal/cli`, and give it to
  `internal/ship`. There, `currentBase` asks the forge, and it is the only place with the time limit. Add no flag
  or variable that names another base. A script takes the base from `tsune base`, and gives it to an agent that
  decides. Only `tsune holdout` differs: it runs in an eval job, and its base is always `$TSUNE_BASE_SHA`.
- Give git the whole name of a ref, such as `refs/remotes/origin/main`, because a tag wins over a short name.
  Show a person the short one, through `contract.ShownRef`.
- In a step, start a program that gets a token, and the scanner of the push guard, only from `runner.StepProgram`.
  It leaves out the folder of the job, the home of the run and `sandbox.write`. It also leaves out a link to one of
  them and each relative folder of `PATH`.
  It gives an error for a program that is not on the rest. Start each `gh` in an empty folder, because it starts git
  where it is.
- `StepProgram` takes `sandbox.write` from `TSUNE_WRITE_FOLDERS`. This stops a program that an earlier step left,
  because the runner gives each step the list. It does not stop the step itself, which can change the variable for a
  command that it starts, but already has the token.
- The merge step needs that variable too. The runner takes the folders of `sandbox.write` out of its `PATH`. Only the
  variable stops a program in another folder of `PATH` that is a link into one of them.
- Outside of a step, start a program of the runner only from `sandbox.Programs`, which leaves out each folder that a
  step can write. `tsune start` and `tsune runner` call `Settings.TakeOwnEnvironment` before their first program. It
  removes these folders from the `PATH` of the process, and the certificate files that a step can write. Give a step the `PATH` from before, and look for a harness there.
- Start the scanner in `/`, with one new empty folder for its home and its temporary files. Pass on only
  `scannerVariables` in `internal/cli`, and add none that names a file that a step can write.
- Compare for the push guard only in `ship.GenuineObjects`, which gives each object the ID of its content. The
  workspace says only what to copy there. A list of the workspace never says that the copy is complete.
- Read the commit of the job's branch once, with `jobHead`. Check and push that commit, and never `HEAD`,
  because a process that a step left can move it.
- Name the commit of a push as `<ID>^{commit}`, because git takes an ID alone for the name of a ref first.
- Take what a person allowed only from `PushAllowed` of the run request, through `ship.NamedSecrets`. A
  step can write its own `push-held.json`, but a person reads those findings before they count.
- Read a control file through `readControlBytes`, and any other file that a step can write through
  `ReadRegular`. Both refuse a link and a FIFO, and limit the size.
- Write and remove control files through `writeControlFile` and `removeControlFile`. Remove a run's
  directory with `runner.RemoveAll`.
- Take events only through `Spool`, and a container's result only with the signature of the run's
  `ResultKey`. In a container the steps run as the runner's user.
- Take the key before a step starts, after `HideFromSteps`. The runner must be the first process of the
  container, so that no step can stop it.
- Start the merge step without a shell, and with no folder that a step can write on its `PATH`. Only this
  step gets the pipe of the hand-off.
- Load only the runner's own settings of a harness. A workspace's settings can start hooks and MCP
  servers.
- Give the environment of a program that gets a token, and that is git or starts git, to `appletools.WithoutCache`.
  On macOS, Apple's tools keep a cache of the programs that they start. Tsune's own git and `gh` ignore it, and
  each step in the sandbox gets a new cache file of its own. A program that an earlier step left running can still
  write in the folder of the run.

An approval of a push covers the push of one step. The push guard reads every commit that the push sends,
not only the net change. Its protected paths and those of the tripwire are two lists on purpose. The
push guard decides what can leave the workspace, and the tripwire decides who merges.

The tripwire reads the diff of a branch, and Git can merge a change into a file with another path. So `LookOnce`
merges only when `diffShowsMerge` says that the diff names each file that the merge changes. Read the comparison
and the diff of the same two commits. `Compare` gives the commit of the base branch, and `Diff` takes it. An
answer that an adapter cannot give in full is `Incomplete`, and never a guess.

### The tests of each boundary

The placeholders of a run are bound in two places. A local and a Docker runner use `runner.Credentials`,
and a Kubernetes runner uses `newRun` in `internal/kuberunner/register.go`. They stay apart, because the
first keeps the values and the second sends them to the proxy of the cluster. If you change one, look at
the other.

| Boundary | The test that holds it |
| --- | --- |
| A runner token calls no method of a person | `TestARunnerTokenCallsNoMethodOfAPerson` in `internal/controlplane` |
| A token of the GitHub App is only for the owner that the caller named, and the login of the App stays at the address of GitHub | `TestATokenIsForTheOwnerThatTheCallerNamed`, `TestARememberedInstallationIsForTheOwnerThatTheCallerNamed`, `TestATokenForAnotherOwnerNeverReachesTheCaller` and `TestTheLoginOfTheAppStaysAtTheAddressOfGitHub` in `internal/githubapp` |
| A placeholder gets its value only at its own hosts, on every kind of runner | `TestEveryRunnerBindsTheSamePlaceholdersToTheSameHosts` in `internal/agentrunner` |
| The steps of a local runner are in the sandbox until `runner.yaml` turns it off, also those of `tsune start`, and a runner that cannot run the sandbox does not start | `TestTheStepsOfALocalRunnerAreInTheSandboxUntilTheFileTurnsItOff` in `internal/runnerconfig`, `TestAStepOfARunnerThatSaysNothingAboutTheSandboxReachesNothingOfThePerson` in `internal/e2e`, `TestARunnerThatCannotRunTheSandboxDoesNotStart` in `cmd/tsune` |
| The proxy of a sandboxed runner opens no private address that `sandbox.reach` does not name, and never the address in `control_plane` | `TestTheProxyOfASandboxedRunnerOpensOnlyReach` in `internal/agentrunner`, `TestReachNeverOpensTheControlPlane` in `internal/egress` |
| The proxy is the only way out of a sandboxed step. A step itself finds no name outside of `/etc/hosts`, on macOS except that of its own machine. No step connects to the control plane or takes its port | `TestTheProxyIsTheOnlyWayOutOfASandboxedStep`, `TestTheProxyIsTheOnlyWayOutOfAStepUsersStep` and `TestTheNetworkOfAStepClosesThePortsOfAControlPlane`. For macOS also `TestASandboxedStepLooksUpNoNameWithoutTheProxy`, and only on GitHub `TestAppleNetworkReachesNoOtherMachineFromAStep` and `TestAppleNetworkListensOnNoClosedPortFromAStep`, in `internal/agentrunner`, `TestNoOpenPortOpensAClosedPort` in `internal/sandbox` |
| On Linux, a step starts only after the runner has its ports, and a runner that cannot give a step a network of its own does not start | `TestAStepRunsOnlyAfterTheRunnerHasItsListener` and `TestTheRunnerDoesNotStartWhereAStepGetsNoNetworkOfItsOwn` in `internal/agentrunner` |
| A checkpoint is an error when one of its Git commands does not start | `TestACheckpointIsAnErrorWhenOneOfItsGitCommandsDoesNotStart` in `internal/runner` |
| On macOS, a step does not start when the runner cannot see which ports are in use | `TestAStepStartsOnlyWhenTheRunnerSeesThePortsInUse` in `internal/sandbox` |
| A sandboxed step reads and writes no protected path, and a runner that would let a step move one does not start | `TestSandboxReadOpensNoProtectedPath` and `TestARunnerDoesNotStartWhenAStepCouldMoveAProtectedPath` in `internal/agentrunner`, `TestAStepReadsNeitherTheSettingsNorTheStateBesideThem` in `internal/cli` |
| A path in `sandbox.read` or `sandbox.write` stays the one that the person named, also after a new start | `TestAFolderOfTheSandboxStaysTheOneThatThePersonNamed` in `internal/cli`, and for macOS `TestAWriteFolderStaysTheSameWhenAStepExchangesItOrUsesAnotherCase`. For Linux also `TestBubblewrapOpensTheOuterOfTwoWritableFoldersAndHoldsTheInner` in `internal/sandbox` |
| The runner and `tsune start` start no program that a step can change | `TestTheRunnerStartsNoProgramThatAStepMade` in `internal/agentrunner`, `TestStartTakesNoProgramThatAStepCanChange` in `internal/cli` |
| The merge step and a command of `tsune` with the forge token start no program that an earlier step left in `sandbox.write` | `TestTheProgramsOfAStepWithATokenComeFromNoWriteFolder` in `internal/runner`, `TestACommandInAStepStartsNoGitHubProgramFromAWriteFolder` in `internal/cli` |
| The runner copies no login that a step can change | `TestTheRunnerCopiesNoLoginThatAStepCanChange` in `internal/agentrunner`, `TestACheckOfTheRunnerRefusesALoginThatAStepCanChange` in `internal/cli`, and for macOS `TestTheRunnerCopiesNoLoginThatHasTwoNamesOnTheDisk` in `internal/agentrunner` |
| A link or a certificate file that a step can change opens no other file | `TestAFolderOfPATHThatAStepCanWriteOpensNoOtherFolder` and `TestTheCertificatesOfARunHoldNoOtherFile` in `internal/agentrunner` |
| Each new setting is private or holds no secret file | `TestEachSettingOfALocalRunnerIsProtectedOrHoldsNoSecretFile` in `internal/agentrunner`, `TestEachSettingOfTheServerIsPrivateOrHoldsNoSecretFile` in `internal/config` |
| No call gives a protected path or a container engine a second name | `TestNoCopyOfAFolderHoldsAProtectedPath` and `TestNoCallGivesAContainerEngineAnotherName` in `internal/agentrunner`, on macOS |
| No step can write or make a factory file beside the settings or in `~/.tsune`, or write the program that runs | `TestRunnerStartRefusesToLetAStepWriteTheFactory`, `TestNoRunnerStartsWhenAStepCouldWriteOrMakeAFactoryFileBesideItsSettings`, `TestAStepReadsAFolderOfThePersonThatIsALinkAndWritesNone`, `TestStartMakesNoFactoryFolderForAStepBesideItsSettings` and `TestRunnerStartRefusesToLetAStepWriteTsune` in `internal/cli`, `TestNoStepMakesAFactoryFileInTheFolderOfTsune` in `internal/agentrunner` |
| A setting that names a secret, a database or a run where the loader of the factory reads stops the start | `TestNoSettingPutsASecretOrARunWhereTheLoaderReads` and `TestNoSettingPutsASecretOrARunIntoAFolderThatServerFactoryNames` in `internal/cli` |
| A reload, the factory page and an eval refuse a factory with a secret that the running or the written settings name | `TestASecretThatTheWrittenSettingsNameStaysOutOfTheFactory` and `TestASecretThatOnlyTheRunningSettingsNameStaysOutOfTheFactory` in `internal/controlplane` |
| No step uses the SSH agent or takes its place | `TestSandboxWriteGivesNoStepTheSSHAgent` in `internal/agentrunner` |
| The list of those hosts holds no other host | `TestATokenGoesOnlyToTheHostsOfItsForge` and `TestTheCredentialsOfARunNameTheirHostsAndNoOther` in `internal/runner`, `TestTheRunsTokensReachNoContainerOfThePod` in `internal/kuberunner` |
| A run that has no token for a repository starts no step | `TestNoRunnerStartsARunThatCannotReadARepository` in `internal/agentrunner` |
| No container of a Pod gets a token of its run | `TestTheRunsTokensReachNoContainerOfThePod` in `internal/kuberunner` |
| A result counts only with the signature of its run | `TestOnlyTheRunsKeyOpensItsResult` in `internal/runner`, `TestAResultTheRunsKeyDidNotSignIsRefused` in `internal/dockerrunner` |
| Only the next event of a run reaches the runner's log | `TestTheSpoolLeavesOutWhatFollowsAGap` in `internal/runner`, `TestOnlyTheNextEventReachesTheSpool` in `internal/kuberunner` |
| No step starts after a gate from a commit or a file that the gate did not show | `TestAnHonestJobGoesOnAfterItsGate`, `TestNoStepGetsAFileThatItsGateDidNotShow` and `TestARestoreRefusesAChangeThatIsNotTheSavedOne` in `internal/runner`, `TestTheForgeGetsTheChangeThatTheGateShowed` in `internal/e2e` |
| An approval counts only for commits that its gate showed, and Tsune reads the branch by its full name | `TestAnApprovalReadsTheBranchByItsFullName` and `TestAnApprovalOfACommitOnTheForgeNeedsTheBaseBranch` in `internal/engine`, `TestAJobMergesTheCommitsOfAPersonAndPushesWhatItsGateShowed` and `TestNothingIsPushedWhenTheGateDoesNotKnowTheBaseBranch` in `internal/e2e` |
| A gate stops each secret that no person saw in the findings of a held push | `TestAPersonAllowsOnlyTheSecretsThatTheySaw` and `TestAGateStopsASecretThatCameAfterTheAllowedPush` in `internal/runner` |
| The files of a repository change no step outside the work part of a pipeline, and nothing that such a step reads. They run no command, name no program and raise no limit. They take no file of the person away from a run | `TestNoRepositoryReachesAGuardrail`, `TestARunKeepsEachFileOfThePersonThatAStepOutsideTheWorkPartCanRead`, `TestSomebodyDecidesForEachKeyOfTheLoaderIfARepositoryCanUseIt`, `TestEachClosedKeyFailsTheJobAlsoWithNoValue` and `TestAWorkPartThatCouldHoldAGuardrailStopsTheLoad` in `internal/factory` |
| `tsune setup check --repository` follows no link in a clone, and refuses the files that a forge refuses | `TestSetupCheckShowsNothingFromOutsideOfTheFoldersOfAClone` and `TestAFolderOfACloneFollowsTheRulesOfAForge` in `internal/cli` |
| Outside a step, `tsune blame`, `tsune job start` and `tsune setup check --repository` find the clone by its `.git`, and use no Git setting from the files of the repository | `TestBlameUsesNoGitSettingFromTheFilesOfARepository`, `TestStartUsesNoGitSettingFromTheFilesOfARepository`, `TestSetupCheckUsesNoGitSettingFromTheFilesOfARepository`, `TestAFolderWhoseGitFolderIsEmptyIsNoClone` and `TestABareRepositoryIsNoClone` in `internal/cli` |
| In a run with files of a repository, each step outside the work part gets exactly what it gets without them. The runner writes only agents and skills, and gives none of them the right to run | `TestARunWithRepositoryFilesGivesEachOtherStepWhatARunWithoutThemGivesIt` and `TestNoVariableOfAJobOrARunnerOpensTheRepositoryFilesToAnotherStep` in `internal/cli`, `TestEachKindOfStepOutsideTheWorkPartGetsWhatARunWithoutRepositoryFilesGivesIt`, `TestTheRunnerWritesNoRepositoryFileOutsideItsAgentsAndSkills` and `TestTheFilesOfTheRepositoryKeepTheirBytesAndNeverRun` in `internal/runner` |
| No sandboxed step changes the files of the repository | `TestNoSandboxedStepChangesTheFilesOfTheRepository` in `internal/agentrunner` |
| Each decision about a job uses the repository files that the job holds, and no other ones. A job that lost them never runs without them, and when the job holds other files now, a late look neither queues a run with old steps nor fails the new turn of the job | `TestEachWayToGoOnKeepsTheStepsOfTheRepository`, `TestOneCallGivesEachJobThePipelineOfItsOwnRepository`, `TestAJobThatLostItsFilesFailsAndNeverRunsWithoutThem`, `TestALookThatIsLateQueuesNoRunWithTheOldSteps`, `TestALookThatIsLateFailsNoNewTurnOfTheJob` and `TestNoOrderOfEventsLeavesOutAGateOrLosesSavedWork` in `internal/engine`, `TestARunIsForTheFilesThatItsJobHoldsNow` in `internal/jobs/store` |
| No run starts before Tsune read the files of its repository. A refusal of the forge fails the job at once, and a forge that does not answer fails it after 10 minutes | `TestAnErrorOfTheForgeFailsTheJobWithItsReason`, `TestAJobFailsAfterTenMinutesWithNoAnswer`, `TestFilesThatTsuneCannotTakeFailTheJobWithTheirName` and `TestNoCallWaitsForTheForge` in `internal/engine` |
| All files of a job are of one commit, and that commit is on the default branch. Tsune names the branch in full, so no tag and no other branch can take its place | `TestANewJobTakesTheFilesOfTheDefaultBranch` and `TestAllFilesOfAJobAreOfOneCommit` in `internal/engine`, `TestAJobTakesItsAgentAndSkillFromTheDefaultBranchAndNeverFromItsOwn` in `internal/e2e` |
| A read of the forge decides nothing about a turn that began after it, also when it fails | `TestATurnThatBeginsDuringAReadGetsTheFilesOfItsOwnRead` and `TestACancelDuringTheReadStays` in `internal/engine`, `TestAReadThatBeganBeforeAChangeOfItsJobChangesNothing` in `internal/jobs/store` |
| A forge that is slow holds only the jobs that read from it, for 2 minutes at most | `TestTheWholeReadOfARepositoryHasTwoMinutes`, `TestOtherJobsGoOnWhileOneReads` and `TestNoCallWaitsForTheForge` in `internal/engine`, `TestCallsDoNotWaitForTheForgeThatAJobReads` in `internal/controlplane` |
| The reason of a read that failed shows no token, no address with a login and no content of a file. The log hides tokens and logins, and has one line | `TestAnErrorOfTheForgeFailsTheJobWithItsReason`, `TestTheLogOfAFailedReadShowsNoSecret` and `TestFilesThatTsuneCannotTakeFailTheJobWithTheirName` in `internal/engine` |
| A message shows a name from a repository, and each finding of a held push, only as code. It has no effect in a comment, also when Tsune cuts the text | `TestATextOfARepositoryHasNoEffectInAComment`, `TestAShortenedReasonOnATrackerKeepsItsCodeClosed`, `TestATruncatedMessageLeavesNoCodeOpen`, `TestAShortenedMessageKeepsTheStartOfABlockOfCode` and `TestANoteShowsATextOfARepositoryOnlyAsCode` in `internal/engine`, `TestAHeldPushNamesAFileOnlyAsCodeInItsComment` in `internal/e2e` |
| A note about a file of a repository has one line in the output of a run, with `Note: ` at its start and no control character. So it imitates no line of a step | `TestProtocolConformance` in `internal/agentrunner`, `TestTheOutputOfARunBeginsWithItsNotes` in `internal/runner`, `TestANoteShowsATextOfARepositoryOnlyAsCode` in `internal/engine` |
| A merge gate run takes nothing from the repository of its job | `TestAMergeGateRunTakesNothingFromTheRepository` in `internal/engine` |
| An agent of a repository names no program | `TestAnAgentOfTheRepositoryStartsOnlyAHarnessThatTsuneKnows` in `internal/cli` |
| Under a limit in dollars, an agent or a step of a repository does not start, stops or fails when nobody knows its cost | `TestADollarLimitHoldsWhatTheRepositoryChose` and `TestTheWorkEndsWithTheStepWhoseCostNobodyKnows` in `internal/cli`, `TestAPiAgentOfARepositoryStopsAtItsFirstUnknownCost` and `TestAnAgentThatEndsAtAnUnknownCostFailsOnlyForARepository` in `internal/harness` |
| A pull request whose diff changes a file in `.tsune/` waits for a person | `TestEachChangeOfTheTsuneFolderWaitsForAPerson` in `internal/ship` |
| A person sees each merge that changes a protected path, also when Git moves the change to that path | `TestAPersonSeesEachMergeThatChangesAProtectedPath` and `TestTheLastLookReadsTheDiffSinceTheBaseBranchOfNow` in `internal/ship`, `CompareContract` in `internal/forge/forgetest` |
| Both lists of protected paths read a name as a Mac does | `TestTheTripwireReadsANameAsAMacDoes` and `TestThePushGuardReadsANameAsAMacDoes` in `internal/ship` |
| A person approves only a change that is on the page | “nobody approves a change that is not on the page” in `web/src/features/job/page.test.ts` |
| What a step left running ends before the merge step starts, and no step inherits the file that says a push was held | `TestTheEffectsOfARunKeepTheirOrder` in `internal/runner` |

## Text that leaves a run

- Mask first, then cut. A cut can leave a part of a secret that no mask finds.
- A message of a job goes into a comment on the forge. Show a text of a stranger there with `markdown.Code`, and
  cut a message only with `markdown.Cut`.
- Put a pattern for a secret only in `internal/platform/mask`, so that a fix reaches every caller.
- `forge.CheckOutput` is raw, and the change's own code can write to it. Only `ship.QuoteCheckOutput`
  puts it in a prompt.
- A span, a metric label and a notification hold no text that a person or a model wrote. Before you add
  an attribute or a label, say where its values come from.
- The raw stream of a harness never leaves the runner, because it holds the input and output of tools.
- The API answers a failure on its own side with `internal error`, and logs the cause.

## Limits of the sandbox

[Runner security](../runner-security.md) says what each kind of runner protects. These limits matter
when you change `internal/sandbox`, `internal/egress` or a connector:

- The proxy of the runner is the only way out of a sandboxed step.
- On macOS, `Policy.Wrap` opens only the port of the proxy, and `Policy.WrapStep` also opens the free ports of this
  machine. Use `Wrap` for a program that the runner starts itself, such as Git.
- Under bubblewrap, a step has an empty network. Never add `--share-net`, also not as a fallback.
- `internal/sandbox/handover.go` opens the ports of `Network` in that network. The program of the runner starts
  inside the sandbox, listens there, passes the listeners to the runner over a socket, and waits for the answer.
  Then it becomes the command. The runner carries each connection to the same port of this machine.
- So each program that starts a sandboxed step calls `sandbox.BecomeStep` first in `main`. A test program does it
  in `TestMain`. Without that call, the sandbox refuses to start on Linux.
- A Git command that did not start is no answer of Git. Ask a yes or no question with `workspaceGit.answer`, because
  bwrap and Git can end with the same exit code. Otherwise a checkpoint could lack a change, and a gate would not show
  it.
- The program that opens the ports runs with the rights and the environment of the step. The runner trusts it only
  because it runs before the command. So the command must never get the socket.
- The rules for ports come last in the Seatbelt profile. Their order is: the ports in use, `sandbox.reach`, the
  ports of a control plane, the proxy. Give each new rule a filter, because a rule with none does not lift a rule
  that has one.
- Seatbelt takes the address of another machine as `localhost` in some cases over IPv6. So each rule that lets
  a step connect names IPv4: `remote ip4` or `remote tcp4`, never `remote ip`.
- `netstat` and `sysctl` give a child of the runner an empty list of sockets, and no error. So the look at the
  ports counts only if the list has the runner's own proxy.
- The list of `nettop` can lack a port, and the name of a program can look like a socket in it. So the list is a
  second line. Protect a port that must stay closed with `Network.Closed`.
- The profile refuses the options that tie a socket to an interface. That is a second line too. The rules for
  addresses keep other machines out.
- The profile also refuses the options that join a multicast group, because a group could bring in data from the
  local network. Seatbelt compares only the number of an option, not its level. Before you add a number, look for
  the same number at each other level.
- Check an address in the proxy, never a name, and connect to the address that you checked. A second
  lookup can give another one.
- A tool that goes around the proxy sends a placeholder. So `NO_PROXY` must never name a host that a
  credential is bound to.
- Under bubblewrap, a step also reaches each Unix socket at a path that it can see. Seatbelt lets it reach none outside its run and its `sandbox.write` paths.
- `Settings.PrivatePaths` in `internal/agentrunner` is the list of the paths with a secret or the data of runs. The
  sandbox and the loader of the factory both read it. `Settings.protectedPaths` adds `~/.tsune` and `sandbox.deny`. A program that knows
  more of them, such as a command that starts the server, adds them to `Sandbox.Deny`. Put a new secret
  file of Tsune in `state/` or `~/.tsune`, which are closed whole.
- Seatbelt takes the last rule that matches, and bubblewrap mounts in order. So the protected paths come
  after the paths that a step can use. Then the run opens again, and its read-only paths close. The
  container engines come last.
- In Seatbelt, a rule for one operation, such as `file-read-data`, wins over a later rule for
  `file-read*`. Close and open the same operation.
- The sandbox closes a path by its name. So a step must not give that path, or a folder above it, a second
  name. If you allow a new operation on files, add it to `folderCalls` in the tests of
  `internal/agentrunner`.
- Resolve `Sandbox.Read` and `Sandbox.Write` only with `sandbox.ResolveOpen`. It refuses a link that a step can change.
  `Policy.Held` keeps each path of `Write`, and the folders between two of them, in its place.
- The runner copies logins outside of the sandbox. So `Login.checkCopies` in `internal/agentrunner` refuses a path that a
  step can change. Add a new login that the runner copies on its own to `runner.LoginFiles`, which it checks too.
- `Sandbox.Unwritable` has the paths that a step can read but not write. A command that knows
  `server.factory` adds it there. A new file that decides what Tsune does belongs in this list.
- When the loader gets a new name at the top of the factory, add it to `factoryNames` in `internal/agentrunner`
  too. That package cannot import the loader.
- Give the sandbox a protected path as the person wrote it. It resolves the links itself, because a step
  that can change a link on the way can move the path.
- A path goes to the launcher as one argument or parameter, never as a part of a rule.
- Call a launcher by its absolute path. Refuse to start when it cannot sandbox a trivial command. Never
  run the step without it.
- `bwrap` runs without `--die-with-parent`, which would kill a step before its time to clean up ends.
- A step must never reach the socket of a container engine, because it could start a container outside
  the sandbox.
- A container on Docker's default bridge reaches what the host reaches, a cloud metadata address
  included.
- The proxy hides values in answers on a best effort. It cannot see past a WebSocket upgrade, or a value
  that the host encodes.
- The role of a Kubernetes runner can read the Secret that it names. Its code asks only for the name.

## Files that instruct agents

An agent follows `AGENTS.md` and the pages in `docs/dev/`. So the
[merge policy](../../.tsune/merge-policy.md) sends a change of them to a person. The default push guard
and the tripwire protect `AGENTS.md` by name in every folder. They do not know a page in `docs/`.

# Quick start

Run Tsune on your machine, and take one small change from a prompt to a merged pull request. One command
starts the control plane and a runner for the steps of the job. An agent does the work, and you merge the result
on GitHub.

Tsune runs each step in a [sandbox](sandbox.md), which closes your home folder to the agents. It has
[some gaps](runner-security.md#the-local-sandbox), and most of them are on macOS. If your machine cannot run the
sandbox, `tsune start` stops and says what to do.

You need these:

- macOS or Linux, with Git
- the GitHub CLI, `gh`
- Claude Code, `claude`, on your `PATH`, with a Claude subscription or an API key. You can
  [use another agent](#use-another-agent)
- a GitHub repository that you can push to
- on Linux, bubblewrap and what it needs, as
  [Prepare a Linux host for the sandbox](sandbox.md#prepare-a-linux-host-for-the-sandbox) says

[Docker](docker.md) runs Tsune in one container instead.

## Install Tsune

> **Note:** No release of Tsune exists yet, so you build it from source. After the first release, the script in
> [Install](../README.md#install) does this for you.

You need Git, and Go at the version in [`.tool-versions`](../.tool-versions).

1. Get the source, and build Tsune into a folder on your `PATH`:

   ```sh
   git clone https://github.com/LeonBerner/tsune.git
   cd tsune
   mkdir -p ~/.local/bin
   go build -o ~/.local/bin/tsune ./cmd/tsune
   export PATH="$HOME/.local/bin:$PATH"
   ```

2. Add the last line to the profile of your shell, such as `~/.zshrc`. A new terminal does not have it.
3. Check that your shell finds the program:

   ```sh
   tsune version
   ```

This build has no web app, and this page does not need one. To have the web app too, install `just` and
Node.js, run `just build`, and copy `bin/tsune` to the same folder.

## Prepare the logins

The `workflow` scope of GitHub lets a job push a change to `.github/workflows/`. Such a change can run at once, so Tsune
holds the push until a person [allows it](push-guard.md#allow-a-held-push).

**Warning:** On macOS, do not export a token in the profile of your shell. A step in the sandbox can read the
environment of most of your other programs. The sandbox also does not hide your keychain, and your login of `gh` can be
there. [The local sandbox](runner-security.md#the-local-sandbox) has these gaps.

1. Sign in to GitHub:

   ```sh
   gh auth login --scopes workflow
   ```

   If you are signed in already, run `gh auth refresh --scopes workflow` instead.
2. Make a token for Claude Code. The command opens the browser, and then prints the token once.

   ```sh
   claude setup-token
   ```

   A step in the sandbox does not find your own login of Claude Code, so it needs this token. If you use an API
   key, go on with the next step.
3. Export the token, or export your API key as `ANTHROPIC_API_KEY`:

   ```sh
   export CLAUDE_CODE_OAUTH_TOKEN=<the token>
   ```

   A new terminal does not have this token, so export it there again before you start Tsune. A
   [file can hold it](credentials.md#keep-keys-out-of-steps) too.

## Start Tsune

**Warning:** With your login of the GitHub CLI, Tsune can read, comment, change issues and pull requests, and merge
on GitHub as you. The steps of your jobs and their agents can use the login too. To limit this, export a fine-grained
token as `GH_TOKEN` before you start Tsune. [The login of the GitHub CLI](credentials.md#the-login-of-the-github-cli)
says more.

1. In the same terminal, start Tsune:

   ```sh
   tsune start
   ```

2. When Tsune asks if it can use your login of the GitHub CLI, type `y` and press Enter.
   It keeps the answer for the next start. With `GH_TOKEN`, it does not ask.

Tsune makes the folder `~/.tsune` for its state, and needs no settings file. It says which key the agents use,
which agents it found, and which GitHub account it works as. It also warns that the agents can push with the token
that Tsune uses. This holds until you give them a [token that only reads](credentials.md#which-token-an-agent-gets), such as
`TSUNE_READ_TOKEN`. Tsune is ready when it prints its address:

```text
tsune: control plane listening on http://127.0.0.1:7331
```

Leave Tsune open in this terminal. To stop it, press Ctrl+C. It ends the steps that run, and the next start runs
them again.

## Start a job

1. In another terminal, connect your repository. Replace `owner/name` with its name:

   ```sh
   tsune project add owner/name
   ```

2. Start a job with a small change that you can judge at a look:

   ```sh
   tsune job start --repo owner/name "Add a sentence to the README that says hello"
   ```

The agent works on a branch of its own. Then Tsune opens a pull request, and a second agent judges its risk.

## Answer in the inbox

The inbox shows the jobs that need you, one at a time. While the agent works, no job needs you, so you do not have to
wait there.

1. Open the inbox:

   ```sh
   tsune
   ```

2. To see the job at work, press `w`, and then `1`. Press `l` to read what its steps print.
   To go back, press Esc until you see the inbox.
3. When the inbox asks `Merge?`, press `o`. Your browser opens the pull request.

   ```text
     Merge?   Press o to open #7 on github.com
     One sentence in the README.
     Left open: auto-merge is off. https://github.com/owner/name/pull/7
   ```

4. Read the change on GitHub, and merge the pull request there.

Tsune merges nothing by itself until you turn on [auto-merge](merging.md). It looks at the pull request about
once a minute. When it sees your merge, the job is done, and the inbox says `Somebody answered this job`. Any key
goes on. Then `e` shows the jobs that ended, and `q` closes the inbox.

If the inbox asks something else, such as `Failed`, press `l` to read what the step printed.
[The terminal interface](terminal.md) explains each question. Each action is
[a command](commands.md#commands-of-a-person) too, such as `tsune job show <job>`.

## Use another agent

The built-in agents use `claude`. Tsune also runs `codex`, `pi` and `agy`.

1. Copy each agent that you want to change into your folder, for example:

   ```sh
   tsune setup eject agents/implement.md
   ```

2. Set `harness` in the copy, as [Agents and skills](agents-and-skills.md) says, and put that CLI on your `PATH`.
3. Give the agent its key or its login. Tsune uses an exported `OPENAI_API_KEY` for Codex by itself.
   [Credentials](credentials.md) has each other case.
4. Stop Tsune, and start it again. It looks for agents and keys only when it starts.

`tsune setup show` lists the built-in files. Each file in `agents/` that you do not change still needs `claude`.

## Next steps

- **Your settings.** To change a default, run `tsune init`. It writes a `config.yaml` and a `runner.yaml` with
  comments. From then on, `runner.yaml` must name the key of your agents, as
  [Configuration](configuration.md#what-tsune-init-writes) says.
- **Your pipeline.** A pipeline is the list of steps that a job runs. To add a step, a check or a gate where the job
  waits for you, read [Pipelines](pipelines.md).
- **Your repository.** It can say how an agent works on it, with [its own agents and skills](repository-files.md).
- **The web app.** Build Tsune [with the web app](#install-tsune). Run `tsune token create me`, open the address of
  Tsune in your browser, and sign in with the token that the command printed.
- **Issues.** A label on a [GitHub issue](github-issues.md#set-it-up) can start a job, and so can a
  [Linear issue](linear.md#set-it-up) that you give to Tsune.
- **Forgejo.** To work on repositories on a Forgejo server, such as Codeberg, see [Forgejo](forgejo.md).
- **A team.** The pull requests come from the account that Tsune uses. For a team, use a
  [GitHub App](github-app.md). Each run then gets a token for its own repository that lasts an hour. Tsune can
  run [on a VM](vm-deployment.md), and [each person](people.md) can have an account.

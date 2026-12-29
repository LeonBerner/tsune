package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/api/runner/sdk"
	"github.com/LeonBerner/tsune/internal/agentrunner"
	"github.com/LeonBerner/tsune/internal/forge"
	githubforge "github.com/LeonBerner/tsune/internal/forge/github"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/step/contract"
	"github.com/spf13/cobra"
)

// macOS has this file only when Claude Code cannot use the keychain.
const claudeLoginFile = ".claude/.credentials.json"

var claudeSignIns = []string{
	"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
}

func newRunnerCommand(options *commandOptions) *cobra.Command {
	root := newGroup("runner", "Run agents for a control plane", "")
	root.AddCommand(&cobra.Command{
		Use:   "start",
		Short: "Start taking work from the control plane",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			runnerConfig, err := loadRunnerConfig(options)
			if err != nil {
				return err
			}
			settings, err := settingsPath(options.configPath, runnerFile)
			if err != nil {
				return err
			}
			if err := prepareRunnerState(options, runnerConfig); errors.Is(err, errNoFolder) {
				// A machine that only runs steps needs a token, and the advice of errNoFolder is for a server.
				return cmp.Or(checkRunnerToken(runnerConfig, settings), err)
			} else if err != nil {
				return err
			}
			daemon, err := newDaemon(command.Context(), options, runnerConfig, settings)
			if err != nil {
				return err
			}
			fmt.Fprintf(options.stderr, "tsune: runner connecting to %s\n", runnerConfig.ControlPlane)
			return daemon.Run(command.Context())
		},
	})
	var repository string
	check := &cobra.Command{
		Use:   "check",
		Short: "Run one step that reaches a repository, to prove this runner works",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			runnerConfig, err := loadRunnerConfig(options)
			if err != nil {
				return err
			}
			if err := prepareRunnerState(options, runnerConfig); err != nil {
				return err
			}
			runnerConfig.Sandbox.OnlyCheck = true
			if runnerConfig, err = runnerConfig.TakeOwnEnvironment("gh"); err != nil {
				return err
			}
			executor, err := newExecutor(command.Context(), options, runnerConfig)
			if err != nil {
				return err
			}
			return agentrunner.Check(command.Context(), executor, runnerConfig, repository, options.stdout)
		},
	}
	check.Flags().StringVar(&repository, "repo", "", "repository to reach, as owner/name on GitHub or host/owner/name")
	_ = check.MarkFlagRequired("repo")
	root.AddCommand(check)
	root.AddCommand(newSetTokenCommand(options))
	return root
}

func newDaemon(ctx context.Context, options *commandOptions, runnerConfig agentrunner.Settings, settings string) (*agentrunner.Daemon, error) {
	runnerConfig, err := runnerConfig.TakeOwnEnvironment("gh")
	if err != nil {
		return nil, err
	}
	executor, err := newExecutor(ctx, options, runnerConfig)
	if err != nil {
		return nil, err
	}
	if err := checkRunnerToken(runnerConfig, settings); err != nil {
		return nil, err
	}
	warnAboutSignIn(options.stderr, runnerConfig, settings)
	warnAboutClaudeLogin(options.stderr, runnerConfig, settings)
	daemon, err := agentrunner.NewDaemon(runnerConfig, executor, options.stderr)
	if err != nil {
		return nil, err
	}
	logRunnerStartup(options.stderr, runnerConfig, daemon)
	return daemon, nil
}

func checkRunnerToken(runnerConfig agentrunner.Settings, settings string) error {
	_, err := runnerConfig.Token()
	if errors.Is(err, fs.ErrNotExist) {
		var flag string
		server := filepath.Join(filepath.Dir(settings), configFile)
		if _, err := os.Stat(server); err == nil {
			flag = configFlagFor(server)
		}
		var elsewhere string
		if _, err := os.Stat(filepath.Dir(settings)); errors.Is(err, fs.ErrNotExist) {
			elsewhere = ". If your settings are in another folder, name the runner.yaml there with --config"
		}
		return fmt.Errorf("%w. Make a token on the machine of the server with tsune token create <name> --runner%s, and save it in that file. For a server on another machine, set control_plane in %s%s", err, flag, settings, elsewhere)
	}
	return err
}

func warnAboutSignIn(stderr io.Writer, runnerConfig agentrunner.Settings, settings string) {
	if len(runnerConfig.Credentials)+len(runnerConfig.EffectiveEnv()) > 0 || runnerConfig.Login.Enabled {
		return
	}
	remedy := "name a key in credentials, such as CLAUDE_CODE_OAUTH_TOKEN from claude setup-token"
	if runnerConfig.Local() {
		remedy += ", or set login: true to use the logins of Codex and Pi on this machine,"
	}
	remedy += " in " + settings
	if runnerConfig.InServer() && runnerConfig.TakesExportedKeys() {
		remedy = "export a key such as ANTHROPIC_API_KEY and start again, " + remedy
		if _, err := runnerConfig.LookPath("claude"); err == nil {
			remedy = "for Claude Code, run claude setup-token, export the token as CLAUDE_CODE_OAUTH_TOKEN, and start again"
		}
	}
	fmt.Fprintf(stderr, "tsune: warning: the agents of this runner have no way to sign in; %s\n", remedy)
}

// A step user passes through the state folder to its run.
func stateMode(runnerConfig agentrunner.Settings) fs.FileMode {
	if len(runnerConfig.StepUsers) > 0 {
		return 0o711
	}
	return 0o700
}

func warnAboutClaudeLogin(stderr io.Writer, runnerConfig agentrunner.Settings, settings string) {
	if !runnerConfig.Login.Enabled || !runnerConfig.Sandbox.Enabled || copiesClaudeLogin(runnerConfig.Login.Copy) {
		return
	}
	if _, err := runnerConfig.LookPath("claude"); err != nil {
		return
	}
	names := runnerConfig.EffectiveEnv()
	for _, credential := range runnerConfig.Credentials {
		names = append(names, credential.Name)
	}
	if slices.ContainsFunc(names, func(name string) bool { return slices.Contains(claudeSignIns, name) }) {
		return
	}
	fmt.Fprintf(stderr, "tsune: warning: if an agent uses Claude Code, run claude setup-token, export the token as CLAUDE_CODE_OAUTH_TOKEN, and name that in credentials in %s, because a step in the sandbox does not find your login\n", settings)
}

func copiesClaudeLogin(paths []string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(home, claudeLoginFile)); err != nil {
		return false
	}
	return slices.Contains(paths, claudeLoginFile) || slices.Contains(paths, filepath.Dir(claudeLoginFile))
}

func prepareRunnerState(options *commandOptions, runnerConfig agentrunner.Settings) error {
	err := prepareStateFor(options.configPath, stateMode(runnerConfig), runnerConfig.TokenFile, runnerConfig.DataDirectory)
	if err == nil || errors.Is(err, errNoFolder) || errors.Is(err, errForeignState) {
		return err
	}
	fmt.Fprintf(options.stderr, "tsune: warning: %s\n", err)
	return nil
}

func newExecutor(ctx context.Context, options *commandOptions, runnerConfig agentrunner.Settings) (executor sdk.Executor, err error) {
	switch {
	case runnerConfig.Kubernetes != nil:
		return agentrunner.NewKubernetes(runnerConfig)
	case runnerConfig.Docker != nil:
		executor, err = agentrunner.NewDocker(ctx, runnerConfig, options.stderr)
	default:
		executor, err = agentrunner.NewLocal(runnerConfig, options.stderr)
	}
	if err == nil {
		getenv := runnerConfig.EnvironmentOfRuns(os.Getenv)
		if strings.TrimSpace(os.Getenv(forge.GitHubTokenEnv)) != "" {
			warnAboutAgentToken(options.stderr, getenv)
		} else if getenv(forge.GitHubTokenEnv) != "" && strings.TrimSpace(getenv(runner.ReadTokenEnv)) == "" {
			fmt.Fprintf(options.stderr, "tsune: warning: the agents of a run on github.com can push with the token that Tsune uses; set %s to a token that only reads, or give the control plane a GitHub App\n", runner.ReadTokenEnv)
		}
		// A failed scope lookup must not prevent the runner from taking work.
		if scopes, scopeErr := githubforge.TokenScopes(ctx, forge.GitHubToken(getenv)); scopeErr == nil {
			warnAboutTokenScopes(options.stderr, scopes)
		}
	}
	return executor, err
}

func warnAboutAgentToken(stderr io.Writer, getenv func(string) string) {
	if strings.TrimSpace(getenv(forge.GitHubTokenEnv)) == "" || strings.TrimSpace(getenv(runner.ReadTokenEnv)) != "" {
		return
	}
	fmt.Fprintf(stderr, "tsune: warning: %s is set and %s is not, so the agents of a run on %s can push with it; set %s to a token that only reads, or give the control plane a GitHub App\n",
		forge.GitHubTokenEnv, runner.ReadTokenEnv, forge.GitHubHost, runner.ReadTokenEnv)
}

func warnAboutTokenScopes(stderr io.Writer, scopes []string) {
	if len(scopes) == 0 {
		return
	}
	var extra []string
	hasWorkflow := false
	for _, scope := range scopes {
		switch scope {
		// Classic tokens need repo for private repositories, or public_repo for
		// public ones, and workflow to push changes to .github/workflows/.
		case "repo", "public_repo":
		case "workflow":
			hasWorkflow = true
		default:
			extra = append(extra, scope)
		}
	}
	if len(extra) > 0 {
		fmt.Fprintf(stderr, "tsune: warning: the GitHub token has extra scopes: %s; use a token limited to the repositories the bot works on\n", strings.Join(extra, ", "))
	}
	if !hasWorkflow {
		fmt.Fprintln(stderr, "tsune: warning: the GitHub token has no workflow scope, so jobs cannot push changes to .github/workflows/; run gh auth refresh -s workflow")
	}
}

func logRunnerStartup(stderr io.Writer, runnerConfig agentrunner.Settings, daemon *agentrunner.Daemon) {
	harnesses, probed := daemon.InstalledHarnesses()
	harnessSummary := "unprobed (" + runnerConfig.Kind() + ")"
	if probed {
		if len(harnesses) == 0 {
			harnessSummary = "none"
		} else {
			harnessSummary = strings.Join(harnesses, ", ")
		}
	}
	labelSummary := "none"
	if len(runnerConfig.Labels) > 0 {
		labelSummary = strings.Join(runnerConfig.Labels, ", ")
	}
	fmt.Fprintf(stderr, "tsune: runner harnesses: %s; labels: %s\n", harnessSummary, labelSummary)
	if probed && len(harnesses) == 0 {
		checked := strings.Join(append(contract.HarnessNames(), runnerConfig.ACP...), ", ")
		if runnerConfig.Local() {
			fmt.Fprintf(stderr, "tsune: warning: no agent harnesses found on PATH (checked: %s); install a supported agent CLI, ensure it is on PATH, and start again\n", checked)
		} else {
			fmt.Fprintf(stderr, "tsune: warning: no agent harnesses found in runner image (checked: %s); agent steps will not be scheduled to this runner\n", checked)
		}
	}
}

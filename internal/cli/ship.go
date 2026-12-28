package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/forgeauth"
	"github.com/LeonBerner/tsune/internal/platform/mask"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/ship"
	"github.com/LeonBerner/tsune/internal/step/contract"
	"github.com/spf13/cobra"
)

func newMergeCommand(options *commandOptions) *cobra.Command {
	var withoutReview bool
	var requireGate bool
	command := &cobra.Command{
		Use:   "merge",
		Short: "Have the control plane merge the job's pull request once its checks pass, inside a step",
		Long: "Hand the job's open pull request, from $TSUNE_BRANCH into $TSUNE_BASE_BRANCH, to the control plane, with the verdict in review.json and the " +
			"optional merge-gate.json. Then end at once, so the runner does not wait on CI. The control plane merges the pull " +
			"request when all of these are true:\n" +
			"  - its project's auto-merge is on\n" +
			"  - the review accepted the change\n" +
			"  - the merge gate approved it, when there is one\n" +
			"  - every check passed\n" +
			"result.md says whether it will merge or stays open, and why.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			// The pipe is taken before any git runs, and no process of the
			// step's user can open it through /proc.
			pipe := handoff()
			if err := runner.HideFromSteps(); err != nil {
				return err
			}
			control, err := controlDirectory("merge")
			if err != nil {
				return err
			}
			host, repo, err := stepForge("merge")
			if err != nil {
				return err
			}
			return ship.Merge(command.Context(), ship.MergeOptions{
				Control:       control,
				Branch:        os.Getenv(contract.BranchEnv),
				Base:          os.Getenv(contract.BaseBranchEnv),
				PR:            recordedPR(),
				AutoMerge:     os.Getenv(contract.AutoMergeEnv) == "true",
				Fork:          os.Getenv(contract.StartSHAEnv) != "",
				WithoutReview: withoutReview,
				RequireGate:   requireGate,
				Head:          workspaceHead(command.Context()),
				Handoff:       pipe,
				Forge:         host,
				Repo:          repo,
				Log:           options.stdout,
			})
		},
	}
	command.Flags().BoolVar(&withoutReview, "without-review", false, "merge when there is no review.json, for pipelines with no review step")
	command.Flags().BoolVar(&requireGate, "require-gate", false, "require a valid merge-gate.json before auto-merging")
	return command
}

// handoff is the descriptor the runner opened for this merge step to hand
// the pull request over on, or nil when it opened none. It is closed on exec,
// so git and anything else the step starts in the workspace never get it.
func handoff() io.Writer {
	fd, err := strconv.Atoi(os.Getenv(contract.HandoffFDEnv))
	if err != nil || fd < 3 {
		return nil
	}
	syscall.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), "handoff")
}

func newPushCommand(options *commandOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "push",
		Short: "Check the change and push the job's branch to origin, inside a step",
		Long: "Push the job's branch in these steps:\n" +
			"  1. Get the job's base branch from the forge. An eval job has a fixed base, so the command gets only the " +
			"history that a shallow clone left out.\n" +
			"  2. If $TSUNE_BRANCH is not checked out, push nothing and fail.\n" +
			"  3. If the branch has no commits beyond the base branch, push nothing and end with exit code 3. No other " +
			"result has this code.\n" +
			"  4. Name $TSUNE_STARTED_BY as co-author on the job's commits that are not on origin yet.\n" +
			"  5. Check what the branch changes beyond the base branch against the pipeline's push guard. If git objects " +
			"of the change are missing or false, push nothing and fail. Nobody can allow this.\n" +
			"  6. Push the commit that was checked to $TSUNE_BRANCH on origin and track it.\n" +
			"  7. If the branch moved on origin during the run, fetch it, rebase the job's new commits onto it, check the " +
			"change again and push once more.\n\n" +
			"Behind a gate, the command leaves out step 4. It also leaves out the rebase in step 7, and the push fails. An " +
			"approval counts only for the commits that the gate showed.\n\n" +
			"The command does not rebase a merge, a signed commit or a commit that someone else made. If the rebase " +
			"fails, the push fails and the job's commits stay as they were.\n\n" +
			"The push guard holds a change that touches a protected path, is over a limit, adds what looks like a secret or " +
			"does not pass the pipeline's scanner. Then the command pushes nothing, and the step fails with the findings. A " +
			"person can run the job again from the step and allow the push. When the push fails, the step fails and says what " +
			"GitHub answered. When the forge does not give the base branch, the command pushes nothing and the step fails.\n\n" +
			"In each of these cases the command saves the commits beyond the base branch as " + contract.PatchFile +
			" in the control directory, for git am. The job page links to this file. The command saves a branch with merge " +
			"commits as one commit of everything it changed, so it keeps a merge's conflict resolution.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			control, err := controlDirectory("push")
			if err != nil {
				return err
			}
			if _, err := repositoryOfStep("push"); err != nil {
				return err
			}
			git, closeGit, err := openStepGit(command.Context(), "push")
			if err != nil {
				return err
			}
			defer closeGit()
			_, _ = io.WriteString(options.stderr, git.LeftOut())
			base, fetchBase := pushBase(git)
			guard, err := pushGuard(base, options)
			if err != nil {
				return err
			}
			guard.Git, guard.Genuine = git.RunWith, genuineObjects(git)
			err = ship.Push(command.Context(), ship.PushOptions{
				Git:       git.Run,
				Log:       options.stdout,
				Branch:    os.Getenv(contract.BranchEnv),
				Patch:     filepath.Join(control, contract.PatchFile),
				Base:      base,
				FetchBase: fetchBase,
				Guard:     guard,
				Held:      filepath.Join(control, contract.PushHeldFile),
				AllowedBy: os.Getenv(contract.PushAllowedByEnv),
				Starter:   jobStarter(),
				Committer: os.Getenv("GIT_COMMITTER_EMAIL"),

				ApprovedGate: os.Getenv(contract.ApprovedGateEnv),
			})
			return noWorkOutcome(err)
		},
	}
}

// noWorkExitCode of tsune push and tsune base means only that there is no work. A
// pipeline depends on it, so no other failure may have it.
const noWorkExitCode = 3

func noWorkOutcome(err error) error {
	if _, none := errors.AsType[*ship.NoWorkError](err); none {
		return &runner.OutcomeError{ExitCode: noWorkExitCode, Cause: err}
	}
	return err
}

func newBaseCommand(options *commandOptions) *cobra.Command {
	var defaultBranch bool
	command := &cobra.Command{
		Use:   "base",
		Short: "Print the commit of the job's base branch on the forge, inside a step",
		Long: "Get the job's base branch from the forge, and print the commit that it has there. An eval job has a fixed base, so " +
			"the command gets nothing and prints that one. No branch, tag or other ref of the workspace changes or counts.\n\n" +
			"If the branch has no commits beyond the base branch, the command prints no commit and ends with exit code 3. No " +
			"other result has this code. The step fails when the forge does not give the base branch.\n\n" +
			"With --default-branch, the command prints the commit of the repository's default branch, also when the job has " +
			"another base branch, and does not look for commits beyond it.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			git, closeGit, err := openStepGit(command.Context(), "base")
			if err != nil {
				return err
			}
			defer closeGit()
			find, branch := ship.FindBase, os.Getenv(contract.BaseBranchEnv)
			if defaultBranch {
				find, branch = ship.FindTip, ""
			}
			base, fetchBase := baseOf(git, branch)
			commit, err := find(command.Context(), ship.BaseOptions{Git: git.Run, Base: base, FetchBase: fetchBase, Log: options.stderr})
			if err != nil {
				return noWorkOutcome(err)
			}
			fmt.Fprintln(options.stdout, commit)
			return nil
		},
	}
	command.Flags().BoolVar(&defaultBranch, "default-branch", false, "print the commit of the default branch")
	return command
}

// stepBase gives the base of the job and how to get its commit from the forge.
func stepBase(git runner.StepGit) (string, ship.FetchBase) {
	return baseOf(git, os.Getenv(contract.BaseBranchEnv))
}

// baseOf is stepBase for a branch, or for the default branch when branch is empty.
func baseOf(git runner.StepGit, branch string) (string, ship.FetchBase) {
	// Only an eval job has a commit for its base, and it must get nothing newer.
	if commit := os.Getenv(contract.BaseSHAEnv); commit != "" {
		return commit, nil
	}
	return contract.BaseRef(branch), func(ctx context.Context) (string, error) { return git.FetchBranch(ctx, branch) }
}

// pushBase is stepBase with the whole history, because the guard must find where the branch left its base.
func pushBase(git runner.StepGit) (string, ship.FetchBase) {
	if commit := os.Getenv(contract.BaseSHAEnv); commit != "" && git.IsShallow() {
		return commit, func(ctx context.Context) (string, error) { return git.FetchHistory(ctx, commit) }
	} else if commit != "" {
		return commit, nil
	}
	branch := os.Getenv(contract.BaseBranchEnv)
	return contract.BaseRef(branch), func(ctx context.Context) (string, error) { return git.FetchBranchAndHistory(ctx, branch) }
}

func genuineObjects(git runner.StepGit) ship.OpenGenuineObjects {
	return func(ctx context.Context) (ship.GenuineObjects, error) {
		objects, remove, err := git.OpenGenuineObjects(ctx)
		if err != nil {
			return ship.GenuineObjects{}, err
		}
		return ship.GenuineObjects{Git: objects.RunWith, TakeHistory: objects.TakeHistory, TakeObjects: objects.TakeObjects, Remove: remove}, nil
	}
}

func pushGuard(base string, options *commandOptions) (*ship.Guard, error) {
	guard := &ship.Guard{Base: base, Policy: ship.DefaultPushGuard()}
	if written := os.Getenv(contract.PushGuardEnv); written != "" {
		guard.Policy = runnerv1.PushGuard{}
		if err := json.Unmarshal([]byte(written), &guard.Policy); err != nil {
			return nil, fmt.Errorf("read $%s: %w", contract.PushGuardEnv, err)
		}
	}
	guard.Secrets = stepSecrets()
	values := secretValues(guard.Secrets)
	guard.Scan = func(ctx context.Context, command string, patch io.Reader) error {
		fmt.Fprintln(options.stdout, "▸ Run the scanner")
		home, err := os.MkdirTemp("", "tsune-scanner-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(home)
		var output bytes.Buffer
		shell, err := scannerShell(ctx, command, home)
		if err != nil {
			return err
		}
		shell.Stdin, shell.Stdout, shell.Stderr = patch, &output, &output
		err = shell.Run()
		// Masked whole before it is cut, so no secret is cut into an unknown one.
		said := mask.MaskSecrets(output.String(), values...)
		if extra := len(said) - maxScannerOutput; extra > 0 {
			said = "…" + strings.ToValidUTF8(said[extra:], "")
		}
		if said = strings.TrimSpace(said); said != "" {
			fmt.Fprintln(options.stdout, said)
		}
		return err
	}
	return guard, nil
}

func stepSecrets() []ship.Secret {
	var secrets []ship.Secret
	for _, name := range slices.Concat(tokenVariables(), strings.Split(os.Getenv(contract.SecretNamesEnv), ",")) {
		if value := os.Getenv(name); value != "" {
			secrets = append(secrets, ship.Secret{Name: name, Value: value})
		}
	}
	return secrets
}

func secretValues(secrets []ship.Secret) []string {
	values := make([]string, len(secrets))
	for i, secret := range secrets {
		values[i] = secret.Value
	}
	return values
}

const maxScannerOutput = 16 << 10

func newVerdictCommand(options *commandOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "verdict",
		Short: "Print the verdict in review.json, inside a step",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			control, err := controlDirectory("verdict")
			if err != nil {
				return err
			}
			review, err := contract.ReadReview(control)
			if err != nil {
				return err
			}
			fmt.Fprintln(options.stdout, review.Verdict)
			return nil
		},
	}
}

func newGateCommand(options *commandOptions) *cobra.Command {
	var tripwire bool
	command := &cobra.Command{
		Use:   "gate",
		Short: "Validate and print the decision in merge-gate.json, inside a step",
		Long: "Read merge-gate.json, check its form and print the decision. With --tripwire, first get the job's base branch " +
			"from the forge, and look at what the branch changes beyond it. If the tripwire finds something, a person must review " +
			"the pull request, whatever the merge gate decided. The step fails when the forge does not give the base branch.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			control, err := controlDirectory("gate")
			if err != nil {
				return err
			}
			gate, err := contract.ReadGate(control)
			if err != nil {
				return err
			}
			if tripwire {
				git, closeGit, err := openStepGit(command.Context(), "gate --tripwire")
				if err != nil {
					return err
				}
				defer closeGit()
				base, fetchBase := stepBase(git)
				findings, err := ship.RunTripwire(command.Context(), ship.TripwireOptions{
					Git: git.Run, Base: base, FetchBase: fetchBase, Log: options.stdout,
				})
				if err != nil {
					return err
				}
				gate, err = ship.ApplyTripwire(control, gate, findings)
				if err != nil {
					return err
				}
			}
			fmt.Fprintf(options.stdout, "%s (%s): %s\n", gate.Decision, gate.Risk, gate.Reason)
			return nil
		},
	}
	command.Flags().BoolVar(&tripwire, "tripwire", false, "enforce deterministic tripwire checks on the git diff")
	return command
}

func newCheckCommand(options *commandOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Run the checks that the repository declares and write checks.json, inside a step",
		Long: "Get the job's base branch from the forge, and read " + ship.RepositoryChecksPath + " there, never from the change. " +
			"An eval job has a fixed base, so the command gets nothing. Run every check that it " +
			"lists from the repository's root without the step's forge token, even after one fails. Then write " + contract.ChecksFile +
			" with each check's result, exit code and the end of its output. The step fails when a check failed, and its last " +
			"line names the ones that did. It also fails, and writes no " + contract.ChecksFile + ", when it cannot read the checks, " +
			"when the forge does not give the base branch, or when a check moves HEAD to another commit.\n\n" +
			"There is nothing to run when the branch has no commits beyond the base branch, or when the base branch does not " +
			"have the file. Then the step passes.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			control, err := controlDirectory("check")
			if err != nil {
				return err
			}
			git, closeGit, err := openStepGit(command.Context(), "check")
			if err != nil {
				return err
			}
			defer closeGit()
			base, fetchBase := stepBase(git)
			checks, err := ship.RunChecks(command.Context(), ship.ChecksOptions{
				Git:       git.Run,
				Run:       repositoryCheck(git.Directory()),
				Base:      base,
				FetchBase: fetchBase,
				Control:   control,
				Secrets:   secretValues(stepSecrets()),
				Log:       options.stdout,
			})
			if noWork, none := errors.AsType[*ship.NoWorkError](err); none {
				fmt.Fprintf(options.stdout, "%v, so there is nothing to check\n", noWork)
				return nil
			}
			if err != nil {
				return err
			}
			if len(checks.Checks) == 0 {
				fmt.Fprintf(options.stdout, "%s has no %s, so there is nothing to check\n", contract.ShownRef(base), ship.RepositoryChecksPath)
				return nil
			}
			if failed := checks.Failed(); len(failed) > 0 {
				return fmt.Errorf("%d of %d repository checks failed: %s", len(failed), len(checks.Checks), strings.Join(failed, ", "))
			}
			fmt.Fprintf(options.stdout, "All %d repository checks passed\n", len(checks.Checks))
			return nil
		},
	}
}

var checkWaitDelay = 10 * time.Second

func repositoryCheck(directory string) ship.CheckCommand {
	return func(ctx context.Context, command string, output io.Writer) (int, error) {
		shell := tokenlessShell(ctx, command)
		shell.Dir = directory
		shell.Stdout, shell.Stderr = output, output
		// A program the check started, such as a build daemon, can hold its
		// output open after the check ends or is stopped.
		shell.WaitDelay = checkWaitDelay
		err := shell.Run()
		if errors.Is(err, exec.ErrWaitDelay) {
			return 0, nil // the check itself exited with 0
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.Exited() {
			return exit.ExitCode(), nil
		}
		return 0, err
	}
}

func newVerifyCommand(options *commandOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Run the formal checks that the change touches and write verify.json, inside a step",
		Long: "Get the job's base branch from the forge, and read the formal checks in " + ship.VerifyDir + "/ there, never from " +
			"the change. An eval job has a fixed base, so the command gets nothing. Run each one " +
			"whose covers the change touches. Then write " + contract.VerifyFile + " with a pass, fail or drift result for each. " +
			"A check drifts when code that it covers changed after its sync_commit and the change does not update the check. " +
			"tsune merge holds the pull request unless every check passed. Each command runs from the repository's root " +
			"without the step's forge token. The step fails only when it cannot look at the repository or " +
			"when the forge does not give the base branch.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			control, err := controlDirectory("verify")
			if err != nil {
				return err
			}
			git, closeGit, err := openStepGit(command.Context(), "verify")
			if err != nil {
				return err
			}
			defer closeGit()
			base, fetchBase := stepBase(git)
			verification, err := ship.Verify(command.Context(), ship.VerifyOptions{
				Git:       git.Run,
				Shell:     checkShell(git.Directory(), options),
				Base:      base,
				FetchBase: fetchBase,
				Control:   control,
				Log:       options.stdout,
			})
			if err != nil {
				return err
			}
			counts := map[ship.Result]int{}
			for _, check := range verification.Checks {
				counts[check.Result]++
			}
			fmt.Fprintf(options.stdout, "Wrote %s: %d passed, %d failed, %d drifted\n", contract.VerifyFile, counts[ship.CheckPass], counts[ship.CheckFail], counts[ship.CheckDrift])
			return nil
		},
	}
}

func checkShell(directory string, options *commandOptions) ship.Shell {
	return func(ctx context.Context, command string) error {
		shell := tokenlessShell(ctx, command)
		shell.Dir = directory
		shell.Stdout, shell.Stderr = options.stdout, options.stderr
		return shell.Run()
	}
}

// A formal check and a repository check run the change's own code, so none gets the step's token.
func tokenlessShell(ctx context.Context, command string) *exec.Cmd {
	shell := exec.CommandContext(ctx, "sh", "-c", command)
	shell.Env = withoutForgeToken(os.Environ())
	return shell
}

// scannerVariables pass from the step to the scanner, with each LC_ variable. Any other one can name a file that
// a step wrote and a tool loads.
var scannerVariables = []string{
	"LANG", "LANGUAGE", "TZ", "TERM",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "GIT_SSL_CAINFO",
}

func scannerShell(ctx context.Context, command, home string) (*exec.Cmd, error) {
	program, path, err := runner.StepProgram("sh")
	if err != nil {
		return nil, err
	}
	shell := exec.CommandContext(ctx, program, "-c", command)
	// Some tools look for settings in each folder above the one where they start.
	shell.Dir = "/"
	shell.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return !strings.HasPrefix(name, "LC_") && !slices.Contains(scannerVariables, name)
	})
	shell.Env = append(shell.Env, "PATH="+path)
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "TMPDIR", "TMP", "TEMP"} {
		shell.Env = append(shell.Env, name+"="+home)
	}
	return shell, nil
}

func tokenVariables() []string {
	var names []string
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); forgeauth.HoldsToken(name) {
			names = append(names, name)
		}
	}
	return names
}

func withoutForgeToken(environment []string) []string {
	kept := []string{}
	for _, variable := range environment {
		name, _, _ := strings.Cut(variable, "=")
		if !forgeauth.HoldsToken(name) {
			kept = append(kept, variable)
		}
	}
	return kept
}

func controlDirectory(command string) (string, error) {
	control := os.Getenv(contract.DirectoryEnv)
	if control == "" {
		return "", errors.New("tsune " + command + " runs inside a step, where TSUNE_DIR is set")
	}
	return control, nil
}

func workspaceHead(ctx context.Context) string {
	git, closeGit, err := openStepGit(ctx, "merge")
	if err != nil {
		return ""
	}
	defer closeGit()
	var head bytes.Buffer
	if _, err := git.Run(ctx, &head, "rev-parse", "--verify", "HEAD"); err != nil {
		return ""
	}
	return strings.TrimSpace(head.String())
}

// openStepGit opens the repository of a command in a step.
func openStepGit(ctx context.Context, command string) (runner.StepGit, func(), error) {
	git, closeGit, err := runner.OpenStepGit(ctx, ".", os.Getenv(contract.RepoEnv))
	if err != nil {
		return runner.StepGit{}, nil, fmt.Errorf("tsune %s runs in a repository: %w", command, err)
	}
	return git, closeGit, nil
}

package runner

import (
	"bytes"
	"cmp"
	"context"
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

	"github.com/LeonBerner/tsune/internal/platform/appletools"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// Steps can write anything into the workspace's .git, so git must read no setting
// there. workspaceGit is the only way runner code runs git
// (TestOnlyWorkspaceGitRunsGit).
type workspaceGit struct {
	dir string
	env []string
	// place names the repository. It is empty in a folder that Tsune made.
	place []string
	// config is the command-line config every command gets, in order.
	config [][2]string
	// own is the config that the environment already had. No step wrote it.
	own    [][2]string
	remote gateOrigin
	// written are the settings of the repository, which git does not get.
	written repositorySettings
	// folder has the settings that Tsune wrote, whose text is format. common is the
	// folder of the repository that its worktrees share.
	folder, common, format string
	// filters says that a filter of the repository can have written its files.
	filters bool
	sandbox Sandbox
	user    *syscall.Credential
}

var staticGitOverrides = [][2]string{
	{"core.fsmonitor", "false"},
	{"core.hooksPath", os.DevNull},
	{"core.pager", "cat"},
	{"core.askPass", ""},
	{"credential.helper", ""},
	{"diff.external", ""},
	{"commit.gpgSign", "false"},
	{"push.gpgSign", "false"},
	{"log.showSignature", "false"},
	{"gc.auto", "0"},
	{"maintenance.auto", "false"},
	// A submodule is a repository with config of its own, so git must not look
	// inside one. This also hides it in a comparison of commits, which looks
	// inside none and so gets --ignore-submodules=none.
	{"submodule.recurse", "false"},
	{"fetch.recurseSubmodules", "false"},
	{"push.recurseSubmodules", "no"},
	{"diff.ignoreSubmodules", "all"},
	{"status.submoduleSummary", "false"},
	{"core.alternateRefsCommand", ""},
	// Before 2.42, git takes this setting before GIT_NO_REPLACE_OBJECTS.
	{"core.useReplaceRefs", "false"},
	// A step can write a false commit-graph or a false bitmap.
	{"core.commitGraph", "false"},
	{"pack.useBitmaps", "false"},
}

const gitWaitDelay = 2 * time.Second

// gitFatal is the exit code of a git that started and cannot do what it is asked.
const gitFatal = 128

// allowedTransports are those that start no program from a setting or a URL.
const allowedTransports = "GIT_ALLOW_PROTOCOL=file:http:https"

// The step's PATH has $TSUNE_DIR/scripts, which a step can write, so git gets the
// PATH of this process without the folders of the run.
func workspaceGitEnv(base []string) []string {
	env := slices.DeleteFunc(slices.Clone(base), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "PATH", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_SYSTEM",
			"GIT_EXTERNAL_DIFF", "GIT_PAGER", "PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
			"GIT_SSH", "GIT_SSH_COMMAND", "GIT_PROXY_COMMAND", "GIT_ASKPASS", "SSH_ASKPASS",
			"GIT_TERMINAL_PROMPT", "GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER":
			return true
		}
		// A trace on stderr would make each no of git look like a failed start.
		return strings.HasPrefix(name, "GIT_TRACE") || isRepositoryGitEnvironment(name)
	})
	env = append(env,
		"PATH="+pathOutside(os.Getenv("PATH"), runFolders()),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		// The forge does not get what refs/replace names for a commit.
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_ASKPASS=",
		"SSH_ASKPASS=",
		allowedTransports,
	)
	return appletools.WithoutCache(env)
}

// StepProgram finds a program that a command in a step starts, and gives the PATH
// for the programs that this one starts. It looks for the program itself, because
// Go takes the PATH of this process and not that of the command.
func StepProgram(name string) (program, path string, err error) {
	own := runFolders()
	path = pathOutside(os.Getenv("PATH"), own)
	for _, folder := range filepath.SplitList(path) {
		if program, err := exec.LookPath(filepath.Join(folder, name)); err == nil && !own.hold(program) {
			return program, path, nil
		}
	}
	missing := name + " is not on the PATH of the runner"
	if len(own) > 0 {
		missing += ". Tsune takes no program from the home of the run"
	}
	return "", path, errors.New(missing)
}

// folders has two names of each folder, the one that was given and the one with
// no links in it.
type folders []string

// runFolders has the home only in a step, because it is that of a person
// everywhere else.
func runFolders() folders {
	control := os.Getenv(contract.DirectoryEnv)
	if control == "" {
		return nil
	}
	var own folders
	for _, folder := range []string{control, os.Getenv("HOME")} {
		if folder != "" {
			own = append(own, namesOf(folder)...)
		}
	}
	// A user without a home has "/", which holds each program.
	return slices.DeleteFunc(own, func(folder string) bool { return folder == "/" })
}

func (f folders) hold(path string) bool {
	return slices.ContainsFunc(namesOf(path), func(name string) bool {
		return slices.ContainsFunc(f, func(folder string) bool {
			return name == folder || strings.HasPrefix(name, folder+string(os.PathSeparator))
		})
	})
}

func namesOf(path string) []string {
	names := []string{filepath.Clean(path)}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		names = append(names, resolved)
	}
	return names
}

// pathOutside also leaves out an entry that is empty or relative, because it names
// a folder of the workspace. It never gives an empty list, which git reads as the
// present folder.
func pathOutside(path string, own folders) string {
	outside := slices.DeleteFunc(filepath.SplitList(path), func(entry string) bool {
		return !filepath.IsAbs(entry) || own.hold(entry)
	})
	return cmp.Or(strings.Join(outside, string(os.PathListSeparator)), "/usr/bin:/bin")
}

func environmentConfig(environment []string) [][2]string {
	values := map[string]string{}
	for _, entry := range environment {
		name, value, _ := strings.Cut(entry, "=")
		values[name] = value
	}
	var own [][2]string
	count, _ := strconv.Atoi(values["GIT_CONFIG_COUNT"])
	for index := range count {
		if key, found := values[fmt.Sprintf("GIT_CONFIG_KEY_%d", index)]; found {
			own = append(own, [2]string{key, values[fmt.Sprintf("GIT_CONFIG_VALUE_%d", index)]})
		}
	}
	return own
}

// configEnv is config as command-line config, which git reads after every
// file, so each setting wins over the file's.
func configEnv(config [][2]string) []string {
	env := []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(config))}
	for i, setting := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, setting[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, setting[1]))
	}
	return env
}

func (g workspaceGit) variable(name string) string {
	for _, entry := range slices.Backward(g.env) {
		if value, ok := strings.CutPrefix(entry, name+"="); ok && value != "" {
			return value
		}
	}
	return ""
}

func (g workspaceGit) tempDir() string {
	return cmp.Or(g.variable("TMPDIR"), os.TempDir())
}

func (g workspaceGit) withEnv(extra ...string) workspaceGit {
	g.env = append(slices.Clone(g.env), extra...)
	return g
}

// The caller runs cleanup after git ends or does not start.
func (g workspaceGit) command(ctx context.Context, args ...string) (cmd *exec.Cmd, cleanup func()) {
	program, _, err := StepProgram("git")
	if err != nil {
		return &exec.Cmd{Err: err}, func() {}
	}
	argv, files, cleanup := append([]string{program, "--no-pager"}, args...), []*os.File(nil), func() {}
	if g.sandbox != nil {
		if argv, files, cleanup, err = g.sandbox.Wrap(argv, nil); err != nil {
			return &exec.Cmd{Err: err}, func() {}
		}
	}
	cmd = exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.ExtraFiles = files
	cmd.Dir = g.dir
	// A program that git started can go on to hold the output, after a timeout and after a normal end.
	cmd.WaitDelay = gitWaitDelay
	cmd.Env = slices.Concat(g.env, g.place, configEnv(g.config))
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: g.user}
	return cmd, cleanup
}

func (g workspaceGit) output(ctx context.Context, args ...string) (string, error) {
	var stdout bytes.Buffer
	if err := g.runCommand(ctx, nil, &stdout, args...); err != nil {
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (g workspaceGit) outputLimited(ctx context.Context, limit int, args ...string) ([]byte, error) {
	var stdout bytes.Buffer
	limited := &LimitedWriter{Writer: &stdout, Remaining: limit}
	err := g.runCommand(ctx, nil, limited, args...)
	if limited.Exceeded {
		return nil, errCheckpointTooLarge
	}
	if err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func (g workspaceGit) run(ctx context.Context, input []byte, args ...string) error {
	return g.runCommand(ctx, input, nil, args...)
}

func (g workspaceGit) withPaths(ctx context.Context, paths []string, args ...string) error {
	if len(paths) == 0 {
		return nil
	}
	return g.run(ctx, joinPaths(paths), args...)
}

// answer gives what git says to a question that it answers no with exit code 1.
func (g workspaceGit) answer(ctx context.Context, args ...string) (yes bool, said string, err error) {
	code, said, err := g.exitCode(ctx, args...)
	if code == 0 || code == 1 {
		return code == 0, said, nil
	}
	return false, "", err
}

// exitCode gives -1 for a git that did not start. bwrap ends with 1 too, but only git does that without a word.
func (g workspaceGit) exitCode(ctx context.Context, args ...string) (int, string, error) {
	var stdout, stderr bytes.Buffer
	cmd, cleanup := g.command(ctx, args...)
	defer cleanup()
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, strings.TrimSpace(stdout.String()), nil
	case cmd.ProcessState == nil || cmd.ProcessState.ExitCode() == 1 && stderr.Len() > 0:
		return -1, "", gitError(&stderr, err)
	case errors.As(err, &exitErr) && exitErr.ExitCode() > 0:
		return exitErr.ExitCode(), strings.TrimSpace(stdout.String()), gitError(&stderr, err)
	default:
		return -1, "", gitError(&stderr, err)
	}
}

func (g workspaceGit) runCommand(ctx context.Context, input []byte, stdout io.Writer, args ...string) error {
	said, err := g.runSaying(ctx, input, stdout, args...)
	if err != nil {
		return gitError(said, err)
	}
	return nil
}

func (g workspaceGit) runSaying(ctx context.Context, input []byte, stdout io.Writer, args ...string) (*bytes.Buffer, error) {
	var stderr bytes.Buffer
	cmd, cleanup := g.command(ctx, args...)
	defer cleanup()
	if len(input) > 0 {
		cmd.Stdin = bytes.NewReader(input)
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	cmd.Stderr = &stderr
	return &stderr, cmd.Run()
}

func gitError(stderr *bytes.Buffer, err error) error {
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return errors.New(msg)
	}
	return errors.New(err.Error())
}

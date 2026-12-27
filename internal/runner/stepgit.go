package runner

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StepGit is the git of a command in a step, such as tsune push. It has the token,
// so it takes no setting that an earlier step wrote into the repository.
type StepGit struct {
	workspaceGit
	config string
}

// lfsFilter is what git lfs install writes. A step can write another program there.
var lfsFilter = [][2]string{
	{"filter.lfs.clean", "git-lfs clean -- %f"},
	{"filter.lfs.smudge", "git-lfs smudge -- %f"},
	{"filter.lfs.process", "git-lfs filter-process"},
	{"filter.lfs.required", "true"},
}

// OpenStepGit finds the repository around directory. Git gets commits and files
// only from repository, the one of the job.
func OpenStepGit(ctx context.Context, directory, repository string) (git StepGit, remove func(), err error) {
	top, err := filepath.Abs(directory)
	if err != nil {
		return StepGit{}, nil, err
	}
	for {
		if _, err := os.Lstat(filepath.Join(top, ".git")); err == nil {
			break
		}
		if top == filepath.Dir(top) {
			return StepGit{}, nil, errors.New("there is no git repository here")
		}
		top = filepath.Dir(top)
	}
	git.workspaceGit, remove, err = openWorkspaceGit(ctx, Workspace{Directory: top, Environment: os.Environ(), Repository: repository})
	if err != nil {
		return StepGit{}, nil, err
	}
	git.config = filepath.Join(git.folder, "config")
	if git.written.usesLFS() || git.machineUsesLFS(ctx) {
		git.workspaceGit.config = append(git.workspaceGit.config, lfsFilter...)
		if err := os.MkdirAll(filepath.Join(git.common, "lfs"), 0o755); err != nil {
			remove()
			return StepGit{}, nil, err
		}
	}
	return git, remove, nil
}

func (s repositorySettings) usesLFS() bool {
	return slices.ContainsFunc(s, func(setting [2]string) bool { return strings.HasPrefix(setting[0], "filter.lfs.") })
}

// machineUsesLFS says if git lfs install ran for this user or machine. The settings
// there count for nothing else.
func (g StepGit) machineUsesLFS(ctx context.Context) bool {
	home := g.variable("HOME")
	places := [][]string{
		{"--system"},
		{"--file", filepath.Join(home, ".gitconfig")},
		{"--file", filepath.Join(cmp.Or(g.variable("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "git", "config")},
	}
	return slices.ContainsFunc(places, func(place []string) bool {
		return g.run(ctx, nil, slices.Concat([]string{"config"}, place, []string{"--name-only", "--get-regexp", `^filter\.lfs\.`})...) == nil
	})
}

// FolderGit runs git in a folder that Tsune made, so nothing there is from a step.
func FolderGit(directory string) StepGit {
	environment := os.Environ()
	return StepGit{workspaceGit: workspaceGit{
		dir: directory, env: append(workspaceGitEnv(checkpointGitEnv(environment)), "GIT_CEILING_DIRECTORIES="+filepath.Dir(directory)),
		config: slices.Concat(staticGitOverrides, environmentConfig(environment)),
	}}
}

// Directory is the top of the repository.
func (g StepGit) Directory() string { return g.dir }

// Origin is the address of origin in the settings of the repository. It says what
// the folder is a clone of, and git never uses it.
func (g StepGit) Origin() string { return g.written.value("remote.origin.url") }

// Run gives what git wrote on stderr.
func (g StepGit) Run(ctx context.Context, stdout io.Writer, args ...string) (string, error) {
	return g.RunWith(ctx, nil, stdout, args...)
}

func (g StepGit) RunWith(ctx context.Context, input []byte, stdout io.Writer, args ...string) (string, error) {
	stderr, err := g.runSaying(ctx, input, stdout, args...)
	if err == nil && g.config != "" {
		err = g.saveBranches(ctx)
	}
	return stderr.String(), err
}

// FetchBranch gives the commit that branch has on the forge now, or its default
// branch when branch is empty. Git notes the commit in the folder of Tsune, so no
// ref of the repository changes or counts.
func (g StepGit) FetchBranch(ctx context.Context, branch string) (string, error) {
	source := "HEAD"
	if branch != "" {
		source = "refs/heads/" + branch
	}
	if err := os.WriteFile(filepath.Join(g.folder, "HEAD"), []byte("ref: refs/heads/.invalid\n"), 0o644); err != nil {
		return "", err
	}
	git := g.workspaceGit
	git.place = []string{"GIT_DIR=" + g.folder}
	if err := git.run(ctx, nil, "fetch", "--quiet", "--no-tags", "--refmap=", "--upload-pack=git-upload-pack", "origin", source); err != nil {
		return "", err
	}
	fetched, err := os.ReadFile(filepath.Join(g.folder, "FETCH_HEAD"))
	if err != nil {
		return "", err
	}
	commit, _, _ := strings.Cut(string(fetched), "\t")
	return g.output(ctx, "rev-parse", "--verify", commit+"^{commit}")
}

// saveBranches gives the repository the branch on origin that a branch follows,
// which git wrote into the settings of Tsune.
func (g StepGit) saveBranches(ctx context.Context) error {
	now, err := os.ReadFile(g.config)
	if err != nil || bytes.Equal(now, []byte(g.format)) {
		return err
	}
	settings, err := g.readSettings(ctx, g.config)
	if err != nil {
		return err
	}
	for _, setting := range settings {
		if !strings.HasPrefix(setting[0], "branch.") {
			continue
		}
		if err := g.run(ctx, nil, "config", "--file", filepath.Join(g.common, "config"), setting[0], setting[1]); err != nil {
			return fmt.Errorf("save which branch the job's branch follows: %w", err)
		}
	}
	return os.WriteFile(g.config, []byte(g.format), 0o644)
}

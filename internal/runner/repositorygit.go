package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forgeauth"
)

var (
	errNoRepository   = errors.New("workspace is not a git repository")
	plainSettingValue = regexp.MustCompile(`^[A-Za-z0-9]*$`)
)

// keptSettings are the settings of a repository that still count. None of them
// can name a program, an address or a file.
var keptSettings = []string{
	"core.filemode", "core.ignorecase", "core.precomposeunicode", "core.symlinks", "core.autocrlf", "core.eol",
	"core.sparsecheckout", "core.sparsecheckoutcone",
	"remote.origin.fetch", "remote.origin.tagopt", "remote.origin.promisor", "remote.origin.partialclonefilter",
}

// sharedParts are what git keeps in the common folder of a repository, other than
// its settings and hooks. A graft would change the history, so info has only two.
var sharedParts = []string{"objects", "refs", "logs", "packed-refs", "shallow", "reftable", "lfs", "info/exclude", "info/attributes"}

// openWorkspaceGit gives git a common folder of its own, with settings that Tsune
// wrote and links to the parts of the repository. The error is errNoRepository
// when the workspace has none.
func openWorkspaceGit(ctx context.Context, workspace Workspace) (git workspaceGit, remove func(), err error) {
	folder, common, err := repositoryFolders(workspace.Directory)
	if err != nil {
		return workspaceGit{}, nil, err
	}
	git = workspaceGit{
		dir: workspace.Directory, env: workspaceGitEnv(checkpointGitEnv(workspace.Environment), workspace.Programs),
		own: environmentConfig(workspace.Environment), sandbox: workspace.Sandbox, user: workspace.User, programs: workspace.Programs,
	}
	own, err := os.MkdirTemp(git.tempDir(), "tsune-git-*")
	if err != nil {
		return workspaceGit{}, nil, err
	}
	discard := func() { _ = os.RemoveAll(own) }
	defer func() {
		if err != nil {
			discard()
		}
	}()
	// Git needs only to read there, so the folder stays the runner's.
	if err := os.Chmod(own, 0o755); err != nil {
		return workspaceGit{}, nil, err
	}
	if err := os.Mkdir(filepath.Join(own, "info"), 0o755); err != nil {
		return workspaceGit{}, nil, err
	}
	for _, part := range sharedParts {
		if err := os.Symlink(filepath.Join(common, part), filepath.Join(own, part)); err != nil {
			return workspaceGit{}, nil, err
		}
	}
	git.place = []string{"GIT_DIR=" + own}
	settings, err := git.settings(ctx, folder, common)
	if err != nil {
		return workspaceGit{}, nil, fmt.Errorf("read the settings of the repository: %w", err)
	}
	if git.format, err = settings.format(); err != nil {
		return workspaceGit{}, nil, err
	}
	if err := os.WriteFile(filepath.Join(own, "config"), []byte(git.format), 0o644); err != nil {
		return workspaceGit{}, nil, err
	}
	git.written, git.folder, git.common, git.filters = settings, own, common, settings.hasFilters()
	if git.remote, err = settings.origin(workspace.Repository); err != nil {
		return workspaceGit{}, nil, err
	}
	git.config = slices.Concat(settings.kept(), staticGitOverrides, git.own, git.remote.address())
	git.place = []string{"GIT_DIR=" + folder, "GIT_COMMON_DIR=" + own, "GIT_WORK_TREE=" + workspace.Directory}
	if code, inside, err := git.exitCode(ctx, "rev-parse", "--is-inside-work-tree"); code == gitFatal || err == nil && inside != "true" {
		return workspaceGit{}, nil, errNoRepository
	} else if err != nil {
		return workspaceGit{}, nil, fmt.Errorf("open the repository of the workspace: %w", err)
	}
	return git, discard, nil
}

// unshallow fetches the history that the clone left out. Git changes only the link
// of Tsune to the file that says where the history ends, so this removes the file.
func (g workspaceGit) unshallow(ctx context.Context) error {
	if err := g.run(ctx, nil, "fetch", "--no-tags", "--upload-pack=git-upload-pack", "--unshallow", "origin"); err != nil {
		return err
	}
	// An empty name tells git that the history ends nowhere, so a commit that is still missing is an error.
	if err := g.withEnv("GIT_SHALLOW_FILE=").run(ctx, nil, "rev-list", "--quiet", "--all", "HEAD"); err != nil {
		return fmt.Errorf("origin does not have the whole history: %w", err)
	}
	root, err := os.OpenRoot(g.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(".git/shallow"); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// repositoryFolders finds the folder of the repository in directory, and the
// folder that a linked worktree shares with its repository.
func repositoryFolders(directory string) (folder, common string, err error) {
	folder = filepath.Join(directory, ".git")
	info, err := os.Stat(folder)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", errNoRepository
		}
		return "", "", err
	}
	if info.IsDir() {
		return folder, folder, nil
	}
	named := func(directory, name string) (string, error) {
		root, err := os.OpenRoot(directory)
		if err != nil {
			return "", err
		}
		defer root.Close()
		body, err := ReadRegular(root, name, maxControlFile)
		path := strings.TrimSpace(strings.TrimPrefix(string(body), "gitdir: "))
		if err == nil && !filepath.IsAbs(path) {
			path = filepath.Join(directory, path)
		}
		return path, err
	}
	if folder, err = named(directory, ".git"); err != nil {
		return "", "", err
	}
	common, err = named(folder, "commondir")
	if errors.Is(err, fs.ErrNotExist) {
		return folder, folder, nil
	}
	return folder, common, err
}

// repositorySettings are the settings that a step can have written. Git gives the
// names in small letters.
type repositorySettings [][2]string

func (g workspaceGit) settings(ctx context.Context, folder, common string) (repositorySettings, error) {
	settings, err := g.readSettings(ctx, filepath.Join(common, "config"))
	if err != nil || settings.value("extensions.worktreeconfig") == "" {
		return settings, err
	}
	worktree, err := g.readSettings(ctx, filepath.Join(folder, "config.worktree"))
	return append(settings, worktree...), err
}

func (g workspaceGit) readSettings(ctx context.Context, file string) (repositorySettings, error) {
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	listed, err := g.output(ctx, "config", "--file", file, "--no-includes", "--null", "--list")
	if err != nil {
		return nil, err
	}
	var settings repositorySettings
	for entry := range strings.SplitSeq(listed, "\x00") {
		name, value, given := strings.Cut(entry, "\n")
		if !given {
			value = "true"
		}
		if name != "" {
			settings = append(settings, [2]string{name, value})
		}
	}
	return settings, nil
}

func (s repositorySettings) value(name string) string {
	for _, setting := range slices.Backward(s) {
		if setting[0] == name {
			return setting[1]
		}
	}
	return ""
}

func (s repositorySettings) kept() [][2]string {
	var kept [][2]string
	for _, setting := range s {
		if slices.Contains(keptSettings, setting[0]) {
			kept = append(kept, setting)
		}
	}
	return kept
}

// format is the part that git reads only from the file of the repository.
func (s repositorySettings) format() (string, error) {
	version := cmp.Or(s.value("core.repositoryformatversion"), "0")
	file := "[extensions]\n"
	for _, setting := range s {
		name, extension := strings.CutPrefix(setting[0], "extensions.")
		// Git would read config.worktree, where a step can name programs too.
		if !extension || name == "worktreeconfig" {
			continue
		}
		value := setting[1]
		if name == "partialclone" {
			value = "origin"
		}
		if !plainSettingValue.MatchString(name) || !plainSettingValue.MatchString(value) {
			return "", fmt.Errorf("the repository has an extension that Tsune does not know: %q", setting[0])
		}
		file += "\t" + name + " = " + value + "\n"
	}
	if !plainSettingValue.MatchString(version) {
		return "", fmt.Errorf("the repository has the format version %q", version)
	}
	return "[core]\n\trepositoryformatversion = " + version + "\n" + file, nil
}

func (s repositorySettings) hasFilters() bool {
	return slices.ContainsFunc(s, func(setting [2]string) bool {
		return strings.HasPrefix(setting[0], "filter.") || strings.HasPrefix(setting[0], "include")
	})
}

// leftOut names the settings that a person can miss. It hides the middle part of a
// name, because an address there can have a password.
func (s repositorySettings) leftOut() []string {
	var names []string
	for _, setting := range s {
		section, rest, _ := strings.Cut(setting[0], ".")
		if !slices.Contains([]string{"http", "url", "filter"}, section) || slices.Contains(lfsFilter, setting) {
			continue
		}
		if dot := strings.LastIndex(rest, "."); dot >= 0 {
			rest = "*" + rest[dot:]
		}
		names = append(names, section+"."+rest)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// LeftOut is a line for the log, or empty when the repository has no such setting.
func (g workspaceGit) LeftOut() string {
	names := g.written.leftOut()
	if len(names) == 0 {
		return ""
	}
	return "Tsune does not use these git settings of the repository: " + strings.Join(names, ", ") + "\n"
}

// origin takes the address from the repository only when the job has none.
func (s repositorySettings) origin(repository string) (gateOrigin, error) {
	remote := gateOrigin{
		url:     s.value("remote.origin.url"),
		filter:  s.value("remote.origin.partialclonefilter"),
		partial: s.value("remote.origin.promisor") == "true",
	}
	if repository == "" {
		return remote, nil
	}
	repo, err := forge.ParseRepo(repository)
	if err != nil {
		return gateOrigin{}, err
	}
	remote.url, remote.forge = repo.CloneURL(), forgeauth.GitSettings(repo)
	return remote, nil
}

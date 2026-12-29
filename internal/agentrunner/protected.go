package agentrunner

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

const (
	tsuneFolder = ".tsune"
	sshAgentEnv = "SSH_AUTH_SOCK"
)

// factoryNames has each name that the loader of the factory reads, and factory/, which server.factory can name.
var factoryNames = []string{"agents", "automations", "factory", "pipelines", "prices.yaml", "prompts", "scripts", "skills"}

// PrivatePath is a path with a secret or with the data of runs, and the setting that names it.
type PrivatePath struct{ Setting, Path string }

// PrivatePaths are the paths that no step may read, and that no factory may hold.
func (s Settings) PrivatePaths() []PrivatePath {
	paths := []PrivatePath{{"token_file", s.TokenFile}, {"data_directory", s.DataDirectory}}
	for _, credential := range s.Credentials {
		paths = append(paths, PrivatePath{"the file of " + credential.Name + " in credentials", credential.File})
	}
	if s.Kubernetes != nil {
		paths = append(paths, PrivatePath{"kubernetes.kubeconfig", s.Kubernetes.Kubeconfig})
	}
	return paths
}

func (s Settings) protectedPaths(home string) []string {
	paths := []string{filepath.Join(home, tsuneFolder)}
	for _, private := range s.PrivatePaths() {
		paths = append(paths, private.Path)
	}
	// A person can also deny a factory folder, so these paths are not private.
	return append(paths, s.Sandbox.Deny...)
}

func (l *Local) sandboxOptions() (sandbox.Options, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return sandbox.Options{}, fmt.Errorf("sandbox: find user home directory: %w", err)
	}
	program, err := os.Executable()
	if err != nil {
		return sandbox.Options{}, fmt.Errorf("sandbox: find the program of the runner: %w", err)
	}
	folder := filepath.Join(home, tsuneFolder)
	unwritable := []string{program}
	for _, name := range factoryNames {
		unwritable = append(unwritable, filepath.Join(folder, name))
	}
	return sandbox.Options{
		Read:       l.config.Sandbox.Read,
		Write:      l.config.Sandbox.Write,
		Home:       home,
		Protect:    append(l.config.protectedPaths(home), linksIn(folder)...),
		Unwritable: append(unwritable, l.config.Sandbox.Unwritable...),
		Agent:      l.getenv(sshAgentEnv),
	}, nil
}

// A step can read factory files that a link leads to, as it can read a factory in any other folder.
func linksIn(folder string) []string {
	entries, _ := os.ReadDir(folder)
	var links []string
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 && !slices.Contains(factoryNames, entry.Name()) {
			links = append(links, filepath.Join(folder, entry.Name()))
		}
	}
	return links
}

func warnAboutClosedPaths(log io.Writer, options sandbox.Options) {
	for _, read := range options.ClosedReads() {
		fmt.Fprintf(log, "tsune: warning: sandbox.read: no step can read %s, because %s\n", read.Path, options.ClosedBecause(read.Path))
	}
	if runtime.GOOS == "linux" {
		// The sandbox refuses to start there.
		return
	}
	program, _, _ := sandbox.Follow(options.Unwritable[0])
	if because := options.ClosedBecause(program); because != "" {
		fmt.Fprintf(log, "tsune: warning: no step can run %s, because %s. Install tsune in another folder\n", program, because)
	}
}

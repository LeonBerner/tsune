package ghclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

// WithProgram takes gh from executable, and the programs that gh starts, such as
// git, from path. A call that needs gh fails with missing, if it is not nil.
func (c *Client) WithProgram(executable, path string, missing error) *Client {
	c.mu.Lock()
	c.executable, c.path, c.missing = executable, path, missing
	c.mu.Unlock()
	return c
}

func (c *Client) withPath(environment []string) []string {
	if c.path == "" {
		return environment
	}
	return append(environment, "PATH="+c.path)
}

// inEmptyFolder keeps gh out of the present folder, because gh starts git where it is and a step
// can write the settings there.
func inEmptyFolder(command *exec.Cmd) (remove func(), err error) {
	parent, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, err
	}
	if command.Dir, err = os.MkdirTemp(parent, "tsune-gh-*"); err != nil {
		return nil, err
	}
	command.Env = append(command.Env, "PWD="+command.Dir, "GIT_CEILING_DIRECTORIES="+parent)
	return func() { _ = os.RemoveAll(command.Dir) }, nil
}

// A clone may take far longer than an API call, so only ctx, such as the step's
// own timeout, ends it.
func (c *Client) Clone(ctx context.Context, repository, directory string) error {
	if err := validRepository(repository); err != nil {
		return err
	}
	directory, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	_, err = c.runUntil(ctx, repository, "clone repository", nil, "repo", "clone", repository, directory, "--", "--quiet")
	return err
}

package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
)

// GenuineObjects is a repository of Tsune with copies of objects of the workspace. It
// borrows none, and git computes the ID of each copy from its content.
type GenuineObjects struct {
	StepGit
	workspace workspaceGit
}

func (g StepGit) OpenGenuineObjects(ctx context.Context) (GenuineObjects, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, stepGitTimeout)
	defer cancel()
	clean, remove, err := openCleanGit(ctx, g.workspaceGit, g.remote, copyObjects)
	if err != nil {
		return GenuineObjects{}, nil, fmt.Errorf("make a repository for the comparison: %w", err)
	}
	return GenuineObjects{StepGit: StepGit{workspaceGit: clean.workspaceGit}, workspace: g.workspaceGit}, remove, nil
}

// TakeHistory copies the commits and each commit before them, without folders and
// files. It leaves out what known has.
func (o GenuineObjects) TakeHistory(ctx context.Context, commits, known []string) error {
	wanted := strings.Join(commits, "\n") + "\n"
	for _, commit := range known {
		wanted += "^" + commit + "\n"
	}
	return o.take(ctx, wanted, []string{"--revs", "--filter=tree:0"}, nil)
}

// TakeObjects refuses a folder whose entries are not in order, because a comparison can
// leave out an entry there.
func (o GenuineObjects) TakeObjects(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return o.take(ctx, strings.Join(ids, "\n")+"\n", nil, []string{"--fsck-objects"})
}

func (o GenuineObjects) take(ctx context.Context, wanted string, reading, storing []string) error {
	ctx, cancel := context.WithTimeout(ctx, stepGitTimeout)
	defer cancel()
	from, to, err := os.Pipe()
	if err != nil {
		return err
	}
	var readSaid, storeSaid bytes.Buffer
	// An empty name tells git that the history ends nowhere, whatever the workspace says.
	read := o.workspace.withEnv("GIT_SHALLOW_FILE=").command(ctx, append([]string{"pack-objects", "--stdout", "--quiet", "--window=0"}, reading...)...)
	read.Stdin, read.Stdout, read.Stderr = strings.NewReader(wanted), to, &readSaid
	store := o.command(ctx, append([]string{"index-pack", "--stdin"}, storing...)...)
	store.Stdin, store.Stderr = from, &storeSaid
	err = store.Start()
	// With this copy open, git would not see that the other side ended.
	_ = from.Close()
	if err != nil {
		_ = to.Close()
		return err
	}
	readErr := read.Run()
	closeErr := to.Close()
	storeErr := store.Wait()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("copy objects of the workspace: %w", ctx.Err())
	case readErr != nil:
		return gitError(&readSaid, readErr)
	case storeErr != nil:
		return gitError(&storeSaid, storeErr)
	}
	return closeErr
}

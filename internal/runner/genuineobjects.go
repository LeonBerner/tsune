package runner

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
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
	return o.take(ctx, wanted, "--revs", "--filter=tree:0")
}

// TakeObjects refuses a damaged folder, because a comparison can leave out an entry there.
func (o GenuineObjects) TakeObjects(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := o.take(ctx, strings.Join(ids, "\n")+"\n"); err != nil {
		return err
	}
	return o.checkFolders(ctx, ids)
}

func (o GenuineObjects) take(ctx context.Context, wanted string, reading ...string) error {
	ctx, cancel := context.WithTimeout(ctx, stepGitTimeout)
	defer cancel()
	from, to, err := os.Pipe()
	if err != nil {
		return err
	}
	var readSaid, storeSaid bytes.Buffer
	// An empty name tells git that the history ends nowhere, whatever the workspace says.
	read, cleanupRead := o.workspace.withEnv("GIT_SHALLOW_FILE=").command(ctx, append([]string{"pack-objects", "--stdout", "--quiet", "--window=0"}, reading...)...)
	defer cleanupRead()
	read.Stdin, read.Stdout, read.Stderr = strings.NewReader(wanted), to, &readSaid
	store, cleanupStore := o.command(ctx, "index-pack", "--stdin")
	defer cleanupStore()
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

func (o GenuineObjects) checkFolders(ctx context.Context, ids []string) error {
	ctx, cancel := context.WithTimeout(ctx, stepGitTimeout)
	defer cancel()
	var kinds bytes.Buffer
	if stderr, err := o.RunWith(ctx, []byte(strings.Join(ids, "\n")), &kinds, "cat-file", "--batch-check=%(objecttype) %(objectname)"); err != nil {
		return gitError(bytes.NewBufferString(stderr), err)
	}
	var folders []string
	for line := range strings.Lines(kinds.String()) {
		if id, found := strings.CutPrefix(strings.TrimSpace(line), "tree "); found {
			folders = append(folders, id)
		}
	}
	if len(folders) == 0 {
		return nil
	}
	read, cleanup := o.command(ctx, "cat-file", "--batch")
	defer cleanup()
	read.Stdin = strings.NewReader(strings.Join(folders, "\n"))
	stdout, err := read.StdoutPipe()
	if err != nil {
		return err
	}
	if err := read.Start(); err != nil {
		return err
	}
	err = checkEachFolder(bufio.NewReader(stdout), folders)
	if err != nil {
		cancel()
	}
	return cmp.Or(err, read.Wait())
}

// checkEachFolder reads the answer of git cat-file --batch.
func checkEachFolder(answer *bufio.Reader, folders []string) error {
	for _, id := range folders {
		header, err := answer.ReadString('\n')
		if err != nil {
			return fmt.Errorf("read the folder %s: %w", id, err)
		}
		size, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(header, id+" tree ")))
		if err != nil {
			return fmt.Errorf("read the folder %s: %w", id, err)
		}
		entries := make([]byte, size+1)
		if _, err := io.ReadFull(answer, entries); err != nil {
			return fmt.Errorf("read the folder %s: %w", id, err)
		}
		if damagedFolder(entries[:size], len(id)/2) {
			return fmt.Errorf("the folder %s is damaged", id)
		}
	}
	return nil
}

// damagedFolder says if a mode is no number, or a name is empty, has a slash, is there twice or is out of
// order. In the order of git, the name of a folder ends with a slash.
func damagedFolder(entries []byte, idSize int) bool {
	names, last := map[string]bool{}, ""
	for len(entries) > 0 {
		entry, rest, ended := bytes.Cut(entries, []byte{0})
		mode, name, named := strings.Cut(string(entry), " ")
		if !ended || !named || len(rest) < idSize || name == "" || strings.Contains(name, "/") || names[name] {
			return true
		}
		names[name] = true
		kind, err := strconv.ParseUint(mode, 8, 32)
		if err != nil {
			return true
		}
		if kind&0o170000 == 0o040000 {
			name += "/"
		}
		if name < last {
			return true
		}
		last, entries = name, rest[idSize:]
	}
	return false
}

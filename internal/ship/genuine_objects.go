package ship

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// GenuineObjects is a repository of Tsune apart from the workspace, and starts empty. It gives each
// object the ID of its content, so an object of the workspace with other content stays missing there.
type GenuineObjects struct {
	Git GitWith
	// TakeHistory copies these commits and each commit before them from the workspace. It leaves out
	// what known has.
	TakeHistory func(ctx context.Context, commits, known []string) error
	TakeObjects func(ctx context.Context, ids []string) error
	Remove      func()
}

type OpenGenuineObjects func(ctx context.Context) (GenuineObjects, error)

var errNotGenuine = errors.New("the workspace does not have it, or its content has another ID")

// takeChange gives the guard a repository with only what it compares, and compares there from now on.
func (g *Guard) takeChange(ctx context.Context) (remove func(), err error) {
	objects, err := g.Genuine(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			objects.Remove()
		}
	}()
	g.Git, g.genuine = objects.Git, &objects
	if err := g.takeHistory(ctx, []string{g.Head, g.Base}, nil); err != nil {
		return nil, err
	}
	pairs, trees, err := g.comparedCommits(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := comparedObjects(ctx, g.workspace, pairs)
	if err != nil {
		return nil, err
	}
	if err := objects.TakeObjects(ctx, append(trees, listed...)); err != nil {
		return nil, err
	}
	// The workspace decided the first list, so only a list from the genuine trees says that nothing is missing.
	if err := g.requireObjects(ctx, trees); err != nil {
		return nil, err
	}
	if listed, err = comparedObjects(ctx, g.Git, pairs); err != nil {
		return nil, err
	}
	return objects.Remove, g.requireObjects(ctx, listed)
}

// takeHistory ends with an error when a commit before these is missing, because the change could then
// start at another commit.
func (g *Guard) takeHistory(ctx context.Context, commits, known []string) error {
	if err := g.genuine.TakeHistory(ctx, commits, known); err != nil {
		return fmt.Errorf("read the history: %w", err)
	}
	if err := g.runOn(ctx, commits, io.Discard, "rev-list", "--quiet", "--stdin"); err != nil {
		return fmt.Errorf("a commit of the history is not genuine: %w", err)
	}
	return nil
}

// comparedCommits gives each commit of the change with the commits that the guard compares it with, one
// on each line, and the tree of each of them.
func (g *Guard) comparedCommits(ctx context.Context) (pairs, trees []string, err error) {
	if err := g.findForks(ctx); err != nil {
		return nil, nil, err
	}
	starts := g.forks
	if len(starts) > 1 {
		starts = append([]string{g.Base}, starts...)
		base, err := g.output(ctx, "log", "-1", "--no-show-signature", "--no-color", "--format=%T", g.Base)
		if err != nil {
			return nil, nil, err
		}
		trees = append(trees, base)
	}
	pairs = []string{g.Head + " " + strings.Join(starts, " ")}
	var listed bytes.Buffer
	if err := g.runOn(ctx, []string{g.Head, "^" + g.Base}, &listed, "log", "--stdin", "--boundary", "--no-show-signature", "--no-color", "--format=%m %T %H %P"); err != nil {
		return nil, nil, err
	}
	for line := range strings.Lines(listed.String()) {
		mark, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		tree, commit, _ := strings.Cut(rest, " ")
		trees = append(trees, tree)
		if mark != "-" {
			pairs = append(pairs, commit)
		}
	}
	return pairs, trees, nil
}

// comparedObjects gives the files and folders that are not the same on both sides of a pair.
func comparedObjects(ctx context.Context, git GitWith, pairs []string) ([]string, error) {
	var listed bytes.Buffer
	stderr, err := git(ctx, []byte(strings.Join(pairs, "\n")+"\n"), &listed,
		"diff-tree", "--stdin", "--root", "-m", "-r", "-t", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none")
	if err != nil {
		return nil, errors.New(firstLine(stderr, err))
	}
	seen := map[string]bool{}
	var ids []string
	for line := range strings.Lines(listed.String()) {
		fields := strings.Fields(line)
		if !strings.HasPrefix(line, ":") || len(fields) < 5 {
			continue
		}
		for side, mode := range []string{fields[0][1:], fields[1]} {
			id := fields[2+side]
			if mode == noFileMode || mode == submoduleMode || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (g *Guard) requireObjects(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var found bytes.Buffer
	if err := g.runOn(ctx, ids, &found, "cat-file", "--batch-check=%(objectname)"); err != nil {
		return err
	}
	for line := range strings.Lines(found.String()) {
		if id, missing := strings.CutSuffix(strings.TrimSpace(line), " missing"); missing {
			return fmt.Errorf("object %s is not genuine: %w", shortSHA(id), errNotGenuine)
		}
	}
	return nil
}

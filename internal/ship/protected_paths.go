package ship

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
)

const (
	noFileMode    = "000000"
	linkMode      = "120000"
	submoduleMode = "160000"
)

// protectedPaths compares with each commit where the branch left its base, because one of them alone can
// have an older text of the file. A path that is as the base has it now is then no change of the job.
func (g Guard) protectedPaths(ctx context.Context) ([]string, error) {
	if len(g.Policy.Protect) == 0 {
		return nil, nil
	}
	var paths []string
	for _, fork := range g.forks {
		found, err := g.protectedSince(ctx, fork)
		if err != nil {
			return nil, err
		}
		paths = append(paths, found...)
	}
	if len(g.forks) > 1 {
		unlikeBase, err := g.protectedSince(ctx, g.Base)
		if err != nil {
			return nil, err
		}
		paths = both(paths, unlikeBase)
	}
	slices.Sort(paths)
	var findings []string
	for _, path := range slices.Compact(paths) {
		findings = append(findings, "changes protected path "+shownPath(path))
	}
	return findings, nil
}

func (g Guard) protectedSince(ctx context.Context, from string) ([]string, error) {
	paths, err := g.matching(ctx, from, g.Policy.Protect...)
	if err != nil {
		return nil, fmt.Errorf("look for protected paths: %w", err)
	}
	links, err := g.protectedLinks(ctx, from)
	if err != nil {
		return nil, fmt.Errorf("look for links in the place of protected folders: %w", err)
	}
	return append(paths, links...), nil
}

// matching has git match the patterns, as pathspecs from the repository's root, and adds the names that
// only a Mac reads as a match. A name in Allow must match as git reads it.
func (g Guard) matching(ctx context.Context, from string, patterns ...string) ([]string, error) {
	pathspecs := make([]string, len(patterns))
	for i, pattern := range patterns {
		pathspecs[i] = ":(top,glob,icase)" + pattern
	}
	found, err := g.changedPaths(ctx, from, pathspecs...)
	if err != nil {
		return nil, err
	}
	all, err := g.changedPaths(ctx, from, ":(top)")
	if err != nil {
		return nil, err
	}
	folded, err := foldedMatches(all, patterns)
	return append(found, folded...), err
}

// changedPaths leaves out what the policy allows. Renames are off, so a file moved out of a protected folder
// still shows there as removed.
func (g Guard) changedPaths(ctx context.Context, from string, pathspecs ...string) ([]string, error) {
	args := append([]string{"--no-renames", "--name-only", "-z", from, g.Head, "--"}, pathspecs...)
	for _, pattern := range g.Policy.Allow {
		args = append(args, ":(top,exclude,glob,icase)"+pattern)
	}
	return g.paths(ctx, args...)
}

// protectedLinks gives each new or changed symbolic link or submodule that can stand in for a protected
// folder. The files behind it have other paths, or none in this repository.
func (g Guard) protectedLinks(ctx context.Context, from string) ([]string, error) {
	links, err := g.changedLinks(ctx, from)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	var folders []string
	for _, pattern := range g.Policy.Protect {
		folders = append(folders, foldersOf(pattern)...)
	}
	slices.Sort(folders)
	var protected []string
	for _, folder := range slices.Compact(folders) {
		found, err := g.matching(ctx, from, folder)
		if err != nil {
			return nil, err
		}
		// Git also matches what is below a folder without a wildcard.
		found = slices.DeleteFunc(found, func(path string) bool {
			return !anyDepth(folder) && strings.Count(path, "/") != strings.Count(folder, "/")
		})
		protected = append(protected, both(found, links)...)
	}
	return protected, nil
}

func (g Guard) changedLinks(ctx context.Context, from string) ([]string, error) {
	var listed bytes.Buffer
	if err := g.diff(ctx, &listed, "--no-renames", "--raw", "-z", from, g.Head); err != nil {
		return nil, err
	}
	var links []string
	fields := strings.Split(listed.String(), "\x00")
	for index := 0; index+1 < len(fields); index += 2 {
		if modes := strings.Fields(fields[index]); len(modes) > 1 && (modes[1] == linkMode || modes[1] == submoduleMode) {
			links = append(links, fields[index+1])
		}
	}
	return links, nil
}

// foldersOf gives each beginning of a pattern that ends before a slash. It leaves out one that names any
// folder, because each link could then be one.
func foldersOf(pattern string) []string {
	parts := strings.Split(pattern, "/")
	var folders []string
	for end := 1; end < len(parts); end++ {
		if slices.ContainsFunc(parts[:end], func(part string) bool { return part != "**" && part != "" && part != "." }) {
			folders = append(folders, path.Clean(strings.Join(parts[:end], "/")))
		}
	}
	return folders
}

func anyDepth(pattern string) bool { return slices.Contains(strings.Split(pattern, "/"), "**") }

func both(paths, others []string) []string {
	known := map[string]bool{}
	for _, path := range others {
		known[path] = true
	}
	return slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return !known[path] })
}

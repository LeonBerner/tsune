package forgetest

import (
	"cmp"
	"context"
	"crypto/sha1"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

func (f *Forge) SetCommit(repo, commit string, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trees[ref(repo).String()+" "+commit] = maps.Clone(files)
}

const (
	ModeLink      = "120000"
	ModeSubmodule = "160000"
)

// SetMode makes a file that SetCommit gave a link or a submodule.
func (f *Forge) SetMode(repo, commit, path, mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[ref(repo).String()+" "+commit+" "+path] = mode
}

// EmptyCommit has no files. A default branch that no test set is at this commit.
const EmptyCommit = "e000000000000000000000000000000000000000"

// SetBranch removes the branch when commit is empty.
func (f *Forge) SetBranch(repo, branch, commit string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heads[ref(repo).String()+" "+branch] = commit
}

// SetTag sets a tag on object, the commit or the file that it names.
func (f *Forge) SetTag(repo, tag, object string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags[ref(repo).String()+" "+tag] = object
}

func (f *Forge) BranchExists(ctx context.Context, repo forge.RepoRef, name string) (bool, error) {
	if f.BranchExistsFunc != nil {
		return f.BranchExistsFunc(ctx, repo, name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heads[repo.String()+" "+name] != "", nil
}

// Git reads a short name as a tag before it reads it as a branch.
func (f *Forge) resolve(repo forge.RepoRef, at string) string {
	if branch, full := strings.CutPrefix(at, "refs/heads/"); full {
		head, set := f.heads[repo.String()+" "+branch]
		if !set && branch == f.accessOf(repo).DefaultBranch {
			return EmptyCommit
		}
		return head
	}
	return cmp.Or(f.tags[repo.String()+" "+at], f.heads[repo.String()+" "+at], at)
}

func (f *Forge) tree(repo forge.RepoRef, at string) (string, map[string]string, error) {
	commit := f.resolve(repo, at)
	files, ok := f.trees[repo.String()+" "+commit]
	if !ok && commit != EmptyCommit {
		return "", nil, notFound("commit " + at + " of " + repo.String())
	}
	return commit, files, nil
}

func (f *Forge) Blobs(ctx context.Context, repo forge.RepoRef, at string, paths []string) (string, map[string]string, error) {
	if f.BlobsFunc != nil {
		return f.BlobsFunc(ctx, repo, at, paths)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	commit, files, err := f.tree(repo, at)
	if err != nil {
		return "", nil, err
	}
	blobs := map[string]string{}
	for _, path := range paths {
		if content, ok := files[path]; ok {
			blobs[path] = blobID(content)
		}
	}
	return commit, blobs, nil
}

func blobID(content string) string {
	return fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content)))
}

func (f *Forge) Folder(ctx context.Context, repo forge.RepoRef, at, path string) (string, map[string][]byte, error) {
	if err := f.readRepository(ctx, RepositoryRead{Call: "Folder", Repo: repo.String(), Ref: at, Path: path}); err != nil {
		return "", nil, err
	}
	if f.FolderFunc != nil {
		return f.FolderFunc(ctx, repo, at, path)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	folders, err := forge.FoldersTo(path)
	if err != nil {
		return "", nil, err
	}
	commit, tree, err := f.tree(repo, at)
	if err != nil {
		return "", nil, err
	}
	entry := func(file string) forge.TreeEntry {
		content := tree[file]
		found := forge.TreeEntry{Type: "blob", Mode: "100644", ID: blobID(content), Size: int64(len(content))}
		if mode := f.modes[repo.String()+" "+commit+" "+file]; mode != "" {
			found.Mode = mode
		}
		if found.Mode == ModeSubmodule {
			found.Type = "commit"
		}
		return found
	}
	for _, folder := range folders {
		if _, found := tree[folder]; found {
			return "", nil, forge.CheckFolder(folder, entry(folder))
		}
	}
	listing, contents := forge.NewListing(path), map[string][]byte{}
	for _, file := range slices.Sorted(maps.Keys(tree)) {
		below, found := strings.CutPrefix(file, path+"/")
		if !found {
			continue
		}
		each := entry(file)
		each.Path = below
		if err := listing.Add(each); err != nil {
			return "", nil, err
		}
		contents[each.ID] = []byte(tree[file])
	}
	files, err := listing.Files(contents)
	if err != nil {
		return "", nil, err
	}
	return commit, files, nil
}

func (f *Forge) File(_ context.Context, repo forge.RepoRef, commit, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	files, ok := f.trees[repo.String()+" "+commit]
	if !ok {
		return nil, notFound("commit " + commit + " of " + repo.String())
	}
	content, ok := files[path]
	if !ok {
		return nil, fmt.Errorf("%w: %s at %s", forge.ErrNoFile, path, commit)
	}
	return []byte(content), nil
}

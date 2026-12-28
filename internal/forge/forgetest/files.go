package forgetest

import (
	"cmp"
	"context"
	"crypto/sha1"
	"fmt"
	"maps"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

func (f *Forge) SetCommit(repo, commit string, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trees[ref(repo).String()+" "+commit] = maps.Clone(files)
}

// SetBranch removes the branch when commit is empty.
func (f *Forge) SetBranch(repo, branch, commit string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if commit == "" {
		delete(f.heads, ref(repo).String()+" "+branch)
		return
	}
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
	_, ok := f.heads[repo.String()+" "+name]
	return ok, nil
}

// Git reads a short name as a tag before it reads it as a branch.
func (f *Forge) resolve(repo forge.RepoRef, at string) string {
	if branch, full := strings.CutPrefix(at, "refs/heads/"); full {
		return f.heads[repo.String()+" "+branch]
	}
	return cmp.Or(f.tags[repo.String()+" "+at], f.heads[repo.String()+" "+at], at)
}

func (f *Forge) tree(repo forge.RepoRef, at string) (string, map[string]string, error) {
	commit := f.resolve(repo, at)
	files, ok := f.trees[repo.String()+" "+commit]
	if !ok {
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
			blobs[path] = fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content)))
		}
	}
	return commit, blobs, nil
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

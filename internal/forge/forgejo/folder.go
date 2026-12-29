package forgejo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

func (f *Forge) Folder(ctx context.Context, repo forge.RepoRef, ref, path string) (string, map[string][]byte, error) {
	commit, files, err := f.folder(ctx, repo, ref, path)
	switch {
	case err == nil:
		return commit, files, nil
	case forge.KindOf(err) != "" || forge.IsTransient(err):
		return "", nil, err
	case errors.Is(err, errLongAnswer):
		return "", nil, forge.RefusePath(path, "is too large, because "+errLongAnswer.Error())
	}
	// What is left is an answer that is not Forgejo's, such as the page of a proxy.
	return "", nil, forge.Classify(forge.Transient, err)
}

func (f *Forge) folder(ctx context.Context, repo forge.RepoRef, ref, path string) (string, map[string][]byte, error) {
	folders, err := forge.FoldersTo(path)
	if err != nil {
		return "", nil, err
	}
	commit, err := f.client.commitOf(ctx, repo, ref)
	if err != nil {
		return "", nil, err
	}
	tree := commit
	// Below a link, Forgejo's contents route answers that nothing is there. So
	// this goes down one tree at a time, which shows the link.
	for _, folder := range folders {
		entry, found, err := f.client.entry(ctx, repo, tree, folder[strings.LastIndex(folder, "/")+1:])
		if err != nil {
			return "", nil, err
		}
		if !found {
			return commit, nil, nil
		}
		if err := forge.CheckFolder(folder, entry); err != nil {
			return "", nil, err
		}
		tree = entry.ID
	}
	listing := forge.NewListing(path)
	err = f.client.eachEntry(ctx, repo, tree, true, func(entry forge.TreeEntry) (bool, error) {
		return false, listing.Add(entry)
	})
	if err != nil {
		return "", nil, err
	}
	read, err := f.client.blobs(ctx, repo, listing.Blobs())
	if err != nil {
		return "", nil, err
	}
	files, err := listing.Files(read)
	if err != nil {
		return "", nil, err
	}
	return commit, files, nil
}

func (c *client) entry(ctx context.Context, repo forge.RepoRef, tree, name string) (entry forge.TreeEntry, found bool, err error) {
	err = c.eachEntry(ctx, repo, tree, false, func(each forge.TreeEntry) (bool, error) {
		if each.Path == name {
			entry, found = each, true
		}
		return found, nil
	})
	return entry, found, err
}

// eachEntry visits the entries of a tree until visit is done. The list cannot
// move between two pages, because the ID of a tree fixes its content.
func (c *client) eachEntry(ctx context.Context, repo forge.RepoRef, tree string, recursive bool, visit func(forge.TreeEntry) (done bool, err error)) error {
	read := 0
	for page := 1; page <= maxListPages; page++ {
		// Forgejo sets truncated on the last page too, so only the count says
		// where the list ends.
		var found struct {
			SHA   string            `json:"sha"`
			Tree  []forge.TreeEntry `json:"tree"`
			Total int               `json:"total_count"`
		}
		query := url.Values{"recursive": {strconv.FormatBool(recursive)}, "page": {strconv.Itoa(page)}}
		if err := c.gitObject(ctx, repoPath(repo)+"/git/trees/"+url.PathEscape(tree), query, &found); err != nil {
			return err
		}
		if found.SHA != tree {
			return forge.Classify(forge.Transient, fmt.Errorf("the answer from Forgejo does not have the tree %s", tree))
		}
		for _, entry := range found.Tree {
			if done, err := visit(entry); done || err != nil {
				return err
			}
		}
		read += len(found.Tree)
		if read == found.Total {
			return nil
		}
		if len(found.Tree) == 0 || read > found.Total {
			return forge.Classify(forge.Permanent, fmt.Errorf("the list of the tree %s has %d entries, and Forgejo counts %d", tree, read, found.Total))
		}
	}
	return forge.Classify(forge.Permanent, fmt.Errorf("the tree %s: %w", tree, errLongList))
}

func (c *client) blobs(ctx context.Context, repo forge.RepoRef, blobs []forge.TreeEntry) (map[string][]byte, error) {
	read := map[string][]byte{}
	for _, blob := range blobs {
		var found struct {
			// Forgejo sends base64, and nothing for a file over its own limit.
			Content []byte `json:"content"`
		}
		if err := c.gitObject(ctx, repoPath(repo)+"/git/blobs/"+url.PathEscape(blob.ID), nil, &found); err != nil {
			return nil, err
		}
		read[blob.ID] = found.Content
	}
	return read, nil
}

// gitObject reads what is at an ID that Forgejo gave. Forgejo then answers 400
// for each failure of its own, such as a time limit of git.
func (c *client) gitObject(ctx context.Context, path string, query url.Values, out any) error {
	err := c.do(ctx, http.MethodGet, path, query, nil, out)
	var failure *apiError
	if errors.As(err, &failure) && failure.Status == http.StatusBadRequest {
		return forge.Classify(forge.Transient, failure)
	}
	return err
}

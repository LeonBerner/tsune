package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

// maxBlobQuery keeps the address of a request under the 2,083 characters that
// Forgejo's documentation names.
const maxBlobQuery = 40

func (f *Forge) Folder(ctx context.Context, repo forge.RepoRef, ref, path string) (string, map[string][]byte, error) {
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
		if err := c.do(ctx, http.MethodGet, repoPath(repo)+"/git/trees/"+url.PathEscape(tree), query, nil, &found); err != nil {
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

type blobAnswer struct {
	SHA string `json:"sha"`
	// Forgejo sends base64, and nothing for a file over its own limit.
	Content []byte `json:"content"`
}

func (c *client) blobs(ctx context.Context, repo forge.RepoRef, blobs []forge.TreeEntry) (map[string][]byte, error) {
	read := map[string][]byte{}
	for len(blobs) > 0 {
		var ids []string
		for _, blob := range blobs[:min(len(blobs), maxBlobQuery)] {
			ids = append(ids, blob.ID)
		}
		var found []blobAnswer
		err := c.do(ctx, http.MethodGet, repoPath(repo)+"/git/blobs", url.Values{"shas": {strings.Join(ids, ",")}}, nil, &found)
		if forge.IsNotFound(err) {
			// Forgejo v11 has only the route for one blob.
			return read, c.eachBlob(ctx, repo, blobs, read)
		}
		if err != nil {
			return nil, err
		}
		// A server sends at most its MAX_RESPONSE_ITEMS, and does not say so.
		if len(found) == 0 || len(found) > len(ids) {
			return nil, forge.Classify(forge.Permanent, fmt.Errorf("asked Forgejo for %d files and got %d", len(ids), len(found)))
		}
		for _, blob := range found {
			read[blob.SHA] = blob.Content
		}
		blobs = blobs[len(found):]
	}
	return read, nil
}

func (c *client) eachBlob(ctx context.Context, repo forge.RepoRef, blobs []forge.TreeEntry, read map[string][]byte) error {
	for _, blob := range blobs {
		var found blobAnswer
		if err := c.do(ctx, http.MethodGet, repoPath(repo)+"/git/blobs/"+url.PathEscape(blob.ID), nil, nil, &found); err != nil {
			return err
		}
		read[blob.ID] = found.Content
	}
	return nil
}

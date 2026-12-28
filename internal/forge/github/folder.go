package github

import (
	"context"
	"errors"
	"fmt"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/github/internal/ghclient"
	"github.com/LeonBerner/tsune/internal/githubapp"
)

// One byte of a file can take six in JSON, so a query of maxQueryBytes stays
// under the 8 MiB that ghclient reads.
const maxQueryBytes = 1 << 20

func (f *Forge) Folder(ctx context.Context, repo forge.RepoRef, ref, path string) (string, map[string][]byte, error) {
	folders, err := forge.FoldersTo(path)
	if err != nil {
		return "", nil, err
	}
	commit, entries, err := f.client.Entries(ctx, repo.Path(), ref, folders)
	if err != nil {
		return "", nil, classifyRead(err)
	}
	if commit == "" {
		return "", nil, forge.Classify(forge.NotFound, fmt.Errorf("%s has no commit %s", repo, ref))
	}
	for _, folder := range folders {
		entry, found := entries[folder]
		if !found {
			return commit, nil, nil
		}
		if err := forge.CheckFolder(folder, entry); err != nil {
			return "", nil, err
		}
	}
	// The ID of the folder fixes its content, so a push cannot change the rest.
	found, truncated, err := f.client.Tree(ctx, repo.Path(), entries[path].ID)
	if err != nil {
		return "", nil, classifyRead(err)
	}
	if truncated {
		return "", nil, forge.Classify(forge.Permanent, fmt.Errorf("%q has more files than GitHub lists", path))
	}
	listing := forge.NewListing(path)
	for _, entry := range found {
		if err := listing.Add(entry); err != nil {
			return "", nil, err
		}
	}
	read, err := f.contents(ctx, repo, listing.Blobs())
	if err != nil {
		return "", nil, err
	}
	files, err := listing.Files(read)
	if err != nil {
		return "", nil, err
	}
	return commit, files, nil
}

func (f *Forge) contents(ctx context.Context, repo forge.RepoRef, blobs []forge.TreeEntry) (map[string][]byte, error) {
	read := map[string][]byte{}
	for len(blobs) > 0 {
		var ids []string
		var size int64
		for _, blob := range blobs {
			if size += blob.Size; size > maxQueryBytes && len(ids) > 0 {
				break
			}
			ids = append(ids, blob.ID)
		}
		texts, err := f.client.Texts(ctx, repo.Path(), ids)
		if err != nil {
			return nil, classifyRead(err)
		}
		for _, blob := range blobs[:len(ids)] {
			content := texts[blob.ID]
			if !blob.Holds(content) {
				if content, err = f.client.Blob(ctx, repo.Path(), blob.ID); err != nil {
					return nil, classifyRead(err)
				}
			}
			read[blob.ID] = content
		}
		blobs = blobs[len(ids):]
	}
	return read, nil
}

// classifyRead takes an error for no answer, unless GitHub says that it refuses.
// It looks for a refusal first, because classify takes an App without access for a
// login that failed. A word in the name of a repository can have the same effect.
func classifyRead(err error) error {
	if errors.Is(err, githubapp.ErrRefused) {
		return forge.Classify(forge.Permanent, err)
	}
	var failure *ghclient.Error
	if errors.As(err, &failure) {
		switch failure.Type {
		case "NOT_FOUND":
			return forge.Classify(forge.NotFound, err)
		case "FORBIDDEN", "INSUFFICIENT_SCOPES":
			return forge.Classify(forge.Permanent, err)
		}
	}
	if classified := classify(err); forge.KindOf(classified) != "" {
		return classified
	}
	return forge.Classify(forge.Transient, err)
}
